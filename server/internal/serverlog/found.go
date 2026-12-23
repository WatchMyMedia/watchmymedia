package serverlog

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/logline"
)

// Kind is a kind of thing the rules find.
type Kind string

const (
	PartFailed  Kind = "part-failed"
	PlayerError Kind = "player-error"
	ServerError Kind = "server-error"
	Waited      Kind = "waited"
	SlowStart   Kind = "slow-start"
	Refused     Kind = "refused"
	SlowAnswers Kind = "slow-answers"
	Stalled     Kind = "stalled"
	WorkerLeft  Kind = "worker"
	LostLines   Kind = "lines-lost"
	Marked      Kind = "mark"
)

// Severity is how much a found thing matters.
type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
	Mark    Severity = "mark"
)

// kinds is each kind's severity and what it is called.
var kinds = map[Kind]struct {
	severity Severity
	title    string
}{
	PartFailed:  {Error, "A part of the video could not be made"},
	PlayerError: {Error, "An app's player reported an error"},
	ServerError: {Error, "The server failed to answer"},
	Waited:      {Warning, "The picture waited"},
	SlowStart:   {Warning, "A play was slow to start"},
	Refused:     {Warning, "A channel or a recording was refused"},
	SlowAnswers: {Warning, "The server was slow to answer"},
	Stalled:     {Warning, "A connection stopped taking data"},
	WorkerLeft:  {Warning, "Another machine left or failed a job"},
	LostLines:   {Warning, "Lines of the log were lost"},
	Marked:      {Mark, "You marked a moment"},
}

var severities = []Severity{Error, Warning, Mark}

const (
	// longWait is a wait worth finding, and longStart a start.
	longWait  = 5 * time.Second
	longStart = 10 * time.Second
	// SlowAnswer is an answer slow enough that its request is kept in the
	// usual log. slowTimes of them for one page within slowWithin are
	// found.
	SlowAnswer = 2 * time.Second
	slowTimes  = 5
	slowWithin = 5 * time.Minute
	// A found thing names its first linesFirst lines and its newest, up to
	// linesKept, and a run finds foundKept things at most.
	linesFirst = 50
	linesKept  = 200
	foundKept  = 200
	// recent bounds what the rules remember of plays, pages and requests.
	recent = 256
)

// EveryTunerBusy is what the log says when a channel or a recording is
// refused for want of a tuner, for the rule that finds it.
const EveryTunerBusy = "every tuner is in use"

// rule finds one kind of thing in the lines whose message it names.
type rule struct {
	kind Kind
	// says are the messages the rule reads (logline.Line.Msg); none is
	// every line.
	says []string
	// about says what the line's thing is about, one found thing for each;
	// ok is false for a line that is none.
	about func(f *finder, k *Line) (about string, ok bool)
	// text is what to say of it, "" for the line's own.
	text func(f *finder, k *Line) string
	// with are the lines the thing has besides k.
	with func(f *finder, k *Line) []int64
}

// play is what a line about a play is found by.
func play(_ *finder, k *Line) (string, bool) { return cmp.Or(k.Play, k.Session, k.Channel), true }

