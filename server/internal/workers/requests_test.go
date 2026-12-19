package workers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
)

// macKey is the Mac mini's own key, and mac what it says it is when it
// asks to join.
var (
	macKey, macOwn = NewOwnKey()
	mac            = askRequest{MachineID: "5d41402abc4b2a76b9719d911017c592", PublicKey: encodeKey(publicOf(macOwn)), Name: "Robin's Mac mini", Version: "test",
		Install: InstallMacApp, System: System{OS: "darwin", Arch: "arm64", Model: "Mac16,10", GPU: "Apple M4"}}
)

// withNewKey is req with a key pair of its own: its key, and req.
func withNewKey(req askRequest) (string, askRequest) {
	text, own := NewOwnKey()
	req.PublicKey = encodeKey(publicOf(own))
	return text, req
}

// ask asks the pool's server to let a machine join, and returns the
// reply's status with what it made, or why it refused.
func (p *pool) ask(t *testing.T, req askRequest) (int, askReply, askRefusal) {
	t.Helper()
	body, _ := json.Marshal(req)
	status, b := p.call(t, http.MethodPost, askPath, "", bytes.NewReader(body))
	var made askReply
	var why askRefusal
	if status == http.StatusOK {
		if err := json.Unmarshal(b, &made); err != nil {
			t.Fatal(err)
		}
	} else if err := json.Unmarshal(b, &why); err != nil {
		t.Fatalf("a refusal that is not JSON: %d %s", status, b)
	}
	return status, made, why
}

// askFrom has a machine at addr ask to join, as p.ask does.
func (p *pool) askFrom(t *testing.T, req askRequest, addr string) (int, askReply, askRefusal) {
	t.Helper()
	body, _ := json.Marshal(req)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, askPath, bytes.NewReader(body))
	r.RemoteAddr = addr + ":40000"
	rec := httptest.NewRecorder()
	netguard.Default().Middleware(p.srv).ServeHTTP(rec, r)
	var made askReply
	var why askRefusal
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil {
			t.Fatal(err)
		}
	} else if err := json.Unmarshal(rec.Body.Bytes(), &why); err != nil {
		t.Fatalf("a refusal that is not JSON: %d %s", rec.Code, rec.Body)
	}
	return rec.Code, made, why
}

// answerTo asks for the answer to request id with secret.
func (p *pool) answerTo(t *testing.T, id, secret string) (int, askAnswer) {
	t.Helper()
	status, b := p.call(t, http.MethodGet, askPath+"/"+id, secret, nil)
	var a askAnswer
	if status == http.StatusOK {
		if err := json.Unmarshal(b, &a); err != nil {
			t.Fatal(err)
		}
	}
	return status, a
}

// changes subscribes to the pool's server's events.
func (p *pool) changes(t *testing.T) <-chan events.Event {
	t.Helper()
	bus := events.NewBus()
	p.srv.bus = bus
	ch, cancel := bus.Subscribe()
	t.Cleanup(cancel)
	return ch
}

// nextChange waits for the next workers.changed event, and returns how
// many machines it says are asking.
func nextChange(t *testing.T, ch <-chan events.Event) int {
	t.Helper()
	select {
	case e := <-ch:
		if e.Type != ChangedEvent || e.To == nil || !e.To.Anywhere {
			t.Fatalf("event %+v", e)
		}
		return e.Data.(Changed).Requests
	case <-time.After(10 * time.Second):
		t.Fatal("no workers.changed event")
	}
	return -1
}

