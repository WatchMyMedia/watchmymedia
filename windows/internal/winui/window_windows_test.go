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
	if !s.visible(idChoiceServer) || !s.visible(idChoiceWorker) || s.visible(idList) {
		t.Error("the first question doesn't show its two choices alone")
	}
	if s.text(idHeading) != "What will this PC do?" || s.text(idChoiceWorker) != "Help my server convert video" || s.text(idPrimary) != "Continue" {
		t.Errorf("the first question: %q %q %q", s.text(idHeading), s.text(idChoiceWorker), s.text(idPrimary))
	}
	// The first launch: Quit at the far left, no Back, and helping picked.
	if !s.visible(idOther) || s.text(idOther) != "Quit" || s.visible(idBack) || !s.checked(idChoiceWorker) || s.checked(idChoiceServer) {
		t.Errorf("the first launch's buttons: %q", s.text(idOther))
	}
	s.act(worker.ActRole)
	if s.visible(idChoiceServer) || !s.visible(idList) || !s.visible(idBack) || s.text(idBack) != "Back" || s.text(idStep) != "Step 1 of 3" {
		t.Error("Continue, with helping picked, didn't go to the server list")
	}
	if !s.visible(idUnder) || s.text(idUnder) != "Enter an address…" || s.text(idUnderNote) != "For one on another part of your network." {
		t.Errorf("under the list: %q %q", s.text(idUnder), s.text(idUnderNote))
	}
	if s.enabled(idPrimary) {
		t.Error("Continue with no server chosen")
	}
	// A server below the floor is listed, and can't be chosen.
	s.browsed.Lock()
	s.found = []worker.Server{{ID: "srv-2", Name: "Jo's laptop", Address: "http://192.0.2.40:27587", Version: "3.2.3"}}
	s.browsed.Unlock()
	s.render()
	if n := s.send(idList, 0x18b /* LB_GETCOUNT */, 0, 0); n != 1 || s.chosen() != nil || s.enabled(idPrimary) {
		t.Errorf("a server below the floor: %d listed, chosen %+v", n, s.chosen())
	}
	s.send(idList, lbSetCurSel, 0, 0)
	if s.chosen() != nil {
		t.Error("a server below the floor was chosen")
	}
	s.act(worker.ActAddress)
	if !s.visible(idAddress) || s.visible(idUnder) {
		t.Error("Enter an address… didn't show the box")
	}
	s.setText(idAddress, "192.0.2.10")
	if c := s.chosen(); c == nil || c.Address != "http://192.0.2.10:27587" {
		t.Errorf("typed address: %+v", c)
	}
	s.stopBrowsing()

	set := &settingsWindow{w: w, starts: -1}
	set.window = &window{tmpl: settingsTemplate(), init: set.init, command: set.command, message: set.message}
	sh := set.open()
	if sh == 0 {
		t.Fatal("Windows didn't make Settings' window")
	}
	defer destroyWindow.Call(sh)
	if set.text(idSetHead) != "Not set up yet" || set.enabled(idTake) || set.enabled(idLeave) || set.enabled(idTakeLabel) || set.enabled(idUpdateHelp) {
		t.Errorf("Settings before setup: %q, take %v", set.text(idSetHead), set.enabled(idTake))
	}
	if set.text(idSetTitle) != "Settings" || set.text(idConverting) != "Converting" || set.text(idThisPC) != "This PC" ||
		set.text(idUpdateLabel) != "Update automatically" || set.text(idUpdate) != "On" || set.text(idOpen) != "Open server" || set.enabled(idOpen) {
		t.Errorf("Settings' words: %q %q %q %q %q", set.text(idSetTitle), set.text(idConverting), set.text(idThisPC), set.text(idUpdateLabel), set.text(idUpdate))
	}
	// Not measured yet: Automatic alone, as every app offers it.
	if n := set.send(idPlays, 0x146 /* CB_GETCOUNT */, 0, 0); n != uintptr(len(worker.PlaysChoices(0, 0))) || n != 1 {
		t.Errorf("%d plays choices", n)
	}
	if n := set.send(idStarts, 0x146, 0, 0); n != 3 {
		t.Errorf("%d starts choices", n)
	}
}

// A release is stamped with its tag, v3.3.0; the tray shows 3.3.0.
func TestTheTrayShowsItsVersionBare(t *testing.T) {
	for _, v := range []string{"v3.3.0", "3.3.0", " v3.3.0 "} {
		if got := newApp(v).version; got != "3.3.0" {
			t.Errorf("%q shows as %q", v, got)
		}
	}
	if got := newApp("development").version; got != "development" {
		t.Errorf("a development build shows as %q", got)
	}
}
