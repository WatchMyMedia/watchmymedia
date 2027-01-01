// Package api exposes the HTTP API. Routes are declared with huma so the
// OpenAPI 3.1 document is generated from the Go types; the web client and
// future TV clients consume that document rather than hand-written contracts.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/artwork"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/geoip"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/lists"
	"watchmymedia/server/internal/livetv"
	"watchmymedia/server/internal/livetv/dvr"
	"watchmymedia/server/internal/livetv/guide"
	"watchmymedia/server/internal/livetv/guide/art"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/offline"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/plexsync"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/ratings"
	"watchmymedia/server/internal/related"
	"watchmymedia/server/internal/scanner"
	"watchmymedia/server/internal/serverlog"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/shares"
	"watchmymedia/server/internal/sidecars"
	"watchmymedia/server/internal/sorting"
	"watchmymedia/server/internal/subcheck"
	"watchmymedia/server/internal/subtitles"
	"watchmymedia/server/internal/tmdb"
	"watchmymedia/server/internal/trailers"
	"watchmymedia/server/internal/trickplay"
	"watchmymedia/server/internal/updates"
	"watchmymedia/server/internal/upload"
	"watchmymedia/server/internal/watchstate"
	"watchmymedia/server/internal/workers"
)

const (
	Prefix      = "/api"
	OpenAPIPath = Prefix + "/openapi" // served as .json and .yaml
	DocsPath    = Prefix + "/docs"
)

