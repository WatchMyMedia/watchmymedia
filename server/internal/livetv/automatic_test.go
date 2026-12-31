package livetv

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/logline/linetest"
	"watchmymedia/server/internal/playback"
)

func TestLiveProgressWriterBoundsAndClassifiesEncoderSpeed(t *testing.T) {
	t.Parallel()
	s := &session{}
	w := &liveProgressWriter{s: s}
	for _, chunk := range []string{"frame=120\nspe", "ed=0.7x\nprogress=continue\n"} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if got := math.Float64frombits(s.encoderSpeed.Load()); got != 0.7 || time.Since(time.Unix(0, s.encoderProgressAt.Load())) > time.Second {
		t.Fatalf("encoder progress: %.1fx at %d", got, s.encoderProgressAt.Load())
	}
	_, _ = w.Write([]byte("speed=NaNx\nspeed=Infinityx\n" + strings.Repeat("a", 300)))
	if len(w.partial) != 0 || math.Float64frombits(s.encoderSpeed.Load()) != 0.7 {
		t.Fatal("malformed progress changed speed or retained unbounded output")
	}
}

func TestLiveAutomaticHoldsNetworkDecisionWhileOutputWaits(t *testing.T) {
	t.Parallel()
	s := &session{}
	if liveOutputFresh(s) || liveOutputFresh(nil) {
		t.Fatal("an output without a produced segment is fresh")
	}
	s.outputAt.Store(time.Now().UnixNano())
	if !liveOutputFresh(s) {
		t.Fatal("recent live output appears stalled")
	}
	s.outputAt.Store(time.Now().Add(-7 * time.Second).UnixNano())
	if liveOutputFresh(s) {
		t.Fatal("delayed segment production was treated as network evidence")
	}
}

// A player that reported its family failed cannot keep playing it. When the
// single-output replacement is never acknowledged, the play ends instead of
// staying on the family while later failure reports are ignored.
func TestLiveFamilyFallbackTimeoutEndsThePlay(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	log, logged := linetest.New()
	m := &Sessions{items: map[string]*session{}, opts: SessionOptions{Log: log}}
	family := &playback.AdaptiveStream{Renditions: []playback.AdaptiveRendition{{Height: 360}, {Height: 720}}}
	s := &session{cancel: cancel, auto: &liveAuto{ladderDisabled: true, currentID: "family", pendingID: "replacement", pendingAt: time.Now().Add(-time.Minute), pendingTo: "720"}}
	s.view = SessionView{ID: "play", Channel: Channel{Name: "KXYZ"}, State: "playing", Adaptive: family, Directive: &LiveDirective{Generation: 1, To: "720"}}
	m.tickAutomatic(s, time.Now())
	if s.view.State != "failed" || s.view.Reason != "output_failed" || ctx.Err() == nil {
		t.Fatalf("stuck on a failed family: state %q reason %q", s.view.State, s.view.Reason)
	}
	m.fail(s, "stream_stalled") // it has failed already
	if of := logged.Of("live session failed"); len(of) != 1 || of[0].Session != "play" || of[0].Channel != "KXYZ" || of[0].Attr("reason") != "output_failed" {
		t.Fatalf("logged %q", logged.Texts())
	}
	taken := &session{cancel: cancel, view: SessionView{ID: "late", Channel: Channel{Name: "KABC"}, State: "starting"}}
	m.fail(taken, string(hdhomerun.Busy))
	if of := logged.Of(EveryTunerBusy); len(of) != 1 || of[0].Session != "late" || of[0].Channel != "KABC" {
		t.Fatalf("logged %q", logged.Texts())
	}

	// An ordinary step that times out keeps the output that still plays.
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	s = &session{cancel: cancel, auto: &liveAuto{currentID: "single", pendingID: "higher", pendingAt: time.Now().Add(-time.Minute), pendingTo: "1080"}}
	s.view = SessionView{State: "playing", Directive: &LiveDirective{Generation: 1, To: "1080"}}
	m.items["single"] = &session{view: SessionView{State: "playing"}}
	m.tickAutomatic(s, time.Now())
	if s.view.State != "playing" || ctx.Err() != nil || s.view.SwitchStatus != "acknowledgement_timeout" {
		t.Fatalf("timed-out step ended a playing output: %+v", s.view)
	}
}

// A prepared output that failed won't be acknowledged: the play doesn't
// wait for that before it replaces the output that failed with it.
func TestLiveAutomaticDropsAFailedReplacementAtOnce(t *testing.T) {
	t.Parallel()
	log, _ := linetest.New()
	m := &Sessions{items: map[string]*session{}, opts: SessionOptions{Log: log}}
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &session{cancel: cancel, auto: &liveAuto{currentID: "current", pendingID: "higher", pendingAt: time.Now(), pendingTo: "1080", onProcessor: true}}
	s.view = SessionView{State: "playing", Directive: &LiveDirective{Generation: 1, To: "1080"}}
	m.items["current"] = &session{view: SessionView{State: "playing"}}
	m.items["higher"] = &session{view: SessionView{ID: "higher", State: "failed"}, cancel: func() {}, done: closedDone()}
	m.tickAutomatic(s, time.Now())
	if s.auto.pendingID != "" || s.view.Directive != nil || s.view.SwitchStatus != "preparation_failed" || s.view.State != "playing" {
		t.Fatalf("the failed output is still waited for: %+v", s.view)
	}
}

func closedDone() chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}
