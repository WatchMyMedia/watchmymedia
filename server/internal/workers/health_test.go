package workers

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// The worker answers its container's health check on the loopback
// interface: whether it has joined its server.
func TestServeHealth(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	var joined atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ServeHealth(ctx, addr, joined.Load, testLog)
	get := func(path string) int {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	eventually(t, "no health check answered", func() bool { return get("/api/health") != 0 })
	if code := get("/api/health"); code != http.StatusServiceUnavailable {
		t.Errorf("before joining: %d", code)
	}
	joined.Store(true)
	if code := get("/api/health"); code != http.StatusOK {
		t.Errorf("joined: %d", code)
	}
	if code := get("/api/worker/orders"); code != http.StatusNotFound {
		t.Errorf("another route: %d", code)
	}
	// A second worker on the machine finds the port taken and answers none.
	ServeHealth(ctx, addr, func() bool { return false }, testLog)
	if code := get("/api/health"); code != http.StatusOK {
		t.Errorf("the first worker's answer: %d", code)
	}
	cancel()
	eventually(t, "health checks answered after the worker stopped", func() bool {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			_ = c.Close()
		}
		return err != nil
	})
}

func TestHealthHandler(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	healthHandler(func() bool { return true }).ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/health", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a POST: %d", rec.Code)
	}
}
