// Command workerstandin stands in for `watchmymedia-server.exe worker` in
// the update test on hosted Windows, in CI only, where no server sends
// plays: a worker converting one play, as the worker service runs it. It
// writes the two control files as the program does on Windows
// (control.json, whose token only reads the status and changes settings,
// which the PC's users may read; control-admin.json, for the rest), answers
// both, and once its stdin closes, as the service stops it, takes
// handBack to hand its play back before it exits, saying when it was
// asked and when it finished in handed-back.json. `worker leave` prints
// left, as the program does.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"watchmymedia/windows/internal/files"
	"watchmymedia/windows/internal/worker"
)

const handBack = 3 * time.Second

func main() {
	if len(os.Args) > 2 && os.Args[1] == "worker" && os.Args[2] == "leave" {
		os.Stdout.WriteString("left\n")
		return
	}
	dir := os.Getenv("WATCHMYMEDIA_WORKER_DIR")
	if dir == "" {
		dir, _ = os.Getwd()
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	w := &standin{limited: token(), admin: token(), changed: make(chan struct{})}
	w.status = worker.Status{Rev: "1", State: worker.StateJoined, Plays: 1, MaxPlays: 2, MeasuredPlays: 2, Name: "Stand-in PC",
		Server: worker.Server{ID: "standin-server", Name: "Stand-in server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}}
	address := "http://" + l.Addr().String()
	for name, tok := range map[string]string{worker.ControlFile: w.limited, worker.AdminFile: w.admin} {
		b, _ := json.Marshal(worker.Control{Address: address, Token: tok})
		if err := files.Replace(filepath.Join(dir, name), b); err != nil {
			log.Fatal(err)
		}
	}
	// The PC's users read the status's token, as the program lets them.
	if err := shareWithUsers(filepath.Join(dir, worker.ControlFile)); err != nil {
		log.Fatal(err)
	}
	log.Printf("converting one play, answering on %s", address)
	if os.Getenv("WATCHMYMEDIA_EXIT_ON_STDIN_EOF") == "1" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			asked := time.Now()
			log.Printf("asked to stop: handing the play back")
			time.Sleep(handBack)
			w.set(func(s *worker.Status) { s.Plays = 0 })
			b, _ := json.Marshal(map[string]time.Time{"asked": asked, "handedBack": time.Now()})
			_ = files.Replace(filepath.Join(dir, "handed-back.json"), b)
			log.Printf("handed back")
			os.Exit(0)
		}()
	}
	log.Fatal(http.Serve(l, w))
}

func token() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type standin struct {
	limited, admin string
	mu             sync.Mutex
	status         worker.Status
	changed        chan struct{}
}

func (w *standin) set(f func(*worker.Status)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f(&w.status)
	n, _ := strconv.Atoi(string(w.status.Rev))
	w.status.Rev = worker.Rev(strconv.Itoa(n + 1))
	close(w.changed)
	w.changed = make(chan struct{})
}

func (w *standin) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	admin := tok == w.admin
	if !admin && tok != w.limited {
		http.Error(rw, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/control/status":
		w.mu.Lock()
		s, changed := w.status, w.changed
		w.mu.Unlock()
		if after := r.URL.Query().Get("after"); after != "" && after == string(s.Rev) {
			select {
			case <-changed:
			case <-time.After(25 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
	case r.Method == http.MethodPost && r.URL.Path == "/api/control/settings":
		var in worker.Settings
		if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) != nil {
			http.Error(rw, `{"error":"bad_request"}`, http.StatusBadRequest)
			return
		}
		w.set(func(s *worker.Status) {
			if in.Paused != nil {
				s.Paused = *in.Paused
				s.State = worker.StateJoined
				if s.Paused {
					s.State = worker.StatePaused
				}
			}
		})
	case !admin:
		// What the PC's users' token may not do.
		http.Error(rw, `{"error":"forbidden"}`, http.StatusForbidden)
		return
	default:
		w.set(func(*worker.Status) {})
	}
	w.mu.Lock()
	s := w.status
	w.mu.Unlock()
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(s)
}
