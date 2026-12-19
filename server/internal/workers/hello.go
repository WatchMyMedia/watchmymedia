package workers

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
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
// the key it will prove itself with: its own public key, or the ID of a
// shared key (sharedKeyID), never the key.
type helloRequest struct {
	Nonce     string `json:"nonce"`
	PublicKey string `json:"publicKey,omitempty"`
	SharedKey string `json:"sharedKey,omitempty"`
}

// helloReply is the server's half: its nonce, which the join names, and its
// signature over the transcript (proof.go), which the worker checks
// against the server's public key it pinned. For a shared key the server
// also proves it knows the key (KeyProof), which a worker that hasn't
// pinned a key yet checks.
type helloReply struct {
	Nonce    string     `json:"nonce"`
	Server   serverInfo `json:"server"`
	Proof    string     `json:"proof"`
	KeyProof string     `json:"keyProof,omitempty"`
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
	// machine and public are an own key's worker and public key; hash a
	// shared key's.
	machine string
	public  ed25519.PublicKey
	hash    [sha256.Size]byte
	from    string
	at      time.Time
}

// hellos are the joins begun, by the server's nonce.
type hellos struct {
	mu    sync.Mutex
	byKey map[string]*hello
	order []string
}

func (hs *hellos) add(h *hello) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	if hs.byKey == nil {
		hs.byKey = map[string]*hello{}
	}
	for len(hs.order) >= maxHellos {
		delete(hs.byKey, hs.order[0])
		hs.order = hs.order[1:]
	}
	key := encodeBytes(h.nonceS)
	hs.byKey[key] = h
	hs.order = append(hs.order, key)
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
	delete(hs.byKey, nonce)
	for i, k := range hs.order {
		if k == nonce {
			hs.order = append(hs.order[:i], hs.order[i+1:]...)
			break
		}
	}
	if h.from != from || now.Sub(h.at) > helloFor {
		return nil
	}
	return h
}

// proves reports whether proof is the worker's for the hello.
func (h *hello) proves(proof []byte, server ed25519.PublicKey) bool {
	msg := transcript(sideWorker, h.nonceW, h.nonceS, server, h.public)
	if h.public != nil {
		return ed25519.Verify(h.public, msg, proof)
	}
	return hmac.Equal(sharedProof(h.hash, msg), proof)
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
	if err != nil || (req.PublicKey == "") == (req.SharedKey == "") {
		refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, Message: "a hello carries a nonce and one key"})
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
	h := &hello{nonceW: nonceW, nonceS: newNonce(), from: from, at: now}
	reply := helloReply{Nonce: encodeBytes(h.nonceS), Server: s.info(key)}
	if req.PublicKey != "" {
		public, err := decodeKey(req.PublicKey)
		if err != nil {
			refuseAsk(w, http.StatusBadRequest, askRefusal{Error: refusedInvalid, Message: "not a public key"})
			return
		}
		id, machine, ok := s.keys.Own(public)
		switch {
		case !ok && s.keys.Removed(public):
			s.log.Info("worker refused: an admin removed it", "from", from)
			s.refuseSigned(w, key, nonceW, h.nonceS, public, http.StatusGone, outcomeRemoved, msgRemoved)
			return
		case !ok:
			s.refuseSigned(w, key, nonceW, h.nonceS, public, http.StatusNotFound, outcomeUnknown, "this server has not approved this machine")
			return
		}
		h.keyID, h.machine, h.public = id, machine, public
	} else {
		id, hash, ok := s.keys.Shared(req.SharedKey)
		if !ok {
			s.wrong.add(from, now)
			s.log.Warn("worker refused: not a key this server takes", "from", from)
			http.Error(w, "not a key this server takes", http.StatusUnauthorized)
			return
		}
		h.keyID, h.hash = id, hash
		reply.KeyProof = encodeBytes(sharedProof(hash, transcript(sideServer, nonceW, h.nonceS, server, nil)))
	}
	reply.Proof = encodeBytes(ed25519.Sign(key, serverSays(nonceW, h.nonceS, server, h.public, outcomeHello, reply.Server)))
	s.hellos.add(h)
	_ = writeJSON(w, reply)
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
	if err != nil || !h.proves(proof, publicOf(key)) {
		s.wrong.add(from, now)
		s.log.Warn("worker refused: its proof is not its key's", "worker", req.Name, "from", from)
		http.Error(w, "not a key this server takes", http.StatusUnauthorized)
		return nil
	}
	// The key may have been revoked since the hello.
	switch {
	case s.keys.Live(h.keyID):
	case h.public != nil:
		s.refuseSigned(w, key, h.nonceW, h.nonceS, h.public, http.StatusGone, outcomeRemoved, msgRemoved)
		return nil
	default:
		http.Error(w, "not a key this server takes", http.StatusUnauthorized)
		return nil
	}
	return h
}
