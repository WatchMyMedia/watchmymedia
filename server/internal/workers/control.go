package workers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The worker's control address: a loopback HTTP address the Mac and
// Windows apps that start a worker read its status on and change it
// through. The worker writes where it is, and the token it takes, to
// control.json in its folder, readable only by its own user:
//
//	GET  /api/control/status?after=<rev>  the status, held up to pollWait until its rev is past after
//	POST /api/control/settings            {paused?, maxPlays?, name?}: change what the server keeps for it; answers the status
//	POST /api/control/ask-again           forget the key or the request it has, and ask to join again; answers the status
//	POST /api/control/server              {id?, address?}: follow another server, asking to join it; answers the status
//	POST /api/control/leave               leave the server for good (it removes the worker), and look for one again; answers the status
//	POST /api/control/update              {version, state?, error?, retryAt?}: how installing an update goes, from what installs it; answers the status
//	POST /api/control/redeem              {request, grant}: approve its waiting request with a grant an admin's page handed the app; answers the status
//	POST /api/control/retest              test what it converts with again; answers the status
//
// While it waits for an admin the status carries its request's code (what
// the admin types), when the request runs out, and its ID (request): the
// ID the server's admins see the request by, which an approval link names
// and redeem takes. All three are left out in every other state.
//
// Every request carries Authorization: Bearer <token>. A change that is
// refused answers {error, message}: 409 name_taken for a name another
// worker on the server has, 422 invalid for a value it doesn't take.
const ControlPrefix = "/api/control"

// ControlFile is the name of the file in the worker's folder that says
// where its control address is. On Windows its token reads the status and
// changes the settings and retests, and every user of the PC may read it;
// ControlAdminFile, which only Administrators read, has the token for
// everything. Elsewhere ControlFile alone has that token.
const (
	ControlFile      = "control.json"
	ControlAdminFile = "control-admin.json"
)

// ControlInfo is control.json.
type ControlInfo struct {
	// Address is the control address's base URL, such as
	// http://127.0.0.1:52817.
	Address string `json:"address"`
	Token   string `json:"token"`
}

// WorkerState is what a worker program is doing, as the app that started
// it shows it.
type WorkerState string

const (
	// Finding looks for the server on the local network.
	Finding WorkerState = "finding"
	// Asking asks the server to let it join.
	Asking WorkerState = "asking"
	// Waiting waits for an admin to approve it: the status has the code
	// to compare and when the request expires.
	Waiting WorkerState = "waiting"
	// TurnedAway was turned away by an admin; it may ask again.
	TurnedAway WorkerState = "turned_away"
	// Testing tests what it converts with, after it was approved or as the
	// server asked.
	Testing WorkerState = "testing"
	// Joined converts plays for the server.
	Joined WorkerState = "joined"
	// Paused is joined and takes no new plays.
	Paused WorkerState = "paused"
	// NeedsUpdate is joined on another version than the server's, and
	// takes no plays: the status's update says the server's.
	NeedsUpdate WorkerState = "needs_update"
	// Unreachable can't reach the server it joined.
	Unreachable WorkerState = "unreachable"
	// Removed was removed by an admin: its key no longer joins, and it
	// asks again only when told to (ask-again).
	Removed WorkerState = "removed"
	// Stopping finishes the plays it has, and stops.
	Stopping WorkerState = "stopping"
)

// WorkerStates are the states, in the order the apps document them.
var WorkerStates = []WorkerState{Finding, Asking, Waiting, TurnedAway, Testing, Joined, Paused, NeedsUpdate, Unreachable, Removed, Stopping}

// SetupError is why a worker can't go on joining, for the app to word with
// its fix.
type SetupError string

