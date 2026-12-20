package winui

import (
	"encoding/binary"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows of the app's own, for the worker's setup and its Settings: Win32
// dialogs built from a template in memory, so Windows lays them out in its
// dialog units, scales them for the screen and moves focus with Tab and
// the arrow keys. Each runs on a thread of its own, as the task dialogs do,
// and the tray's thread posts to it when the worker's status changes.

var (
	dialogBoxIndirect    = user32.NewProc("DialogBoxIndirectParamW")
	createDialogIndirect = user32.NewProc("CreateDialogIndirectParamW")
	endDialog            = user32.NewProc("EndDialog")
	getDlgItem           = user32.NewProc("GetDlgItem")
	setWindowText        = user32.NewProc("SetWindowTextW")
	getWindowText        = user32.NewProc("GetWindowTextW")
	getWindowTextLength  = user32.NewProc("GetWindowTextLengthW")
	showWindow           = user32.NewProc("ShowWindow")
	enableWindow         = user32.NewProc("EnableWindow")
	setFocus             = user32.NewProc("SetFocus")
	getWindowLongPtr     = user32.NewProc("GetWindowLongPtrW")
	getFocus             = user32.NewProc("GetFocus")
	isWindowEnabled      = user32.NewProc("IsWindowEnabled")
	getDpiForWindow      = user32.NewProc("GetDpiForWindow")
	initCommonControls   = comctl32.NewProc("InitCommonControlsEx")
	gdi32                = windows.NewLazySystemDLL("gdi32.dll")
	createFontIndirect   = gdi32.NewProc("CreateFontIndirectW")
	deleteObject         = gdi32.NewProc("DeleteObject")
	getObject            = gdi32.NewProc("GetObjectW")
)

// Messages and styles the windows use.
const (
	wmInitDialog    = 0x110
	wmCommand       = 0x111
	wmClose         = 0x10
	wmDestroy       = 0x2
	wmSetFont       = 0x30
	wmGetFont       = 0x31
	wmSetIcon       = 0x80
	wmDpiChanged    = 0x2e0
	wmApp           = 0x8000
	msgRefresh      = wmApp + 0x100 // the worker's status changed
	msgServers      = wmApp + 0x101 // the servers found changed
	msgNetwork      = wmApp + 0x102 // whether the network is public is known
	msgLooked       = wmApp + 0x103 // looked long enough to say none were found
	msgFonts        = wmApp + 0x104 // made again for a new DPI
	msgGo           = wmApp + 0x105 // go to the step in wParam
	wsChild         = 0x40000000
	wsVisible       = 0x10000000
	wsDisabled      = 0x08000000
	wsTabStop       = 0x00010000
	wsGroup         = 0x00020000
	wsBorder        = 0x00800000
	wsVScroll       = 0x00200000
	wsPopup         = 0x80000000
	wsCaption       = 0x00C00000
	wsSysMenu       = 0x00080000
	wsMinimizeBox   = 0x00020000
	wsExAppWindow   = 0x00040000
	dsSetFont       = 0x40
	dsModalFrame    = 0x80
	dsCenter        = 0x800
	bsPushButton    = 0
	bsDefPush       = 1
	bsAutoCheck     = 3
	bsAutoRadio     = 9
	bsLeftText      = 0x20
	bsRight         = 0x200
	bnClicked       = 0
	bmGetCheck      = 0xf0
	bmSetCheck      = 0xf1
	bcmSetShield    = 0x160c
	ssLeft          = 0
	ssCenter        = 1
	ssIcon          = 3
	ssNoPrefix      = 0x80
	ssEditControl   = 0x2000
	stmSetIcon      = 0x170
	esAutoHScroll   = 0x80
	enKillFocus     = 0x200
	emSetCueBnr     = 0x1501
	emLimitText     = 0xc5
	lbsNotify       = 0x1
	lbsTabStops     = 0x80
	lbsNoIntegral   = 0x100
	lbAddString     = 0x180
	lbReset         = 0x184
	lbSetCurSel     = 0x186
	lbGetCurSel     = 0x188
	lbnSelChange    = 1
	lbnDblClk       = 2
	cbsDropList     = 3
	cbAddString     = 0x143
	cbGetCurSel     = 0x147
	cbReset         = 0x14b
	cbSetCurSel     = 0x14e
	cbSetMinVisible = 0x1701
	cbGetMinVisible = 0x1702
	cbnSelChange    = 1
	pbsMarquee      = 0x08
	pbmSetMarquee   = 0x40a
	pbmSetPos       = 0x402
	pbmSetRange32   = 0x406
	ssOwnerDraw     = 0xd
	ssCenterImage   = 0x200
	wmTimer         = 0x113
	swHide          = 0
	swShow          = 5
)

// Class atoms of the controls a template names.
const (
	classButton   = 0x80
	classEdit     = 0x81
	classStatic   = 0x82
	classListBox  = 0x83
	classComboBox = 0x85
)

// control is one item of a template, in dialog units.
type control struct {
	id             uint16
	class          any // a class atom or a class name
	text           string
	style, exStyle uint32
	x, y, cx, cy   int16
}

// template is a DLGTEMPLATEEX with its items, in Segoe UI 9.
func template(title string, cx, cy int16, controls []control) []byte {
	var b []byte
	u16 := func(v uint16) { b = binary.LittleEndian.AppendUint16(b, v) }
	u32 := func(v uint32) { b = binary.LittleEndian.AppendUint32(b, v) }
	str := func(s string) {
		for _, r := range utf16.Encode([]rune(s)) {
			u16(r)
		}
		u16(0)
	}
	align := func() {
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	u16(1)      // dlgVer
	u16(0xffff) // signature
	u32(0)      // helpID
	u32(wsExAppWindow)
	u32(wsPopup | wsCaption | wsSysMenu | wsMinimizeBox | dsSetFont | dsModalFrame | dsCenter)
	u16(uint16(len(controls)))
	u16(0)
	u16(0)
	u16(uint16(cx))
	u16(uint16(cy))
	u16(0) // no menu
	u16(0) // the dialog class
	str(title)
	u16(9)   // points
	u16(400) // weight
	b = append(b, 0, 1)
	str("Segoe UI")
	for _, c := range controls {
		align()
		u32(0) // helpID
		u32(c.exStyle)
		u32(wsChild | c.style)
		u16(uint16(c.x))
		u16(uint16(c.y))
		u16(uint16(c.cx))
		u16(uint16(c.cy))
		u32(uint32(c.id))
		switch class := c.class.(type) {
		case int:
			u16(0xffff)
			u16(uint16(class))
		case string:
			str(class)
		}
		str(c.text)
		u16(0) // no creation data
	}
	return b
}

// window is a dialog of the app's own and what it does with its messages.
type window struct {
	hwnd uintptr
	tmpl []byte
	init func(w *window)
	// command handles WM_COMMAND: the control, and what happened to it.
	command func(w *window, id, code uint16) bool
	// message handles other messages: msgRefresh and the rest.
	message func(w *window, msg uint32, wp, lp uintptr) bool
	// closed runs once the window is gone.
	closed func(w *window)
	fonts  map[int]uintptr // percent of the dialog's font → font, bold
}

var (
	windowsMu sync.Mutex
	byRef     = map[uintptr]*window{}
	byHWND    = map[uintptr]*window{}
	nextRef   uintptr
	dlgProcCB = sync.OnceValue(func() uintptr { return syscall.NewCallback(dialogProc) })
	initOnce  sync.Once
)

func initControls() {
	initOnce.Do(func() {
		// ICC_STANDARD_CLASSES | ICC_PROGRESS_CLASS
		icc := struct{ size, classes uint32 }{8, 0x4000 | 0x20}
		initCommonControls.Call(uintptr(unsafe.Pointer(&icc)))
	})
}

func (w *window) register() uintptr {
	windowsMu.Lock()
	defer windowsMu.Unlock()
	nextRef++
	byRef[nextRef] = w
	return nextRef
}

// run shows the window on this goroutine's thread, which it locks, until
// it closes, and returns what it closed with.
func (w *window) run() uintptr {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initControls()
	ref := w.register()
	r, _, _ := dialogBoxIndirect.Call(module(), uintptr(unsafe.Pointer(&w.tmpl[0])), 0, dlgProcCB(), ref)
	runtime.KeepAlive(w.tmpl)
	return r
}

// open creates the window without a loop of its own, for the tests.
func (w *window) open() uintptr {
	initControls()
	ref := w.register()
	h, _, _ := createDialogIndirect.Call(module(), uintptr(unsafe.Pointer(&w.tmpl[0])), 0, dlgProcCB(), ref)
	runtime.KeepAlive(w.tmpl)
	return h
}

func module() uintptr {
	var h windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &h)
	return uintptr(h)
}

func dialogProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	windowsMu.Lock()
	w := byHWND[hwnd]
	if msg == wmInitDialog {
		w = byRef[lp]
		delete(byRef, lp)
		if w != nil {
			w.hwnd = hwnd
			byHWND[hwnd] = w
		}
	}
	windowsMu.Unlock()
	if w == nil {
		return 0
	}
	switch msg {
	case wmInitDialog:
		if icon, _, _ := loadImage.Call(module(), 1, 1, 0, 0, 0x8040); icon != 0 { // the app's icon, LR_SHARED | LR_DEFAULTSIZE
			sendMessage.Call(hwnd, wmSetIcon, 1, icon)
			sendMessage.Call(hwnd, wmSetIcon, 0, icon)
		}
		if w.init != nil {
			w.init(w)
		}
		return 1
	case wmCommand:
		if w.command != nil && w.command(w, uint16(wp), uint16(wp>>16)) {
			return 1
		}
		if uint16(wp) == idCancel {
			w.close(idCancel)
			return 1
		}
	case wmDpiChanged:
		// Windows scales the dialog and its own font; the bigger ones are
		// made again once it has.
		postMessage.Call(hwnd, msgFonts, 0, 0)
	case msgFonts:
		w.dropFonts()
		if w.message != nil {
			w.message(w, msg, wp, lp)
		}
		return 1
	case wmDestroy:
		windowsMu.Lock()
		delete(byHWND, hwnd)
		windowsMu.Unlock()
		w.dropFonts()
		if w.closed != nil {
			w.closed(w)
		}
	default:
		if w.message != nil && w.message(w, msg, wp, lp) {
			return 1
		}
	}
	return 0
}

