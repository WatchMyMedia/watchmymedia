package winui

import (
	"testing"

	"watchmymedia/windows/internal/worker"
)

// A dot is its colour, solid at its middle, clear at the image's corners,
// and soft at its edge.
func TestADotIsItsColourWithASoftEdge(t *testing.T) {
	for _, size := range []int{16, 20, 32} {
		pix := dot(size, colourErr)
		middle := pix[size/2*size+size/2]
		if middle != 0xFF000000|colourErr {
			t.Errorf("%d: the middle is %08x", size, middle)
		}
		if pix[0] != 0 || pix[size*size-1] != 0 {
			t.Errorf("%d: a corner is drawn", size)
		}
		soft := false
		for _, p := range pix {
			a := p >> 24
			soft = soft || a > 0 && a < 255
			// Premultiplied: no channel is more than its alpha.
			if p>>16&0xff > a || p>>8&0xff > a || p&0xff > a {
				t.Fatalf("%d: %08x isn't premultiplied", size, p)
			}
		}
		if !soft {
			t.Errorf("%d: a hard edge", size)
		}
	}
}

// The check is green, with a white tick through its middle.
func TestTheCheckIsAWhiteTickOnGreen(t *testing.T) {
	const size = 32
	pix := check(size)
	at := func(x, y float64) uint32 { return pix[int(y*size)*size+int(x*size)] }
	if p := at(0.44, 0.67); p != 0xFFFFFFFF {
		t.Errorf("the tick's corner is %08x", p)
	}
	if p := at(0.5, 0.25); p != 0xFF000000|colourOK {
		t.Errorf("above the tick is %08x", p)
	}
	if pix[0] != 0 {
		t.Error("a corner is drawn")
	}
}

// Each tone has its own colour, and the server's states theirs.
func TestEachToneHasItsColour(t *testing.T) {
	seen := map[uint32]bool{}
	for _, tone := range []worker.Tone{worker.ToneDim, worker.ToneOK, worker.ToneWarn, worker.ToneErr} {
		seen[toneColour(tone)] = true
	}
	if len(seen) != 4 {
		t.Errorf("%d colours for four tones", len(seen))
	}
	for state, want := range map[string]worker.Tone{"running": worker.ToneOK, "starting": worker.ToneWarn, "switching": worker.ToneWarn,
		"failed": worker.ToneErr, "conflict": worker.ToneErr, "stopped": worker.ToneDim} {
		if got := serverTone(state); got != want {
			t.Errorf("%s: %d, not %d", state, got, want)
		}
	}
}
