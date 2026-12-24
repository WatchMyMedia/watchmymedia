package workers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"slices"
	"sync"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/settings"
)

// The server's side of joining (proof.go): its own key pair, made once and
// kept in settings, read from there once and then held in memory, and the
// hellos that begin each join.

const (
	helloPath = Prefix + "/hello"
	// helloFor is how long a hello waits for the join it begins; maxHellos
	// how many wait at once, the oldest dropped for a new one.
	helloFor  = 30 * time.Second
	maxHellos = 64
	// joinHellosPerAddress is how many joins' hellos one address group
	// holds at most: its next drops its own oldest, so no address pushes
	// another's out, as one saying hello over and over with a machine's
	// public key (which a hello carries in the clear) would push out the
	// machine's own before its join lands. Workers behind one address
	// (containers on a host's network) join together as the server
	// starts, so it is more than an address's asks.
	joinHellosPerAddress = 16
	// maxHello is the most a hello's body may be.
	maxHello = 1 << 10
)

// serverInfo is the server as a worker knows it: its ID, name and version,
// and when a worker is to check or pin it, its public key.
type serverInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Version   string `json:"version,omitempty"`
	PublicKey string `json:"publicKey,omitempty"`
}

// helloRequest is POST /api/worker/hello's body: the worker's nonce, and
// the key pair it will prove itself with, by its public key: its own, or
// the one its shared key stands for (sharedPair), with the shared key's
// ID (sharedKeyID). Never the key.
type helloRequest struct {
	Nonce     string `json:"nonce"`
	PublicKey string `json:"publicKey"`
	SharedKey string `json:"sharedKey,omitempty"`
}

// helloReply is the server's half: its nonce, which the join names, and its
// signature over the transcript (proof.go), which the worker checks
// against the server's public key it pinned, or pins. Bind asks the
// worker to bind its shared key, one made before keys stood for key pairs,
// to the public key it named (joinRequest.BindProof).
type helloReply struct {
	Nonce  string     `json:"nonce"`
	Server serverInfo `json:"server"`
	Proof  string     `json:"proof"`
	Bind   bool       `json:"bind,omitempty"`
}

// The refusals of a hello that the worker acts on, in askRefusal's form.
const (
	// refusedRemoved: an admin removed the machine, or it left. 410.
	refusedRemoved = "removed"
	// refusedUnknown: the server has no such machine: one still waiting
	// for approval asks again; one that joined before takes it as another
	// server (server_changed). 404.
	refusedUnknown = "unknown"
	// refusedDuplicate: the machine's key is joined from another address
	// already. 409.
	refusedDuplicate = "duplicate"
	// refusedNameTaken: a shared key asked for the name of a worker with
	// its own key. 409.
	refusedNameTaken = "name_taken"
	// refusedProxied: the request came through a proxy on the server's own
	// machine, so the server can't tell where from. 403.
	refusedProxied = "proxied"
	// refusedWait: the machine's key joined from another address a moment
	// ago, which may have been the machine before its address changed: it
	// joins again after RetryAfter, which tells. 409.
	refusedWait = "wait"
)

// hello is a join begun: what the worker said, and the nonces.
type hello struct {
	nonceW, nonceS []byte
	keyID          int64
	// public is the public key the worker signs with; own when it is the
	// machine's own, whose worker is machine. A shared key not bound yet
	// (bind) is bound to it by a proof keyed with its hash; keyName names
	// a shared key in the log.
	public  ed25519.PublicKey
	own     bool
	machine string
	bind    bool
	hash    [sha256.Size]byte
	keyName string
	from    string
	at      time.Time
}

// hellos are the joins begun, or the asks, by the server's nonce: at most
// maxHellos, and past that the oldest of the address group (addrGroup)
// holding the most is dropped, so addresses that say hello over and over,
// together, drop a machine's only once none holds more than its group,
// which takes maxHellos groups.
type hellos struct {
	// perGroup, when not 0, is the most kept from one address group: an
	// address that says hello over and over drops its own oldest, never
	// another machine's.
	perGroup int
	mu       sync.Mutex
	byKey    map[string]*hello
	order    []string
}

