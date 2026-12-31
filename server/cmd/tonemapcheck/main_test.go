package main

import (
	"io"
	"strings"
	"testing"

	"watchmymedia/server/internal/playback"
)

func TestReport(t *testing.T) {
	t.Parallel()
	good := playback.ToneMapReading{Levels: []float64{16, 18.5, 40}, Detail: 2}
	r := playback.ToneMapReport{
		Version: "ffmpeg version 1", Nits: []float64{0, 0.005, 1}, Dark: 2,
		Charts: []string{"HDR10 on black, 4K", "HDR10 on gray, 4K", "HLG on black, 4K"}, ChartsOff: 0.25,
		Sizes: []string{"4K to 1080p", "4K to 720p"},
		Chains: []playback.ToneMapChain{
			{Path: "qsv", Name: "as a play runs today", Filters: "format=nv12|qsv", Note: "a note",
				Readings: []playback.ToneMapReading{good, good, {Err: "no HLG"}},
				Speeds:   []playback.ToneMapSpeed{{FPS: []float64{90, 45.5}}, {FPS: []float64{120}, Err: "2 at once: out of memory"}}},
			{Path: "qsv", Name: "GPU, BT.2390", Err: "no OpenCL | here\nand why"},
			{Path: "software", Name: "tonemapx", Filters: "tonemapx",
				Readings: []playback.ToneMapReading{good, good, {Levels: []float64{0, 1, 9}, Detail: 1, Full: true}},
				Speeds:   []playback.ToneMapSpeed{{FPS: []float64{30, 15}}, {FPS: []float64{40, 20}}}},
		},
	}
	var b strings.Builder
	if err := write(&b, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Of the 2 patches from 0.005 to 1 nits",
		"| Path | Chain | HDR10 on black, 4K | HDR10 on gray, 4K | HLG on black, 4K |\n|---|---|---|---|---|\n",
		"| qsv | as a play runs today | 2 of 2 | 2 of 2 | failed: no HLG |\n",
		"| qsv | GPU, BT.2390 | can't run: no OpenCL \\| here |\n",
		"| software | tonemapx | 2 of 2 | 2 of 2 | 1 of 2 (full range) |\n",
		"\nqsv, as a play runs today: a note.\n",
		"| qsv | as a play runs today | 90 / 45.5 | 120 / failed: 2 at once: out of memory |\n",
		"| software | tonemapx | 30 / 15 | 40 / 20 |\n",
		// The two grounds came out the same; HLG has the one chain that took it.
		"### HDR10 on black, 4K; HDR10 on gray, 4K\n\n| Nits | qsv, as a play runs today | software, tonemapx |\n|---|---|---|\n| 0 | 16 | 16 |\n| 0.005 | 18.5 | 18.5 |\n| 1 | 40 | 40 |\n",
		"### HLG on black, 4K\n\n| Nits | software, tonemapx |\n|---|---|\n| 0 | 0 |\n| 0.005 | 1 |\n| 1 | 9 |\n",
		"decode to within 0.25 of",
		"- qsv, as a play runs today: `format=nv12|qsv`\n",
		"\n## Errors in full\n\nqsv, GPU, BT.2390:\n\n```\nno OpenCL | here\nand why\n```\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
	r.Sizes = nil
	b.Reset()
	if err := write(&b, r); err != nil || strings.Contains(b.String(), "## Speed") {
		t.Errorf("a speed table with nothing timed: %v", err)
	}
}

func TestFlags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ args, want string }{
		{"-hwaccel nonsense", "unknown hardware path"},
		{"-device 1", "device"},
		{"film.mkv", "takes flags only"},
	} {
		if err := run(t.Context(), strings.Fields(tc.args), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.args, err, tc.want)
		}
	}
}
