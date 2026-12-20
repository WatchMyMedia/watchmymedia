package winui

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// A tray makes its quit and open events with its instance mutex, before
// anything else it does as it starts, and a second claim finds it running.
func TestATrayCanBeAskedToQuitFromItsFirstStep(t *testing.T) {
	held, err := claim()
	if err != nil {
		t.Fatal(err)
	}
	defer held.close()
	for _, kind := range []string{"quit", "open"} {
		n, _ := objectName(kind)
		h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, n)
		if err != nil {
			t.Fatalf("no %s event with the instance mutex: %v", kind, err)
		}
		windows.CloseHandle(h)
	}
	if _, err := claim(); !errors.Is(err, errRunning) {
		t.Fatalf("a second claim: %v", err)
	}
}

// A tray that holds its instance mutex but hasn't made its quit event yet
// is starting: an install's quitter waits for the event and asks, where it
// used to take that tray for none and let the installer find it running
// (run 50581192955).
func TestAStartingTrayIsWaitedForNotTakenForNone(t *testing.T) {
	name, _ := objectName("instance")
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Bool
	go func() {
		time.Sleep(300 * time.Millisecond)
		n, _ := objectName("quit")
		quit, err := windows.CreateEvent(nil, 0, 0, n)
		if err != nil {
			windows.CloseHandle(mutex)
			return
		}
		if r, _ := windows.WaitForSingleObject(quit, 5000); r == windows.WAIT_OBJECT_0 {
			asked.Store(true)
		}
		windows.CloseHandle(quit)
		windows.CloseHandle(mutex)
	}()
	if err := QuitExisting(); err != nil || !asked.Load() {
		t.Fatalf("asked %v: %v", asked.Load(), err)
	}
}

// One that never makes it can't be asked, which is an error, not success.
func TestATrayThatCantBeAskedToQuitIsAnError(t *testing.T) {
	name, _ := objectName("instance")
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(mutex)
	defer func(d time.Duration) { signalWait = d }(signalWait)
	signalWait = 300 * time.Millisecond
	if err := QuitExisting(); err == nil {
		t.Fatal("took a tray it couldn't ask for none")
	}
}
