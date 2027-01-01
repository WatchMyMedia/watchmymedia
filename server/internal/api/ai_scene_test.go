package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/aitest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// sceneClip is a 20 s clip with a subtitle track: two lines before 0:12,
// and one after that names the future.
func sceneClip(t *testing.T) (ffmpeg, path string, info []byte) {
	t.Helper()
	return sceneClipOf(t, "testsrc2=size=640x360:rate=24:duration=20", "1\n00:00:02,000 --> 00:00:04,000\nWait for me, the ferry won't.\n\n"+
		"2\n00:00:08,000 --> 00:00:10,500\n<i>Ann, it's leaving!</i>\n\n"+
		"3\n00:00:15,000 --> 00:00:17,000\n"+futureMarker+" was the captain all along.\n")
}

// sceneClipOf is a clip of a test picture with srt as its subtitle track.
func sceneClipOf(t *testing.T, picture, srtLines string) (ffmpeg, path string, info []byte) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	srt := filepath.Join(dir, "lines.srt")
	if err := os.WriteFile(srt, []byte(srtLines), 0o600); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "Harbour Bell (2019).mkv")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", picture, "-i", srt,
		"-map", "0:v", "-map", "1:s", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-g", "48", "-c:s", "srt", "-metadata:s:s:0", "language=eng", path).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make the clip: %v %s", err, out)
	}
	m, err := (&probe.Prober{Path: filepath.Join(filepath.Dir(ffmpeg), "ffprobe")}).Probe(t.Context(), path)
	if err != nil {
		t.Skipf("ffprobe: %v", err)
	}
	if info, err = probe.Encode(m); err != nil {
		t.Fatal(err)
	}
	return ffmpeg, path, info
}

type sceneWorld struct {
	srv    *testEnv
	state  *viewingState
	g      *aitest.Gateway
	subs   *playback.Subtitles
	member *http.Client
	movie  int64
	file   int64
	path   string
}

// seedScene is a film with the clip as its file, and a cast in which only
// one character's name has "Ann" in it.
func seedScene(t *testing.T) sceneWorld {
	t.Helper()
	ffmpeg, path, info := sceneClip(t)
	return seedSceneWith(t, ffmpeg, path, info, 20000)
}

func seedSceneWith(t *testing.T, ffmpeg, path string, info []byte, durationMs int64) sceneWorld {
	t.Helper()
	g := aitest.New()
	viewing, _ := NewAIViewing(t.Context(), ffmpeg)
	w := sceneWorld{g: g, state: viewing.state, path: path}
	w.srv = newTestServerWith(t, func(d *Deps) {
		d.AI.Gateway, d.AI.Viewing = g, viewing
		d.Subtitles = playback.NewSubtitles(ffmpeg, t.TempDir())
		w.subs = d.Subtitles
		w.subs.ReadsAtNormalPriority()
		t.Cleanup(d.Subtitles.Close)
	})
	srv := w.srv
	seedAskMovies(t, srv)
	w.member, _ = securityTestUser(t, srv, "member")
	w.movie = seedExec(t, srv, `INSERT INTO movies (library_id, tmdb_id, title, original_title, year, genres, tagline, rating, runtime_min, content_rating, overview, credits, crew, collection_name)
		VALUES (1, 7810, 'Harbour Bell', 'La cloche du port', 2019, '["Drama","Mystery"]', 'The last ferry waits for nobody.', 7, 1, 'PG',
		'A bell-ringer and a ferry captain keep an island''s last crossing running.', '{}',
		'[{"personId":601,"name":"Ila Marsh","job":"Director"},{"personId":602,"name":"Wen Oduya","job":"Writer"}]', 'The Harbour Films')`)
	w.file = seedExec(t, srv, `INSERT INTO media_files (library_id, path, size, mtime, status, parsed, probe, height, width, video_codec, container, duration_ms, added_at, match_status, movie_id)
		VALUES (1, ?, 1000, '2020-01-01T00:00:00.000Z', 'present', '{"kind":"movie"}', ?, 360, 640, 'h264', 'matroska', ?, '2026-11-01T10:00:00.000Z', 'matched', ?)`,
		path, string(info), durationMs, w.movie)
	for i, c := range []struct {
		person          int64
		name, character string
	}{{501, "Mara Quill", "Ann Tern"}, {502, "Odo Brann", "The Captain"}, {503, "Lio Vance", "Harbour Master"}} {
		seedExec(t, srv, `INSERT INTO movie_cast (movie_id, billing, person_id, name, character) VALUES (?, ?, ?, ?, ?)`, w.movie, i, c.person, c.name, c.character)
	}
	return w
}

