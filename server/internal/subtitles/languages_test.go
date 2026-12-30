package subtitles

import (
	"slices"
	"testing"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/settings"
)

// The search's languages are the admin's, else the household's subtitle
// languages as OpenSubtitles names them, else English.
func TestLanguagesStartFromTheHousehold(t *testing.T) {
	t.Parallel()
	_, q := dbtest.Open(t)
	store, ctx := settings.New(q), t.Context()
	if got := Languages(ctx, store); !slices.Equal(got, DefaultLanguages) {
		t.Errorf("a new server's: %v", got)
	}
	household := []string{"pt-BR", "en-GB", "zh-Hant-TW", "sr-Latn", "en", "de", "fr", "es", "it", "nl", "sv", "da", "fi"}
	if err := store.SetHouseholdLanguages(ctx, settings.KeyHouseholdSubtitleLanguages, household); err != nil {
		t.Fatal(err)
	}
	// en-GB and en are one language to the search, zh-Hant-TW is searched as
	// zh, and the search takes ten at most.
	want := []string{"pt-br", "en", "zh", "sr", "de", "fr", "es", "it", "nl", "sv"}
	if got := Languages(ctx, store); !slices.Equal(got, want) {
		t.Errorf("from the household's: %v", got)
	}
	if err := q.SetSetting(ctx, db.SetSettingParams{Key: settings.KeySubtitleLanguages, Value: "de,fr"}); err != nil {
		t.Fatal(err)
	}
	if got := Languages(ctx, store); !slices.Equal(got, []string{"de", "fr"}) {
		t.Errorf("with the admin's own: %v", got)
	}
	if got := Languages(ctx, nil); !slices.Equal(got, DefaultLanguages) {
		t.Errorf("with no settings: %v", got)
	}
}

func TestProviderLanguage(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"pt-BR": "pt-br", "PT-pt": "pt-pt", "zh-CN": "zh-cn", "zh-TW": "zh-tw",
		"en-GB": "en", "fr": "fr", "sr-Latn": "sr", "es-419": "es",
	} {
		if got := ProviderLanguage(in); got != want {
			t.Errorf("ProviderLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}