// A machine asks, shows its code and holds its request; an admin approves
// it; its held request gets its key, once, and the name it joins as; it
// joins with the key as a worker of its own, listed with how it was
// installed and what it runs on.
func TestAskApproveJoin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	changes := p.changes(t)

	status, made, _ := p.ask(t, mac)
	if status != http.StatusOK || len(made.Code) != codeLength || strings.Trim(made.Code, CodeAlphabet) != "" || made.Secret == "" {
		t.Fatalf("asking: %d %+v", status, made)
	}
	if n := nextChange(t, changes); n != 1 {
		t.Errorf("the event says %d asking", n)
	}
	list := p.srv.Requests()
	if len(list) != 1 || list[0].Code != made.Code || list[0].Name != mac.Name || list[0].Install != InstallMacApp || list[0].System != mac.System ||
		list[0].Address != "127.0.0.1" || !list[0].ExpiresAt.Equal(made.ExpiresAt) || list[0].ExpiresAt.Sub(list[0].AskedAt) != askFor {
		t.Errorf("listed: %+v", list)
	}
	if r, err := p.srv.RequestByCode(strings.ToLower(made.Code)); err != nil || r.ID != made.ID {
		t.Errorf("by code: %+v %v", r, err)
	}
	if _, err := p.srv.RequestByCode("2222"); !errors.Is(err, ErrNoSuchRequest) && made.Code != "2222" {
		t.Errorf("another code: %v", err)
	}

	// The machine waits for its answer while the admin approves it.
	var wg sync.WaitGroup
	var answered askAnswer
	var answerStatus int
	wg.Go(func() { answerStatus, answered = p.answerTo(t, made.ID, made.Secret) })
	name, err := p.srv.Approve(ctx, made.ID, made.Code)
	if err != nil || name != mac.Name {
		t.Fatalf("approving: %q %v", name, err)
	}
	wg.Wait()
	if answerStatus != http.StatusOK || answered.State != answerApproved || answered.Name != mac.Name {
		t.Fatalf("the answer: %d %+v", answerStatus, answered)
	}
	if n := nextChange(t, changes); n != 0 {
		t.Errorf("approved, the event says %d asking", n)
	}
	if status, _ := p.answerTo(t, made.ID, made.Secret); status != http.StatusNotFound {
		t.Errorf("the key given twice: %d", status)
	}
	if _, err := p.srv.Approve(ctx, made.ID, made.Code); !errors.Is(err, ErrNoSuchRequest) {
		t.Errorf("approved twice: %v", err)
	}
	if len(p.srv.Requests()) != 0 {
		t.Error("still asking once approved")
	}

	// Listed before it joins, with its own key, which isn't among the
	// keys an admin made.
	if w := p.worker(t, mac.Name); w.State != StateNotAnswering || !w.OwnKey || w.Install != InstallMacApp || w.System == nil || *w.System != mac.System {
		t.Errorf("approved, before joining: %+v", w)
	}
	keys, err := p.srv.Keys(ctx)
	if err != nil || len(keys) != 2 || keys[1].Machine != mac.Name {
		t.Errorf("keys: %+v %v", keys, err)
	}

	// It joins with its key, under whatever name it sends: the key's.
	sys := mac.System
	status, token := p.joinAs(t, joinRequest{Key: macKey, Name: "another name", Version: "test", Install: InstallMacApp, System: &sys}, nvenc)
	if status != http.StatusOK || token == "" {
		t.Fatalf("joining with its key: %d", status)
	}
	if w := p.worker(t, mac.Name); !w.Joined || !w.OwnKey || w.State != StateReady {
		t.Errorf("joined: %+v", w)
	}
	if w := p.worker(t, "another name"); w.Joined {
		t.Error("joined under the name it sent")
	}
}

