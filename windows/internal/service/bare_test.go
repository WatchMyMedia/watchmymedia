package service

import (
	"testing"
	"time"

	"watchmymedia/windows/internal/worker"
)

// The update task and the service compare versions bare, whichever form
// the server, the tray or the record wrote them in.
func TestTheUpdateTaskTakesBothFormsOfAVersion(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct{ v, installed string }{{"v3.3.0", "3.3.0"}, {"3.3.0", "v3.3.0"}, {"v3.3.0", "v3.3.0"}} {
		if try, why, _ := Decide(c.v, c.installed, Attempt{}, now, ByService); try || why != "" {
			t.Errorf("%s over %s: %v %q", c.v, c.installed, try, why)
		}
	}
	for _, c := range []struct{ v, installed string }{{"v3.3.1", "3.3.0"}, {"3.3.1", "v3.3.0"}} {
		if try, _, _ := Decide(c.v, c.installed, Attempt{}, now, ByService); !try {
			t.Errorf("%s over %s wasn't installed", c.v, c.installed)
		}
	}
	failed := Attempt{Version: "3.3.1", At: now, Problem: "it stopped with code 1", Service: Waits{Failures: 1, FailedAt: now}}
	if !failed.Failed("v3.3.1") || !failed.Failed("3.3.1") || failed.Failed("3.3.2") {
		t.Error("a failed try isn't the version's whichever its form")
	}
	if try, _, _ := Decide("v3.3.1", "3.3.0", failed, now.Add(time.Minute), ByService); try {
		t.Error("tried v3.3.1 again within the hour of 3.3.1 failing")
	}
	// The service asks for the server's version once, and never for the
	// one installed.
	view := func(v string) worker.View {
		return worker.View{Have: true, Status: worker.Status{Update: &worker.Update{Version: v}}}
	}
	for _, c := range []struct{ server, installed, asked, want string }{
		{"v3.3.1", "v3.3.0", "", "3.3.1"},
		{"3.3.1", "3.3.0", "", "3.3.1"},
		{"v3.3.1", "3.3.1", "", ""},
		{"3.3.1", "v3.3.1", "", ""},
		{"v3.3.1", "3.3.0", "3.3.1", ""},
	} {
		if got := wanted(view(c.server), c.installed, c.asked); got != c.want {
			t.Errorf("the server on %s, %s installed, %q asked: asked for %q", c.server, c.installed, c.asked, got)
		}
	}
	if wanted(worker.View{Have: true}, "3.3.0", "") != "" {
		t.Error("asked with no version to update to")
	}
}
