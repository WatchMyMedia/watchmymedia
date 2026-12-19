package workers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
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
)

// setupRefusal is a refusal the worker waits out, showing why: not on the
// server's network, reached through a proxy, or too many wrong keys.
type setupRefusal struct{ why askRefusal }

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
func (c *Client) hello(ctx context.Context) (*helloDone, error) {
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
		req.SharedKey = sharedKeyID(sharedHash(shared))
	default:
		return nil, errUnknown
	}
	status, why, err := c.post(ctx, helloPath, req, &h.reply)
	if err != nil {
		return nil, err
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
	if err != nil || !ed25519.Verify(server, transcript(sideServer, h.nonceW, h.nonceS, server, h.mine), proof) {
		return nil, errNotServer
	}
	if shared != "" {
		// The server knows the workers key, which only the server it was
		// made for does.
		kp, err := base64.RawURLEncoding.DecodeString(h.reply.KeyProof)
		if err != nil || !hmac.Equal(sharedProof(sharedHash(shared), transcript(sideServer, h.nonceW, h.nonceS, server, nil)), kp) {
			return nil, errNotServer
		}
	}
	if id != "" && h.reply.Server.ID != id {
		return nil, errNotServer
	}
	c.stMu.Lock()
	defer c.stMu.Unlock()
	if err := c.pinLocked(server); err != nil {
		return nil, err
	}
	if c.server.ID == "" && h.reply.Server.ID != "" {
		c.server.ID = h.reply.Server.ID
		c.saveServerLocked()
	}
	return h, nil
}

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
	msg := transcript(sideWorker, h.nonceW, h.nonceS, h.server, h.mine)
	var proof []byte
	if own != nil {
		proof = ed25519.Sign(own, msg)
	} else {
		proof = sharedProof(sharedHash(shared), msg)
	}
	jr.Hello, jr.Proof = h.reply.Nonce, encodeBytes(proof)
	status, why, err := c.post(ctx, path, jr, out)
	if err != nil {
		return 0, err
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
	case status == http.StatusGone || why.Error == refusedRemoved:
		return fmt.Errorf("%w (%s)", ErrRemoved, why.Message)
	case why.Error == refusedUnknown:
		return errUnknown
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
