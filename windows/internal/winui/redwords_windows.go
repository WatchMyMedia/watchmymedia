package winui

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// A button whose words are red, so a way out that can't be undone (Leave)
// stands apart from the others. Win32 has no such style, so the button draws itself at
// NM_CUSTOMDRAW: Windows' own themed face, the shield where it asks for
// an administrator, and the words in red, grey while it's off.

var (
	uxtheme             = windows.NewLazySystemDLL("uxtheme.dll")
	openThemeData       = uxtheme.NewProc("OpenThemeData")
	closeThemeData      = uxtheme.NewProc("CloseThemeData")
	drawThemeBackground = uxtheme.NewProc("DrawThemeBackground")
	setWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	drawFrameControl    = user32.NewProc("DrawFrameControl")
)

const (
	wmNotify         = 0x4e
	nmCustomDrawCode = ^uint32(11) // NM_CUSTOMDRAW, -12
	cddsPrePaint     = 0x1
	cdrfDoDefault    = 0x0
	cdrfSkipDefault  = 0x4
	cdisSelected     = 0x1
	cdisDisabled     = 0x4
	cdisFocus        = 0x10
	cdisDefault      = 0x20
	cdisHot          = 0x40
	wmQueryUIState   = 0x129
	uisfHideFocus    = 0x1
)

// nmCustomDraw is Windows' NMCUSTOMDRAW, its NMHDR first.
type nmCustomDraw struct {
	nmhdr
	Stage     uint32
	DC        uintptr
	Rect      windows.Rect
	Spec      uintptr
	ItemState uint32
	Param     uintptr
}

type nmhdr struct {
	From, ID uintptr
	Code     uint32
}

// result is what a dialog answers to the message it's handling, such as
// WM_NOTIFY's (DWLP_MSGRESULT).
func (w *window) result(v uintptr) { setWindowLongPtr.Call(w.hwnd, 0, v) }

// redWords draws a push button with its words in red, at the start of its
// painting, and says Windows needn't; at other stages it lets Windows
// draw.
func redWords(nm *nmCustomDraw, shield bool) uintptr {
	if nm.Stage != cddsPrePaint {
		return cdrfDoDefault
	}
	state := uintptr(1) // PBS_NORMAL
	switch is := nm.ItemState; {
	case is&cdisDisabled != 0:
		state = 4 // PBS_DISABLED
	case is&cdisSelected != 0:
		state = 3 // PBS_PRESSED
	case is&cdisHot != 0:
		state = 2 // PBS_HOT
	case is&cdisDefault != 0:
		state = 5 // PBS_DEFAULTED
	}
	r := nm.Rect
	// Windows' themed face, or its classic one when the app isn't themed.
	if theme := call(openThemeData, nm.From, uintptr(unsafe.Pointer(u16("BUTTON")))); theme != 0 {
		drawThemeBackground.Call(theme, nm.DC, 1 /* BP_PUSHBUTTON */, state, uintptr(unsafe.Pointer(&r)), 0)
		closeThemeData.Call(theme)
	} else {
		face, flags := r, uintptr(0x10) // DFCS_BUTTONPUSH
		switch state {
		case 3:
			flags |= 0x200 // DFCS_PUSHED
		case 4:
			flags |= 0x100 // DFCS_INACTIVE
		}
		drawFrameControl.Call(nm.DC, uintptr(unsafe.Pointer(&face)), 4 /* DFC_BUTTON */, flags)
	}
	words := u16(windowText(nm.From))
	old := call(selectObject, nm.DC, call(sendMessage, nm.From, wmGetFont, 0, 0))
	defer selectObject.Call(nm.DC, old)
	var size struct{ cx, cy int32 }
	n := uintptr(len(windows.UTF16PtrToString(words)))
	getTextExtentPoint32.Call(nm.DC, uintptr(unsafe.Pointer(words)), n, uintptr(unsafe.Pointer(&size)))
	icon := int32(0)
	if shield {
		icon = int32(smallSize())
	}
	gap := icon / 4
	x := (r.Left+r.Right)/2 - (icon+gap+size.cx)/2
	if shield {
		if s := smallShield(); s != 0 {
			drawIconEx.Call(nm.DC, uintptr(x), uintptr((r.Top+r.Bottom-icon)/2), s, uintptr(icon), uintptr(icon), 0, 0, 3)
		}
	}
	colour := uintptr(rgb(colourErr))
	if nm.ItemState&cdisDisabled != 0 {
		colour = call(getSysColor, colorGrayText)
	}
	setBkMode.Call(nm.DC, bkTransparent)
	setTextColor.Call(nm.DC, colour)
	t := windows.Rect{Left: x + icon + gap, Top: r.Top, Right: r.Right, Bottom: r.Bottom}
	drawText.Call(nm.DC, uintptr(unsafe.Pointer(words)), n, uintptr(unsafe.Pointer(&t)), dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)
	if nm.ItemState&cdisFocus != 0 && call(sendMessage, nm.From, wmQueryUIState, 0, 0)&uisfHideFocus == 0 {
		f := windows.Rect{Left: r.Left + 3, Top: r.Top + 3, Right: r.Right - 3, Bottom: r.Bottom - 3}
		drawFocusRect.Call(nm.DC, uintptr(unsafe.Pointer(&f)))
	}
	return cdrfSkipDefault
}

// rgb is a 0xRRGGBB colour as Windows' COLORREF, 0x00BBGGRR.
func rgb(c uint32) uint32 { return c>>16&0xff | c&0xff00 | c&0xff<<16 }

// windowText is a window's words.
func windowText(h uintptr) string {
	n := call(getWindowTextLength, h)
	buf := make([]uint16, n+1)
	getWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}
