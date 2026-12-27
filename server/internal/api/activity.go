package api

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/upload"
)

// ActivityConfig reads the Activity settings, with Tautulli's defaults.
func ActivityConfig(ctx context.Context, store *settings.Store) activity.Config {
	c := activity.DefaultConfig()
	if store == nil {
		return c
	}
	get := func(key, def string) string {
		v, _ := store.Get(ctx, key, def)
		return v
	}
	if n, err := strconv.Atoi(get(settings.KeyActivityMinPlay, "120")); err == nil && n >= 0 {
		c.MinPlay = time.Duration(n) * time.Second
	}
	c.Group = get(settings.KeyActivityGroup, "1") == "1"
	c.Household = get(settings.KeyActivityHousehold, "0") == "1"
	c.TrimStats = get(settings.KeyActivityTrimStats, "0") == "1"
	if n, err := strconv.Atoi(get(settings.KeyActivityRetention, "0")); err == nil && n >= 0 {
		c.RetentionDays = n
	}
	return c
}

// ActivitySettings is the Activity section of the settings page.
type ActivitySettings struct {
	MinPlaySeconds int  `json:"minPlaySeconds" minimum:"0" maximum:"3600" doc:"Plays shorter than this are not kept unless they reach the credits; 0 keeps every play."`
	GroupPlays     bool `json:"groupPlays" doc:"Join a play that picks up an unfinished one into the same history row."`
	RetentionDays  int  `json:"retentionDays" minimum:"0" maximum:"36500" doc:"Delete plays older than this many days; 0 keeps them."`
	TrimStats      bool `json:"trimStats" doc:"When trimming, drop the daily totals of those days too; off, statistics outlive history."`
	Household      bool `json:"household" doc:"Let everyone see what is playing now (not history or statistics)."`
}

func activitySettings(c activity.Config) ActivitySettings {
	return ActivitySettings{MinPlaySeconds: int(c.MinPlay / time.Second), GroupPlays: c.Group, RetentionDays: c.RetentionDays, TrimStats: c.TrimStats, Household: c.Household}
}

func saveActivitySettings(ctx context.Context, deps Deps, a ActivitySettings) error {
	flag := func(b bool) string {
		if b {
			return "1"
		}
		return "0"
	}
	for k, v := range map[string]string{
		settings.KeyActivityMinPlay:   strconv.Itoa(a.MinPlaySeconds),
		settings.KeyActivityGroup:     flag(a.GroupPlays),
		settings.KeyActivityRetention: strconv.Itoa(a.RetentionDays),
		settings.KeyActivityTrimStats: flag(a.TrimStats),
		settings.KeyActivityHousehold: flag(a.Household),
	} {
		if err := deps.Settings.Set(ctx, k, v); err != nil {
			return err
		}
	}
	if deps.Activity != nil {
		deps.Activity.SetConfig(ActivityConfig(ctx, deps.Settings))
	}
	return nil
}

// viewer is who asks for activity: admins see everyone's from any network,
// other users their own. Reading activity changes nothing, so unlike admin
// settings it does not need an admin network; stopping a play or deleting
// history still does (adminOp).
func viewer(ctx context.Context) (activity.Viewer, error) {
	u, err := currentUser(ctx)
	if err != nil {
		return activity.Viewer{}, err
	}
	// An admin seeing the server as someone else reads activity as that
	// person does.
	if as := access.SeenAs(ctx); as != 0 {
		return activity.Viewer{UserID: as}, nil
	}
	return activity.Viewer{UserID: u.ID, Admin: u.IsAdmin}, nil
}

// readsAsAdmin refuses anyone who isn't an admin reading activity as one.
func readsAsAdmin(ctx context.Context) error {
	v, err := viewer(ctx)
	if err != nil {
		return err
	}
	if !v.Admin {
		return huma.Error403Forbidden("admin only")
	}
	return nil
}

// nobody is a user id no account has: history and statistics scoped to it
// are empty.
const nobody = -1

// activityVisible narrows history and statistics to what the request's
// viewer can see: nil for someone without limits. Their plays of files
// matched to nothing count while they may still have the file.
func activityVisible(ctx context.Context, deps Deps) (*activity.Visible, error) {
	v := access.From(ctx)
	if !v.Limited() || deps.Activity == nil {
		return nil, nil
	}
	files, err := deps.Activity.PlayedFiles(ctx, v.UserID)
	if err != nil {
		return nil, err
	}
	out := &activity.Visible{UserID: v.UserID, Files: []int64{}}
	for _, id := range files {
		if fileSeenByID(ctx, deps, id) {
			out.Files = append(out.Files, id)
		}
	}
	return out, nil
}

// livePlaySeen reports whether the viewer may see a play running now: of
// a movie or episode they can see, or of a file (a trailer, or a file
// matched to nothing) they may have.
func livePlaySeen(ctx context.Context, deps Deps, p activity.LivePlay) bool {
	v := access.From(ctx)
	switch p.Item.Type {
	case "movie", "episode":
		return v.Title(p.Item.Type, p.Item.ItemID)
	}
	return fileSeenByID(ctx, deps, p.FileID)
}

// historyRowSeen is livePlaySeen for a play in the history, whose file may
// be gone: a file that is, the viewer no longer has.
func historyRowSeen(ctx context.Context, deps Deps, r activity.HistoryRow) bool {
	v := access.From(ctx)
	switch {
	case !v.Limited():
		return true
	case r.Item.Type == "movie" || r.Item.Type == "episode":
		return v.Title(r.Item.Type, r.Item.ItemID)
	case r.FileID == nil:
		return false
	}
	return fileSeenByID(ctx, deps, *r.FileID)
}