// Deps are the services the handlers need. Queries may be nil when the API is
// only built to emit its OpenAPI document.
type Deps struct {
	AdaptiveHLS bool // explicit experimental operator opt-in; false until qualification
	Version     string
	// Host is the platform a container install runs on when known
	// ("unraid"), for ServerInfo.host; empty otherwise.
	Host    string
	Queries *db.Queries
	Log     *slog.Logger
	Bus     *events.Bus
	Scanner *scanner.Scanner
	// Shares signs a server running as a Windows service in to network
	// shares; nil, or not a service, keeps no sign-ins.
	Shares  *shares.Manager
	Matcher *metadata.Matcher
	// Images serves cached TMDB artwork at /api/images/{size}/{file}.
	Images http.Handler
	// Artwork keeps the pictures admins chose in place of TMDB's posters,
	// and ImagesDir is where Images caches their sizes;
	// without Artwork, uploads and links are refused.
	Artwork   *artwork.Store
	ImagesDir string
	Playback  *playback.Manager
	Subtitles *playback.Subtitles
	// SubtitleChecks puts right the timing of subtitles from outside a
	// video, when Settings says so; nil serves them all as they came.
	SubtitleChecks *subcheck.Service
	// OnlineSubtitles searches a provider and keeps downloads; nil turns
	// online subtitles off.
	OnlineSubtitles *subtitles.Service
	// Keyframes finds keyframes for VOD playlists of copied video; nil
	// means copied video always gets event playlists.
	Keyframes *playback.Keyframes
	// Sidecars is the subtitle files the scanner and the folder watcher saw
	// beside each video, so a play start needn't list the folder.
	Sidecars *sidecars.Index
	// Prober reads chapters at playback start; nil skips them.
	Prober *probe.Prober
	// Auth guards every API route except the public ones; nil disables auth (tests, spec dumps).
	Auth *auth.Service
	// Settings, TMDB, Conn and DataDir back the settings page and backups.
	// ConfigFile is the config file the server loaded, which backups save;
	// empty means config.yaml in DataDir.
	Settings        *settings.Store
	TMDB            *tmdb.Client
	Conn            *sql.DB
	DataDir         string
	ConfigFile      string
	DefaultHWDevice *int
	DefaultHWAccel  string
	// Net resolves client addresses behind trusted proxies and limits admin
	// access and setup; nil means no proxies and default trusted networks.
	Net               *netguard.Guard
	Upload            *upload.Limiter
	RemoteAdminConfig *bool
	// TMDBKeyFromConfig is set when config.yaml or the environment has a
	// TMDB key (tmdb.api_key), which a saved key overrides; it is the one
	// used again after the saved key is removed and the server restarts.
	TMDBKeyFromConfig bool
	// HSTS sends Strict-Transport-Security (set when served over HTTPS).
	HSTS bool
	// Activity records plays; nil turns Now playing, history and statistics off.
	Activity *activity.Tracker
	// Discovery re-announces the server when it is renamed; nil when the
	// local network announcement is off.
	Discovery interface{ Rename(name string) }
	// Challenge is sign-in protection, the bot check on sign-in (Cloudflare
	// Turnstile or Google reCAPTCHA), also given to Auth; nil or without
	// keys, it is off.
	Challenge *challenge.Gate
	// Cast is casting to Google Cast receivers; the zero value is off.
	Cast CastOptions
	// Updates checks for a newer release when an admin asks; nil, or
	// without a URL, Check for updates is off.
	Updates *updates.Checker
	// Integrations are the Radarr and Sonarr connections; nil turns them off.
	Integrations *integrations.Service
	// Watch makes every change to watch state; nil makes one over Queries
	// and Bus.
	Watch *watchstate.Service
	// Plex connects a Plex server and previews importing from it; nil
	// turns the Plex routes off.
	Plex *plexsync.Service
	// Trickplay makes and serves seek thumbnails; nil turns them off.
	Trickplay *trickplay.Generator
	// Trailers refreshes movies' TMDB trailers and says whether YouTube
	// trailers are on; nil makes one that reads the setting but doesn't run.
	Trailers *trailers.Refresher
	// Articles is the Leave out The, A and An switch, which every sort by
	// name follows; nil makes one from the setting.
	Articles *sorting.Articles
	// Related fetches titles' related data from TMDB in the background;
	// nil fetches nothing.
	Related *related.Refresher
	// Offline keeps the offline downloads being fetched now; nil makes one.
	Offline      *offline.Transfers
	LiveTV       *livetv.Service
	LiveSessions *livetv.Sessions
	Recordings   *dvr.Service
	// Guide keeps Live TV listings; nil leaves them off.
	Guide *guide.Service
	// Lists makes the lists rows come from and fetches them
	// again; nil makes one that doesn't run its refresh job.
	Lists *lists.Service
	// Ratings keeps review scores and words them; nil makes one, from the
	// settings and Lists' MDBList client, that doesn't run its fetch job.
	Ratings *ratings.Service
	// Places looks up roughly where an address is, on this server's own
	// disk; nil is a server that can't.
	Places *geoip.Service
	// Access decides what each person with limits can see; nil makes one.
	Access *access.Service
	// WebPush keeps the server's Web Push key and browsers' subscriptions,
	// and sends new episodes to them when its Run runs; nil makes one that
	// doesn't send.
	WebPush *WebPush
	// Workers are the transcoding workers, the other machines converting
	// this server's plays; nil leaves the admin's Transcoding page with
	// this server alone.
	Workers *workers.Server
	// AI is the AI features' services (ai.go); the zero value is AI off,
	// with every feature's routes answering as on a server without it.
	AI AIDeps
	// ServerLog is the server's kept log, which admins read and the log's
	// key follows; nil keeps none, and its routes answer 503.
	ServerLog *serverlog.Log
	// listsState keeps the list routes' caches.
	listsState *listsState
	// automaticSubtitles binds opt-in work to the exact sign-in and play.
	automaticSubtitles *automaticSubtitlePlays
	// handedSubtitles remembers which version of its subtitles a play has.
	handedSubtitles *handedSubtitles
	// approvals are the sign-ins made to approve a machine's request, for
	// the 401 their browser gets once one ends (approval-ended).
	approvals *approvalSignIns
	// undo holds each bulk change's Undo for its minute.
	undo *undoStore
	// deletes is the delete of several that is running, or the last one.
	deletes *bulkDeletes
	// outsideChecker asks addresses for checkOutsideAddress; nil makes the
	// server's own (tests give one with shorter waits).
	outsideChecker *outsideChecker
	// releaseNotes stands in for the notes the build embedded, laid out as
	// their folder is (notes/X.Y.Z.md); nil reads the build's own.
	releaseNotes fs.FS
}