func (w sceneWorld) ask(t *testing.T, body string) (int, SceneAnswer) {
	t.Helper()
	var out SceneAnswer
	r := doJSON(t, w.member, http.MethodPost, fmt.Sprintf("%s/api/files/%d/questions", w.srv.URL, w.file), body, &out)
	return r.StatusCode, out
}

// Who is in the scene: one frame, what the film is, its cast with who plays
// them and the lines up to the moment are sent, and no line after it. A
// character comes back only as the cast list or the dialogue has it, with
// the actor from the cast list; a model that gives who plays someone gets
// that actor's character, and a name that is neither is dropped.
func TestAskAboutScene(t *testing.T) {
	t.Parallel()
	w := seedScene(t)
	w.g.Script(ai.Scene, aitest.Form(map[string]any{
		"context": "Someone is running for the ferry and is called Ann.",
		"text":    "Two people on the quay: Ann, and someone not named yet. A third at the back.", "unsure": false,
		"people": []map[string]any{
			{"number": 2, "appearance": "In the red coat", "name": "Ann", "clues": "Named a moment ago", "story": "Running for the ferry.", "box": map[string]float64{"x": 0.55, "y": 0.2, "width": 0.2, "height": 0.6}},
			{"number": 1, "appearance": "In the grey coat", "name": "Odo Brann", "clues": "Looks like him", "story": "", "box": map[string]float64{"x": 0.05, "y": 0.2, "width": 0.2, "height": 0.7}},
			{"number": 3, "appearance": "At the back", "name": "Nobody Said", "clues": "", "story": "", "box": map[string]float64{"x": 0.8, "y": 0.1, "width": 0.4, "height": 0.4}},
		},
	}))
	status, got := w.ask(t, `{"positionMs":12400,"question":"who","language":"en-GB"}`)
	if status != http.StatusOK {
		t.Fatalf("askAboutScene: %d %+v", status, got)
	}
	calls := w.g.CallsFor(ai.Scene)
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	req := calls[0].Request
	for _, want := range []string{"Watching: Harbour Bell (2019), a film\n", "Original title: La cloche du port\n", "Genres: Drama, Mystery\n", "Tagline: The last ferry waits for nobody.\n",
		"What it is about, as its own page says: A bell-ringer and a ferry captain keep an island's last crossing running.\n",
		"Directed by: Ila Marsh\n", "Part of: The Harbour Films\n",
		"The moment: 0:12 into 0:20, about 60% of the way through\n", "[0:02] Wait for me, the ferry won't.", "[0:08] Ann, it's leaving!",
		"- Ann Tern, played by Mara Quill\n- The Captain, played by Odo Brann\n- Harbour Master, played by Lio Vance\n", "Who is in this scene?"} {
		if !strings.Contains(req.Input, want) {
			t.Errorf("the input lacks %q:\n%s", want, req.Input)
		}
	}
	for _, leak := range []string{futureMarker, "Wen Oduya", "<i>", "Earlier lines"} {
		if strings.Contains(req.Input, leak) || strings.Contains(req.Instructions, leak) {
			t.Errorf("the request carries %q:\n%s", leak, req.Input)
		}
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(req.Picture))
	if err != nil || c.Width != 640 || c.Height != 360 {
		t.Errorf("the picture: %v %+v", err, c)
	}

	if got.Outcome != "answer" || got.PositionMs != 12000 || got.Frame != fmt.Sprintf("/api/files/%d/frames/12000.jpg", w.file) || got.FrameWidth != 640 {
		t.Errorf("answer: %+v", got)
	}
	if mf := got.MadeFrom; !mf.Picture || mf.Subtitles != "file" || mf.SubtitleLanguage != "en" || !mf.Cast || mf.LessToGoOn {
		t.Errorf("madeFrom: %+v", mf)
	}
	if len(got.People) != 3 {
		t.Fatalf("people: %+v", got.People)
	}
	first, ann, back := got.People[0], got.People[1], got.People[2]
	if first.Number != 1 || first.Description != "In the grey coat" || first.Character != "The Captain" || first.Actor != "Odo Brann" || first.PersonID != 502 || first.How != "Looks like him" {
		t.Errorf("the one the model named by who plays them: %+v", first)
	}
	if ann.Number != 2 || ann.Character != "Ann Tern" || ann.Actor != "Mara Quill" || ann.PersonID != 501 || ann.Box == nil || ann.Story != "Running for the ferry." {
		t.Errorf("Ann: %+v", ann)
	}
	if len(ann.AlsoIn) != 2 || ann.AlsoIn[0].Title == "Harbour Bell" || ann.AlsoIn[1].Title == "Harbour Bell" {
		t.Errorf("Ann's actor also in: %+v", ann.AlsoIn)
	}
	if back.Character != "" || back.Box == nil || back.Box.X+back.Box.Width > 1 {
		t.Errorf("the one at the back: %+v %+v", back, back.Box)
	}

	// The frame the answer is about, from memory and then taken again.
	frame := doJSON(t, w.member, http.MethodGet, w.srv.URL+got.Frame, "", nil)
	if frame.StatusCode != http.StatusOK || !bytes.Equal(frame.Body, req.Picture) {
		t.Errorf("the frame: %d, %d bytes", frame.StatusCode, len(frame.Body))
	}
	w.state.frames.Clear()
	if again := doJSON(t, w.member, http.MethodGet, w.srv.URL+got.Frame, "", nil); again.StatusCode != http.StatusOK {
		t.Errorf("the frame taken again: %d", again.StatusCode)
	}
	for _, bad := range []string{"12500.jpg", "99000.jpg", "12000.png"} {
		if r := doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/files/%d/frames/%s", w.srv.URL, w.file, bad), "", nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("frame %s: %d", bad, r.StatusCode)
		}
	}
}

