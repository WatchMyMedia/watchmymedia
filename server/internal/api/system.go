package api

import (
	"context"
	"net/http"
	"runtime"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/settings"
)

type Health struct {
	Status  string    `json:"status" enum:"ok" doc:"Overall server status."`
	Version string    `json:"version" example:"0.1.0" doc:"Server build version."`
	Time    time.Time `json:"time" doc:"Current server time in UTC."`
	// TMDBConfigured is false until an API key is set; matching is off until then.
	TMDBConfigured bool `json:"tmdbConfigured"`
}

type HealthOutput struct {
	Body Health
}

// APILevel goes up by one with every change native apps must know about.
// Apps refuse servers below the level they were built for and say so, rather
// than failing in odd ways. 1: device sign-in, pairing, sessions, discovery.
// 2: cast tokens and castAppId (apps offer casting only from this level).
// 3: Automatic quality (apps offer it only from this level; it is no reason
// to refuse an older server). 4: Profile.separateAudio, audio as its own VOD
// rendition (the Cast receiver asks for it from this level). 5: requests,
// problem reports and missing episodes' state (/api/requests, /api/problems,
// Episode.download and .request; apps offer them only from this level),
// including Seerr as the backend (RequestOptions.backend "seerr",
// Problem.seerrIssueId), which landed before level 5 shipped. 6: deleting
// from the apps (RequestOptions.delete; members may delete episodes and
// movies while Who can delete is everyone, /api/settings/deleting; apps
// offer Delete only from this level).
// 7: ItemList.genreCounts (optional aggregate counts for library filters).
// 8: Profile.hdrTypes and the dovi5, dovi7 and dovi8 video keys; HDR is
// copied only to a screen that shows it (for every profile), and Dolby
// Vision is kept only for its key, else sent as its base layer or
// transcoded. VideoPlan.dvProfile and
// Capabilities.doviToneMap. Apps send hdrTypes and the dovi keys, and offer
// hevc10 without an HDR display, only from this level: older servers
// reject hdrTypes and would copy HDR to a screen that was offered hevc10.
// 9: seek thumbnails (Decision.trickplay, GET /files/{id}/trickplay and its
// sheets, Settings.trickplay, trickplayEnabled, /trickplay; apps show
// thumbnails only when a decision carries them).
// 10: offline downloads (/api/offline, RequestOptions.offline,
// /api/settings/offline); apps offer Download only from this level.
// 11: Live TV source configuration and the separate live channel/session contract.
// 12: Library.lastScanError and lastScanErrorAt, why a library's last scan
// failed; apps explain an empty library with it.
// 13: Live TV listings: GET /live-tv/guide,
// LiveTVChannel.logoUrl, now and next, pictures at /live-tv/art/{id},
// /settings/live-tv/guide; capabilities.guide is true while any channel has
// listings. Apps show listings only from this level and with that flag.
// 14: casting Live TV: a cast token may start, keep
// and stop its sender's live sessions and fetch their HLS, and read
// /live-tv/channels, capabilities, guide and art; capabilities.cast says the
// account may. Senders offer a channel to a receiver only from this level,
// with that flag, and when the receiver says it plays live.
// 15: Live TV favourites, listings search and reminders:
// PUT and DELETE
// /live-tv/channels/{id}/favourite and LiveTVChannel.favourite, GET
// /live-tv/guide/search, /live-tv/reminders and Programme.reminder,
// Preferences.liveTVReminderMinutes, and the live.favourites.changed and
// live.reminders.changed events. Apps offer them only from this level.
// 16: admin hardware preferences (Settings.hwDevice and hardwareDiagnostics),
// explicit backend adapter selection and Capabilities.device. New reply fields
// are optional; clients that edit an adapter gate the new input on this level.
// ServerInfo.platform supplies server-side folder path examples.
// 17: optional admin Settings.hardwareAdapters inventory with separate native
// CUDA and DirectX ordinals. Clients retain default/manual selection when absent.
// 18: per-person Preferences.subtitles, Request.subtitleMode and
// Decision.subtitleId; POST /files/{id}/subtitles/automatic performs one
// opt-in exact-file subtitle download after the stream starts.
// 19: household DVR schedules, recording rules, tuner takeover warnings and growing playback.
// 20: movie trailers: MovieDetail.trailers on
// getMovie, best first, and Settings.trailersYouTube. A trailer's source is
// a plain string, "youtube" (key) or "file" (fileId); apps play the first
// trailer whose source they know and skip the others.
// 21: audio languages: Preferences.audio.languages
// chooses the starting audio track of any play, cast, version list or hls
// download that names no audioIndex; SubtitlePreferences.foreignAudio turns
// subtitles on for audio the person doesn't follow; Profile.selectsAudioTrack
// keeps direct play for a track other than the file's default. Apps send the
// new request fields only from this level: older servers reject them.
// 22: rows people arrange and rows made from lists:
// getHome and getLibraryRows take arranged=true and send rows (ScreenRow:
// id, style, items, episodes or continue) in the person's order; the
// layout routes /me/rows/{screen} and /rows/defaults/{screen}; lists under
// /lists and /list-sources; Settings.listsMdblistConfigured; the
// rows.changed and lists.changed events. Row styles, list source kinds and
// row link kinds are plain strings: apps skip what they don't know.
// 23: optional Now playing preparation ranges and admin playback cache
// telemetry. Clients may display them when present; older replies omit them.
// 24: opt-in Automatic recovery, fresh transfer age and acknowledged quality
// switch generations. Older clients keep their step-down-only contract.
// 25: optional Live TV device profiles and output mode/reason. Older clients
// continue the fixed H.264/AAC conversion; clients send a live profile only
// from this level to opt into compatible copy, remux or audio conversion.
// 26: opt-in Live TV Automatic, fresh measurements and acknowledged output
// generations. Fixed-quality clients keep the same session and heartbeat.
// 27: opt-in adaptive HLS families and observed rendition measurements.
// Servers keep experimental family creation disabled unless configured.
// 28: playback starts sooner: the decision
// from startPlayback and startLiveTVRecordingPlayback carries mediaToken,
// what createMediaToken would give the same request, when it signed in
// with a session; getLiveTVSession takes waitMs (at most 10000) and
// replies once a starting session plays, fails or stops; and Live TV's
// capabilities and channel list carry an ETag and answer 304. Clients read
// mediaToken when present and else ask createMediaToken; they send waitMs
// only from this level, as older servers reply at once.
// 29: following shows: PUT and DELETE
// /shows/{id}/follow and ShowDetail.following; GET /me/follows and DELETE
// /me/follows/{tmdbId}, by TMDB id, so a show that left the library can
// still be removed; GET /me/new-episodes?after=<cursor>, the arrivals a
// device notifies about, grouped by show, with a cursor the device keeps;
// the follows.changed event to the person's own devices; and Home's built-in
// row followed ("New from shows you follow", style episode). Apps offer
// Notify me only from this level.
// 30: related titles: GET /movies/{id}/related and
// GET /shows/{id}/related, the rows at the end of a movie's or a show's
// page as ScreenRows (collection, movies only, then similar, More like
// this). Apps ask for them, and draw the rows, only from this level.
// 31: converted audio keeps lossless and surround: a track
// the device can't take is converted to FLAC, E-AC-3 or AC-3 where the
// profile lists them, not only AAC, so decision.audio.codec may be flac,
// eac3 or ac3 with copy false; Profile.maxPcmChannels, the channels the
// output takes as PCM; and pcm is copied only in direct play. Apps send
// maxPcmChannels and list pcm only from this level.
// 32: packaged TV apps (Samsung) can pair and send
// bearer requests from another origin: starting and claiming a pairing,
// and any request with Authorization: Bearer, pass the cross-origin check;
// a bearer request is signed in by its token alone, never by the cookie;
// and the API answers CORS for the origin file://, without credentials.
// The TV apps ask people to update their server below this level.
// 33: watchlists, the movies and shows a person means to watch:
// /me/watchlists (list, create, rename and the Remove titles once watched
// switch, delete), saving to and removing from one by TMDB id, and
// /me/watchlist/titles for the Watchlist button (saveToOnlyWatchlist, whose
// 409 carries the watchlists for the picker, and removeFromWatchlists).
// A watchlist is a list of source kind watchlist, so its rows and page are a
// list's, and older apps draw them; deleteMediaList deletes one, and the
// other list operations refuse it. MovieDetail.watchlists,
// ShowDetail.watchlists, BrowseItem.tmdbId and .watchlisted,
// MediaListEntry.watchlisted and .addedAt, Requestable.watchlisted,
// MediaList.removeWatched, and listMediaListEntries' sort and mediaType.
// Apps offer saving only from this level.
// 34: what the redesigned pages show. The people behind the cast:
// Credit.personId (TMDB's person ID; absent until a title matched before
// is fetched again), MovieDetail.crew and ShowDetail.crew, and
// GET /people/{personId} (getPerson), a person's titles in the library
// with the part played. Cards: BrowseItem.unwatchedCount, .newEpisodeCount,
// .seasonCount and .added; EpisodeCard.runtimeMin; HomeHero.showTitle,
// .episodeNumber, .airDate and .runtimeMin; search's Movie.watched and
// .progress, Show.watched, .unwatchedCount and .seasonCount, and
// SearchEpisode.runtimeMin and .progress. Libraries: ItemTotals.unwatched,
// .inProgress, .newEpisodes, .following and .addedThisMonth;
// listLibraryItems' filters, order, contentRating and collection, and the
// filter values inProgress and following; ItemFacets.contentRatings and
// ItemList.contentRatingCounts; GET /libraries/{id}/collections and
// /libraries/{id}/collections/{collectionId}, whose missing films can be
// requested; MovieDetail.collection. Continue watching: PUT and DELETE
// /watch/{type}/{id}/hidden, ContinueItem.contentRating and .overview.
// Playback: planPlayback's tracks and PlaybackPlan.audioTracks and
// .subtitles, MovieTrailer.kind, a show's sound and subtitles (PUT and
// DELETE /shows/{id}/tracks, ShowDetail.tracks) and
// Preferences.hideSpoilers. Recordings: LiveTVRecording.kind, .year, .new,
// .repeat, .categories, .progress, .watched and .nextAiring;
// LiveTVConflictRef.repeat and .nextAiring; LiveTVRecordings.counts,
// .reserveBytes and .totalBytes. Statistics and files:
// ActivityCards.conversions, ActivityPeak.converted,
// ActivityUserDetail.firstPlayAt, ActivityDeviceSummary.network,
// OfflineTransfer.ip, and listLibraryFiles' q and probe=failed with
// MediaFileList.unreadable and MediaFile.title, .year and .episode.
// Titles on several servers, for apps that show one card for a title more
// than one server has: GET /movies?tmdbId= and /shows?tmdbId=
// (findMoviesByTMDB, findShowsByTMDB), ContinueItem.tmdbId,
// EpisodeCard.showTmdbId and SearchEpisode.showTmdbId.
// 35: dialogue and subtitles. Preferences.audio.dialogueBoost and
// .reduceLoudSounds (off, medium, high), which the server applies to the
// sound of every play of the person's but downloads, converting sound it
// would have copied (AudioPlan.effects says what it applied, and Live TV
// follows them); Preferences.subtitles.size (smaller, normal, larger,
// largest), which the apps apply. Subtitle timing per person and track:
// PUT and DELETE /files/{id}/subtitles/{track}/timing (setSubtitleTiming,
// deleteSubtitleTiming), with everyone for admins, and
// SubtitleTrack.timingMs, .timingShared and .timingApplied, the last for a
// track burned in with its timing.
// 36: passkeys, as one more way to sign in in a browser. ServerInfo.passkeys
// and AuthStatus.passkeys say the address the request came to has some, so
// apps offer to sign in through the server's own page, where they work;
// AuthStatus.passkeysHere, .confirmedUntil and .confirmedWith; the passkey
// ceremonies (startPasskeySignIn, finishPasskeySignIn, startPasskey,
// addPasskey, startPasskeyConfirm, confirmPasskey), listPasskeys,
// renamePasskey, removePasskey and removeUserPasskeys; changePassword's
// current is optional after confirmPasskey; resetUserPassword's
// removePasskeys; Account.passkeys. Sign-in protection can also be Google
// reCAPTCHA's "I'm not a robot" checkbox in place of Cloudflare Turnstile,
// one at a time: ServerInfo.turnstile still means a check is on, whichever
// it is, so released apps keep signing in by pairing, and
// ServerInfo.challenge names it; AuthStatus.challenge (provider, siteKey),
// with turnstileSiteKey set only for Turnstile; challengeToken on login and
// setup, beside turnstileToken; Settings.challenge (with Google's monthly
// count and whether it is used up), the challenge update of updateSettings,
// which switches the check, and checkChallenge. 37 lets a library hold
// several folders: Library.folders (each with its scan time, scan error and
// watch status, and its file count with listLibraries' folderCounts), with
// Library.path the first; addLibraryFolder, removeLibraryFolder and
// getLibraryFolderRemoval; planLibraryFolderMove and moveLibraryFolders,
// which move folders between libraries and so combine libraries of one
// type, a title both have becoming one; and ScanFailed.folder. A file's
// relativePath is from the folder it is in. 38 lets an admin limit what a
// person can watch by folder, quality, rating and title by name:
// getUserLimits, checkUserLimits, saveUserLimits, removeUserLimits and
// setUserLimitTitle; Account.limits in listUsers; createUser's limits;
// getMovieViewers and getShowViewers; the X-View-As header on an admin's
// reads; and User.maxQuality on getMe and the auth status, the highest
// quality the person can play. A title outside someone's limits is absent
// for them on every route, and their Live TV follows their own switch.
// 39: titles can sort with a leading The, A or An. Settings.sortSkipArticles
// and updateSettings' sortSkipArticles switch it for the whole server (on,
// leaving them out, by default), and saving a change sends library.changed
// with no library. BrowseItem.sortTitle says what a title sorts as, and a
// library's items always carry it, so apps that merge several servers'
// grids compare titles as each server did. 40: Continue watching offers
// the next episode of each show the person is watching, for an app that
// asks with nextUp=true on getHome or listContinueWatching: one item a
// show, the next episode marked ContinueItem.next (positionMs 0), and
// ContinueItem.isNew. hideFromContinueWatching on such an episode takes the
// show off the row until one of its episodes is played, and
// showInContinueWatching puts it back. 41: each row of titles on Home and
// on a library's screen can be drawn as posters or wide cards, chosen per
// person and by admins for the household: RowPlacement.style on
// updateRowLayout and updateDefaultRowLayout (left out, the saved style
// stays), RowLayoutEntry.styles and .defaultStyle, and ScreenRow.style
// following the choice. Home's built-in titles put what the row holds first
// (Movies · Recently added), for the bold part of the heading. 42: a Live
// TV channel change is one request: startLiveTV's replaces names the
// sign-in's session being left. With a tuner and a conversion free, the old
// session plays on until the player reads the new one, and
// LiveTVSessionView.replacing names it meanwhile; otherwise it ends first.
// 43: review scores beside TMDB's, from MDBList with the admin's key while
// Settings.ratingsEnabled is on: MovieDetail.ratings and ShowDetail.ratings,
// the chosen scores in the admin's order (Settings.ratingsSources), each
// worded by the server; BrowseItem.leadRating, and Movie and Show's on
// search results, for where one score is shown; MovieDetail.ratingVotes and
// ShowDetail.ratingVotes, TMDB's vote count; getRatingSources for Settings,
// and refreshMovieRatings and refreshShowRatings for admins. 44: AI
// features, off until an admin turns them on, on a key the admin or each
// person enters. getAI, and user.ai on getMe and getAuthStatus while they
// are on, say which features the signed-in person has and why not; an app
// shows a feature's entry point only when it is available there. A person's
// own key and switches (getMyAI and the /me/ai routes) and, for admins, the
// server's key, switches, people, limit and use (getServerAI and the
// /settings/ai routes, getUserAI, setUserAI). For admins: the record of
// match changes and its undo, the server's checks of matched files, the
// evidence for a file or folder, Find matches and its proposals, and a
// play's log lines with explainPlay. For everyone the admin allows:
// askLibrary and filterLibrary, with listLibraryItems' filters by length,
// cast, several genres, a range of years and filter watched; a show's recap
// (getShowRecap, makeShowRecap, reportShowRecap); Tonight (getTonight,
// setTonight, ScreenRow.tonight and BrowseItem.reason); and askAboutScene
// with the frame its answer is about. Events ai.changed, match.run.changed,
// recap.changed and tonight.changed. A feature the person can't use is
// refused with problem type ai-unavailable; a call that failed is in the
// reply as a failure; and an operation the server declares without doing it
// yet answers 501 with problem type not-built. 45: Decision.chapters, where
// a file's chapters start and their names where the file gives real ones,
// on a play's decision and a download's, for marks on the scrubber; and
// Web Push, which the server sends itself, for new episodes of followed
// shows reaching a browser with no tab open: getWebPushKey (the VAPID
// public key to subscribe with), and addWebPushSubscription,
// listWebPushSubscriptions and removeWebPushSubscription for the signed-in
// person's browsers, with problem types push-endpoint and push-limit. 46:
// restore keys, which sign the Android app in again on a new phone from
// the key it kept in the old one's backups: startRestoreKeyEnrolment and
// enrolRestoreKey from the app's device sign-in, startRestoreKeySignIn and
// restoreKeySignIn with no sign-in, removeRestoreKey and Session.restoreKey
// in the list of devices, restoreKeys on getServer, getAuthStatus and
// Settings (the admin's switch), and problem types restore-keys-off,
// restore-key-device-only, restore-key-ceremony-gone, restore-key-taken,
// restore-key-invalid, restore-key-unknown and restore-key-refused. 47:
// transcoding workers, other machines on the local network converting the
// server's plays, for admins: getWorkers (this server, the workers, the
// keys and the placement, and addresses to offer), getWorker,
// updateWorker, testWorker, removeWorker, setWorkerPlacement,
// makeWorkerKey and writeWorkerFile (a key, once, and the file that starts
// a worker with it), revokeWorkerKey, problem types worker-address,
// worker-joined, worker-key-configured and placement-configured; and on
// getActivity for admins, Transcode.machine and Transcode.reads (the
// worker converting a play, and how it reads the file),
// TranscoderLoad.workers and TranscoderLoad.serverTakesPlays. 48: workers
// that join by asking, for admins: getWorkerRequests, approveWorkerRequest
// (with the code the admin types; wrong-code), grantWorkerRequest and
// cancelWorkerGrant (an approval the machine's own app finishes),
// turnAwayWorkerRequest and liftWorkerHold, requests, turnedAway and commands
// (with the update lines) on getWorkers, install, system, ownKey and
// duplicateFrom on a worker, name on updateWorker (renaming), removeWorker
// revoking a worker's own key, the workers.changed event, and forApproval
// on login and finishPasskeySignIn, a browser's sign-in that ends with the
// machine's request (approval-ended, approval-needs-admin), which
// getAuthStatus names (forApproval) and whose ended cookie is told how the
// request ended (approval-ended's 401 and its outcome), and request on a
// worker approved from one. 49: the address that reaches the server from
// anywhere, for admins: Settings.outsideAddress and updateSettings'
// outsideAddress, which the links people are sent to sign in with use; and
// the web page those links open, /connect, which hands an app this server's
// address and the person's name (watchmymedia://connect?address=…&name=…).
// 50: a packaged TV app whose page has no origin (Origin: null, as inside
// Fire TV's Vega WebView) and whose User-Agent names it (WatchMyMediaTV/
// and its version) is answered as one at file:// is, for the API with its
// device's token, media, getServer and a sign-in by code (startPairing,
// claimPairing); a password sign-in from such a page is refused, as from
// any site's. 51: while an admin has detailed logging on for playback or Live
// TV, the server asks a player's app for what its player saw. The answers to
// reportProgress, reportLiveTVRecordingProgress and heartbeatLiveTV have
// wants, and with events in it the app's next reports carry events
// (PlayerEvent): the first picture, waits, jumps, changes of quality, errors
// and changes of track. An app that wasn't asked sends none, as a server
// below this level refuses a report that has them. 52: several titles at
// once. bulkWatch marks movies, shows and episodes watched or not, or hides
// them, in one change, or marks an episode and every one before it
// (through), and undoBulkWatch takes it back for a minute after;
// bulkWatchlist adds or removes several titles of a watchlist, with its own
// undo; setUserLimitTitles changes several of a person's title limits in one
// save; and admins delete several movies, shows, episodes and recordings in
// one run in the background (previewBulkDelete, startBulkDelete,
// getBulkDelete, stopBulkDelete, and the delete.progress and delete.finished
// events). A run deletes only what the preview its check names said goes
// (the preview's check, sent back with the start; delete-unchecked without
// a good one), and leaves out the titles of an app that failed then, or a
// title whose own call failed (leftOut). A start that would delete nothing
// is refused (delete-nothing). A server below this level answers these
// routes 404.
// 53: setting the server up and Setup & features. For admins:
// Settings.householdLanguages and updateSettings' householdLanguages (the
// languages of everyone who has saved none of their own, or saved an empty
// list, which getPreferences then gives them, marked
// languagesFromHousehold, with subtitles for foreign audio on until they
// choose; where the subtitle search's own languages start; and how many
// accounts there are and how many play with them), Settings.setupPutAway
// and updateSettings' setupPutAway (the basics put away for now),
// Settings.away and updateSettings' awayAnswer (what setup was told about
// watching away from home, and whether anyone reached the server from
// outside in 30 days), featuresSeen on getMe and getAuthStatus with
// markFeaturesSeen (what of the features an admin has seen, and when they
// put away Home's steps of setup), getUpdateStatus' currentNotes (this
// release's notes) and checkOutsideAddress (whether an address reaches
// this server, which asks for the password away from home).
// 54: subtitles from outside the video with their timing put right.
// SubtitleTrack.timingFixed says the track's URL serves the server's
// corrected copy, and that URL names it (v), so a track fetched again during
// a play is the same one; an app keeps the URL as it is given. Saving a
// timing may name the version it was made on the same way (v on
// setSubtitleTiming and deleteSubtitleTiming); without it the timing is for
// the version last handed to the person. For admins: canFixTiming on a
// track, fixSubtitleTiming (check it now) and useSubtitleTiming (the
// original or the corrected timing for everyone), refused with
// fix-timing-off while Settings.subtitles.fixTiming, which updateSettings
// saves, is off. searchSubtitles gives each result's fps and the file's
// (fileFps), and lists results made for the file's frame rate first after an
// exact match.
const APILevel = 54

