package watchstate

import (
	"testing"

	"watchmymedia/server/internal/db"
)

// When two copies of a title become one, the state that is further along
// stays: finished over unfinished, then whichever was saved later.
func TestFurther(t *testing.T) {
	state := func(finished bool, at string) db.WatchState {
		s := db.WatchState{UpdatedAt: at}
		if finished {
			s.Completed = 1
		}
		return s
	}
	for _, c := range []struct {
		name     string
		src, dst db.WatchState
		want     bool
	}{
		{"finished over a later start", state(true, "2026-01-01"), state(false, "2026-01-02"), true},
		{"a later start does not beat finished", state(false, "2026-01-02"), state(true, "2026-01-01"), false},
		{"the later of two finished", state(true, "2026-01-02"), state(true, "2026-01-01"), true},
		{"the earlier of two finished", state(true, "2026-01-01"), state(true, "2026-01-02"), false},
		{"the later of two unfinished", state(false, "2026-01-02"), state(false, "2026-01-01"), true},
		{"saved at the same moment, the kept copy stays", state(false, "2026-01-01"), state(false, "2026-01-01"), false},
	} {
		if got := further(c.src, c.dst); got != c.want {
			t.Errorf("%s: further = %v, want %v", c.name, got, c.want)
		}
	}
}
