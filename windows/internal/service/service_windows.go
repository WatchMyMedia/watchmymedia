package service

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Run carries out one -service action. Every action but status, prep and
// cleanup needs an elevated administrator.
func Run(action string, o Options) error {
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.Pipe != "" {
		link, asker, err := Dial(o.Pipe)
		if err != nil {
			return err
		}
		defer link.Close()
		o.Link = link
		if asker != 0 {
			if local, err := asker.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); err == nil {
				o.To = filepath.Join(local, Name)
			}
			asker.Close()
		}
	}
	switch action {
	case "install":
		return install(o)
	case "start":
		return Start()
	case "stop":
		return Stop()
	case "remove":
		return remove(o)
	case "grant":
		return grantAll(o.Paths, o.Write)
	case "status":
		return status(o.Out)
	case "prep":
		return prepFile(o)
	case "switch":
		return switchTo(o)
	case "switch-back":
		return switchBack(o)
	case "cleanup":
		return Cleanup(o.DataDir)
	case "other-port":
		return UseOtherPort()
	case "worker-install":
		return installWorker(o)
	case "worker-remove":
		return removeWorker(o)
	case "worker-start":
		return StartWorker()
	case "worker-stop":
		return StopWorker()
	case "worker-run":
		return runWorker(o)
	case "worker-control":
		return workerControl(o)
	case "worker-keep-awake":
		return workerKeepAwake(o)
	case "worker-update":
		return updateWorker(o)
	case "update-task":
		return AddUpdateTask(o.Tray)
	case "update-task-remove":
		return RemoveUpdateTask()
	}
	return fmt.Errorf("unknown -service action %q (install, start, stop, status, grant, remove, prep, switch, switch-back, cleanup, other-port, or worker-install, worker-remove, worker-start, worker-stop, worker-control, worker-keep-awake, worker-update, update-task, update-task-remove)", action)
}

func install(o Options) error {
	// An update keeps the port the service has.
	if o.Port == 0 {
		o.Port = 27587
		if st, err := Query(); err == nil && st.Installed && st.Port != 0 {
			o.Port = st.Port
		}
	}
	if err := makeService(o.Server, o.DataDir, o.Port); err != nil {
		return err
	}
	if o.MigrateFrom != "" {
		if err := Migrate(o.MigrateFrom, o.DataDir); err != nil {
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

// serviceSDDL is who may do what to the service: SYSTEM and Administrators
// as Windows gives them by default, and the PC's signed-in users may also
// start and stop it (RP, WP) beside querying it and sending it the
// "use another port" control (CR), so the tray needs no prompt for those.
const serviceSDDL = "D:(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)(A;;CCLCSWRPWPLOCRRC;;;IU)(A;;CCLCSWLOCRRC;;;SU)"

// makeService makes the service, or brings an existing one up to date,
// and its data folder. Upgrades call it again with the data in place.
func makeService(server, dataDir string, port int) error {
	if port < 1 || port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	err := ensureService(Name, mgr.Config{DisplayName: "WatchMyMedia server",
		Description: "Serves your WatchMyMedia library before anyone signs in.", ServiceStartName: Account}, server)
	if err != nil {
		return err
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+Name, registry.SET_VALUE)
	if err != nil {
		return &stepError{"RegOpenKey", err}
	}
	err = k.SetStringsValue("Environment", Environment(dataDir, filepath.Dir(server), port))
	k.Close()
	if err != nil {
		return &stepError{"RegSetValue", err}
	}
	// Before copying anything in, so the copies inherit its permissions.
	return dataFolders(dataDir)
}

// dataFolders makes the data folder its own permissions, inherited by
// nothing above it: the service's account, SYSTEM and Administrators have
// full control, and no one else can read it (it holds password hashes,
// sessions and API keys). The account needs full control, not just modify:
// the server gives the folders it keeps keys in (Plex grants, AI keys)
// permissions of their own, which takes WRITE_DAC. Its Logs folder the
// PC's users may also read, for the tray's Show logs.
func dataFolders(dataDir string) error {
	sid, err := accountSID()
	if err != nil {
		return err
	}
	// A data folder chosen elsewhere may be the first in its parent.
	if err = os.MkdirAll(filepath.Dir(dataDir), 0o755); err != nil {
		return &stepError{"CreateDirectory", err}
	}
	if err = secureDir(dataDir, folderSDDL(sid, ""), sid); err != nil {
		return &stepError{"CreateDirectory", err}
	}
	if err = secureDir(filepath.Join(dataDir, "Logs"), folderSDDL(sid, usersRead), sid); err != nil {
		return &stepError{"CreateDirectory", err}
	}
	return nil
}

// ensureService makes a service of WatchMyMedia's, or brings it up to
// date: it starts automatically once the network is up, under its virtual
// account, which the PC's users may start and stop (serviceSDDL), and
// Windows restarts it after a failure.
func ensureService(name string, cfg mgr.Config, exe string, args ...string) error {
	// It runs exe as its account, so only administrators may change exe.
	if err := installDirClosed(exe); err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return &stepError{"OpenSCManager", err}
	}
	defer m.Disconnect()
	cfg.StartType = mgr.StartAutomatic
	cfg.DelayedAutoStart = true // after the network and the other automatic services
	cfg.ErrorControl = mgr.ErrorNormal
	cfg.SidType = windows.SERVICE_SID_TYPE_UNRESTRICTED
	s, err := m.OpenService(name)
	if err == nil {
		c, e := s.Config()
		if e == nil {
			cfg.BinaryPathName = syscallEscape(exe)
			for _, a := range args {
				cfg.BinaryPathName += " " + syscall.EscapeArg(a)
			}
			cfg.ServiceType = c.ServiceType
			e = s.UpdateConfig(cfg)
		}
		if e != nil {
			s.Close()
			return &stepError{"ChangeServiceConfig", e}
		}
	} else if s, err = m.CreateService(name, exe, cfg, args...); err != nil {
		return &stepError{"CreateService", err}
	}
	defer s.Close()
	sd, err := windows.SecurityDescriptorFromString(serviceSDDL)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err = windows.SetSecurityInfo(s.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		return &stepError{"SetServiceObjectSecurity", err}
	}
	if err = requirePrivileges(s.Handle, servicePrivileges...); err != nil {
		return &stepError{"ChangeServiceConfig2", err}
	}
	// Windows restarts a server that crashes or stops with an error twice,
	// a minute apart, then gives up until a day has passed without one; the
	// tray then says it failed.
	if err = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: time.Minute},
		{Type: mgr.ServiceRestart, Delay: time.Minute},
		{Type: mgr.NoAction},
	}, 24*60*60); err != nil {
		return &stepError{"ChangeServiceConfig2", err}
	}
	if err = s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return &stepError{"ChangeServiceConfig2", err}
	}
	return nil
}

