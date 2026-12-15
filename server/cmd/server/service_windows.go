package main

// The server as a Windows service. The Service Control Manager starts
// watchmymedia-server.exe with no arguments, no console and no one to read
// its output: the server then runs under svc.Run, stops on the manager's
// Stop and Shutdown, and writes its log to <data_dir>\Logs\server.log, the
// file the tray app writes for a server it starts itself.

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"watchmymedia/server/internal/config"
)

// isService reports whether the Service Control Manager started this
// process.
func isService() (bool, error) { return svc.IsWindowsService() }

// runService runs the server as a Windows service until the manager stops
// it. A server that stops by itself (a port in use, a database it can't
// open) returns a service-specific exit code, so the manager logs the
// failure and its recovery actions start the server again.
func runService() error {
	// A service starts in System32. Without a data folder from the
	// service's environment, use the machine's, never the working
	// directory.
	if os.Getenv(config.EnvPrefix+"DATA_DIR") == "" {
		if pd := os.Getenv("ProgramData"); pd != "" {
			_ = os.Setenv(config.EnvPrefix+"DATA_DIR", filepath.Join(pd, "WatchMyMedia"))
		}
	}
	// A port the service moved to, when another app had its own, wins over
	// the one its settings in the registry name.
	if p := savedServicePort(os.Getenv(config.EnvPrefix + "DATA_DIR")); p != 0 {
		_ = os.Setenv(config.EnvPrefix+"PORT", strconv.Itoa(p))
	}
	serviceAccount = accountName()
	if err := logToFile(); err != nil {
		return err
	}
	return svc.Run("", serverService{})
}

// savedServicePort is the port in dataDir's servicePortFile, or 0.
func savedServicePort(dataDir string) int {
	b, err := os.ReadFile(filepath.Join(dataDir, servicePortFile))
	if err != nil {
		return 0
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || p < 1 || p > 65535 {
		return 0
	}
	return p
}

// accountName is the account this process runs as, DOMAIN\name.
func accountName() string {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return `NT SERVICE\WatchMyMedia`
	}
	name, domain, _, err := u.User.Sid.LookupAccount("")
	if err != nil {
		return u.User.Sid.String()
	}
	return domain + `\` + name
}

// useOtherPort is the user-defined control the Windows app sends a service
// that can't listen because another app has its port: take a free one.
// Signed-in users may send it (the default access to a service).
const useOtherPort = svc.Cmd(128)

type serverService struct{}

func (serverService) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	s <- svc.Status{State: svc.StartPending, WaitHint: 30_000}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serve(ctx) }()
	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-done:
			return exitCode(err)
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case useOtherPort:
				select {
				case otherPort <- struct{}{}:
				default:
				}
			case svc.Stop, svc.Shutdown:
				slog.Info("service stop requested", "cmd", c.Cmd)
				cancel()
				// serve gives its shutdown 15 seconds. Report progress so the
				// manager doesn't take a slow stop for a hung one.
				tick := time.NewTicker(3 * time.Second)
				for cp := uint32(1); ; cp++ {
					s <- svc.Status{State: svc.StopPending, CheckPoint: cp, WaitHint: 10_000}
					select {
					case err := <-done:
						tick.Stop()
						return exitCode(err)
					case <-tick.C:
					}
				}
			}
		}
	}
}

func exitCode(err error) (bool, uint32) {
	if err == nil {
		slog.Info("service stopped")
		return false, 0
	}
	slog.Error("server stopped", "err", err)
	return true, 1
}

// logToFile sends what the server writes to standard output and error to
// <data_dir>\Logs\server.log, which it rotates once at 20 MB, as the tray
// app does. A crash's stack goes to crash.log beside it.
func logToFile() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	dir := filepath.Join(cfg.DataDir, "Logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	l, err := newRotatingLog(filepath.Join(dir, "server.log"), 20<<20)
	if err != nil {
		return err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	os.Stdout, os.Stderr = w, w
	_ = windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, windows.Handle(w.Fd()))
	_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(w.Fd()))
	go func() { _, _ = io.Copy(l, r) }()
	crash, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // G304: the server's own data folder
	if err == nil {
		_ = debug.SetCrashOutput(crash, debug.CrashOptions{})
	}
	_, _ = fmt.Fprintf(w, "%s service starting, account=%s data_dir=%s\n", time.Now().Format(time.RFC3339), serviceAccount, cfg.DataDir)
	return nil
}

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// portHeldByOther reports whether another process listens on port, on any
// address, IPv4 or IPv6. Windows can let the server's listen on [::]:port
// succeed beside another program's: on CI's runner it did beside
// PowerShell's listeners on 0.0.0.0 and [::] of that port, and connections
// to 127.0.0.1 then reached PowerShell, not the server (2026-12-14). A
// table Windows doesn't give counts as no one's.
func portHeldByOther(port int) bool {
	self := uint32(os.Getpid())
	for _, family := range []uintptr{windows.AF_INET, windows.AF_INET6} {
		for _, pid := range listenerPIDs(family, port) {
			if pid != self {
				return true
			}
		}
	}
	return false
}

// listenerPIDs are the processes listening on port in one address family,
// from Windows' table of listeners and the processes that own them.
func listenerPIDs(family uintptr, port int) []uint32 {
	const ownerPIDListener = 3 // TCP_TABLE_OWNER_PID_LISTENER
	var size uint32
	_, _, _ = getExtendedTCPTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, family, ownerPIDListener, 0)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size+1024) // room for listeners opened since
	size = uint32(len(buf))
	if r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, family, ownerPIDListener, 0); r != 0 {
		return nil
	}
	// A MIB_TCPROW_OWNER_PID is six DWORDs, the port (in network order)
	// third and the process last; a MIB_TCP6ROW_OWNER_PID is 56 bytes, with
	// the port at 20 and the process at 52.
	rowSize, portAt, pidAt := 24, 8, 20
	if family == windows.AF_INET6 {
		rowSize, portAt, pidAt = 56, 20, 52
	}
	var out []uint32
	n := int(binary.LittleEndian.Uint32(buf))
	for i := range n {
		row := buf[4+i*rowSize:]
		if len(row) < rowSize {
			break
		}
		if int(binary.BigEndian.Uint16(row[portAt:])) == port {
			out = append(out, binary.LittleEndian.Uint32(row[pidAt:]))
		}
	}
	return out
}