func (w *window) close(result uintptr) { endDialog.Call(w.hwnd, result) }

// post sends the window one of its messages, from any thread.
func (w *window) post(msg uint32, wp uintptr) { postMessage.Call(w.hwnd, uintptr(msg), wp, 0) }

func (w *window) item(id uint16) uintptr { return call(getDlgItem, w.hwnd, uintptr(id)) }

func (w *window) setText(id uint16, s string) {
	if w.text(id) != s {
		setWindowText.Call(w.item(id), uintptr(unsafe.Pointer(u16(s))))
	}
}

func (w *window) text(id uint16) string {
	h := w.item(id)
	n := call(getWindowTextLength, h)
	buf := make([]uint16, n+1)
	getWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}

func (w *window) show(on bool, ids ...uint16) {
	cmd := uintptr(swHide)
	if on {
		cmd = swShow
	}
	for _, id := range ids {
		showWindow.Call(w.item(id), cmd)
	}
}

// visible: the control is shown, whether or not its window is.
func (w *window) visible(id uint16) bool {
	return call(getWindowLongPtr, w.item(id), ^uintptr(15) /* GWL_STYLE */)&wsVisible != 0
}
func (w *window) enabled(id uint16) bool { return call(isWindowEnabled, w.item(id)) != 0 }

