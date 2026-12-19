package winui

import (
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/worker"
)

// A second copy hands the page's address to this account's running tray,
// which reads it again: a grant arrives whole, and anything else is
// refused there too.
func TestTheApprovalAddressReachesTheRunningTray(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var got []worker.Link
	proc := syscall.NewCallback(func(h uintptr, m uint32, wp, lp uintptr) uintptr {
		if m == wmCopyData {
			l, ok := takeLink(lp)
			if !ok {
				return 0
			}
			got = append(got, l)
			return 1
		}
		return call(defWindow, h, uintptr(m), wp, lp)
	})
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		t.Fatal(err)
	}
	class := "WatchMyMedia.LinkTest." + strconv.Itoa(windows.Getpid())
	wc := windowClass{Instance: uintptr(instance), Proc: proc, Name: u16(class)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		t.Fatal(err)
	}
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(wc.Name)), uintptr(unsafe.Pointer(wc.Name)), 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if h == 0 {
		t.Fatal(err)
	}
	defer destroyWindow.Call(h)

	const grant = "watchmymedia-worker://approved?request=0123456789abcdef&grant=AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdE"
	if !handLink(grant, class, 0) || len(got) != 1 || got[0].Grant == nil ||
		*got[0].Grant != (worker.Grant{Request: "0123456789abcdef", Grant: "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdE"}) {
		t.Fatalf("the tray took %+v", got)
	}
	for _, raw := range []string{"watchmymedia-worker://approved?grant=x", `watchmymedia-worker://approved" -service worker-remove`, "https://example.com"} {
		if handLink(raw, class, 0) {
			t.Errorf("the tray took %q", raw)
		}
	}
	// Its own window, and a class nobody runs, take nothing.
	if handLink(grant, class, uint32(windows.Getpid())) || handLink(grant, class+".none", 0) || len(got) != 1 {
		t.Errorf("handed to %+v", got)
	}
	// Data of another kind, or too long, is not read.
	b := []byte(grant)
	for _, cd := range []copyData{{Data: 1, Size: uint32(len(b)), Ptr: uintptr(unsafe.Pointer(&b[0]))}, {Data: linkData, Size: worker.MaxLink + 1, Ptr: uintptr(unsafe.Pointer(&b[0]))}} {
		if _, ok := takeLink(uintptr(unsafe.Pointer(&cd))); ok {
			t.Errorf("read %+v", cd)
		}
	}
	runtime.KeepAlive(b)
}
