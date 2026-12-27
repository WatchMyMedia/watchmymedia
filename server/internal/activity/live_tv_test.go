package activity

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"
)

func watchedLive(tr *Tracker, at time.Time, id, number, name string, d time.Duration) {
	tr.CountLive(LiveCount{ChannelID: id, Number: number, Name: name, At: at, Watched: d, Viewing: true})
}

func liveRows(t *testing.T, conn *sql.DB) int {
	t.Helper()
	var n int
	if err := conn.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM live_tv_daily`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLiveTVAddsUpByDayAndChannel(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	ctx, today := t.Context(), c.now()
	empty, err := tr.LiveTV(ctx, 0)
	if err != nil || len(empty.Days) != 1 || len(empty.Channels) != 0 || empty.Previous != nil || empty.KnownFrom != "" {
		t.Fatalf("with nothing watched: %+v %v", empty, err)
	}

	day := func(ago int) time.Time { return today.AddDate(0, 0, -ago) }
	watchedLive(tr, day(12), "old", "9.1", "City 9", time.Hour)
	watchedLive(tr, day(8), "a", "7.1", "Harbor", 2*time.Hour)
	watchedLive(tr, day(2), "a", "7.1", "Harbor 7", time.Hour)
	watchedLive(tr, day(2), "b", "4.1", "Metro News", 90*time.Minute)
	if err := tr.SaveLive(ctx); err != nil {
		t.Fatal(err)
	}
	// More of a viewing that is counted already, once it is saved.
	tr.CountLive(LiveCount{ChannelID: "a", Number: "7.1", Name: "Harbor 7", At: today, Watched: 30 * time.Minute})
	// The same channel from a tuner that was added again.
	watchedLive(tr, day(1), "a2", "7.1", "Harbor 7", 15*time.Minute)
	tr.CountLive(LiveCount{ChannelID: "s", Number: "24.1", Name: "Sports 24", At: today, Refused: true})
	for range 2 { // the second has nothing to add
		if err := tr.SaveLive(ctx); err != nil {
			t.Fatal(err)
		}
	}

	got, err := tr.LiveTV(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	minutes := func(m int64) int64 { return m * 60_000 }
	if want := (LiveTotals{Viewings: 3, PlayedMs: minutes(195), Refused: 1}); got.LiveTotals != want {
		t.Errorf("seven days add up to %+v, want %+v", got.LiveTotals, want)
	}
	if got.Previous != nil {
		t.Errorf("the seven days before begin before any total, yet are %+v", *got.Previous)
	}
	if got.KnownFrom != "2026-10-17" {
		t.Errorf("known from %q", got.KnownFrom)
	}
	if len(got.Days) != 7 || got.Days[0].Day != "2026-10-23" || got.Days[6].Day != "2026-10-29" ||
		got.Days[4].LiveTotals != (LiveTotals{Viewings: 2, PlayedMs: minutes(150)}) || got.Days[3].LiveTotals != (LiveTotals{}) ||
		got.Days[6].LiveTotals != (LiveTotals{PlayedMs: minutes(30), Refused: 1}) {
		t.Errorf("days: %+v", got.Days)
	}
	want := []LiveChannel{
		{Number: "7.1", Name: "Harbor 7", Viewings: 2, PlayedMs: minutes(105), LastDay: "2026-10-29"},
		{Number: "4.1", Name: "Metro News", Viewings: 1, PlayedMs: minutes(90), LastDay: "2026-10-27"},
		{Number: "24.1", Name: "Sports 24", Refused: 1},
	}
	if !slices.Equal(got.Channels, want) {
		t.Errorf("channels: %+v\nwant %+v", got.Channels, want)
	}

	// Six days, whose six before begin the day after the first total.
	if got, err = tr.LiveTV(ctx, 6); err != nil || got.Previous == nil || got.Previous.PlayedMs != minutes(120) || got.Previous.Viewings != 1 {
		t.Errorf("the six days before: %+v %v", got.Previous, err)
	}
	// All time starts at the first, and calls a channel what it was last called.
	if got, err = tr.LiveTV(ctx, 0); err != nil || got.Previous != nil || len(got.Days) != 13 || got.Days[0].Day != "2026-10-17" || got.PlayedMs != minutes(375) ||
		len(got.Channels) != 4 || got.Channels[0].Name != "Harbor 7" || got.Channels[0].PlayedMs != minutes(225) {
		t.Errorf("all time: %+v %v", got, err)
	}
	if n := liveRows(t, conn); n != 7 {
		t.Errorf("%d rows are kept, want one for each channel and day, 7", n)
	}
}

// What the database doesn't take stays to be written, with what is counted
// meanwhile.
func TestLiveTVKeepsWhatWasNotSaved(t *testing.T) {
	t.Parallel()
	tr, c, conn := newTracker(t, noMin())
	watchedLive(tr, c.now(), "a", "7.1", "Harbor 7", time.Hour)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := tr.SaveLive(gone); err == nil {
		t.Fatal("saved with a context that is over")
	}
	watchedLive(tr, c.now(), "a", "7.1", "Harbor 7", time.Hour)
	if n := liveRows(t, conn); n != 0 {
		t.Fatalf("%d rows before it could be saved", n)
	}
	tr.Close()
	if got, err := tr.LiveTV(t.Context(), 1); err != nil || got.Viewings != 2 || got.PlayedMs != (2*time.Hour).Milliseconds() {
		t.Errorf("saved %+v %v", got.LiveTotals, err)
	}
}

// Totals go with the statistics: kept when only the history is trimmed.
func TestLiveTVIsTrimmedWithTheStatistics(t *testing.T) {
	t.Parallel()
	for _, trimmed := range []bool{false, true} {
		tr, c, conn := newTracker(t, Config{RetentionDays: 30, TrimStats: trimmed})
		watchedLive(tr, c.now().AddDate(0, 0, -31), "a", "7.1", "Harbor 7", time.Hour)
		watchedLive(tr, c.now().AddDate(0, 0, -30), "a", "7.1", "Harbor 7", time.Hour)
		if err := tr.SaveLive(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := tr.Trim(t.Context()); err != nil {
			t.Fatal(err)
		}
		want := 2
		if trimmed {
			want = 1
		}
		if n := liveRows(t, conn); n != want {
			t.Errorf("with the statistics trimmed %v, %d days are kept, want %d", trimmed, n, want)
		}
	}
}

func TestLiveTVWithoutADatabase(t *testing.T) {
	t.Parallel()
	tr := New(nil, nil, quiet(), Options{})
	watchedLive(tr, time.Now(), "a", "7.1", "Harbor 7", time.Hour)
	tr.Close()
	if got, err := tr.LiveTV(t.Context(), 30); err != nil || got.Days == nil || got.Channels == nil || got.Viewings != 0 {
		t.Errorf("%+v %v", got, err)
	}
}
