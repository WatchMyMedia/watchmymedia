package playback

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
)

// The tone chart shows what a tone mapper does to a picture, which ffmpeg
// ending without an error does not: a chain can run at full speed and turn
// everything in a dark scene black. It is a still HDR picture of gray
// patches of known brightness. A chain's output is read patch by patch, and
// darkDetail counts the dark ones a viewer can still tell apart.

// chartNits is each patch's brightness in nits, in rows of chartAcross from
// the top left, darkest first. The first is black, which the others are
// measured against.
var chartNits = [...]float64{0, 0.005, 0.01, 0.02, 0.05, 0.1, 0.2, 0.5, 1, 2, 5, 10, 50, 100, 203, 1000}

const (
	// chartDarkNits is the brightest patch that counts as dark detail.
	chartDarkNits = 1
	// chartGrayNits is the gray ground's brightness: an 18% gray card's in
	// an HDR picture (ITU-R BT.2408), 38% signal in PQ and in HLG.
	chartGrayNits = 26
	// chartStep is how many 8-bit code values apart two patches have to be
	// to count as told apart.
	chartStep = 2

	// The chart is laid out on a grid of cells, 120 pixels a side at 4K: a
	// patch is 4 cells by 2, with 4 cells between it and the next one across
	// and 2 between it and the next one down.
	chartColumns, chartRows = 32, 18
	chartAcross             = 4
)

// chartCell is the grid cell at the top left of patch i.
func chartCell(i int) (x, y int) { return 2 + 8*(i%chartAcross), 2 + 4*(i/chartAcross) }

// chartPatch is the part of patch i that is read in a picture of this size:
// the middle half each way, since scaling and compression blur its edges.
func chartPatch(i, width, height int) image.Rectangle {
	x, y := chartCell(i)
	return image.Rect((x+1)*width/chartColumns, (2*y+1)*height/(2*chartRows), (x+3)*width/chartColumns, (2*y+3)*height/(2*chartRows))
}

// toneChart is one version of the chart.
type toneChart struct {
	// hdr is hdr10 (PQ) or hlg, as VideoPlan.HDR names them.
	hdr string
	// gray puts the patches on a gray ground instead of a black one: some
	// tone mappers go by how bright the whole picture is.
	gray          bool
	width, height int
}

func (c toneChart) String() string {
	hdr, ground := "HDR10", "black"
	if c.hdr == "hlg" {
		hdr = "HLG"
	}
	if c.gray {
		ground = "gray"
	}
	return fmt.Sprintf("%s on %s, %s", hdr, ground, pictureName(c.height))
}

// pictureName is what a picture this many lines high is called.
func pictureName(height int) string {
	if height == 2160 {
		return "4K"
	}
	return fmt.Sprintf("%dp", height)
}

// code is the 10-bit code value the chart shows nits with.
func (c toneChart) code(nits float64) int {
	if c.hdr == "hlg" {
		return tenBitCode(hlgSignal(nits))
	}
	return tenBitCode(pqSignal(nits))
}

// input is the chart as an HEVC Main 10 file for fixture to build.
func (c toneChart) input() probeInput {
	ground := 0.0
	if c.gray {
		ground = chartGrayNits
	}
	// One pixel a cell, enlarged without smoothing: the values stay the ones
	// written here, and no expression runs for each of 8 million pixels.
	var lum strings.Builder
	lum.WriteString(strconv.Itoa(c.code(ground)))
	for i, nits := range chartNits {
		x, y := chartCell(i)
		fmt.Fprintf(&lum, "%+d*between(X,%d,%d)*between(Y,%d,%d)", c.code(nits)-c.code(ground), x, x+3, y, y+1)
	}
	// Fine enough that a flat patch decodes to the value it was drawn with.
	args := hdrInputArgs("arib-std-b67", "crf=4")
	if c.hdr != "hlg" {
		args = hdrInputArgs("smpte2084", "crf=4", hdr10Mastering)
	}
	return probeInput{
		name: "chart-" + strings.NewReplacer(" ", "-", ",", "").Replace(strings.ToLower(c.String())) + ".mkv", codec: "libx265",
		source: fmt.Sprintf("nullsrc=s=%dx%d:r=24,format=yuv420p10le,geq=lum='%s':cb=512:cr=512,scale=%d:%d:flags=neighbor", chartColumns, chartRows, lum.String(), c.width, c.height),
		frames: 2, heavy: true, args: args,
	}
}

// hdr10Mastering is the mastering display and light levels an HDR10 film
// usually states, as x265 takes them: a P3 display of 0.005 to 1000 nits.
// Some tone mappers set their curve by them.
const hdr10Mastering = "master-display=G(8500,39850)B(6550,2300)R(35400,14600)WP(15635,16450)L(10000000,50):max-cll=1000,400"

// tenBitCode is a signal from 0 to 1 as a 10-bit code value of limited
// range, 64 to 940.
func tenBitCode(signal float64) int { return int(math.Round(64 + 876*signal)) }

