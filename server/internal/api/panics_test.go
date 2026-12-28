package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A handler's panic is one line of the server's log at error level, which
// says which request it was and where the code was; the client gets a 500
// and the server goes on.
func TestPanicsAreLoggedAsErrors(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	r, _ := New(Deps{Version: "test", Log: slog.New(slog.NewJSONHandler(&buf, nil))})
	r.Get("/api/panics/{id}", func(http.ResponseWriter, *http.Request) {
		panic(errors.New("divide by zero"))
	})
	rec := httptest.NewRecorder()
	// A word no checkout's path holds: the stack names the source files by path.
	r.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/panics/7?token=keep-0ut-of-the-log", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", rec.Code)
	}
	var found []map[string]any
	for line := range strings.Lines(buf.String()) {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("not a log line: %s", line)
		}
		if e["level"] == "ERROR" {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d lines at error level, want 1:\n%s", len(found), buf.String())
	}
	e := found[0]
	if e["msg"] != "request panicked" || e["method"] != "GET" || e["path"] != "/api/panics/7" || e["panic"] != "divide by zero" || e["req_id"] == "" {
		t.Errorf("logged %v", e)
	}
	if stack, _ := e["stack"].(string); !strings.Contains(stack, "panics_test.go") {
		t.Errorf("the stack doesn't say where the panic was:\n%v", e["stack"])
	}
	if strings.Contains(buf.String(), "keep-0ut-of-the-log") {
		t.Errorf("the query string is in the log:\n%s", buf.String())
	}
}

// A handler that aborts its response on purpose hasn't failed: nothing is
// logged, and the abort reaches net/http.
func TestAbortedResponsesAreNotLoggedAsPanics(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	r, _ := New(Deps{Version: "test", Log: slog.New(slog.NewTextHandler(&buf, nil))})
	r.Get("/api/aborts", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	defer func() {
		if err, _ := recover().(error); !errors.Is(err, http.ErrAbortHandler) {
			t.Errorf("recovered %v, want http.ErrAbortHandler", err)
		}
		if strings.Contains(buf.String(), "panicked") {
			t.Errorf("logged:\n%s", buf.String())
		}
	}()
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/aborts", nil))
}
