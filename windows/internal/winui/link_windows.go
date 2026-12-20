package winui

import (
	"context"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/worker"
)

// The approval page hands the browser back to WatchMyMedia
// (worker.LinkScheme). A second copy, which the browser starts, passes the
// address to this account's running tray in a WM_COPYDATA message, the
// native way to hand a window data; the tray reads it again as strictly,
// brings setup forward and finishes the approval with its grant.

const (
	trayClass  = "WatchMyMedia.Tray"
	wmCopyData = 0x4A
	// linkData marks a WM_COPYDATA that carries the page's address.
	linkData = 0x574D4D4C
)

// copyData is COPYDATASTRUCT.
type copyData struct {
	Data uintptr
	Size uint32
	Ptr  uintptr
}

var (
	findWindowEx       = user32.NewProc("FindWindowExW")
	sendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
	windowProcess      = user32.NewProc("GetWindowThreadProcessId")
)

// HandLink passes raw, an address worker.ParseLink took, to this account's
// running tray, and reports whether one took it. A server's tray takes none:
// the caller then opens it as any second launch does.
func HandLink(raw string) bool { return handLink(raw, trayClass, uint32(os.Getpid())) }

func handLink(raw, class string, self uint32) bool {
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || raw == "" || len(raw) > worker.MaxLink {
		return false
	}
	b := []byte(raw)
	name := u16(class)
	var after uintptr
	for {
		h, _, _ := findWindowEx.Call(0, after, uintptr(unsafe.Pointer(name)), 0)
		if h == 0 {
			return false
		}
		after = h
		var pid uint32
		windowProcess.Call(h, uintptr(unsafe.Pointer(&pid)))
		// Another account's tray, in this session through Run as, is not
		// this person's.
		if pid == 0 || pid == self || !runsAs(pid, me.User.Sid) {
			continue
		}
		cd := copyData{Data: linkData, Size: uint32(len(b)), Ptr: uintptr(unsafe.Pointer(&b[0]))}
		var result uintptr
		// SMTO_ABORTIFHUNG: a tray that doesn't answer isn't waited on.
		r, _, _ := sendMessageTimeout.Call(h, wmCopyData, 0, uintptr(unsafe.Pointer(&cd)), 0x0002, 5000, uintptr(unsafe.Pointer(&result)))
		runtime.KeepAlive(b)
		return r != 0 && result == 1
	}
}

// runsAs: process pid runs as the account sid.
func runsAs(pid uint32, sid *windows.SID) bool {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var t windows.Token
	if windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t) != nil {
		return false
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	return err == nil && u.User.Sid.Equals(sid)
}

// takeLink reads the page's address from a WM_COPYDATA's lParam, if it
// carries one, as strictly as the command line.
func takeLink(lp uintptr) (worker.Link, bool) {
	if lp == 0 {
		return worker.Link{}, false
	}
	cd := *(**copyData)(unsafe.Pointer(&lp)) // the message's COPYDATASTRUCT
	if cd.Data != linkData || cd.Size == 0 || cd.Size > worker.MaxLink || cd.Ptr == 0 {
		return worker.Link{}, false
	}
	data := *(**byte)(unsafe.Pointer(&cd.Ptr))
	return worker.ParseLink(string(unsafe.Slice(data, cd.Size)))
}

// grantWait is how long a grant lasts on the server.
const grantWait = 2 * time.Minute

// link takes the page's address: setup comes forward, and a grant is
// redeemed. Setup moves on from the status; a grant not taken leaves it on
// its code, and says nothing.
func (w *workerUI) link(l worker.Link) {
	w.openMain()
	if l.Grant != nil {
		go w.redeem(*l.Grant)
	}
}

func (w *workerUI) redeem(g worker.Grant) {
	ctx, cancel := context.WithTimeout(context.Background(), grantWait)
	defer cancel()
	_ = w.c.Redeem(ctx, g)
}