// Requests are refused from outside the local network, from another
// version, past five waiting, from a machine turned away a minute ago and
// with a name a worker can't have; a machine asking again replaces its
// request; an answer is given only with the request's secret.
func TestAskRefusals(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)

	srv, err := NewServer(context.Background(), Options{Version: "test"}) // no guard in front: not known to be local
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	body, _ := json.Marshal(mac)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, askPath, bytes.NewReader(body)))
	var why askRefusal
	if err := json.Unmarshal(rec.Body.Bytes(), &why); rec.Code != http.StatusForbidden || err != nil || why.Error != refusedNotLocal {
		t.Errorf("from outside: %d %s", rec.Code, rec.Body)
	}

	old := mac
	old.Version = "0.9"
	if status, _, why := p.ask(t, old); status != http.StatusConflict || why.Error != refusedVersion || why.ServerVersion != "test" {
		t.Errorf("another version: %d %+v", status, why)
	}
	// A release build is stamped with its tag: the same version either way.
	p.srv.version = "v3.4.0"
	stamped := mac
	stamped.Version = "3.4.0"
	if status, made, why := p.ask(t, stamped); status != http.StatusOK {
		t.Errorf("a version stamped on one side: %d %+v", status, why)
	} else {
		p.call(t, http.MethodDelete, askPath+"/"+made.ID, made.Secret, nil)
	}
	stamped.Version = "v3.3.0"
	if status, _, why := p.ask(t, stamped); status != http.StatusConflict || why.Error != refusedVersion {
		t.Errorf("another version, stamped: %d %+v", status, why)
	}
	p.srv.version = "test"
	if wk := (&worker{s: &Server{version: "v3.4.0"}, version: "3.4.0", caps: x264}); wk.state() == StateNeedsUpdate {
		t.Error("a joined worker of the same version stamped on one side needs updating")
	} else if wk.version = "3.3.0"; wk.state() != StateNeedsUpdate {
		t.Error("a joined worker of another version doesn't need updating")
	}
	bad := mac
	bad.Name = "requests"
	if status, _, why := p.ask(t, bad); status != http.StatusBadRequest || why.Error != refusedInvalid {
		t.Errorf("a name a worker can't have: %d %+v", status, why)
	}

	// The same machine asking again replaces its request.
	_, first, _ := p.ask(t, mac)
	_, again, _ := p.ask(t, mac)
	if list := p.srv.Requests(); len(list) != 1 || list[0].ID != again.ID {
		t.Errorf("asked again: %+v", list)
	}
	if status, _ := p.answerTo(t, first.ID, first.Secret); status != http.StatusNotFound {
		t.Errorf("the request it replaced: %d", status)
	}
	if status, _ := p.answerTo(t, again.ID, first.Secret); status != http.StatusUnauthorized {
		t.Errorf("another request's secret: %d", status)
	}
	if status, _ := p.answerTo(t, again.ID, ""); status != http.StatusUnauthorized {
		t.Errorf("no secret: %d", status)
	}
	if status, _ := p.answerTo(t, "nope", again.Secret); status != http.StatusNotFound {
		t.Errorf("no such request: %d", status)
	}

	// A machine asking from another address replaces its request. Two
	// machines may ask from one address (an app beside its service, a
	// container on the host's network), each keeping its code; a third
	// replaces the older, so one address can't take every place.
	_, moved := withNewKey(mac)
	moved.MachineID = "a1"
	if status, _, _ := p.askFrom(t, moved, "192.168.77.50"); status != http.StatusOK {
		t.Fatalf("asking from 192.0.2.50: %d", status)
	}
	moved.Name = "moved"
	if status, made, _ := p.askFrom(t, moved, "192.168.77.51"); status != http.StatusOK || len(p.srv.Requests()) != 2 {
		t.Errorf("the same machine from another address: %d %+v", status, p.srv.Requests())
	} else if p.srv.Requests()[1].ID != made.ID {
		t.Errorf("the request it replaced is left: %+v", p.srv.Requests())
	}
	_, moved = withNewKey(moved)
	moved.MachineID, moved.Name = "a2", "another"
	if status, _, _ := p.askFrom(t, moved, "192.168.77.51"); status != http.StatusOK || len(p.srv.Requests()) != 3 || p.srv.Requests()[2].MachineID != "a2" {
		t.Errorf("another machine from the same address: %d %+v", status, p.srv.Requests())
	}
	_, moved = withNewKey(moved)
	moved.MachineID, moved.Name = "a3", "third"
	if status, _, _ := p.askFrom(t, moved, "192.168.77.51"); status != http.StatusOK || len(p.srv.Requests()) != 3 ||
		p.srv.Requests()[1].MachineID != "a2" || p.srv.Requests()[2].MachineID != "a3" {
		t.Errorf("a third machine from the same address: %d %+v", status, p.srv.Requests())
	}
	spaced := mac
	spaced.MachineID = "a b"
	if status, _, why := p.askFrom(t, spaced, "192.168.77.52"); status != http.StatusBadRequest || why.Error != refusedInvalid {
		t.Errorf("a machine ID with a space: %d %+v", status, why)
	}

	// Five wait at most, each with a code of its own.
	codes := map[string]bool{again.Code: true, p.srv.Requests()[1].Code: true, p.srv.Requests()[2].Code: true}
	for i, name := range []string{"d", "e"} {
		_, m := withNewKey(mac)
		m.Name, m.MachineID = name, "m"+name
		status, made, _ := p.askFrom(t, m, "192.168.77."+strconv.Itoa(60+i))
		if status != http.StatusOK || codes[made.Code] {
			t.Fatalf("asking as %s: %d %+v", name, status, made)
		}
		codes[made.Code] = true
	}
	_, sixth := withNewKey(mac)
	sixth.Name, sixth.MachineID = "f", "mf"
	if status, _, why := p.askFrom(t, sixth, "192.168.77.70"); status != http.StatusTooManyRequests || why.Error != refusedBusy || why.RetryAfter < 1 || why.RetryAfter > int(askFor/time.Second) {
		t.Errorf("a sixth: %d %+v", status, why)
	}

	// Turned away, it is told so, and neither the machine nor its address
	// may ask again for a day.
	var wg sync.WaitGroup
	var answered askAnswer
	wg.Go(func() { _, answered = p.answerTo(t, again.ID, again.Secret) })
	if err := p.srv.TurnAway(again.ID); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if day := int(askAgainAfter / time.Second); answered.State != answerTurnedAway || answered.RetryAfter < day-60 || answered.RetryAfter > day {
		t.Errorf("turned away: %+v", answered)
	}
	if err := p.srv.TurnAway(again.ID); !errors.Is(err, ErrNoSuchRequest) {
		t.Errorf("turned away twice: %v", err)
	}
	if _, err := p.srv.Approve(context.Background(), again.ID, again.Code); !errors.Is(err, ErrNoSuchRequest) {
		t.Errorf("approved once turned away: %v", err)
	}
	if status, _, why := p.ask(t, sixth); status != http.StatusTooManyRequests || why.Error != refusedTurnedAway {
		t.Errorf("asking from its address a moment after: %d %+v", status, why)
	}
	elsewhere := mac
	elsewhere.Name = "f"
	if status, _, why := p.askFrom(t, elsewhere, "192.168.77.80"); status != http.StatusTooManyRequests || why.Error != refusedTurnedAway {
		t.Errorf("the machine asking from another address a moment after: %d %+v", status, why)
	}
}

