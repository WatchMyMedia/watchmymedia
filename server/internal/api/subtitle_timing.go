package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
)

// Subtitle timing moves a track's cues later or earlier, for a track whose
// timing is off in that file. It is saved per person for that track of that
// file, so every device of theirs plays it in step; an admin can also save
// one for everyone who plays the file, which a person's own timing (0
// included) overrides for them. Apps apply it where they draw the cues; the
// server applies it only to the subtitles it burns into the picture.
//
// A timing belongs to the version of the track it was made on
// (subtitle_versions.go), and counts only there: one saved for a subtitle as
// it came says nothing of the copy the server put right. It is kept, for
// when an admin chooses the subtitle as it came again.

type SubtitleTimingPath struct {
	ID    int64  `path:"id" doc:"Media file ID."`
	Track string `path:"track" maxLength:"32" doc:"The track's id in a decision: s<index> inside the file, x<n> beside it, d<id> downloaded."`
}

// SubtitleVersion says which version of a track a request is about.
type SubtitleVersion struct {
	V string `query:"v" pattern:"^[0-9]{1,9}$" doc:"The version of the track the timing was made on: the v of the URL the app fetched it from (API level 54). Left out, it is the version the server last handed the caller for this file, else the one it serves now."`
}

type SetSubtitleTimingInput struct {
	SubtitleTimingPath
	SubtitleVersion
	Body struct {
		TimingMs int  `json:"timingMs" minimum:"-60000" maximum:"60000" doc:"Milliseconds: positive shows each cue later, negative earlier. Without everyone, 0 is the person's own \"in step\", which wins over a timing saved for everyone."`
		Everyone bool `json:"everyone,omitempty" required:"false" doc:"Admins only: save it for everyone who plays the file (0 removes that), and remove the admin's own timing for the track, so they hear what everyone does. A person's own timing still wins for them."`
	}
}

type DeleteSubtitleTimingInput struct {
	SubtitleTimingPath
	SubtitleVersion
}

// SubtitleTiming is a person's timing for a track, as their next play gets it.
type SubtitleTiming struct {
	TimingMs     int64 `json:"timingMs" doc:"The timing the caller's plays of this track now get: their own, else the one saved for everyone, else 0."`
	TimingShared bool  `json:"timingShared" doc:"timingMs is the one an admin saved for everyone, not the caller's own."`
}

type SubtitleTimingOutput struct{ Body SubtitleTiming }

func registerSubtitleTiming(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "setSubtitleTiming",
		Method:      http.MethodPut,
		Path:        Prefix + "/files/{id}/subtitles/{track}/timing",
		Summary:     "Save how much later or earlier a subtitle track shows, for the caller or (admins) for everyone",
		Description: "From apiLevel 35. Any signed-in person who can play the file saves their own timing; with everyone, an admin saves it for everyone who plays the file. Decisions then carry it on the track as timingMs.",
		Tags:        []string{"playback"},
	}, func(ctx context.Context, in *SetSubtitleTimingInput) (*SubtitleTimingOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		if in.Body.Everyone && !effectiveAdmin(ctx, user) {
			return nil, huma.Error403Forbidden("only admins can save a subtitle timing for everyone")
		}
		row, track, err := timingTrack(ctx, deps, in.SubtitleTimingPath)
		if err != nil {
			return nil, err
		}
		key, base := subtitleKey(track), timedVersion(ctx, deps, user, row, track, in.V)
		ms := int64(in.Body.TimingMs)
		err = inTx(ctx, deps, func(q *db.Queries) error {
			if in.Body.Everyone {
				if err := q.DeleteSharedSubtitleTiming(ctx, db.DeleteSharedSubtitleTimingParams{FileID: row.ID, TrackKey: key, Base: base}); err != nil {
					return err
				}
				if ms != 0 {
					if err := q.InsertSubtitleTiming(ctx, db.InsertSubtitleTimingParams{FileID: row.ID, TrackKey: key, Base: base, TimingMs: ms, FileSize: row.Size}); err != nil {
						return err
					}
				}
				return q.DeleteSubtitleTiming(ctx, db.DeleteSubtitleTimingParams{FileID: row.ID, TrackKey: key, Base: base, UserID: &user.ID})
			}
			if err := q.DeleteSubtitleTiming(ctx, db.DeleteSubtitleTimingParams{FileID: row.ID, TrackKey: key, Base: base, UserID: &user.ID}); err != nil {
				return err
			}
			return q.InsertSubtitleTiming(ctx, db.InsertSubtitleTimingParams{UserID: &user.ID, FileID: row.ID, TrackKey: key, Base: base, TimingMs: ms, FileSize: row.Size})
		})
		if err != nil {
			return nil, err
		}
		return effectiveTiming(ctx, deps, user.ID, row, key, base)
	})

	huma.Register(h, huma.Operation{
		OperationID: "deleteSubtitleTiming",
		Method:      http.MethodDelete,
		Path:        Prefix + "/files/{id}/subtitles/{track}/timing",
		Summary:     "Remove the caller's own timing for a subtitle track: back to the one saved for everyone, else in step",
		Description: "From apiLevel 35. The player's Reset. A timing an admin saved for everyone stays.",
		Tags:        []string{"playback"},
	}, func(ctx context.Context, in *DeleteSubtitleTimingInput) (*SubtitleTimingOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		row, track, err := timingTrack(ctx, deps, in.SubtitleTimingPath)
		if err != nil {
			return nil, err
		}
		key, base := subtitleKey(track), timedVersion(ctx, deps, user, row, track, in.V)
		if err := deps.Queries.DeleteSubtitleTiming(ctx, db.DeleteSubtitleTimingParams{FileID: row.ID, TrackKey: key, Base: base, UserID: &user.ID}); err != nil {
			return nil, err
		}
		return effectiveTiming(ctx, deps, user.ID, row, key, base)
	})
}

