package playback

import (
	"bytes"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The levels the standards print for these brightnesses: ITU-R BT.2408's
// table for the gray card, the 90% and 100% whites, and the ends of both
// scales.
func TestChartCodesFollowTheStandards(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		nits     float64
		pq, hlg  float64 // percent of the signal
		code     int     // PQ, 10-bit
		hlgCode  int
		hlgAbove bool // brighter than a 1000-nit HLG display shows
	}{
		{0, 0, 0, 64, 64, false},
		{chartGrayNits, 38, 38, 397, 396, false},
		{100, 51, 0, 509, 0, true},
		{203, 58, 75, 573, 721, false},
		{1000, 75, 100, 723, 940, false},
		{10_000, 100, 0, 940, 0, true},
	} {
		if got := pqSignal(tc.nits) * 100; math.Abs(got-tc.pq) > 0.6 {
			t.Errorf("%v nits is %.1f%% PQ, want %v", tc.nits, got, tc.pq)
		}
		if got := tenBitCode(pqSignal(tc.nits)); got != tc.code {
			t.Errorf("%v nits is PQ code %d, want %d", tc.nits, got, tc.code)
		}
		if tc.hlgAbove {
			continue
		}
		if got := hlgSignal(tc.nits) * 100; math.Abs(got-tc.hlg) > 0.6 {
			t.Errorf("%v nits is %.1f%% HLG, want %v", tc.nits, got, tc.hlg)
		}
		if got := tenBitCode(hlgSignal(tc.nits)); got != tc.hlgCode {
			t.Errorf("%v nits is HLG code %d, want %d", tc.nits, got, tc.hlgCode)
		}
	}
	// Every patch has a value of its own, or the chart couldn't show whether
	// it is kept.
	for _, hdr := range []string{"hdr10", "hlg"} {
		for i := 1; i < len(chartNits); i++ {
			if c := (toneChart{hdr: hdr}); c.code(chartNits[i]) <= c.code(chartNits[i-1]) {
				t.Errorf("%s: %v nits is no brighter than %v", hdr, chartNits[i], chartNits[i-1])
			}
		}
	}
}

// madeUpFrame is a picture of the chart with these code values for its
// patches on a ground of black, as .y4m. Each patch has an edge of junk, as
// scaling and compression leave one, which reading must ignore.
func madeUpFrame(width, height int, tenBit, full bool, codes []int) []byte {
	luma := make([]int, width*height)
	for i := range luma {
		luma[i] = codes[0]
	}
	for i, code := range codes {
		x, y := chartCell(i)
		read := chartPatch(i, width, height)
		for py := y * height / chartRows; py < (y+2)*height/chartRows; py++ {
			for px := x * width / chartColumns; px < (x+4)*width/chartColumns; px++ {
				v := 199
				if px >= read.Min.X && px < read.Max.X && py >= read.Min.Y && py < read.Max.Y {
					v = code
				}
				luma[py*width+px] = v
			}
		}
	}
	format, rng := "420mpeg2", "LIMITED"
	if tenBit {
		format = "420p10 XYSCSS=420P10"
	}
	if full {
		rng = "FULL"
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "YUV4MPEG2 W%d H%d F24:1 Ip A1:1 C%s XCOLORRANGE=%s\nFRAME\n", width, height, format, rng)
	for _, v := range luma {
		b.WriteByte(byte(v))
		if tenBit {
			b.WriteByte(byte(v >> 8))
		}
	}
	return b.Bytes()
}

// steps are codes rising by step a patch from black.
func steps(black, step int) []int {
	codes := make([]int, len(chartNits))
	for i := range codes {
		codes[i] = black + i*step
	}
	return codes
}

func TestPatchLevels(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		width, height int
		tenBit, full  bool
		codes         []int
		// want is the first patches' levels.
		want []float64
	}{
		{"1080p", 1920, 1080, false, false, steps(16, 5), []float64{16, 21, 26, 31}},
		{"4K", 3840, 2160, false, false, steps(16, 5), []float64{16, 21, 26, 31}},
		{"the smallest rung", 640, 360, false, false, steps(16, 5), []float64{16, 21, 26, 31}},
		{"full range", 1280, 720, false, true, steps(0, 7), []float64{0, 7, 14, 21}},
		{"10-bit, in 8-bit values", 1920, 1080, true, false, steps(64, 10), []float64{16, 18.5, 21, 23.5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := parseLuma(madeUpFrame(tc.width, tc.height, tc.tenBit, tc.full, tc.codes))
			if err != nil {
				t.Fatal(err)
			}
			if f.width != tc.width || f.height != tc.height || f.full != tc.full || f.tenBit != tc.tenBit {
				t.Fatalf("read as %dx%d, 10-bit %v, full range %v", f.width, f.height, f.tenBit, f.full)
			}
			if got := patchLevels(f); len(got) != len(chartNits) || !slices.Equal(got[:len(tc.want)], tc.want) {
				t.Fatalf("levels %v, want %v first", got, tc.want)
			}
		})
	}
}