// A request no one answers lapses after ten minutes: its held answer says
// so, it leaves the list, and admins' pages are told.
func TestAskExpires(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		bus := events.NewBus()
		ch, cancel := bus.Subscribe()
		defer cancel()
		srv, err := NewServer(context.Background(), Options{Version: "test", Bus: bus, Local: func(*http.Request) bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		defer srv.Close()
		serve := func(method, path, token string, body []byte) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(context.Background(), method, path, bytes.NewReader(body))
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			return rec
		}
		body, _ := json.Marshal(mac)
		rec := serve(http.MethodPost, askPath, "", body)
		var made askReply
		if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("asking: %d %s", rec.Code, rec.Body)
		}
		<-ch
		start := time.Now()
		// Held for pollWait, the answer is still waiting.
		rec = serve(http.MethodGet, askPath+"/"+made.ID, made.Secret, nil)
		var a askAnswer
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil || a.State != answerWaiting || time.Since(start) != pollWait {
			t.Errorf("held: %d %s after %v", rec.Code, rec.Body, time.Since(start))
		}
		time.Sleep(askFor - pollWait - 10*time.Second)
		// Held when it lapses, it is told at once.
		rec = serve(http.MethodGet, askPath+"/"+made.ID, made.Secret, nil)
		var why askRefusal
		if err := json.Unmarshal(rec.Body.Bytes(), &why); err != nil || rec.Code != http.StatusNotFound || why.Error != refusedExpired || time.Since(start) != askFor {
			t.Errorf("lapsed: %d %s after %v", rec.Code, rec.Body, time.Since(start))
		}
		if len(srv.Requests()) != 0 {
			t.Error("listed once lapsed")
		}
		if e := <-ch; e.Type != ChangedEvent || e.Data.(Changed).Requests != 0 {
			t.Errorf("event %+v", e)
		}
	})
}