// clientGone reports whether a request failed because its client went away:
// its context ended (an app closing a page or moving on cancels what it had
// asked), or the client stopped partway through sending its body, which
// huma reports as "cannot read request body".
func clientGone(ctx context.Context, msg string, errs []error) bool {
	if ctx.Err() != nil {
		return true
	}
	return msg == "cannot read request body" && errors.Is(errors.Join(errs...), io.ErrUnexpectedEOF)
}

func init() {
	// A handler error that is not a status (a database or file error)
	// becomes a bare 500: its text, which can name files, queries and
	// addresses, goes to the log rather than to whoever made the request.
	// One whose client went away is no fault of the server's: it is logged
	// at debug level and answered 499.
	huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
		if status >= http.StatusInternalServerError && len(errs) > 0 {
			path, reqID, reqCtx := slog.StringValue(""), "", context.Background()
			if ctx != nil {
				u := ctx.URL()
				reqCtx = ctx.Context()
				path, reqID = routeOf(reqCtx, ctx.Method(), u.Path).value(), middleware.GetReqID(reqCtx)
			}
			if clientGone(reqCtx, msg, errs) {
				slog.DebugContext(reqCtx, "request ended by its client", "path", path, "err", errors.Join(errs...), "req_id", reqID)
				status, msg = statusClientClosedRequest, "client closed request"
			} else {
				slog.ErrorContext(reqCtx, "request failed", logline.CodeKey, logline.CodeAnswerWhy, "path", path, "err", errors.Join(errs...), "req_id", reqID)
			}
			errs = nil
		}
		// A request that carried an AI key is refused without the values
		// quoted back from it (ai_keys.go).
		return huma.NewError(status, msg, withoutKeyValues(ctx, errs)...)
	}
}

