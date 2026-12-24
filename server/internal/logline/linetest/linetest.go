// Package linetest catches what the code under test logs, as the lines the
// server keeps of it.
package linetest

import (
	"fmt"
	"io"
	"log/slog"
	"sync"

	"watchmymedia/server/internal/logline"
)

// Lines are the lines caught so far, Debug ones too.
type Lines struct {
	mu    sync.Mutex
	lines []*logline.Line
}

// New returns a logger that only fills lines.
func New() (*slog.Logger, *Lines) {
	l := &Lines{}
	return slog.New(logline.Wrap(slog.DiscardHandler, l)), l
}

func (l *Lines) Wants(slog.Level, logline.Scope) bool { return true }

func (l *Lines) Take(line *logline.Line) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
}

// Of are the lines with the message msg.
func (l *Lines) Of(msg string) []*logline.Line {
	l.mu.Lock()
	defer l.mu.Unlock()
	var of []*logline.Line
	for _, line := range l.lines {
		if line.Msg == msg {
			of = append(of, line)
		}
	}
	return of
}

// Texts are every line's text.
func (l *Lines) Texts() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var texts []string
	for _, line := range l.lines {
		texts = append(texts, line.Text)
	}
	return texts
}

// Both returns a logger that writes to w the whole log, Debug lines too,
// and after each record the lines the server would keep of it: for a test
// of what neither may hold.
func Both(w io.Writer) *slog.Logger {
	b := &both{w: w}
	return slog.New(logline.Wrap(slog.NewTextHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug}), b))
}

type both struct {
	mu sync.Mutex
	w  io.Writer
}

func (b *both) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.w.Write(p)
}

func (b *both) Wants(slog.Level, logline.Scope) bool { return true }

func (b *both) Take(l *logline.Line) {
	_, _ = fmt.Fprintf(b, "kept: %s %s %s %s %s\n", l.Text, l.Channel, l.Recording, l.Machine, l.Data)
}
