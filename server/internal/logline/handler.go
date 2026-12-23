package logline

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

const (
	// maxValue and maxText are how much of one value and of one line is
	// kept, in bytes: enough for the top of a stack and the end of an
	// error, and a bound on what a line can hold.
	maxValue = 2000
	maxText  = 4000
	// ffmpegLines is how many lines of the converter's own output a record
	// keeps, each as a line of its own.
	ffmpegLines = 12
)

// Scope is what a logger says of all its lines.
type Scope struct {
	Part Part
	// Area is where in the part a line that is about no play is from; ""
	// is the part's own.
	Area string
	// Detailed marks lines only detailed logging keeps, whatever their
	// level, as an ordinary request's is.
	Detailed bool
	// Outside marks lines a stranger can cause, where no request says so
	// (Line.Outside).
	Outside bool
	// Few marks lines of which a few say it all (Line.Few).
	Few bool
}

// Sink takes the lines it wants. Both of its methods are called while a
// package logs, often under its lock: they return at once.
type Sink interface {
	// Wants reports whether the sink takes a line of this level from a
	// logger of this scope. A line no sink wants is never made, and a
	// record below the log's own level that no sink wants costs no more
	// than asking.
	Wants(level slog.Level, s Scope) bool
	// Take is given a line that Wants took. The line is shared: a sink
	// must not change it.
	Take(l *Line)
}

// Handler passes every record to the handler it wraps, and a cleaned line
// of it to each sink that wants one.
type Handler struct {
	next   slog.Handler
	sinks  []Sink
	scope  Scope
	bound  []slog.Attr
	prefix string
}

// Wrap returns a handler over next that also gives sinks its lines. Its
// loggers are of Everything until In names a part.
func Wrap(next slog.Handler, sinks ...Sink) *Handler {
	return &Handler{next: next, sinks: sinks, scope: Scope{Part: Everything}}
}

// In returns log for the part of the server scope names, for a package
// handed its logger. The log itself shows no difference. A logger that
// isn't wrapped comes back as it is.
func In(log *slog.Logger, s Scope) *slog.Logger {
	if log == nil {
		return nil
	}
	h, ok := log.Handler().(*Handler)
	if !ok {
		return log
	}
	in := *h
	in.scope = s
	return slog.New(&in)
}

// Alone returns a logger that writes to the log itself and to no sink, for
// what reading the kept lines logs: it would add a line each time.
func Alone(log *slog.Logger) *slog.Logger {
	if h, ok := log.Handler().(*Handler); ok {
		return slog.New(h.next)
	}
	return log
}

func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	if h.next.Enabled(ctx, l) {
		return true
	}
	for _, s := range h.sinks {
		if s.Wants(l, h.scope) {
			return true
		}
	}
	return false
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	var err error
	if h.next.Enabled(ctx, r.Level) {
		err = h.next.Handle(ctx, r)
	}
	var l *Line
	var output []*Line
	for _, s := range h.sinks {
		if !s.Wants(r.Level, h.scope) {
			continue
		}
		if l == nil {
			l, output = h.lines(ctx, r)
		}
		s.Take(l)
		for _, o := range output {
			s.Take(o)
		}
	}
	return err
}

func (h *Handler) WithAttrs(as []slog.Attr) slog.Handler {
	with := *h
	with.next = h.next.WithAttrs(as)
	with.bound = make([]slog.Attr, len(h.bound), len(h.bound)+len(as))
	copy(with.bound, h.bound)
	for _, a := range as {
		a.Key = h.prefix + a.Key
		with.bound = append(with.bound, a)
	}
	return &with
}

func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	with := *h
	with.next, with.prefix = h.next.WithGroup(name), h.prefix+name+"."
	return &with
}

// As is a value the log shows as full, and a line keeps as kept says it,
// which is asked only for a line that is kept and answers with it cleaned
// already: a request's path is whole in the log, and its route in a line.
func As(full string, kept func() string) slog.Value { return slog.AnyValue(keptAs{full, kept}) }

type keptAs struct {
	full string
	kept func() string
}

// MarshalText is how the log's own handlers write the value, text and JSON
// alike: as the string it is.
func (k keptAs) MarshalText() ([]byte, error) { return []byte(k.full), nil }

// builder gathers a record's line.
type builder struct {
	*Line
	text   strings.Builder
	stderr string
}

