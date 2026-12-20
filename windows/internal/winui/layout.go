package winui

import "time"

// How the app's windows lay out their buttons, in dialog units: the sums
// here, and the measuring on Windows.

const (
	buttonHeight = 14
	buttonGap    = 6  // between two buttons side by side
	buttonPad    = 8  // each side of a button's words
	shieldRoom   = 12 // for Windows' shield before the words
	buttonLeast  = 50 // the narrowest button, as Windows' guidelines have it
)

// buttonWidth is a push button's width for words textWidth wide, with
// room for the shield.
func buttonWidth(textWidth int16, shield bool) int16 {
	w := textWidth + 2*buttonPad
	if shield {
		w += shieldRoom
	}
	return max(buttonLeast, w)
}

// footer places the buttons at the foot of a window between left and
// right: other at the left edge, primary at the right one, and back just
// left of primary, or at the right edge without one. A width of 0 is a
// button that isn't shown.
func footer(left, right, other, back, primary int16) (xOther, xBack, xPrimary int16) {
	xOther, x := left, right
	if primary > 0 {
		x -= primary
		xPrimary = x
		x -= buttonGap
	}
	if back > 0 {
		xBack = x - back
	}
	return xOther, xBack, xPrimary
}

// row places buttons left to right from x, each as wide as widths says,
// and gives where each goes.
func row(x int16, widths ...int16) []int16 {
	at := make([]int16, len(widths))
	for i, w := range widths {
		at[i] = x
		x += w + buttonGap
	}
	return at
}

// toUnits is px pixels in dialog units, rounded up, given that per pixels
// make units dialog units (MapDialogRect of a 4 by 8 rectangle).
func toUnits(px, per, units int32) int16 {
	if per <= 0 {
		return int16(px)
	}
	return int16((px*units + per - 1) / per)
}

// fillEnd is the end of the bar that fills while the graphics card is
// tested, and filled how far along it is after d: the test takes about a
// minute, and the bar stops short of the end until it is done.
const fillEnd = 1000

func filled(d time.Duration) int {
	return min(fillEnd*95/100, int(d*fillEnd/time.Minute))
}
