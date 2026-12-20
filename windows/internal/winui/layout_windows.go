package winui

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/worker"
)

// Measuring words in a window's own font, so that a heading that wraps
// takes the lines it needs and a button is as wide as its words; and the
// drawn dots and check, as Windows icons and menu bitmaps.

var (
	getDC                = user32.NewProc("GetDC")
	releaseDC            = user32.NewProc("ReleaseDC")
	getClientRect        = user32.NewProc("GetClientRect")
	getTextExtentPoint32 = gdi32.NewProc("GetTextExtentPoint32W")
	createDIBSection     = gdi32.NewProc("CreateDIBSection")
	createBitmap         = gdi32.NewProc("CreateBitmap")
	createIconIndirect   = user32.NewProc("CreateIconIndirect")
	drawIconEx           = user32.NewProc("DrawIconEx")
	getSystemMetrics     = user32.NewProc("GetSystemMetrics")
)

const (
	dtCalcRect  = 0x400
	dtWordBreak = 0x10
	dtCenter    = 0x1
)

// units is how many pixels four dialog units across and eight down are.
func (w *window) units() (x, y int32) {
	r := windows.Rect{Right: 4, Bottom: 8}
	mapDialogRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	return r.Right, r.Bottom
}

// pixels is cx dialog units across in pixels, and cy down.
func (w *window) pixels(cx, cy int16) (int32, int32) {
	r := windows.Rect{Right: int32(cx), Bottom: int32(cy)}
	mapDialogRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	return r.Right, r.Bottom
}

// measured runs with a screen DC in the control's font selected.
func (w *window) measured(id uint16, do func(dc uintptr)) {
	h := w.item(id)
	dc := call(getDC, h)
	if dc == 0 {
		return
	}
	defer releaseDC.Call(h, dc)
	old := call(selectObject, dc, call(sendMessage, h, wmGetFont, 0, 0))
	defer selectObject.Call(dc, old)
	do(dc)
}

// textHeight is how many dialog units down the control's words take in
// cx units across, wrapped as a static wraps them; at least one line.
func (w *window) textHeight(id uint16, text string, cx int16) int16 {
	px, _ := w.pixels(cx, 0)
	r := windows.Rect{Right: px}
	w.measured(id, func(dc uintptr) {
		p, err := windows.UTF16FromString(text)
		if err != nil || len(p) < 2 {
			p = []uint16{'X', 0}
		}
		drawText.Call(dc, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)-1), uintptr(unsafe.Pointer(&r)), dtCalcRect|dtWordBreak|dtNoPrefix)
	})
	_, per := w.units()
	return toUnits(r.Bottom, per, 8)
}

// textWidth is how many dialog units across the control's words take on
// one line.
func (w *window) textWidth(id uint16, text string) int16 {
	var size struct{ cx, cy int32 }
	w.measured(id, func(dc uintptr) {
		p, err := windows.UTF16FromString(text)
		if err != nil || len(p) < 2 {
			return
		}
		getTextExtentPoint32.Call(dc, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)-1), uintptr(unsafe.Pointer(&size)))
	})
	per, _ := w.units()
	return toUnits(size.cx, per, 4)
}

// button sets a push button's words and shield, and gives its width.
func (w *window) button(id uint16, b worker.Button) int16 {
	w.setText(id, b.Text)
	w.shield(id, b.Shield)
	return buttonWidth(w.textWidth(id, b.Text), b.Shield)
}

// fit makes the window's inside cy dialog units high.
func (w *window) fit(cy int16) {
	var inside, outside windows.Rect
	getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&inside)))
	getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&outside)))
	_, want := w.pixels(0, cy)
	if inside.Bottom == want {
		return
	}
	setWindowPos.Call(w.hwnd, 0, 0, 0, uintptr(outside.Right-outside.Left), uintptr(outside.Bottom-outside.Top-inside.Bottom+want),
		swpNoMove|swpNoZOrder|swpNoActivate)
}

// bitmapOf is a 32-bit bitmap with alpha of a size×size image, as menus
// show beside an item; 0 if Windows couldn't make one.
func bitmapOf(pix []uint32, size int) uintptr {
	type header struct {
		size                 uint32
		width, height        int32
		planes, bits         uint16
		compression, image   uint32
		xPerMeter, yPerMeter int32
		used, important      uint32
	}
	h := header{size: 40, width: int32(size), height: -int32(size), planes: 1, bits: 32}
	var bits unsafe.Pointer // Windows' memory for the pixels
	bmp := call(createDIBSection, 0, uintptr(unsafe.Pointer(&h)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return 0
	}
	copy(unsafe.Slice((*uint32)(bits), len(pix)), pix)
	return bmp
}

// iconOf is an icon of a size×size image; 0 if Windows couldn't make one.
func iconOf(pix []uint32, size int) uintptr {
	color := bitmapOf(pix, size)
	if color == 0 {
		return 0
	}
	defer deleteObject.Call(color)
	mask := call(createBitmap, uintptr(size), uintptr(size), 1, 1, 0)
	if mask == 0 {
		return 0
	}
	defer deleteObject.Call(mask)
	info := struct {
		icon             int32
		xHot, yHot       uint32
		mask, colorImage uintptr
	}{icon: 1, mask: mask, colorImage: color}
	return call(createIconIndirect, uintptr(unsafe.Pointer(&info)))
}

// smallSize is the size of a small icon, as menus show them.
func smallSize() int { return max(int(call(getSystemMetrics, 49 /* SM_CXSMICON */)), 16) }

// toneBitmaps are the menus' dots, made once each.
var toneBitmaps sync.Map // worker.Tone → bitmap

func toneBitmap(t worker.Tone) uintptr {
	if b, ok := toneBitmaps.Load(t); ok {
		return b.(uintptr)
	}
	size := smallSize()
	b := bitmapOf(dot(size, toneColour(t)), size)
	if b != 0 {
		toneBitmaps.Store(t, b)
	}
	return b
}

// toneIcons are the windows' dots, by tone and size, made once each.
var toneIcons sync.Map // [2]int{tone, size} → icon

func toneIcon(t worker.Tone, size int) uintptr {
	key := [2]int{int(t), size}
	if i, ok := toneIcons.Load(key); ok {
		return i.(uintptr)
	}
	i := iconOf(dot(size, toneColour(t)), size)
	if i != 0 {
		toneIcons.Store(key, i)
	}
	return i
}

// drawDots draws the steps' dots in an owner-drawn static, the one it's
// on in the accent colour: step of worker.Steps.
func drawDots(d *drawItem, step int) {
	fillRect.Call(d.DC, uintptr(unsafe.Pointer(&d.Rect)), call(getSysColorBrush, 15 /* COLOR_3DFACE */))
	size := int(d.Rect.Bottom - d.Rect.Top)
	if size <= 0 {
		return
	}
	for i := range worker.Steps {
		colour := uint32(colourOff)
		if i+1 == step {
			colour = colourOn
		}
		icon := iconOf(dot(size, colour), size)
		if icon == 0 {
			continue
		}
		// Each dot a little apart from the next: a dot is 0.6 of its square.
		x := int(d.Rect.Left) + i*size*4/5
		drawIconEx.Call(d.DC, uintptr(x), uintptr(d.Rect.Top), icon, uintptr(size), uintptr(size), 0, 0, 3 /* DI_NORMAL */)
		destroyIcon.Call(icon)
	}
}