// ServerInfo identifies the server to apps before anyone signs in.
type ServerInfo struct {
	Platform      string `json:"platform,omitempty" required:"false" doc:"Server operating system, such as windows, darwin or linux. Used for server-side folder path examples; absent on older servers."`
	Host          string `json:"host,omitempty" required:"false" doc:"The platform a container install runs on, when the server can tell: unraid. Settings word updates and GPU setup for it. Absent otherwise and on older servers."`
	Install       string `json:"install,omitempty" required:"false" doc:"How the server was installed: macos-app, windows-app, docker, deb, rpm or binary. The web words folder permissions and GPU setup for it. A plain string: ignore values you don't know. Absent on older servers."`
	ID            string `json:"id" doc:"Stable random ID; apps remember servers by it, not by address."`
	Name          string `json:"name" doc:"Shown in apps' server lists; set under Settings."`
	Version       string `json:"version"`
	APILevel      int    `json:"apiLevel" doc:"Apps compare this with the level they need."`
	SetupRequired bool   `json:"setupRequired" doc:"No account exists yet; finish setup in a browser."`
	Turnstile     bool   `json:"turnstile" doc:"Password sign-in needs a check that only the web page can show (sign-in protection: Cloudflare Turnstile or Google reCAPTCHA, whichever is on): sign in by pairing instead (/auth/pair, opening linkPath in a browser on a phone)."`
	Challenge     string `json:"challenge,omitempty" required:"false" doc:"Which check turnstile is: turnstile or recaptcha. A plain string; ignore values you don't know. Absent while sign-in protection is off, and on older servers."`
	Casting       bool   `json:"casting" required:"false" doc:"The server issues cast tokens (POST /auth/cast-token), so apps may offer casting."`
	CastAppID     string `json:"castAppId,omitempty" doc:"The Google Cast receiver application the web UI launches; absent when it shows no Cast button."`
	Passkeys      bool   `json:"passkeys,omitempty" required:"false" doc:"Someone has a passkey for the address this request came to. Passkeys work in a browser only, so apps offer to sign in through the server's own page (/auth/pair, opening linkPath), where a passkey or the password works. Absent on older servers and while passkeys are off."`
	RestoreKeys   bool   `json:"restoreKeys,omitempty" required:"false" doc:"A new phone whose app came back from a backup with its restore key may sign in with it (startRestoreKeySignIn, restoreKeySignIn): an admin's switch, on by default. Absent while it is off, and on servers below API level 46."`
}

