package winui

import (
	"sync/atomic"
	"testing"
)

// Try again repeats the step in the switch that failed, while it still
// holds the flag a second switch would wait for, until it is done or the
// person stops choosing it.
func TestTryAgainRepeatsTheStepInTheSameSwitch(t *testing.T) {
	var switching atomic.Bool
	for _, c := range []struct {
		name  string
		tries []bool // whether each failed try is tried again
		done  int    // the try that is done, from 1; 0 for none
		want  bool
		ran   int
	}{
		{"done at once", nil, 1, true, 1},
		{"failed, not tried again", []bool{false}, 0, false, 1},
		{"tried again twice", []bool{true, true}, 3, true, 3},
		{"tried again, then stopped", []bool{true, false}, 0, false, 2},
	} {
		if !switching.CompareAndSwap(false, true) {
			t.Fatal("a switch still held the flag")
		}
		ran := 0
		got := untilDone(func() (bool, bool) {
			ran++
			if !switching.Load() {
				t.Errorf("%s: try %d ran outside its switch", c.name, ran)
			}
			if ran == c.done {
				return true, false
			}
			return false, c.tries[ran-1]
		})
		switching.Store(false)
		if got != c.want || ran != c.ran {
			t.Errorf("%s: done %v after %d tries, want %v after %d", c.name, got, ran, c.want, c.ran)
		}
	}
}
