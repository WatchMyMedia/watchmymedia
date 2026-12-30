package integrations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/integrations/apiclient"
)

// Why an app's call failed, in words for a page: never Go's error text,
// the app's address or the route asked, which stay for the log.
func TestTroubleSaysWhyInPlainWords(t *testing.T) {
	t.Parallel()
	call := func(t *testing.T, url string, timeout time.Duration) error {
		t.Helper()
		c := &apiclient.Client{App: "Radarr", Base: url + "/api/v3", Key: "fake-key-1234", HTTP: apiclient.HTTPClient(timeout)}
		err := c.Do(t.Context(), apiclient.Call{Method: http.MethodGet, Path: "/config/mediamanagement"}, nil)
		if err == nil {
			t.Fatal("the call worked")
		}
		return err
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	dropped := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(dropped.Close)
	answering := func(status int, body string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(s.Close)
		return s.URL
	}

	for _, c := range []struct {
		name string
		err  func(t *testing.T) error
		want string
	}{
		{"nothing at the address", func(t *testing.T) error { return call(t, gone.URL, time.Second) }, "it didn’t answer"},
		{"no answer in time", func(t *testing.T) error { return call(t, slow.URL, 50*time.Millisecond) }, "it didn’t answer"},
		{"the connection dropped", func(t *testing.T) error { return call(t, dropped.URL, time.Second) }, "it didn’t answer"},
		{"a context that ran out", func(t *testing.T) error {
			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			defer cancel()
			<-ctx.Done()
			c := &apiclient.Client{App: "Radarr", Base: slow.URL + "/api/v3", Key: "k"}
			return c.Do(ctx, apiclient.Call{Method: http.MethodGet, Path: "/movie"}, nil)
		}, "it didn’t answer"},
		{"the key refused", func(t *testing.T) error { return call(t, answering(http.StatusUnauthorized, ""), time.Second) }, "it refused the API key"},
		{"not there", func(t *testing.T) error { return call(t, answering(http.StatusNotFound, `{"message":"NotFound"}`), time.Second) }, "it no longer has it"},
		{"its own error", func(t *testing.T) error {
			return call(t, answering(http.StatusInternalServerError, `{"message":"Object reference not set to an instance of an object."}`), time.Second)
		}, "it had an error"},
		{"refused", func(t *testing.T) error { return call(t, answering(http.StatusBadRequest, `[{"errorMessage":"Path does not exist"}]`), time.Second) }, "it refused"},
		{"an answer it couldn't read", func(t *testing.T) error {
			c := &apiclient.Client{App: "Radarr", Base: answering(http.StatusOK, `{"recycleBin":`) + "/api/v3", Key: "k"}
			var out struct{ RecycleBin string }
			return c.Do(t.Context(), apiclient.Call{Method: http.MethodGet, Path: "/config/mediamanagement"}, &out)
		}, "its answer couldn’t be read"},
		{"the server's own words", func(*testing.T) error { return errNotManaged }, "no Radarr or Sonarr manages this"},
		{"anything else", func(*testing.T) error { return errors.New(`open /srv/media/Quiet Field (2019): permission denied`) }, "something went wrong, and the server’s log says what"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := c.err(t)
			got := Trouble(err)
			if got != c.want {
				t.Errorf("Trouble(%v) = %q, want %q", err, got, c.want)
			}
			for _, raw := range []string{"http", "127.0.0.1", "/api", "dial", "deadline", "EOF", "/srv"} {
				if strings.Contains(got, raw) {
					t.Errorf("Trouble(%v) = %q, which has %q in it", err, got, raw)
				}
			}
		})
	}
	if Trouble(nil) != "" {
		t.Error("no error has words")
	}
}

// The app itself failing leaves out all it holds; a call that failed over
// one title leaves out that title alone.
func TestAppFailedIsTheAppNotOneTitle(t *testing.T) {
	t.Parallel()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	c := &apiclient.Client{App: "Radarr", Base: gone.URL + "/api/v3", Key: "k", HTTP: apiclient.HTTPClient(time.Second)}
	noAnswer := c.Do(t.Context(), apiclient.Call{Method: http.MethodGet, Path: "/movie/5"}, nil)
	for _, x := range []struct {
		name string
		err  error
		want bool
	}{
		{"no answer", noAnswer, true},
		{"its key refused", &apiclient.Error{Status: http.StatusUnauthorized}, true},
		{"forbidden", &apiclient.Error{Status: http.StatusForbidden}, true},
		{"its settings unread", settingsError{&apiclient.Error{Status: http.StatusInternalServerError}}, true},
		{"a title it no longer has", &apiclient.Error{Status: http.StatusNotFound}, false},
		{"its error over one title", &apiclient.Error{Status: http.StatusInternalServerError}, false},
		{"none", nil, false},
	} {
		if got := AppFailed(x.err); got != x.want {
			t.Errorf("%s: AppFailed(%v) = %v, want %v", x.name, x.err, got, x.want)
		}
	}
	// Its settings' failure is still said in plain words.
	if got := Trouble(settingsError{&apiclient.Error{Status: http.StatusInternalServerError}}); got != "it had an error" {
		t.Errorf("Trouble(settings) = %q", got)
	}
}
