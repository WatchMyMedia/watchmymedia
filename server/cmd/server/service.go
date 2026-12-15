package main

// What the server does differently as a Windows service, on every system
// it builds for: service_windows.go sets serviceAccount, and serve reads it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/settings"
)

// serviceAccount is the Windows account the server runs as when the
// Service Control Manager started it (NT SERVICE\WatchMyMedia), else "".
var serviceAccount string

// otherPort is the Windows app asking a service that can't listen on its
// port, because another app has it, to take another.
var otherPort = make(chan struct{}, 1)

// servicePortFile keeps the port a service moved to, since the service
// can't change its own settings in the registry. It wins over
// WATCHMYMEDIA_PORT.
const servicePortFile = "service-port"

// listen opens the server's port. A Windows service whose port another app
// has keeps running and tries again every few seconds, as its Windows app
// shows "Port … is in use by another app", until the port is free or the
// app asks for another (otherPort); a server anywhere else fails as before.
func listen(ctx context.Context, host string, port int, dataDir string, log *slog.Logger) (net.Listener, error) {
	addr := func(p int) string { return net.JoinHostPort(host, strconv.Itoa(p)) }
	var lc net.ListenConfig
	// take opens port p, unless a service finds another program listening
	// on it as well (portHeldByOther): Windows can let the server bind
	// [::]:p beside that program, and IPv4 clients then reach the program.
	take := func(p int) (net.Listener, error) {
		l, err := lc.Listen(ctx, "tcp", addr(p))
		if err == nil && serviceAccount != "" && portHeldByOther(p) {
			_ = l.Close()
			return nil, fmt.Errorf("listen tcp %s: %w", addr(p), errPortHeld)
		}
		return l, err
	}
	l, err := take(port)
	if err == nil || serviceAccount == "" || !inUse(err) {
		return l, err
	}
	log.Warn("port in use by another app; waiting for it", "port", port, "err", err)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-otherPort:
			free, err := lc.Listen(ctx, "tcp", addr(0))
			if err != nil {
				log.Warn("no other port free", "err", err)
				continue
			}
			p := free.Addr().(*net.TCPAddr).Port
			if err := os.WriteFile(filepath.Join(dataDir, servicePortFile), []byte(strconv.Itoa(p)+"\n"), 0o600); err != nil {
				log.Warn("could not save the new port; it holds until the service restarts", "port", p, "err", err)
			}
			log.Info("listening on another port", "port", p, "was", port)
			return free, nil
		case <-tick.C:
			if l, err = take(port); err == nil {
				log.Info("port free again", "port", port)
				return l, nil
			}
		}
	}
}

// errPortHeld is a port another program listens on as well, though the
// server's own listen on it succeeded.
var errPortHeld = errors.New("another program listens on this port as well")

// inUse reports a port another program is listening on.
func inUse(err error) bool {
	var n syscall.Errno
	// EADDRINUSE, and WSAEADDRINUSE (10048) and WSAEACCES (10013, a port
	// another program holds exclusively) on Windows.
	return errors.Is(err, errPortHeld) || errors.Is(err, syscall.EADDRINUSE) || (errors.As(err, &n) && (n == 10048 || n == 10013))
}

// folder is a library folder as the folders command lists it.
type folder struct {
	Path    string `json:"path"`
	Library string `json:"library"`
	// Write is a recordings library's folder, which the server writes to.
	Write bool `json:"write,omitempty"`
}

// foldersCommand prints the libraries' folders as JSON, for the Windows
// app: switching to a service gives the service's account access to them,
// and turns the drive letters among them into the shares they stand for.
// It reads the database the running server uses and changes nothing.
func foldersCommand(ctx context.Context, w io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		return fmt.Errorf("no server in %s: %w", cfg.DataDir, err)
	}
	conn, err := db.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	q := db.New(conn)
	libs, err := library.EachFolder(ctx, q)
	if err != nil {
		return err
	}
	recordings := map[int64]bool{}
	if raw, err := settings.New(q).Get(ctx, "livetv.recording.settings", ""); err == nil && raw != "" {
		var s struct {
			TV    int64 `json:"tvLibraryId"`
			Movie int64 `json:"movieLibraryId"`
		}
		if json.Unmarshal([]byte(raw), &s) == nil {
			recordings[s.TV], recordings[s.Movie] = true, true
		}
	}
	out := make([]folder, 0, len(libs))
	for _, l := range libs {
		if l.Path != "" {
			out = append(out, folder{Path: l.Path, Library: l.Name, Write: recordings[l.ID]})
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
