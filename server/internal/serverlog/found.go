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
	PartFailed   Kind = "part-failed"
	PlayerError  Kind = "player-error"
	ServerError  Kind = "server-error"
	OtherService Kind = "other-service"
	Waited       Kind = "waited"
	SlowStart    Kind = "slow-start"
	Refused      Kind = "refused"
	SlowAnswers  Kind = "slow-answers"
	Stalled      Kind = "stalled"
	WorkerLeft   Kind = "worker"
	LostLines    Kind = "lines-lost"
	Marked       Kind = "mark"
)

// Kinds is every kind.
var Kinds = []Kind{PartFailed, PlayerError, ServerError, OtherService, Waited, SlowStart, Refused, SlowAnswers, Stalled, WorkerLeft, LostLines, Marked}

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
	PartFailed:   {Error, "A part of the video could not be made"},
	PlayerError:  {Error, "An app's player reported an error"},
	ServerError:  {Error, "The server failed to answer"},
	OtherService: {Warning, "Another service didn't answer"},
	Waited:       {Warning, "The picture waited"},
	SlowStart:    {Warning, "A play was slow to start"},
	Refused:      {Warning, "A play, a channel or a recording was refused"},
	SlowAnswers:  {Warning, "The server was slow to answer"},
	Stalled:      {Warning, "A connection stopped taking data"},
	WorkerLeft:   {Warning, "Another machine left or failed a job"},
	LostLines:    {Warning, "Lines of the log were lost"},
	Marked:       {Mark, "You marked a moment"},
}

var severities = []Severity{Error, Warning, Mark}

const (
	// longStart is a start worth finding. Which waits are is Activity's to
	// say (logline.CodeTrouble).
	longStart = 10 * time.Second
	// SlowAnswer is an answer slow enough that its request is kept in the
	// usual log. slowTimes of them for one page within slowWithin are
	// found.
	SlowAnswer = 2 * time.Second
	slowTimes  = 5
	slowWithin = 5 * time.Minute
	// A found thing names its first linesFirst lines and its newest, up to
	// linesKept. A run finds foundKept things at most, foundOfApps of them
	// errors of the apps' players: any app can tell of as many as it likes.
	// The moments an admin marks are beside them, as many again.
	linesFirst  = 50
	linesKept   = 200
	foundKept   = 200
	foundOfApps = 20
	// recent bounds what the rules remember of plays, pages and requests.
	recent = 256
)

// rule finds one kind of thing in the lines with its code.
type rule struct {
	kind Kind
	// code is what the lines the rule reads say they are (logline.Code…);
	// "" is every line.
	code string
	// about says what the line's thing is about, one found thing for each;
	// ok is false for a line that is none.
	about func(f *finder, k *Line) (about string, ok bool)
	// text is what to say of it, "" for the line's own. Its line has the
	// machines' names marked.
	text func(f *finder, k *Line) string
	// with are the lines the thing has besides k; more says each is once
	// more that it happened.
	with func(f *finder, k *Line) []seen
	more bool
	// again reports whether another line has told of the same already: k is
	// the thing's too, but it happened no more often.
	again func(f *finder, k *Line) bool
}

// play is what a line about a play is found by.
func play(_ *finder, k *Line) (string, bool) { return cmp.Or(k.Play, k.Session, k.Channel), true }

