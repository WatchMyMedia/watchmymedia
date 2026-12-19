package service

import (
	"encoding/json"
	"errors"
	"io"

	"watchmymedia/windows/internal/worker"
)

// A Message passes between the tray and an elevated step it started, over
// a pipe the tray made for that step alone (Listen and Dial on Windows),
// never through a file at a path the tray chose: the tray's request first,
// then the step's progress as it goes and anything it hands back, which
// the tray answers once it has kept it.
type Message struct {
	Prep     *Prep       `json:"prep,omitempty"`
	Worker   *WorkerPrep `json:"worker,omitempty"`
	Progress *Progress   `json:"progress,omitempty"`
	Kept     bool        `json:"kept,omitempty"`
	// Grant: the approval the page handed back, for worker-control -do
	// redeem, which never takes it on its command line.
	Grant *worker.Grant `json:"grant,omitempty"`
}

// maxLink caps what one end reads from the other.
const maxLink = 4 << 20

// A Link is one end of that pipe.
type Link struct {
	enc *json.Encoder
	dec *json.Decoder
	c   io.Closer
}

// NewLink reads and writes Messages, one JSON value each, on rw.
func NewLink(rw io.ReadWriteCloser) *Link {
	return &Link{enc: json.NewEncoder(rw), dec: json.NewDecoder(io.LimitReader(rw, maxLink)), c: rw}
}

// Send sends m; a step with no link has no one to tell.
func (l *Link) Send(m Message) error {
	if l == nil {
		return nil
	}
	return l.enc.Encode(m)
}

// Receive waits for the next Message, or io.EOF when the other end is
// gone.
func (l *Link) Receive() (Message, error) {
	var m Message
	if l == nil {
		return m, errors.New("no one asked for this step")
	}
	err := l.dec.Decode(&m)
	return m, err
}

// Close closes this end.
func (l *Link) Close() error {
	if l == nil {
		return nil
	}
	return l.c.Close()
}

// tell tells the tray how a step goes.
func tell(l *Link, p Progress) { _ = l.Send(Message{Progress: &p}) }
