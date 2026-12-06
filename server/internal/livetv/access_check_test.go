package livetv

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/livetv/hdhomerun"
	"watchmymedia/server/internal/livetv/hdhomerun/hdhrtest"
	"watchmymedia/server/internal/settings"
)

// A player that drops a request while its session's access is checked
// (hls.js aborting a playlist load, a page left during a channel change)
// cancels the check's reads. That says nothing about access: the session
// plays on, and the request gets an error that says to try again.
func TestLiveDroppedRequestKeepsSession(t *testing.T) {
	t.Parallel()
	e := newLiveTest(t, true, 2)
	m := e.manager
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	v, err := m.Start(ctx, e.owner, e.channels[0].ID, "480", "dropped", "Browser")
	if err != nil {
		t.Fatal(err)
	}
	if v, err = m.WaitReady(ctx, e.owner, v.ID); err != nil || v.State != "playing" {
		t.Fatalf("ready=%+v err=%v", v, err)
	}
	dropped, drop := context.WithCancel(ctx)
	drop()
	if f, err := m.Media(dropped, e.owner, v.ID, "live.m3u8"); !errors.Is(err, ErrAccessCheck) || errors.Is(err, ErrDisabled) {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("dropped playlist: %v", err)
	}
	if _, err := m.Status(dropped, e.owner, v.ID); !errors.Is(err, ErrAccessCheck) {
		t.Fatalf("dropped status: %v", err)
	}
	if _, err := m.Heartbeat(dropped, e.owner, v.ID, false, true); !errors.Is(err, ErrAccessCheck) {
		t.Fatalf("dropped heartbeat: %v", err)
	}
	if v, err = m.Status(ctx, e.owner, v.ID); err != nil || v.State != "playing" || v.Reason != "" {
		t.Fatalf("after dropped requests: %+v %v", v, err)
	}
	f, err := m.Media(ctx, e.owner, v.ID, "live.m3u8")
	if err != nil {
		t.Fatalf("playlist after dropped requests: %v", err)
	}
	_ = f.Close()
	if n, _, _ := e.tuner.Counts(); n != 1 {
		t.Fatalf("tuner streams = %d, want 1", n)
	}
}

// Reads that fail, on a request or in the sweep, keep the session playing,
// whichever of the checks they belong to.
func TestLiveFailedAccessCheckKeepsSession(t *testing.T) {
	t.Parallel()
	broken := func(c *accessCheck, query string) {
		c.db.failing(query, func(ctx context.Context) *sql.Row {
			return c.db.DB.QueryRowContext(ctx, "SELECT value FROM no_such_table")
		})
	}
	for _, tc := range []struct {
		name string
		// fail makes a read fail; cancel ends the request's context.
		fail      func(c *accessCheck, cancel context.CancelFunc)
		onRequest bool
	}{
		{name: "sign-in", fail: func(c *accessCheck, _ context.CancelFunc) {
			c.validate(func() (Owner, error) { return Owner{}, errors.New("database is locked") })
		}},
		{name: "household switch", fail: func(c *accessCheck, _ context.CancelFunc) { broken(c, "FROM settings") }},
		{name: "tuner", fail: func(c *accessCheck, _ context.CancelFunc) { broken(c, "FROM live_tv_sources") }},
		{name: "channel", fail: func(c *accessCheck, _ context.CancelFunc) { broken(c, "FROM live_tv_channels") }},
		// A read its context cut short that came back as no row, as though
		// the channel had gone.
		{name: "channel cut short", onRequest: true, fail: func(c *accessCheck, cancel context.CancelFunc) {
			c.db.failing("FROM live_tv_channels", func(context.Context) *sql.Row {
				cancel()
				return c.db.DB.QueryRowContext(context.Background(), "SELECT value FROM settings WHERE 0")
			})
		}},
	} {
		for _, caller := range accessCallers {
			if tc.onRequest && caller.name == "sweep" {
				continue
			}
			t.Run(tc.name+"/"+caller.name, func(t *testing.T) {
				t.Parallel()
				c := newAccessCheck(t)
				s := c.playing(t)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				tc.fail(c, cancel)
				err := caller.call(ctx, c, s)
				if caller.name != "sweep" && (!errors.Is(err, ErrAccessCheck) || errors.Is(err, ErrDisabled)) {
					t.Fatalf("err = %v, want the check that couldn't be made", err)
				}
				if state, reason := c.state(s); state != "playing" || reason != "" || s.ctx.Err() != nil {
					t.Fatalf("session %s (%s), want it playing", state, reason)
				}
			})
		}
	}
}

