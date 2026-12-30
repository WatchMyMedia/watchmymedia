package db

import (
	"strings"
	"testing"
)

// Everyone is counted, and those with no language list of their own, of
// either kind, as playing with the household's: a list kept empty, or one
// that can't be read, is none. The count looks up each account's two lists
// by the preferences' key, never reading them all, on a database that has
// never been analyzed, as a real server's hasn't.
func TestCountLanguageFollowers(t *testing.T) {
	t.Parallel()
	conn, q := openTest(t)
	ctx := t.Context()
	if n, err := q.CountLanguageFollowers(ctx); err != nil || n != (CountLanguageFollowersRow{}) {
		t.Fatalf("no accounts: %+v %v", n, err)
	}
	prefs := map[string]map[string]string{
		"synthetic-admin":    nil,
		"synthetic-audio":    {"audio.languages": `["fr"]`},
		"synthetic-subtitle": {"subtitles.languages": `["de"]`, "audio.languages": `[]`},
		"synthetic-emptied":  {"audio.languages": `[]`, "subtitles.languages": `[]`, "subtitles.mode": "always"},
		"synthetic-unread":   {"audio.languages": `not a list`, "subtitles.languages": `{"en":1}`},
	}
	for name, kept := range prefs {
		id := insertUser(t, q, name, 0)
		for key, value := range kept {
			if err := q.UpsertUserPreference(ctx, UpsertUserPreferenceParams{UserID: id, Key: key, Value: value}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if n, err := q.CountLanguageFollowers(ctx); err != nil || n != (CountLanguageFollowersRow{People: 5, OnHousehold: 3}) {
		t.Errorf("counted %+v (%v), want 5 people and 3 on the household's", n, err)
	}

	plan := queryPlan(t, conn, "CountLanguageFollowers", countLanguageFollowers)
	looked := false
	for _, step := range plan {
		if strings.HasPrefix(step, "SCAN ") && step != "SCAN users" && !strings.HasPrefix(step, "SCAN users USING COVERING INDEX") {
			t.Errorf("reads more than the accounts:\n  %s", strings.Join(plan, "\n  "))
		}
		looked = looked || strings.Contains(step, "user_preferences") && strings.Contains(step, "(user_id=? AND key=?)")
	}
	if !looked {
		t.Errorf("doesn't look up each account's lists by key:\n  %s", strings.Join(plan, "\n  "))
	}
}
