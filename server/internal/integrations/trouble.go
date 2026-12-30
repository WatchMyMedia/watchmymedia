package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"

	"watchmymedia/server/internal/integrations/apiclient"
)

// Trouble says in plain words why a call to Radarr or Sonarr failed, for
// a page to show beside the app's name: "Radarr 4K couldn’t delete 2: it
// didn’t answer". Go's error text names the app's address and the route
// the server asked ("Get "http://nas:7878/api/v3/config/mediamanagement":
// context deadline exceeded"), which mean nothing to the person and are
// for the server's log, so they never reach the page. A reason the server
// words itself (ErrInvalid) is said as it is.
//
// It is a clause in lower case with no full stop, so it reads after a
// colon.
func Trouble(err error) string {
	if err == nil {
		return ""
	}
	if reason, ok := IsInvalid(err); ok {
		return reason
	}
	if e, ok := errors.AsType[*apiclient.Error](err); ok {
		switch {
		case e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden:
			return "it refused the API key"
		case e.Status == http.StatusNotFound:
			return "it no longer has it"
		case e.Status >= 500:
			return "it had an error"
		}
		return "it refused"
	}
	if notAnswering(err) {
		return "it didn’t answer"
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok {
		return "its answer couldn’t be read"
	}
	if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return "its answer couldn’t be read"
	}
	return "something went wrong, and the server’s log says what"
}

// AppFailed reports whether err is the app itself failing rather than one
// title's call: it didn't answer, it refused the API key, or its settings
// couldn't be read. Then nothing it holds can be said or deleted. A title
// it no longer has, or its error over one title, is that title's alone.
func AppFailed(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := errors.AsType[settingsError](err); ok {
		return true
	}
	if e, ok := errors.AsType[*apiclient.Error](err); ok {
		return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
	}
	return notAnswering(err)
}

// settingsError is a failure of the call for an app's settings, which
// every title's delete needs: where its recycling bin is.
type settingsError struct{ error }

func (e settingsError) Unwrap() error { return e.error }

// notAnswering reports whether err is the app not answering: nothing at
// the address, the connection dropped, or no answer in time.
func notAnswering(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return true
	}
	// A url.Error is a net.Error whatever it wraps (a redirect refused,
	// say), so only its time running out counts here.
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return true
	}
	return false
}
