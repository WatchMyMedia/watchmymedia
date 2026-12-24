package workers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/settings"
	"watchmymedia/server/internal/updates"
	"watchmymedia/server/internal/workers/floor"
)

// How a worker program was installed, which it says when it asks to join
// and when it joins (WATCHMYMEDIA_WORKER_INSTALL, else the server's own
// WATCHMYMEDIA_INSTALL), so the server words updating and stopping it by
// it.
const (
	InstallMacApp         = updates.InstallMacApp
	InstallWindowsApp     = updates.InstallWindowsApp
	InstallWindowsService = "windows-service"
	InstallDeb            = updates.InstallDeb
	InstallRPM            = updates.InstallRpm
	InstallDocker         = updates.InstallDocker
	// InstallArchive is the program run from the server's archive, and
	// what any other kind is taken as.
	InstallArchive = "archive"
)

// Installs are the kinds a worker says it was installed as.
var Installs = []string{InstallMacApp, InstallWindowsApp, InstallWindowsService, InstallDeb, InstallRPM, InstallDocker, InstallArchive}

// System is what a worker's machine runs on.
type System struct {
	// OS and Arch are Go's names: darwin, windows or linux; amd64 or arm64.
	OS   string `json:"os"`
	Arch string `json:"arch"`
	// Model is the machine's model where it says, such as Mac16,10.
	Model string `json:"model,omitempty"`
	// GPU is what it converts on, such as Apple M4 or NVIDIA; absent for
	// its processor.
	GPU string `json:"gpu,omitempty"`
}

// RequestInfo is a machine asking to join, as an admin sees it.
type RequestInfo struct {
	ID string
	// Code is the four characters the machine shows, which the admin types
	// to approve it.
	Code string
	// MachineID is the machine's own random ID, made once and kept in its
	// folder, "" from a machine that didn't say.
	MachineID string
	Name      string
	Install   string
	System    System
	// Address is where it asked from.
	Address            string
	AskedAt, ExpiresAt time.Time
}

// ChangedEvent is the event the server publishes when the machines asking
// to join change, or a worker joins or leaves: admins' pages read the
// workers again.
const ChangedEvent = "workers.changed"

// Changed is ChangedEvent's payload.
type Changed struct {
	// Requests is how many machines are asking to join now.
	Requests int `json:"requests"`
}

// Asking to join: a machine with no key asks from the local network, shows
// the code it is given, and holds a request for its answer until an admin
// approves it on the server (making it a key of its own) or turns it away.
// The requests are kept in memory only.
const (
	askPath = Prefix + "/ask"
	// askFor is how long a request waits for an answer; maxAsks how many
	// wait at once; askAgainAfter how long a machine turned away, and the
	// address it asked from, wait before asking again.
	askFor        = 10 * time.Minute
	maxAsks       = 5
	askAgainAfter = 24 * time.Hour
	// asksPerAddress asks from one address group are taken in askWindow;
	// more are refused as busy until it has passed.
	asksPerAddress = 5
	askWindow      = time.Minute
	// CodeAlphabet is what a code is made of: no 0 and O, no 1 and I.
	CodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	codeLength   = 4
	// maxCooling is how many machines and addresses turned away are
	// remembered.
	maxCooling = 256
	// maxSystemField is the most characters kept of each part of what a
	// machine says it runs on.
	maxSystemField = 64
)