// stepError is a failure with the Windows call it came from, for the
// reference line the tray shows: "CreateService, error 5".
type stepError struct {
	Step string
	Err  error
}

func (e *stepError) Error() string { return e.Step + ": " + e.Err.Error() }
func (e *stepError) Unwrap() error { return e.Err }

// reference is the step and Windows' error number of a failure: none
// without a number, as a step alone is nothing to look up. A folder
// refused says what's wrong in words, and its reference is its time.
func reference(err error) string {
	var n windows.Errno
	if !errors.As(err, &n) {
		return ""
	}
	var se *stepError
	if errors.As(err, &se) {
		return fmt.Sprintf("%s, error %d", se.Step, uint32(n))
	}
	return fmt.Sprintf("error %d", uint32(n))
}

// syscallEscape quotes the server's path as CreateService does.
func syscallEscape(p string) string {
	if strings.ContainsAny(p, " \t\"") {
		return `"` + p + `"`
	}
	return p
}

func accountSID() (*windows.SID, error) { return lookupAccount(Account) }

func lookupAccount(account string) (*windows.SID, error) {
	sid, _, _, err := windows.LookupSID("", account)
	if err != nil {
		return nil, fmt.Errorf("look up %s (is the service installed?): %w", account, err)
	}
	return sid, nil
}

// Grant gives the service's account access to a library folder and
// everything in it, adding to the permissions it has: read, or read and
// write for a recordings folder.
func Grant(path string, write bool) error {
	if path == "" {
		return errors.New("-service grant needs -path")
	}
	sid, err := accountSID()
	if err != nil {
		return err
	}
	mask := uint32(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE)
	if write {
		mask |= windows.FILE_GENERIC_WRITE | windows.DELETE
	}
	return addAccess(path, sid, mask, windows.TRUSTEE_IS_WELL_KNOWN_GROUP)
}

// Revoke takes back what Grant gave.
func Revoke(path string) error {
	sid, err := accountSID()
	if err != nil {
		return err
	}
	return changeAccess(path, windows.EXPLICIT_ACCESS{
		AccessMode: windows.REVOKE_ACCESS,
		Trustee:    windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_WELL_KNOWN_GROUP, TrusteeValue: windows.TrusteeValueFromSID(sid)},
	})
}