const (
	// ErrNotLocal: the server takes workers from its local network only,
	// and this machine is not on it.
	ErrNotLocal SetupError = "not_local"
	// ErrNoAnswer: no server was found, or the one chosen doesn't answer.
	ErrNoAnswer SetupError = "no_answer"
	// ErrBusy: five machines are already asking; it asks again when one
	// is answered.
	ErrBusy SetupError = "busy"
	// ErrVersion: the server runs another version (Server.Version).
	ErrVersion SetupError = "version"
	// ErrNoGPU: its tests found no GPU it can use, so it converts on its
	// processor.
	ErrNoGPU SetupError = "no_gpu"
	// ErrExpired: nobody approved it within ten minutes; ask-again asks
	// with a new code.
	ErrExpired SetupError = "expired"
	// ErrChanged (with Removed): the server no longer knows this machine,
	// which joined it before (reinstalled, or its database restored from
	// before the approval), or answers with another key than the one the
	// machine pinned. Ask-again asks afresh.
	ErrChanged SetupError = "server_changed"
	// ErrDuplicate: another copy of this machine's key (a Keychain moved to
	// a new Mac, a PC run as an app and as a service at once) is joined from
	// another address; the server refuses this one until that one goes.
	ErrDuplicate SetupError = "duplicate"
	// ErrProxied: the address chosen reaches the server through a proxy on
	// its own machine, which hides where the worker is; choose the server's
	// own address on the local network.
	ErrProxied SetupError = "proxied"
	// ErrLeftOffline: leave forgot the key here, but the server couldn't
	// be told; remove the machine on the server's Transcoding page.
	ErrLeftOffline SetupError = "left_offline"
)

// SetupErrors are the setup faults, in the order the apps document them.
var SetupErrors = []SetupError{ErrNotLocal, ErrNoAnswer, ErrBusy, ErrVersion, ErrNoGPU, ErrExpired, ErrChanged, ErrDuplicate, ErrProxied, ErrLeftOffline}