func TestParseLumaRefusesOtherPictures(t *testing.T) {
	t.Parallel()
	whole := madeUpFrame(640, 360, false, false, steps(16, 5))
	for _, tc := range []struct {
		name, want string
		b          []byte
	}{
		{"empty", "not a YUV4MPEG2 picture", nil},
		{"something else", "not a YUV4MPEG2 picture", []byte("RIFF\nFRAME\n")},
		{"no picture", "incomplete", []byte("YUV4MPEG2 W640 H360 C420mpeg2\n")},
		{"no size", "incomplete", []byte("YUV4MPEG2 C420mpeg2\nFRAME\n")},
		{"a size that isn't one", "picture size", []byte("YUV4MPEG2 Wwide H360\nFRAME\n")},
		{"cut short", "incomplete", whole[:640*360]},
		{"4:4:4", "444", bytes.Replace(whole, []byte("C420mpeg2"), []byte("C444"), 1)},
		{"12-bit", "420p12", bytes.Replace(whole, []byte("C420mpeg2"), []byte("C420p12"), 1)},
	} {
		if _, err := parseLuma(tc.b); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestDarkDetail(t *testing.T) {
	t.Parallel()
	if darkPatches() != 8 || chartNits[8] != 1 {
		t.Fatalf("%d dark patches up to %v nits", darkPatches(), chartNits[darkPatches()])
	}
	for _, tc := range []struct {
		name string
		// dark are black's level and the eight dark patches'.
		dark []float64
		full bool
		want int
	}{
		{"every patch told apart", []float64{16, 18, 20, 22, 24, 26, 28, 30, 32}, false, 8},
		{"everything up to a nit is black", []float64{16, 16, 16, 16, 16, 16, 16, 16, 16}, false, 0},
		{"the two brightest survive", []float64{16, 16, 16, 16, 16, 16, 16, 19, 25}, false, 2},
		{"a step just too small", []float64{16, 17.99, 19.9, 21.8, 23.7, 25.6, 27.5, 29.4, 31.3}, false, 0},
		// Above black by more than a step, but the same as the one below.
		{"patches run together", []float64{16, 20, 20, 20, 20, 20, 20, 20, 20}, false, 1},
		{"a patch darker than its neighbor", []float64{16, 24, 20, 26, 26, 26, 26, 26, 26}, false, 2},
		{"a raised black", []float64{30, 32, 34, 36, 38, 40, 42, 44, 46}, false, 8},
		// A screen shows nothing under 16 in limited range, and does in full.
		{"steps below limited range's black", []float64{0, 2, 4, 6, 8, 10, 12, 14, 16}, false, 0},
		{"the same steps in full range", []float64{0, 2, 4, 6, 8, 10, 12, 14, 16}, true, 8},
		{"black under 16", []float64{12, 15, 18, 21, 24, 27, 30, 33, 36}, false, 7},
	} {
		levels := append(slices.Clone(tc.dark), 60, 80, 100, 140, 180, 200, 235)
		if got := darkDetail(levels, tc.full); got != tc.want {
			t.Errorf("%s: %d told apart, want %d", tc.name, got, tc.want)
		}
	}
}

// The chart comes back from its own encoding with the values it was drawn
// with, and both of the processor's tone mappers keep most of its dark
// patches, in PQ and in HLG, whatever the ground.
func TestToneChartOnRealFFmpeg(t *testing.T) {
	t.Parallel()
	ffmpeg := needFFmpeg(t)
	p := patientProbe(t, ffmpeg)
	defer p.removeInputs()
	p.encoders = p.run(t.Context(), []string{"-encoders"}, 15*time.Second).output
	if !strings.Contains(p.encoders, " libx265 ") {
		t.Skip("libx265 unavailable")
	}
	filters := p.run(t.Context(), []string{"-filters"}, 15*time.Second).output
	caps := Capabilities{Encoders: []string{"libx264"}, DoviToneMap: strings.Contains(filters, " tonemapx "),
		zscale: strings.Contains(filters, " zscale ") && strings.Contains(filters, " tonemap ")}
	for _, chart := range toneCharts {
		if chart.height != 1080 {
			continue
		}
		input, err := p.fixture(chart.input())
		if err != nil {
			t.Fatalf("%v: %v", chart, err)
		}
		levels, full, err := p.readChart(toneConversion{format: "yuv420p10le"}, input)
		if err != nil || full {
			t.Fatalf("%v: full range %v, %v", chart, full, err)
		}
		for i, nits := range chartNits {
			if got, want := 4*levels[i], float64(chart.code(nits)); math.Abs(got-want) > 0.5 {
				t.Errorf("%v: %v nits decodes to %v, drawn as %v", chart, nits, got, want)
			}
		}
		for _, chain := range processorToneChains(caps) {
			if chain.err != "" {
				t.Logf("%s: %s", chain.name, chain.err)
				continue
			}
			levels, full, err := p.readChart(chain.build(toneSpec(chart.hdr, 1920, 1080)), input)
			if err != nil || full {
				t.Fatalf("%v, %s: full range %v, %v", chart, chain.name, full, err)
			}
			if n := darkDetail(levels, full); n < 4 || !slices.IsSorted(levels) {
				t.Errorf("%v, %s: %d dark patches told apart: %v", chart, chain.name, n, levels)
			}
		}
	}
	if left, err := filepath.Glob(filepath.Join(p.dir, "*.y4m")); err != nil || len(left) > 0 {
		t.Errorf("readings left behind: %v, %v", left, err)
	}
}
