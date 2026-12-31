package playback

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/hwdevice"
)

// ToneMapCheck says what CheckToneMapping measures.
type ToneMapCheck struct {
	FFmpeg string
	// HWAccel is the one hardware path to measure, or auto for every path
	// ffmpeg has here; Device is its adapter, as DetectOnDevice takes it.
	HWAccel string
	Device  *int
	// AtOnce is the most conversions timed side by side, none when 0, and
	// Time how long each timing runs.
	AtOnce int
	Time   time.Duration
	Log    *slog.Logger
}

// ToneMapReport is what CheckToneMapping measured on this machine.
type ToneMapReport struct {
	// Version is the first line ffmpeg says of itself.
	Version string
	// Nits is each patch's brightness, in the order of every Levels here;
	// the first Dark after black are the ones dark detail is counted in.
	Nits []float64
	Dark int
	// Charts are the versions of the chart. ChartsOff is how far, in 10-bit
	// code values, the worst of their patches decodes from the value it was
	// drawn with: a chart that lost its own dark patches would say nothing
	// about what maps it.
	Charts    []string
	ChartsOff float64
	// Sizes are the conversions timed.
	Sizes  []string
	Chains []ToneMapChain
}

// ToneMapChain is one way of mapping HDR to SDR.
type ToneMapChain struct {
	// Path is the hardware path, or software.
	Path, Name string
	// Filters are the filters of a 4K film converted to 1080p.
	Filters string
	// Note is anything a reader has to know; Err is why it can't run here.
	Note, Err string
	// Readings are in the order of the report's Charts, Speeds in that of
	// its Sizes.
	Readings []ToneMapReading
	Speeds   []ToneMapSpeed
}

// ToneMapReading is what a chain made of a chart: each patch's average in
// 8-bit code values, and how many of the dark patches can be told apart
// (darkDetail). Full means the picture uses full range, not limited.
type ToneMapReading struct {
	Levels []float64
	Detail int
	Full   bool
	Err    string
}

// ToneMapSpeed is a chain's speed at one size: the frames a second of each
// conversion, on average, with one, two and more running side by side.
type ToneMapSpeed struct {
	FPS []float64
	Err string
}

// The chains' names.
const (
	chainPlay       = "as a play runs today"
	chainGPUCurve   = "GPU, BT.2390"
	chainGPUDecode  = "GPU decode and encode, tonemapx between"
	chainProcessor  = "tonemapx"
	chainProcessorZ = "zscale and tonemap, as a play runs today"
)

// toneChain is one chain: err is why it can't run here, else build gives
// what ffmpeg is told for a conversion.
type toneChain struct {
	path, name, note, err string
	build                 func(Spec) toneConversion
}

// toneConversion is what one conversion tells ffmpeg.
type toneConversion struct {
	// input goes before -i, and encoder after the filters.
	input, filters, encoder []string
	// format is the format of the frames the filters leave once they are in
	// memory, which onGPU says they are not.
	format string
	onGPU  bool
}

// playConversion is what a play decided as spec runs on a machine with
// caps, taken from the arguments the server gives it (ffmpegArgs), so that
// what is measured is what plays run.
func playConversion(caps Capabilities, spec Spec) toneConversion {
	path, _ := pipelineOn(caps.HWAccel, caps.Device)
	a := ffmpegArgs(caps, caps.Encoder, spec, Files{})
	after := func(option string, n int) int { return slices.Index(a, option) + n }
	c := toneConversion{
		input:   a[after("-stats_period", 2):after("-i", 0)],
		filters: []string{a[after("-vf", 1)]},
		encoder: a[after("-vf", 2):after("-g", 0)],
		format:  "yuv420p",
	}
	switch {
	case caps.gpuToneMap:
		// As detection's checks do, so that a decoder that fell back to the
		// processor fails here and isn't taken for the GPU.
		c.filters = append([]string{strictDecodeFilter(path)}, c.filters...)
		_, c.format = path.filters(spec, true, "nv12")
		c.onGPU = true
	case EncoderUploadFilter(caps.Encoder, caps.Device, false) != "":
		c.format, c.onGPU = "nv12", true
	}
	return c
}

// gpuCurves map scaled 10-bit frames to SDR on the GPU with the curve the
// server chooses (toneMapOptions), on the paths whose own chain leaves the
// curve to the driver: in OpenCL, which shares the frames' memory, on Intel
// and AMD, and in Metal on a Mac. The other paths' own chains already use it.
// Quick Sync takes frames back only into a pool of a size set beforehand.
// Only the Mac's has been run on real hardware.
var gpuCurves = map[string][]string{
	"videotoolbox": {"tonemap_videotoolbox=" + toneMapOptions("nv12")},
	"qsv":          {"hwmap=derive_device=opencl:mode=read", "tonemap_opencl=" + toneMapOptions("nv12"), "hwmap=derive_device=qsv:mode=write:reverse=1:extra_hw_frames=64", "format=qsv"},
	"vaapi":        {"hwmap=derive_device=opencl:mode=read", "tonemap_opencl=" + toneMapOptions("nv12"), "hwmap=derive_device=vaapi:mode=write:reverse=1", "format=vaapi"},
}