func (w *window) enable(on bool, ids ...uint16) {
	v := uintptr(0)
	if on {
		v = 1
	}
	for _, id := range ids {
		enableWindow.Call(w.item(id), v)
	}
}

func (w *window) send(id uint16, msg uint32, wp, lp uintptr) uintptr {
	return call(sendMessage, w.item(id), uintptr(msg), wp, lp)
}

func (w *window) checked(id uint16) bool { return w.send(id, bmGetCheck, 0, 0) == 1 }

func (w *window) check(id uint16, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	w.send(id, bmSetCheck, v, 0)
}

func (w *window) focus(id uint16) { setFocus.Call(w.item(id)) }

// font sets a control's font to the dialog's at percent of its size, bold
// or not.
func (w *window) font(id uint16, percent int, bold bool) {
	if f := w.fontFor(percent, bold); f != 0 {
		w.send(id, wmSetFont, f, 1)
	}
}

// fontFor is the dialog's font at percent of its size, bold or not, made
// once for the window; 0 if Windows couldn't make it.
func (w *window) fontFor(percent int, bold bool) uintptr {
	key := percent
	if bold {
		key = -percent
	}
	f, ok := w.fonts[key]
	if !ok {
		base := call(sendMessage, w.hwnd, wmGetFont, 0, 0)
		var lf [92]byte // LOGFONTW
		if base == 0 || call(getObject, base, uintptr(len(lf)), uintptr(unsafe.Pointer(&lf[0]))) == 0 {
			return 0
		}
		height := int32(binary.LittleEndian.Uint32(lf[0:]))
		binary.LittleEndian.PutUint32(lf[0:], uint32(height*int32(percent)/100))
		if bold {
			binary.LittleEndian.PutUint32(lf[16:], 600) // lfWeight: semibold
		}
		f = call(createFontIndirect, uintptr(unsafe.Pointer(&lf[0])))
		if f == 0 {
			return 0
		}
		if w.fonts == nil {
			w.fonts = map[int]uintptr{}
		}
		w.fonts[key] = f
	}
	return f
}