// historyItem is the snapshot of what a file is, for the history.
func historyItem(ctx context.Context, deps Deps, f db.MediaFile) activity.Item {
	lib := f.LibraryID
	it := activity.Item{Type: "file", ItemID: f.ID, LibraryID: &lib, Title: strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))}
	if f.ExtraKind != nil {
		return trailerItem(ctx, deps, f, it)
	}
	r, err := deps.Queries.GetFileItem(ctx, f.ID)
	if err != nil {
		deps.Log.WarnContext(ctx, "could not look up what a file is, for history", "file", f.ID, "err", err)
		return it
	}
	switch {
	case r.MovieID != nil:
		id := *r.MovieID
		return activity.Item{Type: "movie", ItemID: id, MovieID: &id, LibraryID: &lib, Title: deref(r.MovieTitle), Year: r.MovieYear,
			PosterPath: deref(r.MoviePosterPath), ArtPath: deref(r.MovieBackdropPath)}
	case r.EpisodeID != nil && r.SeasonNumber != nil && r.ShowID != nil:
		epID, showID, sn, en := *r.EpisodeID, *r.ShowID, *r.SeasonNumber, deref(r.EpisodeNumber)
		return activity.Item{Type: "episode", ItemID: epID, ShowID: &showID, EpisodeID: &epID, LibraryID: &lib, Title: deref(r.EpisodeTitle),
			ShowTitle: deref(r.ShowTitle), SeasonNumber: &sn, EpisodeNumber: &en, Year: r.ShowYear, PosterPath: deref(r.ShowPosterPath),
			ArtPath: deref(r.EpisodeStillPath)}
	}
	return it
}

// trailerItem is what Now playing shows for a trailer: "<movie> · Trailer"
// with the movie's pictures. It stays a file, so apps don't open the movie
// as the thing being watched.
func trailerItem(ctx context.Context, deps Deps, f db.MediaFile, it activity.Item) activity.Item {
	it.Title = "Trailer"
	if f.ExtraOf == nil {
		return it
	}
	m, err := deps.Queries.GetMovie(ctx, *f.ExtraOf)
	if err != nil {
		deps.Log.WarnContext(ctx, "could not look up a trailer's movie", "file", f.ID, "err", err)
		return it
	}
	it.Title = m.Title + " · Trailer"
	it.PosterPath, it.ArtPath = deref(m.PosterPath), deref(m.BackdropPath)
	return it
}

// streamInfo describes how a decision delivers a file, for activity.
func streamInfo(info *probe.MediaInfo, ext string, d playback.Decision, req playback.Request) activity.Stream {
	src := activity.MediaInfo{Container: strings.TrimPrefix(strings.ToLower(ext), "."), Bitrate: info.BitRate}
	if len(info.Video) > 0 {
		v := info.Video[0]
		src.VideoCodec, src.Width, src.Height, src.HDR = v.Codec, v.Width, v.Height, v.HDR
		if v.BitRate > 0 {
			src.Bitrate = v.BitRate
		}
	}
	for _, a := range info.Audio {
		if a.Index == d.Audio.Index {
			src.AudioCodec, src.AudioChannels, src.AudioLanguage = a.Codec, a.Channels, a.Language
		}
	}
	sub := d.BurnIn
	if sub == nil && req.SubtitleID != "" {
		for i := range d.Subtitles {
			if d.Subtitles[i].ID == req.SubtitleID {
				sub = &d.Subtitles[i]
			}
		}
	}
	if sub != nil {
		src.Subtitle = strings.TrimSpace(strings.ToUpper(sub.Language) + " " + sub.Codec)
	}
	out := src
	if d.Bitrate > 0 {
		out.Bitrate = d.Bitrate
	}
	// What the screen gets: a Dolby Vision file's base layer when that is
	// what is sent, and SDR once tone mapped.
	out.HDR = d.Video.HDR
	if d.Video.ToneMap {
		out.HDR = ""
	}
	out.VideoDecision, out.AudioDecision = "copy", "copy"
	if d.Protocol == "hls" {
		out.Container = "hls"
		if !d.Video.Copy {
			out.VideoDecision, out.VideoCodec = "transcode", d.Video.Codec
			if d.Video.Height > 0 {
				out.Width, out.Height = d.Video.Width, d.Video.Height
			}
		}
		if !d.Audio.Copy {
			// What the server writes: FLAC, E-AC-3 or AC-3 since API level
			// 31, else AAC.
			out.AudioDecision, out.AudioCodec = "transcode", d.Audio.Codec
			if out.AudioCodec == "" {
				out.AudioCodec = "aac"
			}
			if d.Audio.Channels > 0 {
				out.AudioChannels = d.Audio.Channels
			}
		}
	}
	switch {
	case d.BurnIn != nil:
		out.SubtitleMode = "burn"
	case sub != nil:
		out.SubtitleMode = "text"
	}
	reasons := d.Reasons
	if reasons == nil {
		reasons = []string{}
	}
	s := activity.Stream{Mode: string(d.Mode), Reasons: reasons, Source: src, Stream: out, Quality: req.Quality, SessionID: d.SessionID}
	s.Adaptive = d.Adaptive
	s.AutoRecovery = req.AutoRecovery && req.Quality == playback.QualityAuto
	s.OriginalBps = info.BitRate
	if s.OriginalBps <= 0 {
		s.OriginalBps = src.Bitrate
	}
	if d.Auto != nil {
		s.Step, s.StepReason = d.Auto.Step, d.Auto.Reason
	}
	return s
}

