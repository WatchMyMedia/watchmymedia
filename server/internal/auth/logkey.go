package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"strings"
	"time"

	"watchmymedia/server/internal/db"
)

// A log key lets something that isn't a person, such as an assistant on an
// admin's computer, follow the server's kept log (GET /api/log) and do
// nothing else: Middleware refuses it on every other route, and no request
// made with one has an account. There is one at a time. It belongs to the
// run of detailed logging it was made in and to the admin who made it, and
// ends with either; the server keeps only its SHA-256.
const (
	logKeyPrefix = "wmm_log_"
	// logKeyHint is how many of a key's last characters are kept, to tell
	// it by.
	logKeyHint = 4
	// logKeyUsed is how often at most its last use is written down.
	logKeyUsed = time.Minute
	// MaxLogKeyName is the longest name a key is given, in bytes.
	MaxLogKeyName = 80
)

// LogKey is what the server knows of the log's key; never the key.
type LogKey struct {
	Name string
	// Hint is its last characters.
	Hint string
	// Run is the run of detailed logging it was made in.
	Run int64
	// By is the admin who made it.
	By        User
	CreatedAt time.Time
	// LastUsedAt is zero until it is used, and right to a minute.
	LastUsedAt time.Time

	hash string
}

// IsLogKey reports whether t looks like a log key.
func IsLogKey(t string) bool { return strings.HasPrefix(t, logKeyPrefix) }

type logKeyKey struct{}

// LogKeyFrom is the log key the request authenticated with, if it did.
func LogKeyFrom(ctx context.Context) (LogKey, bool) {
	k, ok := ctx.Value(logKeyKey{}).(LogKey)
	return k, ok
}

// IssueLogKey makes the log's key for run, in place of any other, and
// returns it: this is the only time anybody sees it.
func (s *Service) IssueLogKey(ctx context.Context, by User, name string, run int64) (string, LogKey, error) {
	name = clip(name, MaxLogKeyName)
	if name == "" {
		return "", LogKey{}, &InvalidError{Reason: "name the key after where it will be used"}
	}
	secret, err := newToken()
	if err != nil {
		return "", LogKey{}, err
	}
	token, now := logKeyPrefix+secret, time.Now().UTC()
	k := LogKey{hash: hashToken(token), Name: name, Hint: token[len(token)-logKeyHint:], Run: run, By: by, CreatedAt: now}
	err = s.q.PutLogKey(ctx, db.PutLogKeyParams{TokenHash: k.hash, Hint: k.Hint, Name: name, RunID: run, UserID: by.ID, CreatedAt: db.FormatTime(now)})
	return token, k, err
}

// LogKey is the log's key; ok is false when there is none.
func (s *Service) LogKey(ctx context.Context) (k LogKey, ok bool, err error) {
	k, err = s.logKey(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return LogKey{}, false, nil
	}
	return k, err == nil, err
}

func (s *Service) logKey(ctx context.Context) (LogKey, error) {
	r, err := s.q.GetLogKey(ctx)
	if err != nil {
		return LogKey{}, err
	}
	k := LogKey{hash: r.TokenHash, Name: r.Name, Hint: r.Hint, Run: r.RunID, By: User{ID: r.UserID, Name: r.UserName, IsAdmin: true}, CreatedAt: db.ParseTime(r.CreatedAt)}
	if r.LastUsedAt != nil {
		k.LastUsedAt = db.ParseTime(*r.LastUsedAt)
	}
	return k, nil
}

// LogKeyStands reports whether k is still the log's key: not ended, not
// replaced by another, and its maker still an admin. Whoever follows the
// log with it is asked as they read, so it is noted as used too.
func (s *Service) LogKeyStands(ctx context.Context, k LogKey) (bool, error) {
	now, ok, err := s.LogKey(ctx)
	if ok = ok && now.hash == k.hash; ok {
		s.logKeyRead(ctx, &now)
	}
	return ok, err
}

// logKeyRead notes that k was used just now, once in logKeyUsed at most.
func (s *Service) logKeyRead(ctx context.Context, k *LogKey) {
	now := time.Now().UTC()
	if now.Sub(k.LastUsedAt) <= logKeyUsed {
		return
	}
	used := db.FormatTime(now)
	if s.q.UseLogKey(ctx, db.UseLogKeyParams{LastUsedAt: &used, TokenHash: k.hash}) == nil {
		k.LastUsedAt = now
	}
}

// AuthenticateLogKey checks a log key, and notes that it was used.
func (s *Service) AuthenticateLogKey(ctx context.Context, token string) (LogKey, error) {
	k, err := s.logKey(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return LogKey{}, ErrUnauthenticated
	}
	if err != nil {
		return LogKey{}, err
	}
	if subtle.ConstantTimeCompare([]byte(k.hash), []byte(hashToken(token))) != 1 {
		return LogKey{}, ErrUnauthenticated
	}
	s.logKeyRead(ctx, &k)
	return k, nil
}

// EndLogKey deletes the log's key, and returns its name; ok is false when
// there was none.
func (s *Service) EndLogKey(ctx context.Context) (name string, ok bool, err error) {
	names, err := s.q.DeleteLogKey(ctx)
	if err != nil || len(names) == 0 {
		return "", false, err
	}
	return names[0], true, nil
}
