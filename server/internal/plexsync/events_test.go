package plexsync

import (
	"fmt"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/plex"
	"watchmymedia/server/internal/plex/plextest"
	"watchmymedia/server/internal/settings"
)

func TestHistoryDeletionEventsDescribeOnlyCommittedOwnerChanges(t *testing.T) {
	e, c := runEnv(t)
	e.seedHistory()
	viewing := historyEvent("902", 706, plex.Item{RatingKey: "108", Type: "movie", LibrarySectionID: "1", Title: "Copper", ExternalIDs: plex.ExternalIDs{TMDB: "810003"}})
	e.f.Set(func(f *plextest.Fake) {
		f.HistoryEvents["owner"]["1"] = append(f.HistoryEvents["owner"]["1"], viewing)
		f.HistoryEvents["synthetic-server-706"] = map[string][]plex.HistoryEvent{"1": {viewing}}
	})
	e.tickRun(c, e.previewRun(c, false))
	e.svc.bus = events.NewBus()
	changes, stop := e.svc.bus.Subscribe()
	defer stop()
	owner, err := e.svc.History(t.Context(), e.admin, HistoryFilter{})
	if err != nil || len(owner.Items) != 1 {
		t.Fatalf("owner history %+v %v", owner, err)
	}
	viewer, err := e.svc.History(t.Context(), e.viewer, HistoryFilter{})
	if err != nil || len(viewer.Items) != 1 {
		t.Fatalf("viewer history %+v %v", viewer, err)
	}
	read := func(user int64) PlexHistoryChanged {
		t.Helper()
		select {
		case event := <-changes:
			if event.Type != "plex.history.changed" || event.To == nil || event.To.UserID != user || !event.To.Private || event.For(999, true, true) {
				t.Fatalf("history change exposed another person's data: %+v", event)
			}
			change, ok := event.Data.(PlexHistoryChanged)
			if !ok {
				t.Fatalf("unregistered history payload: %T", event.Data)
			}
			return change
		default:
			t.Fatal("successful change published no event")
			return PlexHistoryChanged{}
		}
	}
	if err := e.svc.DeleteHistory(t.Context(), e.admin, owner.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	deleted := read(e.admin)
	if deleted.Cleared || len(deleted.DeletedIDs) != 1 || deleted.DeletedIDs[0] != owner.Items[0].ID {
		t.Fatalf("deleted identity missing: %+v", deleted)
	}
	if remaining, err := e.svc.History(t.Context(), e.admin, HistoryFilter{}); err != nil || len(remaining.Items) != 0 {
		t.Fatalf("event preceded its committed deletion: %+v %v", remaining, err)
	}
	if err := e.svc.DeleteHistory(t.Context(), e.admin, viewer.Items[0].ID); reasonCode(err) != "history_not_found" {
		t.Fatalf("another person's event was deleted: %v", err)
	}
	select {
	case event := <-changes:
		t.Fatalf("failed change published an event: %+v", event)
	default:
	}
	if err := e.svc.ClearHistory(t.Context(), e.viewer); err != nil {
		t.Fatal(err)
	}
	if cleared := read(e.viewer); !cleared.Cleared || len(cleared.DeletedIDs) != 0 {
		t.Fatalf("clear event missing: %+v", cleared)
	}
}

// How much history a person has isn't counted again for every page they ask
// for, and is right after each thing that changes it.
func TestHistoryTotalIsKeptUntilTheHistoryChanges(t *testing.T) {
	e, c := runEnv(t)
	ctx := t.Context()
	first := 0
	importMore := func(n int) {
		t.Helper()
		e.f.Set(func(f *plextest.Fake) {
			if f.HistoryEvents["owner"] == nil {
				f.HistoryEvents["owner"] = map[string][]plex.HistoryEvent{}
			}
			for range n {
				first++
				ev := historyEvent(fmt.Sprint(5000+first), 1, plex.Item{RatingKey: "101", Type: "movie", LibrarySectionID: "1", Title: "Beacon", ExternalIDs: plex.ExternalIDs{TMDB: "810001"}})
				ev.ViewedAt = ev.ViewedAt.Add(-time.Duration(first) * time.Second)
				f.HistoryEvents["owner"]["1"] = append(f.HistoryEvents["owner"]["1"], ev)
			}
		})
		e.tickRun(c, e.previewRun(c, false))
	}
	total := func(want int64) PlexHistoryList {
		t.Helper()
		l, err := e.svc.History(ctx, e.admin, HistoryFilter{})
		if err != nil || l.Total == nil || *l.Total != want || l.TotalCapped {
			t.Fatalf("history has %+v (%v), want %d", l, err, want)
		}
		return l
	}
	exec := func(q string) {
		t.Helper()
		if _, err := e.conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	total(0)
	importMore(70)
	l := total(70)
	// Behind the service's back, so only a new count could tell.
	exec(`DELETE FROM plex_history_events WHERE id = (SELECT MIN(id) FROM plex_history_events)`)
	total(70)
	if f, err := e.svc.History(ctx, e.admin, HistoryFilter{Type: "movie"}); err != nil || *f.Total != 69 {
		t.Errorf("a filtered history: %+v, %v", f, err)
	}
	total(70)
	if err := e.svc.DeleteHistory(ctx, e.admin, l.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	total(68)
	// One with less than a page to it says so without counting.
	exec(`DELETE FROM plex_history_events WHERE id NOT IN (SELECT id FROM plex_history_events ORDER BY id LIMIT 20)`)
	total(20)
	// A week on, the import reads all of Plex's history again.
	now := e.svc.now().Add(8 * 24 * time.Hour)
	e.svc.now = func() time.Time { return now }
	importMore(60)
	total(129)
	// Old history goes as time passes, or at once when less of it is kept.
	exec(`UPDATE plex_history_events SET viewed_at = strftime('%Y-%m-%dT%H:%M:%fZ', viewed_at, '-20 days') WHERE id IN (SELECT id FROM plex_history_events ORDER BY id LIMIT 25)`)
	if err := e.q.SetSetting(ctx, db.SetSettingParams{Key: settings.KeyActivityRetention, Value: "30"}); err != nil {
		t.Fatal(err)
	}
	total(129)
	now = now.Add(11 * 24 * time.Hour)
	total(104)
	if err := e.q.SetSetting(ctx, db.SetSettingParams{Key: settings.KeyActivityRetention, Value: "10"}); err != nil {
		t.Fatal(err)
	}
	total(0)
	if err := e.svc.ClearHistory(ctx, e.admin); err != nil {
		t.Fatal(err)
	}
	total(0)
}
