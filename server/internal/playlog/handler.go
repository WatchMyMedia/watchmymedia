package playlog

import (
	"context"
	"log/slog"
	"strings"
)

// Handler passes every record to the handler it wraps, and queues a copy
// of each one at Info or above that names a playback session ("session")
// or a play ("play") for the keeper.
type Handler struct {
	next   slog.Handler
	k      *Keeper
	bound  []slog.Attr
	prefix string
}

// Wrap returns a handler that keeps plays' lines through k.
func Wrap(next slog.Handler, k *Keeper) *Handler { return &Handler{next: next, k: k} }

// Keeper is the keeper the handler queues lines for.
func (h *Handler) Keeper() *Keeper { return h.k }

func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l) || (l >= slog.LevelInfo && h.k.attached.Load())
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	var err error
	if h.next.Enabled(ctx, r.Level) {
		err = h.next.Handle(ctx, r)
	}
	if r.Level >= slog.LevelInfo && h.k.attached.Load() {
		h.take(r)
	}
	return err
}

func (h *Handler) WithAttrs(as []slog.Attr) slog.Handler {
	bound := make([]slog.Attr, len(h.bound), len(h.bound)+len(as))
	copy(bound, h.bound)
	for _, a := range as {
		if h.prefix != "" {
			a.Key = h.prefix + a.Key
		}
		bound = append(bound, a)
	}
	return &Handler{next: h.next.WithAttrs(as), k: h.k, bound: bound, prefix: h.prefix}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &Handler{next: h.next.WithGroup(name), k: h.k, bound: h.bound, prefix: h.prefix + name + "."}
}

// take queues the record when it is about a play.
func (h *Handler) take(r slog.Record) {
	e := entry{at: r.Time, level: r.Level}
	var parts []string
	var stderr string
	var walk func(a slog.Attr, prefix string)
	walk = func(a slog.Attr, prefix string) {
		a.Value = a.Value.Resolve()
		key := prefix + a.Key
		if a.Value.Kind() == slog.KindGroup {
			for _, g := range a.Value.Group() {
				walk(g, key+".")
			}
			return
		}
		switch key {
		case "session":
			e.session = a.Value.String()
			return
		case "play":
			e.play = a.Value.String()
			return
		case "stderr":
			stderr = a.Value.String()
			return
		}
		if dropped(key) {
			return
		}
		parts = append(parts, key+"="+cleanText(a.Value.String()))
	}
	for _, a := range h.bound {
		walk(a, "")
	}
	r.Attrs(func(a slog.Attr) bool {
		walk(a, h.prefix)
		return true
	})
	if e.session == "" && e.play == "" {
		return
	}
	e.area = areaOf(r.Message)
	e.line = cleanText(r.Message)
	if len(parts) > 0 {
		e.line += " " + strings.Join(parts, " ")
	}
	h.k.queue(e)
	if stderr != "" {
		lines := strings.Split(strings.TrimSpace(stderr), "\n")
		if len(lines) > ffmpegLines {
			lines = lines[len(lines)-ffmpegLines:]
		}
		for _, l := range lines {
			if l = strings.TrimSpace(l); l != "" {
				h.k.queue(entry{at: r.Time, level: r.Level, area: AreaFFmpeg, line: cleanText(l), session: e.session, play: e.play})
			}
		}
	}
}
