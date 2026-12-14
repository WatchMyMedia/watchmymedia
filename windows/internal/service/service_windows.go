package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Run carries out one -service action. Every action but status needs an
// elevated administrator.
func Run(action string, o Options) error {
	if o.Out == nil {
		o.Out = os.Stdout
	}
	switch action {
	case "install":
		return install(o)
	case "start":
		return start()
	case "stop":
		return stop()
	case "remove":
		return remove()
	case "grant":
		return Grant(o.Path)
	case "status":
		return status(o.Out)
	}
	return fmt.Errorf("unknown -service action %q (install, start, stop, status, grant or remove)", action)
}

func install(o Options) error {
	if o.Port < 1 || o.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	cfg := mgr.Config{
		DisplayName:      "WatchMyMedia server",
		Description:      "Serves your WatchMyMedia library before anyone signs in.",
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true, // after the network and the other automatic services
		ErrorControl:     mgr.ErrorNormal,
		ServiceStartName: Account,
		SidType:          windows.SERVICE_SID_TYPE_UNRESTRICTED,
	}
	s, err := m.OpenService(Name)
	if err == nil {
		c, e := s.Config()
		if e == nil {
			cfg.BinaryPathName = syscallEscape(o.Server)
			cfg.ServiceType = c.ServiceType
			e = s.UpdateConfig(cfg)
		}
		if e != nil {
			s.Close()
			return e
		}
	} else {
		if s, err = m.CreateService(Name, o.Server, cfg); err != nil {
			return err
		}
	}
	defer s.Close()
	// The manager restarts a server that crashes or stops with an error,
	// and resets the count after a day without one.
	if err = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}, 24*60*60); err != nil {
		return err
	}
	if err = s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+Name, registry.SET_VALUE)
	if err != nil {
		return err
	}
	err = k.SetStringsValue("Environment", Environment(o.DataDir, filepath.Dir(o.Server), o.Port))
	k.Close()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(o.DataDir, 0o700); err != nil {
		return err
	}
	// Before copying anything in, so the copies inherit it.
	if err = protectDataDir(o.DataDir); err != nil {
		return fmt.Errorf("set the data folder's permissions: %w", err)
	}
	if o.MigrateFrom != "" {
		if err = Migrate(o.MigrateFrom, o.DataDir); err != nil {
			return err
		}
	}
	sid, err := accountSID()
	if err != nil {
		return err
	}
	fmt.Fprintf(o.Out, "installed %s as %s (%s), data in %s, port %d\n", Name, Account, sid, o.DataDir, o.Port)
	return nil
}

// syscallEscape quotes the server's path as CreateService does.
func syscallEscape(p string) string {
	if strings.ContainsAny(p, " \t\"") {
		return `"` + p + `"`
	}
	return p
}

func accountSID() (*windows.SID, error) {
	sid, _, _, err := windows.LookupSID("", Account)
	if err != nil {
		return nil, fmt.Errorf("look up %s (is the service installed?): %w", Account, err)
	}
	return sid, nil
}

// protectDataDir gives the data folder its own permissions, inherited by
// nothing above it: the service's account, SYSTEM and Administrators have
// full control, and no one else can read it (it holds password hashes,
// sessions and API keys). The account needs full control, not just modify:
// the server gives the folders it keeps keys in (Plex grants, AI keys)
// permissions of their own, which takes WRITE_DAC, and folders copied in
// from a per-user install belong to Administrators, not to it.
func protectDataDir(dir string) error {
	sid, err := accountSID()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// Grant gives the service's account read access to a library folder and
// everything in it, adding to the permissions it has.
func Grant(path string) error {
	if path == "" {
		return errors.New("-service grant needs -path")
	}
	sid, err := accountSID()
	if err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	old, _, err := sd.DACL()
	if err != nil {
		return err
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee:           windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_WELL_KNOWN_GROUP, TrusteeValue: windows.TrusteeValueFromSID(sid)},
	}}, old)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func open(access uint32) (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, err
	}
	name, _ := windows.UTF16PtrFromString(Name)
	h, err := windows.OpenService(m.Handle, name, access)
	if err != nil {
		m.Disconnect()
		return nil, nil, err
	}
	return m, &mgr.Service{Name: Name, Handle: h}, nil
}

