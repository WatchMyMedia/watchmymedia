package winui

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/service"
)

// CheckInstallIdle refuses while anything but the installer, what started
// it and the services still uses this installation's files. Installation
// is per machine, but each user's app has its own mutex: files aren't
// replaced or removed while another signed-in user still uses them. It
// runs before the services stop, so that nothing stops for an install
// that can't go ahead. tray is the installed WatchMyMedia.exe, whose
// folder is the installation's.
func CheckInstallIdle(tray string) error {
	if tray == "" {
		return errors.New("no installation to check")
	}
	ps, err := processes()
	if err != nil {
		return err
	}
	if len(busy(ps, filepath.Dir(tray), uint32(os.Getpid()), servicePIDs())) > 0 {
		return errors.New("WatchMyMedia is still running in another signed-in session; quit it there before continuing")
	}
	return nil
}

// processes lists what runs, with each one's folder when it is one of
// ours.
func processes() ([]proc, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	var ps []proc
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		p := proc{pid: entry.ProcessID, parent: entry.ParentProcessID, name: windows.UTF16ToString(entry.ExeFile[:])}
		if ours(p.name) {
			if p.dir, err = imageDir(p.pid); errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				continue // it ended as Windows listed it
			} else if err != nil {
				return nil, err
			}
			_ = windows.ProcessIdToSessionId(p.pid, &p.session)
		}
		ps = append(ps, p)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return ps, nil
}

func imageDir(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err = windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return filepath.Dir(windows.UTF16ToString(buf[:n])), nil
}

// servicePIDs is the processes the two services run in, which the
// installer stops itself.
func servicePIDs() map[uint32]bool {
	set := map[uint32]bool{}
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return set
	}
	defer windows.CloseServiceHandle(m)
	for _, name := range []string{service.Name, service.WorkerName} {
		s, err := windows.OpenService(m, windows.StringToUTF16Ptr(name), windows.SERVICE_QUERY_STATUS)
		if err != nil {
			continue
		}
		var st windows.SERVICE_STATUS_PROCESS
		var n uint32
		if windows.QueryServiceStatusEx(s, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &n) == nil && st.ProcessId != 0 {
			set[st.ProcessId] = true
		}
		windows.CloseServiceHandle(s)
	}
	return set
}