// With nobody named, the answer is unsure and lists the cast; with a model
// that reads no pictures it is made from the text alone.
func TestAskAboutSceneUnsureAndTextOnly(t *testing.T) {
	t.Parallel()
	w := seedScene(t)
	w.g.Script(ai.Scene, aitest.Form(map[string]any{"text": "I can't tell who this is.", "unsure": true, "people": []any{}}))
	_, got := w.ask(t, `{"positionMs":5000,"question":"who"}`)
	if got.Outcome != "unsure" || len(got.Cast) != 3 || got.Cast[0].Actor != "Mara Quill" || got.Cast[0].Character != "Ann Tern" {
		t.Errorf("unsure: %+v", got)
	}

	w.g.SetKey(ai.Key{Whose: ai.Server, Provider: ai.Anthropic, Model: "text-model", ModelName: "Text Model", Forms: true})
	w.g.Respond(func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error) {
		return aitest.Form(map[string]any{"text": "Someone is told the ferry is leaving.", "unsure": false,
			"people": []map[string]any{{"number": 1, "appearance": "x", "name": "Ann", "clues": "", "story": "", "box": map[string]float64{}}}}), nil
	})
	_, got = w.ask(t, `{"positionMs":12000,"question":"own","text":"What did she just say?"}`)
	calls := w.g.CallsFor(ai.Scene)
	last := calls[len(calls)-1].Request
	if last.Picture != nil || !strings.Contains(last.Instructions, "There is no picture") || !strings.Contains(last.Input, `"What did she just say?"`) {
		t.Errorf("a text-only request: picture %d bytes\n%s\n%s", len(last.Picture), last.Instructions, last.Input)
	}
	if got.Outcome != "answer" || got.MadeFrom.Picture || got.Frame != "" || len(got.People) != 0 {
		t.Errorf("a text-only answer: %+v", got)
	}

	// An own question needs its words.
	if r := doJSON(t, w.member, http.MethodPost, fmt.Sprintf("%s/api/files/%d/questions", w.srv.URL, w.file), `{"positionMs":12000,"question":"own","text":"  "}`, nil); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an empty question: %d", r.StatusCode)
	}
}