func start() error {
	m, s, err := open(windows.SERVICE_START | windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	if err = s.Start(); err != nil {
		return err
	}
	return waitFor(s, svc.Running, 60*time.Second)
}

func stop() error {
	m, s, err := open(windows.SERVICE_STOP | windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	return stopService(s)
}

func stopService(s *mgr.Service) error {
	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State == svc.Stopped {
		return nil
	}
	if st.State != svc.StopPending {
		if _, err = s.Control(svc.Stop); err != nil {
			return err
		}
	}
	return waitFor(s, svc.Stopped, 60*time.Second)
}

func waitFor(s *mgr.Service, want svc.State, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			return nil
		}
		if want == svc.Running && st.State == svc.Stopped {
			return fmt.Errorf("the service stopped while starting (exit %d, service exit %d)", st.Win32ExitCode, st.ServiceSpecificExitCode)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the service is in state %d after %s", st.State, limit)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// remove stops and deletes the service, keeping its data folder.
func remove() error {
	m, s, err := open(windows.SERVICE_STOP | windows.SERVICE_QUERY_STATUS | windows.DELETE)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if err = stopService(s); err != nil {
		s.Close()
		return err
	}
	err = s.Delete()
	s.Close()
	if err != nil {
		return err
	}
	// Deletion completes once every handle to the service is closed.
	for range 120 {
		if h, e := m.OpenService(Name); e != nil {
			return nil
		} else {
			h.Close()
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("the service is still listed after removing it")
}

// Status is what -service status prints, for the tray and for tests. It
// needs no elevation: interactive users may query a service by default.
type Status struct {
	Installed bool            `json:"installed"`
	State     string          `json:"state,omitempty"`
	PID       uint32          `json:"pid,omitempty"`
	Account   string          `json:"account,omitempty"`
	StartType uint32          `json:"startType,omitempty"`
	Delayed   bool            `json:"delayedAutoStart,omitempty"`
	Port      int             `json:"port,omitempty"`
	DataDir   string          `json:"dataDir,omitempty"`
	ExitCode  uint32          `json:"serviceExitCode,omitempty"`
	Server    json.RawMessage `json:"server,omitempty"`
	ServerErr string          `json:"serverError,omitempty"`
}

var states = map[svc.State]string{svc.Stopped: "stopped", svc.StartPending: "starting", svc.StopPending: "stopping", svc.Running: "running"}

func status(out io.Writer) error {
	st := Status{}
	m, s, err := open(windows.SERVICE_QUERY_STATUS | windows.SERVICE_QUERY_CONFIG)
	if err == nil {
		defer m.Disconnect()
		defer s.Close()
		st.Installed = true
		if q, e := s.Query(); e == nil {
			st.State, st.PID, st.ExitCode = states[q.State], q.ProcessId, q.ServiceSpecificExitCode
		}
		if c, e := s.Config(); e == nil {
			st.Account, st.StartType, st.Delayed = c.ServiceStartName, c.StartType, c.DelayedAutoStart
		}
		if k, e := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+Name, registry.QUERY_VALUE); e == nil {
			env, _, _ := k.GetStringsValue("Environment")
			k.Close()
			for _, v := range env {
				key, val, _ := strings.Cut(v, "=")
				switch key {
				case "WATCHMYMEDIA_PORT":
					st.Port, _ = strconv.Atoi(val)
				case "WATCHMYMEDIA_DATA_DIR":
					st.DataDir = val
				}
			}
		}
		if st.State == "running" && st.Port > 0 {
			st.Server, err = serverInfo(st.Port)
			if err != nil {
				st.ServerErr = err.Error()
			}
		}
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(b))
	return err
}

func serverInfo(port int) (json.RawMessage, error) {
	c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer c.CloseIdleConnections()
	res, err := c.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/api/server")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("/api/server: HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return nil, errors.New("/api/server did not reply with JSON")
	}
	return b, nil
}