// Removing a worker with a key of its own revokes the key and cuts it off
// at once, even while it is joined: it is told it was removed, and asks
// again to come back.
func TestRemoveRevokesOwnKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	key := p.approved(t, mac)
	status, token := p.joinAs(t, joinRequest{Key: key, Name: mac.Name, Version: "test"}, nvenc)
	if status != http.StatusOK {
		t.Fatal(status)
	}
	if err := p.srv.Forget(ctx, mac.Name); err != nil {
		t.Fatalf("removing it while it is joined: %v", err)
	}
	if status, _ := p.call(t, http.MethodGet, Prefix+"/orders", token, nil); status != http.StatusUnauthorized {
		t.Errorf("its connection once removed: %d", status)
	}
	if status, _ := p.joinAs(t, joinRequest{Key: key, Name: mac.Name, Version: "test"}, nvenc); status != http.StatusGone {
		t.Errorf("joining with its revoked key: %d", status)
	}
	if w := p.worker(t, mac.Name); w.FirstSeen != (time.Time{}) {
		t.Errorf("still listed: %+v", w)
	}
	// A worker joined with a key an admin made is still refused.
	if status, _ := p.joinBy(t, testKey, "node-a"); status != http.StatusOK {
		t.Fatal(status)
	}
	if err := p.srv.Forget(ctx, "node-a"); !errors.Is(err, ErrWorkerJoined) {
		t.Errorf("removing a joined worker with a shared key: %v", err)
	}
}

// approved has a machine ask and an admin approve it, and returns its key.
func (p *pool) approved(t *testing.T, req askRequest) string {
	t.Helper()
	key, req := withNewKey(req)
	status, made, why := p.ask(t, req)
	if status != http.StatusOK {
		t.Fatalf("asking: %d %+v", status, why)
	}
	if _, err := p.srv.Approve(context.Background(), made.ID, made.Code); err != nil {
		t.Fatal(err)
	}
	status, a := p.answerTo(t, made.ID, made.Secret)
	if status != http.StatusOK || a.State != answerApproved {
		t.Fatalf("the answer: %d %+v", status, a)
	}
	return key
}

// A second machine asking under a name a worker has joins under another.
func TestApproveGivesAFreeName(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	if status, _ := p.joinBy(t, testKey, mac.Name); status != http.StatusOK {
		t.Fatal(status)
	}
	_, made, _ := p.ask(t, mac)
	name, err := p.srv.Approve(context.Background(), made.ID, made.Code)
	if err != nil || name != mac.Name+" 2" {
		t.Errorf("approved as %q: %v", name, err)
	}
	if _, a := p.answerTo(t, made.ID, made.Secret); a.Name != name {
		t.Errorf("told it joins as %q", a.Name)
	}
}

// orders asks for orders with token, and returns them.
func (p *pool) orders(t *testing.T, token string) orders {
	t.Helper()
	status, b := p.call(t, http.MethodGet, Prefix+"/orders", token, nil)
	var o orders
	if err := json.Unmarshal(b, &o); status != http.StatusOK || err != nil {
		t.Fatalf("orders: %d %s", status, b)
	}
	return o
}

// changeSettings posts the machine's own change to its settings.
func (p *pool) changeSettings(t *testing.T, token string, ch SettingsChange) (int, Settings) {
	t.Helper()
	body, _ := json.Marshal(ch)
	status, b := p.call(t, http.MethodPost, Prefix+"/settings", token, bytes.NewReader(body))
	var set Settings
	if status == http.StatusOK {
		if err := json.Unmarshal(b, &set); err != nil {
			t.Fatal(err)
		}
	}
	return status, set
}

