package winui

import (
	"strings"
	"testing"
	"time"
)

// The failure window's reference and setup's hours are in the PC's own
// format, as Windows words them for the person's locale.
func TestTimesAreInThePCsOwnFormat(t *testing.T) {
	at := time.Date(2026, 12, 18, 20, 16, 0, 0, time.Local)
	clock, both := localTime(at), localDateTime(at)
	if !strings.Contains(clock, "16") || strings.Count(clock, ":") > 1 || !strings.HasSuffix(both, ", "+clock) {
		t.Errorf("%q, %q", clock, both)
	}
	// Not Go's own layout: Windows' for this PC's locale.
	if want := localFormat(getTimeFormatEx, 0x2, "", at, "unused"); clock != want || clock == "unused" {
		t.Errorf("%q, not Windows' %q", clock, want)
	}
	// The date as the failure window's reference has it: the day, the
	// month's short name in the PC's language, and the year.
	month := localFormat(getDateFormatEx, 0, "MMM", at, "unused")
	if month == "unused" || !strings.HasPrefix(both, "18 "+month+" 2026, ") {
		t.Errorf("%q, with the month %q", both, month)
	}
}
