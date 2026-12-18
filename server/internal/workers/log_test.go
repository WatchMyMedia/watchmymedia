package workers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/playback"
)

// A run on a worker reads the same in the server's log as one here: what
// its ffmpeg writes to stderr is the run's Tail while it runs, a line the
// worker logs for the run is logged by the server with the play's session,
// and a worker can't fill the server's log.
func TestWorkerRunLog(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	t.Parallel()
	caps := softwareCaps(ffmpeg)
	if !caps.LibASS {
		t.Skip("ffmpeg has no subtitles filter")
	}
	src := clip(t, ffmpeg, 240)
	info := probeClip(t, ffprobe, src)
	noisy := wrapFFmpeg(t, ffmpeg, "echo 'Deliberate warning from the test' >&2")
	p := newServer(t, ffmpeg, caps)
	p.srv.subtitles = nil // the worker draws the burned-in track from the file, and says so
	aheadOf(p.m, 4*time.Minute)
	p.join(t, noisy, caps, nil)
	s, _ := start(t, p.m, src, info, playback.Request{Profile: convertTo, SubtitleID: "s2", BurnIn: true})
	p.holdPuts.Store(true) // the run goes on while the test looks at it

	var j *job
	eventually(t, "the run's stderr never reached the server", func() bool {
		p.srv.mu.Lock()
		defer p.srv.mu.Unlock()
		for _, j = range p.srv.jobs {
			if strings.Contains(j.Tail(), "Deliberate warning") {
				return true
			}
		}
		return false
	})
	line := p.logs.find("worker reads a burned-in track from the file", map[string]string{"session": s.ID, "worker": "attic"})
	if line == nil || !strings.Contains(line["err"], "404") || line["run"] == "" {
		t.Errorf("the worker's line in the server's log: %v", line)
	}

	// More lines than a run may log, and one too long.
	for range maxLogLines + 5 {
		body, _ := json.Marshal(logReport{Level: 12, Msg: "again " + strings.Repeat("x", 2*maxLogLine)})
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, p.http.URL+Prefix+"/jobs/"+j.id+"/log", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+j.token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("a line: %s", res.Status)
		}
	}
	p.logs.mu.Lock()
	n := 0
	for _, rec := range p.logs.all {
		if strings.HasPrefix(rec.Message, "again ") {
			n++
			if len(rec.Message) > maxLogLine+len("…") || rec.Level > 8 {
				t.Errorf("a line of %d bytes at %v", len(rec.Message), rec.Level)
			}
		}
	}
	p.logs.mu.Unlock()
	if n != maxLogLines-1 {
		t.Errorf("%d of the worker's lines logged, want %d", n, maxLogLines-1)
	}
}
