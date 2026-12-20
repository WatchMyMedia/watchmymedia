package winui

import (
	"math"

	"watchmymedia/windows/internal/worker"
)

// Win32 has no control for a coloured status dot or a green check, so they
// are drawn here, with soft edges, as 32-bit images: Windows shows them as
// icons in the windows and as bitmaps beside menu items.

// The dots' colours are Windows 11's own for success, caution, critical
// and neutral text, as 0xRRGGBB.
const (
	colourOK   = 0x0F7B0F
	colourWarn = 0x9D5D00
	colourErr  = 0xC42B1C
	colourDim  = 0x8A8A8A
	colourOn   = 0x005FB8 // Windows' accent blue: the step you are on
	colourOff  = 0xC8C8C8 // the steps you aren't on
	colourTick = 0xFFFFFF
)

// toneColour is the colour of a status dot.
func toneColour(t worker.Tone) uint32 {
	switch t {
	case worker.ToneOK:
		return colourOK
	case worker.ToneWarn:
		return colourWarn
	case worker.ToneErr:
		return colourErr
	}
	return colourDim
}

// serverTone is the dot before the server's state in its menu.
func serverTone(state string) worker.Tone {
	switch state {
	case "running":
		return worker.ToneOK
	case "starting", "switching":
		return worker.ToneWarn
	case "failed", "conflict":
		return worker.ToneErr
	}
	return worker.ToneDim
}

// The subpixels each side of a pixel that its cover is sampled at.
const samples = 4

// paint is a size×size image, top row first, each pixel the colour
// shape(x, y) gives for a point in it, with alpha for how much of the
// pixel the shape covers: premultiplied BGRA, as Windows keeps a 32-bit
// bitmap with alpha. shape answers whether a point is covered, and in
// which colour.
func paint(size int, shape func(x, y float64) (uint32, bool)) []uint32 {
	pix := make([]uint32, size*size)
	for py := range size {
		for px := range size {
			var r, g, b, n float64
			for sy := range samples {
				for sx := range samples {
					x := float64(px) + (float64(sx)+0.5)/samples
					y := float64(py) + (float64(sy)+0.5)/samples
					if c, ok := shape(x, y); ok {
						r += float64(c >> 16 & 0xff)
						g += float64(c >> 8 & 0xff)
						b += float64(c & 0xff)
						n++
					}
				}
			}
			// Premultiplied: each channel's sum over all samples is
			// already the colour times the cover.
			all := float64(samples * samples)
			a := math.Round(255 * n / all)
			pix[py*size+px] = uint32(a)<<24 | uint32(math.Round(r/all))<<16 | uint32(math.Round(g/all))<<8 | uint32(math.Round(b/all))
		}
	}
	return pix
}

// dot is a disc of colour, a little smaller than the image, as a menu or a
// window puts beside a line of text.
func dot(size int, colour uint32) []uint32 {
	c, r := float64(size)/2, float64(size)*0.3
	return paint(size, func(x, y float64) (uint32, bool) {
		return colour, math.Hypot(x-c, y-c) <= r
	})
}

// check is the sign that setup is over: a white tick on a green disc.
func check(size int) []uint32 {
	s := float64(size)
	c, r, w := s/2, s/2-0.5, s*0.085
	// The tick's two strokes, as fractions of the disc.
	a, b, e := [2]float64{0.29 * s, 0.52 * s}, [2]float64{0.44 * s, 0.67 * s}, [2]float64{0.72 * s, 0.36 * s}
	return paint(size, func(x, y float64) (uint32, bool) {
		if math.Hypot(x-c, y-c) > r {
			return 0, false
		}
		if nearSegment(x, y, a, b) <= w || nearSegment(x, y, b, e) <= w {
			return colourTick, true
		}
		return colourOK, true
	})
}

// nearSegment is how far x, y is from the segment from a to b.
func nearSegment(x, y float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	t := ((x-a[0])*dx + (y-a[1])*dy) / (dx*dx + dy*dy)
	t = max(0, min(1, t))
	return math.Hypot(x-(a[0]+t*dx), y-(a[1]+t*dy))
}