// What the checks answer still revokes, on a request and in the sweep.
func TestLiveAccessRevocations(t *testing.T) {
	t.Parallel()
	exec := func(t *testing.T, c *accessCheck, query string, args ...any) {
		t.Helper()
		if _, err := c.db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		// change revokes; it may return the request's context.
		change    func(t *testing.T, c *accessCheck, ctx context.Context) context.Context
		onRequest bool
	}{
		{name: "signed out", change: func(_ *testing.T, c *accessCheck, ctx context.Context) context.Context {
			c.validate(func() (Owner, error) { return Owner{}, ErrSignedOut })
			return ctx
		}},
		{name: "another person", change: func(_ *testing.T, c *accessCheck, ctx context.Context) context.Context {
			c.validate(func() (Owner, error) {
				return Owner{UserID: c.owner.UserID + 1, SignInID: c.owner.SignInID, Admin: true}, nil
			})
			return ctx
		}},
		{name: "household switch off", change: func(t *testing.T, c *accessCheck, ctx context.Context) context.Context {
			if err := c.store.Set(t.Context(), AccessKey, "none"); err != nil {
				t.Fatal(err)
			}
			return ctx
		}},
		{name: "admins only", change: func(_ *testing.T, c *accessCheck, ctx context.Context) context.Context {
			c.validate(func() (Owner, error) { o := c.owner; o.Admin = false; return o, nil })
			return ctx
		}},
		{name: "person's switch off", onRequest: true, change: func(_ *testing.T, c *accessCheck, ctx context.Context) context.Context {
			return access.WithViewer(ctx, access.Preview(c.owner.UserID, &access.Limits{AllFolders: true}, &access.Library{}))
		}},
		{name: "tuner off", change: func(t *testing.T, c *accessCheck, ctx context.Context) context.Context {
			exec(t, c, "UPDATE live_tv_sources SET enabled = 0 WHERE id = ?", c.channel.SourceID)
			return ctx
		}},
		{name: "tuner removed", change: func(t *testing.T, c *accessCheck, ctx context.Context) context.Context {
			exec(t, c, "DELETE FROM live_tv_sources WHERE id = ?", c.channel.SourceID)
			return ctx
		}},
		{name: "tuner moved", change: func(t *testing.T, c *accessCheck, ctx context.Context) context.Context {
			exec(t, c, "UPDATE live_tv_sources SET address = 'elsewhere.test' WHERE id = ?", c.channel.SourceID)
			return ctx
		}},
		{name: "tuner replaced", change: func(t *testing.T, c *accessCheck, ctx context.Context) context.Context {
			exec(t, c, "UPDATE live_tv_sources SET device_id = 'FFFFFFFF' WHERE id = ?", c.channel.SourceID)
			return ctx
		}},
		{name: "channel off", change: func(t *testing.T, c *accessCheck, ctx context.Context) context.Context {
			exec(t, c, "UPDATE live_tv_channels SET enabled = 0 WHERE id = ?", c.channel.ID)
			return ctx
		}},
		{name: "channel protected", change: func(t *testing.T, c *accessCheck, ctx context.Context) context.Context {
			exec(t, c, "UPDATE live_tv_channels SET protected = 1 WHERE id = ?", c.channel.ID)
			return ctx
		}},
	} {
		for _, caller := range accessCallers {
			if tc.onRequest && caller.name == "sweep" {
				continue
			}
			t.Run(tc.name+"/"+caller.name, func(t *testing.T) {
				t.Parallel()
				c := newAccessCheck(t)
				s := c.playing(t)
				if err := caller.call(t.Context(), c, s); err != nil {
					t.Fatalf("before the change: %v", err)
				}
				ctx := tc.change(t, c, t.Context())
				err := caller.call(ctx, c, s)
				if caller.name != "sweep" && !errors.Is(err, ErrDisabled) {
					t.Fatalf("err = %v, want %v", err, ErrDisabled)
				}
				if state, reason := c.state(s); state != "stopping" || reason != "access_revoked" || s.ctx.Err() == nil {
					t.Fatalf("session %s (%s), want it stopped for access", state, reason)
				}
			})
		}
	}
}