// rules is every rule. A line is of the first it matches.
var rules = []rule{
	{kind: Marked, about: func(_ *finder, k *Line) (string, bool) {
		return strconv.FormatInt(k.ID, 10), k.Source == logline.SourceMark
	}},
	// Errors of the apps' players: no app sends them yet, so nothing
	// matches.
	{kind: PlayerError, about: func(_ *finder, k *Line) (string, bool) {
		return cmp.Or(k.Play, k.Session), k.Source == logline.SourceApp && k.Level >= slog.LevelError
	}},
	{kind: PartFailed, says: []string{"playback run failed", "playback segment not ready", "live encoder failed", "live encoder could not start"}, about: play},
	{kind: PartFailed, says: []string{"live session failed"}, about: func(f *finder, k *Line) (string, bool) {
		switch k.Attr("reason") {
		case "encoder_failed": // the encoder's own line says more
			return "", false
		case "ladder_not_ready", "stream_stalled", "switch_failed", "output_failed", "storage_error", "storage_limit":
			return play(f, k)
		}
		return "", false
	}},
	{kind: PartFailed, says: []string{"http"}, with: answered, about: func(_ *finder, k *Line) (string, bool) {
		return cmp.Or(k.Play, k.Session), k.Session != "" && status(k) >= 500
	}},
	{kind: ServerError, says: []string{"http", "request panicked"}, with: answered, about: func(_ *finder, k *Line) (string, bool) {
		return page(k), k.Msg != "http" || status(k) >= 500
	}},
	{kind: Waited, about: func(f *finder, k *Line) (string, bool) {
		waited, starting := f.waited(k)
		return k.Play, waited >= longWait && !starting
	}},
	{kind: SlowStart, about: func(f *finder, k *Line) (string, bool) {
		waited, starting := f.waited(k)
		return k.Play, waited >= longStart && starting
	}, text: func(f *finder, k *Line) string {
		waited, _ := f.waited(k)
		return tookToStart(waited)
	}},
	{kind: SlowStart, says: []string{"slow playback start"}, about: func(f *finder, k *Line) (string, bool) {
		about, _ := play(f, k)
		ms, _ := strconv.ParseInt(k.Attr("total_ms"), 10, 64)
		return about, ms >= longStart.Milliseconds()
	}, text: func(_ *finder, k *Line) string {
		ms, _ := strconv.ParseInt(k.Attr("total_ms"), 10, 64)
		return tookToStart(time.Duration(ms) * time.Millisecond)
	}},
	{kind: Refused, says: []string{EveryTunerBusy}, about: func(_ *finder, k *Line) (string, bool) {
		return cmp.Or(k.Recording, k.Channel), true
	}},
	{kind: SlowAnswers, says: []string{"http"}, about: func(f *finder, k *Line) (string, bool) {
		return page(k), k.Session == "" && f.slow(k)
	}, text: func(f *finder, k *Line) string {
		return fmt.Sprintf("%s took %s or more", page(k), SlowAnswer)
	}, with: func(f *finder, k *Line) []int64 { return f.slowLines(page(k)) }},
	{kind: Stalled, says: []string{"reset a stalled media connection"}, about: play},
	{kind: WorkerLeft, says: []string{"worker left", "playback run's machine is gone; the play goes on elsewhere", "playback session ends: its machine is gone and no other can take its runs"},
		about: func(_ *finder, k *Line) (string, bool) {
			// Not one an admin sent away, or that came straight back.
			switch k.Attr("reason") {
			case "the server is stopping", "it joined again", "an admin removed it", "its key was revoked":
				return "", false
			}
			return cmp.Or(k.Machine, k.Play, k.Session), true
		}},
	{kind: LostLines, says: []string{LinesLost, "lines of plays were lost: the server logged faster than they could be kept"},
		about: func(*finder, *Line) (string, bool) { return "", true }},
}

// Found is one thing the rules found in a run's lines.
type Found struct {
	ID       int64
	Kind     Kind
	Severity Severity
	Title    string
	// Text is a sentence's worth on what happened, from its newest line.
	Text string
	// What it is about, as a line's; "" for none.
	Play, Session, Channel, Recording, Machine string
	First, Last                                time.Time
	Times                                      int64
	// Lines are its lines' ids: the first and the newest of them, or for a
	// marked moment the first and the last line of the time around it.
	Lines []int64

	about string
	// dirty is set while it differs from what is saved, and news while that
	// is worth telling a page showing it.
	dirty, news bool
}

// Count is how many lines the thing has.
func (f *Found) Count() int64 {
	if f.Kind == Marked && len(f.Lines) == 2 {
		return f.Lines[1] - f.Lines[0] + 1
	}
	return int64(len(f.Lines))
}

// finder runs the rules over a run's lines and remembers what they need.
type finder struct {
	things map[string]*Found
	// started is when plays began: a wait that began with one is its start.
	started *lately[time.Time]
	// failed is the line that says why a request failed, by its request ID:
	// it comes before the request's own.
	failed *lately[int64]
	// slows are the slow answers of each page within slowWithin.
	slows *lately[[]slowAnswer]
	// failing is set while what was found can't be saved.
	failing bool
}

type slowAnswer struct {
	at time.Time
	id int64
}

