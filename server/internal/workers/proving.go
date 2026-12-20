package workers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The worker's side of joining (proof.go): it says hello, checks the
// server's proof against the key it pinned, and sends its own.

var (
	// errUnknown is a server that has no such machine: one waiting for
	// approval asks again; one that joined before takes it as another
	// server (ErrServerChanged).
	errUnknown = errors.New("the server has not approved this machine")
	// errNotServer is a server that failed its proof: not followed.
	errNotServer = errors.New("the server didn't prove it is the one this worker follows")
	// errDuplicate is another copy of this machine's key, joined from
	// another address.
	errDuplicate = errors.New("another copy of this machine is joined to the server")
	// errUnsigned is a removal or unknown machine the server didn't sign,
	// or not over this hello: taken as a server that can't be reached, so
	// nobody at its address can make a worker forget its key.
	errUnsigned = errors.New("the server's answer isn't signed by the server this worker follows")
)

// setupRefusal is a refusal the worker waits out, showing why: not on the
// server's network, reached through a proxy, or too many wrong keys.
type setupRefusal struct{ why askRefusal }

// waitRefusal is a join the server asks to have made again after a while,
// with nothing to show yet (refusedWait).
type waitRefusal struct {
	after time.Duration
	why   string
}

func (r *waitRefusal) Error() string { return r.why }

func (r *setupRefusal) Error() string { return r.why.Error + ": " + r.why.Message }

// helloDone is a hello the server proved itself in.
type helloDone struct {
	nonceW, nonceS []byte
	server, mine   ed25519.PublicKey
	reply          helloReply
}

