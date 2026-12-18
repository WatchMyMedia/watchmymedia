package workers

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// cutOff holds the worker's files from arriving, as a worker's network
// going away part way through a run would, and kills it once one is held:
// its run is part way, with a piece on its way.
func (p *pool) cutOff(t *testing.T, name string, kill func()) {
	t.Helper()
	p.holdPuts.Store(true)
	eventually(t, "the worker sent nothing more", func() bool { return p.held.Load() > 0 })
	kill()
	eventually(t, "the worker is still listed as joined", func() bool { return p.state(t, name) == StateNotAnswering })
	p.holdPuts.Store(false)
}

// local starts a play of path on m and waits for its run to stop.
func local(t *testing.T, m *playback.Manager, path string, info *probe.MediaInfo, req playback.Request) *playback.Session {
	t.Helper()
	s, _ := start(t, m, path, info, req)
	waitPaused(t, s)
	return s
}

// allSegments are the first n segments' numbers.
func allSegments(n int) []int {
	all := make([]int, n)
	for k := range all {
		all[k] = k
	}
	return all
}

// A play whose worker goes away part way through a run carries on, from
// the first piece missing, on another worker of the same kind, whose
// pieces follow the first one's byte for byte; and a play on a worker an
// admin pauses moves its next run to another.
func TestPlayMovesOffAWorker(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	t.Parallel()
	caps := softwareCaps(ffmpeg)

	t.Run("lost part way", func(t *testing.T) {
		t.Parallel()
		long := clip(t, ffmpeg, 240)
		info := probeClip(t, ffprobe, long)
		plain := playback.Request{Profile: convertTo}
		p := newServer(t, ffmpeg, caps)
		aheadOf(p.m, 5*time.Minute)
		_, kill := p.run(t, ffmpeg, caps, nil)
		p.join(t, ffmpeg, caps, func(c *ClientConfig) { c.Name = "cellar" })
		here := localManager(t, ffmpeg, caps, 5*time.Minute)

		s, _ := start(t, p.m, long, info, plain)
		if s.Machine() != "attic" {
			t.Fatalf("the play runs on %q", s.Machine())
		}
		p.cutOff(t, "attic", kill)
		// The run on cellar starts where attic's pieces end, so its pieces
		// carry on from them: the same init segment, and no gap. They are
		// not the same bytes as one run going through, here or on a
		// worker: a run's fragments are numbered from 1, and its sound is
		// encoded from where it started.
		_, init, segs := segments(t, s, allSegments(40))
		_, localInit, _ := segments(t, local(t, here, long, info, plain), nil)
		if !bytes.Equal(init, localInit) {
			t.Error("the init segment differs from this server's")
		}
		checkContinuous(t, ffprobe, init, segs, 239.9)
		if s.Machine() != "cellar" {
			t.Errorf("the play went on on %q", s.Machine())
		}
		if w := p.worker(t, "cellar"); w.Used != 1 {
			t.Errorf("places held on cellar: %d", w.Used)
		}
		p.m.Stop(s.ID)
		eventually(t, "the play's place on cellar was not given back", func() bool { return p.worker(t, "cellar").Used == 0 })
	})

	t.Run("its key revoked", func(t *testing.T) {
		t.Parallel()
		src := clip(t, ffmpeg, 90)
		info := probeClip(t, ffprobe, src)
		p := newServer(t, ffmpeg, caps)
		aheadOf(p.m, 30*time.Second)
		key, made, err := p.srv.MakeKey(context.Background(), "attic's")
		if err != nil {
			t.Fatal(err)
		}
		p.join(t, ffmpeg, caps, func(c *ClientConfig) { c.Key = key })
		p.join(t, ffmpeg, caps, func(c *ClientConfig) { c.Name = "cellar" })
		s, _ := start(t, p.m, src, info, playback.Request{Profile: convertTo})
		if s.Machine() != "attic" {
			t.Fatalf("the play runs on %q", s.Machine())
		}
		if err := p.srv.RevokeKey(context.Background(), made.ID); err != nil {
			t.Fatal(err)
		}
		_, init, segs := segments(t, s, allSegments(15))
		checkContinuous(t, ffprobe, init, segs, 89.9)
		if s.Machine() != "cellar" {
			t.Errorf("the play went on on %q", s.Machine())
		}
	})

	t.Run("paused", func(t *testing.T) {
		t.Parallel()
		src := clip(t, ffmpeg, 90)
		info := probeClip(t, ffprobe, src)
		p := newServer(t, ffmpeg, caps)
		aheadOf(p.m, 30*time.Second)
		p.join(t, ffmpeg, caps, nil)
		p.join(t, ffmpeg, caps, func(c *ClientConfig) { c.Name = "cellar" })
		s, _ := start(t, p.m, src, info, playback.Request{Profile: convertTo})
		if s.Machine() != "attic" {
			t.Fatalf("the play runs on %q", s.Machine())
		}
		waitPaused(t, s)
		if err := p.srv.SetPaused(context.Background(), "attic", true); err != nil {
			t.Fatal(err)
		}
		_, init, segs := segments(t, s, allSegments(15))
		checkContinuous(t, ffprobe, init, segs, 89.9)
		if s.Machine() != "cellar" {
			t.Errorf("the play went on on %q", s.Machine())
		}
		if w := p.worker(t, "attic"); w.Used != 0 || !w.SafeToStop {
			t.Errorf("the paused worker: %+v", w)
		}
	})

	// Paused with only another kind of machine left, whose init segment
	// would differ, the play finishes where it is rather than ending.
	t.Run("paused, nowhere alike", func(t *testing.T) {
		t.Parallel()
		src := clip(t, ffmpeg, 90)
		info := probeClip(t, ffprobe, src)
		here := caps
		here.MaxHeight = 2160
		if caps.MaxHeight == 2160 {
			here.MaxHeight = 4320
		}
		p := newServer(t, otherEncoder(t, ffmpeg), here)
		aheadOf(p.m, 30*time.Second)
		p.join(t, ffmpeg, caps, nil)
		s, _ := start(t, p.m, src, info, playback.Request{Profile: convertTo})
		if s.Machine() != "attic" {
			t.Fatalf("the play runs on %q", s.Machine())
		}
		waitPaused(t, s)
		if err := p.srv.SetPaused(context.Background(), "attic", true); err != nil {
			t.Fatal(err)
		}
		_, init, segs := segments(t, s, allSegments(15))
		checkContinuous(t, ffprobe, init, segs, 89.9)
		if s.Machine() != "attic" {
			t.Errorf("the play went on on %q", s.Machine())
		}
		if w := p.worker(t, "attic"); w.Used != 1 || w.SafeToStop {
			t.Errorf("the paused worker: %+v", w)
		}
	})
}

