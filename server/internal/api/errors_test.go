package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
)

// A handler error is a bare 500, unless the client went away first: then
// the request ended through no fault of the server's, and the request log
// shows 499 rather than a server error.
func TestHandlerErrorsWhenTheClientIsGone(t *testing.T) {
	t.Parallel()
	live := httptest.NewRequest(http.MethodGet, "/api/home", nil)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for _, c := range []struct {
		name string
		req  *http.Request
		msg  string
		err  error
		want int
	}{
		{"database error", live, "internal error", errors.New("database is locked"), http.StatusInternalServerError},
		{"query cancelled with the request", live.WithContext(gone), "internal error", fmt.Errorf("list home rows: %w", context.Canceled), statusClientClosedRequest},
		{"body cut short", live, "cannot read request body", io.ErrUnexpectedEOF, statusClientClosedRequest},
		{"other body error", live, "cannot read request body", errors.New("invalid chunked encoding"), http.StatusInternalServerError},
		{"a cancel not the client's", live, "internal error", context.Canceled, http.StatusInternalServerError},
	} {
		ctx := humatest.NewContext(&huma.Operation{}, c.req, httptest.NewRecorder())
		err := huma.NewErrorWithContext(ctx, http.StatusInternalServerError, c.msg, c.err)
		if got := err.GetStatus(); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
		if m, ok := err.(*huma.ErrorModel); ok && len(m.Errors) != 0 {
			t.Errorf("%s: the cause is sent to the client: %+v", c.name, m.Errors)
		}
	}
}
