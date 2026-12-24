package logline

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"regexp"
	"runtime"
	"strings"
	"syscall"
)

// Whoever reaches the server can have it log something, and the log is read
// by an assistant, which might take a sentence in it for one it was told. So
// of what somebody who isn't signed in sends nothing is kept in their own
// words: a value on such a line (Line.Outside) is a number, an address
// worded as every other, what the server says of it itself (As, Own, ownKeys)
// or an error by its kind, and anything else is left out.

// ownKeys are the attributes whose values are always the server's own
// words, or one of a few it takes.
var ownKeys = setOf(`mode state kind source type item_type media_type operation outcome challenge network quality install placement
	encoder hwaccel`)

// kept is one value as a line keeps it: own when it is none in which to look
// for names.
func (b *builder) kept(key string, v slog.Value) (text string, own bool) {
	switch v.Kind() {
	case slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindBool, slog.KindDuration, slog.KindTime:
		return plain(v), true
	case slog.KindAny:
		if k, ok := v.Any().(keptAs); ok {
			return Clip(k.kept(), maxValue), true
		}
	}
	own = ownKeys[key]
	if b.Outside {
		if s := v.String(); own && len(s) <= maxName && plainWord(s) {
			return s, true
		}
		return fromOutside(v), true
	}
	is, ok := keyed[key]
	if !ok {
		is = aValue
	}
	return Clip(clean(v.String(), is), maxValue), own
}

// fromOutside is a value on a stranger's line.
func fromOutside(v slog.Value) string {
	if v.Kind() == slog.KindAny {
		if err, ok := v.Any().(error); ok {
			return errorKind(err)
		}
	}
	if s := v.String(); len(s) <= maxName {
		if where, ok := Address(s); ok {
			return where
		}
	}
	return leftOut
}

// errorKind says what kind of error err is, in words that are the
// server's, Go's or the system's and can't hold what was sent.
func errorKind(err error) string {
	for _, k := range []struct {
		err  error
		says string
	}{
		{context.DeadlineExceeded, "context deadline exceeded"}, {context.Canceled, "context canceled"},
		{io.ErrUnexpectedEOF, "unexpected EOF"}, {io.EOF, "EOF"}, {sql.ErrNoRows, "sql: no rows in result set"},
		{net.ErrClosed, "use of closed network connection"},
	} {
		if errors.Is(err, k.err) {
			return k.says
		}
	}
	if e, ok := errors.AsType[*net.DNSError](err); ok {
		if e.IsNotFound {
			return "no such host"
		}
		return "a lookup failed"
	}
	if e, ok := errors.AsType[syscall.Errno](err); ok {
		return e.Error()
	}
	for _, k := range []error{fs.ErrNotExist, fs.ErrPermission, fs.ErrExist} {
		if errors.Is(err, k) {
			return k.Error()
		}
	}
	if e, ok := errors.AsType[runtime.Error](err); ok {
		return Clean(e.Error())
	}
	// SQLite's, which has a number for each kind.
	if e, ok := errors.AsType[interface {
		error
		Code() int
	}](err); ok {
		return fmt.Sprintf("SQLite error %d", e.Code())
	}
	// Otherwise the first of its kinds that has a name of its own.
	for e := err; e != nil; e = errors.Unwrap(e) {
		switch kind := strings.TrimPrefix(fmt.Sprintf("%T", e), "*"); kind {
		case "errors.errorString", "errors.joinError", "fmt.wrapError", "fmt.wrapErrors":
		default:
			return kind
		}
	}
	return leftOut
}

// Own is a value in the server's own words, which a line keeps whoever has
// it logged and in which no name is looked for. The log shows it as any
// other.
func Own(s string) slog.Value {
	return As(s, func() string { return clean(s, aValue) })
}

// Stranger is what somebody the server doesn't know calls themselves: the
// log shows it, and a kept line that there was something.
func Stranger(s string) slog.Value { return As(s, func() string { return leftOut }) }

var (
	// routersID is how the router numbers requests: a machine's name, some
	// letters of its run, and the number.
	routersID = regexp.MustCompile(`^[0-9A-Za-z]{10}-\d{6,12}$`)
	// serversID is how the server makes IDs of plays, sessions and the like.
	serversID = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
)

// requestID is a request's number without the machine's name the router puts
// in front. Whoever asks can send one of their own, which is told from
// others by its hash.
func requestID(id string) string {
	if n := id[strings.LastIndexByte(id, '/')+1:]; routersID.MatchString(n) || id == "" {
		return n
	}
	sum := sha256.Sum256([]byte(id))
	return "theirs-" + hex.EncodeToString(sum[:4])
}

// thingsID is the ID of a play or a session, "" for what can't be one.
func thingsID(id string) string {
	if !serversID.MatchString(id) {
		return ""
	}
	return id
}

// webServer is how what Go's own web server logs begins, and why how it ends.
var (
	webServer = []string{"http: TLS handshake error", "http: Accept error", "http: panic serving", "http: superfluous response.WriteHeader call",
		"http: response.WriteHeader on hijacked connection", "http: response.Write on hijacked connection", "http2: server"}
	webServerWhy = []string{"too many open files", "i/o timeout", "connection reset by peer", "broken pipe", "use of closed network connection", "EOF"}
	stack        = regexp.MustCompile(`goroutine \d+ \[[a-z ]+\]:\n`)
)

// relayed is what a line keeps of what Go's web server says of whoever opened
// a connection, which can hold what they sent: how it begins, why when that
// is one of the usual, and the stack of a panic.
func relayed(msg string) string {
	says := "http"
	for _, w := range webServer {
		if strings.HasPrefix(msg, w) {
			says = w
			break
		}
	}
	if at := stack.FindAllStringIndex(msg, -1); len(at) > 0 {
		return says + ": " + Clean(msg[at[len(at)-1][0]:])
	}
	for _, w := range webServerWhy {
		if strings.Contains(msg, w) {
			return says + ": " + w
		}
	}
	return says
}
