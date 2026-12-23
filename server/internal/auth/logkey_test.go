package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

func TestLogKey(t *testing.T) {
	t.Parallel()
	conn, q := dbtest.Open(t)
	ctx := t.Context()
	s := New(q, time.Hour, false)
	admin, err := q.CreateUser(ctx, db.CreateUserParams{Name: "alex", PasswordHash: "unused", IsAdmin: 1})
	if err != nil {
		t.Fatal(err)
	}
	by := User{ID: admin.ID, Name: admin.Name, IsAdmin: true}
	run := func() int64 {
		r, err := q.StartLogRun(ctx, db.StartLogRunParams{Parts: "[]", StartedAt: "2026-12-01T20:00:00.000Z", StartedBy: &admin.ID})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}()
	if _, ok, err := s.LogKey(ctx); ok || err != nil {
		t.Fatalf("a key before one was made: %v, %v", ok, err)
	}
	var invalid *InvalidError
	if _, _, err := s.IssueLogKey(ctx, by, "  ", run); !errors.As(err, &invalid) {
		t.Errorf("a key with no name: %v", err)
	}
	first, k, err := s.IssueLogKey(ctx, by, " the kitchen Mac ", run)
	if err != nil || !IsLogKey(first) || k.Name != "the kitchen Mac" || k.Run != run || !strings.HasSuffix(first, k.Hint) {
		t.Fatalf("made %+v, %v", k, err)
	}
	if got, err := s.AuthenticateLogKey(ctx, first); err != nil || got.By.ID != admin.ID || got.LastUsedAt.IsZero() {
		t.Errorf("it opens nothing: %+v, %v", got, err)
	}
	second, now, err := s.IssueLogKey(ctx, by, "the other Mac", run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AuthenticateLogKey(ctx, first); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("the key before it still works: %v", err)
	}
	if stands, _ := s.LogKeyStands(ctx, k); stands {
		t.Error("the key before it still stands")
	}
	if stands, _ := s.LogKeyStands(ctx, now); !stands {
		t.Error("the new one doesn't stand")
	}
	// Following the log for long is using it all the while.
	if _, err := conn.ExecContext(ctx, "UPDATE log_key SET last_used_at = '2026-12-01T20:00:00.000Z'"); err != nil {
		t.Fatal(err)
	}
	_, _ = s.LogKeyStands(ctx, now)
	if k, _, _ := s.LogKey(ctx); time.Since(k.LastUsedAt) > time.Minute {
		t.Errorf("last used %v", k.LastUsedAt)
	}
	for _, bad := range []string{"", second + "0", "wmm_log_" + strings.Repeat("0", 64)} {
		if _, err := s.AuthenticateLogKey(ctx, bad); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("%q is taken for the key: %v", bad, err)
		}
	}

	// It is no sign-in, and a sign-in is no key.
	if _, err := s.ValidateSession(ctx, second); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("the key signs somebody in: %v", err)
	}
	ask := func(logRoute func(method, path string) bool, path, token string) (int, *LogKey) {
		var with *LogKey
		h := s.Middleware(func(string) bool { return true }, nil, nil, nil, logRoute, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if k, ok := LogKeyFrom(r.Context()); ok {
				with = &k
			}
			if u, ok := UserFrom(r.Context()); ok {
				t.Errorf("a request with the key is %s's", u.Name)
			}
		}))
		r := httptest.NewRequest("GET", path, nil).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, with
	}
	log := func(_, path string) bool { return path == "/api/log" }
	if code, k := ask(log, "/api/log", second); code != 200 || k == nil || k.Name != "the other Mac" {
		t.Errorf("on its route: %d, %+v", code, k)
	}
	for _, c := range []struct {
		route func(method, path string) bool
		path  string
	}{{log, "/api/health"}, {log, "/"}, {nil, "/api/log"}} {
		if code, _ := ask(c.route, c.path, second); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", c.path, code)
		}
	}

	if name, was, err := s.EndLogKey(ctx); name != "the other Mac" || !was || err != nil {
		t.Errorf("ended %q, %v, %v", name, was, err)
	}
	if _, was, err := s.EndLogKey(ctx); was || err != nil {
		t.Errorf("ended twice: %v, %v", was, err)
	}
	if code, _ := ask(log, "/api/log", second); code != http.StatusUnauthorized {
		t.Errorf("an ended key: %d", code)
	}

	// It goes when its maker is no longer an admin, and doesn't come back.
	third, _, err := s.IssueLogKey(ctx, by, "again", run)
	if err != nil {
		t.Fatal(err)
	}
	for _, isAdmin := range []int{0, 1} {
		if _, err := conn.ExecContext(ctx, "UPDATE users SET is_admin = ? WHERE id = ?", isAdmin, admin.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AuthenticateLogKey(ctx, third); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("is_admin %d: %v", isAdmin, err)
		}
	}
	// A database that can't answer isn't an ended key.
	if _, err := conn.ExecContext(ctx, "DROP TABLE log_key"); err != nil {
		t.Fatal(err)
	}
	if code, _ := ask(log, "/api/log", third); code != http.StatusServiceUnavailable {
		t.Errorf("with the database broken: %d", code)
	}
}