// toneSpec is a play that converts an HDR film to SDR H.264 of this size.
func toneSpec(hdr string, width, height int) Spec {
	return Spec{BurnIn: -1, Video: VideoPlan{Codec: "h264", Width: width, Height: height, HDR: hdr, BitDepth: 10, ToneMap: true}}
}

// hardwareToneChains are the chains of the hardware path caps chose.
func hardwareToneChains(caps Capabilities) []toneChain {
	path, _ := pipelineOn(caps.HWAccel, caps.Device)
	upload := EncoderUploadFilter(caps.Encoder, caps.Device, false)
	play := toneChain{path: caps.HWAccel, name: chainPlay, build: func(spec Spec) toneConversion { return playConversion(caps, spec) }}
	if !caps.gpuToneMap {
		play.note = "the processor maps HDR on this path: " + probeFailure(caps, caps.Encoder)
		if !caps.zscale {
			play.err = "neither the GPU nor this ffmpeg's processor filters can map HDR: " + probeFailure(caps, caps.Encoder)
		}
	}

	// scaled is what the other chains start with: 10-bit HDR frames decoded
	// and scaled on the GPU.
	scaled := func(spec Spec) toneConversion {
		scale, format := path.filters(spec, false, "p010le")
		return toneConversion{
			input:   slices.Concat(path.decode, path.devices),
			filters: append([]string{strictDecodeFilter(path), path.upload}, scale...),
			encoder: playConversion(caps, spec).encoder,
			format:  format, onGPU: true,
		}
	}
	decode := toneChain{path: caps.HWAccel, name: chainGPUDecode, build: func(spec Spec) toneConversion {
		c := scaled(spec)
		c.filters = append(c.filters, "hwdownload", "format="+c.format, "tonemapx="+toneMapOptions("nv12"))
		c.format, c.onGPU = "nv12", upload != ""
		if c.onGPU {
			c.filters = append(c.filters, upload)
		}
		return c
	}}
	if !caps.DoviToneMap {
		decode.err = noTonemapx
	}
	chains := []toneChain{play, decode}
	if curve, ok := gpuCurves[caps.HWAccel]; ok {
		chains = append(chains, toneChain{path: caps.HWAccel, name: chainGPUCurve, build: func(spec Spec) toneConversion {
			c := scaled(spec)
			c.filters, c.format = append(c.filters, curve...), "nv12"
			return c
		}})
	}
	if !caps.GPUFilters {
		for i := range chains[1:] {
			chains[i+1].err = "the GPU can't decode and scale: " + probeFailure(caps, caps.Encoder)
		}
	}
	return chains
}

// probeFailure is the first of detection's checks of encoder and its filters
// that did not pass; the ones after it depend on it.
func probeFailure(caps Capabilities, encoder string) string {
	for _, d := range caps.Diagnostics {
		if d.Encoder == encoder && !d.OK && d.Stage != "decode-scale-10bit" {
			return d.Detail
		}
	}
	return "detection didn't choose it"
}

const noTonemapx = "this ffmpeg has no tonemapx filter"

// processorToneChains are the chains that run on the processor alone, with
// the filters caps found.
func processorToneChains(caps Capabilities) []toneChain {
	soft := Capabilities{FFmpeg: caps.FFmpeg, Encoder: "libx264", HWAccel: "software", zscale: caps.zscale}
	tonemapx := toneChain{path: soft.HWAccel, name: chainProcessor, build: func(spec Spec) toneConversion {
		c := playConversion(soft, spec)
		c.filters = []string{fmt.Sprintf("scale=%d:%d", spec.Video.Width, spec.Video.Height), "tonemapx=" + toneMapOptions("yuv420p")}
		return c
	}}
	zscale := toneChain{path: soft.HWAccel, name: chainProcessorZ, build: func(spec Spec) toneConversion { return playConversion(soft, spec) }}
	if !caps.DoviToneMap {
		tonemapx.err = noTonemapx
	}
	if !caps.zscale {
		zscale.err = "this ffmpeg lacks the zscale or the tonemap filter"
	}
	if !slices.Contains(caps.Encoders, soft.Encoder) {
		tonemapx.err, zscale.err = "this ffmpeg has no libx264", "this ffmpeg has no libx264"
	}
	return []toneChain{tonemapx, zscale}
}

