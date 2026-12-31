package api

import (
	"context"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/subcheck"
)

// A subtitle from outside the video can have several versions: as it came,
// 0, and with its timing put right by the server (package subcheck). A
// play keeps the version it was started with, whatever is found meanwhile.
// On a new subtitle's first play that is often while the person is moving
// it by hand, and what they set is added to the times of whatever their app
// fetches: another version under it would put the subtitle out of step
// again. So a track's URL names its version (v), and the server remembers
// what it handed to whom, for a new decision in the same play and for apps
// that save a timing without saying which version it was made on.

// currentSubtitle asks for the version a play starting now would get.
const currentSubtitle int64 = -1

// subtitleVersion is a version of a track by its number. One that isn't of
// the subtitle as it is any more, because another file took its place, is
// the one served now.
func subtitleVersion(ctx context.Context, deps Deps, row db.MediaFile, t subcheck.Track, number int64) subcheck.Version {
	if number != currentSubtitle {
		if v, ok := deps.SubtitleChecks.Numbered(ctx, row.ID, t, number); ok {
			return v
		}
	}
	return deps.SubtitleChecks.Current(ctx, row.ID, row.Size, []subcheck.Track{t})[t.Key]
}

// outsideTrack is a decision's track from outside the video as subcheck
// knows it.
func outsideTrack(t playback.SubtitleTrack) subcheck.Track {
	return subcheck.Track{Key: subtitleKey(t), File: t.File}
}

// subtitleKey names a decision's track for its file, for what is kept of it.
func subtitleKey(t playback.SubtitleTrack) string {
	if strings.HasPrefix(t.ID, "x") {
		return subcheck.BesideKey(t.File)
	}
	return t.ID
}

// withSubtitleVersions sets which version of each of a file's subtitles
// from outside the video the person gets: the ones in pinned, which their
// play has already, and else the current.
func withSubtitleVersions(ctx context.Context, deps Deps, row db.MediaFile, tracks []playback.SubtitleTrack, pinned map[string]int64) {
	var outside []subcheck.Track
	for _, t := range tracks {
		if t.External {
			outside = append(outside, outsideTrack(t))
		}
	}
	if len(outside) == 0 {
		return
	}
	user, signedIn := auth.UserFrom(ctx)
	mayFix := signedIn && effectiveAdmin(ctx, user) && deps.SubtitleChecks.On(ctx)
	current := deps.SubtitleChecks.Current(ctx, row.ID, row.Size, outside)
	for i := range tracks {
		t := &tracks[i]
		if !t.External {
			continue
		}
		key := subtitleKey(*t)
		v := current[key]
		if number, ok := pinned[key]; ok && number != v.Number {
			v = subtitleVersion(ctx, deps, row, outsideTrack(*t), number)
		}
		t.Version, t.Fix = v.Number, v.Fix
		t.TimingFixed = v.Number > 0
		t.CanFixTiming = mayFix && !t.Exact
	}
}

// subtitleTrackURL is where a text track is fetched, in the format it was
// decided in; one from outside the video at the version it was given.
//
// The version is in the query because every app takes one there: they have
// had a shift to keep beside their token since the first of them.
func subtitleTrackURL(fileID int64, t playback.SubtitleTrack) string {
	u := Prefix + "/files/" + strconv.FormatInt(fileID, 10) + "/subtitles/" + t.ID + "." + subtitleExt(t.Format)
	if t.External {
		u = withQuery(u, "v", t.Version)
	}
	return u
}

// withQuery adds a number to a URL's query.
func withQuery(u, name string, n int64) string {
	sep := "?"
	if strings.Contains(u, "?") {
		sep = "&"
	}
	return u + sep + name + "=" + strconv.FormatInt(n, 10)
}

// handTrack is a track handed over outside a decision, as the person's play
// of the file gets it, and remembers that it was. pinned are the versions
// their play has already; nil gives them the current one.
func handTrack(ctx context.Context, deps Deps, user auth.User, row db.MediaFile, t playback.SubtitleTrack, pinned map[string]int64) playback.SubtitleTrack {
	tracks := []playback.SubtitleTrack{t}
	withSubtitleVersions(ctx, deps, row, tracks, pinned)
	withSubtitleTimings(ctx, deps, user.ID, row, tracks)
	deps.handedSubtitles.replace(user, row.ID, tracks[0])
	tracks[0].URL = subtitleTrackURL(row.ID, tracks[0])
	return tracks[0]
}

// downloadWait is how long someone who downloads a subtitle waits for its
// timing to be checked, so that they get it right from the start: a second
// or two on a small server, and nothing when the file has nothing to check
// it with yet.
const downloadWait = 5 * time.Second