func addAccess(path string, sid *windows.SID, mask uint32, kind windows.TRUSTEE_TYPE) error {
	return changeAccess(path, windows.EXPLICIT_ACCESS{
		AccessPermissions: windows.ACCESS_MASK(mask),
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee:           windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: kind, TrusteeValue: windows.TrusteeValueFromSID(sid)},
	})
}

func changeAccess(path string, entry windows.EXPLICIT_ACCESS) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	old, _, err := sd.DACL()
	if err != nil {
		return err
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{entry}, old)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// grantAll gives access to each folder, read or read and write, and says
// which it couldn't.
func grantAll(read, write []string) error {
	if len(read) == 0 && len(write) == 0 {
		return errors.New("-service grant needs -path or -write")
	}
	var errs []error
	for _, p := range read {
		if err := Grant(p, false); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
		}
	}
	for _, p := range write {
		if err := Grant(p, true); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
		}
	}
	return errors.Join(errs...)
}

func open(access uint32) (*mgr.Mgr, *mgr.Service, error) { return openService(Name, access) }

// openService opens a service with only the access asked for, which the
// PC's users have for querying, starting and stopping WatchMyMedia's.
func openService(service string, access uint32) (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, err
	}
	name, _ := windows.UTF16PtrFromString(service)
	h, err := windows.OpenService(m.Handle, name, access)
	if err != nil {
		m.Disconnect()
		return nil, nil, err
	}
	return m, &mgr.Service{Name: service, Handle: h}, nil
}

// Start starts the service and waits for Windows to say it runs. The PC's
// signed-in users may (serviceSDDL).
func Start() error { return startService(Name) }