// viewerChoice is what a play's request, as its player sent it, tells of what
// the viewer chose of the stream it got.
func viewerChoice(ctx context.Context, d playback.Decision, req playback.Request, soundSaved time.Time) activity.Choice {
	info, _ := netguard.From(ctx)
	c := activity.Choice{Known: true, Quality: req.Quality, From: info.Client().Unmap(), MaxHeight: access.From(ctx).MaxHeight(),
		Audio: d.Audio.Index, AudioNamed: req.AudioIndex != nil,
		Subtitle: d.SubtitleID, SubtitleNamed: req.SubtitleID != "" || req.SubtitleMode != "auto", BurnedIn: d.BurnIn != nil,
		Sound: req.Effects, SoundSaved: soundSaved}
	// Sent the file itself, a player that says it can change the audio does,
	// and so may one whose subtitles don't follow the audio: with those that
	// do it has to ask for both.
	c.AudioOwn = d.Mode == playback.ModeDirect && (req.Profile.SelectsAudioTrack || c.SubtitleNamed)
	return c
}

// playStart describes a new play by the signed-in user of a file.
func playStart(ctx context.Context, deps Deps, r *http.Request, user auth.User, f db.MediaFile, client *playback.Client) activity.Start {
	s := activity.Start{UserID: user.ID, UserName: user.Name, RecordHistory: true, FileID: f.ID, Item: historyItem(ctx, deps, f)}
	if u, err := deps.Queries.GetUser(ctx, user.ID); err == nil {
		s.RecordHistory = u.RecordHistory == 1
	}
	// Trailers show in Now playing but stay out of history and statistics.
	if f.ExtraKind != nil {
		s.RecordHistory = false
	}
	if f.DurationMs != nil {
		s.DurationMs = *f.DurationMs
	}
	// Behind a proxy that is not trusted the client is unknown: no address,
	// and the play counts as remote.
	info, _ := netguard.From(ctx)
	s.IP = info.Client()
	s.Device = clientDevice(r, client)
	return s
}

// clientDevice names the device playing, from what the client says of
// itself or else its user agent.
func clientDevice(r *http.Request, client *playback.Client) activity.Device {
	ua := ""
	if r != nil {
		ua = r.UserAgent()
	}
	if client != nil {
		return activity.DeviceFrom(client.DeviceID, client.Name, client.Product, client.Platform, client.Version, ua)
	}
	return activity.DeviceFrom("", "", "", "", "", ua)
}

// requestKey carries the HTTP request into huma handlers that need its
// user agent.
type requestKey struct{}

func requestFrom(ctx context.Context) *http.Request {
	r, _ := ctx.Value(requestKey{}).(*http.Request)
	return r
}

func withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, r)))
	})
}

func terminatedError(err error) error {
	if te, ok := errors.AsType[*activity.TerminatedError](err); ok {
		return huma.Error403Forbidden(te.Error())
	}
	return err
}

type LiveActivity struct {
	Plays      []activity.LivePlay `json:"plays" nullable:"false"`
	Summary    activity.Summary    `json:"summary"`
	Transcoder TranscoderLoad      `json:"transcoder"`
	Upload     *upload.Snapshot    `json:"upload,omitempty" required:"false" doc:"Admin-only remote media ceiling, reservations and recent delivered rate; a configured ceiling is not a measured internet speed."`
}

type TranscoderLoad struct {
	Sessions int    `json:"sessions" doc:"Video conversions running or reserved, for plays, downloads and Live TV: what max limits. Remuxes and audio-only conversions don't count."`
	Max      int    `json:"max" doc:"How many video conversions may run at once: the admin's transcode.max_sessions, or one set from this machine's measured encoder speed."`
	Encoder  string `json:"encoder"`
	// Downloads is optional: servers before API level 10 don't send it.
	Downloads int                `json:"downloads" required:"false" doc:"Of the sessions, how many are offline downloads' transcodes (they give way to plays)."`
	Cache     *PlaybackCacheLoad `json:"cache,omitempty" required:"false" doc:"Owned temporary playback output and volume headroom; shown to admins only. A missing freeBytes means measurement failed."`
	// Workers and ServerTakesPlays are for admins, while a transcoding
	// worker is joined; sessions and max are this server's own share.
	Workers          []WorkerLoad `json:"workers,omitempty" required:"false" doc:"Admins, while transcoding workers are joined: each one's share in use. sessions and max are then this server's own."`
	ServerTakesPlays *bool        `json:"serverTakesPlays,omitempty" required:"false" doc:"Admins, with workers joined: whether this server takes plays that convert video (false while the placement is workers_only)."`
}

// WorkerLoad is a transcoding worker's share in use.
type WorkerLoad struct {
	Name    string `json:"name"`
	State   string `json:"state" enum:"ready,testing,needs_update,no_gpu,paused,draining,not_answering" doc:"A paused or draining worker takes no new plays: its limit isn't free."`
	Encoder string `json:"encoder" doc:"What it converts video with, such as h264_qsv."`
	HWAccel string `json:"hwaccel,omitempty" required:"false"`
	Limit   int    `json:"limit" doc:"Plays it converts at once."`
	Used    int    `json:"used" doc:"Plays converting on it now."`
}

type PlaybackCacheLoad struct {
	TemporaryBytes    int64   `json:"temporaryBytes"`
	TemporaryFiles    int     `json:"temporaryFiles"`
	FreeBytes         *uint64 `json:"freeBytes,omitempty" required:"false"`
	MaxCacheBytes     int64   `json:"maxCacheBytes"`
	MaxSessionBytes   int64   `json:"maxSessionBytes"`
	MinFreeBytes      int64   `json:"minFreeBytes"`
	EventAheadMs      int64   `json:"eventAheadMs"`
	EventKeepBehindMs int64   `json:"eventKeepBehindMs"`
	ScanComplete      bool    `json:"scanComplete"`
}

