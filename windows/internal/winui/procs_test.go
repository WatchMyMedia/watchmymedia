package winui

import "testing"

// An update's installer checks that nothing else uses the files: not the
// app that runs it, nor the installer, nor the services it stops next.
func TestOnlyWhatStillUsesTheFilesIsBusy(t *testing.T) {
	dir := `C:\Program Files\WatchMyMedia`
	ps := []proc{
		{pid: 4, parent: 0, name: "services.exe", dir: `C:\Windows\System32`},
		{pid: 10, parent: 4, name: "WatchMyMedia.exe", dir: dir},              // the worker's service
		{pid: 11, parent: 10, name: "watchmymedia-server.exe", dir: dir},      // its program
		{pid: 20, parent: 4, name: "WatchMyMedia.exe", dir: dir},              // the update task
		{pid: 21, parent: 20, name: "WatchMyMedia-3.3.1-x64-setup.exe"},       // the installer
		{pid: 22, parent: 21, name: "WatchMyMedia.exe", dir: dir},             // the check
		{pid: 30, parent: 40, name: "WatchMyMedia.exe", dir: dir, session: 2}, // a tray
		{pid: 31, parent: 30, name: "watchmymedia-server.exe", dir: dir, session: 2},
		{pid: 50, parent: 40, name: "WatchMyMedia.exe", dir: `D:\Old\WatchMyMedia`, session: 3},
	}
	got := busy(ps, dir, 22, map[uint32]bool{10: true})
	if len(got) != 2 || got[0].pid != 30 || got[1].pid != 31 {
		t.Errorf("busy: %+v", got)
	}
	if trays := inSession(got, 2); len(trays) != 1 || trays[0].pid != 30 {
		t.Errorf("trays in session 2: %+v", trays)
	}
	// A loop in who started whom, as reused process ids can make, ends.
	loop := []proc{{pid: 1, parent: 2, name: "WatchMyMedia.exe", dir: dir}, {pid: 2, parent: 1, name: "WatchMyMedia.exe", dir: dir}}
	if got := busy(loop, dir, 9, map[uint32]bool{}); len(got) != 2 {
		t.Errorf("loop: %+v", got)
	}
}