// otherEncoder is an ffmpeg whose output names its video track otherwise,
// standing in for a machine whose encoder writes another init segment.
func otherEncoder(t *testing.T, ffmpeg string) string {
	t.Helper()
	return wrapFFmpeg(t, ffmpeg, `n=$#
i=0
for a; do
	i=$((i+1))
	if [ "$i" -eq "$n" ]; then
		set -- "$@" -metadata:s:v:0 handler_name=Elsewhere "$a"
	else
		set -- "$@" "$a"
	fi
done
shift "$n"`)
}

// A play whose only worker goes away, with this server the only machine
// left to take it, whose init segment differs, ends cleanly: its requests
// say the session is over, and the play started again under its ID runs
// here.
func TestPlayEndsWhenNoMachineMakesItsInit(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	t.Parallel()
	caps := softwareCaps(ffmpeg)
	long := clip(t, ffmpeg, 240)
	info := probeClip(t, ffprobe, long)
	plain := playback.Request{Profile: convertTo}
	p := newServer(t, otherEncoder(t, ffmpeg), caps)
	aheadOf(p.m, 5*time.Minute)
	_, kill := p.run(t, ffmpeg, caps, nil)

	s, _ := start(t, p.m, long, info, plain)
	if s.Machine() != "attic" {
		t.Fatalf("the play runs on %q", s.Machine())
	}
	if _, _, err := s.VODFile(context.Background(), playback.VODInit); err != nil {
		t.Fatal(err)
	}
	p.cutOff(t, "attic", kill)
	_, _, err := s.VODFile(context.Background(), "v00039.m4s")
	if !errors.Is(err, playback.ErrStopped) {
		t.Fatalf("a segment of the moved play: %v", err)
	}
	eventually(t, "the session did not end", func() bool { return len(p.m.Sessions()) == 0 })

	spec, release := placedSpec(t, p.m, long, info, plain)
	spec.PlayID = s.PlayID
	again, err := p.m.Start(context.Background(), spec)
	release()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.m.Stop(again.ID) })
	if again.Machine() != "" {
		t.Errorf("started again on %q", again.Machine())
	}
	if _, _, err := again.VODFile(context.Background(), "v00039.m4s"); err != nil {
		t.Errorf("the play started again: %v", err)
	}
}