// askRequest is POST /api/worker/ask's body.
type askRequest struct {
	// MachineID is the machine's own random ID, kept in its folder: a new
	// ask from the same machine replaces the one it made before.
	MachineID string `json:"machineId,omitempty"`
	// PublicKey is the public half of the key pair the machine made to
	// join with (proof.go), which approving keeps.
	PublicKey string `json:"publicKey"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Install   string `json:"install"`
	System    System `json:"system"`
	// Hello is the server's nonce from the hello the machine said with
	// its key just before, which the server answered as unknown: the ask
	// is taken once, from where that hello came from, within helloFor.
	Hello string `json:"hello"`
	// Proof is the Ed25519 signature of askMessage by the key PublicKey
	// names: only the machine that holds the key asks with it, so no one
	// else takes the place of its request, and only over a hello it has
	// just said, so no one who saw an ask sends it again.
	Proof string `json:"proof"`
}

// askMessage is what a machine signs to ask with its key: the hello it
// names (its own nonce and the server's) and what it says of itself,
// under a label of its own.
func askMessage(req askRequest, nonceW, nonceS []byte) []byte {
	return transcript(sideAsk, nonceW, nonceS, nil, nil, req.PublicKey, req.MachineID, req.Name, req.Version, req.Install,
		req.System.OS, req.System.Arch, req.System.Model, req.System.GPU)
}

// sign names the hello of nonces nonceW and nonceS in the ask, and signs
// it over them with key, the key it names.
func (req *askRequest) sign(key ed25519.PrivateKey, nonceW, nonceS []byte) {
	req.Hello = encodeBytes(nonceS)
	req.Proof = encodeBytes(ed25519.Sign(key, askMessage(*req, nonceW, nonceS)))
}

// askReply is a request made: the code to show, the secret its answer is
// asked for (and the request withdrawn) with, the name the machine will
// join as, and the server with its public key, which the machine pins.
type askReply struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Secret string `json:"secret"`
	Name   string `json:"name"`
	// ExpiresAt is when the server forgets the request, by the server's
	// clock; ExpiresIn the seconds left as it answered, which the machine
	// counts on its own clock (until), since the two clocks can differ.
	ExpiresAt time.Time  `json:"expiresAt"`
	ExpiresIn int        `json:"expiresIn,omitempty"`
	Server    serverInfo `json:"server"`
	// until is when the request runs out by the machine's own clock:
	// ExpiresIn from when the answer came.
	until time.Time
}

// requestID is whether id is a request's ID as the server makes them
// (newToken's first 16 characters): 16 lowercase hex digits. A worker
// waits on no other, so the status its app reads, and the approval link
// it opens, never carry anything else in its place.
func requestID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// askRefusal is why a request isn't made, or its answer isn't given:
// Error is one of the codes below, which the apps word.
type askRefusal struct {
	Error         string `json:"error"`
	Message       string `json:"message,omitempty"`
	ServerVersion string `json:"serverVersion,omitempty"`
	// RetryAfter is how many seconds to wait before asking again.
	RetryAfter int `json:"retryAfter,omitempty"`
	// DuplicateFrom is, refusing a duplicate, the address the other copy
	// of the key is joined from.
	DuplicateFrom string `json:"duplicateFrom,omitempty"`
	// Nonce, Server and Proof sign a hello's or a join's removed and
	// unknown: the server's nonce, the server, and its signature over the
	// worker's nonce and the refusal (serverSays). A worker acts on those
	// only when signed by the server it pinned.
	Nonce  string      `json:"nonce,omitempty"`
	Server *serverInfo `json:"server,omitempty"`
	Proof  string      `json:"proof,omitempty"`
}

// The refusals' codes.
const (
	refusedNotLocal   = "not_local"
	refusedVersion    = "version"
	refusedBusy       = "busy"
	refusedTurnedAway = "turned_away"
	refusedInvalid    = "invalid"
	refusedExpired    = "expired"
	// refusedGrant is every refusal to redeem a grant, whatever was wrong.
	refusedGrant = "grant_refused"
)

// askAnswer is the answer to a request: waiting, approved (with the name
// it joins as: nothing secret is handed over, since approving keeps the
// machine's public key) or turned_away.
type askAnswer struct {
	State      string `json:"state"`
	Name       string `json:"name,omitempty"`
	RetryAfter int    `json:"retryAfter,omitempty"`
}

// The states of an answer.
const (
	answerWaiting    = "waiting"
	answerApproved   = "approved"
	answerTurnedAway = "turned_away"
)

type askState int

const (
	askWaiting askState = iota
	// askApproving is being approved: its key is being made.
	askApproving
	askApproved
	askTurnedAway
)

// pending is a machine's request.
type pending struct {
	RequestInfo
	secret string
	public ed25519.PublicKey
	state  askState
	// name is what approving gave it.
	name string
	// answered is closed once it is approved or turned away, gone once it
	// is forgotten: its answer was given, or it lapsed.
	answered, gone chan struct{}
	expiry         *time.Timer
	// seq orders requests as they came: two can come in one tick of the
	// clock, as on Windows.
	seq uint64
	// grant is the approval an admin granted it to finish on the machine
	// itself, nil for none (Grant).
	grant *grant
	// signIns end the sign-ins made to approve it (ForApproval): each is
	// told when its grant is cancelled, and once more as it ends, when they
	// are dropped. telling tells them in that order.
	signIns []func(Ended)
	telling telling
}

// telling runs what a request's sign-ins are told, one after another in
// the order it was given, off the requests' lock: ending a sign-in writes
// to the database. A grant cancelled and then the request approved are
// told in that order, so the approval is what is kept.
type telling struct {
	// bg runs the telling: the server's, which Close waits for.
	bg    *background
	mu    sync.Mutex
	queue []func()
	busy  bool
}

// add runs f after what was added before it.
func (t *telling) add(f func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.queue = append(t.queue, f)
	if !t.busy {
		// A server that has stopped tells no one: its next start signs
		// out every sign-in made for an approval.
		t.busy = t.bg.do(t.run)
	}
}

func (t *telling) run() {
	for {
		t.mu.Lock()
		if len(t.queue) == 0 {
			t.busy = false
			t.mu.Unlock()
			return
		}
		f := t.queue[0]
		t.queue = t.queue[1:]
		t.mu.Unlock()
		f()
	}
}

// Ended is how a machine's request ended, as the sign-ins made to approve
// it are told (ForApproval).
type Ended struct {
	// How is EndedApproved, EndedTurnedAway, EndedGone, or EndedWaiting.
	How string
	// Worker is the worker approving made, by name, and KeyID the ID of
	// its own key: set when approved.
	Worker string
	KeyID  int64
}

// How a request ended (Ended.How).
const (
	EndedApproved   = "approved"
	EndedTurnedAway = "turned-away"
	// EndedGone: withdrawn or replaced by its machine, its place taken
	// by another's, or run out.
	EndedGone = "gone"
	// EndedWaiting: the request still waits, and only the sign-ins made
	// to approve it ended, as its grant was cancelled.
	EndedWaiting = "waiting"
)

// EndedKept is how long past its request's ten minutes the server keeps
// how a request ended: for an approval sign-in's browser (approval-ended)
// and the worker approving made (WorkerInfo.Request).
const EndedKept = time.Minute

// approvedFrom is the request a worker was approved from, kept by its own
// key's ID until its request's ten minutes would have run out, and
// EndedKept after.
type approvedFrom struct {
	request string
	until   time.Time
}

// grant is an admin's approval of a request, given to the machine that
// asks to finish: it approves the request once that machine signs it with
// the request's own key (redeem). Only its SHA-256 is kept.
type grant struct {
	hash  [sha256.Size]byte
	by    string
	until time.Time
	// tries is how many wrong tries it has had.
	tries int
}

// Approving on the machine that asks: an app's page on it is given a grant
// for its request, which the machine redeems with its request's key.
const (
	// grantFor is how long a grant lasts, at most: it ends with its
	// request too.
	grantFor = 2 * time.Minute
	// grantTries is how many wrong tries end a grant.
	grantTries = 5
	// grantLabel begins what the machine signs to redeem a grant, with
	// its request's ID and the grant on the lines after.
	grantLabel = "watchmymedia worker grant v1\n"
)

// grantMessage is what the machine asking as request id signs to redeem
// grant.
func grantMessage(id, grant string) []byte { return []byte(grantLabel + id + "\n" + grant) }

// redeemRequest is POST /api/worker/ask/{id}/redeem's body.
type redeemRequest struct {
	Grant string `json:"grant"`
	// Signature is the request's own key's Ed25519 signature of
	// grantMessage.
	Signature string `json:"signature"`
}

// asks are the machines asking to join, and the holds on those turned
// away, which may not ask again until askAgainAfter has passed or an admin
// lifts the hold.
type asks struct {
	mu   sync.Mutex
	byID map[string]*pending
	// cooling is each hold by what it holds back (coolingKeys).
	cooling map[string]*hold
	seq     uint64
	// draw draws a code, newCode unless a test says.
	draw func() string
	// names serialises approving and renaming, which choose names.
	names sync.Mutex
	// from is each worker approved by its own key's ID, with the request
	// it was approved from (approvedFrom).
	from map[int64]approvedFrom
}

// approvedLocked keeps that the worker of key keyID was approved from p,
// and forgets those kept past their time.
func (a *asks) approvedLocked(keyID int64, p *pending, now time.Time) {
	maps.DeleteFunc(a.from, func(_ int64, f approvedFrom) bool { return !now.Before(f.until) })
	if a.from == nil {
		a.from = map[int64]approvedFrom{}
	}
	a.from[keyID] = approvedFrom{request: p.ID, until: p.ExpiresAt.Add(EndedKept)}
}

// requestsOf is the request each worker approved lately was approved
// from, by its own key's ID.
func (a *asks) requestsOf(now time.Time) map[int64]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[int64]string{}
	for id, f := range a.from {
		if now.Before(f.until) {
			out[id] = f.request
		}
	}
	return out
}

// maxMachineID is the longest machine ID kept: the program makes 32 hex
// digits.
const maxMachineID = 64

// hold is a machine turned away: its address and its machine ID may not
// ask again until until, unless an admin lifts it first (Lift).
type hold struct {
	HoldInfo
	keys []string
}

// keptHold is a hold as the settings keep it (KeyWorkersHolds).
type keptHold struct {
	HoldInfo
	Keys []string `json:"keys"`
}

// Ends is when the hold lifts, by which the settings keep it.
func (k keptHold) Ends() time.Time { return k.Until }

// saveHolds keeps the holds in force in the settings, so they outlast a
// restart. One save at a time, each of the holds as they are then.
func (s *Server) saveHolds() {
	if s.settings == nil {
		return
	}
	s.holdsSaved.Lock()
	defer s.holdsSaved.Unlock()
	var kept []keptHold
	s.asks.mu.Lock()
	for key, h := range s.asks.cooling {
		if key == h.keys[0] {
			kept = append(kept, keptHold{HoldInfo: h.HoldInfo, Keys: h.keys})
		}
	}
	s.asks.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := settings.SetLasting(ctx, s.settings, settings.KeyWorkersHolds, s.now(), kept); err != nil {
		s.log.Error("workers: the machines turned away can't be kept: a restart will lift their holds", "err", err)
	}
}

// loadHolds takes back the holds a restart left in force.
func (s *Server) loadHolds(ctx context.Context) error {
	kept, _, err := settings.GetLasting[keptHold](ctx, s.settings, settings.KeyWorkersHolds, s.now())
	if errors.Is(err, settings.ErrUnreadable) {
		s.log.Warn("workers: the machines turned away before the restart can't be read: their holds are lifted", "err", err)
		return nil
	}
	if err != nil {
		return err
	}
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	for _, k := range kept {
		if len(k.Keys) == 0 || len(s.asks.cooling) >= maxCooling-len(k.Keys) {
			continue
		}
		if s.asks.cooling == nil {
			s.asks.cooling = map[string]*hold{}
		}
		h := &hold{HoldInfo: k.HoldInfo, keys: k.Keys}
		for _, key := range h.keys {
			s.asks.cooling[key] = h
		}
	}
	return nil
}

// HoldInfo is a machine turned away, as an admin sees it.
type HoldInfo struct {
	// ID is the ID of the request it was turned away on.
	ID      string
	Name    string
	System  System
	Address string
	Until   time.Time
}

// ErrNoSuchHold is a hold that was lifted or has passed.
var ErrNoSuchHold = errors.New("no machine is held back by that: it was lifted, or a day passed")

// Holds are the machines turned away and held back now, those held
// longest first. From memory.
func (s *Server) Holds() []HoldInfo {
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	return s.asks.holdsLocked(s.now())
}

func (a *asks) holdsLocked(now time.Time) []HoldInfo {
	out := []HoldInfo{}
	for key, h := range a.cooling {
		if key == h.keys[0] && h.Until.After(now) {
			out = append(out, h.HoldInfo)
		}
	}
	slices.SortFunc(out, func(x, y HoldInfo) int { return cmp.Or(x.Until.Compare(y.Until), strings.Compare(x.ID, y.ID)) })
	return out
}

// Lift lets the machine turned away with hold id ask again at once.
func (s *Server) Lift(id string) error {
	s.asks.mu.Lock()
	var found *hold
	for _, h := range s.asks.cooling {
		if h.ID == id && h.Until.After(s.now()) {
			found = h
		}
	}
	if found != nil {
		s.asks.dropLocked(found)
	}
	s.asks.mu.Unlock()
	if found == nil {
		return ErrNoSuchHold
	}
	s.log.Info("worker hold lifted", "worker", logline.Stranger(found.Name), "from", found.Address)
	s.saveHolds()
	s.changed()
	return nil
}

// dropLocked forgets h by every key it holds back. Under a.mu.
func (a *asks) dropLocked(h *hold) {
	for _, key := range h.keys {
		if a.cooling[key] == h {
			delete(a.cooling, key)
		}
	}
}

// coolingKeys are what a request is held back by once its machine is
// turned away: its address, and its machine's ID when it gave one.
func (p *pending) coolingKeys() []string {
	keys := []string{"address " + addrGroup(p.Address)}
	if p.MachineID != "" {
		keys = append(keys, "machine "+p.MachineID)
	}
	return keys
}

// waitingLocked are the requests no one has answered, oldest first.
func (a *asks) waitingLocked() []*pending {
	var out []*pending
	for _, p := range a.byID {
		if p.state == askWaiting || p.state == askApproving {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(x, y *pending) int { return cmp.Compare(x.seq, y.seq) })
	return out
}

// forgetLocked drops p: its answer was given, or it lapsed.
func (a *asks) forgetLocked(p *pending) {
	if a.byID[p.ID] != p {
		return
	}
	delete(a.byID, p.ID)
	p.expiry.Stop()
	close(p.gone)
	// Answered, its sign-ins ended with the answer.
	p.endSignInsLocked(Ended{How: EndedGone})
}

// endSignInsLocked ends the sign-ins made to approve p, off the lock and
// in order (telling), and tells them how p ended. Told that it still waits
// (its grant cancelled), they stay tied to p, to be told how it ends.
func (p *pending) endSignInsLocked(how Ended) {
	if len(p.signIns) == 0 {
		return
	}
	end := slices.Clone(p.signIns)
	if how.How != EndedWaiting {
		p.signIns = nil
	}
	p.telling.add(func() {
		for _, f := range end {
			f(how)
		}
	})
}

// waiting is how many requests wait for an answer.
func (a *asks) waiting() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.waitingLocked())
}

// changed tells admins' pages that the requests or the workers changed.
func (s *Server) changed() {
	if s.bus == nil {
		return
	}
	s.bus.Publish(events.Event{Type: ChangedEvent, Data: Changed{Requests: s.asks.waiting()}, To: &events.Audience{Anywhere: true}})
}

// refuseAsk answers a request to join with why it is refused.
func refuseAsk(w http.ResponseWriter, status int, why askRefusal) {
	if why.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(why.RetryAfter))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(why)
}

// seconds is d in whole seconds, at least one.
func seconds(d time.Duration) int { return max(int((d+time.Second-1)/time.Second), 1) }

// ask makes a request for a machine with no key. An address group asks
// at most asksPerAddress times in askWindow. The machine asking again
// from where it asked keeps its request and code; from elsewhere, or with
// its key and machine ID anew from where it asked, it replaces the one it
// made (pending.replaces).
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	from, now := clientAddr(r), s.now()
	if wait := s.asked.wait(from, now); wait > 0 {
		refuseAsk(w, http.StatusTooManyRequests, askRefusal{Error: refusedBusy, RetryAfter: seconds(wait), Message: "this address asked to join too often: it may ask again in a moment"})
		return
	}
	s.asked.add(from, now)
	var req askRequest
	if !readJSON(w, r, maxReport, &req) {
		return
	}
	// A name of dots alone would be lost from the URL of the worker's page
	// (. and ..): the machine is named the fallback instead, as one whose
	// name holds a code is (addAsk).
	name := statedText(req.Name)
	if err := config.CheckWorkerName(name); errors.Is(err, config.ErrWorkerNameDots) {
		name = fallbackName
	} else if err != nil {
		refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, Message: err.Error()})
		return
	}
	if !floor.Same(req.Version, s.version) {
		refuseAsk(w, http.StatusConflict, askRefusal{Error: refusedVersion, ServerVersion: s.version,
			Message: fmt.Sprintf("this server runs %s and the machine %s: a worker joins only on the same version", s.version, req.Version)})
		return
	}
	machine := strings.TrimSpace(req.MachineID)
	if machine != cleanMachineID(machine) {
		refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, Message: "a machine's ID is up to 64 characters that print, with no spaces"})
		return
	}
	public, err := decodeKey(req.PublicKey)
	if err != nil {
		refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, Message: "a machine asks with the public half of its key"})
		return
	}
	// A key approved already joins; one removed asks with a new key. A
	// hello says as much to anyone, so nothing is told here first.
	if _, _, ok := s.keys.Own(public); ok || s.keys.Removed(public) {
		refuseAsk(w, http.StatusConflict, askRefusal{Error: refusedInvalid, Message: "this key was approved before: join with it, or make a new one to ask"})
		return
	}
	// The ask names the hello its machine said with this key just
	// before, and is signed over it: one sent again, from anywhere, finds
	// the hello taken, and the machine says hello again at once.
	h := s.asking.take(req.Hello, from, now)
	if h == nil || !bytes.Equal(h.public, public) {
		refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, RetryAfter: 1, Message: "say hello again first: an ask names the hello its machine said just before"})
		return
	}
	if proof, err := decodeBytes(req.Proof, ed25519.SignatureSize); err != nil || !ed25519.Verify(public, askMessage(req, h.nonceW, h.nonceS), proof) {
		refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, Message: "a machine signs its ask with the key it asks with"})
		return
	}
	key, err := s.identity(r.Context())
	if err != nil {
		s.log.Error("workers: the server's key can't be read", "err", err)
		http.Error(w, "the server's key can't be read", http.StatusInternalServerError)
		return
	}
	if old, moved := s.asks.again(public, from); old != nil {
		// Asked again from where it asked, within its ten minutes: the
		// request and code stay, and the admin's list doesn't change,
		// unless it shows the machine's new address.
		if moved {
			s.changed()
		}
		_ = writeJSON(w, askReply{ID: old.ID, Code: old.Code, Secret: old.secret, Name: old.Name, ExpiresAt: old.ExpiresAt, ExpiresIn: seconds(old.ExpiresAt.Sub(now)), Server: s.info(key)})
		return
	}
	s.noteName(r.Context())
	p := &pending{ID: newToken()[:16], MachineID: machine, Name: name, Install: installKind(req.Install), System: req.System.clean(),
		Address: from, AskedAt: now, ExpiresAt: now.Add(askFor), secret: newToken(), public: public, answered: make(chan struct{}), gone: make(chan struct{}),
		telling: telling{bg: &s.bg}}
	if why, status, err := s.addAsk(r.Context(), p, now); err != nil {
		s.log.Error("workers: a request can't be named", "err", err)
		http.Error(w, "the server could not read its workers", http.StatusInternalServerError)
		return
	} else if status != 0 {
		refuseAsk(w, status, why)
		return
	}
	// The code isn't logged: the admin types it from the machine's own
	// screen or log, which proves it is the machine they mean.
	s.outside.Info("a machine asks to join as a worker: approve it in Settings › Transcoding with the code it shows", "worker", p.Name, "install", p.Install, "from", from)
	s.changed()
	_ = writeJSON(w, askReply{ID: p.ID, Code: p.Code, Secret: p.secret, Name: p.Name, ExpiresAt: p.ExpiresAt, ExpiresIn: seconds(askFor), Server: s.info(key)})
}

// cleanMachineID is v when it is a machine's ID as one is kept (up to
// maxMachineID characters that print, with no spaces), else "".
func cleanMachineID(v string) string {
	if utf8.RuneCountInString(v) > maxMachineID || strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) }) {
		return ""
	}
	return v
}

// addAsk names p and keeps it (asks.add). Its name is the one its machine
// had before it left or was removed, when that is free, else the one it
// asked with, or that with a number when another worker or a waiting
// request has it. Names are chosen one request or rename at a time.
func (s *Server) addAsk(ctx context.Context, p *pending, now time.Time) (askRefusal, int, error) {
	s.asks.names.Lock()
	defer s.asks.names.Unlock()
	taken, err := s.takenNames(ctx, p)
	if err != nil {
		return askRefusal{}, 0, err
	}
	// Codes are drawn only in add, under names: none is drawn before p is
	// kept.
	s.asks.mu.Lock()
	for _, other := range s.asks.waitingLocked() {
		if p.statesCode(other.Code) {
			// A machine showing another's code beside its own row could be
			// approved for it: it goes by the fallback, without the text
			// that held the code.
			s.outside.Warn("a machine asks to join with another machine's code in what it says of itself: it is named "+fallbackName, "from", p.Address)
			p.Name, p.System.Model, p.System.GPU = fallbackName, "", ""
			if p.statesCode(other.Code) {
				p.System.OS, p.System.Arch = "", ""
			}
		}
	}
	s.asks.mu.Unlock()
	if former := s.keys.FormerName(p.MachineID); former != "" && !taken[strings.ToLower(former)] {
		p.Name = former
	} else {
		p.Name = freeName(p.Name, taken)
	}
	why, status := s.asks.add(p, now, func() { s.expire(p) })
	return why, status, nil
}

// again is the request waiting for the machine with public, when it
// asked from from's address group: that machine asking again. The
// request moves to from, and moved says whether that changed its address.
func (a *asks) again(public ed25519.PublicKey, from string) (_ *pending, moved bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, old := range a.waitingLocked() {
		if old.state == askWaiting && bytes.Equal(old.public, public) && addrGroup(old.Address) == addrGroup(from) {
			// An IPv6 address changed within its /64: the request moves
			// with the machine, which holds its answer from there. Read
			// under mu while it waits.
			moved = old.Address != from
			old.Address = from
			return old, moved
		}
	}
	return nil, false
}

// add keeps p and gives it a code, or says why it can't (a status that
// isn't 0). lapse is called when p lapses. A request p replaces
// (pending.replaces) is forgotten: the machine asked again.
func (a *asks) add(p *pending, now time.Time, lapse func()) (askRefusal, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, key := range p.coolingKeys() {
		h := a.cooling[key]
		if h == nil {
			continue
		}
		if wait := h.Until.Sub(now); wait > 0 {
			return askRefusal{Error: refusedTurnedAway, RetryAfter: seconds(wait), Message: "an admin turned this machine away: it may ask again tomorrow"}, http.StatusTooManyRequests
		}
		a.dropLocked(h)
	}
	waiting := slices.DeleteFunc(a.waitingLocked(), func(old *pending) bool {
		if old.state == askWaiting && p.replaces(old) {
			a.forgetLocked(old)
			return true
		}
		return false
	})
	if len(waiting) >= maxAsks {
		old := roomFor(waiting, addrGroup(p.Address))
		if old == nil {
			return askRefusal{Error: refusedBusy, RetryAfter: seconds(waiting[0].ExpiresAt.Sub(now)),
				Message: fmt.Sprintf("%d machines are already asking to join: it may ask again once one is answered", maxAsks)}, http.StatusTooManyRequests
		}
		a.forgetLocked(old)
		waiting = slices.DeleteFunc(waiting, func(x *pending) bool { return x == old })
	}
	// A code is new, and in nothing a machine waiting states about itself,
	// this one included, so no row shows another's code.
	draw := a.draw
	if draw == nil {
		draw = newCode
	}
	for p.Code == "" || p.statesCode(p.Code) || slices.ContainsFunc(waiting, func(x *pending) bool { return x.Code == p.Code || x.statesCode(p.Code) }) {
		p.Code = draw()
	}
	if a.byID == nil {
		a.byID = map[string]*pending{}
	}
	a.seq++
	p.seq = a.seq
	a.byID[p.ID] = p
	p.expiry = time.AfterFunc(p.ExpiresAt.Sub(now), lapse)
	return askRefusal{}, 0
}

// roomFor is the request whose place an ask from group takes when every
// place is held, or nil for none: the oldest waiting from the address
// group with the most, when that holds at least two more than group. So
// machines asking from one address (an app beside its service, containers
// on the host's network) never take each other's places, and one address,
// or a few, asking many times can't keep a machine from elsewhere out.
func roomFor(waiting []*pending, group string) *pending {
	count := map[string]int{}
	var most string
	for _, x := range waiting {
		if x.state != askWaiting {
			continue
		}
		g := addrGroup(x.Address)
		count[g]++
		if count[g] > count[most] {
			most = g
		}
	}
	if most == "" || count[most] < count[group]+2 {
		return nil
	}
	for _, x := range waiting {
		if x.state == askWaiting && addrGroup(x.Address) == most {
			return x
		}
	}
	return nil
}

// expire forgets p once its time is up, answered or not.
func (s *Server) expire(p *pending) {
	s.asks.mu.Lock()
	s.asks.forgetLocked(p)
	s.asks.mu.Unlock()
	s.changed()
}

// newCode is codeLength random characters of CodeAlphabet.
func newCode() string {
	b := make([]byte, codeLength)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(CodeAlphabet))))
		b[i] = CodeAlphabet[n.Int64()]
	}
	return string(b)
}

// installKind is how a machine says it was installed, as one of Installs;
// archive for anything else.
func installKind(v string) string {
	if v == updates.InstallBinary || !slices.Contains(Installs, v) {
		return InstallArchive
	}
	return v
}

// clean is what a machine said it runs on, each part as statedText and
// cut short.
func (sys System) clean() System {
	clip := func(v string) string {
		if v = statedText(v); utf8.RuneCountInString(v) > maxSystemField {
			v = string([]rune(v)[:maxSystemField])
		}
		return v
	}
	return System{OS: clip(sys.OS), Arch: clip(sys.Arch), Model: clip(sys.Model), GPU: clip(sys.GPU)}
}

// statedText is text a machine states about itself (its name, its model,
// its GPU, its system) as an admin's page shows it: valid UTF-8, trimmed,
// and only what prints. That leaves out control characters and format
// characters, among them those that change the direction text runs in
// (U+061C, U+200E and U+200F, U+202A to U+202E, U+2066 to U+2069), which
// could make it read as something else (TestStatedText).
func statedText(v string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(v, "")))
}

// fallbackName is the name a machine is given that asked with a name it
// can't go by (dots alone), or whose name holds another machine's code;
// with a number when it is taken.
const fallbackName = "Worker"

// statesCode reports whether what p states about itself holds code, in
// either case: a page that shows it would show the code beside it.
func (p *pending) statesCode(code string) bool {
	for _, v := range []string{p.Name, p.System.Model, p.System.GPU, p.System.OS, p.System.Arch} {
		if strings.Contains(strings.ToUpper(v), code) {
			return true
		}
	}
	return false
}

// answer holds a machine's request for its answer up to pollWait: the key
// once it is approved, given once, or that it was turned away. A request
// answered or lapsed is not found.
func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	s.asks.mu.Lock()
	p := s.asks.byID[r.PathValue("id")]
	var at string
	if p != nil {
		at = p.Address
	}
	s.asks.mu.Unlock()
	if p == nil {
		refuseAsk(w, http.StatusNotFound, askRefusal{Error: refusedExpired, Message: "no such request: it was answered, or ten minutes passed; ask again"})
		return
	}
	if !sameKey(bearer(r), p.secret) {
		http.Error(w, "not this request's secret", http.StatusUnauthorized)
		return
	}
	if clientAddr(r) != at {
		http.Error(w, msgNotItsAddress, http.StatusForbidden)
		return
	}
	held := time.NewTimer(pollWait)
	defer held.Stop()
	for {
		s.asks.mu.Lock()
		var reply *askAnswer
		switch p.state {
		case askApproved:
			reply = &askAnswer{State: answerApproved, Name: p.name}
			s.asks.forgetLocked(p)
		case askTurnedAway:
			// A hold lifted before the machine heard lets it ask again
			// at once.
			var wait time.Duration
			if h := s.asks.cooling[p.coolingKeys()[0]]; h != nil {
				wait = h.Until.Sub(s.now())
			}
			reply = &askAnswer{State: answerTurnedAway, RetryAfter: seconds(wait)}
			s.asks.forgetLocked(p)
		}
		s.asks.mu.Unlock()
		if reply != nil {
			_ = writeJSON(w, reply)
			return
		}
		select {
		case <-p.answered:
		case <-p.gone:
			refuseAsk(w, http.StatusNotFound, askRefusal{Error: refusedExpired, Message: "nobody approved the machine within ten minutes; ask again"})
			return
		case <-held.C:
			_ = writeJSON(w, askAnswer{State: answerWaiting})
			return
		case <-r.Context().Done():
			return
		}
	}
}

// msgNotItsAddress refuses a request's secret from an address other than
// the request's.
const msgNotItsAddress = "a request is answered or withdrawn only from the address that made it"

// withdraw forgets a machine's request at its asking (Ask again, or the
// program stopping), with the request's secret, from the address it
// asked from, as its answer is held.
func (s *Server) withdraw(w http.ResponseWriter, r *http.Request) {
	from := clientAddr(r)
	s.asks.mu.Lock()
	p := s.asks.byID[r.PathValue("id")]
	ok := p != nil && sameKey(bearer(r), p.secret)
	here := ok && p.Address == from
	if here && p.state == askWaiting {
		s.asks.forgetLocked(p)
	}
	s.asks.mu.Unlock()
	switch {
	case !ok:
		refuseAsk(w, http.StatusNotFound, askRefusal{Error: refusedExpired, Message: "no such request"})
		return
	case !here:
		http.Error(w, msgNotItsAddress, http.StatusForbidden)
		return
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

// ErrNoSuchRequest is a request that isn't waiting: it was answered, or
// it lapsed.
var ErrNoSuchRequest = errors.New("no machine is asking with that: it was answered, or ten minutes passed")

// ErrWrongCode is an approval whose code is not the one the machine shows.
var ErrWrongCode = errors.New("that is not the code the machine shows")

// Requests are the machines asking to join now, oldest first, from memory.
func (s *Server) Requests() []RequestInfo {
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	waiting := s.asks.waitingLocked()
	out := make([]RequestInfo, len(waiting))
	for i, p := range waiting {
		out[i] = p.RequestInfo
	}
	return out
}

// waitingFor marks the request id as being answered, and returns it; nil
// when it isn't waiting. code, unless "", is the code the admin typed,
// which must be the request's.
func (s *Server) waitingFor(id, code string) (*pending, error) {
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	p, err := s.asks.requestLocked(id, code)
	if err != nil {
		return nil, err
	}
	p.state = askApproving
	return p, nil
}

// requestLocked is the request id while it waits for an answer, when code
// (unless "") is the one it shows. Under a.mu.
func (a *asks) requestLocked(id, code string) (*pending, error) {
	p := a.byID[id]
	if p == nil || p.state != askWaiting {
		return nil, ErrNoSuchRequest
	}
	if code != "" && subtle.ConstantTimeCompare([]byte(strings.ToUpper(strings.TrimSpace(code))), []byte(p.Code)) != 1 {
		return nil, ErrWrongCode
	}
	return p, nil
}

// Approve approves the machine asking as request id, when code is the one
// it shows, as the admin named by: its public key is kept as its own, it is
// listed as a worker, and it is told when it next asks. It returns the name
// it joins as: the one it asked for, unless a worker is listed under it
// already, when a number is added.
func (s *Server) Approve(ctx context.Context, id, code, by string) (string, error) {
	if strings.TrimSpace(code) == "" {
		return "", ErrWrongCode
	}
	p, err := s.waitingFor(id, code)
	if err != nil {
		return "", err
	}
	return s.approving(ctx, p, by, "worker approved")
}

// Grant gives the machine asking as request id an admin's approval to
// finish itself: a grant that approves the request, as approved by by,
// once the machine signs it with the request's own key (redeem), within
// grantFor and before the request ends. It approves nothing until then, a
// new one replaces the last, and CancelGrant takes it back. It takes no
// code: an approval link names the request alone, and a code would prove
// no more than that the page's machine is one that asks, which redeeming
// with the request's own key proves already. The grant is in the reply
// alone: only its SHA-256 is kept.
func (s *Server) Grant(id, by string) (string, time.Time, error) {
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	p, err := s.asks.requestLocked(id, "")
	if err != nil {
		return "", time.Time{}, err
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	text := encodeBytes(raw)
	until := s.now().Add(grantFor)
	if p.ExpiresAt.Before(until) {
		until = p.ExpiresAt
	}
	p.grant = &grant{hash: sha256.Sum256([]byte(text)), by: by, until: until}
	s.log.Info("worker request granted to finish on its machine", "worker", logline.Stranger(p.Name), "by", by, "from", p.Address)
	return text, until, nil
}

// CancelGrant takes back the grant out for request id, if there is one:
// it then redeems to the answer every refusal gets, and the request goes
// on waiting as it was. The sign-ins made to approve it end. ErrNoSuchRequest once the request isn't waiting
// (answered, being approved by a redeem, withdrawn or lapsed).
func (s *Server) CancelGrant(id string) error {
	s.asks.mu.Lock()
	p, err := s.asks.requestLocked(id, "")
	if err == nil {
		if p.grant != nil {
			p.grant = nil
			s.log.Info("worker request's grant taken back", "worker", logline.Stranger(p.Name), "from", p.Address)
		}
		// The page that asked has given up approving: so has its sign-in.
		p.endSignInsLocked(Ended{How: EndedWaiting})
	}
	s.asks.mu.Unlock()
	if err != nil {
		return err
	}
	s.changed()
	return nil
}

// WaitingUntil is when request id runs out, and ErrNoSuchRequest when it
// isn't waiting: what a sign-in for its approval is checked against.
func (s *Server) WaitingUntil(id string) (time.Time, error) {
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	p, err := s.asks.requestLocked(id, "")
	if err != nil {
		return time.Time{}, err
	}
	return p.ExpiresAt, nil
}

// ForApproval runs end once request id ends: approved by anyone, turned
// away, withdrawn or replaced by its machine, or run out; and before
// that each time its grant is cancelled (CancelGrant, EndedWaiting).
// end is told how, in the order those happened. A sign-in made to
// approve the request ends with it so. ErrNoSuchRequest, and end never
// runs, when the request isn't waiting.
func (s *Server) ForApproval(id string, end func(Ended)) error {
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	p, err := s.asks.requestLocked(id, "")
	if err != nil {
		return err
	}
	p.signIns = append(p.signIns, end)
	return nil
}

// redeem approves a request with a grant an admin gave it (Grant), signed
// with the request's own key, so only the machine that asked finishes an
// approval made on a page. Every refusal is the same answer.
func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	var req redeemRequest
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req)
	p, by := (*pending)(nil), ""
	if err == nil {
		p, by = s.spend(r.PathValue("id"), req)
	}
	if p == nil {
		refuseAsk(w, http.StatusForbidden, askRefusal{Error: refusedGrant, Message: "no grant to approve this request was redeemed"})
		return
	}
	if _, err := s.approving(r.Context(), p, by, "worker approved on its own machine"); err != nil {
		s.log.Error("workers: a machine's approval can't be kept", "err", err)
		http.Error(w, "the server could not keep the approval", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// spend takes the grant of request id when req redeems it: the grant
// itself, unspent and in time, signed with the request's own key. It then
// marks the request as being approved and returns it, with the admin who
// granted it; nil when req doesn't redeem it. A wrong try counts against
// the request's grant, and the grantTries-th ends it.
func (s *Server) spend(id string, req redeemRequest) (*pending, string) {
	s.asks.mu.Lock()
	defer s.asks.mu.Unlock()
	p := s.asks.byID[id]
	if p == nil || p.state != askWaiting || p.grant == nil {
		return nil, ""
	}
	g := p.grant
	if !s.now().Before(g.until) {
		p.grant = nil
		return nil, ""
	}
	given := sha256.Sum256([]byte(req.Grant))
	same := subtle.ConstantTimeCompare(given[:], g.hash[:]) == 1
	sig, err := decodeBytes(req.Signature, ed25519.SignatureSize)
	signed := err == nil && ed25519.Verify(p.public, grantMessage(p.ID, req.Grant), sig)
	if !same || !signed {
		if g.tries++; g.tries >= grantTries {
			p.grant = nil
		}
		return nil, ""
	}
	p.grant, p.state = nil, askApproving
	return p, g.by
}

// approving approves p, which waitingFor or spend marked as being
// approved, as the admin named by, and logs what with its name.
func (s *Server) approving(ctx context.Context, p *pending, by, what string) (string, error) {
	name, keyID, err := s.approve(ctx, p, by)
	s.asks.mu.Lock()
	if err != nil {
		if p.state == askApproving {
			p.state = askWaiting
		}
		s.asks.mu.Unlock()
		return "", err
	}
	p.state, p.name = askApproved, name
	close(p.answered)
	s.asks.approvedLocked(keyID, p, s.now())
	p.endSignInsLocked(Ended{How: EndedApproved, Worker: name, KeyID: keyID})
	s.asks.mu.Unlock()
	s.log.Info(what, "worker", name, "by", by, "from", p.Address)
	s.changed()
	return name, nil
}

// approve keeps the machine's public key and its record, under the name
// it was given when it asked: still free, unless a worker with a shared
// key joined under it since, when it takes the next free one. It returns
// the name and the ID of the key made.
func (s *Server) approve(ctx context.Context, p *pending, by string) (string, int64, error) {
	s.asks.names.Lock()
	defer s.asks.names.Unlock()
	taken, err := s.takenNames(ctx, p)
	if err != nil {
		return "", 0, err
	}
	name := freeName(p.Name, taken)
	info, err := s.keys.MakeMachine(ctx, name, p.public, p.MachineID)
	if err != nil {
		return "", 0, err
	}
	system, _ := json.Marshal(p.System)
	now := s.now()
	if _, err := s.q.RecordWorkerApproved(ctx, db.RecordWorkerApprovedParams{Name: name, KeyID: &info.ID, Now: db.FormatTime(now), Version: s.version,
		Install: p.Install, System: string(system), MachineID: p.MachineID, ApprovedBy: by}); err != nil {
		if _, rerr := s.keys.RevokeMachine(context.WithoutCancel(ctx), name); rerr != nil {
			s.log.Warn("worker's key not revoked", "worker", name, "err", rerr)
		}
		return "", 0, err
	}
	return name, info.ID, nil
}

// takenNames are the names, lower case, of the workers listed and joined
// and the requests waiting but p and those it replaces. Under asks.names.
func (s *Server) takenNames(ctx context.Context, p *pending) (map[string]bool, error) {
	taken := map[string]bool{}
	if s.q != nil && s.keys.Ever() {
		rows, err := s.q.ListWorkers(ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			taken[strings.ToLower(r.Name)] = true
		}
	}
	s.mu.Lock()
	for _, wk := range s.workers {
		taken[strings.ToLower(wk.Name())] = true
	}
	s.mu.Unlock()
	s.asks.mu.Lock()
	for _, other := range s.asks.waitingLocked() {
		if p == nil || (other != p && !p.replaces(other)) {
			taken[strings.ToLower(other.Name)] = true
		}
	}
	s.asks.mu.Unlock()
	return taken, nil
}

// replaces reports whether p, asked anew, takes the place of old: the same
// machine by its key, which signed the ask, from anywhere; by its machine
// ID from the same address group; or the same address group when either
// gave no ID.
func (p *pending) replaces(old *pending) bool {
	here := addrGroup(old.Address) == addrGroup(p.Address)
	switch {
	case p.public != nil && bytes.Equal(old.public, p.public):
		// Its key signed the ask: the machine asked again, from wherever
		// it is now.
		return true
	case p.MachineID != "" && old.MachineID != "":
		// Two programs on one host (an app and its service, a container
		// on the host's network) ask from one address as two machines;
		// a machine's ID, which isn't secret, replaces only from where it
		// asked.
		return here && old.MachineID == p.MachineID
	}
	return here
}

// freeName is name, or name with the first number from 2 that makes it
// one not taken.
func freeName(name string, taken map[string]bool) string {
	if !taken[strings.ToLower(name)] {
		return name
	}
	for n := 2; ; n++ {
		suffix := " " + strconv.Itoa(n)
		base := []rune(name)
		if len(base)+len(suffix) > config.MaxWorkerName {
			base = base[:config.MaxWorkerName-len(suffix)]
		}
		if v := strings.TrimSpace(string(base)) + suffix; !taken[strings.ToLower(v)] {
			return v
		}
	}
}

// TurnAway turns away the machine asking as request id: it is told, and
// neither it nor its address may ask again until askAgainAfter has passed.
func (s *Server) TurnAway(id string) error {
	p, err := s.waitingFor(id, "")
	if err != nil {
		return err
	}
	s.asks.mu.Lock()
	if s.asks.cooling == nil {
		s.asks.cooling = map[string]*hold{}
	}
	now := s.now()
	if len(s.asks.cooling) >= maxCooling-1 {
		for _, h := range s.asks.cooling {
			if !h.Until.After(now) || len(s.asks.cooling) >= maxCooling-1 {
				s.asks.dropLocked(h)
			}
		}
	}
	h := &hold{ID: p.ID, Name: p.Name, System: p.System, Address: p.Address, Until: now.Add(askAgainAfter), keys: p.coolingKeys()}
	for _, key := range h.keys {
		if old := s.asks.cooling[key]; old != nil {
			// The machine turned away again: the new hold replaces the
			// old one whole.
			s.asks.dropLocked(old)
		}
		s.asks.cooling[key] = h
	}
	p.state = askTurnedAway
	close(p.answered)
	p.endSignInsLocked(Ended{How: EndedTurnedAway})
	s.asks.mu.Unlock()
	s.log.Info("worker turned away", "worker", logline.Stranger(p.Name), "from", p.Address)
	s.saveHolds()
	s.changed()
	return nil
}