type ServerInfoOutput struct{ Body ServerInfo }

func registerSystem(h huma.API, deps Deps) {
	huma.Register(h, oftenAsked(huma.Operation{
		OperationID: "getHealth",
		Method:      http.MethodGet,
		Path:        Prefix + "/health",
		Summary:     "Health check",
		Tags:        []string{"system"},
	}), func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
		return &HealthOutput{Body: Health{
			Status:         "ok",
			Version:        deps.Version,
			Time:           time.Now().UTC(),
			TMDBConfigured: deps.Matcher != nil && deps.Matcher.Configured(),
		}}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getServer",
		Method:      http.MethodGet,
		Path:        Prefix + "/server",
		Summary:     "Which server this is",
		Description: "No sign-in needed. Apps call it when a server is found on the network or typed in, to show its name and check its API level.",
		Tags:        []string{"system"},
	}, func(ctx context.Context, _ *struct{}) (*ServerInfoOutput, error) {
		out := &ServerInfoOutput{Body: ServerInfo{Platform: runtime.GOOS, Host: deps.Host, Version: deps.Version, APILevel: APILevel, Name: settings.DefaultServerName()}}
		if deps.Updates != nil {
			out.Body.Install = deps.Updates.Install
		}
		if deps.Settings != nil {
			id, err := deps.Settings.ServerID(ctx)
			if err != nil {
				return nil, err
			}
			out.Body.ID, out.Body.Name = id, deps.Settings.ServerName(ctx)
		}
		if deps.Auth != nil {
			need, err := deps.Auth.SetupRequired(ctx)
			if err != nil {
				return nil, err
			}
			out.Body.SetupRequired = need
		}
		if p, _ := deps.Challenge.On(); p != nil {
			out.Body.Turnstile, out.Body.Challenge = true, p.Name()
		}
		if deps.Auth != nil {
			out.Body.Passkeys = deps.Auth.SiteHasPasskeys(ctx, passkeyHost(ctx, deps))
			out.Body.RestoreKeys = deps.Auth.RestoreKeysOn()
		}
		if deps.Cast.Enabled {
			out.Body.Casting, out.Body.CastAppID = true, deps.Cast.AppID
		}
		return out, nil
	})
}