// rules is every rule. A line is of the first it matches.
var rules = []rule{
	{kind: Marked, about: func(_ *finder, k *Line) (string, bool) {
		return strconv.FormatInt(k.ID, 10), k.Source == logline.SourceMark
	}},
	// Errors the apps' players stopped on, by what the apps tell (FromApp).
	// Those a player got past are warnings, and none of what else they tell is
	// found: which waits are trouble is Activity's to say, whoever else tells
	// of them.
	{kind: PlayerError, about: func(_ *finder, k *Line) (string, bool) {
		return cmp.Or(k.Play, k.Session, k.Recording), k.Source == logline.SourceApp && k.Level >= slog.LevelError
	}},
	{kind: PartFailed, code: logline.CodePartFailed, about: play},
	{kind: PartFailed, code: logline.CodeAnswerFailed, with: answered, about: func(_ *finder, k *Line) (string, bool) {
		return cmp.Or(k.Play, k.Session), k.Session != ""
	}},
	{kind: ServerError, code: logline.CodeAnswerFailed, with: answered, about: func(_ *finder, k *Line) (string, bool) { return page(&k.Line), true }},
	{kind: OtherService, code: logline.CodeServiceFailed, with: answered, about: func(_ *finder, k *Line) (string, bool) { return k.Attr(WhyKey), true },
		text: func(_ *finder, k *Line) string {
			return fmt.Sprintf("%s didn't answer (%s)", cmp.Or(k.Attr(WhyKey), "another service"), page(&k.Line))
		}},
	// A play that has had trouble, by its waits: those before the one that
	// made it so are the thing's too.
	{kind: Waited, code: logline.CodeTrouble, about: play, more: true, with: func(f *finder, k *Line) []seen { return f.waits.get(k.Play) }},
	{kind: SlowStart, code: logline.CodeFirstPicture, about: func(_ *finder, k *Line) (string, bool) {
		return k.Play, tookToShow(k) >= longStart
	}, text: func(_ *finder, k *Line) string { return tookToStart(tookToShow(k)) },
		again: func(f *finder, k *Line) bool { return f.timed.get(k.Play) }}, // the server timed it too
	{kind: SlowStart, code: logline.CodeSlowStart, about: func(f *finder, k *Line) (string, bool) {
		about, _ := play(f, k)
		return about, total(k) >= longStart
	}, text: func(_ *finder, k *Line) string { return tookToStart(total(k)) }},
	{kind: Refused, code: logline.CodeRefused, about: func(_ *finder, k *Line) (string, bool) {
		return cmp.Or(k.Recording, k.Channel, k.Attr(WhyKey)), true
	}, text: func(_ *finder, k *Line) string { return k.Attr(WhyKey) }},
	{kind: SlowAnswers, code: logline.CodeAnswerSlow, about: func(f *finder, k *Line) (string, bool) {
		return page(&k.Line), k.Session == "" && f.slow(k)
	}, text: func(f *finder, k *Line) string {
		return fmt.Sprintf("%s took %s or more", page(&k.Line), SlowAnswer)
	}, more: true, with: func(f *finder, k *Line) []seen { return f.slows.get(page(&k.Line)) }},
	{kind: Stalled, code: logline.CodeStalled, about: play},
	{kind: WorkerLeft, code: logline.CodeWorkerLeft, about: func(_ *finder, k *Line) (string, bool) { return cmp.Or(k.Machine, k.Play, k.Session), true }},
	{kind: LostLines, code: logline.CodeLinesLost, about: func(*finder, *Line) (string, bool) { return "", true }},
}

// WhyKey is the key a request's line says under why it was refused, or
// which other service didn't answer.
const WhyKey = "why"

// Found is one thing the rules found in a run's lines.
type Found struct {
	ID       int64
	Kind     Kind
	Severity Severity
	Title    string
	// Text is a sentence's worth on what happened, from its newest line. A
	// machine's name in it, in Channel or in Recording is marked, as in a
	// line (logline.Marked).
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
	// waits are a play's waits that count.
	waits *lately[[]seen]
	// timed are the plays whose slow start the server timed itself.
	timed *lately[bool]
	// failed is the line that says why a request failed, by its request ID:
	// it comes before the request's own.
	failed *lately[seen]
	// slows are the slow answers of each page within slowWithin.
	slows *lately[[]seen]
	// failing is set while what was found can't be saved.
	failing bool
}

// seen is a line the rules remember.
type seen struct {
	at time.Time
	id int64
}

func newFinder() *finder {
	return &finder{things: map[string]*Found{}, waits: newLately[[]seen](), timed: newLately[bool](), failed: newLately[seen](), slows: newLately[[]seen]()}
}