// New builds the router with the API mounted. The caller may attach more
// handlers (such as the embedded web UI) to the returned mux.
func New(deps Deps) (*chi.Mux, huma.API) {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.Net == nil {
		deps.Net = netguard.Default()
	}
	if deps.handedSubtitles == nil {
		deps.handedSubtitles = newHandedSubtitles()
	}
	if deps.OnlineSubtitles != nil {
		deps.OnlineSubtitles.OnForget(deps.handedSubtitles.forget)
	}
	if deps.automaticSubtitles == nil {
		deps.automaticSubtitles = newAutomaticSubtitlePlays()
	}
	if deps.Watch == nil && deps.Queries != nil {
		deps.Watch = watchstate.New(deps.Queries, deps.Bus)
	}
	if deps.Offline == nil {
		deps.Offline = offline.NewTransfers(nil)
	}
	if deps.Access == nil && deps.Queries != nil && deps.Conn != nil {
		deps.Access = access.New(deps.Queries, deps.Conn, deps.Log)
	}
	if deps.WebPush == nil && deps.Queries != nil && deps.Settings != nil {
		deps.WebPush = NewWebPush(WebPushOptions{Queries: deps.Queries, Settings: deps.Settings, Access: deps.Access, Log: deps.Log})
	}
	if deps.listsState == nil {
		deps.listsState = newListsState()
	}
	if deps.approvals == nil {
		deps.approvals = newApprovalSignIns()
	}
	if deps.undo == nil {
		deps.undo = newUndoStore()
	}
	if deps.deletes == nil {
		deps.deletes = &bulkDeletes{}
	}
	deps.AI.defaults()
	if deps.Lists == nil && deps.Queries != nil {
		deps.Lists = lists.New(lists.Options{Queries: deps.Queries, Conn: deps.Conn, TMDB: deps.TMDB, Bus: deps.Bus, Log: deps.Log, Changed: ListsChangedPublisher(deps.Bus)})
	}
	if deps.Ratings == nil && deps.Queries != nil && deps.Lists != nil {
		deps.Ratings = ratings.New(ratings.Options{Queries: deps.Queries, MDBList: deps.Lists.MDBList(), TMDB: deps.TMDB, Changed: RatingsChangedPublisher(deps.Bus), Fetched: RatingsFetchedPublisher(deps.Bus), Log: deps.Log})
		if err := deps.Ratings.Load(context.Background()); err != nil {
			deps.Log.Warn("could not read the review score settings", "err", err)
		}
	}
	if deps.Trailers == nil && deps.Queries != nil {
		deps.Trailers = trailers.New(deps.Queries, deps.TMDB, deps.Log, TrailersYouTube(context.Background(), deps.Settings))
	}
	if deps.Articles == nil {
		deps.Articles = sorting.NewArticles(SortSkipsArticles(context.Background(), deps.Settings))
	}
	if deps.LiveTV == nil && deps.Queries != nil && deps.Settings != nil {
		deps.LiveTV = livetv.New(deps.Queries, deps.Settings, nil)
	}
	if deps.Recordings == nil && deps.LiveTV != nil && deps.Queries != nil && deps.Settings != nil {
		deps.Recordings = dvr.New(deps.Queries, deps.Settings, deps.LiveTV, deps.LiveSessions, dvr.Options{Scanner: deps.Scanner, Bus: deps.Bus, Watch: deps.Watch})
	}
	r := chi.NewMux()
	routes := routeTable{}
	r.Use(middleware.RequestID)
	r.Use(noteRequest(deps.Auth == nil))
	r.Use(logPanics(deps.Log))
	r.Use(middleware.Recoverer)
	r.Use(deps.Net.Middleware)
	r.Use(resetStalledMedia(deps.Log, stalledMediaAfter))
	r.Use(apiCORS(deps.Cast))
	r.Use(sameOrigin(castTrusted(deps.Cast)))
	r.Use(securityHeaders(deps.HSTS, deps.Challenge, deps.Cast.Enabled && deps.Cast.AppID != "", deps.Trailers.YouTube))
	r.Use(requestLogger(deps.Log, routes))
	r.Use(adminAuditLogger(logline.In(deps.Log, logline.Scope{Part: logline.SignIn})))
	r.Use(compress)
	r.Use(withRequest)
	if deps.Auth != nil {
		var cast func(method, path string) bool
		if deps.Cast.Enabled {
			cast = castRoute
		}
		var refused func(context.Context, string) any
		if deps.Workers != nil {
			refused = deps.approvals.refused(deps)
		}
		r.Use(deps.Auth.Middleware(exemptPath, mediaPath, cast, offlineRoute, logRoute, refused))
		r.Use(noteKnown)
		r.Use(viewerMiddleware(deps))
	}
	if deps.Upload != nil {
		r.Use(uploadMiddleware(deps.Upload))
	}

	cfg := huma.DefaultConfig("WatchMyMedia API", deps.Version)
	cfg.OpenAPIPath = OpenAPIPath
	cfg.DocsPath = DocsPath
	cfg.SchemasPath = Prefix + "/schemas"
	cfg.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", schemaName)
	cfg.CreateHooks = nil // no $schema field injected into every response
	cfg.Transformers = append(cfg.Transformers, noteAnswer)
	// DefaultConfig hands out huma's package-wide format map: delete from
	// a copy, or two routers built at once race on it.
	cfg.Formats = maps.Clone(cfg.Formats)
	delete(cfg.Formats, "application/cbor")
	delete(cfg.Formats, "cbor")

	h := humachi.New(r, cfg)
	// Each part of the server registers its routes with a logger that names
	// it, and the request log takes a route's part from here too.
	in := func(p logline.Part, register func(Deps)) {
		d := deps
		d.Log = logline.In(deps.Log, logline.Scope{Part: p})
		register(d)
		routes.add(r, h, p)
	}
	in(logline.Everything, func(deps Deps) {
		registerSystem(h, deps)
		registerEvents(h, deps)
		registerServerLog(h, deps)
		registerWebPush(h, deps)
		registerShares(h, deps)
		registerUpdates(h, deps)
		registerAI(h, r, deps)
	})
	in(logline.SignIn, func(deps Deps) {
		registerAuth(h, deps)
		registerFeaturesSeen(h, deps)
		registerLimits(h, deps)
		registerPasskeys(h, deps)
		registerRestoreKeys(h, deps)
		registerPairing(h, deps)
	})
	in(logline.Playback, func(deps Deps) {
		registerCast(h, deps)
		registerWatch(h, deps)
		registerBulkWatch(h, deps)
		registerPreferences(h, deps)
		registerSegments(h, deps)
		registerShowTracks(h, deps)
		registerPlayback(h, r, deps)
		registerSubtitles(h, deps)
		registerSubtitleTiming(h, deps)
		registerSubtitleSync(h, deps)
		registerPlans(h, deps)
		registerActivity(h, deps)
		registerActivityDevices(h, deps)
		registerActivityTitles(h, deps)
		registerActivityLiveTV(h, deps)
		registerTrickplay(h, r, deps)
		registerOffline(h, r, deps)
	})
	in(logline.LiveTV, func(deps Deps) {
		registerLiveTV(h, deps)
		registerLiveTVSessions(h, r, deps)
		registerLiveTVGuide(h, r, deps)
		registerLiveTVPersonal(h, deps)
		registerLiveTVRecordings(h, deps)
	})
	in(logline.Workers, func(deps Deps) { registerWorkers(h, deps) })
	in(logline.Library, func(deps Deps) {
		registerSearch(h, deps)
		registerLibraries(h, deps)
		registerLibraryFolders(h, deps)
		registerFiles(h, deps)
		registerUnmatched(h, deps)
		registerRematch(h, deps)
		registerIgnore(h, deps)
		registerSeasonLineUps(h, deps)
		registerBrowse(h, deps)
		registerRows(h, deps)
		registerScreenRows(h, deps)
		registerFollows(h, deps)
		registerRelated(h, deps)
		registerRatings(h, deps)
		registerPeople(h, deps)
		registerCollections(h, deps)
		registerTitlesByTMDB(h, deps)
		registerMediaLists(h, deps)
		registerWatchlists(h, deps)
		registerBulkWatchlist(h, deps)
		registerRemovalCounts(h, deps)
		registerIntegrations(h, r, deps)
		registerPlex(h, deps)
		registerRequests(h, deps)
		registerDelete(h, deps)
		registerBulkDelete(h, deps)
		registerPosters(h, deps)
		registerSortTitles(h, deps)
		if deps.Images != nil {
			r.Get(Prefix+"/images/{size}/{file}", deps.Images.ServeHTTP)
		}
	})
	// After the library's, whose folders it also changes.
	in(logline.Everything, func(deps Deps) {
		registerSettings(h, r, deps)
		registerPlaces(h, deps)
	})
	return r, h
}