// ControlStatus is the worker's status, as GET /api/control/status gives
// it. testdata/control-status.json holds one with every field, which the
// apps' tests decode too.
type ControlStatus struct {
	// Rev goes up with every change; a request with after=Rev is held
	// until the next.
	Rev   uint64      `json:"rev"`
	State WorkerState `json:"state"`
	// Server is the server it joins or asks, once one is known, and
	// Servers those announced on the local network, for an app to choose
	// from.
	Server  *ServerRef  `json:"server,omitempty"`
	Servers []ServerRef `json:"servers,omitempty"`
	// Code, Request and ExpiresAt are its request's while it waits for an
	// admin, and left out otherwise: the code the admin types, the
	// request's ID (16 lowercase hex digits, as the server's admins list
	// it, an approval link names it and redeem takes it) and when it runs
	// out, by this machine's clock.
	Code      string     `json:"code,omitempty"`
	Request   string     `json:"request,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Plays is how many plays it converts now. MaxPlays is the server's
	// limit for it, 0 for automatic: MeasuredPlays, its own setting
	// (WATCHMYMEDIA_WORKER_MAX), else what its speed test gives.
	Plays         int  `json:"plays"`
	MaxPlays      int  `json:"maxPlays"`
	MeasuredPlays int  `json:"measuredPlays"`
	Paused        bool `json:"paused"`
	// Name is what the server calls it.
	Name string `json:"name"`
	// Encoder is the H.264 encoder it converts with, such as
	// h264_videotoolbox, and GPU what it converts on, absent for its
	// processor.
	Encoder string `json:"encoder,omitempty"`
	GPU     string `json:"gpu,omitempty"`
	// Error is why it can't go on joining, absent when it can.
	Error SetupError `json:"error,omitempty"`
	// Update is the version the worker updates to, older or newer than its
	// own: its server's, as a verified hello from the server it pinned
	// signed it, or in setup, with no key yet, as the server the person
	// chose on the control address answered. Never a version before
	// UpdateFloor, and never one an announcement alone or an unsigned
	// answer said once there is a key. The app installs it; the program
	// also writes it to update.json in its folder unless AutoUpdate is
	// off.
	Update *Update `json:"update,omitempty"`
	// RetryAt is when it asks again, turned away (when it may, once told
	// to ask again) or with too many wrong keys from its address (by
	// itself).
	RetryAt *time.Time `json:"retryAt,omitempty"`
	// DuplicateFrom is, with the duplicate error, the address the server
	// sees the other copy of this machine's key joined from.
	DuplicateFrom string `json:"duplicateFrom,omitempty"`
	// KeepAwake is true when the machine is kept from sleeping while idle
	// on power, absent when not. The setting is kept by every install; the
	// program acts on it only where it keeps the machine awake itself (a
	// Mac's launch daemon), and the app or service host elsewhere.
	KeepAwake *bool `json:"keepAwake,omitempty"`
	// AutoUpdate is false when the worker writes no update.json, so
	// nothing installs a version by itself, absent when it does (on, as it
	// starts). Update still names the version the server needs, for an app
	// to offer by hand.
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
}

// ServerRef is the server a worker joins.
type ServerRef struct {
	// ID is the server's ID (GET /api/server, and its announcement's TXT
	// id), which the worker follows it by; absent for a server named by
	// its address that hasn't said.
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
	Version string `json:"version,omitempty"`
}

// Update is the version the worker's server runs, when it isn't the
// worker's, and how installing it goes, where the program hears from what
// installs it (the Mac's launch daemon).
type Update struct {
	Version string `json:"version"`
	// State is where installing it is, absent before anything has started
	// or where nothing reports it (UpdateReport).
	State UpdateState `json:"state,omitempty"`
	// Error is why the last try failed, with State failed: a short code an
	// app words. The Mac's updater says not_out (no such version in the
	// feed), download, signature (the feed's), not_signed (the app inside),
	// not_writable, plays (they didn't end in time), system (macOS too
	// old), no_installer (a build that can't install updates), limit (as
	// many installs as an hour or a day allows were made, and the next
	// waits for RetryAt), wrong_version (the app it installed starts as
	// another version, tried again at RetryAt) or failed.
	Error string `json:"error,omitempty"`
	// Detail says more of Error, a short code in the same form, absent for
	// nothing more. The Mac's updater says too_old with not_out: the
	// version is older than every release of its channel the feed keeps,
	// so it never comes; not_out alone is a version not out for the Mac
	// yet. With not_signed it says helper (the Mac app refused the worker
	// program of the app put in place, and the old app was put back) and
	// put_back: the app put in place failed its check and the old one
	// can't be put back yet, so the worker neither joins nor converts and
	// tries again at RetryAt, which it does whatever version it updates to.
	Detail string `json:"detail,omitempty"`
	// RetryAt is when it is tried again, with State failed.
	RetryAt *time.Time `json:"retryAt,omitempty"`
}

// UpdateReport is what POST /api/control/update takes from what installs
// an update, for the status's update: how installing Version goes. An
// empty State clears it.
type UpdateReport struct {
	Version string      `json:"version"`
	State   UpdateState `json:"state,omitempty"`
	Error   string      `json:"error,omitempty"`
	Detail  string      `json:"detail,omitempty"`
	RetryAt *time.Time  `json:"retryAt,omitempty"`
}

// UpdateState is where installing an update is.
type UpdateState string

// The states an update goes through.
const (
	// UpdateWaiting: downloaded and checked, and waiting for the plays the
	// worker converts to end or move elsewhere.
	UpdateWaiting UpdateState = "waiting_for_plays"
	// UpdateDownloading: being downloaded and checked.
	UpdateDownloading UpdateState = "downloading"
	// UpdateInstalling: being installed; the worker stops for it.
	UpdateInstalling UpdateState = "installing"
	// UpdateFailed: the last try failed (Update.Error), and it is tried
	// again later.
	UpdateFailed UpdateState = "failed"
)

// UpdateStates is every state, in the order an update goes through them.
var UpdateStates = []UpdateState{UpdateDownloading, UpdateWaiting, UpdateInstalling, UpdateFailed}

// SettingsChange is what POST /api/control/settings and POST
// /api/worker/settings take: what changes, the rest left as it is.
type SettingsChange struct {
	Paused   *bool   `json:"paused,omitempty"`
	MaxPlays *int    `json:"maxPlays,omitempty"`
	Name     *string `json:"name,omitempty"`
	// KeepAwake and AutoUpdate are the machine's own
	// (ControlStatus.KeepAwake, AutoUpdate), taken on the control address
	// only.
	KeepAwake  *bool `json:"keepAwake,omitempty"`
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
}

// AskAgainRequest is what POST /api/control/ask-again may take.
type AskAgainRequest struct {
	// NewMachine asks as a machine new to the server: a new key and
	// machine ID.
	NewMachine bool `json:"newMachine,omitempty"`
}

// RedeemRequest is what POST /api/control/redeem takes: the grant a page
// on this machine was given to approve request, the one the machine waits
// for an answer to (watchmymedia-worker://approved?request=<id>&grant=<grant>).
type RedeemRequest struct {
	Request string `json:"request"`
	Grant   string `json:"grant"`
}

// ServerChoice is what POST /api/control/server takes: the server to
// follow, by its ID as announced on the network, or by its address.
type ServerChoice struct {
	ID      string `json:"id,omitempty"`
	Address string `json:"address,omitempty"`
}

// controlBody is the most a request to the control address may send.
const controlBody = 4 << 10

// The control address takes controlConns connections at once (the app's
// held status and its calls, an updater's), and more wait to be taken;
// those that haven't shown the full token hold controlShared of them
// (controlListener). A
// request is read within controlReadFor, which net/http also holds its
// handler to, so it outlasts the longest: a status held for pollWait, a
// leave told to the server within 15 s; redeeming and settings, which
// ask the server, end with it. A connection idle for controlIdleFor is
// closed.
const (
	controlConns   = 32
	controlReadFor = time.Minute
	controlIdleFor = 30 * time.Second
)

// controlServer is the control address's server for handler.
func controlServer(ctx context.Context, handler http.Handler) *http.Server {
	return &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: controlReadFor, IdleTimeout: controlIdleFor,
		Handler: handler, BaseContext: func(net.Listener) context.Context { return ctx }, ConnContext: withControlConn}
}

// serveControl serves srv on ln, controlConns connections at once.
func serveControl(srv *http.Server, ln net.Listener) error {
	return srv.Serve(newControlListener(ln))
}

// ServeControl answers the control address for c on a free loopback port
// until ctx ends or stop is called, and writes where it is to ControlFile
// in dir, which stop deletes.
func ServeControl(ctx context.Context, c *Client, dir string, log *slog.Logger) (stop func(), err error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("worker's control address: %w", err)
	}
	address := "http://" + ln.Addr().String()
	token, user := newToken(), ""
	files := []string{filepath.Join(dir, ControlFile)}
	write := func(file, token string, readers bool) error {
		b, _ := json.Marshal(ControlInfo{Address: address, Token: token})
		return writeFile(file, string(b), readers)
	}
	if twoControlFiles {
		user = newToken()
		files = append(files, filepath.Join(dir, ControlAdminFile))
		err = errors.Join(write(files[1], token, false), write(files[0], user, true))
	} else {
		err = write(files[0], token, false)
	}
	if err != nil {
		_ = ln.Close()
		for _, f := range files {
			_ = os.Remove(f)
		}
		return nil, fmt.Errorf("worker's control address: %w", err)
	}
	srv := controlServer(ctx, controlHandler(c, token, user))
	var once sync.Once
	stop = func() {
		once.Do(func() {
			_ = srv.Close()
			for _, f := range files {
				_ = os.Remove(f)
			}
		})
	}
	go func() {
		<-ctx.Done()
		stop()
	}()
	go func() {
		if err := serveControl(srv, ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Warn("worker's control address stopped", "err", err)
		}
	}()
	return stop, nil
}

// controlHandler answers the control address's routes for c, to requests
// that carry token, and those that read the status, change settings and
// retest to requests that carry user, when it isn't "".
func controlHandler(c *Client, token, user string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+ControlPrefix+"/status", func(w http.ResponseWriter, r *http.Request) {
		after, err := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		if err != nil {
			writeStatus(w, c.Status())
			return
		}
		writeStatus(w, c.StatusAfter(r.Context(), after, pollWait))
	})
	mux.HandleFunc("POST "+ControlPrefix+"/settings", func(w http.ResponseWriter, r *http.Request) {
		var ch SettingsChange
		if !readControl(w, r, &ch) {
			return
		}
		st, err := c.ChangeSettings(r.Context(), ch)
		switch {
		case errors.Is(err, ErrNameTaken):
			refuseControl(w, http.StatusConflict, "name_taken", err)
		case errors.Is(err, ErrSetting):
			refuseControl(w, http.StatusUnprocessableEntity, "invalid", err)
		default:
			// Not sent (the server didn't answer): sent when it next joins.
			writeStatus(w, st)
		}
	})
	mux.HandleFunc("POST "+ControlPrefix+"/ask-again", func(w http.ResponseWriter, r *http.Request) {
		var a AskAgainRequest
		if r.ContentLength != 0 && !readControl(w, r, &a) {
			return
		}
		writeStatus(w, c.AskAgain(a.NewMachine))
	})
	mux.HandleFunc("POST "+ControlPrefix+"/server", func(w http.ResponseWriter, r *http.Request) {
		var choice ServerChoice
		if !readControl(w, r, &choice) {
			return
		}
		st, err := c.Follow(choice)
		if err != nil {
			refuseControl(w, http.StatusUnprocessableEntity, "invalid", err)
			return
		}
		writeStatus(w, st)
	})
	mux.HandleFunc("POST "+ControlPrefix+"/leave", func(w http.ResponseWriter, r *http.Request) {
		writeStatus(w, c.Leave(r.Context()))
	})
	mux.HandleFunc("POST "+ControlPrefix+"/update", func(w http.ResponseWriter, r *http.Request) {
		var u UpdateReport
		if !readControl(w, r, &u) {
			return
		}
		if err := c.SetUpdateState(u.Version, u.State, u.Error, u.Detail, u.RetryAt); err != nil {
			refuseControl(w, http.StatusUnprocessableEntity, "invalid", err)
			return
		}
		writeStatus(w, c.Status())
	})
	mux.HandleFunc("POST "+ControlPrefix+"/redeem", func(w http.ResponseWriter, r *http.Request) {
		var g RedeemRequest
		if !readControl(w, r, &g) {
			return
		}
		switch err := c.Redeem(r.Context(), g.Request, g.Grant); {
		case errors.Is(err, ErrNotMine):
			refuseControl(w, http.StatusConflict, "not_mine", err)
		case errors.Is(err, ErrGrantRefused):
			refuseControl(w, http.StatusForbidden, "grant_refused", err)
		case err != nil:
			refuseControl(w, http.StatusBadGateway, "unreachable", err)
		default:
			writeStatus(w, c.Status())
		}
	})
	mux.HandleFunc("POST "+ControlPrefix+"/retest", func(w http.ResponseWriter, r *http.Request) {
		writeStatus(w, c.Retest())
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch given := bearer(r); {
		case sameKey(given, token):
			showedToken(r.Context())
		case user != "" && sameKey(given, user):
			if !userMay(r) {
				// What showed no token it may use keeps no connection open.
				w.Header().Set("Connection", "close")
				refuseControl(w, http.StatusForbidden, "forbidden", errors.New("the token in control-admin.json, which Administrators read"))
				return
			}
			showedUsersToken(r.Context())
		default:
			// What showed no token keeps no connection open.
			w.Header().Set("Connection", "close")
			w.Header().Set("WWW-Authenticate", "Bearer")
			refuseControl(w, http.StatusUnauthorized, "unauthorized", errors.New("the token in control.json"))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// userMay reports whether r is one that every user of the PC may make of a
// worker run as a service: read its status, change its settings, retest.
// Asking again, choosing a server and leaving are an administrator's.
func userMay(r *http.Request) bool {
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, ControlPrefix) {
	case "GET /status", "POST /settings", "POST /retest":
		return true
	}
	return false
}

// readControl reads a request's JSON body into v, or refuses it.
func readControl(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, controlBody)).Decode(v); err != nil {
		refuseControl(w, http.StatusBadRequest, "invalid", fmt.Errorf("the request's body: %w", err))
		return false
	}
	return true
}

func writeStatus(w http.ResponseWriter, st ControlStatus) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

// controlRefusal is a refused request to the control address.
type controlRefusal struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func refuseControl(w http.ResponseWriter, status int, code string, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(controlRefusal{Error: code, Message: err.Error()})
}