func (hs *hellos) add(h *hello) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	if hs.byKey == nil {
		hs.byKey = map[string]*hello{}
	}
	if hs.perGroup > 0 {
		group, oldest, n := addrGroup(h.from), -1, 0
		for i, k := range hs.order {
			if addrGroup(hs.byKey[k].from) == group {
				if n++; oldest < 0 {
					oldest = i
				}
			}
		}
		if n >= hs.perGroup {
			hs.dropLocked(oldest)
		}
	}
	for len(hs.order) >= maxHellos {
		hs.dropLocked(hs.mostLocked())
	}
	key := encodeBytes(h.nonceS)
	hs.byKey[key] = h
	hs.order = append(hs.order, key)
}

// mostLocked is where in order the oldest hello of the address group
// holding the most is; of groups holding as many, the one whose hello is
// oldest.
func (hs *hellos) mostLocked() int {
	count := map[string]int{}
	most := 0
	for _, k := range hs.order {
		g := addrGroup(hs.byKey[k].from)
		count[g]++
		most = max(most, count[g])
	}
	return slices.IndexFunc(hs.order, func(k string) bool { return count[addrGroup(hs.byKey[k].from)] == most })
}

// dropLocked forgets the hello at i in order.
func (hs *hellos) dropLocked(i int) {
	delete(hs.byKey, hs.order[i])
	hs.order = slices.Delete(hs.order, i, i+1)
}

// take is the hello whose nonce the join names, from the address that
// said it, within helloFor; each is taken once.
func (hs *hellos) take(nonce, from string, now time.Time) *hello {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	h := hs.byKey[nonce]
	if h == nil {
		return nil
	}
	hs.dropLocked(slices.Index(hs.order, nonce))
	if h.from != from || now.Sub(h.at) > helloFor {
		return nil
	}
	return h
}

// proves reports whether proof is the worker's for the hello, and for a
// shared key to bind, bind its proof that it knows the key's hash.
func (h *hello) proves(proof, bind []byte, server ed25519.PublicKey) bool {
	if !ed25519.Verify(h.public, transcript(sideWorker, h.nonceW, h.nonceS, server, h.public), proof) {
		return false
	}
	return !h.bind || hmac.Equal(bindProof(h.hash, h.nonceW, h.nonceS, server, h.public), bind)
}

// identity is the server's key pair: read from settings the first time,
// made and stored there when there is none, and held in memory after.
// It is kept in backups with the approvals it goes with, so a server
// restored on a new machine is the one its workers know.
func (s *Server) identity(ctx context.Context) (ed25519.PrivateKey, error) {
	if k := s.ident.Load(); k != nil {
		return *k, nil
	}
	s.identMu.Lock()
	defer s.identMu.Unlock()
	if k := s.ident.Load(); k != nil {
		return *k, nil
	}
	var key ed25519.PrivateKey
	if s.settings == nil {
		// Tests without settings: a key for this server's life.
		_, key = NewOwnKey()
	} else {
		text, err := s.settings.Get(ctx, settings.KeyWorkersServerKey, "")
		if err != nil {
			return nil, err
		}
		if text == "" {
			made, _ := NewOwnKey()
			if err := s.q.AddSetting(ctx, db.AddSettingParams{Key: settings.KeyWorkersServerKey, Value: made}); err != nil {
				return nil, err
			}
			// Of two first calls at once, the one stored first wins.
			if text, err = s.q.GetSetting(ctx, settings.KeyWorkersServerKey); err != nil {
				return nil, err
			}
		}
		k, ok := ParseOwnKey(text)
		if !ok {
			return nil, errKey
		}
		key = k
	}
	s.ident.Store(&key)
	return key, nil
}

// PublicKey is the server's public key as the wire and the lines that
// start a worker carry it, from memory: NewServer reads it.
func (s *Server) PublicKey() string {
	if k := s.ident.Load(); k != nil {
		return encodeKey(publicOf(*k))
	}
	return ""
}