type LiveActivityOutput struct{ Body LiveActivity }

type StopPlayInput struct {
	PlayID string `path:"playId" pattern:"^[0-9a-f]{16}$"`
	Body   struct {
		Message string `json:"message,omitempty" maxLength:"200" doc:"Shown to the viewer."`
	}
}

// HistoryDays are the days a history is kept to: WatchMyMedia's own, and
// what was imported from Plex.
type HistoryDays struct {
	From string `query:"from" doc:"First day, YYYY-MM-DD in the server's time zone."`
	To   string `query:"to" doc:"Last day, inclusive."`
	Days int    `query:"days" minimum:"0" maximum:"36500" doc:"Only what started today or in the days before it, so many in all, as the statistics of that many days count them; 0 is all time. With from or to, only the days that are in both."`
}

type HistoryInput struct {
	HistoryDays
	Q         string `query:"q" maxLength:"200" doc:"Titles (any part of three or more letters, or SxxEyy), user and device names, or the start of an IP address."`
	User      int64  `query:"user" doc:"Admins only; others always see their own."`
	Device    int64  `query:"device"`
	IP        string `query:"ip" maxLength:"64" required:"false" doc:"Only what came from this address, whole: a viewing any part of which did. q finds addresses by how they start."`
	Type      string `query:"type" enum:",movie,episode,file"`
	Library   int64  `query:"library"`
	Mode      string `query:"mode" enum:",direct,remux,audio,transcode"`
	Network   string `query:"network" enum:",local,tailnet,remote"`
	Completed string `query:"completed" enum:",true,false"`
	Movie     int64  `query:"movie"`
	Show      int64  `query:"show"`
	Episode   int64  `query:"episode"`
	Trouble   bool   `query:"trouble" doc:"Only what has trouble set."`
	Cause     string `query:"cause" enum:",server,connection" doc:"Only what waited, and mostly for this cause (cause)."`
	Reason    string `query:"reason" enum:",video-format,resolution,bitrate,smaller,audio-format,audio-channels,audio-track,container,subtitles,sound-settings,other" doc:"Only what had its sound or picture converted for this reason, as the statistics' conversions count it."`
	DayTotals bool   `query:"dayTotals" doc:"Also total each day this page has rows of (days)."`
	Grouped   bool   `query:"grouped" default:"true" doc:"One row per group of resumed plays."`
	Cursor    string `query:"cursor"`
	Limit     int    `query:"limit" minimum:"1" maximum:"500" default:"50"`
}

func (in *HistoryInput) filter(ctx context.Context, v activity.Viewer, vis *activity.Visible) activity.Filter {
	f := activity.Filter{Q: in.Q, UserID: in.User, DeviceID: in.Device, Type: in.Type, LibraryID: in.Library, Mode: in.Mode, Network: in.Network,
		From: in.From, To: in.To, Days: in.Days, Trouble: in.Trouble, Cause: in.Cause, Reason: in.Reason, DayTotals: in.DayTotals, MovieID: in.Movie, ShowID: in.Show, EpisodeID: in.Episode, Ungrouped: !in.Grouped, Cursor: in.Cursor, Limit: in.Limit,
		Visible: vis}
	if in.Completed != "" {
		c := in.Completed == "true"
		f.Completed = &c
	}
	// An address as plays keep it. One that isn't an address finds nothing.
	if f.IP = in.IP; f.IP != "" {
		if ip, err := netip.ParseAddr(f.IP); err == nil {
			f.IP = ip.Unmap().String()
		}
	}
	f.UserID = scopeUser(ctx, v, f.UserID)
	return f
}

type HistoryOutput struct{ Body activity.Page }

type GroupInput struct {
	GroupID int64 `path:"groupId"`
}

type GroupOutput struct {
	Body struct {
		Items []activity.HistoryRow `json:"items" nullable:"false"`
		// How much the whole viewing waited: the items' own, together.
		activity.Waited
		Events    []activity.PlayEvent `json:"events" required:"false" nullable:"false" doc:"What happened along the viewing, oldest first: each item from its start to its stop, with its jumps, waits and changes in between. A play from before these were kept has only its start and stop."`
		EventsCut bool                 `json:"eventsCut,omitempty" required:"false" doc:"True when more happened along one of the items than is kept: its events are the first of them. Its waits and waitedMs count them all."`
	}
}

type DeleteHistoryInput struct {
	Body struct {
		IDs    []int64 `json:"ids,omitempty" nullable:"false" doc:"Single plays."`
		Groups []int64 `json:"groups,omitempty" nullable:"false" doc:"Whole groups, by groupId."`
	}
}

type DeleteHistoryOutput struct {
	Body struct {
		Deleted int64 `json:"deleted"`
	}
}

type StatsInput struct {
	Days    int    `query:"days" minimum:"0" maximum:"36500" default:"30" doc:"Today and the days before it, so many in all, in the server's time zone; 0 is all time."`
	By      string `query:"by" enum:"plays,time" default:"plays"`
	User    int64  `query:"user" doc:"Admins only; others always see their own."`
	Library int64  `query:"library"`
}

type CardsOutput struct{ Body activity.Cards }