var (
	activityPkg     = reflect.TypeFor[activity.Item]().PkgPath()
	aiPkg           = reflect.TypeFor[ai.Status]().PkgPath()
	geoipPkg        = reflect.TypeFor[geoip.Place]().PkgPath()
	integrationsPkg = reflect.TypeFor[integrations.Connection]().PkgPath()
	trickplayPkg    = reflect.TypeFor[trickplay.Status]().PkgPath()
)

// integrationNames are the schema names of integrations types whose short
// names are too general for the one namespace.
var integrationNames = map[string]string{
	"Connection": "Integration",
	"Status":     "IntegrationStatus",
	"Webhook":    "IntegrationWebhook",
	"Details":    "IntegrationDetails",
	"RootFolder": "IntegrationRootFolder",
	"Target":     "RequestTarget",
	"Mapping":    "PathMapping",
	"Download":   "QueueDownload",
	"Request":    "MediaRequest",
}

// schemaName is huma's default, except that types from the activity package
// are prefixed Activity: their short names (Item, Device, MediaInfo) would
// collide with other packages' in the one OpenAPI namespace, and so are
// trickplay's (Status, Current, Ready) with Trickplay, the ai
// package's (Status, Share) with AI and geoip's (Place) with Address. Some
// integrations types are renamed for the same reason.
func schemaName(t reflect.Type, hint string) string {
	name := huma.DefaultSchemaNamer(t, hint)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.PkgPath() == reflect.TypeFor[livetv.Source]().PkgPath() || t.PkgPath() == reflect.TypeFor[hdhomerun.Device]().PkgPath() {
		return "LiveTV" + name
	}
	if t.PkgPath() == reflect.TypeFor[dvr.Recording]().PkgPath() {
		switch name {
		case "Settings":
			return "LiveTVRecordingSettings"
		case "Create":
			return "LiveTVRecordingCreate"
		case "Manual":
			return "LiveTVRecordingManual"
		case "Update":
			return "LiveTVRecordingUpdate"
		case "UpdateRule":
			return "LiveTVRecordingRuleUpdate"
		default:
			return "LiveTV" + name
		}
	}
	if t.PkgPath() == reflect.TypeFor[guide.Status]().PkgPath() {
		return "LiveTVGuide" + name
	}
	if t.PkgPath() == aiPkg && !strings.HasPrefix(name, "AI") {
		return "AI" + name
	}
	if t.PkgPath() == geoipPkg {
		return "Address" + name
	}
	if t.PkgPath() == activityPkg && !strings.HasPrefix(name, "Activity") {
		return "Activity" + name
	}
	if t.PkgPath() == trickplayPkg && !strings.HasPrefix(name, "Trickplay") {
		return "Trickplay" + name
	}
	if t.PkgPath() == integrationsPkg {
		if n, ok := integrationNames[name]; ok {
			return n
		}
	}
	return name
}