func startService(name string) error {
	m, s, err := openService(name, windows.SERVICE_START|windows.SERVICE_QUERY_STATUS)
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

// Stop stops the service and waits for it to end.
func Stop() error { return stopNamed(Name) }

func stopNamed(name string) error {
	m, s, err := openService(name, windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS)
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

// Restart stops the service if it runs and starts it again.
func Restart() error {
	if err := Stop(); err != nil {
		return err
	}
	return Start()
}

// UseOtherPort asks a service whose port another app holds to listen on a
// free one, which it keeps.
func UseOtherPort() error {
	m, s, err := open(windows.SERVICE_USER_DEFINED_CONTROL)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	_, err = s.Control(useOtherPort)
	return err
}

// useOtherPort is the server's user-defined control for it
// (server/cmd/server/service_windows.go).
const useOtherPort = svc.Cmd(128)

// remove stops and deletes the service, keeping its data folder unless
// asked to delete it too.
func remove(o Options) error {
	if err := deleteService(); err != nil {
		return err
	}
	if o.RemoveData {
		return forceRemoveAll(o.DataDir, "")
	}
	return nil
}

func deleteService() error { return deleteNamed(Name) }

func deleteNamed(name string) error {
	m, s, err := openService(name, windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS|windows.DELETE)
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
		h, e := m.OpenService(name)
		if e != nil {
			return nil
		}
		h.Close()
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("the service is still listed after removing it")
}

// Status is the service as the tray and -service status see it. It needs
// no elevation: the PC's users may query a service, read its settings in
// the registry and its logs.
type Status struct {
	Installed bool   `json:"installed"`
	State     string `json:"state,omitempty"` // stopped, starting, stopping, running
	PID       uint32 `json:"pid,omitempty"`
	Account   string `json:"account,omitempty"`
	StartType uint32 `json:"startType,omitempty"`
	Delayed   bool   `json:"delayedAutoStart,omitempty"`
	// Port is the port the service listens on, or the one it is set to
	// while it listens on none.
	Port int `json:"port,omitempty"`
	// Listening: the service's process has the port open. Conflict:
	// it runs, but another program has its port.
	Listening bool   `json:"listening,omitempty"`
	Conflict  bool   `json:"conflict,omitempty"`
	DataDir   string `json:"dataDir,omitempty"`
	// Failed: Windows stopped it after an error and stopped restarting it,
	// at about FailedAt (when its log was last written).
	Failed    bool            `json:"failed,omitempty"`
	FailedAt  time.Time       `json:"failedAt,omitzero"`
	ExitCode  uint32          `json:"exitCode,omitempty"`
	Specific  uint32          `json:"serviceExitCode,omitempty"`
	Server    json.RawMessage `json:"server,omitempty"`
	ServerErr string          `json:"serverError,omitempty"`
}

var states = map[svc.State]string{svc.Stopped: "stopped", svc.StartPending: "starting", svc.StopPending: "stopping", svc.Running: "running"}

// Query reads the service's state without elevation.
func Query() (Status, error) {
	st := Status{}
	m, s, err := open(windows.SERVICE_QUERY_STATUS | windows.SERVICE_QUERY_CONFIG)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	defer m.Disconnect()
	defer s.Close()
	st.Installed = true
	q, err := s.Query()
	if err != nil {
		return st, err
	}
	st.State, st.PID, st.ExitCode, st.Specific = states[q.State], q.ProcessId, q.Win32ExitCode, q.ServiceSpecificExitCode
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
	if st.State == "running" && st.PID != 0 {
		ports, owners := listeners()
		if p := ports[st.PID]; len(p) > 0 {
			st.Listening = true
			if !slices.Contains(p, st.Port) {
				st.Port = p[0] // moved to another port (the server's service-port)
			}
		} else if owner, ok := owners[st.Port]; ok && owner != st.PID {
			st.Conflict = true
		}
	}
	// Stopped by someone: exit 0. Never started since boot: 1077. Anything
	// else stopped it, and Windows gave up restarting it.
	if st.State == "stopped" && st.ExitCode != 0 && st.ExitCode != uint32(windows.ERROR_SERVICE_NEVER_STARTED) {
		st.Failed = true
		if st.DataDir != "" {
			if info, e := os.Stat(filepath.Join(st.DataDir, "Logs", "server.log")); e == nil {
				st.FailedAt = info.ModTime()
			}
		}
	}
	return st, nil
}

func status(out io.Writer) error {
	st, err := Query()
	if err != nil {
		return err
	}
	if st.Listening {
		st.Server, err = serverInfo(st.Port)
		if err != nil {
			st.ServerErr = err.Error()
		}
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(b))
	return err
}

var (
	iphlpapi            = windows.NewLazySystemDLL("iphlpapi.dll")
	getExtendedTCPTable = iphlpapi.NewProc("GetExtendedTcpTable")
)

// listeners are the TCP ports each process listens on, IPv4 and IPv6, and
// which process has each port.
func listeners() (byPID map[uint32][]int, byPort map[int]uint32) {
	byPID, byPort = map[uint32][]int{}, map[int]uint32{}
	for _, family := range []uintptr{windows.AF_INET, windows.AF_INET6} {
		var size uint32
		getExtendedTCPTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, family, 3 /* TCP_TABLE_OWNER_PID_LISTENER */, 0)
		if size == 0 {
			continue
		}
		buf := make([]byte, size+1024)
		size = uint32(len(buf))
		if r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, family, 3, 0); r != 0 {
			continue
		}
		n := int(binary.LittleEndian.Uint32(buf))
		// MIB_TCPROW_OWNER_PID is six DWORDs, the port third; the IPv6 row
		// is 56 bytes with the port at 20 and the process at 52.
		rowSize, portAt, pidAt := 24, 8, 20
		if family == windows.AF_INET6 {
			rowSize, portAt, pidAt = 56, 20, 52
		}
		for i := range n {
			row := buf[4+i*rowSize:]
			if len(row) < rowSize {
				break
			}
			port := int(binary.BigEndian.Uint16(row[portAt:]))
			pid := binary.LittleEndian.Uint32(row[pidAt:])
			if !slices.Contains(byPID[pid], port) {
				byPID[pid] = append(byPID[pid], port)
			}
			byPort[port] = pid
		}
	}
	return byPID, byPort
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

// servicePrivileges are all the services use: passing through folders, and
// naming the objects the tray finds them by. Windows takes the account's
// others, such as acting as a client that connects, from their processes.
var servicePrivileges = []string{"SeChangeNotifyPrivilege", "SeCreateGlobalPrivilege"}

// requirePrivileges keeps a service to names (SERVICE_REQUIRED_PRIVILEGES_INFO,
// which x/sys doesn't define).
func requirePrivileges(s windows.Handle, names ...string) error {
	var multi []uint16
	for _, n := range names {
		u, err := windows.UTF16FromString(n)
		if err != nil {
			return err
		}
		multi = append(multi, u...)
	}
	multi = append(multi, 0)
	info := struct{ privileges *uint16 }{&multi[0]}
	return windows.ChangeServiceConfig2(s, windows.SERVICE_CONFIG_REQUIRED_PRIVILEGES_INFO, (*byte)(unsafe.Pointer(&info)))
}
