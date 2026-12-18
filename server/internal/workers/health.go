package workers

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// ServeHealth answers GET /api/health on addr, a loopback address, as a
// server does for its container's health check: 200 while joined is
// true, 503 while the worker is not joined to its server. It answers
// nothing when the address is taken (a server on the same machine has the
// port), and stops when ctx ends.
func ServeHealth(ctx context.Context, addr string, joined func() bool, log *slog.Logger) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		log.Info("worker answers no health checks", "addr", addr, "err", err)
		return
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: healthHandler(joined)}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Warn("worker's health checks stopped", "err", err)
		}
	}()
}

func healthHandler(joined func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			http.NotFound(w, r)
			return
		}
		status, code := "joined", http.StatusOK
		if !joined() {
			status, code = "joining", http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"status":"` + status + `"}` + "\n"))
	})
}