// sameOrigin refuses POST, PUT, PATCH and DELETE requests that a browser
// makes on behalf of another site, including a sibling subdomain, which
// SameSite=Lax cookies do not stop (CSRF). Browsers say where a request
// comes from in Sec-Fetch-Site or Origin; native apps and scripts send
// neither and are not affected. Four kinds of request from another origin
// may write, since none can act with the browser's own sign-in:
//   - from trusted origins (Cast receiver pages): they get no cookies,
//     since CORS never allows credentials, and act with the cast token they
//     were given;
//   - with an Authorization: Bearer token, as the packaged TV apps send
//     from file:// pages: such a request is
//     authenticated by that token alone, never the cookie (auth.TokenFrom),
//     and a browser sends the header only when a page's own script sets
//     it, with a token the page already holds. Other schemes, such as the
//     Basic sign-in a browser repeats for a proxy, are checked as usual.
//     So is a bearer on a route that needs no sign-in (exemptPath), which
//     takes any bearer and is signed in by none: a page elsewhere doesn't
//     get to try a password or set the server up by adding one;
//   - starting and claiming a pairing, which carry no credentials; starts
//     from another site's page count apart from the address's own
//     (fromOtherSitesPage), so such a page can't use up its visitors';
//   - a password sign-in from a packaged TV app's page
//     (packagedPasswordSignIn), which no web page can send.
func sameOrigin(trusted []string) func(http.Handler) http.Handler {
	p := http.NewCrossOriginProtection()
	for _, o := range trusted {
		if err := p.AddTrustedOrigin(o); err != nil {
			slog.Warn("cast receiver origin ignored", "origin", o, "err", err)
		}
	}
	p.AddInsecureBypassPattern(http.MethodPost + " " + pairStartPath)
	p.AddInsecureBypassPattern(http.MethodPost + " " + pairClaimPath)
	p.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"type": crossOriginRefusedType, "title": "Forbidden", "status": http.StatusForbidden, "detail": "cross-origin request refused"})
	}))
	return func(next http.Handler) http.Handler {
		checked := p.Handler(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if token, ok := auth.BearerToken(r); ok && token != "" && !exemptPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			if packagedPasswordSignIn(r) {
				next.ServeHTTP(w, r)
				return
			}
			checked.ServeHTTP(w, r)
		})
	}
}

