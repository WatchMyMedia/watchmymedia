package winui

import (
	"testing"

	"watchmymedia/windows/internal/service"
)

// Try again, in the window that says a move into or out of the worker
// service failed, runs the move again in the same switch; Close ends it.
func TestTryAgainAfterAFailedMoveRunsItAgain(t *testing.T) {
	wasStep, wasFollow, wasFailed := moveStep, followMove, moveFailed
	defer func() { moveStep, followMove, moveFailed = wasStep, wasFollow, wasFailed }()
	w := testWorker(t)
	for _, move := range []struct {
		name string
		do   func() bool
	}{
		{"into the service", w.installService},
		{"out of it", func() bool { return w.removeService("Switching back") }},
	} {
		for _, again := range []bool{true, false} {
			steps, told := 0, 0
			moveStep = func(*service.Message, func(service.Message) *service.Message, ...string) (*step, error) {
				steps++
				return &step{}, nil
			}
			// It fails twice, then goes through.
			followMove = func(*app, *step, string, []stage, int64, string) (uint32, service.Progress) {
				if steps == 3 {
					return 0, service.Progress{OK: true}
				}
				return 1, service.Progress{Message: "The worker service didn't start."}
			}
			moveFailed = func(_ *app, p service.Progress, _, _, _ string) bool {
				told++
				return again
			}
			done := move.do()
			if want := map[bool][3]int{true: {1, 3, 2}, false: {0, 1, 1}}[again]; done != (want[0] == 1) || steps != want[1] || told != want[2] {
				t.Errorf("%s, Try again %v: done %v after %d steps, told %d times", move.name, again, done, steps, told)
			}
		}
	}
}
