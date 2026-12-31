package subtitles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"log/slog"

	"watchmymedia/server/internal/opensubtitles"
)

// guessProvider has six results and an account with some downloads left.
type guessProvider struct {
	srv       *httptest.Server
	remaining atomic.Int32
	downloads atomic.Int32
	asked     atomic.Int32 // for the account
	// fails is what goes wrong with a download: "refused" gives no link,
	// "lost" gives one to a file that isn't there.
	fails    atomic.Value
	refusing func() // called as it refuses one
}

func newGuessProvider(t *testing.T) *guessProvider {
	t.Helper()
	p := &guessProvider{}
	p.remaining.Store(20)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/login", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"user":{"allowed_downloads":20},"token":"t"}`))
	})
	mux.HandleFunc("GET /api/v1/infos/user", func(w http.ResponseWriter, _ *http.Request) {
		p.asked.Add(1)
		_, _ = fmt.Fprintf(w, `{"data":{"allowed_downloads":20,"remaining_downloads":%d}}`, p.remaining.Load())
	})
	mux.HandleFunc("GET /api/v1/subtitles", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[
			{"attributes":{"language":"fr","release":"A","files":[{"file_id":1}]}},{"attributes":{"language":"fr","release":"B","files":[{"file_id":2}]}},
			{"attributes":{"language":"fr","release":"C","files":[{"file_id":3}]}},{"attributes":{"language":"es","release":"D","files":[{"file_id":4}]}}]}`))
	})
	mux.HandleFunc("POST /api/v1/download", func(w http.ResponseWriter, _ *http.Request) {
		if p.remaining.Load() == 0 {
			w.WriteHeader(http.StatusNotAcceptable)
			_, _ = w.Write([]byte(`{"message":"none left","remaining":0}`))
			return
		}
		file := "f.srt"
		switch p.fails.Load() {
		case "refused":
			if p.refusing != nil {
				p.refusing()
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		case "lost":
			file = "gone.srt"
		}
		p.downloads.Add(1)
		_, _ = fmt.Fprintf(w, `{"link":"%s/%s","remaining":%d}`, p.srv.URL, file, p.remaining.Add(-1))
	})
	mux.HandleFunc("GET /f.srt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("1\n00:00:01,000 --> 00:00:03,000\nOnline\n"))
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

// guesser is a service with an account at the provider, and a file.
func guesser(t *testing.T, p *guessProvider) (*Service, int64) {
	t.Helper()
	svcs, file := newTestService(t, newFakeProvider(t), 1)
	s := svcs[0]
	s.provider = opensubtitles.New("key", "WatchMyMedia vtest", p.srv.URL+"/api/v1")
	s.provider.SetCredentials("someone", "right")
	s.dir, s.log = filepath.Join(t.TempDir(), "downloads"), slog.New(slog.DiscardHandler)
	if got := s.Search(t.Context(), file, []string{"fr", "es"}); len(got.Results) != 4 {
		t.Fatalf("search: %+v", got)
	}
	return s, file
}

// A file gets two guesses for a language, ever: a deleted download counts,
// and the same result is never guessed twice.
func TestGuessesAreFew(t *testing.T) {
	t.Parallel()
	p := newGuessProvider(t)
	s, file := guesser(t, p)
	ctx := t.Context()
	row, err := s.Guess(ctx, file, "1", "fr", 0)
	if err != nil || row.ProviderFileID != "1" {
		t.Fatalf("the first: %+v, %v", row, err)
	}
	if _, err := s.Guess(ctx, file, "1", "fr", 0); !errors.Is(err, ErrNoGuess) {
		t.Errorf("the same one again: %v", err)
	}
	if err := s.Delete(ctx, file, row.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Guess(ctx, file, "1", "fr", 0); !errors.Is(err, ErrNoGuess) {
		t.Errorf("one that was deleted, again: %v", err)
	}
	if guessed, more, err := s.Guessed(ctx, file, "fr"); err != nil || !more || !guessed["1"] || len(guessed) != 1 {
		t.Errorf("after one: %v, more %t, %v", guessed, more, err)
	}
	// Two at once, with one left between them.
	var won atomic.Int32
	var wg sync.WaitGroup
	for _, id := range []string{"2", "3"} {
		wg.Go(func() {
			switch _, err := s.Guess(ctx, file, id, "fr", 0); {
			case err == nil:
				won.Add(1)
			case !errors.Is(err, ErrNoGuess):
				t.Errorf("guess %s: %v", id, err)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 || p.downloads.Load() != 2 {
		t.Errorf("%d of the two were made, %d downloads in all; want 1 and 2", won.Load(), p.downloads.Load())
	}
	if _, more, err := s.Guessed(ctx, file, "fr"); err != nil || more {
		t.Errorf("after two: more %t, %v", more, err)
	}
	if _, more, err := s.Guessed(ctx, file, "es"); err != nil || !more {
		t.Errorf("another language: more %t, %v", more, err)
	}
	if _, err := s.Guess(ctx, file, "4", "es", 0); err != nil {
		t.Errorf("another language: %v", err)
	}
}

// A guess is spent when the provider gave a link to the file, which is what
// it counts, and not when it gave none.
func TestGuessWithoutADownloadIsGivenBack(t *testing.T) {
	t.Parallel()
	p := newGuessProvider(t)
	s, file := guesser(t, p)
	ctx := t.Context()
	counted := func() int {
		t.Helper()
		guessed, _, err := s.Guessed(ctx, file, "fr")
		if err != nil {
			t.Fatal(err)
		}
		return len(guessed)
	}
	p.fails.Store("refused")
	if _, err := s.Guess(ctx, file, "1", "fr", 0); err == nil || counted() != 0 {
		t.Errorf("the provider was down: %v, %d counted", err, counted())
	}
	p.fails.Store("")
	// A result the server doesn't know any more is never asked for.
	if _, err := s.Guess(ctx, file, "77", "fr", 0); !errors.Is(err, ErrNotFound) || counted() != 0 {
		t.Errorf("no such result: %v, %d counted", err, counted())
	}
	// Whoever asked is gone by the time it fails.
	gone, cancel := context.WithCancel(ctx)
	p.fails.Store("refused")
	p.refusing = cancel
	if _, err := s.Guess(gone, file, "1", "fr", 0); err == nil || counted() != 0 {
		t.Errorf("asked for by someone who left: %v, %d counted", err, counted())
	}
	p.fails.Store("lost")
	if _, err := s.Guess(ctx, file, "1", "fr", 0); err == nil || counted() != 1 {
		t.Errorf("a link to nothing: %v, %d counted", err, counted())
	}
	p.fails.Store("")
	s.dir = filepath.Join(t.TempDir(), "a file")
	if err := os.WriteFile(s.dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Guess(ctx, file, "2", "fr", 0); err == nil || counted() != 2 {
		t.Errorf("one that couldn't be kept: %v, %d counted", err, counted())
	}
}

// Guesses leave five of the day's downloads for people, as the provider
// counts them now, and a refused one isn't counted.
func TestGuessesLeaveDownloadsForPeople(t *testing.T) {
	t.Parallel()
	p := newGuessProvider(t)
	s, file := guesser(t, p)
	ctx := t.Context()
	for _, c := range []struct {
		left int32
		want bool
	}{{20, true}, {6, true}, {5, false}, {0, false}, {20, true}} {
		p.remaining.Store(c.left)
		if got := s.CanGuess(ctx); got != c.want {
			t.Errorf("with %d left: %t, want %t", c.left, got, c.want)
		}
	}
	p.remaining.Store(0)
	if _, err := s.Guess(ctx, file, "1", "fr", 0); !errors.Is(err, opensubtitles.ErrQuota) {
		t.Errorf("with none left: %v", err)
	}
	if guessed, _, err := s.Guessed(ctx, file, "fr"); err != nil || len(guessed) != 0 {
		t.Errorf("a refused guess was counted: %v, %v", guessed, err)
	}
	// Without an account there are only five a day.
	asked := p.asked.Load()
	s.provider.SetCredentials("", "")
	if s.CanGuess(ctx) || p.asked.Load() != asked {
		t.Error("a server without an account may guess")
	}
}
