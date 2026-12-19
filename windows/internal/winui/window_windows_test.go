package winui

import (
	"runtime"
	"testing"

	"watchmymedia/windows/internal/worker"
)

// testWorker is a worker's tray whose program never starts.
func testWorker(t *testing.T) *workerUI {
	w := &workerUI{opts: WorkerOptions{Version: "3.3.0", DataDir: t.TempDir()}, keys: worker.Credentials{Target: "WatchMyMedia/worker-test"}}
	w.c = worker.New(worker.Config{Executable: "watchmymedia-server.exe", Dir: t.TempDir()})
	w.app = &app{version: "3.3.0", worker: w}
	return w
}

// Windows lays out setup's and Settings' templates, and they show the
// page for the worker's status: created hidden, without a loop of their
// own.
func TestSetupAndSettingsOpen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := testWorker(t)
	s := &setupWindow{w: w}
	s.window = &window{tmpl: setupTemplate(), init: s.init, command: s.command, message: s.message}
	h := s.open()
	if h == 0 {
		t.Fatal("Windows didn't make setup's window")
	}
	defer destroyWindow.Call(h)
	if !s.visible(idChoiceServer) || !s.visible(idChoiceWorker) || s.visible(idList) || s.visible(idBack) {
		t.Error("the first question doesn't show its two choices alone")
	}
	if s.text(idHeading) != "What will this PC do?" {
		t.Errorf("heading %q", s.text(idHeading))
	}
	s.act(worker.ActWorker)
	if s.visible(idChoiceServer) || !s.visible(idList) || !s.visible(idBack) || s.text(idStep) != "Step 1 of 3" {
		t.Error("choosing to help a server didn't go to the server list")
	}
	if s.enabled(idPrimary) {
		t.Error("Continue with no server chosen")
	}
	s.act(worker.ActAddress)
	if !s.visible(idAddress) || s.visible(idOther) {
		t.Error("Enter an address… didn't show the box")
	}
	s.setText(idAddress, "192.0.2.10")
	if c := s.chosen(); c == nil || c.Address != "http://192.0.2.10:27587" {
		t.Errorf("typed address: %+v", c)
	}
	s.stopBrowsing()

	set := &settingsWindow{w: w, plays: -1, starts: -1}
	set.window = &window{tmpl: settingsTemplate(), init: set.init, command: set.command, message: set.message}
	sh := set.open()
	if sh == 0 {
		t.Fatal("Windows didn't make Settings' window")
	}
	defer destroyWindow.Call(sh)
	if set.text(idSetHead) != "Not set up yet" || set.enabled(idTake) || set.enabled(idLeave) {
		t.Errorf("Settings before setup: %q, take %v", set.text(idSetHead), set.enabled(idTake))
	}
	if n := set.send(idPlays, 0x146 /* CB_GETCOUNT */, 0, 0); n != worker.MostPlays+1 {
		t.Errorf("%d plays choices", n)
	}
	if n := set.send(idStarts, 0x146, 0, 0); n != 3 {
		t.Errorf("%d starts choices", n)
	}
}