// The name, Take new plays and Plays at once change on either side: an
// admin's change reaches the worker with its next orders at once, and
// the machine's comes in its settings. When both change one at once, the
// admin's stays.
func TestSettingsFromEitherSide(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newServer(t, "ffmpeg", x264)
	key := p.approved(t, mac)
	status, reply := p.joinWith(t, joinRequest{Key: key, Name: mac.Name, Version: "test"})
	if status != http.StatusOK || reply.Settings == nil || reply.Settings.Name != mac.Name || reply.Settings.Paused {
		t.Fatalf("joining: %d %+v", status, reply.Settings)
	}
	token := reply.Token

	// From the server's page: the held request is answered at once.
	if err := p.srv.SetPaused(ctx, mac.Name, true); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if o := p.orders(t, token); o.Settings == nil || !o.Settings.Paused || time.Since(start) > pollWait/2 {
		t.Errorf("paused on the server: %+v after %v", o.Settings, time.Since(start))
	}

	// From the machine.
	status, set := p.changeSettings(t, token, SettingsChange{Paused: new(false), MaxPlays: new(3), Name: new("Studio mini")})
	if status != http.StatusOK || set != (Settings{Paused: false, MaxPlays: 3, Name: "Studio mini"}) {
		t.Fatalf("changed on the machine: %d %+v", status, set)
	}
	if w := p.worker(t, "Studio mini"); !w.Joined || w.Paused || w.MaxPlays == nil || *w.MaxPlays != 3 || w.Limit != 3 || !w.OwnKey {
		t.Errorf("renamed on the machine: %+v", w)
	}
	if w := p.worker(t, mac.Name); w.Joined || !w.FirstSeen.IsZero() {
		t.Errorf("its old name: %+v", w)
	}

	// Both at once: the admin's limit, not yet sent, stays.
	if err := p.srv.SetLimit(ctx, "Studio mini", new(5)); err != nil {
		t.Fatal(err)
	}
	if _, set := p.changeSettings(t, token, SettingsChange{MaxPlays: new(2), Paused: new(true)}); set.MaxPlays != 5 || !set.Paused {
		t.Errorf("both at once: %+v", set)
	}
	if o := p.orders(t, token); o.Settings.MaxPlays != 5 {
		t.Errorf("the admin's limit sent: %+v", o.Settings)
	}
	if _, set := p.changeSettings(t, token, SettingsChange{MaxPlays: new(2)}); set.MaxPlays != 2 {
		t.Errorf("once sent, the machine's change: %+v", set)
	}

	// Renamed on the server, it is told; a name another worker has is
	// refused either way.
	if err := p.srv.Rename(ctx, "Studio mini", "Den mini"); err != nil {
		t.Fatal(err)
	}
	if o := p.orders(t, token); o.Settings.Name != "Den mini" {
		t.Errorf("renamed on the server: %+v", o.Settings)
	}
	if status, _ := p.joinBy(t, testKey, "node-a"); status != http.StatusOK {
		t.Fatal(status)
	}
	if status, _ := p.changeSettings(t, token, SettingsChange{Name: new("node-a")}); status != http.StatusConflict {
		t.Errorf("a name another has, from the machine: %d", status)
	}
	if err := p.srv.Rename(ctx, "Den mini", "node-a"); !errors.Is(err, ErrNameTaken) {
		t.Errorf("a name another has, on the server: %v", err)
	}
	if status, _ := p.changeSettings(t, token, SettingsChange{MaxPlays: new(99)}); status != http.StatusUnprocessableEntity {
		t.Errorf("too many plays: %d", status)
	}
	if status, _ := p.changeSettings(t, "nope", SettingsChange{}); status != http.StatusUnauthorized {
		t.Errorf("no connection: %d", status)
	}

	// Away while renamed, it joins under the server's name, with its key.
	if err := p.srv.Rename(ctx, "Den mini", "Hall mini"); err != nil {
		t.Fatal(err)
	}
	p.call(t, http.MethodPost, Prefix+"/leave", token, nil)
	if status, reply := p.joinWith(t, joinRequest{Key: key, Name: "Den mini", Version: "test"}); status != http.StatusOK || reply.Settings == nil || reply.Settings.Name != "Hall mini" {
		t.Errorf("joining after a rename: %d %+v", status, reply.Settings)
	}
}

// joinWith joins as req says, converting on a GPU, and returns the reply.
func (p *pool) joinWith(t *testing.T, req joinRequest) (int, joinReply) {
	t.Helper()
	var err error
	if req.Capabilities, err = playback.MarshalCapabilities(nvenc); err != nil {
		t.Fatal(err)
	}
	status, b := p.proveTo(t, Prefix+"/join", req)
	var reply joinReply
	_ = json.Unmarshal(b, &reply)
	return status, reply
}

// A machine's own worker stays listed when it isn't seen for a week, as a
// machine away comes back with its key; another worker leaves the list.
func TestOwnKeysStayListed(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	p.approved(t, mac)
	if status, _ := p.joinBy(t, testKey, "node-a"); status != http.StatusOK {
		t.Fatal(status)
	}
	p.srv.mu.Lock()
	for _, wk := range p.srv.workers {
		p.srv.dropLocked(wk, "test")
	}
	p.srv.mu.Unlock()
	p.srv.now = func() time.Time { return time.Now().Add(goneFor + time.Hour) }
	list, err := p.srv.Workers(context.Background())
	if err != nil || len(list) != 1 || list[0].Name != mac.Name {
		t.Errorf("a week on: %+v %v", list, err)
	}
}