// CheckToneMapping measures the ways this machine's ffmpeg can map HDR to
// SDR: what each keeps of a dark picture, from the tone chart, and how fast
// it converts. It reads only pictures it makes itself, and changes nothing
// the server does; cmd/tonemapcheck prints what it finds. A chain that can't
// run is reported with the reason. The error is for what leaves nothing to
// report: no ffmpeg, no chart, or ctx ending.
func CheckToneMapping(ctx context.Context, check ToneMapCheck) (ToneMapReport, error) {
	return checkToneMapping(ctx, check, probeRunner(check.FFmpeg, false))
}

func checkToneMapping(ctx context.Context, check ToneMapCheck, run hardwareProbeRun) (ToneMapReport, error) {
	report := ToneMapReport{Nits: chartNits[:], Dark: darkPatches()}
	version := run(ctx, []string{"-version"}, 15*time.Second)
	if version.err != nil {
		return report, fmt.Errorf("start ffmpeg: %w", version.err)
	}
	report.Version, _, _ = strings.Cut(version.output, "\n")

	p := hardwareProbe{ctx: ctx, ffmpeg: check.FFmpeg, device: hwdevice.Index(check.Device), log: check.Log, run: run, low: run}
	defer p.removeInputs()
	p.encoders = run(ctx, []string{"-encoders"}, 15*time.Second).output

	charts, err := p.buildCharts(&report)
	if err != nil {
		return report, err
	}
	if check.AtOnce > 0 {
		for _, s := range toneSizes {
			report.Sizes = append(report.Sizes, s.String())
		}
	}
	for _, chain := range p.toneChains(check) {
		check.Log.Info("measuring", "path", chain.path, "chain", chain.name)
		report.Chains = append(report.Chains, p.measure(chain, charts, check))
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
	}
	return report, nil
}

// toneChains are the chains of every hardware path asked for, as detection
// finds them here, then the processor's own.
func (p *hardwareProbe) toneChains(check ToneMapCheck) []toneChain {
	detect := func(hwaccel string) Capabilities {
		check.Log.Info("detecting", "path", hwaccel)
		return detectHardware(p.ctx, check.FFmpeg, hwaccel, check.Device, check.Log, p.run, p.low)
	}
	caps := detect(check.HWAccel)
	var chains []toneChain
	for _, e := range videoEncoders {
		if e.codec != "h264" || e.hwaccel == "software" || !strings.Contains(p.encoders, " "+e.name+" ") ||
			check.HWAccel != "auto" && check.HWAccel != e.hwaccel {
			continue
		}
		on := caps
		if on.HWAccel != e.hwaccel && slices.Contains(caps.Encoders, e.name) {
			on = detect(e.hwaccel)
		}
		if on.HWAccel != e.hwaccel {
			chains = append(chains, toneChain{path: e.hwaccel, name: chainPlay, err: probeFailure(on, e.name)})
			continue
		}
		chains = append(chains, hardwareToneChains(on)...)
	}
	return append(chains, processorToneChains(caps)...)
}

// buildCharts builds every chart, reads each back for the report, and
// returns them with their files.
func (p *hardwareProbe) buildCharts(report *ToneMapReport) (map[toneChart]string, error) {
	files := map[toneChart]string{}
	for _, chart := range toneCharts {
		path, err := p.fixture(chart.input())
		if err != nil {
			return nil, fmt.Errorf("build the chart %v: %w", chart, err)
		}
		files[chart] = path
		levels, _, err := p.readChart(toneConversion{format: "yuv420p10le"}, path)
		if err != nil {
			return nil, fmt.Errorf("read the chart %v: %w", chart, err)
		}
		report.Charts = append(report.Charts, chart.String())
		for i, nits := range chartNits {
			report.ChartsOff = max(report.ChartsOff, math.Abs(4*levels[i]-float64(chart.code(nits))))
		}
	}
	return files, nil
}

// toneCharts are the charts every chain is given.
var toneCharts = func() []toneChart {
	var charts []toneChart
	for _, height := range []int{2160, 1080} {
		for _, hdr := range []string{"hdr10", "hlg"} {
			for _, gray := range []bool{false, true} {
				charts = append(charts, toneChart{hdr: hdr, gray: gray, width: height * 16 / 9, height: height})
			}
		}
	}
	return charts
}()