// look runs the rules over kept lines, and saves and tells what they found.
// The rules read a line plain; what they found says it as marked does, the
// same line with the machines' names in it marked.
func (l *Log) look(m *Mode, kept, marked []Line) {
	f, now := l.finder, l.o.Now()
	for i := range kept {
		f.see(now, &kept[i], &marked[i])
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

// see runs the rules over one line, k, which is also marked.
func (f *finder) see(now time.Time, k, marked *Line) {
	f.remember(k)
	// An app's line says when something happened, which it tells of later:
	// after a mark's two minutes it brings none of the lines before it in.
	came := k.At
	if k.Source == logline.SourceApp {
		came = latest(came, now)
	}
	for _, t := range f.things {
		// The lines after a mark are found with it too.
		if t.Kind == Marked && len(t.Lines) == 2 && k.ID > t.Lines[1] && !came.After(t.First.Add(MarkAround)) {
			t.Lines[1], t.dirty = k.ID, true
		}
	}
	for i := range rules {
		r := &rules[i]
		if r.code != "" && r.code != k.Code {
			continue
		}
		about, ok := r.about(f, k)
		if !ok {
			continue
		}
		f.add(r, k, marked, about)
		return
	}
}

func (f *finder) add(r *rule, k, marked *Line, about string) {
	key := string(r.kind) + " " + about
	t := f.things[key]
	if t == nil {
		if !f.room(r.kind) {
			return
		}
		t = &Found{Kind: r.kind, Severity: kinds[r.kind].severity, Title: kinds[r.kind].title, about: about, First: k.At,
			Play: k.Play, Channel: marked.Channel, Recording: marked.Recording, Machine: k.Machine}
		f.things[key] = t
	}
	t.dirty, t.news = true, true
	t.Last, t.Session = k.At, k.Session
	t.Text = marked.Text
	if r.text != nil {
		t.Text = cmp.Or(r.text(f, marked), marked.Text)
	}
	if r.kind == Marked {
		t.Times, t.Lines = 1, []int64{max(k.around, 1), k.ID}
		return
	}
	lines := []seen{{k.At, k.ID}}
	if r.with != nil {
		lines = append(slices.Clone(r.with(f, k)), lines...)
	}
	fresh := int64(0)
	for _, s := range lines {
		if slices.Contains(t.Lines, s.id) {
			continue
		}
		fresh++
		t.Lines = append(t.Lines, s.id)
		if len(t.Lines) > linesKept {
			t.Lines = slices.Delete(t.Lines, linesFirst, linesFirst+1)
		}
	}
	if r.more {
		t.First = earliest(t.First, lines[0].at)
		t.Times += fresh
		return
	}
	if r.again == nil || !r.again(f, k) {
		t.Times++
	}
	if r.code == logline.CodeSlowStart && k.Play != "" {
		f.timed.put(k.Play, true)
	}
}

// room reports whether another thing of a kind is kept.
func (f *finder) room(kind Kind) bool {
	of := map[Kind]int{}
	for _, t := range f.things {
		of[t.Kind]++
	}
	switch kind {
	case Marked:
		return of[Marked] < foundKept
	case PlayerError:
		if of[PlayerError] >= foundOfApps {
			return false
		}
	}
	return len(f.things)-of[Marked] < foundKept
}

// remember notes what the rules need of a line that is none of theirs.
func (f *finder) remember(k *Line) {
	switch k.Code {
	case logline.CodeAnswerWhy:
		if id := k.Attr("req_id"); id != "" {
			f.failed.put(id, seen{k.At, k.ID})
		}
	case logline.CodeWaited:
		f.waits.put(k.Play, some(f.waits.get(k.Play), k))
	}
}

// answered is the line that says why the request k is of failed.
func answered(f *finder, k *Line) []seen {
	if why := f.failed.get(k.Attr("req_id")); why.id != 0 {
		return []seen{why}
	}
	return nil
}

// total is how long the start a line times took.
func total(k *Line) time.Duration {
	ms, _ := strconv.ParseInt(k.Attr("total_ms"), 10, 64)
	return time.Duration(ms) * time.Millisecond
}

func tookToStart(d time.Duration) string { return fmt.Sprintf("took %.1f s to start", d.Seconds()) }

// tookToShow is how long a play took to show its first picture: as its player
// timed it, which is what Activity shows, or as long as it said it waited.
func tookToShow(k *Line) time.Duration {
	var w struct {
		WaitedMs  int64 `json:"waitedMs"`
		StartupMs int64 `json:"startupMs"`
	}
	_ = json.Unmarshal([]byte(k.Data), &w)
	return time.Duration(cmp.Or(w.StartupMs, w.WaitedMs)) * time.Millisecond
}

// slow notes a slow answer, and reports whether its page has had enough of
// them lately.
func (f *finder) slow(k *Line) bool {
	p := page(&k.Line)
	was := some(slices.DeleteFunc(f.slows.get(p), func(s seen) bool { return k.At.Sub(s.at) > slowWithin }), k)
	f.slows.put(p, was)
	return len(was) >= slowTimes
}

// some is of with k, the newest few of them.
func some(of []seen, k *Line) []seen {
	of = append(of, seen{k.At, k.ID})
	return slices.Delete(of, 0, max(len(of)-slowTimes, 0))
}

// page is what a request asked for, whichever title or play it was of: its
// method and its path with the numbers left out.
func page(k *logline.Line) string {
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
// first within each. Two last seen in the same instant go by their newest
// lines: their own ids say nothing, as things found together are saved in
// no order.
func worst(a, b Found) int {
	return cmp.Or(cmp.Compare(slices.Index(severities, a.Severity), slices.Index(severities, b.Severity)), b.Last.Compare(a.Last),
		cmp.Compare(b.newest(), a.newest()), cmp.Compare(b.ID, a.ID))
}

// newest is the id of the thing's newest line, 0 with none.
func (f *Found) newest() int64 {
	if len(f.Lines) == 0 {
		return 0
	}
	return f.Lines[len(f.Lines)-1]
}