// StatsCardsInput is StatsInput with whether to count conversions.
type StatsCardsInput struct {
	StatsInput
	Conversions bool `query:"conversions" required:"false" doc:"Also count why the period's plays were converted (conversions). From API level 34."`
	Compare     bool `query:"compare" required:"false" doc:"Also total the same number of days straight before the period (previous)."`
	Peak        bool `query:"peak" required:"false" default:"true" doc:"Find the most streams at once (peak). A page that doesn't show it passes false and spares the server the work; the playback statistics have it too."`
	Recent      bool `query:"recent" required:"false" default:"true" doc:"List the newest viewings (recent). A page that doesn't show them passes false."`
}

// StatsPlaybackInput picks the period and scope of the playback statistics.
type StatsPlaybackInput struct {
	Days    int   `query:"days" minimum:"0" maximum:"36500" default:"30" doc:"Today and the days before it, so many in all, in the server's time zone; 0 is all time."`
	User    int64 `query:"user" doc:"Admins only; others always see their own."`
	Library int64 `query:"library"`
}

type StatsPlaybackOutput struct{ Body activity.PlaybackStats }

type ActivityDevicesOutput struct {
	Body struct {
		Items []activity.DeviceEntry `json:"items" nullable:"false" doc:"Every device with a viewing in the history, the one used last first."`
	}
}

type DeviceIDInput struct {
	ID int64 `path:"id"`
}

type ActivityDeviceOutput struct{ Body activity.DeviceDetail }

type AddressInput struct {
	Address string `path:"address" maxLength:"64" doc:"An IPv4 or IPv6 address, as a play has it."`
}

// addr is the address asked about, refused when it isn't one.
func (in *AddressInput) addr() (netip.Addr, error) {
	ip, err := netip.ParseAddr(in.Address)
	if err != nil {
		return ip, huma.Error422UnprocessableEntity("not an address")
	}
	return ip, nil
}

type ActivityAddressOutput struct{ Body activity.AddressDetail }

type SeriesInput struct {
	Days   int    `query:"days" minimum:"0" maximum:"36500" default:"30" doc:"Today and the days before it, so many in all, in the server's time zone; 0 is all time."`
	By     string `query:"by" enum:"plays,time" default:"plays"`
	Split  string `query:"split" enum:"type,mode,user,network" default:"type"`
	Bucket string `query:"bucket" enum:"day,month" default:"day"`
	User   int64  `query:"user" doc:"Admins only; others always see their own."`
	// A library's series is counted from the plays, so it goes back only as
	// far as they are kept.
	Library int64 `query:"library" required:"false" doc:"Only one library's plays. Such a series covers only the days whose plays are still kept."`
}

type SeriesOutput struct{ Body activity.Series }

type HeatmapInput struct {
	Days int    `query:"days" minimum:"0" maximum:"36500" default:"90" doc:"Today and the days before it, so many in all, in the server's time zone; 0 is all time."`
	By   string `query:"by" enum:"plays,time" default:"plays"`
	User int64  `query:"user" doc:"Admins only; others always see their own."`
	// Library is one library's plays.
	Library int64 `query:"library" required:"false" doc:"Only one library's plays."`
}

type HeatmapOutput struct{ Body activity.Heatmap }

type ActivityUsersOutput struct {
	Body struct {
		Items []activity.UserSummary `json:"items" nullable:"false"`
	}
}

type ActivityUserOutput struct{ Body activity.UserDetail }

func noActivity() error { return huma.Error503ServiceUnavailable("activity is not available") }

// scopeUser is the user a statistics query may cover: anyone for admins,
// otherwise only the viewer. A member's history and statistics are theirs
// alone, so an admin seeing the server as them reads none.
func scopeUser(ctx context.Context, v activity.Viewer, asked int64) int64 {
	switch {
	case !personal(ctx):
		return nobody
	case v.Admin:
		return asked
	}
	return v.UserID
}