// A call that fails is in the answer, not an error, and the limit takes
// nothing from the file; someone who can't have questions is refused.
func TestAskAboutSceneFailures(t *testing.T) {
	t.Parallel()
	w := seedScene(t)
	w.g.Fail(ai.Scene, &ai.Error{Reason: ai.ReasonLimit, Key: &ai.Key{Whose: ai.Server, Provider: ai.Anthropic}})
	status, got := w.ask(t, `{"positionMs":12000,"question":"happened"}`)
	if status != http.StatusOK || got.Outcome != "failed" || got.Failure == nil || got.Failure.Reason != "limit" || got.Frame != "" {
		t.Errorf("the limit: %d %+v", status, got)
	}
	if n := w.state.frames.Len(); n != 0 || len(w.g.CallsFor(ai.Scene)) != 0 {
		t.Errorf("the limit took %d frames and made %d calls", n, len(w.g.CallsFor(ai.Scene)))
	}

	w.g.Fail(ai.Scene, nil)
	w.g.Respond(func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error) {
		return ai.Reply{}, &ai.Error{Reason: ai.ReasonProvider, Key: &ai.Key{Whose: ai.Server, Provider: ai.Anthropic}, Detail: "Anthropic is overloaded"}
	})
	if _, got := w.ask(t, `{"positionMs":12000,"question":"missed"}`); got.Outcome != "failed" || got.Failure == nil || got.Failure.Detail != "Anthropic is overloaded." {
		t.Errorf("a provider failure: %+v", got)
	}
	w.g.Respond(func(context.Context, ai.Person, ai.Feature, ai.Request) (ai.Reply, error) {
		return aitest.Text("not a form"), nil
	})
	if _, got := w.ask(t, `{"positionMs":12000,"question":"missed"}`); got.Outcome != "failed" || got.Failure == nil || got.Failure.Reason != "provider" {
		t.Errorf("an unusable answer: %+v", got)
	}

	w.g.Fail(ai.Scene, ai.ErrTurnedOff)
	if status, _ := w.ask(t, `{"positionMs":12000,"question":"who"}`); status != http.StatusForbidden {
		t.Errorf("turned off: %d", status)
	}
}

// A question about an episode sends the summaries of the episodes before
// it, never its own or a later one's.
func TestAskAboutSceneEpisode(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	v := seedViewingShow(t, srv, 8830, "Brass Comet", "TV-14")
	member, _ := securityTestUser(t, srv, "member")
	g.SetKey(ai.Key{Whose: ai.Server, Provider: ai.Anthropic, Model: "text-model", Forms: true})
	g.Script(ai.Scene, aitest.Form(map[string]any{"text": "They are back on the comet.", "unsure": false, "people": []any{}}))
	var got SceneAnswer
	r := doJSON(t, member, http.MethodPost, fmt.Sprintf("%s/api/files/%d/questions", srv.URL, v.files[[2]int64{2, 2}]), `{"positionMs":600000,"question":"missed"}`, &got)
	if r.StatusCode != http.StatusOK || got.Outcome != "answer" {
		t.Fatalf("askAboutScene: %d %s", r.StatusCode, r.Body)
	}
	in := g.CallsFor(ai.Scene)[0].Request.Input
	if !strings.Contains(in, "season 2 episode 2") || !strings.Contains(in, "S1E1") || !strings.Contains(in, "S2E1") || strings.Contains(in, futureMarker) {
		t.Errorf("the input:\n%s", in)
	}
	// What the show is, from its own page; the episode's own summary, which
	// tells how it ends, is the one above that never goes.
	for _, want := range []string{"The show: Brass Comet (2012)\n", "Genres: Drama, Mystery\n", "What it is about, as its own page says: A show.\n", "This episode first aired: 2012-01-01\n", "about 22% of the way through"} {
		if !strings.Contains(in, want) {
			t.Errorf("the input lacks %q:\n%s", want, in)
		}
	}
	if got.MadeFrom.Summaries == 0 || got.MadeFrom.Subtitles != "none" || !got.MadeFrom.LessToGoOn || got.MadeFrom.PictureSubtitles {
		t.Errorf("madeFrom: %+v", got.MadeFrom)
	}

	// A file whose only subtitles are pictures has none to send either,
	// and says which it is; one with a text track beside them doesn't.
	ask := func(subtitles ...probe.SubtitleStream) SceneMadeFrom {
		t.Helper()
		info, err := probe.Encode(&probe.MediaInfo{Subtitles: subtitles})
		if err != nil {
			t.Fatal(err)
		}
		seedExec(t, srv, `UPDATE media_files SET probe = ? WHERE id = ?`, string(info), v.files[[2]int64{2, 2}])
		got = SceneAnswer{}
		if r := doJSON(t, member, http.MethodPost, fmt.Sprintf("%s/api/files/%d/questions", srv.URL, v.files[[2]int64{2, 2}]), `{"positionMs":600000,"question":"missed"}`, &got); r.StatusCode != http.StatusOK {
			t.Fatalf("askAboutScene: %d %s", r.StatusCode, r.Body)
		}
		return got.MadeFrom
	}
	pgs := probe.SubtitleStream{Index: 2, Codec: "hdmv_pgs_subtitle", Language: "eng", Image: true}
	if made := ask(pgs, probe.SubtitleStream{Index: 3, Codec: "dvd_subtitle", Language: "fra", Image: true}); made.Subtitles != "none" || !made.PictureSubtitles || !made.LessToGoOn {
		t.Errorf("made from a file whose subtitles are pictures: %+v", made)
	}
	// This server has nothing to read subtitles with, so the text track
	// isn't sent; it is still not a file whose subtitles are pictures.
	if made := ask(pgs, probe.SubtitleStream{Index: 3, Codec: "subrip", Language: "eng"}); made.Subtitles != "none" || made.PictureSubtitles {
		t.Errorf("made from a file with a text track among pictures: %+v", made)
	}
}