// packagedPasswordSignIn reports whether r is a password sign-in that a
// packaged TV app's page sent, which signs in with nothing the browser
// holds: a JSON body (jsonBody), with Origin: file:// (packagedAppOrigin),
// an origin no site has, or with no Origin at all (packagedPageWrite).
//
// To a server at a plain http address the same page sends neither Origin
// nor Sec-Fetch-Site (browsers send Sec-Fetch-* only to https and loopback
// addresses), which CrossOriginProtection lets through by itself, whatever
// the body.
// A page that gives its origin as null (opaqueOrigin) is still refused,
// whatever it says it is: a frame on any site sends that too, and the TV
// app's User-Agent (tvAppAgent) is not enough to let a site's frame try
// passwords from its visitors' addresses.
func packagedPasswordSignIn(r *http.Request) bool {
	if r.Method != http.MethodPost || r.URL.Path != loginPath {
		return false
	}
	origin := r.Header["Origin"]
	return packagedPageWrite(r) || jsonBody(r) && len(origin) == 1 && origin[0] == packagedAppOrigin
}

// packagedPageWrite reports whether r is a write as the LG app's page
// sends it from webOS, a JSON body with no Origin. In LG's webOS TV
// Simulator that page sends no Origin, with Sec-Fetch-Site: cross-site, to
// a server at an https or loopback address, which CrossOriginProtection
// takes for another site's page. No site's page can send it:
//   - a browser puts Origin on every request a page makes to another
//     origin that isn't a GET or a HEAD, as "null" if nothing else;
//   - where something takes that header away (a proxy that clears it, a
//     privacy extension, a browser set not to send it), the page still
//     can't send Content-Type: application/json to another origin without
//     a preflight, which apiCORS answers only for the packaged apps' and
//     the Cast receivers' origins. Without one a page sends no content
//     type (a fetch with mode no-cors), text/plain or a form's, and huma
//     reads a body with no content type as JSON: so the type is checked.
func packagedPageWrite(r *http.Request) bool {
	_, sent := r.Header["Origin"]
	return !sent && jsonBody(r)
}

// jsonBody reports whether r says its body is JSON, by one Content-Type
// whose media type is application/json, with any parameters (charset).
func jsonBody(r *http.Request) bool {
	ct := r.Header.Values("Content-Type")
	if len(ct) != 1 {
		return false
	}
	media, _, err := mime.ParseMediaType(ct[0])
	return err == nil && media == "application/json"
}

// packagedAppOrigin is the origin of the packaged TV apps' pages: Samsung's
// Tizen apps load from file:// inside the TV. No web page has it, unlike
// opaqueOrigin.
const packagedAppOrigin = "file://"

// opaqueOrigin is what a page with no origin of its own sends. The TV app
// is such a page inside a WebView that loads it from the app's package, as
// Fire TV's Vega does; so is a sandboxed frame on any site, and a page
// opened from a disk, in the browser of someone on the server's network.
// Origin alone doesn't tell them apart; tvAppAgent does.
const opaqueOrigin = "null"

// tvAppAgent is how the TV app's shell names itself in the User-Agent of a
// WebView that gives its page no origin, as a product token with its
// version (WatchMyMediaTV/3.4.0). A page can't send it for a browser: a
// script that sets User-Agent needs a preflight to allow that header, which
// apiCORS never does, and the preflight itself carries the browser's own.
// What isn't a browser can send anything, and never needed CORS. With the
// mark, a frame on a site can't read a code it started and hand its visitor
// the link that approves it.
const tvAppAgent = "WatchMyMediaTV/"

// fromPackagedApp reports whether r comes from a packaged TV app's page.
func fromPackagedApp(r *http.Request) bool {
	switch r.Header.Get("Origin") {
	case packagedAppOrigin:
		return true
	case opaqueOrigin:
		return strings.Contains(r.UserAgent(), tvAppAgent)
	}
	return false
}

// beforeCodeSignIn lists what a TV asks before it has a token: which
// server this is, and a sign-in by code, which hands a token only to
// whoever holds the code's secret once someone signed in approves it.
func beforeCodeSignIn(p string) bool {
	return p == Prefix+"/server" || p == pairStartPath || p == pairClaimPath
}

