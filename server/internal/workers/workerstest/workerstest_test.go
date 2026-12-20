package workerstest

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"watchmymedia/server/internal/workers"
)

// The server takes the ask as the worker program's, and only once.
func TestAsk(t *testing.T) {
	t.Parallel()
	srv, err := workers.NewServer(t.Context(), workers.Options{Version: "test", Local: func(*http.Request) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	made, sent := ask(t, ts.URL, "cellar", "test")
	if list := srv.Requests(); len(list) != 1 || list[0].ID != made.ID || list[0].Code != made.Code || list[0].Name != "cellar" {
		t.Errorf("listed: %+v, made %+v", list, made)
	}
	// Sent again, it is refused: its hello was taken.
	if status, b := post(t, ts.URL+workers.Prefix+"/ask", sent); status != http.StatusBadRequest {
		t.Errorf("the ask sent again: %d %s", status, b)
	}
	if list := srv.Requests(); len(list) != 1 || list[0].ID != made.ID {
		t.Errorf("listed after the ask sent again: %+v", list)
	}
}
