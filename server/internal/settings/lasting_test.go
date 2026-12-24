package settings

import (
	"errors"
	"testing"
	"time"

	"watchmymedia/server/internal/db/dbtest"
)

type untilNoon struct {
	Name  string    `json:"name"`
	Until time.Time `json:"until"`
}

func (u untilNoon) Ends() time.Time { return u.Until }

// A value with an end of its own is kept while it stands, given back as
// ended once it doesn't, and leaves nothing behind when none stands.
func TestLasting(t *testing.T) {
	t.Parallel()
	_, q := dbtest.Open(t)
	s, ctx := New(q), t.Context()
	now := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	const key = "test.lasting"

	if standing, ended, err := GetLasting[untilNoon](ctx, s, key, now); err != nil || len(standing)+len(ended) != 0 {
		t.Fatalf("before any was kept: %v, %v, %v", standing, ended, err)
	}
	if err := SetLasting(ctx, s, key, now, []untilNoon{{"over", now}, {"short", now.Add(time.Minute)}, {"long", now.Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	standing, ended, err := GetLasting[untilNoon](ctx, s, key, now.Add(time.Minute))
	if err != nil || len(standing) != 1 || standing[0].Name != "long" || len(ended) != 1 || ended[0].Name != "short" {
		t.Errorf("a minute later: standing %v, ended %v, %v", standing, ended, err)
	}
	if err := SetLasting(ctx, s, key, now.Add(2*time.Hour), standing); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get(ctx, key, ""); v != "" {
		t.Errorf("with none standing the setting holds %q", v)
	}
	if err := s.Set(ctx, key, "not a list"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := GetLasting[untilNoon](ctx, s, key, now); !errors.Is(err, ErrUnreadable) {
		t.Errorf("a setting that holds something else: %v", err)
	}
}
