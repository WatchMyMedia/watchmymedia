package settings

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

func TestHouseholdLanguages(t *testing.T) {
	t.Parallel()
	_, q := dbtest.Open(t)
	s, ctx := New(q), t.Context()
	audio, subtitles, err := s.HouseholdLanguages(ctx)
	if err != nil || audio == nil || subtitles == nil || len(audio)+len(subtitles) != 0 {
		t.Fatalf("a new server's: %v %v %v", audio, subtitles, err)
	}
	if err := s.SetHouseholdLanguages(ctx, KeyHouseholdAudioLanguages, []string{"fr", "en-GB"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHouseholdLanguages(ctx, KeySetupPutAway, []string{"fr"}); err == nil {
		t.Error("kept languages under another setting's key")
	}
	if audio, subtitles, _ = s.HouseholdLanguages(ctx); !slices.Equal(audio, []string{"fr", "en-GB"}) || len(subtitles) != 0 {
		t.Errorf("kept %v and %v", audio, subtitles)
	}
	if err := s.SetHouseholdLanguages(ctx, KeyHouseholdAudioLanguages, nil); err != nil {
		t.Fatal(err)
	}
	if audio, _, _ = s.HouseholdLanguages(ctx); audio == nil || len(audio) != 0 {
		t.Errorf("after clearing: %v", audio)
	}
	// A value that doesn't read, as one written by hand, is none.
	if err := q.SetSetting(ctx, db.SetSettingParams{Key: KeyHouseholdSubtitleLanguages, Value: "fr,de"}); err != nil {
		t.Fatal(err)
	}
	if _, subtitles, err = s.HouseholdLanguages(ctx); err != nil || len(subtitles) != 0 {
		t.Errorf("an unreadable list: %v %v", subtitles, err)
	}
}

func TestPutAway(t *testing.T) {
	t.Parallel()
	_, q := dbtest.Open(t)
	s, ctx := New(q), t.Context()
	if got, err := s.PutAway(ctx); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("a new server's: %v %v", got, err)
	}
	if got, err := s.ChangePutAway(ctx, []string{"subtitles", "live-tv:guide", "subtitles"}, nil); err != nil || !slices.Equal(got, []string{"subtitles", "live-tv:guide"}) {
		t.Errorf("adding: %v %v", got, err)
	}
	if got, err := s.ChangePutAway(ctx, []string{"away"}, []string{"subtitles", "not-there"}); err != nil || !slices.Equal(got, []string{"live-tv:guide", "away"}) {
		t.Errorf("adding and removing: %v %v", got, err)
	}
	for _, bad := range []string{"", "Away", "away from home", "away/home", "é", strings.Repeat("a", MaxPutAwayID+1), ":", "-", "::", "-subtitles", ":guide"} {
		if _, err := s.ChangePutAway(ctx, nil, []string{bad}); !errors.Is(err, ErrPutAway) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := s.ChangePutAway(ctx, []string{strings.Repeat("a", MaxPutAwayID), "7-day:x-"}, nil); err != nil {
		t.Errorf("an id of %d, and one starting with a digit: %v", MaxPutAwayID, err)
	}
	var more []string
	for i := range MaxPutAway - 4 {
		more = append(more, fmt.Sprintf("basic-%d", i))
	}
	if got, err := s.ChangePutAway(ctx, more, nil); err != nil || len(got) != MaxPutAway {
		t.Fatalf("filling: %d %v", len(got), err)
	}
	if _, err := s.ChangePutAway(ctx, []string{"one-more"}, nil); !errors.Is(err, ErrPutAway) {
		t.Errorf("one too many: %v", err)
	}
	if got, _ := s.PutAway(ctx); len(got) != MaxPutAway || slices.Contains(got, "one-more") {
		t.Errorf("a refused change kept %v", got)
	}
}

func TestAwayAnswer(t *testing.T) {
	t.Parallel()
	_, q := dbtest.Open(t)
	s, ctx := New(q), t.Context()
	for _, c := range []struct{ kept, want string }{{"", ""}, {"home", "home"}, {"away", "away"}, {"elsewhere", ""}} {
		if err := q.SetSetting(ctx, db.SetSettingParams{Key: KeyAwayAnswer, Value: c.kept}); err != nil {
			t.Fatal(err)
		}
		if got := s.AwayAnswer(ctx); got != c.want {
			t.Errorf("kept %q, read %q", c.kept, got)
		}
	}
}