// publicKey is the server's public key, as the wire carries it.
func publicOf(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

// info is the server as a worker knows it, from memory; with its public
// key when key is given.
func (s *Server) info(key ed25519.PrivateKey) serverInfo {
	i := serverInfo{ID: s.id, Version: s.version}
	if n := s.name.Load(); n != nil {
		i.Name = *n
	}
	if key != nil {
		i.PublicKey = encodeKey(publicOf(key))
	}
	return i
}

// noteName reads the server's name, which joins and orders carry, into
// memory: when a machine asks and when a worker joins, never as orders
// are sent.
func (s *Server) noteName(ctx context.Context) {
	if s.settings == nil {
		return
	}
	name := s.settings.ServerName(ctx)
	s.name.Store(&name)
}

// sayHello begins a join: it checks the key the worker names, and proves
// the server.
func (s *Server) sayHello(w http.ResponseWriter, r *http.Request) {
	from, now := clientAddr(r), s.now()
	if wait := s.wrong.wait(from, now); wait > 0 {
		refuseAsk(w, http.StatusTooManyRequests, askRefusal{Error: refusedBusy, RetryAfter: seconds(wait), Message: "too many wrong keys from this address; try again later"})
		return
	}
	var req helloRequest
	if !readJSON(w, r, maxHello, &req) {
		return
	}
	nonceW, err := decodeBytes(req.Nonce, nonceSize)
	public, err2 := decodeKey(req.PublicKey)
	if err != nil || err2 != nil {
		refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, Message: "a hello carries a nonce and a public key"})
		return
	}
	s.noteName(r.Context())
	key, err := s.identity(r.Context())
	if err != nil {
		s.log.Error("workers: the server's key can't be read", "err", err)
		http.Error(w, "the server's key can't be read", http.StatusInternalServerError)
		return
	}
	server := publicOf(key)
	h := &hello{nonceW: nonceW, nonceS: newNonce(), public: public, from: from, at: now}
	reply := helloReply{Nonce: encodeBytes(h.nonceS), Server: s.info(key)}
	if req.SharedKey == "" {
		id, machine, ok := s.keys.Own(public)
		switch {
		case !ok && s.keys.Removed(public):
			s.outside.Info("worker refused: an admin removed it", "from", from)
			s.refuseSigned(w, key, nonceW, h.nonceS, public, http.StatusGone, outcomeRemoved, msgRemoved)
			return
		case !ok:
			// A machine not approved asks next, naming this hello
			// (askRequest.Hello).
			s.asking.add(h)
			s.refuseSigned(w, key, nonceW, h.nonceS, public, http.StatusNotFound, outcomeUnknown, "this server has not approved this machine")
			return
		}
		h.keyID, h.machine, h.own = id, machine, true
	} else {
		sk, ok := s.keys.Shared(req.SharedKey)
		why := ""
		switch {
		case !ok:
			s.outside.Warn("worker refused: not a key this server takes", "from", from)
		case sk.public != nil && !bytes.Equal(sk.public, public):
			// Bound to another key pair: whoever has the key's hash, as an
			// old copy of the database held it, binds nothing more.
			why = "it names another key pair than the one the key is bound to"
		case sk.public == nil && !now.Before(sk.bindBy):
			why = "the key was made before keys stood for key pairs, and was not bound to one in time: make a new key"
		}
		if why != "" {
			s.outside.Warn("worker refused: "+why, "key", sk.name, "key_id", sk.id, "from", from)
		}
		if !ok || why != "" {
			s.wrong.add(from, now)
			http.Error(w, "not a key this server takes", http.StatusUnauthorized)
			return
		}
		h.keyID, h.keyName = sk.id, sk.name
		if sk.public == nil {
			h.bind, h.hash, reply.Bind = true, sk.hash, true
		}
	}
	reply.Proof = encodeBytes(ed25519.Sign(key, serverSays(nonceW, h.nonceS, server, h.public, outcomeHello, reply.Server)))
	s.hellos.add(h)
	_ = writeJSON(w, reply)
}

