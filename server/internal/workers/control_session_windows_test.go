//go:build windows

package workers

import (
	"encoding/json"
	"flag"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// TestHelperDialControl is the other program of the test below, run as a
// process of its own: it connects to the address it is given and holds
// the connection until its standard input closes.
func TestHelperDialControl(t *testing.T) {
	addr := os.Getenv("WMM_TEST_DIAL")
	if addr == "" {
		t.Skip("run by TestConnSessionsNameTheOtherProcess")
	}
	c, err := net.Dial("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// The session of a loopback connection is that of the process at its
// other end, not this one's, read from the TCP table and the process list.
func TestConnSessionsNameTheOtherProcess(t *testing.T) {
	ln := loopbackListener(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperDialControl$") //nolint:gosec // G204: this test binary
	cmd.Env = append(os.Environ(), "WMM_TEST_DIAL="+ln.Addr().String())
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Wait()
	})
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	pid := uint32(cmd.Process.Pid) //nolint:gosec // G115: process IDs are DWORDs
	if pids, err := connProcesses([]net.Conn{c}); err != nil || pids[0] != pid {
		t.Fatalf("the other end's process: %v (%v), want the helper's %d", pids, err, pid)
	}
	var want uint32
	if err := windows.ProcessIdToSessionId(pid, &want); err != nil {
		t.Fatal(err)
	}
	if got := connSessions([]net.Conn{c}); got[0] != int64(want) {
		t.Errorf("session %d, want the helper's %d", got[0], want)
	}
}

// sessionProbe is what the probe service found of the test's connection.
type sessionProbe struct {
	Account string `json:"account"`
	PID     uint32 `json:"pid"`
	Session int64  `json:"session"`
	// Opened is OpenProcess's error on the test's process, for limited
	// query, and ProcessIdToSessionId its error, empty when they worked.
	Opened             string `json:"opened"`
	ProcessIDToSession string `json:"processIdToSessionId"`
	Err                string `json:"err"`
}

// TestHelperSessionService is the probe service of the test below, the
// test binary run by the service manager as the service's own virtual
// account: it connects to the address after "--" and sends back what it
// can read of the process at the other end.
func TestHelperSessionService(t *testing.T) {
	if ok, err := svc.IsWindowsService(); err != nil || !ok {
		t.Skip("run by TestServiceAccountReadsSessions")
	}
	_ = svc.Run("", probeService{addr: flag.Arg(0)})
}

type probeService struct{ addr string }

func (p probeService) Execute(_ []string, _ <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.Running}
	if c, err := net.Dial("tcp4", p.addr); err == nil {
		_ = json.NewEncoder(c).Encode(probeSessions(c))
		_ = c.Close()
	}
	status <- svc.Status{State: svc.StopPending}
	return false, 0
}

func probeSessions(c net.Conn) sessionProbe {
	var r sessionProbe
	if u, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		if name, domain, _, err := u.User.Sid.LookupAccount(""); err == nil {
			r.Account = domain + `\` + name
		}
	}
	pids, err := connProcesses([]net.Conn{c})
	if err != nil {
		r.Err = err.Error()
		return r
	}
	r.PID = pids[0]
	r.Session = connSessions([]net.Conn{c})[0]
	if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, r.PID); err != nil {
		r.Opened = err.Error()
	} else {
		_ = windows.CloseHandle(h)
	}
	var s uint32
	if err := windows.ProcessIdToSessionId(r.PID, &s); err != nil {
		r.ProcessIDToSession = err.Error()
	}
	return r
}

// The worker service's own account (NT SERVICE\...) reads the session of
// another account's process at the other end of a connection: a service
// made for the test, as such an account, connects to this test, which
// runs as the runner's account, and finds this process and its session.
// It installs a service, so it runs only on hosted Windows CI, which is
// thrown away after; what it found of opening the process is logged.
func TestServiceAccountReadsSessions(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("installs a service: hosted Windows CI only")
	}
	name := "WMMSessionProbe" + strconv.Itoa(os.Getpid())
	account := `NT SERVICE\` + name
	// The test binary, where the service's account may read and run it.
	dir := filepath.Join(os.Getenv("SystemDrive")+`\`, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	exe := filepath.Join(dir, "probe.exe")
	if b, err := os.ReadFile(os.Args[0]); err != nil || os.WriteFile(exe, b, 0o755) != nil {
		t.Fatalf("copying the test binary: %v", err)
	}
	ln := loopbackListener(t)
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Disconnect() })
	s, err := m.CreateService(name, exe, mgr.Config{DisplayName: name, StartType: mgr.StartManual, ServiceStartName: account},
		"-test.run=^TestHelperSessionService$", "--", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.Control(svc.Stop)
		_ = s.Delete()
		_ = s.Close()
	})
	if out, err := exec.Command("icacls", dir, "/grant", account+":(OI)(CI)RX").CombinedOutput(); err != nil { //nolint:gosec // G204: the test's own folder and service
		t.Fatalf("icacls: %v: %s", err, out)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var got sessionProbe
	if err := json.NewDecoder(c).Decode(&got); err != nil {
		t.Fatal(err)
	}
	t.Logf("the service's account found %+v", got)
	var want uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &want); err != nil {
		t.Fatal(err)
	}
	if got.Account != account {
		t.Errorf("the service ran as %q, want %q", got.Account, account)
	}
	if got.Err != "" || got.PID != windows.GetCurrentProcessId() || got.Session != int64(want) {
		t.Errorf("the service's account read process %d, session %d (%s), want %d and %d", got.PID, got.Session, got.Err, windows.GetCurrentProcessId(), want)
	}
}

// loopbackListener listens on 127.0.0.1, as the control address does,
// and gives up accepting after a minute.
func loopbackListener(t *testing.T) *net.TCPListener {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	_ = ln.SetDeadline(time.Now().Add(time.Minute))
	return ln
}