func (w *window) dropFonts() {
	for k, f := range w.fonts {
		deleteObject.Call(f)
		delete(w.fonts, k)
	}
}

// shield marks a button as one that asks for an administrator.
func (w *window) shield(id uint16, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	w.send(id, bcmSetShield, 0, v)
}

var (
	setWindowPos    = user32.NewProc("SetWindowPos")
	mapDialogRect   = user32.NewProc("MapDialogRect")
	getWindowRect   = user32.NewProc("GetWindowRect")
	mapWindowPoints = user32.NewProc("MapWindowPoints")
)

const swpNoSize, swpNoMove, swpNoZOrder, swpNoActivate = 0x1, 0x2, 0x4, 0x10

// place puts a control at x, y, cx wide and cy high, in dialog units.
func (w *window) place(id uint16, x, y, cx, cy int16) {
	r := windows.Rect{Left: int32(x), Top: int32(y), Right: int32(x + cx), Bottom: int32(y + cy)}
	mapDialogRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	setWindowPos.Call(w.item(id), 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpNoZOrder|swpNoActivate)
}

// shift moves the controls down by dy dialog units, or up when it is
// negative, and the window's bottom edge with them.
func (w *window) shift(dy int16, ids ...uint16) {
	r := windows.Rect{Bottom: int32(max(dy, -dy))}
	mapDialogRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	px := r.Bottom
	if dy < 0 {
		px = -px
	}
	for _, id := range ids {
		h := w.item(id)
		var c windows.Rect
		getWindowRect.Call(h, uintptr(unsafe.Pointer(&c)))
		mapWindowPoints.Call(0, w.hwnd, uintptr(unsafe.Pointer(&c)), 2)
		setWindowPos.Call(h, 0, uintptr(c.Left), uintptr(c.Top+px), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	}
	var b windows.Rect
	getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&b)))
	setWindowPos.Call(w.hwnd, 0, 0, 0, uintptr(b.Right-b.Left), uintptr(b.Bottom-b.Top+px), swpNoMove|swpNoZOrder|swpNoActivate)
}
