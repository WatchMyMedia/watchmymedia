package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
	"watchmymedia/server/internal/subcheck"
)

// The server can put right the timing of a subtitle from outside the video,
// one made for another frame rate or starting late. These routes are an
// admin's: check a track now, and choose which of the two everyone gets.

// SubtitleCheck is what checking a track found.
type SubtitleCheck struct {
	Answer  string                 `json:"answer" enum:"inStep,corrected,notSure,notThis,noReference" doc:"inStep: it fits the video as it is. corrected: it was off, and is served with its timing put right. notSure: nothing says well enough how far off it is, so it is served as it came. notThis: its lines are not this video's. noReference: the file has nothing to compare it with, neither a subtitle track of its own nor a download that is an exact match, or none has been read yet (reading)."`
	Reading bool                   `json:"reading,omitempty" required:"false" doc:"With noReference: the server is still reading the file's own subtitles, which can take minutes for a large file, and checks the track when it has. Asking again later gives the answer."`
	Track   playback.SubtitleTrack `json:"track" doc:"The track as the caller's next play gets it: its URL at the version served now, and the timing they get on top."`
}

type SubtitleCheckOutput struct{ Body SubtitleCheck }

type UseSubtitleTimingInput struct {
	SubtitleTimingPath
	Body struct {
		Use string `json:"use" enum:"original,corrected" doc:"original serves the subtitle as it came, corrected with the timing the server worked out for it."`
	}
}

// SubtitleChoice is a track after an admin chose which timing it has.
type SubtitleChoice struct {
	Track playback.SubtitleTrack `json:"track" doc:"The track as the caller's next play gets it."`
}

type SubtitleChoiceOutput struct{ Body SubtitleChoice }

func registerSubtitleSync(h huma.API, deps Deps) {
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "fixSubtitleTiming",
		Method:      http.MethodPost,
		Path:        Prefix + "/files/{id}/subtitles/{track}/sync",
		Summary:     "Check a subtitle's timing against the file now (admins)",
		Description: "From apiLevel 54, for a track with canFixTiming. Works out whether the subtitle's lines fall where the file's do, and if they are off by one speed and one shift, serves everyone a corrected copy from their next play on. An admin's earlier choice of the original timing is cleared. 409 (fix-timing-off) while the server doesn't fix subtitles' timing.",
		Tags:        []string{"playback"},
	}), func(ctx context.Context, in *SubtitleTimingPath) (*SubtitleCheckOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		file, row, track, err := syncTrack(ctx, deps, *in)
		if err != nil {
			return nil, err
		}
		found, err := deps.SubtitleChecks.Check(ctx, file, outsideTrack(track))
		if err != nil {
			return nil, err
		}
		return &SubtitleCheckOutput{Body: SubtitleCheck{
			Answer: checkAnswers[found.Answer], Reading: found.Reading, Track: handTrack(ctx, deps, user, row, track, nil),
		}}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "useSubtitleTiming",
		Method:      http.MethodPut,
		Path:        Prefix + "/files/{id}/subtitles/{track}/sync",
		Summary:     "Choose a subtitle's own timing or the corrected one, for everyone (admins)",
		Description: "From apiLevel 54. The choice holds for this subtitle until the track is checked again on purpose (fixSubtitleTiming). Timings people saved belong to the version they were made on, so choosing one brings its timings back. 409 (fix-timing-off) while the server doesn't fix subtitles' timing, and 409 for corrected when there is no corrected timing.",
		Tags:        []string{"playback"},
	}), func(ctx context.Context, in *UseSubtitleTimingInput) (*SubtitleChoiceOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		file, row, track, err := syncTrack(ctx, deps, in.SubtitleTimingPath)
		if err != nil {
			return nil, err
		}
		err = deps.SubtitleChecks.Choose(ctx, file, outsideTrack(track), in.Body.Use == "original")
		if errors.Is(err, subcheck.ErrNoCorrection) {
			return nil, huma.Error409Conflict("this subtitle has no corrected timing")
		}
		if err != nil {
			return nil, err
		}
		return &SubtitleChoiceOutput{Body: SubtitleChoice{Track: handTrack(ctx, deps, user, row, track, nil)}}, nil
	})
}

// checkAnswers are a check's answers as the API names them.
var checkAnswers = map[subcheck.Answer]string{
	subcheck.InStep: "inStep", subcheck.Corrected: "corrected", subcheck.NotSure: "notSure", subcheck.NotThis: "notThis", subcheck.NoReference: "noReference",
}

// syncTrack finds the track of a request about its timing: one whose timing
// can be off, in the format the caller's app plays it in.
func syncTrack(ctx context.Context, deps Deps, in SubtitleTimingPath) (subcheck.File, db.MediaFile, playback.SubtitleTrack, error) {
	fail := func(err error) (subcheck.File, db.MediaFile, playback.SubtitleTrack, error) {
		return subcheck.File{}, db.MediaFile{}, playback.SubtitleTrack{}, err
	}
	if !deps.SubtitleChecks.On(ctx) {
		return fail(problem(http.StatusConflict, fixTimingOffType, "this server doesn't fix subtitles' timing; it is turned on in Settings › Audio & subtitles"))
	}
	user, err := currentUser(ctx)
	if err != nil {
		return fail(err)
	}
	row, track, err := timingTrack(ctx, deps, in)
	if err != nil {
		return fail(err)
	}
	if !track.External || track.Exact {
		return fail(huma.Error422UnprocessableEntity("this subtitle was made for this file, so its timing isn't checked"))
	}
	info, err := probe.Parse(deref(row.Probe))
	if err != nil {
		return fail(err)
	}
	track.Format = deps.handedSubtitles.format(user, row.ID, subtitleKey(track))
	return subcheck.NewFile(row, info, playback.SidecarsFor(deps.Sidecars, row.Path)), row, track, nil
}
