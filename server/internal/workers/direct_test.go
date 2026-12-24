package workers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/playback"
)

// A worker that has a play's file reads it itself once it has proved it
// has the folder's files, and makes the same pieces as this server; one
// whose copy differs, or that has no copy, reads it through the server
// without the play noticing; and one whose copy changes is checked again.
func TestDirectReads(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	t.Parallel()
	caps := softwareCaps(ffmpeg)
	src := clip(t, ffmpeg, 20)
	info := probeClip(t, ffprobe, src)
	folder := filepath.Dir(src)
	req := playback.Request{Profile: convertTo}
	here := localManager(t, ffmpeg, caps, time.Minute)
	local, _ := start(t, here, src, info, req)
	waitPaused(t, local)
	order := []int{0, 1, 2, 3}

	// copyAs is the clip, changed by edit, in a folder of its own: the
	// worker's copy of the clip's folder.
	copyAs := func(t *testing.T, edit func([]byte) []byte) string {
		t.Helper()
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(src)), edit(b), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	// play plays the clip on p's worker, and checks it plays as here.
	play := func(t *testing.T, p *pool) {
		t.Helper()
		s, _ := start(t, p.m, src, info, req)
		waitPaused(t, s)
		checkSame(t, s, local, order)
		p.m.Stop(s.ID)
	}
	// joined is a pool whose worker reads the clip's folder at dir.
	joined := func(t *testing.T, dir string) (*pool, *atomic.Int32) {
		t.Helper()
		p := newServer(t, ffmpeg, caps)
		aheadOf(p.m, time.Minute)
		p.join(t, ffmpeg, caps, func(c *ClientConfig) {
			c.ThroughServer = false
			if dir != folder {
				c.Paths = []config.PathMap{{Server: folder, Worker: dir}}
			}
		})
		return p, &p.proofs
	}
	reads := func(t *testing.T, p *pool) []FolderRead {
		t.Helper()
		return p.worker(t, "attic").Folders
	}

	t.Run("same path", func(t *testing.T) {
		t.Parallel()
		p, proofs := joined(t, folder)
		play(t, p)
		play(t, p)
		if n := p.sources.Load(); n != 0 {
			t.Errorf("%d requests for the file through the server", n)
		}
		if n := proofs.Load(); n != 1 {
			t.Errorf("the worker proved it has the folder %d times, want once", n)
		}
		if got := reads(t, p); !slices.Equal(got, []FolderRead{{Folder: folder, Direct: true}}) {
			t.Errorf("reads %+v", got)
		}
	})
	t.Run("mapped", func(t *testing.T) {
		t.Parallel()
		p, _ := joined(t, copyAs(t, slices.Clone))
		play(t, p)
		if n := p.sources.Load(); n != 0 || !reads(t, p)[0].Direct {
			t.Errorf("%d requests for the file through the server, reads %+v", n, reads(t, p))
		}
	})
	t.Run("a copy that differs", func(t *testing.T) {
		t.Parallel()
		other := func(b []byte) []byte {
			for i := range b {
				b[i] ^= 0x5a
			}
			return b
		}
		p, proofs := joined(t, copyAs(t, other))
		play(t, p)
		play(t, p)
		if n := p.sources.Load(); n == 0 {
			t.Error("the worker read its own copy")
		}
		if n := proofs.Load(); n != 1 {
			t.Errorf("the worker was asked to prove it has the folder %d times, want once", n)
		}
		if got := reads(t, p); len(got) != 1 || got[0].Direct || got[0].Why != "its copy differs from the server's" {
			t.Errorf("reads %+v", got)
		}
	})
	t.Run("no copy", func(t *testing.T) {
		t.Parallel()
		p, _ := joined(t, t.TempDir())
		play(t, p)
		if got := reads(t, p); p.sources.Load() == 0 || len(got) != 1 || got[0].Direct || got[0].Why != "it has no such file" {
			t.Errorf("%d requests for the file through the server, reads %+v", p.sources.Load(), got)
		}
	})
	t.Run("a copy that changes", func(t *testing.T) {
		t.Parallel()
		dir := copyAs(t, slices.Clone)
		p, proofs := joined(t, dir)
		play(t, p)
		mine := filepath.Join(dir, filepath.Base(src))
		whole, err := os.ReadFile(mine)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mine, whole[:len(whole)/2], 0o600); err != nil {
			t.Fatal(err)
		}
		play(t, p)
		if n := p.sources.Load(); n == 0 {
			t.Error("the worker read a copy of another size")
		}
		if got := reads(t, p); len(got) != 0 {
			t.Errorf("reads %+v, want the folder checked again", got)
		}
		if err := os.WriteFile(mine, whole, 0o600); err != nil {
			t.Fatal(err)
		}
		before := p.sources.Load()
		play(t, p)
		if n := proofs.Load(); n != 3 || p.sources.Load() != before || !reads(t, p)[0].Direct {
			t.Errorf("%d proofs, %d more requests through the server, reads %+v", n, p.sources.Load()-before, reads(t, p))
		}
	})
}

