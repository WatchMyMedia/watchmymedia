package winui

import (
	"slices"
	"testing"
	"time"
)

// Back stands just left of the page's own button, Other at the far left,
// and Back goes to the right edge on a page with no button of its own.
func TestTheFooterPutsBackBesideThePagesButton(t *testing.T) {
	o, b, p := footer(14, 286, 60, 50, 70)
	if o != 14 || p != 216 || b != 216-6-50 {
		t.Errorf("%d %d %d", o, b, p)
	}
	if _, b, p := footer(14, 286, 0, 50, 0); b != 236 || p != 0 {
		t.Errorf("Back alone at %d", b)
	}
}

// A button is as wide as its words, with room for the shield, and never
// narrower than Windows' least.
func TestAButtonIsAsWideAsItsWords(t *testing.T) {
	if w := buttonWidth(20, false); w != buttonLeast {
		t.Errorf("short words: %d", w)
	}
	if w := buttonWidth(110, false); w != 126 {
		t.Errorf("long words: %d", w)
	}
	if w := buttonWidth(110, true); w != 138 {
		t.Errorf("with the shield: %d", w)
	}
	if got := row(14, 60, 80); !slices.Equal(got, []int16{14, 80}) {
		t.Errorf("a row at %v", got)
	}
	if u := toUnits(15, 6, 4); u != 10 {
		t.Errorf("15 pixels at 6 a 4 units: %d", u)
	}
}

// The test's bar fills over its minute, and waits short of the end.
func TestTheTestsBarFillsOverAMinute(t *testing.T) {
	for d, want := range map[time.Duration]int{0: 0, 30 * time.Second: 500, 54 * time.Second: 900, time.Minute: 950, 3 * time.Minute: 950} {
		if got := filled(d); got != want {
			t.Errorf("after %s: %d, not %d", d, got, want)
		}
	}
}