// readChart puts one frame of the chart in input through c's filters and
// gives its patches' levels. The frame is read at the depth the filters left
// it: VideoToolbox's stay 10-bit until the encoder, and having ffmpeg make
// them 8-bit here read up to 2 code values darker than the encoder's stream
// was.
func (p *hardwareProbe) readChart(c toneConversion, input string) (levels []float64, full bool, err error) {
	out := filepath.Join(p.dir, "reading.y4m")
	defer func() { _ = os.Remove(out) }()
	filters := slices.Clone(c.filters)
	if c.onGPU {
		filters = append(filters, "hwdownload", "format="+c.format)
	}
	planar := "yuv420p"
	if c.format == "p010le" || c.format == "yuv420p10le" {
		planar = "yuv420p10le"
	}
	filters = append(filters, "format="+planar)
	// -strict -1 lets the format hold 10-bit pictures.
	a := slices.Concat([]string{"-y"}, c.input, []string{"-i", input, "-frames:v", "1", "-an", "-vf", strings.Join(filters, ","), "-strict", "-1", "-f", "yuv4mpegpipe", out})
	if r := p.run(p.ctx, a, time.Minute); r.err != nil {
		return nil, false, r.err
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return nil, false, err
	}
	frame, err := parseLuma(b)
	if err != nil {
		return nil, false, err
	}
	return patchLevels(frame), frame.full, nil
}

// measure reads every chart through chain and times it.
func (p *hardwareProbe) measure(chain toneChain, charts map[toneChart]string, check ToneMapCheck) ToneMapChain {
	m := ToneMapChain{Path: chain.path, Name: chain.name, Note: chain.note, Err: chain.err}
	if m.Err != "" {
		return m
	}
	m.Filters = strings.Join(chain.build(toneSpec("hdr10", 1920, 1080)).filters, ",")
	read := 0
	for _, chart := range toneCharts {
		levels, full, err := p.readChart(chain.build(toneSpec(chart.hdr, 1920, 1080)), charts[chart])
		if err != nil {
			m.Readings = append(m.Readings, ToneMapReading{Err: p.why(chain.path, "tone-chart", err)})
			continue
		}
		read++
		m.Readings = append(m.Readings, ToneMapReading{Levels: levels, Full: full, Detail: darkDetail(levels, full)})
	}
	if read == 0 {
		// Nothing gets through, so there is nothing to time.
		m.Err = m.Readings[0].Err
		return m
	}
	if check.AtOnce < 1 {
		return m
	}
	for _, size := range toneSizes {
		m.Speeds = append(m.Speeds, p.timeChain(chain, size, check))
	}
	return m
}

// toneSize is a conversion that is timed: a film this many lines high to a
// picture that many.
type toneSize struct{ from, to int }

func (s toneSize) String() string { return pictureName(s.from) + " to " + pictureName(s.to) }

var toneSizes = []toneSize{{2160, 1080}, {2160, 720}, {1080, 1080}}

// film is the moving HDR10 picture the size is timed on: the 4K test's
// (hdrInput), at the size's height, with the metadata an HDR10 film has.
func (s toneSize) film() probeInput {
	in := hdrInput
	in.name = fmt.Sprintf("hdr10-film-%dp.mkv", s.from)
	in.source = fmt.Sprintf("testsrc2=s=%dx%d:r=24", s.from*16/9, s.from)
	in.args = hdrInputArgs("smpte2084", hdr10Mastering)
	return in
}

// endlessFrames is more frames than any timing gets through: its time ends
// it, so that conversions side by side all run for the whole of it.
const endlessFrames = 10_000_000

// timeChain times chain at size, first alone and then with more and more
// conversions side by side, up to check.AtOnce.
func (p *hardwareProbe) timeChain(chain toneChain, size toneSize, check ToneMapCheck) ToneMapSpeed {
	var speed ToneMapSpeed
	film, err := p.fixture(size.film())
	if err != nil {
		speed.Err = p.why(chain.path, "tone-speed", err)
		return speed
	}
	c := chain.build(toneSpec("hdr10", size.to*16/9, size.to))
	a := slices.Concat(c.input, []string{"-stream_loop", "-1", "-i", film, "-an", "-vf", strings.Join(c.filters, ",")}, c.encoder, benchmarkOutput(endlessFrames))
	for n := 1; n <= check.AtOnce; n++ {
		fps, errs := make([]float64, n), make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				r := p.run(p.ctx, slices.Clone(a), check.Time)
				if errs[i] = r.err; r.err == nil || errors.Is(r.err, context.DeadlineExceeded) {
					fps[i], errs[i] = pipelineFPS(r, endlessFrames)
				}
			})
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			speed.Err = fmt.Sprintf("%d at once: %s", n, p.why(chain.path, "tone-speed", err))
			return speed
		}
		sum := 0.0
		for _, f := range fps {
			sum += f
		}
		speed.FPS = append(speed.FPS, math.Round(sum/float64(n)*10)/10)
	}
	return speed
}

// why is err as an administrator is told it (record).
func (p *hardwareProbe) why(path, stage string, err error) string {
	encoder := path
	if e, ok := encoderOn(path, "h264"); ok {
		encoder = e.name
	}
	p.record(encoder, stage, hardwareProbeResult{err: err}, 0)
	return p.diagnostics[len(p.diagnostics)-1].Detail
}
