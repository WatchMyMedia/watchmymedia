package activity

import (
	"testing"
	"time"

	"watchmymedia/server/internal/logline/linetest"
)

// A step Automatic takes is a line of the play's, once however often the
// player has to be told.
func TestAutomaticStepIsLogged(t *testing.T) {
	tr, c, _ := newTracker(t, noMin())
	var logged *linetest.Lines
	tr.log, logged = linetest.New()
	id := beginAuto(t, tr, "auto", "original", 40_000_000)
	told := 0
	for range 5 {
		c.add(5 * time.Second)
		d, err := tr.Heartbeat(t.Context(), id, 1, 0, Report{State: StateBuffering, BufferedMs: 500, ThroughputBps: 6_000_000})
		if err != nil {
			t.Fatal(err)
		}
		if d != nil {
			told++
		}
	}
	of := logged.Of("Automatic changes the quality")
	if told != 2 || len(of) != 1 || of[0].Play != id || of[0].Attr("to") != "720" || of[0].Attr("why") == "" {
		t.Errorf("told %d times, logged %q", told, logged.Texts())
	}
}