// A worker that leaves for good is taken off the list, and its own key
// revoked; one on a shared key is taken off the list and may come back.
func TestWorkerRemovesItself(t *testing.T) {
	t.Parallel()
	p := newServer(t, "ffmpeg", x264)
	key := p.approved(t, mac)
	status, reply := p.joinWith(t, joinRequest{Key: key, Name: mac.Name, Version: "test"})
	if status != http.StatusOK || reply.Version != "test" {
		t.Fatalf("joining: %d %+v", status, reply)
	}
	if status, _ := p.call(t, http.MethodPost, Prefix+"/remove", "", nil); status != http.StatusUnauthorized {
		t.Errorf("removing with no connection: %d", status)
	}
	if status, _ := p.call(t, http.MethodPost, Prefix+"/remove", reply.Token, nil); status != http.StatusNoContent {
		t.Fatalf("removing itself: %d", status)
	}
	if w := p.worker(t, mac.Name); !w.FirstSeen.IsZero() {
		t.Errorf("still listed: %+v", w)
	}
	if status, _ := p.joinWith(t, joinRequest{Key: key, Name: mac.Name, Version: "test"}); status != http.StatusGone {
		t.Errorf("joining with its key once removed: %d", status)
	}
	_, token := p.joinBy(t, testKey, "node-a")
	if status, _ := p.call(t, http.MethodPost, Prefix+"/remove", token, nil); status != http.StatusNoContent {
		t.Fatalf("removing a worker on a shared key: %d", status)
	}
	if w := p.worker(t, "node-a"); !w.FirstSeen.IsZero() {
		t.Errorf("still listed: %+v", w)
	}
	if status, _ := p.joinBy(t, testKey, "node-a"); status != http.StatusOK {
		t.Errorf("joining again with the shared key: %d", status)
	}
}

// IPv6 addresses are counted and turned away by their /64, which a machine
// has whole and takes new addresses in as it likes: otherwise it could ask
// again, or try key after key, from a fresh address each time.
func TestAddressGroups(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]string{
		"192.168.77.10":                  "192.168.77.10",
		"::ffff:192.168.77.10":           "::ffff:192.168.77.10",
		"2001:db8:1:2:aaaa:bbbb:cccc:10": "2001:db8:1:2::/64",
		"2001:db8:1:2::99":               "2001:db8:1:2::/64",
		"fe80::1%en0":                    "fe80::/64",
		"not an address":                 "not an address",
	} {
		if got := addrGroup(addr); got != want {
			t.Errorf("%s: %s, want %s", addr, got, want)
		}
	}
	now := time.Now()
	var w wrongKeys
	for i := range maxWrongKeys {
		w.add(fmt.Sprintf("2001:db8:1:2::%x", i+1), now)
	}
	if w.wait("2001:db8:1:2::ffff", now) == 0 || w.wait("2001:db8:1:3::1", now) != 0 {
		t.Error("wrong keys aren't counted by /64")
	}
	a := &pending{Address: "2001:db8:1:2::10"}
	b := &pending{Address: "2001:db8:1:2::77"}
	if !b.replaces(a) || !slices.Equal(a.coolingKeys(), b.coolingKeys()) {
		t.Errorf("two addresses in one /64: %v %v", a.coolingKeys(), b.coolingKeys())
	}
}

// A page is on the machine that asks only at its very address: two
// loopback addresses are the server's own machine, and an IPv6 address in
// the same /64, which every machine at home shares, is another machine.
func TestSameAddress(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		request, caller string
		want            bool
	}{
		{"192.168.77.10", "192.168.77.10", true},
		{"192.168.77.10", "::ffff:192.168.77.10", true},
		{"127.0.0.1", "::1", true},
		{"fe80::1%en0", "fe80::1", true},
		{"192.168.77.10", "192.168.77.11", false},
		{"2001:db8:1:2::10", "2001:db8:1:2::11", false},
		{"192.168.77.10", "", false},
		{"", "", false},
	} {
		if got := SameAddress(tc.request, tc.caller); got != tc.want {
			t.Errorf("%q and %q: %v", tc.request, tc.caller, got)
		}
	}
}
