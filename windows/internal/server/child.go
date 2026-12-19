package server

import (
	"io"
	"os"
	"strings"
	"time"
)

// Child is a program the tray runs the way it runs the server: in a job of
// its own on Windows, started suspended so nothing it starts escapes the
// job, and stopped by closing its standard input. The worker uses it.
type Child struct{ p *process }

// Start starts exe with args and env in dir, its output going to log.
func Start(exe string, args, env []string, dir string, log io.Writer) (*Child, error) {
	p, err := startProcess(exe, args, env, dir, log)
	if err != nil {
		return nil, err
	}
	return &Child{p}, nil
}

// Done receives the child's exit once. After reading it, call only Close.
func (c *Child) Done() <-chan error { return c.p.done }

// Stop closes the child's standard input and waits for it to exit, ending
// its job after timeout.
func (c *Child) Stop(timeout time.Duration) { c.p.stop(timeout) }

// Send writes b to the child's standard input, which stays open: what it
// shouldn't find in its environment, where other programs of the same
// account can read it.
func (c *Child) Send(b []byte) error { return c.p.send(b) }

// Close releases the child's job, ending whatever is still in it.
func (c *Child) Close() { c.p.close() }

// OpenLog opens a log the child writes to, rotated at limit bytes.
func OpenLog(path string, limit int64) (io.WriteCloser, error) { return newLog(path, limit) }

// Env is base (the tray's own environment when nil) with set's variables
// in place of any of the same name, whatever their case. An empty value
// takes the variable away.
func Env(base []string, set map[string]string) []string {
	if base == nil {
		base = os.Environ()
	}
	upper := make(map[string]bool, len(set))
	for k := range set {
		upper[strings.ToUpper(k)] = true
	}
	var out []string
	for _, v := range base {
		k, _, _ := strings.Cut(v, "=")
		if !upper[strings.ToUpper(k)] {
			out = append(out, v)
		}
	}
	for k, v := range set {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}
