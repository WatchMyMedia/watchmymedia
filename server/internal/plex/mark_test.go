package plex

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMarkPlayedSendsOneExactRequest(t *testing.T) {
	for _, method := range []string{http.MethodPut, http.MethodGet} {
		t.Run(method, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				q := r.URL.Query()
				if r.Method != method || r.URL.Path != "/:/scrobble" || len(q) != 2 || q.Get("key") != "1001" || q.Get("identifier") != "com.plexapp.plugins.library" {
					t.Errorf("unexpected mark request %s %s", r.Method, r.URL)
				}
				if r.Header.Get("X-Plex-Token") != "synthetic-person-token" || r.ContentLength > 0 {
					t.Error("mark lost the person's credential or carried a body")
				}
			}))
			defer srv.Close()
			c, err := NewClient(srv.URL, "synthetic-person-token", Options{ClientIdentifier: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			if err := c.MarkPlayed(t.Context(), "1001", method); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("calls = %d, want 1", calls)
			}
		})
	}
}

func TestMarkPlayedRefusesBadInputBeforeAnyRequest(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { calls++ }))
	defer srv.Close()
	c, _ := NewClient(srv.URL, "synthetic-person-token", Options{ClientIdentifier: "fixture"})
	anonymous, _ := NewClient(srv.URL, "", Options{ClientIdentifier: "fixture"})
	for _, tc := range []struct {
		client      *Client
		key, method string
	}{
		{c, "0", http.MethodPut}, {c, "-1", http.MethodPut}, {c, "1001&key=2", http.MethodPut}, {c, "../identity", http.MethodPut},
		{c, "1001", http.MethodPost}, {c, "1001", http.MethodDelete}, {c, "1001", ""}, {anonymous, "1001", http.MethodPut},
	} {
		if err := tc.client.MarkPlayed(t.Context(), tc.key, tc.method); ErrorKind(err) != "invalid_input" {
			t.Fatalf("%q %q: %v", tc.key, tc.method, err)
		}
	}
	if calls != 0 {
		t.Fatalf("bad input reached the server %d times", calls)
	}
}

func TestMarkPlayedReportsRefusals(t *testing.T) {
	for status, want := range map[int]string{401: "authorization", 404: "unavailable", 405: "http", 429: "rate_limit"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		c, _ := NewClient(srv.URL, "synthetic-person-token", Options{ClientIdentifier: "fixture"})
		err := c.MarkPlayed(t.Context(), "1001", http.MethodPut)
		srv.Close()
		if ErrorKind(err) != want {
			t.Fatalf("%d: %v", status, err)
		}
		if pe, ok := errors.AsType[*Error](err); !ok || pe.StatusCode != status {
			t.Fatalf("%d: status not kept: %v", status, err)
		}
	}
}