// checkDownload checks a subtitle just downloaded for a file, and any other
// of the file's that it could be a reference for, and waits a little.
func checkDownload(ctx context.Context, deps Deps, row db.MediaFile, t playback.SubtitleTrack) {
	if !deps.SubtitleChecks.On(ctx) {
		return
	}
	var info *probe.MediaInfo
	if row.Probe != nil {
		info, _ = probe.Parse(*row.Probe)
	}
	checked := deps.SubtitleChecks.Soon(subcheck.NewFile(row, info, playback.SidecarsFor(deps.Sidecars, row.Path)), subtitleKey(t), nil)
	if t.Exact {
		return // right as it came
	}
	wait, cancel := context.WithTimeout(ctx, downloadWait)
	defer cancel()
	select {
	case <-checked:
	case <-wait.Done():
	}
}

// checkSubtitles has the subtitles of a play checked in the background, the
// one it starts with first, if any can be. ready closes when the file's own
// have been read out of it.
func checkSubtitles(ctx context.Context, deps Deps, row db.MediaFile, info *probe.MediaInfo, sidecars []playback.Sidecar, d playback.Decision, ready <-chan struct{}) {
	first, some := "", false
	for _, t := range d.Subtitles {
		if t.External && !t.Exact {
			some = true
			if t.ID == d.SubtitleID {
				first = subtitleKey(t)
			}
		}
	}
	if some && deps.SubtitleChecks.On(ctx) {
		deps.SubtitleChecks.Soon(subcheck.NewFile(row, info, sidecars), first, ready)
	}
}

// maxHandedSubtitles bounds the plays remembered: the busiest server has a
// few dozen at once, and one forgotten only gets the version served now.
const maxHandedSubtitles = 512

// handedSubtitles remembers which version of each track plays were given.
// It is kept in memory: a play that outlives a restart is decided anew.
type handedSubtitles struct {
	mu    sync.Mutex
	plays map[string]*handedPlay
	now   func() time.Time
}

type handedPlay struct {
	user, file int64
	signIn     string // of the device that plays it
	at         time.Time
	versions   map[string]int64  // by the track's key
	formats    map[string]string // that the app asked for it in
}

func newHandedSubtitles() *handedSubtitles {
	return &handedSubtitles{plays: map[string]*handedPlay{}, now: time.Now}
}

// remember keeps what a decision gave a play.
func (h *handedSubtitles) remember(user auth.User, file int64, playID string, tracks []playback.SubtitleTrack) {
	versions, formats := map[string]int64{}, map[string]string{}
	for _, t := range tracks {
		if t.External {
			versions[subtitleKey(t)], formats[subtitleKey(t)] = t.Version, t.Format
		}
	}
	if len(versions) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.plays[playID] == nil && len(h.plays) >= maxHandedSubtitles {
		oldest := ""
		for id, p := range h.plays {
			if oldest == "" || p.at.Before(h.plays[oldest].at) {
				oldest = id
			}
		}
		delete(h.plays, oldest)
	}
	h.plays[playID] = &handedPlay{user: user.ID, file: file, signIn: user.SignInID, at: h.now(), versions: versions, formats: formats}
}

// replace notes that a device was handed a track again, outside a decision:
// its latest play of the file has that version now. A play on another of the
// person's devices still has what it was given.
func (h *handedSubtitles) replace(user auth.User, file int64, t playback.SubtitleTrack) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p := h.latest(user, file); p != nil && p.signIn == user.SignInID {
		p.versions[subtitleKey(t)], p.formats[subtitleKey(t)] = t.Version, t.Format
	}
}

// play is what a play was given, nil when it isn't known or isn't this
// person's play of this file.
func (h *handedSubtitles) play(user, file int64, playID string) map[string]int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p := h.plays[playID]; p != nil && p.user == user && p.file == file {
		return maps.Clone(p.versions)
	}
	return nil
}

// last is what the latest play of a file was given on the person's device,
// or on another of theirs when this one has none.
func (h *handedSubtitles) last(user auth.User, file int64) map[string]int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p := h.latest(user, file); p != nil {
		return maps.Clone(p.versions)
	}
	return nil
}

// format is what the app playing a file takes one of its tracks in, WebVTT
// when it isn't known: every app takes that.
func (h *handedSubtitles) format(user auth.User, file int64, key string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p := h.latest(user, file); p != nil && p.formats[key] != "" {
		return p.formats[key]
	}
	return "webvtt"
}

// forget drops what plays of a file were given of a track that is gone. The
// next download can have its ID, and would be served as the old one was.
func (h *handedSubtitles) forget(file int64, key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.plays {
		if p.file == file {
			delete(p.versions, key)
			delete(p.formats, key)
		}
	}
}

// latest is the person's latest play of a file, one with this sign-in before
// any other: someone can watch on two devices at once, with another version
// of a subtitle on each.
func (h *handedSubtitles) latest(user auth.User, file int64) *handedPlay {
	var last *handedPlay
	for _, p := range h.plays {
		if p.user != user.ID || p.file != file {
			continue
		}
		here := p.signIn == user.SignInID
		if last == nil || (here && last.signIn != user.SignInID) || (here == (last.signIn == user.SignInID) && p.at.After(last.at)) {
			last = p
		}
	}
	return last
}