// hello begins a join: it says hello with a nonce of the worker's, and
// checks the server's proof against the key pinned for it, pinning it the
// first time.
func (c *Client) hello(ctx context.Context) (_ *helloDone, err error) {
	defer func() {
		// A server's new address on trial that proved nothing is not
		// the server: the worker goes back to the one it had, and
		// another key there is no sign its server changed.
		c.stMu.Lock()
		if c.settleAddressLocked(false) && errors.Is(err, ErrServerChanged) {
			err = errNotServer
		}
		c.stMu.Unlock()
	}()
	c.stMu.Lock()
	own, shared, id := c.own, c.shared, c.server.ID
	c.stMu.Unlock()
	h := &helloDone{nonceW: newNonce()}
	req := helloRequest{Nonce: encodeBytes(h.nonceW)}
	switch {
	case own != nil:
		h.mine = publicOf(own)
		req.PublicKey = encodeKey(h.mine)
	case shared != "":
		h.mine = publicOf(sharedPair(shared))
		req.PublicKey, req.SharedKey = encodeKey(h.mine), sharedKeyID(sharedHash(shared))
	default:
		return nil, errUnknown
	}
	status, why, err := c.post(ctx, helloPath, req, &h.reply)
	if err != nil {
		return nil, err
	}
	if own != nil && signs(why) {
		return nil, c.signedRefusal(h.nonceW, h.mine, why)
	}
	if err := c.refusal(status, why); err != nil {
		return nil, err
	}
	server, err := decodeKey(h.reply.Server.PublicKey)
	if err != nil {
		return nil, errNotServer
	}
	h.server = server
	if h.nonceS, err = decodeBytes(h.reply.Nonce, nonceSize); err != nil {
		return nil, errNotServer
	}
	proof, err := base64.RawURLEncoding.DecodeString(h.reply.Proof)
	if err != nil || !ed25519.Verify(server, serverSays(h.nonceW, h.nonceS, server, h.mine, outcomeHello, h.reply.Server), proof) {
		return nil, errNotServer
	}
	if id != "" && h.reply.Server.ID != id {
		return nil, errNotServer
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if err := c.pinLocked(server); err != nil {
		return nil, err
	}
	c.settleAddressLocked(true)
	if c.server.ID == "" && h.reply.Server.ID != "" {
		c.server.ID = h.reply.Server.ID
		c.saveServerLocked()
	}
	c.provedVersionLocked(h.reply.Server.Version)
	return h, nil
}

// signs reports whether why is a refusal the server signs: an own key's
// removal or unknown machine.
func signs(why *askRefusal) bool {
	return why != nil && (why.Error == refusedRemoved || why.Error == refusedUnknown)
}

// signedRefusal is what a removal or unknown machine means, checked
// against the hello it answers (the worker's nonce and public key): acted
// on when the server the worker pinned signed it; another server's, which
// signed it with its own key, is ErrServerChanged; and one signed by
// nobody, or not over this hello, is errUnsigned, as if the server couldn't
// be reached. A worker that pinned no server yet takes an unknown machine
// as it is, since that only has it ask, and never a removal.
func (c *Client) signedRefusal(nonceW []byte, mine ed25519.PublicKey, why *askRefusal) error {
	var server ed25519.PublicKey
	valid := false
	nonceS, err2 := decodeBytes(why.Nonce, nonceSize)
	unknown := errUnknown
	if err2 == nil {
		unknown = &unknownHere{nonceW: nonceW, nonceS: nonceS}
	}
	if why.Server != nil {
		key, err1 := decodeKey(why.Server.PublicKey)
		proof, err3 := base64.RawURLEncoding.DecodeString(why.Proof)
		if err1 == nil && err2 == nil && err3 == nil {
			server = key
			valid = ed25519.Verify(key, serverSays(nonceW, nonceS, key, mine, why.Error, *why.Server), proof)
		}
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	trusted := valid && (bytes.Equal(server, c.pin) || bytes.Equal(server, c.candidate))
	switch {
	case trusted:
		c.settleAddressLocked(true)
		c.provedVersionLocked(why.Server.Version)
	case why.Error == refusedUnknown && (c.pin == nil || c.askingAnew):
		// Asking is all it leads to: a machine not approved yet, or
		// asking a new server once told to.
		return unknown
	case valid && c.pin != nil:
		return ErrServerChanged
	default:
		return fmt.Errorf("%w (%s)", errUnsigned, why.Error)
	}
	if why.Error == refusedRemoved {
		return fmt.Errorf("%w (%s)", ErrRemoved, why.Message)
	}
	return unknown
}

// unknownHere is errUnknown from a hello the server answered: the hello's
// nonces, which the ask that follows names and is signed over
// (askMessage), so the server takes the ask as made just now.
type unknownHere struct{ nonceW, nonceS []byte }

func (u *unknownHere) Error() string { return errUnknown.Error() }

func (u *unknownHere) Is(target error) bool { return target == errUnknown }

// proved says hello, then sends jr to path with the worker's proof over
// the hello: its own key's signature, or its shared key's HMAC. A 2xx
// reply is decoded into out.
func (c *Client) proved(ctx context.Context, path string, jr joinRequest, out any) (int, error) {
	h, err := c.hello(ctx)
	if err != nil {
		return 0, err
	}
	c.stMu.Lock()
	own, shared := c.own, c.shared
	c.stMu.Unlock()
	key := own
	if key == nil {
		key = sharedPair(shared)
	}
	jr.Hello, jr.Proof = h.reply.Nonce, encodeBytes(ed25519.Sign(key, transcript(sideWorker, h.nonceW, h.nonceS, h.server, h.mine)))
	if h.reply.Bind && own == nil {
		// A key made before keys stood for key pairs: this join binds it.
		jr.BindProof = encodeBytes(bindProof(sharedHash(shared), h.nonceW, h.nonceS, h.server, h.mine))
	}
	status, why, err := c.post(ctx, path, jr, out)
	if err != nil {
		return 0, err
	}
	if own != nil && signs(why) {
		return status, c.signedRefusal(h.nonceW, h.mine, why)
	}
	return status, c.refusal(status, why)
}

// post sends v to path on the server as JSON. A 2xx reply is decoded into
// out; any other's refusal is returned.
func (c *Client) post(ctx context.Context, path string, v, out any) (int, *askRefusal, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return 0, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.serverRef().Address+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 == 2 {
		if out != nil && res.StatusCode != http.StatusNoContent {
			if err := json.NewDecoder(io.LimitReader(res.Body, maxReport)).Decode(out); err != nil {
				return 0, nil, fmt.Errorf("the server's answer: %w", err)
			}
		}
		return res.StatusCode, nil, nil
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, maxReport))
	var why askRefusal
	if json.Unmarshal(b, &why) != nil || why.Error == "" {
		why = askRefusal{Message: strings.TrimSpace(string(b))}
	}
	return res.StatusCode, &why, nil
}

// refusal is the error a refused hello, join or leave is.
func (c *Client) refusal(status int, why *askRefusal) error {
	if why == nil {
		return nil
	}
	switch {
	case status == http.StatusGone, signs(why):
		// Signed for an own key, and checked before (signedRefusal); a
		// shared key's server refuses with 401.
		return fmt.Errorf("%w (%s)", errUnsigned, why.Error)
	case why.Error == refusedWait:
		return &waitRefusal{after: max(time.Duration(why.RetryAfter)*time.Second, time.Second), why: why.Message}
	case why.Error == refusedDuplicate:
		c.stMu.Lock()
		c.duplicateFrom = why.DuplicateFrom
		c.stMu.Unlock()
		return fmt.Errorf("%w (%s)", errDuplicate, why.Message)
	case why.Error == refusedNotLocal, why.Error == refusedProxied, why.Error == refusedBusy:
		return &setupRefusal{why: *why}
	case status == http.StatusUnauthorized, status == http.StatusForbidden, why.Error == refusedNameTaken:
		return fmt.Errorf("%w (%s)", ErrRefused, why.Message)
	case status == http.StatusNotFound:
		// A server from before joins were proved both ways.
		return errors.New("the server can't be joined by this version of the worker: update the server")
	}
	return fmt.Errorf("the server answered %d: %s", status, why.Message)
}