func registerActivity(h huma.API, deps Deps) {
	huma.Register(h, oftenAsked(huma.Operation{
		OperationID: "getActivity",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity",
		Summary:     "What is playing now",
		Description: "Admins see every play; other users see their own, or everyone's (without addresses) when the household setting is on.",
		Tags:        []string{"activity"},
	}), func(ctx context.Context, _ *struct{}) (*LiveActivityOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		out := &LiveActivityOutput{Body: LiveActivity{Plays: []activity.LivePlay{}}}
		if deps.Activity != nil {
			out.Body.Plays, out.Body.Summary = deps.Activity.Live(v)
			near := newNearer(deps, v.Admin)
			for i := range out.Body.Plays {
				p := &out.Body.Plays[i]
				p.Near = near.of(p.IP, p.Network)
			}
			// Others' plays, with the household's setting, leave out what
			// the person can't see; their own are theirs alone, which an
			// admin seeing the server as them doesn't see.
			if access.From(ctx).Limited() || !personal(ctx) {
				out.Body.Plays = slices.DeleteFunc(out.Body.Plays, func(p activity.LivePlay) bool {
					return (!personal(ctx) && p.User.ID == v.UserID) || !livePlaySeen(ctx, deps, p)
				})
				out.Body.Summary = activity.Summarize(out.Body.Plays)
			}
		}
		if v.Admin && deps.Upload != nil {
			s := deps.Upload.Snapshot()
			out.Body.Upload = &s
		}
		if deps.Playback != nil {
			// Running, as the limit counts them: sessions kept for a paused
			// player or a download between requests take no slot.
			out.Body.Transcoder = TranscoderLoad{Sessions: deps.Playback.Claimed(), Max: deps.Playback.Limit(), Encoder: deps.Playback.Capabilities().Encoder,
				Downloads: deps.Playback.DownloadsRunning()}
			if v.Admin {
				resources, scanErr := deps.Playback.LastResources()
				out.Body.Transcoder.Cache = &PlaybackCacheLoad{TemporaryBytes: resources.TemporaryBytes,
					TemporaryFiles: resources.TemporaryFiles, FreeBytes: resources.FreeBytes,
					MaxCacheBytes: resources.MaxCacheBytes, MaxSessionBytes: resources.MaxSessionBytes,
					MinFreeBytes: resources.MinFreeBytes, ScanComplete: scanErr == nil && resources.ScanComplete}
				out.Body.Transcoder.Cache.EventAheadMs = resources.EventAheadMs
				out.Body.Transcoder.Cache.EventKeepBehindMs = resources.EventKeepBehindMs
			}
		}
		if v.Admin {
			workersActivity(deps, &out.Body)
		}
		return out, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "stopPlay",
		Method:        http.MethodPost,
		Path:          Prefix + "/activity/{playId}/stop",
		Summary:       "Stop someone's play (admin)",
		Description:   "Stops the play's transcoder and refuses it further bytes; the player exits and shows the message.",
		Tags:          []string{"activity"},
		DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *StopPlayInput) (*struct{}, error) {
		if deps.Activity == nil {
			return nil, noActivity()
		}
		err := deps.Activity.Terminate(ctx, in.PlayID, strings.TrimSpace(in.Body.Message))
		if errors.Is(err, activity.ErrUnknownPlay) {
			return nil, huma.Error404NotFound("that play is not running")
		}
		return nil, err
	})

	huma.Register(h, huma.Operation{
		OperationID: "listHistory",
		Method:      http.MethodGet,
		Path:        Prefix + "/history",
		Summary:     "Search and page through play history",
		Description: "Newest first, one row per group of resumed plays unless grouped=false. Pass nextCursor back as cursor for the next page. The first page carries the total, counted up to 10,000.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *HistoryInput) (*HistoryOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		if deps.Activity == nil {
			return &HistoryOutput{Body: activity.Page{Items: []activity.HistoryRow{}}}, nil
		}
		vis, err := activityVisible(ctx, deps)
		if err != nil {
			return nil, err
		}
		page, err := deps.Activity.History(ctx, in.filter(ctx, v, vis))
		if errors.Is(err, activity.ErrBadCursor) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		newNearer(deps, v.Admin).history(page.Items)
		return &HistoryOutput{Body: page}, err
	})

	huma.Register(h, huma.Operation{
		OperationID: "getHistoryGroup",
		Method:      http.MethodGet,
		Path:        Prefix + "/history/{groupId}",
		Summary:     "Every play of a history row, with stream detail",
		Description: fmt.Sprintf("The plays the row groups, oldest first, and what happened along them (events): for each play its start and stop, and up to %d jumps, waits and changes of stream in between, the first ones when there were more (eventsCut).", activity.MaxPlayEvents),
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *GroupInput) (*GroupOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		out := &GroupOutput{}
		out.Body.Items, out.Body.Events = []activity.HistoryRow{}, []activity.PlayEvent{}
		if deps.Activity == nil {
			return out, nil
		}
		items, err := deps.Activity.Group(ctx, in.GroupID, scopeUser(ctx, v, 0))
		if err != nil {
			return nil, err
		}
		// A group's plays are all of one item: one the person can't see is
		// not there for them.
		if len(items) == 0 || !historyRowSeen(ctx, deps, items[0]) {
			return nil, huma.Error404NotFound("no such history row")
		}
		// Which machine made a stream is the server's business: an admin's.
		if !v.Admin {
			for i := range items {
				if items[i].Detail != nil {
					items[i].Detail.Machine = ""
				}
			}
		}
		newNearer(deps, v.Admin).history(items)
		out.Body.Items, out.Body.Waited = items, items[len(items)-1].Viewing
		out.Body.Events, out.Body.EventsCut, err = deps.Activity.Events(ctx, items)
		return out, err
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "deleteHistory",
		Method:      http.MethodDelete,
		Path:        Prefix + "/history",
		Summary:     "Delete plays from history (admin)",
		Description: "Daily totals of the days touched are recomputed.",
		Tags:        []string{"activity"},
	}), func(ctx context.Context, in *DeleteHistoryInput) (*DeleteHistoryOutput, error) {
		if deps.Activity == nil {
			return nil, noActivity()
		}
		n, err := deps.Activity.Delete(ctx, in.Body.IDs, in.Body.Groups)
		if err != nil {
			return nil, err
		}
		out := &DeleteHistoryOutput{}
		out.Body.Deleted = n
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "exportHistory",
		Method:      http.MethodGet,
		Path:        Prefix + "/history.csv",
		Summary:     "Export history as CSV",
		Description: "The same filters as the history list, every matching row up to 100,000.",
		Tags:        []string{"activity"},
		Responses:   map[string]*huma.Response{"200": {Description: "CSV", Content: map[string]*huma.MediaType{"text/csv": {}}}},
	}, func(ctx context.Context, in *HistoryInput) (*huma.StreamResponse, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		vis, err := activityVisible(ctx, deps)
		if err != nil {
			return nil, err
		}
		f := in.filter(ctx, v, vis)
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			hctx.SetHeader("Content-Type", "text/csv; charset=utf-8")
			hctx.SetHeader("Content-Disposition", `attachment; filename="watchmymedia-history-`+time.Now().Format("2006-01-02")+`.csv"`)
			w := csv.NewWriter(hctx.BodyWriter())
			_ = w.Write([]string{"started", "stopped", "user", "device", "platform", "ip", "network", "type", "title", "show", "season", "episode", "year",
				"mode", "played_seconds", "paused_seconds", "position_seconds", "duration_seconds", "percent", "completed", "end_reason", "plays"})
			if deps.Activity != nil {
				err := deps.Activity.Each(ctx, f, 100_000, func(r activity.HistoryRow) error {
					dev, platform := "", ""
					if r.Device != nil {
						dev, platform = r.Device.Name, r.Device.Platform
					}
					num := func(p *int64) string {
						if p == nil {
							return ""
						}
						return strconv.FormatInt(*p, 10)
					}
					return w.Write(csvCells([]string{
						r.GroupStartedAt.Format(time.RFC3339), r.StoppedAt.Format(time.RFC3339), r.User.Name, dev, platform, r.IP, r.Network,
						r.Item.Type, r.Item.Title, r.Item.ShowTitle, num(r.Item.SeasonNumber), num(r.Item.EpisodeNumber), num(r.Item.Year),
						r.Mode, strconv.FormatInt(r.PlayedMs/1000, 10), strconv.FormatInt(r.PausedMs/1000, 10), strconv.FormatInt(r.PositionMs/1000, 10),
						strconv.FormatInt(r.DurationMs/1000, 10), strconv.Itoa(r.Percent), strconv.FormatBool(r.Completed), r.EndReason, strconv.FormatInt(r.GroupCount, 10),
					}))
				})
				if err != nil {
					deps.Log.Error("history export failed", "err", err)
				}
			}
			w.Flush()
		}}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getStatsCards",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/cards",
		Summary:     "Top shows, movies, users and devices, peak streams and recent plays",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *StatsCardsInput) (*CardsOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		if deps.Activity == nil {
			return nil, noActivity()
		}
		vis, err := activityVisible(ctx, deps)
		if err != nil {
			return nil, err
		}
		c, err := deps.Activity.Cards(ctx, activity.StatsQuery{Days: in.Days, ByTime: in.By == "time", UserID: scopeUser(ctx, v, in.User), LibraryID: in.Library,
			Compare: in.Compare, Conversions: in.Conversions, NoPeak: !in.Peak, NoRecent: !in.Recent, Visible: vis})
		return &CardsOutput{Body: c}, err
	})

	huma.Register(h, huma.Operation{
		OperationID: "getStatsPlayback",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/playback",
		Summary:     "How plays went: how soon they started, which had trouble and where",
		Description: "The period's figures with those of the period before, trouble day by day, and the same figures by device, by network and by how it was sent. An admin reading everyone's plays also gets how busy the server was (server): the most streams at once, what it sent and which machines converted. Other users get the figures for their own plays.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *StatsPlaybackInput) (*StatsPlaybackOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		if deps.Activity == nil {
			return nil, noActivity()
		}
		vis, err := activityVisible(ctx, deps)
		if err != nil {
			return nil, err
		}
		user := scopeUser(ctx, v, in.User)
		p, err := deps.Activity.Playback(ctx, activity.PlaybackQuery{Days: in.Days, UserID: user, LibraryID: in.Library, Server: v.Admin && user == 0, Visible: vis})
		return &StatsPlaybackOutput{Body: p}, err
	})

	huma.Register(h, huma.Operation{
		OperationID: "getStatsSeries",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/series",
		Summary:     "Plays or time per day or month, split by type, mode, user or network",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *SeriesInput) (*SeriesOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		if deps.Activity == nil {
			return nil, noActivity()
		}
		split := in.Split
		if split == "user" && !v.Admin {
			split = "type"
		}
		vis, err := activityVisible(ctx, deps)
		if err != nil {
			return nil, err
		}
		s, err := deps.Activity.Series(ctx, activity.SeriesQuery{Days: in.Days, ByTime: in.By == "time", Split: split, Bucket: in.Bucket, UserID: scopeUser(ctx, v, in.User),
			LibraryID: in.Library, Visible: vis})
		return &SeriesOutput{Body: s}, err
	})

	huma.Register(h, huma.Operation{
		OperationID: "getStatsHeatmap",
		Method:      http.MethodGet,
		Path:        Prefix + "/stats/heatmap",
		Summary:     "Plays or time by weekday and hour",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *HeatmapInput) (*HeatmapOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		if deps.Activity == nil {
			return nil, noActivity()
		}
		vis, err := activityVisible(ctx, deps)
		if err != nil {
			return nil, err
		}
		hm, err := deps.Activity.Heatmap(ctx, activity.HeatmapQuery{Days: in.Days, ByTime: in.By == "time", UserID: scopeUser(ctx, v, in.User), LibraryID: in.Library, Visible: vis})
		return &HeatmapOutput{Body: hm}, err
	})

	huma.Register(h, huma.Operation{
		OperationID: "listActivityUsers",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity/users",
		Summary:     "Each user's plays, watch time, devices and last play (admin)",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, _ *struct{}) (*ActivityUsersOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		if !v.Admin {
			return nil, huma.Error403Forbidden("admin only")
		}
		if deps.Activity == nil {
			return nil, noActivity()
		}
		items, err := deps.Activity.Users(ctx)
		if err != nil {
			return nil, err
		}
		out := &ActivityUsersOutput{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getActivityUser",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity/users/{id}",
		Summary:     "A user's watch time, devices and favorites",
		Description: "Admins can read anyone's; other users their own.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *UserIDInput) (*ActivityUserOutput, error) {
		v, err := viewer(ctx)
		if err != nil {
			return nil, err
		}
		// A member's page is theirs alone, so an admin seeing the server as
		// them doesn't read it.
		if (!v.Admin && in.ID != v.UserID) || !personal(ctx) {
			return nil, huma.Error403Forbidden("admin only")
		}
		if deps.Activity == nil {
			return nil, noActivity()
		}
		vis, err := activityVisible(ctx, deps)
		if err != nil {
			return nil, err
		}
		d, err := deps.Activity.UserFor(ctx, in.ID, vis)
		if err != nil {
			return nil, notFound(err, "user not found")
		}
		if d.Downloads, err = heldDownloads(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		return &ActivityUserOutput{Body: d}, nil
	})
}

// registerActivityDevices adds the list of devices and a device's page, which
// are an admin's: they name every person's devices and where each played from.
func registerActivityDevices(h huma.API, deps Deps) {
	admin := func(ctx context.Context) error {
		if err := readsAsAdmin(ctx); err != nil {
			return err
		}
		if deps.Activity == nil {
			return noActivity()
		}
		return nil
	}
	huma.Register(h, huma.Operation{
		OperationID: "listActivityDevices",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity/devices",
		Summary:     "Every device with a viewing in the history, and how its plays went (admin)",
		Description: "One entry for each device that still has a viewing in the history, with how its plays of the last 30 days went. A person's browsers of one name and kind stand on one line (browsers). A device left with nothing in the history is not listed, and is forgotten once it has not been seen for 90 days.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, _ *struct{}) (*ActivityDevicesOutput, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		items, err := deps.Activity.Devices(ctx)
		if err != nil {
			return nil, err
		}
		out := &ActivityDevicesOutput{}
		out.Body.Items = newNearer(deps, true).devices(items)
		return out, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getActivityDevice",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity/devices/{id}",
		Summary:     "A device: how its plays went, why it converts and where it played from (admin)",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *DeviceIDInput) (*ActivityDeviceOutput, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		d, err := deps.Activity.Device(ctx, in.ID)
		if err != nil {
			return nil, notFound(err, "device not found")
		}
		near := newNearer(deps, true)
		d.Near = near.of(d.LastIP, d.Network)
		for i := range d.Addresses {
			a := &d.Addresses[i]
			a.Near = near.of(a.IP, a.Network)
		}
		return &ActivityDeviceOutput{Body: d}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "getActivityAddress",
		Method:      http.MethodGet,
		Path:        Prefix + "/activity/addresses/{address}",
		Summary:     "An address plays came from: its kind of network and who played from it (admin)",
		Description: "The people and devices whose viewings in the history came from the address, with how many and when last. It says which kind of network the address is on; getActivityAddressPlace says roughly where it is.",
		Tags:        []string{"activity"},
	}, func(ctx context.Context, in *AddressInput) (*ActivityAddressOutput, error) {
		if err := admin(ctx); err != nil {
			return nil, err
		}
		ip, err := in.addr()
		if err != nil {
			return nil, err
		}
		a, err := deps.Activity.Address(ctx, ip)
		if err != nil {
			return nil, notFound(err, "nothing in the history came from this address")
		}
		return &ActivityAddressOutput{Body: a}, nil
	})
}

// countingWriter counts the bytes a play or a download is sent, in
// batches, and stops writing once add says to (an admin stopped the play).
type countingWriter struct {
	http.ResponseWriter
	add     func(n int64) bool
	pending int64
	stopped bool
}

var errPlayStopped = errors.New("play stopped")

func (c *countingWriter) Write(b []byte) (int, error) {
	if c.stopped {
		return 0, errPlayStopped
	}
	n, err := c.ResponseWriter.Write(b)
	c.count(int64(n))
	return n, err
}

// Unwrap lets http.ResponseController reach the connection.
func (c *countingWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// readFromChunk is how much ReadFrom hands the connection at a time: big
// enough for sendfile to matter, small enough that a stopped play stops soon.
const readFromChunk = 4 << 20

// ReadFrom passes the copy to the connection, which sends a file with
// sendfile, as http.ServeContent expects of a ResponseWriter. It does so a
// chunk at a time, counting each, so a play an admin stops ends within a
// chunk. The source is limited with one io.LimitedReader at a time: the
// connection only looks through one to find the file.
func (c *countingWriter) ReadFrom(src io.Reader) (int64, error) {
	rf, ok := c.ResponseWriter.(io.ReaderFrom)
	if !ok {
		return io.Copy(writerOnly{c}, src)
	}
	inner, remaining := src, int64(-1)
	if lr, ok := src.(*io.LimitedReader); ok {
		inner, remaining = lr.R, max(lr.N, 0)
		defer func() { lr.N = remaining }()
	}
	var total int64
	for remaining != 0 {
		if c.stopped {
			return total, errPlayStopped
		}
		size := int64(readFromChunk)
		if remaining > 0 {
			size = min(size, remaining)
		}
		n, err := rf.ReadFrom(&io.LimitedReader{R: inner, N: size})
		total += n
		if remaining > 0 {
			remaining -= n
		}
		c.count(n)
		if err != nil || n < size {
			return total, err
		}
	}
	return total, nil
}

// writerOnly hides ReadFrom, so io.Copy writes through Write.
type writerOnly struct{ io.Writer }

func (c *countingWriter) count(n int64) {
	c.pending += n
	if c.pending >= 256<<10 {
		c.flush()
	}
}

func (c *countingWriter) flush() {
	if c.pending > 0 {
		if !c.add(c.pending) {
			c.stopped = true
		}
		c.pending = 0
	}
}

// countBytes wraps w to count bytes for a play, when there is one; the
// returned func sends the last batch.
func countBytes(deps Deps, w http.ResponseWriter, play string) (http.ResponseWriter, func()) {
	if deps.Activity == nil || play == "" {
		return w, func() {}
	}
	c := &countingWriter{ResponseWriter: w, add: func(n int64) bool { return deps.Activity.AddBytes(play, n) }}
	return c, c.flush
}
