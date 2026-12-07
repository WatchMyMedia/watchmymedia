package plex

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestMarkWatchedUsesPut(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.String())
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, "synthetic-person-token", Options{ClientIdentifier: "fixture"})
	if err := c.MarkWatched(t.Context(), "1001"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "PUT /:/scrobble?identifier=com.plexapp.plugins.library&key=1001" {
		t.Fatalf("requests = %q", got)
	}
	if err := c.MarkWatched(t.Context(), "1001&key=2"); ErrorKind(err) != "invalid_input" || len(got) != 1 {
		t.Fatalf("a bad key reached the server: %v, %q", err, got)
	}
}

// The writer allows one path, two methods and two parameters, and nothing
// else: every other write Plex offers stays refused.
func TestWriterRefusesEveryOtherRequest(t *testing.T) {
	good := func() url.Values { return url.Values{"key": {"1001"}, "identifier": {libraryProvider}} }
	if !writeAllowed(http.MethodPut, "/:/scrobble", good()) || !writeAllowed(http.MethodGet, "/:/scrobble", good()) {
		t.Fatal("the mark itself is refused")
	}
	for _, path := range []string{"/:/unscrobble", "/:/timeline", "/:/rate", "/:/progress", "/:/scrobble/", "//:/scrobble", "/:/scrobble?key=1", "/library/metadata/1001", "/library/sections/1/refresh", "/playQueues", "/", "https://other.test/:/scrobble"} {
		for _, method := range []string{http.MethodPut, http.MethodGet, http.MethodPost, http.MethodDelete} {
			if writeAllowed(method, path, good()) {
				t.Errorf("%s %s allowed", method, path)
			}
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodPatch, http.MethodHead, "", "put"} {
		if writeAllowed(method, "/:/scrobble", good()) {
			t.Errorf("method %q allowed", method)
		}
	}
	for name, query := range map[string]url.Values{
		"extra parameter":    {"key": {"1001"}, "identifier": {libraryProvider}, "viewOffset": {"1"}},
		"rating":             {"key": {"1001"}, "identifier": {libraryProvider}, "rating": {"10"}},
		"two keys":           {"key": {"1001", "1002"}, "identifier": {libraryProvider}},
		"no identifier":      {"key": {"1001"}},
		"no key":             {"identifier": {libraryProvider}},
		"other provider":     {"key": {"1001"}, "identifier": {"tv.plex.provider.vod"}},
		"two identifiers":    {"key": {"1001"}, "identifier": {libraryProvider, libraryProvider}},
		"zero key":           {"key": {"0"}, "identifier": {libraryProvider}},
		"negative key":       {"key": {"-1"}, "identifier": {libraryProvider}},
		"key with a path":    {"key": {"/library/metadata/1001"}, "identifier": {libraryProvider}},
		"key with a leading": {"key": {"01001"}, "identifier": {libraryProvider}},
		"none":               {},
	} {
		if writeAllowed(http.MethodPut, "/:/scrobble", query) {
			t.Errorf("%s allowed", name)
		}
	}
}