// lines is the record cleaned, and what its "stderr" says as lines of
// their own.
func (h *Handler) lines(ctx context.Context, r slog.Record) (*Line, []*Line) {
	asked := RequestOf(ctx)
	outside := h.scope.Outside || asked != nil && !asked.Known()
	b := builder{Line: &Line{
		At: r.Time, Level: r.Level, Part: h.scope.Part, Source: SourceServer,
		Detailed: h.scope.Detailed || r.Level < slog.LevelInfo,
		Outside:  outside, Few: outside || h.scope.Few,
		Msg:   Clean(r.Message),
		attrs: make([]attr, 0, len(h.bound)+r.NumAttrs()),
	}}
	b.text.Grow(256)
	b.text.WriteString(b.Msg)
	for _, a := range h.bound {
		b.add(a, "")
	}
	r.Attrs(func(a slog.Attr) bool {
		b.add(a, h.prefix)
		return true
	})
	l := b.Line
	l.Text = Clip(b.text.String(), maxText)
	l.Msg = Clip(l.Msg, maxText)
	about := l.Session != "" || l.Play != ""
	if about && l.Part == Everything {
		// A package that serves every part, as the API does, names a play
		// only when playing.
		l.Part = Playback
	}
	switch {
	case about && l.Part != LiveTV:
		l.Area = AreaOf(r.Message)
	case h.scope.Area != "":
		l.Area = h.scope.Area
	case partArea[l.Part] != "":
		l.Area = partArea[l.Part]
	default:
		l.Area = AreaServer
	}
	if b.stderr == "" {
		return l, nil
	}
	out := strings.Split(strings.TrimSpace(b.stderr), "\n")
	if len(out) > ffmpegLines {
		out = out[len(out)-ffmpegLines:]
	}
	var lines []*Line
	for _, text := range out {
		if text = Clip(Clean(text), maxText); text == "" {
			continue
		}
		o := *l
		o.Area, o.Msg, o.Text, o.Data, o.Code, o.attrs = AreaFFmpeg, "", text, "", "", nil
		lines = append(lines, &o)
	}
	return l, lines
}

// add puts one attribute in the line: what it is about in its own field,
// and the rest in its text unless it is left out.
func (b *builder) add(a slog.Attr, prefix string) {
	a.Value = a.Value.Resolve()
	key := prefix + a.Key
	if a.Value.Kind() == slog.KindGroup {
		if a.Key != "" {
			prefix = key + "."
		}
		for _, g := range a.Value.Group() {
			b.add(g, prefix)
		}
		return
	}
	switch key {
	case "session":
		// A sign-in has sessions of its own, which are no play's.
		if b.Part != SignIn {
			b.Session = a.Value.String()
			return
		}
	case "play":
		b.Play = a.Value.String()
		return
	case CodeKey:
		b.Code = a.Value.String()
		return
	case "stderr":
		b.stderr = a.Value.String()
		return
	case "user", "user_id", "by":
		// The account, by its ID: its name is never kept. A name in "by"
		// or "user" is dropped below.
		if a.Value.Kind() == slog.KindInt64 {
			b.User = a.Value.Int64()
			return
		}
	case "device":
		// A number is a graphics device's, not somebody's phone.
		if a.Value.Kind() == slog.KindInt64 {
			b.put(key, a.Value.String())
			return
		}
	case "req_id":
		// The router puts the machine's name in front of it.
		id := a.Value.String()
		b.put(key, id[strings.LastIndexByte(id, '/')+1:])
		return
	}
	if dropped(key) {
		return
	}
	var about *string
	switch key {
	case "channel":
		about = &b.Channel
	case "recording":
		about = &b.Recording
	case "worker", "machine", "last_machine", "new_worker":
		about = &b.Machine
	default:
		is := aValue
		if places[key] {
			is = aHost
		}
		b.put(key, value(a.Value, is))
		return
	}
	// A name, which may be put as an address or a path is and is neither.
	*about = Clip(withoutAddresses(a.Value.String()), maxValue)
	if about == &b.Machine {
		b.Machines = append(b.Machines, b.Machine)
	}
	b.put(key, *about)
}

func (b *builder) put(key, v string) {
	if !plainWord(key) {
		key = Clean(key)
	}
	a := attr{key, v}
	b.attrs = append(b.attrs, a)
	a.write(&b.text)
}

// write puts a in a line's text.
func (a attr) write(text *strings.Builder) {
	text.WriteByte(' ')
	text.WriteString(a.key)
	text.WriteByte('=')
	text.WriteString(a.value)
}

// value is an attribute's value as a line keeps it.
func value(v slog.Value, is saying) string {
	switch v.Kind() {
	case slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindBool, slog.KindDuration:
		return v.String()
	case slog.KindTime:
		return v.Time().UTC().Format(time.RFC3339)
	case slog.KindAny:
		if k, ok := v.Any().(keptAs); ok {
			return k.kept()
		}
	}
	s := v.String()
	if len(s) > 2*maxValue {
		// Cleaning takes time by length, and only shortens a value. It is
		// cut between words: half a token doesn't look like one.
		s = s[:2*maxValue]
		if i := strings.LastIndexByte(s, ' '); i > 0 {
			s = s[:i]
		}
	}
	return Clip(clean(s, is), maxValue)
}