// A file outside someone's limits is not found, and nothing is sent.
func TestAskAboutSceneLimits(t *testing.T) {
	t.Parallel()
	srv, g := newViewingServer(t)
	w := seedLimitsWorld(t, srv)
	r := doJSON(t, w.member, http.MethodPost, fmt.Sprintf("%s/api/files/%d/questions", srv.URL, w.hiddenFile), `{"positionMs":1000,"question":"who"}`, nil)
	if r.StatusCode != http.StatusNotFound || len(g.CallsFor(ai.Scene)) != 0 {
		t.Errorf("a hidden file: %d, %d calls", r.StatusCode, len(g.CallsFor(ai.Scene)))
	}
	if r := doJSON(t, w.member, http.MethodGet, fmt.Sprintf("%s/api/files/%d/frames/1000.jpg", srv.URL, w.hiddenFile), "", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("a hidden file's frame: %d", r.StatusCode)
	}
}

// Far into a film, the lines just before the moment rarely name anyone:
// once the server has the whole track, the earlier lines that name a
// character go too, each with the line either side of it, and no others.
func TestAskAboutSceneEarlierLines(t *testing.T) {
	t.Parallel()
	ffmpeg, path, info := sceneClipOf(t, "testsrc2=size=160x90:rate=2:duration=330",
		"1\n00:00:05,000 --> 00:00:07,000\nThis is Ann Tern. She rings the bell.\n\n"+
			"2\n00:00:09,000 --> 00:00:11,000\nAnd she is late again.\n\n"+
			"3\n00:00:40,000 --> 00:00:42,000\nNobody sails west tonight.\n\n"+
			"4\n00:01:00,000 --> 00:01:02,000\nFog on the water.\n\n"+
			"5\n00:05:10,000 --> 00:05:12,000\nIt's leaving!\n\n"+
			"6\n00:05:25,000 --> 00:05:27,000\n"+futureMarker+" was the captain all along.\n")
	w := seedSceneWith(t, ffmpeg, path, info, 330000)
	seedExec(t, w.srv, `INSERT INTO movie_cast (movie_id, billing, person_id, name, character) VALUES (?, 9, 504, 'Pim Sorrel', 'Agent West')`, w.movie)
	ask := func() string {
		t.Helper()
		w.g.Script(ai.Scene, aitest.Form(map[string]any{"context": "", "text": "Ann, on the quay.", "unsure": false, "people": []any{}}))
		if status, got := w.ask(t, `{"positionMs":320000,"question":"who"}`); status != http.StatusOK || got.Outcome != "unsure" {
			t.Fatalf("askAboutScene: %d %+v", status, got)
		}
		calls := w.g.CallsFor(ai.Scene)
		return calls[len(calls)-1].Request.Input
	}
	// Until the whole track is read, the lines of the last four minutes.
	if in := ask(); !strings.Contains(in, "[5:10] It's leaving!") || strings.Contains(in, futureMarker) {
		t.Errorf("the input before the track is read:\n%s", in)
	}
	var m probe.MediaInfo
	if parsed, err := probe.Parse(string(info)); err != nil || len(parsed.Subtitles) != 1 {
		t.Fatalf("the clip's subtitles: %v", err)
	} else {
		m = *parsed
	}
	if _, err := w.subs.Embedded(t.Context(), w.file, w.path, m.Subtitles[0].Index, "webvtt"); err != nil {
		t.Fatalf("reading the whole track: %v", err)
	}
	in := ask()
	for _, want := range []string{"Earlier lines that name a character, by time into the file:\n[0:05] This is Ann Tern. She rings the bell.\n[0:09] And she is late again.\n\nSubtitles just before the moment",
		"[5:10] It's leaving!", "about 96% of the way through"} {
		if !strings.Contains(in, want) {
			t.Errorf("the input lacks %q:\n%s", want, in)
		}
	}
	for _, leak := range []string{futureMarker, "sails west", "Fog on the water"} {
		if strings.Contains(in, leak) {
			t.Errorf("the input carries %q:\n%s", leak, in)
		}
	}
}

