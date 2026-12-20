package winui

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/worker"
)

// Setup's list of servers draws its own rows: Windows' icon for a server,
// the name in bold, the machine and address under it, and, for a server
// below the floor, why it can't be chosen, at its right, in grey. Each
// row's string, which a screen reader says, has all three.

// serverIcon is Windows' own icon for a server (SIID_SERVER), made once.
var serverIcon = sync.OnceValue(func() uintptr { return stockIcon(15) })

var (
	setTextColor     = gdi32.NewProc("SetTextColor")
	setBkMode        = gdi32.NewProc("SetBkMode")
	selectObject     = gdi32.NewProc("SelectObject")
	drawText         = user32.NewProc("DrawTextW")
	fillRect         = user32.NewProc("FillRect")
	getSysColor      = user32.NewProc("GetSysColor")
	getSysColorBrush = user32.NewProc("GetSysColorBrush")
	drawFocusRect    = user32.NewProc("DrawFocusRect")
)

const (
	wmDrawItem         = 0x2b
	lbsOwnerDrawFixed  = 0x10
	lbsHasStrings      = 0x40
	lbSetItemHeight    = 0x1a0
	odsSelected        = 0x1
	odsFocus           = 0x10
	colorWindow        = 5
	colorWindowText    = 8
	colorHighlight     = 13
	colorHighlightText = 14
	colorGrayText      = 17
	dtLeft             = 0x0
	dtRight            = 0x2
	dtVCenter          = 0x4
	dtSingleLine       = 0x20
	dtNoPrefix         = 0x800
	dtEndEllipsis      = 0x8000
	bkTransparent      = 1
)

// drawItem is Windows' DRAWITEMSTRUCT.
type drawItem struct {
	CtlType, CtlID, ItemID, ItemAction, ItemState uint32
	Item, DC                                      uintptr
	Rect                                          windows.Rect
	Data                                          uintptr
}

// rowHeight is a row's height, in dialog units: two lines.
const rowHeight = 22

// sizeRows makes the list's rows two lines high at the window's DPI.
// Windows asks a dialog for the height before the window can answer, so
// it's set once the dialog is there, and again for a new DPI.
func (w *window) sizeRows(id uint16) {
	r := windows.Rect{Bottom: rowHeight}
	mapDialogRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	w.send(id, lbSetItemHeight, 0, uintptr(r.Bottom))
}

// rowText is a row's string: what a screen reader says for it.
func rowText(s worker.Server) string {
	name, detail, reason := s.Entry()
	text := name + ", " + detail
	if reason != "" {
		text += ", " + reason
	}
	return text
}

// drawServer draws a server's row. One below the floor never looks
// picked.
func (w *window) drawServer(d *drawItem, s worker.Server) {
	name, detail, reason := s.Entry()
	picked := d.ItemState&odsSelected != 0 && reason == ""
	bg, fg, sub := uintptr(colorWindow), uintptr(colorWindowText), uintptr(colorGrayText)
	if picked {
		bg, fg, sub = colorHighlight, colorHighlightText, colorHighlightText
	}
	if reason != "" {
		fg = colorGrayText
	}
	fillRect.Call(d.DC, uintptr(unsafe.Pointer(&d.Rect)), call(getSysColorBrush, bg))
	setBkMode.Call(d.DC, bkTransparent)
	r := d.Rect
	pad := (r.Bottom - r.Top) / 4
	r.Left += pad
	r.Right -= pad
	if icon := serverIcon(); icon != 0 {
		size := int32(smallSize())
		drawIconEx.Call(d.DC, uintptr(r.Left), uintptr((r.Top+r.Bottom-size)/2), icon, uintptr(size), uintptr(size), 0, 0, 3 /* DI_NORMAL */)
		r.Left += size + pad
	}
	top, bottom := r, r
	top.Bottom = (r.Top + r.Bottom) / 2
	bottom.Top = top.Bottom
	if reason != "" {
		// Room at the right for why it can't be chosen.
		top.Right -= (r.Right - r.Left) * 2 / 5
		bottom.Right = top.Right
	}
	old := call(selectObject, d.DC, w.fontFor(100, true))
	setTextColor.Call(d.DC, call(getSysColor, fg))
	drawString(d.DC, name, top, dtLeft)
	selectObject.Call(d.DC, call(sendMessage, w.hwnd, wmGetFont, 0, 0))
	setTextColor.Call(d.DC, call(getSysColor, sub))
	drawString(d.DC, detail, bottom, dtLeft)
	if reason != "" {
		drawString(d.DC, reason, r, dtRight)
	}
	selectObject.Call(d.DC, old)
	if d.ItemState&odsFocus != 0 {
		drawFocusRect.Call(d.DC, uintptr(unsafe.Pointer(&d.Rect)))
	}
}

func drawString(dc uintptr, s string, r windows.Rect, align uintptr) {
	p, err := windows.UTF16FromString(s)
	if err != nil || len(p) < 2 {
		return
	}
	drawText.Call(dc, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)-1), uintptr(unsafe.Pointer(&r)),
		align|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
}