// A library file's folder is the longest of the library's folders it is
// in, else its own; the library's folders are read once a minute at most.
func TestFolderOf(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	s, err := NewServer(context.Background(), Options{Folders: func(context.Context) ([]string, error) {
		reads.Add(1)
		return []string{filepath.FromSlash("/lib/Films"), filepath.FromSlash("/lib/Films/Extras")}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/lib/Films/Up (2009)/Up.mkv":   "/lib/Films",
		"/lib/Films/Extras/a/Short.mkv": "/lib/Films/Extras",
		"/lib/Films 2/Up.mkv":           "/lib/Films 2",
	} {
		if got := s.folderOf(context.Background(), filepath.FromSlash(path)); got != filepath.FromSlash(want) {
			t.Errorf("folderOf(%s) = %s, want %s", path, got, want)
		}
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("the library's folders were read %d times", n)
	}
}

// A file on the server is where a worker's mapping puts it, by the
// longest folder that holds it, from a server of either system; one under
// no mapping is at its own path.
func TestMapPath(t *testing.T) {
	t.Parallel()
	maps := []config.PathMap{{Server: "/mnt/media", Worker: "/media"}, {Server: "/mnt/media/tv/", Worker: "/tv"}, {Server: `D:\Films`, Worker: "/films"}}
	for path, want := range map[string]string{
		"/mnt/media/Up/Up.mkv":      "/media/Up/Up.mkv",
		"/mnt/media/tv/Show/e1":     "/tv/Show/e1",
		"/mnt/media":                "/media",
		"/mnt/mediathek/a.mkv":      "/mnt/mediathek/a.mkv",
		`D:\Films\Up (2009)\Up.mkv`: "/films/Up (2009)/Up.mkv",
		"/elsewhere/a.mkv":          "/elsewhere/a.mkv",
	} {
		if !strings.HasPrefix(want, "/mnt/mediathek") && !strings.HasPrefix(want, "/elsewhere") {
			want = filepath.FromSlash(want)
		}
		if got := mapPath(maps, path); got != want {
			t.Errorf("mapPath(%s) = %s, want %s", path, got, want)
		}
	}
}

// A proof is made only for a challenge as the server makes them: three
// ranges of the challenge's length, or the whole of a smaller file, inside
// the file. Anything else would let a server read more of a worker's file
// than a proof needs.
func TestProofOfRanges(t *testing.T) {
	t.Parallel()
	file := strings.NewReader(strings.Repeat("x", 3*challengeLength))
	size := int64(file.Len())
	nonce := []byte("nonce")
	whole := byteRange{Offset: 0, Length: challengeLength}
	if _, err := proofOf(file, size, nonce, []byteRange{whole, whole, {Offset: size - challengeLength, Length: challengeLength}}); err != nil {
		t.Errorf("a challenge: %v", err)
	}
	small := strings.NewReader("tiny")
	if _, err := proofOf(small, 4, nonce, []byteRange{{0, 4}, {0, 4}, {0, 4}}); err != nil {
		t.Errorf("a small file: %v", err)
	}
	for what, ranges := range map[string][]byteRange{
		"two ranges":      {whole, whole},
		"four ranges":     {whole, whole, whole, whole},
		"a longer range":  {whole, whole, {Offset: 0, Length: 2 * challengeLength}},
		"a shorter range": {whole, whole, {Offset: 0, Length: 1}},
		"past the end":    {whole, whole, {Offset: size - challengeLength + 1, Length: challengeLength}},
		"before the file": {whole, whole, {Offset: -1, Length: challengeLength}},
	} {
		if _, err := proofOf(file, size, nonce, ranges); err == nil {
			t.Errorf("%s: proved", what)
		}
	}
}

// A server that offers a file without a challenge, outside the folder it
// names, or in a folder the worker neither maps nor proved it has, is
// turned down with a reason of its own, and the worker hands ffmpeg no
// file of its own: before, it read whatever path an offer named. Nothing
// that isn't a file is opened, and a challenge of another form is not
// answered.
func TestDirectReadsOnlyOfferedFolders(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	library := filepath.Join(base, "library")
	private := filepath.Join(base, "private")
	mappedHere := filepath.Join(base, "mapped")
	for _, dir := range []string{library, private, mappedHere} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	film := filepath.Join(library, "film.mkv")
	secret := filepath.Join(private, "home.mkv")
	other := filepath.Join(mappedHere, "film.mkv")
	for _, f := range []string{film, secret, other} {
		if err := os.WriteFile(f, make([]byte, 9000), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The server takes every proof and keeps every reason.
	var whys []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rep directReport
		_ = json.NewDecoder(r.Body).Decode(&rep)
		mu.Lock()
		whys = append(whys, rep.Why)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(directReply{Direct: true})
	}))
	t.Cleanup(srv.Close)
	c := NewClient(ClientConfig{Name: "attic", Caps: nvenc, Paths: []config.PathMap{{Server: "/srv/mapped", Worker: mappedHere}}})
	c.follow(t.Context(), ServerRef{Address: srv.URL})
	token := "t1"
	c.token.Store(&token)
	offer := func(path, folder string, proved bool) (string, string) {
		t.Helper()
		o := &directOrder{Path: path, Size: 9000, Folder: folder}
		if !proved {
			o.Nonce, o.Ranges = newNonce(), challenge(9000)
		}
		got := c.readDirect(context.Background(), startOrder{Job: "j", Token: "x", Direct: o})
		mu.Lock()
		defer mu.Unlock()
		why := ""
		if len(whys) > 0 {
			why = whys[len(whys)-1]
		}
		return got, why
	}
	for _, tc := range []struct {
		what, path, folder string
		why                string
	}{
		{"a file of the worker's own, said proved", secret, private, whyNotProved},
		{"a file outside the folder named", secret, library, whyOutside},
		{"a step back up out of the folder", filepath.Join(library, "..", "private", "home.mkv"), library, whyOutside},
		{"a relative path", "home.mkv", ".", whyOutside},
		{"the folder itself", library, library, whyOutside},
	} {
		if got, why := offer(tc.path, tc.folder, true); got != "" || why != tc.why {
			t.Errorf("%s: %q, %q", tc.what, got, why)
		}
	}
	// A folder it proves, then reads without a challenge until it joins
	// again; one it maps it reads without having proved it.
	if got, why := offer(film, library, false); got != film || why != "" {
		t.Errorf("proving: %q, %q", got, why)
	}
	if got, _ := offer(film, library, true); got != film {
		t.Errorf("a folder it proved: %q", got)
	}
	if got, _ := offer("/srv/mapped/film.mkv", "/srv/mapped", true); got != other {
		t.Errorf("a folder it maps: %q", got)
	}
	token = "t2"
	c.token.Store(&token)
	if got, why := offer(film, library, true); got != "" || why != whyNotProved {
		t.Errorf("a folder proved before it joined again: %q, %q", got, why)
	}
	// Not a file, no file, a challenge of another form.
	if got, why := offer(library+string(filepath.Separator), base, false); got != "" || why != whyNotAFile {
		t.Errorf("a folder: %q, %q", got, why)
	}
	if got, why := offer(filepath.Join(library, "gone.mkv"), library, false); got != "" || why != whyNoFile {
		t.Errorf("no file: %q, %q", got, why)
	}
	o := &directOrder{Path: film, Size: 9000, Folder: library, Nonce: newNonce(), Ranges: []byteRange{{0, 1}, {1, 1}, {2, 1}}}
	if got := c.readDirect(context.Background(), startOrder{Job: "j", Token: "x", Direct: o}); got != "" || whys[len(whys)-1] != whyNotAChallenge {
		t.Errorf("a challenge a byte at a time: %q, %q", got, whys[len(whys)-1])
	}
	c.cfg.ThroughServer = true
	if got, why := offer(film, library, false); got != "" || why != whyThroughServer {
		t.Errorf("set to read through the server: %q, %q", got, why)
	}
}
