// Package workers lets other machines on the local network convert this
// server's plays. A worker is the server's own binary run as `watchmymedia
// worker`: it dials the server, joins with the workers key, and waits for
// orders; the server never connects to it and shares no folder with it.
//
// The server's side (Server) keeps the workers that joined, places plays
// that convert their video on them (a playback.Placer, each worker a
// playback.Machine), and over HTTP on its own listener serves a run what
// it reads and takes what it writes. The worker's side (Client) builds
// each run's ffmpeg arguments itself from the run it is sent
// (playback.UnmarshalJob) with its own capabilities and paths, never from
// an argument list, reads the library file through the server, and sends
// back what ffmpeg makes in the order the session reads it.
package workers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Prefix is where the worker routes are on the server's listener:
//
//	POST /api/worker/ask                     a machine with no key asks to join: its name, version, how it was installed and what it runs on; answers a code to show and a secret
//	GET  /api/worker/ask/{id}                held up to pollWait until an admin approves the machine (its key, given once) or turns it away
//	POST /api/worker/join                    the key, name, version and capabilities; answers a token for the connection, and what the server keeps for it
//	POST /api/worker/settings                the worker's name, Take new plays and Plays at once, changed on the machine
//	GET  /api/worker/orders                  held up to pollWait for orders to start or stop runs, or to test again; also how the server knows the worker is there
//	POST /api/worker/drain                   the worker is stopping: it takes no new runs and finishes those it has
//	POST /api/worker/leave                   the worker stopped
//	POST /api/worker/remove                  the worker leaves the server for good: it is removed, and its own key revoked
//	POST /api/worker/capabilities            what it converts with, tested again
//	GET  /api/worker/jobs/{id}/source        the run's library file, with Range
//	POST /api/worker/jobs/{id}/direct        its proof that it has the run's library file itself, or why it reads it through the server
//	GET  /api/worker/jobs/{id}/sidecar       the subtitle file it burns in
//	GET  /api/worker/jobs/{id}/subtitles     the text track it burns in from the library file, extracted alone
//	PUT  /api/worker/jobs/{id}/files/{name}  one of the run's files, whole
//	POST /api/worker/jobs/{id}/progress      ffmpeg's -progress lines
//	POST /api/worker/jobs/{id}/log           a line of the run's log on the worker, or the end of its ffmpeg's stderr so far
//	POST /api/worker/jobs/{id}/done          how the run ended, and the end of ffmpeg's stderr
//
// The connection's token authorizes orders, settings, drain, leave, remove
// and capabilities, each run's own token its job routes, which end with the
// run, and a request's secret its answer. Every reply to a request for
// orders carries what the server keeps for the worker (its settings), so
// a change on the server's page reaches the machine within one request.
const Prefix = "/api/worker"

const (
	// pollWait is how long the server holds a request for orders when it
	// has none to give.
	pollWait = 25 * time.Second
	// lostAfter is how long a worker may go without a request for orders
	// before the server takes it as gone, with its runs; hungUpAfter, when
	// it hung up on the last one.
	lostAfter   = 15 * time.Second
	hungUpAfter = 2 * time.Second
	// stopWait is how long a stopped run's Wait waits for the worker to
	// say its ffmpeg has stopped.
	stopWait = 5 * time.Second
	// seenEvery is how often a joined worker's record notes it was seen.
	seenEvery = 5 * time.Minute
	// goneFor is how long a worker not seen stays on the list.
	goneFor = 7 * 24 * time.Hour
)

// The most a request's body may be: a join's (capabilities with their
// diagnostics), a progress report or a done report's, and each of a run's
// files.
const (
	maxJoin     = 1 << 20
	maxReport   = 64 << 10
	maxInit     = 16 << 20
	maxPlaylist = 16 << 20
	maxPiece    = 1 << 30
	maxSidecar  = 16 << 20
	maxTrack    = 64 << 20
)

