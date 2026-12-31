package api

import (
	"net/http"
	"testing"

	"watchmymedia/server/internal/settings"
)

// Fixing subtitles' timing is off until an admin turns it on, which needs no
// online provider: files beside the video are fixed too.
func TestFixSubtitleTimingSetting(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	url := srv.URL + "/api/settings"
	var s Settings
	doJSON(t, srv.client, http.MethodGet, url, "", &s)
	if s.Subtitles.FixTiming {
		t.Fatal("on before anyone turned it on")
	}
	for _, on := range []bool{true, false} {
		body := `{"subtitles":{"fixTiming":false}}`
		if on {
			body = `{"subtitles":{"fixTiming":true}}`
		}
		s = Settings{}
		if code := doJSON(t, srv.client, http.MethodPut, url, body, &s).StatusCode; code != http.StatusOK || s.Subtitles.FixTiming != on {
			t.Fatalf("saving %t -> %d %+v", on, code, s.Subtitles)
		}
	}
	if v, _ := settings.New(srv.q).Get(t.Context(), settings.KeySubtitleFixTiming, ""); v != "0" {
		t.Errorf("stored as %q", v)
	}
}