// inTx runs fn on a transaction's queries and commits.
func inTx(ctx context.Context, deps Deps, fn func(*db.Queries) error) error {
	tx, err := deps.Conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(deps.Queries.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// timingTrack finds a present file's track by its decision id. Of a track in
// the file it says no more than which one it is.
func timingTrack(ctx context.Context, deps Deps, in SubtitleTimingPath) (db.MediaFile, playback.SubtitleTrack, error) {
	none := playback.SubtitleTrack{}
	row, _, info, err := playableFile(ctx, deps, in.ID)
	if err != nil {
		return row, none, err
	}
	missing := huma.Error404NotFound("no such subtitle track")
	if len(in.Track) < 2 {
		return row, none, missing
	}
	n, err := strconv.ParseInt(in.Track[1:], 10, 64)
	if err != nil || n < 0 || strconv.FormatInt(n, 10) != in.Track[1:] {
		return row, none, missing
	}
	switch in.Track[0] {
	case 's':
		for _, s := range info.Subtitles {
			if int64(s.Index) == n {
				return row, playback.SubtitleTrack{ID: in.Track}, nil
			}
		}
	case 'x':
		if sidecars := playback.SidecarsFor(deps.Sidecars, row.Path); n < int64(len(sidecars)) {
			return row, playback.SidecarTrack(int(n), sidecars[n], nil), nil
		}
	case 'd':
		if deps.OnlineSubtitles != nil {
			if r, err := deps.OnlineSubtitles.Get(ctx, row.ID, n); err == nil {
				return row, downloadedTrack(r), nil
			}
		}
	}
	return row, none, missing
}

// timedVersion is the version of a track a timing is about: the one named
// (v), else the one the person's device was last handed for the file, since
// an app that doesn't say adds its timing to what it fetched then.
func timedVersion(ctx context.Context, deps Deps, user auth.User, row db.MediaFile, t playback.SubtitleTrack, v string) int64 {
	if !t.External {
		return 0
	}
	number, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		var ok bool
		if number, ok = deps.handedSubtitles.last(user, row.ID)[subtitleKey(t)]; !ok {
			number = currentSubtitle
		}
	}
	return subtitleVersion(ctx, deps, row, outsideTrack(t), number).Number
}

type savedTiming struct {
	ms     int64
	shared bool
}

// timedTrack is one version of a track, as timings are kept.
type timedTrack struct {
	key  string
	base int64
}

// fileTimings are a person's timings for a file's tracks: their own where
// they have one, else the shared one.
func fileTimings(ctx context.Context, deps Deps, userID int64, row db.MediaFile) (map[timedTrack]savedTiming, error) {
	rows, err := deps.Queries.ListSubtitleTimings(ctx, db.ListSubtitleTimingsParams{FileID: row.ID, FileSize: row.Size, UserID: &userID})
	if err != nil {
		return nil, err
	}
	out := map[timedTrack]savedTiming{}
	for _, r := range rows {
		t := timedTrack{r.TrackKey, r.Base}
		if r.UserID == nil {
			if _, own := out[t]; !own {
				out[t] = savedTiming{ms: r.TimingMs, shared: true}
			}
			continue
		}
		out[t] = savedTiming{ms: r.TimingMs}
	}
	return out, nil
}

func effectiveTiming(ctx context.Context, deps Deps, userID int64, row db.MediaFile, key string, base int64) (*SubtitleTimingOutput, error) {
	timings, err := fileTimings(ctx, deps, userID, row)
	if err != nil {
		return nil, err
	}
	t := timings[timedTrack{key, base}]
	return &SubtitleTimingOutput{Body: SubtitleTiming{TimingMs: t.ms, TimingShared: t.shared}}, nil
}

// withSubtitleTimings puts the person's saved timings on a file's tracks,
// each for the version of it they get.
func withSubtitleTimings(ctx context.Context, deps Deps, userID int64, row db.MediaFile, tracks []playback.SubtitleTrack) {
	timings, err := fileTimings(ctx, deps, userID, row)
	if err != nil {
		deps.Log.Warn("could not read subtitle timings", "file", row.ID, "err", err)
		return
	}
	for i := range tracks {
		t := &tracks[i]
		if saved := timings[timedTrack{subtitleKey(*t), t.Version}]; saved.ms != 0 {
			t.TimingMs, t.TimingShared = saved.ms, saved.shared
		}
	}
}

// syncBurnIn points the decision's burnIn at its entry among the
// subtitles, as Decide made it, so what is set on one shows on both.
func syncBurnIn(d *playback.Decision) {
	if d.BurnIn == nil {
		return
	}
	for i := range d.Subtitles {
		if d.Subtitles[i].ID == d.BurnIn.ID {
			d.BurnIn = &d.Subtitles[i]
			return
		}
	}
}

// shiftWait is how long a play waits for a burned-in text track to be read
// out of the video, so that it can be burned in at the person's timing.
// Past it the track is burned in as it is.
const shiftWait = 20 * time.Second

// withBurnInTiming applies the burned-in track's timing in the session, the
// server's own correction of it and what the person saved on top: an image
// track's input is offset; a text track is burned from a copy with its cues
// moved. timingApplied says the person's was.
func withBurnInTiming(ctx context.Context, deps Deps, row db.MediaFile, caps playback.Capabilities, d *playback.Decision, spec *playback.Spec) {
	if d.BurnIn == nil || d.Video.Copy {
		return
	}
	t := *d.BurnIn
	move := t.Fix.Later(t.TimingMs)
	if move.None() {
		return
	}
	switch {
	case spec.BurnInImage:
		if !caps.Overlay {
			return
		}
		spec.BurnInTimingMs, t.TimingApplied = t.TimingMs, true
	case !caps.LibASS || deps.Subtitles == nil:
		return
	default:
		// ASS holds all that ffmpeg draws of any text subtitle: a line put at
		// the top of the picture, a color. WebVTT loses them, and is only for a
		// text track in the video, which has mostly been read out as that
		// already: another format would mean reading the whole file again.
		format := "ass"
		if !t.External && t.Codec != "ass" && t.Codec != "ssa" {
			format = "webvtt"
		}
		wait, cancel := context.WithTimeout(ctx, shiftWait)
		defer cancel()
		var path string
		var err error
		switch {
		case t.External && spec.BurnInFile != "":
			path, err = deps.Subtitles.OutsideFile(wait, t.File, format, move)
			if errors.Is(err, playback.ErrSubtitleBusy) {
				// Films are being read, which can take minutes. The check that
				// found the timing read this as WebVTT, so that is mostly here:
				// in step without its places before in place and out of step.
				path, err = deps.Subtitles.OutsideFile(wait, t.File, "webvtt", move)
			}
		case !t.External && spec.BurnIn >= 0:
			var data []byte
			if data, err = deps.Subtitles.Embedded(wait, row.ID, row.Path, spec.BurnIn, format); err == nil {
				path, err = deps.Subtitles.Shifted(fmt.Sprintf("%d-%s", row.ID, t.ID), data, format, t.TimingMs)
			}
		default:
			return
		}
		if err != nil {
			deps.Log.Warn("subtitles burned in without their timing", "file", row.ID, "track", t.ID, slog.Any("err", err))
			t.TimingFixed = false // the picture has the subtitle as it came
			break
		}
		spec.BurnInFile, t.TimingApplied = path, t.TimingMs != 0
	}
	for i := range d.Subtitles {
		if d.Subtitles[i].ID == t.ID {
			d.Subtitles[i] = t
		}
	}
	syncBurnIn(d)
}
