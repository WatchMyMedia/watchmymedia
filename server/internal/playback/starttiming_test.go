package playback

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// clock is a test clock that moves only when told to.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func stepNames(steps []StartTimingStep) []string {
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.Name
	}
	return names
}

func TestStartTimingSteps(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	timing := NewStartTiming(c.now)
	c.advance(40 * time.Millisecond)
	timing.Mark("path")
	c.advance(2 * time.Second)
	timing.Mark("process_slot")
	c.advance(10 * time.Millisecond)
	timing.Mark("path") // a step marked again adds to its time
	c.advance(5 * time.Millisecond)
	total, steps := timing.Finish()
	if got := strings.Join(stepNames(steps), ","); got != "path,process_slot,rest" {
		t.Fatalf("steps %s", got)
	}
	if steps[0].Ms != 50 || steps[1].Ms != 2000 || steps[2].Ms != 5 {
		t.Fatalf("times %+v", steps)
	}
	if total != 2055*time.Millisecond {
		t.Fatalf("total %v", total)
	}
	c.advance(time.Minute)
	timing.Mark("late")
	if again, steps := timing.Finish(); again != total || len(steps) != 3 {
		t.Fatalf("a mark after Finish counted: %v %+v", again, steps)
	}
}

func TestStartTimingIgnoresNoTiming(t *testing.T) {
	var timing *StartTiming
	timing.Mark("path")
	if total, steps := timing.Finish(); total != 0 || steps != nil {
		t.Fatal("nil timing reported steps")
	}
	MarkStart(context.Background(), "path")
	if StartTimingFrom(context.Background()) != nil {
		t.Fatal("a context without a timing returned one")
	}
	rec := timing.Log(slog.New(slog.DiscardHandler), SlowStart, "file", "direct", false)
	if rec.Kind != "file" || rec.TotalMs != 0 {
		t.Fatalf("record %+v", rec)
	}
}

func TestStartTimingCarriedByContext(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	timing := NewStartTiming(c.now)
	ctx := WithStartTiming(context.Background(), timing)
	c.advance(time.Second)
	MarkStart(ctx, "storage")
	if _, steps := timing.Finish(); len(steps) != 1 || steps[0].Name != "storage" || steps[0].Ms != 1000 {
		t.Fatalf("steps %+v", steps)
	}
}

func TestSlowStartWarnsWithEveryStep(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := &clock{t: time.Unix(0, 0)}
	slow := NewStartTiming(c.now)
	c.advance(10 * time.Millisecond)
	slow.Mark("sidecars")
	c.advance(SlowStart)
	slow.Mark("first_segment")
	rec := slow.Log(log, SlowStart, "file", "transcode", false, "file", 7)
	line := buf.String()
	for _, want := range []string{"level=WARN", `msg="slow playback start"`, "kind=file", "mode=transcode", "file=7",
		"total_ms=3010", "steps_ms.sidecars=10", "steps_ms.first_segment=3000"} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %s in %s", want, line)
		}
	}
	if rec.TotalMs != 3010 || len(rec.Steps) != 2 {
		t.Fatalf("record %+v", rec)
	}

	buf.Reset()
	quick := NewStartTiming(c.now)
	c.advance(100 * time.Millisecond)
	quick.Mark("path")
	quick.Log(log, SlowStart, "live", "video", false)
	if line := buf.String(); !strings.Contains(line, "level=DEBUG") || !strings.Contains(line, `msg="playback start timing"`) {
		t.Fatalf("quick start: %s", line)
	}
}

func TestRecentStartsKeepTheLatest(t *testing.T) {
	m := &Manager{}
	for i := range recentStarts + 8 {
		m.RecordStart(StartRecord{TotalMs: int64(i)})
	}
	recent := m.RecentStarts()
	if len(recent) != recentStarts || recent[0].TotalMs != 8 || recent[len(recent)-1].TotalMs != recentStarts+7 {
		t.Fatalf("kept %d, first %d, last %d", len(recent), recent[0].TotalMs, recent[len(recent)-1].TotalMs)
	}
}