// A name a model gives is a character, who plays one, or a line of the
// cast list given back whole; someone who plays two parts says neither.
func TestSceneCastNamed(t *testing.T) {
	t.Parallel()
	sc := &scene{cast: []SceneCast{
		{Character: "Ann Tern", Actor: "Mara Quill", PersonID: 1}, {Character: "The Captain", Actor: "Odo Brann", PersonID: 2},
		{Character: "Twin One", Actor: "Lio Vance", PersonID: 3}, {Character: "Twin Two", Actor: "Lio Vance", PersonID: 3},
	}}
	for name, want := range map[string]string{
		"Ann Tern": "Ann Tern", "ann": "Ann Tern", "Mara Quill": "Ann Tern", "Ann Tern, played by Mara Quill": "Ann Tern", "The Captain (Odo Brann)": "The Captain",
		"Odo Brann - probably": "The Captain", "Ann Tern (probably)": "Ann Tern", "Lio Vance": "", "Twin Two": "Twin Two", "Somebody Else": "", "": "",
	} {
		if got, _ := sc.castNamed(name); got.Character != want {
			t.Errorf("castNamed(%q) = %q, want %q", name, got.Character, want)
		}
	}
}

// The words looked for are the characters' names and not what they are,
// as the cast list writes them or in capitals; each name's first and
// latest lines come first, with their neighbours, within the room given.
func TestNamingCues(t *testing.T) {
	t.Parallel()
	if got := nameWords([]string{"Ann Tern", "The Captain", "Agent West / Mr. West", "Dr. Émile Aubrac (voice)", "Bo", "the dog"}); !slices.Equal(got, []string{"Ann", "Tern", "West", "Émile", "Aubrac"}) {
		t.Errorf("nameWords = %q", got)
	}
	for text, want := range map[string]bool{
		"I'm West. FBI.": true, "WEST: Sit down.": true, "They went west.": false, "Westfield is closed.": false, "Ask Émile.": true, "midwest": false, "(West)": true,
	} {
		if got := saysWord(text, map[bool]string{true: "Émile", false: "West"}[strings.Contains(text, "mile")]); got != want {
			t.Errorf("saysWord(%q) = %v", text, got)
		}
	}
	var cues []sceneCue
	for i, text := range []string{"Morning.", "This is Ann.", "She's new.", "Right.", "Coffee?", "Ann, with me.", "Now.", "West wants you.", "Go.", "Fine.", "Ann!", "Run."} {
		cues = append(cues, sceneCue{start: int64(i) * 1000, text: text})
	}
	lines := func(cs []sceneCue) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.text)
		}
		return strings.Join(out, "|")
	}
	chars := []string{"Ann Tern", "Agent West"}
	if got := lines(namingCues(cues, chars, 1000)); got != "Morning.|This is Ann.|She's new.|Coffee?|Ann, with me.|Now.|West wants you.|Go.|Fine.|Ann!|Run." {
		t.Errorf("with room for all: %s", got)
	}
	// With room for little: each name's first line before anything else.
	if got := lines(namingCues(cues, chars, 50)); got != "This is Ann.|West wants you." {
		t.Errorf("with room for two lines: %s", got)
	}
	if got := namingCues(cues, []string{"The Captain"}, 1000); got != nil {
		t.Errorf("no names to look for: %+v", got)
	}
}