func newFinder() *finder {
	return &finder{things: map[string]*Found{}, started: newLately[time.Time](), failed: newLately[int64](), slows: newLately[[]slowAnswer]()}
}

// look runs the rules over kept lines, and saves and tells what they found.
func (l *Log) look(m *Mode, kept []Line) {
	f := l.finder
	for i := range kept {
		f.see(&kept[i])
	}
	ctx := context.Background()
	var dirty []*Found
	for _, t := range f.things {
		if t.dirty {
			dirty = append(dirty, t)
		}
	}
	if len(dirty) == 0 {
		return
	}
	err := db.RetryBusy(ctx, time.Minute, func() error {
		tx, err := l.o.Conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		q := l.o.Queries.WithTx(tx)
		for _, t := range dirty {
			lines, _ := json.Marshal(t.Lines)
			if t.ID, err = q.PutLogFound(ctx, db.PutLogFoundParams{
				RunID: m.Run, Kind: string(t.Kind), About: t.about, Text: t.Text, Play: t.Play, Session: t.Session, Channel: t.Channel,
				Recording: t.Recording, Machine: t.Machine, FirstAt: db.FormatTime(t.First), LastAt: db.FormatTime(t.Last), Times: t.Times, Lines: string(lines),
			}); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
	if err != nil {
		if !f.failing { // the line saying so comes here too
			f.failing = true
			l.o.Log.Warn("what went wrong could not be saved; it is tried again with the next line", "err", err)
		}
		return
	}
	f.failing = false
	news := false
	for _, t := range dirty {
		news = news || t.news
		t.dirty, t.news = false, false
	}
	if news {
		l.changed()
	}
}

// see runs the rules over one line.
func (f *finder) see(k *Line) {
	f.remember(k)
	for _, t := range f.things {
		// The lines after a mark are found with it too.
		if t.Kind == Marked && len(t.Lines) == 2 && k.ID > t.Lines[1] && !k.At.After(t.First.Add(MarkAround)) {
			t.Lines[1], t.dirty = k.ID, true
		}
	}
	for i := range rules {
		r := &rules[i]
		if len(r.says) > 0 && !slices.Contains(r.says, k.Msg) {
			continue
		}
		about, ok := r.about(f, k)
		if !ok {
			continue
		}
		f.add(r, k, about)
		return
	}
}

func (f *finder) add(r *rule, k *Line, about string) {
	key := string(r.kind) + " " + about
	t := f.things[key]
	if t == nil {
		if len(f.things) >= foundKept {
			return
		}
		t = &Found{Kind: r.kind, Severity: kinds[r.kind].severity, Title: kinds[r.kind].title, about: about, First: k.At,
			Play: k.Play, Channel: k.Channel, Recording: k.Recording, Machine: k.Machine}
		f.things[key] = t
	}
	t.dirty, t.news = true, true
	t.Last, t.Session = k.At, k.Session
	if t.Text = k.Text; r.text != nil {
		t.Text = r.text(f, k)
	}
	if r.kind == Marked {
		t.Times, t.Lines = 1, []int64{max(k.around, 1), k.ID}
		return
	}
	ids := []int64{k.ID}
	if r.with != nil {
		ids = append(r.with(f, k), k.ID)
	}
	fresh := int64(0)
	for _, id := range ids {
		if slices.Contains(t.Lines, id) {
			continue
		}
		fresh++
		t.Lines = append(t.Lines, id)
		if len(t.Lines) > linesKept {
			t.Lines = slices.Delete(t.Lines, linesFirst, linesFirst+1)
		}
	}
	if r.kind == SlowAnswers {
		// The ones that made it enough of them count too.
		t.First = earliest(t.First, f.slows.get(about)[0].at)
		t.Times += fresh
		return
	}
	t.Times++
}

// remember notes what the rules need of a line that is none of theirs.
func (f *finder) remember(k *Line) {
	switch {
	case k.Msg == "request failed":
		if id := k.Attr("req_id"); id != "" {
			f.failed.put(id, k.ID)
		}
	case k.Play != "" && strings.HasPrefix(k.Text, "play started"):
		f.started.put(k.Play, k.At)
	}
}

// answered is the line that says why the request k is of failed.
func answered(f *finder, k *Line) []int64 {
	if id := f.failed.get(k.Attr("req_id")); id != 0 {
		return []int64{id}
	}
	return nil
}

func tookToStart(d time.Duration) string { return fmt.Sprintf("took %.1f s to start", d.Seconds()) }

// waited is how long the player says in k that its picture waited, 0 for a
// line that is no wait, and whether that was the play starting.
func (f *finder) waited(k *Line) (long time.Duration, starting bool) {
	if k.Play == "" || k.Source != logline.SourceServer || k.Data == "" {
		return 0, false
	}
	var w struct {
		WaitedMs int64 `json:"waitedMs"`
	}
	if json.Unmarshal([]byte(k.Data), &w) != nil {
		return 0, false
	}
	long = time.Duration(w.WaitedMs) * time.Millisecond
	start := f.started.get(k.Play)
	return long, !start.IsZero() && k.At.Add(-long).Sub(start) <= time.Second
}

// slow notes a slow answer, and reports whether its page has had enough of
// them lately.
func (f *finder) slow(k *Line) bool {
	// The usual log has a request's line when it failed or was slow; one
	// only detailed logging keeps is quick, or stays open on purpose.
	if took, err := time.ParseDuration(k.Attr("dur")); err != nil || k.Detailed || took < SlowAnswer {
		return false
	}
	p := page(k)
	was := slices.DeleteFunc(f.slows.get(p), func(s slowAnswer) bool { return k.At.Sub(s.at) > slowWithin })
	was = append(was, slowAnswer{k.At, k.ID})
	if len(was) > slowTimes {
		was = slices.Delete(was, 0, len(was)-slowTimes)
	}
	f.slows.put(p, was)
	return len(was) >= slowTimes
}

func (f *finder) slowLines(p string) []int64 {
	var ids []int64
	for _, s := range f.slows.get(p) {
		ids = append(ids, s.id)
	}
	return ids
}

func status(k *Line) int {
	n, _ := strconv.Atoi(k.Attr("status"))
	return n
}

// page is what a request asked for, whichever title or play it was of: its
// method and its path with the numbers left out.
func page(k *Line) string {
	parts := strings.Split(k.Attr("path"), "/")
	for i, p := range parts {
		if p != "" && strings.Trim(p, "0123456789") == "" {
			parts[i] = "…"
		}
	}
	return strings.TrimSpace(k.Attr("method") + " " + strings.Join(parts, "/"))
}

// lately remembers the newest few values by key.
type lately[T any] struct {
	values map[string]T
	order  []string
}

func newLately[T any]() *lately[T] { return &lately[T]{values: map[string]T{}} }

func (l *lately[T]) get(key string) T { return l.values[key] }

func (l *lately[T]) put(key string, v T) {
	if _, ok := l.values[key]; !ok {
		l.order = append(l.order, key)
		if len(l.order) > recent {
			delete(l.values, l.order[0])
			l.order = l.order[1:]
		}
	}
	l.values[key] = v
}

// found is a finder that carries on from what run has found.
func (l *Log) found(ctx context.Context, run int64) (*finder, error) {
	rows, err := l.o.Queries.ListLogFound(ctx, run)
	if err != nil {
		return nil, err
	}
	f := newFinder()
	for _, r := range rows {
		t := foundFromRow(r)
		f.things[string(t.Kind)+" "+t.about] = &t
	}
	return f, nil
}

func foundFromRow(r db.LogFound) Found {
	k := Kind(r.Kind)
	t := Found{ID: r.ID, Kind: k, Severity: kinds[k].severity, Title: kinds[k].title, Text: r.Text, about: r.About,
		Play: r.Play, Session: r.Session, Channel: r.Channel, Recording: r.Recording, Machine: r.Machine,
		First: db.ParseTime(r.FirstAt), Last: db.ParseTime(r.LastAt), Times: r.Times}
	_ = json.Unmarshal([]byte(r.Lines), &t.Lines)
	return t
}

// worst sorts errors first, then warnings, then marks, and the newest
// first within each.
func worst(a, b Found) int {
	return cmp.Or(cmp.Compare(slices.Index(severities, a.Severity), slices.Index(severities, b.Severity)), b.Last.Compare(a.Last), cmp.Compare(b.ID, a.ID))
}