// packagedApp reports whether r is answered as a packaged TV app's. One
// whose page has no origin is answered only where a request has to bring a
// sign-in of its own, and on the routes a TV asks before it has one
// (beforeCodeSignIn). The other routes that need no sign-in stay as closed
// to it as they are to every site (a password sign-in, first-run setup, a
// passkey's or a restore key's sign-in), so that tvAppAgent is not all that
// stands between them and a frame on a site; sameOrigin refuses its writes
// there too.
func packagedApp(r *http.Request) bool {
	if !fromPackagedApp(r) {
		return false
	}
	p := r.URL.Path
	return r.Header.Get("Origin") == packagedAppOrigin || !exemptPath(p) || beforeCodeSignIn(p)
}

// corsPolicy is what one kind of page on another origin may send.
type corsPolicy struct{ methods, headers string }

var (
	// Cast receiver pages call the playback routes with a cast token.
	receiverCORS = corsPolicy{"GET, HEAD, POST, PUT, DELETE", "Authorization, Content-Type, Range"}
	// The packaged TV apps call the API with their device's token.
	packagedAppCORS = corsPolicy{"GET, POST, PUT, PATCH, DELETE", "Authorization, Content-Type"}
	// Anyone may fetch media, whose token rides in the URL.
	mediaCORS = corsPolicy{"GET, HEAD", "Range"}
)

// apiCORS lets pages on other origins use the API, never with cookies: no
// reply allows credentials, so a page acts only with a token it holds.
//   - Cast receiver pages, when casting is on, get the playback routes with
//     an Authorization header.
//   - The packaged TV apps (packagedAppOrigin) get every route, whether
//     casting is on or not: the API with their device's token, and media
//     (subtitles they fetch to draw themselves) as anyone does. One
//     whose page has no origin (opaqueOrigin with tvAppAgent) gets the
//     same except on the routes that need no sign-in, where it gets only a
//     TV's first questions (packagedApp).
//   - Anyone gets media routes when casting is on. Cast devices fetch HLS
//     and subtitles with XHR, which needs this even for Google's own
//     receivers. A route that needs no sign-in is not media here, whatever
//     its path: the menu bar app's status, which says who is playing what,
//     was readable by any site open on the server's own machine.
func apiCORS(c CastOptions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path
			if !strings.HasPrefix(p, Prefix+"/") {
				next.ServeHTTP(w, r)
				return
			}
			media := mediaPath(p) && !exemptPath(p)
			origin := r.Header.Get("Origin")
			h := w.Header()
			if c.Enabled && media {
				// The receiver measures completed segment transfers in its own
				// PerformanceResourceTiming. Media still requires its normal token.
				h.Set("Timing-Allow-Origin", "*")
			}
			h.Add("Vary", "Origin")
			if origin == opaqueOrigin {
				// What it is told depends on who it says it is.
				h.Add("Vary", "User-Agent")
			}
			var allow string
			var policy corsPolicy
			switch {
			case c.Enabled && origin != "" && slices.Contains(c.ReceiverOrigins, origin):
				allow, policy = origin, receiverCORS
			case packagedApp(r) && media:
				allow, policy = origin, mediaCORS
			case packagedApp(r):
				allow, policy = origin, packagedAppCORS
			case c.Enabled && media:
				allow, policy = "*", mediaCORS
			default:
				next.ServeHTTP(w, r)
				return
			}
			h.Set("Access-Control-Allow-Origin", allow)
			h.Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Set("Access-Control-Allow-Methods", policy.methods)
				h.Set("Access-Control-Allow-Headers", policy.headers)
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func castTrusted(c CastOptions) []string {
	if !c.Enabled {
		return nil
	}
	return c.ReceiverOrigins
}

// mediaRoute lists the routes players and downloaders fetch over and over.
func mediaRoute(p string) bool {
	_, download := offlineRoute(p)
	return liveMediaPath(p) || strings.HasPrefix(p, Prefix+"/playback/") || strings.HasSuffix(p, "/stream") || strings.HasPrefix(p, Prefix+"/images/") || strings.HasPrefix(p, art.Path) || isTrickplaySheet(p) || download
}

func clientIP(r *http.Request) string {
	if i, ok := netguard.From(r.Context()); ok && i.IP.IsValid() {
		return i.IP.String()
	}
	return r.RemoteAddr
}