// bind binds the shared key keyID, called name, made before keys stood for
// key pairs, to public, the public key of the key pair it stands for, on
// the word of a worker that proved it holds the key; false, with the
// refusal written, when another bind came first or the key was revoked.
func (s *Server) bind(ctx context.Context, w http.ResponseWriter, keyID int64, name string, public ed25519.PublicKey, from string) bool {
	bound, err := s.keys.Bind(ctx, keyID, public)
	switch {
	case err != nil:
		s.log.Error("workers key not bound to its key pair", "key", name, "key_id", keyID, "err", err)
		http.Error(w, "the server could not keep the key", http.StatusInternalServerError)
		return false
	case !bound:
		s.outside.Warn("worker refused: the key is bound to another key pair, or revoked", "key", name, "key_id", keyID, "from", from)
		http.Error(w, "not a key this server takes", http.StatusUnauthorized)
		return false
	}
	s.log.Info("workers key bound to the key pair it stands for: the server keeps its hash no longer", "key", name, "key_id", keyID)
	return true
}

// refuseRemoved refuses the join h begins as removed, signed.
func (s *Server) refuseRemoved(ctx context.Context, w http.ResponseWriter, h *hello) {
	key, err := s.identity(ctx)
	if err != nil {
		http.Error(w, "the server's key can't be read", http.StatusInternalServerError)
		return
	}
	s.refuseSigned(w, key, h.nonceW, h.nonceS, h.public, http.StatusGone, outcomeRemoved, msgRemoved)
}

// msgRemoved is what a removed machine is told.
const msgRemoved = "this machine was removed from the server: it may ask to join again"

// refuseSigned refuses an own key's hello or join as removed or unknown,
// signed over the worker's nonce (serverSays): the worker forgets its key,
// or asks again, only on the word of the server it pinned.
func (s *Server) refuseSigned(w http.ResponseWriter, key ed25519.PrivateKey, nonceW, nonceS []byte, machine ed25519.PublicKey, status int, outcome, message string) {
	info := s.info(key)
	refuseAsk(w, status, askRefusal{Error: outcome, Message: message, Nonce: encodeBytes(nonceS), Server: &info,
		Proof: encodeBytes(ed25519.Sign(key, serverSays(nonceW, nonceS, publicOf(key), machine, outcome, info)))})
}

// helloFrom is the hello a join completes, when its proof is the worker's;
// nil, with the refusal written, otherwise.
func (s *Server) helloFrom(ctx context.Context, w http.ResponseWriter, req joinRequest, from string, now time.Time) *hello {
	h := s.hellos.take(req.Hello, from, now)
	if h == nil {
		http.Error(w, "say hello again: that one is unknown, or too old", http.StatusUnauthorized)
		return nil
	}
	key, err := s.identity(ctx)
	if err != nil {
		http.Error(w, "the server's key can't be read", http.StatusInternalServerError)
		return nil
	}
	proof, err := base64.RawURLEncoding.DecodeString(req.Proof)
	bind, err2 := base64.RawURLEncoding.DecodeString(req.BindProof)
	if err != nil || err2 != nil || !h.proves(proof, bind, publicOf(key)) {
		s.wrong.add(from, now)
		s.outside.Warn("worker refused: its proof is not its key's", "worker", req.Name, "from", from)
		http.Error(w, "not a key this server takes", http.StatusUnauthorized)
		return nil
	}
	if h.bind && !s.bind(ctx, w, h.keyID, h.keyName, h.public, from) {
		return nil
	}
	// The key may have been revoked since the hello.
	switch {
	case s.keys.Live(h.keyID):
	case h.own:
		s.refuseSigned(w, key, h.nonceW, h.nonceS, h.public, http.StatusGone, outcomeRemoved, msgRemoved)
		return nil
	default:
		http.Error(w, "not a key this server takes", http.StatusUnauthorized)
		return nil
	}
	return h
}