type joinRequest struct {
	// Hello is the server's nonce from the hello this join completes
	// (hello.go), and Proof the worker's proof over it: the signature of
	// its own key pair, or of the one its shared key stands for. BindProof
	// is sent when the hello asked for it (helloReply.Bind): the proof
	// that binds a shared key made before to that key pair.
	Hello     string `json:"hello,omitempty"`
	Proof     string `json:"proof,omitempty"`
	BindProof string `json:"bindProof,omitempty"`
	// Key is a shared key itself, as workers sent it before joins were
	// proved both ways; taken only from a worker of another version, which
	// is listed and takes no plays.
	Key string `json:"key,omitempty"`
	// MachineID is the machine's own ID, as it asks with; a machine with
	// its own key is known by the key's.
	MachineID string `json:"machineId,omitempty"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	// Capabilities are playback.MarshalCapabilities'.
	Capabilities json.RawMessage `json:"capabilities"`
	// Max is how many plays the worker converts at once; 0 takes what its
	// measured speed gives.
	Max int `json:"max,omitempty"`
	// Install and System are how it was installed and what it runs on.
	Install string  `json:"install,omitempty"`
	System  *System `json:"system,omitempty"`
}

type joinReply struct {
	Token string `json:"token"`
	// Settings are what the server keeps for the worker, its name
	// included: a machine's own key joins as the worker it belongs to.
	Settings *Settings `json:"settings,omitempty"`
	// Version is the server's, which the worker updates itself to when it
	// differs from its own.
	Version string `json:"version,omitempty"`
	// Server, State and AllowSoftware are how the server sees the worker,
	// as every orders reply says too: the server's ID, name and version,
	// the worker's state (State), and whether it may convert on its
	// processor.
	Server        serverInfo `json:"server"`
	State         State      `json:"state,omitempty"`
	AllowSoftware bool       `json:"allowSoftware,omitempty"`
}

// Settings are what the server keeps for a worker that the machine shows
// and changes too.
type Settings struct {
	// Paused is Take new plays off.
	Paused bool `json:"paused"`
	// MaxPlays is the server's limit of plays at once, 0 automatic.
	MaxPlays int    `json:"maxPlays"`
	Name     string `json:"name"`
}

// orders are what a request for orders answers: runs to start, and the IDs
// of runs to stop.
type orders struct {
	Start []startOrder `json:"start,omitempty"`
	Stop  []string     `json:"stop,omitempty"`
	// Test asks the worker to test what it converts with again, and send
	// the server what it finds (POST capabilities).
	Test bool `json:"test,omitempty"`
	// Settings are what the server keeps for the worker, on every reply,
	// and Server, State and AllowSoftware as joinReply's.
	Settings      *Settings   `json:"settings,omitempty"`
	Server        *serverInfo `json:"server,omitempty"`
	State         State       `json:"state,omitempty"`
	AllowSoftware bool        `json:"allowSoftware,omitempty"`
	// changed is set while an admin's change to its settings waits to be
	// sent: a request for orders is answered at once.
	changed bool
}

func (o orders) empty() bool { return len(o.Start) == 0 && len(o.Stop) == 0 && !o.Test && !o.changed }

// jobIDLength is the length of a run's ID, in hex digits.
const jobIDLength = 16

type startOrder struct {
	Job   string `json:"job"`
	Token string `json:"token"`
	// Run is playback.MarshalJob's.
	Run json.RawMessage `json:"run"`
	// Direct offers the run's library file to read where the worker has
	// it, nil when it reads the file through the server.
	Direct *directOrder `json:"direct,omitempty"`
}

// logReport is a line of a run's log on the worker (Msg), which the server
// logs with the play's lines, or the end of its ffmpeg's stderr so far
// (Tail), which the server gives as the run's Tail while it runs.
type logReport struct {
	Level slog.Level `json:"level,omitempty"`
	Msg   string     `json:"msg,omitempty"`
	Err   string     `json:"err,omitempty"`
	Tail  string     `json:"tail,omitempty"`
}

// maxLogLines is how many lines of a run's log on a worker the server
// logs; maxLogLine how much of each, and tailEvery how often the worker
// sends its ffmpeg's stderr when it has written more.
const (
	maxLogLines = 20
	maxLogLine  = 1 << 10
	tailEvery   = 2 * time.Second
)

type doneReport struct {
	// Error is how the run failed, "" when ffmpeg made all of its part.
	Error string `json:"error,omitempty"`
	Tail  string `json:"tail,omitempty"`
}

// bearer is the token a request carries.
func bearer(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return token
}

// readJSON reads a request's body of at most limit bytes into v, and
// answers 400 when it can't.
func readJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		http.Error(w, "the body is not what this route takes", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

// ErrRefused is a server that will not take this worker: its key is wrong
// or revoked, or the worker is not on the server's network. Asking again,
// or starting the worker again, changes nothing until its configuration
// does.
var ErrRefused = errors.New("the server refused the worker")

// errForgotten is a server that no longer knows the connection or the
// run: it restarted, took the worker as gone, or ended the run.
var errForgotten = errors.New("the server no longer knows this")

// replyError is what a reply that is not the one asked for says.
func replyError(res *http.Response) error {
	msg := replyText(res)
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusNotFound, http.StatusGone:
		return fmt.Errorf("%w (%s)", errForgotten, msg)
	case http.StatusForbidden:
		return fmt.Errorf("%w (%s)", ErrRefused, msg)
	}
	return errors.New(msg)
}

// replyText is a reply's status and the start of its body.
func replyText(res *http.Response) string {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	if msg := strings.TrimSpace(string(b)); msg != "" {
		return res.Status + ": " + msg
	}
	return res.Status
}