// accessCallers are the three places a playing session's access is checked.
var accessCallers = []struct {
	name string
	call func(context.Context, *accessCheck, *session) error
}{
	{"status", func(ctx context.Context, c *accessCheck, s *session) error {
		_, err := c.m.Status(ctx, c.owner, s.view.ID)
		return err
	}},
	{"media", func(ctx context.Context, c *accessCheck, s *session) error {
		f, err := c.m.Media(ctx, c.owner, s.view.ID, "live.m3u8")
		if f != nil {
			_ = f.Close()
		}
		return err
	}},
	{"sweep", func(_ context.Context, c *accessCheck, _ *session) error {
		c.m.sweep(time.Now())
		return nil
	}},
}

// accessCheck is a tuner and its channels with sessions that play without
// a tuner stream or an encoder, for checks of access alone.
type accessCheck struct {
	m       *Sessions
	db      *failingDB
	store   *settings.Store
	owner   Owner
	channel Channel
	source  db.LiveTvSource
	// signIn is what Validate answers; nil is the owner.
	signIn atomic.Pointer[func() (Owner, error)]
}

func newAccessCheck(t *testing.T) *accessCheck {
	t.Helper()
	conn, _ := dbtest.Open(t)
	c := &accessCheck{db: &failingDB{DB: conn}, owner: Owner{UserID: 1, SignInID: "signin-1", Name: "Viewer", Admin: true}}
	q := db.New(c.db)
	c.store = settings.New(q)
	server := httptest.NewServer(hdhrtest.New(nil))
	t.Cleanup(server.Close)
	service := New(q, c.store, func(a string) (*hdhomerun.Client, error) { return hdhomerun.New(a, hdhrtest.Transport(server.URL)) })
	if _, err := service.Add(t.Context(), "tuner.test", ""); err != nil {
		t.Fatal(err)
	}
	channels, err := service.Channels(t.Context(), true)
	if err != nil || len(channels) == 0 {
		t.Fatalf("channels: %v %v", channels, err)
	}
	c.channel = channels[0]
	if c.source, err = q.GetLiveSource(t.Context(), c.channel.SourceID); err != nil {
		t.Fatal(err)
	}
	c.m = NewSessions(service, nil, SessionOptions{Dir: t.TempDir(), Validate: func(context.Context, string) (Owner, error) {
		if f := c.signIn.Load(); f != nil {
			return (*f)()
		}
		return c.owner, nil
	}})
	t.Cleanup(c.m.Close)
	return c
}

func (c *accessCheck) validate(f func() (Owner, error)) { c.signIn.Store(&f) }

// playing adds a session that is playing c's channel. Nothing runs it, so
// its done is closed from the start and Close doesn't wait for it.
func (c *accessCheck) playing(t *testing.T) *session {
	t.Helper()
	ctx, cancel := context.WithCancel(c.m.ctx)
	done := make(chan struct{})
	close(done)
	now := time.Now()
	s := &session{owner: c.owner, requestID: "request", sourceID: c.source.ID, address: c.source.Address, deviceID: c.source.DeviceID,
		path: "/auto/v" + c.channel.Number, ctx: ctx, cancel: cancel, done: done, ready: make(chan struct{}), interactedAt: now,
		playlist: []byte("#EXTM3U\n"),
		view:     SessionView{ID: newID(), Channel: c.channel, State: "playing", Quality: "480", UserID: c.owner.UserID, StartedAt: now, LastSeenAt: now}}
	c.m.mu.Lock()
	c.m.items[s.view.ID] = s
	c.m.mu.Unlock()
	return s
}

func (c *accessCheck) state(s *session) (string, string) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	return s.view.State, s.view.Reason
}

// failingDB passes reads to the database, except the one whose SQL holds
// the text failing was given, which reads what read gives instead.
type failingDB struct {
	*sql.DB
	fail atomic.Pointer[failingRead]
}

type failingRead struct {
	query string
	read  func(context.Context) *sql.Row
}

func (f *failingDB) failing(query string, read func(context.Context) *sql.Row) {
	f.fail.Store(&failingRead{query: query, read: read})
}

func (f *failingDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if r := f.fail.Load(); r != nil && strings.Contains(query, r.query) {
		return r.read(ctx)
	}
	return f.DB.QueryRowContext(ctx, query, args...)
}
