package winui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// standInTray, set, makes TestStandInTray a program of its own.
const standInTray = "WATCHMYMEDIA_STAND_IN_TRAY"

// A tray an install opens again shows its icon and quits when the next
// install asks, as a standard user on a desktop that runs elevated (the
// runner's, a PC's with UAC off) as on the person's own. Run 50581192955's
// never asked for its quit event: the next install's quitter found nothing
// to ask, the tray stayed, and that install stopped as "still running in
// another Windows session".
func TestATrayOpenedAsAStandardUserShowsItsIconAndQuitsWhenAsked(t *testing.T) {
	self := elevatedDesktop(t)
	token, _, err := asUser(self)
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if said, err := standIn(0); err != nil {
		t.Fatalf("a tray of the desktop's own: %v\n%s", err, said)
	}
	if said, err := standIn(token); err != nil {
		t.Fatalf("a tray as a standard user: %v\n%s", err, said)
	}
}

// standIn runs TestStandInTray with token (the caller's own when 0), waits
// until it can be asked to quit, asks as an install does, and waits for it
// to end. It returns what the stand-in said.
func standIn(token windows.Token) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestStandInTray$")
	cmd.Env = append(os.Environ(), standInTray+"=1")
	if token != 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(token)}
	}
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer r.Close()
	cmd.Stdout, cmd.Stderr = w, w
	err = cmd.Start()
	w.Close()
	if err != nil {
		return "", err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	lines, said := make(chan string), &strings.Builder{}
	go func() {
		s := bufio.NewScanner(r)
		for s.Scan() {
			lines <- s.Text()
		}
		close(lines)
	}()
	wait := time.After(30 * time.Second)
	for ready := false; !ready; {
		select {
		case line, ok := <-lines:
			if !ok {
				return said.String(), fmt.Errorf("it stopped before it could be asked to quit: %v", <-ended)
			}
			said.WriteString(line + "\n")
			ready = line == "ready"
		case <-wait:
			_ = cmd.Process.Kill()
			return said.String(), errors.New("it wasn't ready to be asked to quit in 30 seconds")
		}
	}
	go func() { _, _ = io.Copy(io.Discard, r) }()
	if err := QuitExisting(); err != nil {
		_ = cmd.Process.Kill()
		return said.String(), fmt.Errorf("asking it to quit: %w", err)
	}
	select {
	case err := <-ended:
		if err != nil {
			return said.String(), fmt.Errorf("it ended with %w", err)
		}
		return said.String(), nil
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		return said.String(), errors.New("it was asked to quit and didn't")
	}
}

// A program of its own for standIn: what run does for a tray to be seen
// and asked to quit, in its order (the instance's mutex, a window, the
// notification-area icon, the quit event), saying which step failed.
func TestStandInTray(t *testing.T) {
	if os.Getenv(standInTray) == "" {
		t.Skip("run by TestATrayOpenedAsAStandardUserShowsItsIconAndQuitsWhenAsked")
	}
	runtime.LockOSThread()
	step := func(what string, err error) {
		if err != nil {
			fmt.Printf("couldn't %s: %v\n", what, err)
			os.Exit(3)
		}
	}
	name, err := objectName("instance")
	step("name its objects", err)
	mutex, err := windows.CreateMutex(nil, false, name)
	step("make its instance mutex", err)
	var instance windows.Handle
	step("find its module", windows.GetModuleHandleEx(0, nil, &instance))
	proc := syscall.NewCallback(func(h, m, w, l uintptr) uintptr { r, _, _ := defWindow.Call(h, m, w, l); return r })
	wc := windowClass{Instance: uintptr(instance), Proc: proc, Name: u16("WatchMyMedia.StandIn")}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, e := registerClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		step("register its window", e)
	}
	h, _, e := createWindow.Call(0, uintptr(unsafe.Pointer(wc.Name)), uintptr(unsafe.Pointer(wc.Name)), 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if h == 0 {
		step("make its window", e)
	}
	icon := iconData{Window: h, ID: 1, Flags: 1 | 2 | 4, Message: callbackMessage, Icon: shieldIcon()}
	icon.Size = uint32(unsafe.Sizeof(icon))
	if r, _, e := notifyIcon.Call(0, uintptr(unsafe.Pointer(&icon))); r == 0 {
		step("add its notification-area icon", e)
	}
	n, err := objectName("quit")
	step("name its quit event", err)
	quit, err := windows.CreateEvent(nil, 0, 0, n)
	step("make its quit event", err)
	fmt.Println("ready")
	r, err := windows.WaitForSingleObject(quit, 60000)
	notifyIcon.Call(2, uintptr(unsafe.Pointer(&icon)))
	destroyWindow.Call(h)
	windows.CloseHandle(mutex)
	if err != nil || r != windows.WAIT_OBJECT_0 {
		fmt.Println("wasn't asked to quit")
		os.Exit(4)
	}
	os.Exit(0)
}