// pqSignal is the PQ signal, 0 to 1, that shows nits (SMPTE ST 2084's
// inverse EOTF).
func pqSignal(nits float64) float64 {
	const (
		m1 = 2610.0 / 16384
		m2 = 2523.0 / 4096 * 128
		c1 = 3424.0 / 4096
		c2 = 2413.0 / 4096 * 32
		c3 = 2392.0 / 4096 * 32
	)
	y := math.Pow(nits/10_000, m1)
	return math.Pow((c1+c2*y)/(1+c3*y), m2)
}

// hlgSignal is the HLG signal, 0 to 1, with which a 1000-nit display shows
// a gray of nits (ITU-R BT.2100: its system gamma of 1.2 undone, then the
// OETF).
func hlgSignal(nits float64) float64 {
	const a, b = 0.17883277, 0.28466892
	c := 0.5 - a*math.Log(4*a)
	scene := math.Pow(nits/1000, 1/1.2)
	if scene <= 1.0/12 {
		return math.Sqrt(3 * scene)
	}
	return a*math.Log(12*scene-b) + c
}

// lumaFrame is the brightness of one picture, in the code values its file
// holds.
type lumaFrame struct {
	width, height int
	samples       []uint16
	// tenBit is set for 10-bit samples, whose codes are 4 to each 8-bit one.
	tenBit bool
	// full is set when the picture says its codes use the full range, 0 to
	// 255, where limited range has black at 16 and white at 235.
	full bool
}

// parseLuma reads the first picture of a YUV4MPEG2 stream (.y4m), of 8-bit
// or 10-bit 4:2:0. The format carries the size and the range beside the
// samples exactly as the filters left them, where asking ffmpeg for a gray
// picture would have it stretch limited range to full.
func parseLuma(b []byte) (lumaFrame, error) {
	var f lumaFrame
	header, rest, ok := bytes.Cut(b, []byte("\n"))
	fields := strings.Fields(string(header))
	if !ok || len(fields) == 0 || fields[0] != "YUV4MPEG2" {
		return f, errors.New("not a YUV4MPEG2 picture")
	}
	for _, field := range fields[1:] {
		var err error
		switch value := field[1:]; field[0] {
		case 'W':
			f.width, err = strconv.Atoi(value)
		case 'H':
			f.height, err = strconv.Atoi(value)
		case 'C':
			switch value {
			case "420p10":
				f.tenBit = true
			case "420", "420jpeg", "420mpeg2", "420paldv":
			default:
				return f, fmt.Errorf("a picture in %s, not 8-bit or 10-bit 4:2:0", value)
			}
		case 'X':
			f.full = f.full || value == "COLORRANGE=FULL"
		}
		if err != nil {
			return f, fmt.Errorf("picture size: %w", err)
		}
	}
	frame, luma, ok := bytes.Cut(rest, []byte("\n"))
	n, size := f.width*f.height, 1
	if f.tenBit {
		size = 2
	}
	if !ok || !bytes.HasPrefix(frame, []byte("FRAME")) || n <= 0 || len(luma) < n*size {
		return f, errors.New("the picture is incomplete")
	}
	f.samples = make([]uint16, n)
	for i := range f.samples {
		if f.tenBit {
			f.samples[i] = uint16(luma[2*i]) | uint16(luma[2*i+1])<<8
		} else {
			f.samples[i] = uint16(luma[i])
		}
	}
	return f, nil
}

// patchLevels is each patch's average in a picture of the chart of any size,
// in chartNits's order. Whatever the picture's depth, they are 8-bit code
// values, to a hundredth.
func patchLevels(f lumaFrame) []float64 {
	levels, scale := make([]float64, len(chartNits)), 1.0
	if f.tenBit {
		scale = 4
	}
	for i := range levels {
		r := chartPatch(i, f.width, f.height)
		sum := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for _, v := range f.samples[y*f.width+r.Min.X : y*f.width+r.Max.X] {
				sum += int(v)
			}
		}
		levels[i] = math.Round(float64(sum)/float64(max(r.Dx()*r.Dy(), 1))/scale*100) / 100
	}
	return levels
}

// darkPatches is how many patches count as dark detail: those above black
// and no brighter than chartDarkNits.
func darkPatches() int {
	n := 0
	for _, nits := range chartNits {
		if nits > 0 && nits <= chartDarkNits {
			n++
		}
	}
	return n
}

// darkDetail is how many of the dark patches can be told apart: brighter,
// by chartStep or more, than black and than the patch one darker. levels
// are 8-bit code values. In limited range a screen shows everything up to
// 16 as black, so a difference below that is no detail.
func darkDetail(levels []float64, full bool) int {
	shown := func(i int) float64 {
		if full {
			return levels[i]
		}
		return max(levels[i], 16)
	}
	n := 0
	for i := 1; i <= darkPatches(); i++ {
		if shown(i)-shown(0) >= chartStep && shown(i)-shown(i-1) >= chartStep {
			n++
		}
	}
	return n
}
