package auth

import (
	"database/sql"
	"errors"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/netguard"
)

// A sign-in made to approve a machine's request lasts until the request
// runs out, ten minutes at most; its expiry doesn't slide however it is
// used, so the cookie isn't sent again; only an admin's account makes
// one; and ending its request, or the server starting, signs it out and
// leaves every other sign-in as it was. A sign-in without it is as
// before.
func TestApprovalSignIns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sqlDB, q := dbtest.Open(t)
		s := New(q, time.Hour, false)
		ctx := t.Context()
		if _, err := s.CreateUser(ctx, "Robin", "fictional-password", true); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateUser(ctx, "Sam", "another-fictional-password", false); err != nil {
			t.Fatal(err)
		}
		const first, second, third = "4be0a3c19d2f7e65", "9c1e5a0b7d3f2468", "0f1e2d3c4b5a6978"
		start := time.Now()
		login := func(name, password string, c Client) (Grant, error) {
			t.Helper()
			_, g, err := s.Login(ctx, Credentials{Name: name, Password: password}, c)
			return g, err
		}
		kept := func(g Grant) bool {
			t.Helper()
			var n int
			if err := sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE public_id = ?", g.SessionID).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n == 1
		}
		expiry := func(g Grant) string {
			t.Helper()
			var e string
			if err := sqlDB.QueryRowContext(ctx, "SELECT expires_at FROM sessions WHERE public_id = ?", g.SessionID).Scan(&e); err != nil && !errors.Is(err, sql.ErrNoRows) {
				t.Fatal(err)
			}
			return e
		}

		plain, err := login("Robin", "fictional-password", Client{})
		if err != nil || plain.ForApproval != "" || plain.Kind != KindBrowser || !plain.ExpiresAt.Equal(start.Add(time.Hour)) {
			t.Fatalf("a plain sign-in: %+v %v", plain, err)
		}
		// Until its request runs out, or ten minutes when that is later.
		soon, err := login("Robin", "fictional-password", Client{ForApproval: first, Until: start.Add(7 * time.Minute)})
		if err != nil || soon.ForApproval != first || soon.Kind != KindBrowser || !soon.ExpiresAt.Equal(start.Add(7*time.Minute)) {
			t.Fatalf("for an approval: %+v %v", soon, err)
		}
		late, err := login("Robin", "fictional-password", Client{ForApproval: second, Until: start.Add(time.Hour)})
		if err != nil || !late.ExpiresAt.Equal(start.Add(ApprovalFor)) || expiry(late) != db.FormatTime(start.Add(ApprovalFor)) {
			t.Fatalf("for a request that runs out later: %+v %v", late, err)
		}
		// A device asking gets a browser's sign-in, with a cookie.
		device, err := login("Robin", "fictional-password", Client{Kind: KindDevice, ForApproval: third})
		if err != nil || device.Kind != KindBrowser || !device.ExpiresAt.Equal(start.Add(ApprovalFor)) {
			t.Fatalf("a device for an approval: %+v %v", device, err)
		}
		// A member's account approves nothing, so it isn't signed in.
		var before, after int
		_ = sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM sessions").Scan(&before)
		if _, err := login("Sam", "another-fictional-password", Client{ForApproval: first}); !errors.Is(err, ErrApprovalNeedsAdmin) {
			t.Errorf("a member for an approval: %v", err)
		}
		_ = sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM sessions").Scan(&after)
		if after != before {
			t.Errorf("a member's refused sign-in left a session: %d, then %d", before, after)
		}

		// Used from a new address after two minutes, a plain sign-in
		// slides and sends its cookie again; one for an approval does
		// neither. (SQLite's clock, which dates new rows, isn't the
		// bubble's.)
		if _, err := sqlDB.ExecContext(ctx, "UPDATE sessions SET last_seen_at = ?", db.FormatTime(start)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Minute)
		away := netguard.NewContext(ctx, netguard.Info{IP: netip.MustParseAddr("203.0.113.7")})
		if _, slid, err := s.authenticate(away, plain.Token); err != nil || !slid {
			t.Errorf("a plain sign-in from a new address: slid %v, %v", slid, err)
		}
		u, slid, err := s.authenticate(away, soon.Token)
		if err != nil || slid || !u.IsAdmin {
			t.Errorf("for an approval from a new address: %+v, slid %v, %v", u, slid, err)
		}
		if got := expiry(soon); got != db.FormatTime(start.Add(7*time.Minute)) {
			t.Errorf("used, it expires at %s", got)
		}
		if _, slid, _ := s.authenticate(away, late.Token); slid || expiry(late) != db.FormatTime(start.Add(ApprovalFor)) {
			t.Errorf("used, the later one slid %v to %s", slid, expiry(late))
		}

		// Its request ended: that request's sign-ins end, password
		// confirmation and all, and nothing else.
		if err := s.ConfirmPassword(ctx, u, "fictional-password"); err != nil {
			t.Fatal(err)
		}
		again, _ := login("Robin", "fictional-password", Client{ForApproval: first, Until: start.Add(7 * time.Minute)})
		users, err := s.EndApproval(ctx, first)
		if err != nil || len(users) != 2 || kept(soon) || kept(again) || !kept(late) || !kept(device) || !kept(plain) {
			t.Errorf("ending %s: users %v, %v; kept %v %v %v %v %v", first, users, err, kept(soon), kept(again), kept(late), kept(device), kept(plain))
		}
		if _, ok := s.Confirmation(u); ok {
			t.Error("the ended sign-in is still confirmed")
		}
		if _, err := s.Authenticate(ctx, soon.Token); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("signed in after its request ended: %v", err)
		}
		if users, err := s.EndApproval(ctx, ""); err != nil || len(users) != 0 || !kept(plain) {
			t.Errorf("ending no request: %v %v", users, err)
		}

		// A tab closed without an answer: ten minutes on, nothing of it
		// signs in, and the reaper leaves nothing of it.
		time.Sleep(ApprovalFor - 2*time.Minute)
		if _, err := s.Authenticate(ctx, late.Token); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("signed in after ten minutes: %v", err)
		}
		if err := s.Reap(ctx); err != nil {
			t.Fatal(err)
		}
		if kept(late) || kept(device) || !kept(plain) {
			t.Errorf("after ten minutes kept %v %v %v", kept(late), kept(device), kept(plain))
		}

		// The server starting signs out every sign-in for an approval,
		// whose requests it no longer has.
		fresh, _ := login("Robin", "fictional-password", Client{ForApproval: third})
		if err := s.EndEveryApproval(ctx); err != nil {
			t.Fatal(err)
		}
		if kept(fresh) || !kept(plain) {
			t.Errorf("starting kept %v %v", kept(fresh), kept(plain))
		}
	})
}