// The form is filled from its first part to its last, so its parts are in
// the order to work in; that is also alphabetical order, the order two of
// the providers' libraries send them in whatever this file says.
func TestSceneSchemaOrder(t *testing.T) {
	t.Parallel()
	if err := ai.CheckSchema(sceneSchema); err != nil {
		t.Fatal(err)
	}
	// members are an object's names and values, in the order written.
	members := func(raw json.RawMessage) (names []string, values []json.RawMessage) {
		dec := json.NewDecoder(bytes.NewReader(raw))
		if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
			t.Fatalf("not an object: %s", raw)
		}
		for dec.More() {
			name, err := dec.Token()
			if err != nil {
				t.Fatal(err)
			}
			var v json.RawMessage
			if err := dec.Decode(&v); err != nil {
				t.Fatal(err)
			}
			names, values = append(names, name.(string)), append(values, v)
		}
		return names, values
	}
	var check func(schema json.RawMessage) int
	check = func(schema json.RawMessage) (objects int) {
		names, values := members(schema)
		for i, name := range names {
			switch name {
			case "properties":
				parts, schemas := members(values[i])
				if !slices.IsSorted(parts) {
					t.Errorf("the parts %q are not in alphabetical order", parts)
				}
				objects++
				for _, s := range schemas {
					objects += check(s)
				}
			case "items":
				objects += check(values[i])
			}
		}
		return objects
	}
	if n := check(sceneSchema); n != 3 {
		t.Errorf("checked %d objects, want the answer, a person and a box", n)
	}
	var form map[string]any
	if err := json.Unmarshal(sceneSchema, &form); err != nil {
		t.Fatal(err)
	}
	if got := form["required"].([]any); len(got) != 4 || got[0] != "context" || got[3] != "unsure" {
		t.Errorf("required = %v", got)
	}
}

// A question about who is there is answered with the story first: why
// each person is in the scene, ahead of what they look like.
func TestSceneInstructionsLeadWithStory(t *testing.T) {
	t.Parallel()
	in := sceneInstructions(true, "en")
	for _, part := range []string{
		"why are they here now",
		"story: the part that matters most",
		"begin with the scene and not with a list",
		"only enough to pick them out in the frame",
		"Say nothing of what people look like or wear",
	} {
		if !strings.Contains(in, part) {
			t.Errorf("the instructions don't say %q", part)
		}
	}
	if what, how := strings.Index(in, "What they are after."), strings.Index(in, "How to tell who someone is."); what < 0 || what > how {
		t.Error("what the person is after comes before how to tell who someone is")
	}
}

// vttCues reads cues up to the moment as plain lines.
func TestVTTCues(t *testing.T) {
	t.Parallel()
	got := vttCues([]byte("WEBVTT\r\n\r\n1\r\n00:00:01.000 --> 00:00:02.000\r\n{\\an8}<b>Hello</b>\r\nthere\r\n\r\n01:00:05.250 --> 01:00:06.000 align:start\r\nLater\r\n\r\n00:00:03.000 --> 00:00:04.000\r\nHello there\r\n\r\n00:00:03.500 --> 00:00:04.000\r\nBye\r\n"), 0, 3_600_000)
	if len(got) != 2 || got[0].start != 1000 || got[0].text != "Hello there" || got[1].start != 3500 || got[1].text != "Bye" {
		t.Errorf("cues: %+v", got)
	}
	if got := vttCues([]byte("01:00:05.250 --> 01:00:06.000\nLater\n"), 0, 3_700_000); len(got) != 1 || got[0].start != 3_605_250 {
		t.Errorf("an hour in: %+v", got)
	}
}
