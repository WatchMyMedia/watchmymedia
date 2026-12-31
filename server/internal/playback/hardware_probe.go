package playback

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/bgwork"
	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/hwdevice"
)

// HardwareDiagnostic is kept for administrators, never in ordinary playback
// capabilities. Probes only read synthetic files owned by this detection.
type HardwareDiagnostic struct {
	Encoder string  `json:"encoder"`
	Stage   string  `json:"stage"`
	OK      bool    `json:"ok"`
	Device  *int    `json:"device,omitempty" required:"false"`
	Detail  string  `json:"detail,omitempty" required:"false"`
	FPS     float64 `json:"fps,omitempty" required:"false"`
}

type hardwareProbeResult struct {
	output string
	// at is when each line of output arrived, from the start of the run.
	at  []time.Duration
	err error
}
type hardwareProbeRun func(context.Context, []string, time.Duration) hardwareProbeResult

type hardwareProbe struct {
	ctx    context.Context
	ffmpeg string
	device *int
	log    *slog.Logger
	// goos is the platform probed, and node the render node for a device
	// index on it (renderNode); tests pass their own.
	goos string
	node func(*int) string
	// run runs ffmpeg at normal priority: the checks that take milliseconds
	// and the timed tests. low runs it below normal priority: building the
	// 4K and 1080p inputs (fixture), the probes that are real CPU work while
	// plays may be starting.
	run, low hardwareProbeRun
	encoders string
	dir      string
	// fixtures is what building each synthetic input came to.
	fixtures    map[string]error
	diagnostics []HardwareDiagnostic
}

// platform is the GOOS probed: the one given, else this machine's.
func (p *hardwareProbe) platform() string {
	if p.goos == "" {
		return runtime.GOOS
	}
	return p.goos
}

// renderNodeFor is the render node for a device index on the platform
// probed: the function given, else this machine's nodes.
func (p *hardwareProbe) renderNodeFor(device *int) string {
	if p.node == nil {
		return renderNode(device)
	}
	return p.node(device)
}

// Concurrent detections in one process must not benchmark each other's load.
// Waiting is cancellable, including when a saved preference supersedes a probe.
var hardwareProbeSlot = make(chan struct{}, 1)

// probeRunner runs ffmpeg below normal priority when low is set, so that
// detection does not compete with playback.
func probeRunner(ffmpeg string, low bool) hardwareProbeRun {
	return func(ctx context.Context, args []string, timeout time.Duration) hardwareProbeResult {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := ffexec.Command(ctx, ffmpeg, ffexec.FFmpegArgs(args...)...)
		cmd.LowPriority = low
		out := lineClock{start: time.Now()}
		cmd.Stdout = &out
		err := cmd.Run()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return hardwareProbeResult{output: out.text.String(), at: out.at, err: err}
	}
}

// lineClock keeps what ffmpeg writes and when each line of it arrived.
type lineClock struct {
	start time.Time
	text  strings.Builder
	at    []time.Duration
}

func (w *lineClock) Write(b []byte) (int, error) {
	now := time.Since(w.start)
	for range bytes.Count(b, []byte("\n")) {
		w.at = append(w.at, now)
	}
	return w.text.Write(b)
}

func (p *hardwareProbe) record(encoder, stage string, r hardwareProbeResult, fps float64) bool {
	d := HardwareDiagnostic{Encoder: encoder, Stage: stage, OK: r.err == nil, Device: hwdevice.Index(p.device), FPS: fps}
	if r.err != nil {
		detail := r.err.Error()
		if p.dir != "" {
			detail = strings.ReplaceAll(detail, p.dir, "<hardware-probe>")
		}
		detail = strings.ReplaceAll(detail, p.ffmpeg, "ffmpeg")
		// ffmpeg says "Permission denied" opening a render node the server's
		// user may not read, the usual Docker failure; say what to do.
		if needsRenderNode(hwaccelOf(encoder), p.platform()) && strings.Contains(detail, "ermission denied") {
			if node := p.renderNodeFor(p.device); node != "" {
				detail += fmt.Sprintf(" (the server's user cannot open %s: it needs the group that owns the device, or in Docker pass --device /dev/dri and let the entrypoint add the group)", node)
			}
		}
		// MPP fails the same way on an arm64 machine that isn't a Rockchip
		// board and on one whose devices the server can't open. Jellyfin's
		// Docker guide for these boards also lifts Docker's masked /proc and
		// /sys paths and its AppArmor profile, and so does this advice.
		if hwaccelOf(encoder) == "rkmpp" && (strings.Contains(detail, "MPP context") || strings.Contains(detail, "ermission denied")) {
			detail += " (on a Rockchip board, MPP needs /dev/mpp_service, /dev/rga, /dev/dma_heap and /dev/dri, and HDR tone mapping /dev/mali0: in Docker pass each with --device and start the container with --security-opt systempaths=unconfined and --security-opt apparmor=unconfined; the entrypoint adds the server's user to the groups that own them, elsewhere it needs those groups)"
		}
		// Error tails are already bounded by ffexec. Also bound non-process errors.
		d.Detail = string([]rune(detail)[:min(len([]rune(detail)), 2000)])
	}
	p.diagnostics = append(p.diagnostics, d)
	return d.OK
}

// detectHardware runs the probes through run, at normal priority, except
// building the 4K input, which starts on low. The listings and one-frame
// checks take milliseconds, so they cannot hold up playback; below normal
// priority, on an M5 whose cores were all busy, listing the encoders took
// 18 s, past its timeout, and detection fell back to software.
func detectHardware(ctx context.Context, ffmpeg, pref string, device *int, log *slog.Logger, run, low hardwareProbeRun) Capabilities {
	return detectHardwareOn(ctx, ffmpeg, pref, device, log, run, low, runtime.GOOS, renderNode)
}

// detectHardwareOn is detectHardware for a platform, with node giving the
// render node for a device index on it.
func detectHardwareOn(ctx context.Context, ffmpeg, pref string, device *int, log *slog.Logger, run, low hardwareProbeRun, goos string, node func(*int) string) Capabilities {
	c := Capabilities{FFmpeg: ffmpeg, Encoders: []string{}, Encoder: "libx264", HWAccel: "software", MaxHeight: 1080, Detected: time.Now()}
	p := hardwareProbe{ctx: ctx, ffmpeg: ffmpeg, device: hwdevice.Index(device), log: log, run: run, low: low, goos: goos, node: node}
	defer p.removeInputs()
	if err := hwdevice.ValidateOn(pref, device, goos); err != nil {
		p.record(pref, "device", hardwareProbeResult{err: err}, 0)
		c.Diagnostics = p.diagnostics
		return c
	}
	listed := run(ctx, []string{"-encoders"}, 15*time.Second)
	p.encoders = listed.output
	if listed.err != nil {
		p.record("ffmpeg", "encoders", listed, 0)
	}
	for _, e := range videoEncoders {
		if ctx.Err() != nil {
			break
		}
		if !strings.Contains(p.encoders, " "+e.name+" ") {
			continue
		}
		// A CUDA index is not a DirectX index. Do not probe other backends on it.
		if p.device != nil && e.hwaccel != "software" && e.hwaccel != pref {
			continue
		}
		// A render node the machine lacks is the whole story for VAAPI
		// (and QSV on Linux): say so once per encoder instead of letting
		// ffmpeg fail to open a device nobody named.
		if needsRenderNode(e.hwaccel, p.platform()) && p.renderNodeFor(p.device) == "" {
			missing := "no /dev/dri render node is visible; in Docker start the container with --device /dev/dri"
			if p.device != nil {
				missing = fmt.Sprintf("/dev/dri/renderD%d does not exist; the render node number counts from 0 at renderD128", 128+*p.device)
			}
			p.record(e.name, "device", hardwareProbeResult{err: errors.New(missing)}, 0)
			continue
		}
		if e.hwaccel != "software" {
			r := run(ctx, p.encoderProbeArgs(e.name), 15*time.Second)
			if !p.record(e.name, "encode", r, 0) {
				log.Info("hardware encoder not usable", "encoder", e.name, "err", r.err)
				continue
			}
		}
		c.Encoders = append(c.Encoders, e.name)
	}
	filters := run(ctx, []string{"-filters"}, 15*time.Second)
	if filters.err != nil {
		p.record("ffmpeg", "filters", filters, 0)
	}
	c.zscale = strings.Contains(filters.output, " zscale ") && strings.Contains(filters.output, " tonemap ")
	c.ToneMap = c.zscale
	c.LibASS = strings.Contains(filters.output, " subtitles ")
	c.Overlay = strings.Contains(filters.output, " overlay ")
	c.audio = audioFiltersFrom(filters.output)
	if strings.Contains(filters.output, " tonemapx ") {
		help := run(ctx, []string{"-h", "filter=tonemapx"}, 15*time.Second)
		c.DoviToneMap = help.err == nil && strings.Contains(help.output, "apply_dovi")
	}
	bsfs := run(ctx, []string{"-bsfs"}, 15*time.Second)
	c.doviStrip = slices.Contains(strings.Fields(bsfs.output), "dovi_rpu")
	have := func(enc string) bool { return slices.Contains(c.Encoders, enc) }
	usable := func(hw string) bool {
		e, ok := encoderOn(hw, "h264")
		if ok && have(e.name) {
			c.Encoder, c.HWAccel = e.name, hw
			return true
		}
		return false
	}
	if pref != "" && pref != "auto" {
		if !usable(pref) && pref != "software" {
			log.Warn("requested hardware encoder unavailable; using software", "requested", pref)
			p.record(pref, "selection", hardwareProbeResult{err: errors.New("requested hardware backend is unavailable on the selected adapter")}, 0)
		}
	} else {
		// Rockchip's MPP encoders are in arm64 builds alone.
		order := []string{"nvenc", "qsv", "vaapi", "rkmpp"}
		switch p.platform() {
		case "darwin":
			order = []string{"videotoolbox"}
		case "windows":
			order = []string{"nvenc", "qsv", "amf"}
		}
		for _, hw := range order {
			if usable(hw) {
				break
			}
		}
	}
	if c.HWAccel == "software" && !have("libx264") {
		p.record("libx264", "selection", hardwareProbeResult{err: errors.New("FFmpeg has no usable H.264 encoder; transcoding is unavailable")}, 0)
		log.Warn("ffmpeg has no usable H.264 encoder")
	}
	if c.HWAccel != "software" && ctx.Err() == nil {
		select {
		case hardwareProbeSlot <- struct{}{}:
			defer func() { <-hardwareProbeSlot }()
		case <-ctx.Done():
			p.record(c.Encoder, "selection", hardwareProbeResult{err: ctx.Err()}, 0)
			c.Diagnostics = p.diagnostics
			return c
		}
		c.Device = hwdevice.Index(p.device)
		if path, ok := pipelineOnOS(c.HWAccel, c.Device, p.platform(), p.renderNodeFor); ok {
			c.GPUFilters = p.gpuWorks(c.Encoder, path, false)
			if c.GPUFilters {
				works, probed := p.gpuTenBit(c.Encoder, path)
				c.tenBitOnCPU = probed && !works
			}
			c.gpuToneMap = c.GPUFilters && p.gpuWorks(c.Encoder, path, true)
			c.ToneMap = c.ToneMap || c.gpuToneMap
		}
		if e, ok := encoderOn(c.HWAccel, "hevc"); ok && have(e.name) {
			c.HEVCEncoder = e.name
		}
		if p.fourKWorthTesting(c) {
			c.Speed4K = p.speed4K(c)
		}
		if c.Speed4K >= fourKRealtime {
			c.MaxHeight = 2160
		}
		// Without a 4K result the conversion limit would stay at the eight
		// there are before any test; the 1080p test gives one, from what a
		// 1080p play on this encoder costs.
		if c.Speed4K == 0 && ctx.Err() == nil {
			c.speed1080 = p.speed1080(c)
		}
	}
	c.Diagnostics = p.diagnostics
	return c
}

func (p *hardwareProbe) encoderProbeArgs(encoder string) []string {
	return p.encoderProbeArgsAt(encoder, "256x256")
}

// encoderProbeArgsAt encode one black frame of size on encoder.
func (p *hardwareProbe) encoderProbeArgsAt(encoder, size string) []string {
	// VAAPI names its render node and uploads to it even without an
	// explicit index (EncoderDeviceArgs, EncoderUploadFilter).
	input, output := encoderDeviceArgsOn(encoder, p.device, p.platform(), p.renderNodeFor)
	ten := strings.HasPrefix(encoder, "hevc_")
	vf := "format=nv12"
	if ten {
		vf = "format=p010le"
	}
	if upload := EncoderUploadFilter(encoder, p.device, ten); upload != "" {
		vf = upload
	}
	a := append(input, "-f", "lavfi", "-i", "color=black:s="+size+":d=0.1", "-frames:v", "1", "-vf", vf, "-c:v", encoder)
	if ten {
		a = append(a, "-profile:v", "main10")
	}
	a = append(a, output...)
	return append(a, "-f", "null", "-")
}

// probeInput is a synthetic input the probes decode: an encoded file, not a
// raw lavfi input masquerading as a decoder probe.
type probeInput struct {
	name, codec, source string
	frames              int
	// args are the encoder's, after -c:v codec.
	args []string
	// heavy is an input that is CPU work to build even for a hardware
	// probe (fixture).
	heavy bool
}

var (
	// smallInput is for the one-frame decode checks.
	smallInput = probeInput{name: "h264.mkv", codec: "libx264", source: "color=black:s=512x288:r=24", frames: 2,
		args: []string{"-preset", "ultrafast", "-pix_fmt", "yuv420p"}}
	// tenBitInput is HEVC Main 10 without HDR, as many films are, for the
	// check that the GPU chain takes 10-bit frames to 8-bit ones.
	tenBitInput = probeInput{name: "hevc10.mkv", codec: "libx265", source: "color=black:s=512x288:r=24", frames: 2,
		args: []string{"-preset", "ultrafast", "-pix_fmt", "yuv420p10le", "-x265-params", "pools=1:frame-threads=1:log-level=error"}}
	// hdrInput is HEVC Main 10 with HDR10 colour metadata, for the tone
	// mapping check and the 4K test.
	hdrInput = probeInput{name: "hevc10-hdr.mkv", codec: "libx265", source: "testsrc2=s=3840x2160:r=24", frames: 12, heavy: true,
		args: hdrInputArgs("smpte2084")}
	// filmInput is a second of 1080p H.264 at about a Blu-ray's bitrate
	// (28 Mb/s), for the 1080p test (speed1080): the processor's, and a
	// hardware encoder's that has no 4K result. Grain
	// that changes every frame makes libx264 work as it does on a grainy
	// film, filling the 8 Mb/s a 1080p conversion is given; a clean test
	// picture came to 5 Mb/s and converted nearly three times as fast, which
	// would overstate the processor. No B-frames: looped, they give the null
	// muxer timestamps it warns about.
	filmInput = probeInput{name: "h264-1080p.mkv", codec: "libx264", source: "testsrc2=s=1920x1080:r=24,noise=alls=6:allf=t", frames: 24, heavy: true,
		args: []string{"-preset", "superfast", "-bf", "0", "-crf", "18", "-maxrate", "20M", "-bufsize", "20M", "-pix_fmt", "yuv420p"}}
)

// hdrInputArgs encode an input as HEVC Main 10 in BT.2020 with a transfer
// function (smpte2084 for HDR10, arib-std-b67 for HLG), with any more x265
// options given.
func hdrInputArgs(transfer string, x265 ...string) []string {
	params := append([]string{"pools=1:frame-threads=1:log-level=error:colorprim=bt2020:transfer=" + transfer + ":colormatrix=bt2020nc"}, x265...)
	return []string{"-preset", "ultrafast", "-vf", "format=yuv420p10le,setparams=color_primaries=bt2020:color_trc=" + transfer + ":colorspace=bt2020nc",
		"-pix_fmt", "yuv420p10le", "-x265-params", strings.Join(params, ":"),
		"-color_primaries", "bt2020", "-color_trc", transfer, "-colorspace", "bt2020nc"}
}

// fixture builds in, once a probe.
func (p *hardwareProbe) fixture(in probeInput) (string, error) {
	if !strings.Contains(p.encoders, " "+in.codec+" ") {
		return "", fmt.Errorf("%s is unavailable; cannot create the synthetic decoder input", in.codec)
	}
	if err, built := p.fixtures[in.name]; built {
		if err != nil {
			return "", err
		}
		return filepath.Join(p.dir, in.name), nil
	}
	if p.dir == "" {
		var err error
		p.dir, err = os.MkdirTemp("", "watchmymedia-hardware-")
		if err != nil {
			return "", err
		}
	}
	path := filepath.Join(p.dir, in.name)
	args := []string{"-y", "-f", "lavfi", "-i", in.source, "-frames:v", strconv.Itoa(in.frames), "-an", "-c:v", in.codec}
	args = append(append(args, in.args...), "-f", "matroska", path)
	// The small inputs take milliseconds. The 4K one is CPU work even for a
	// hardware probe (1.4 s of one core on an M5), and so is the 1080p one
	// (0.2 s on an M5, seconds on a board's small cores) when a hardware
	// encoder without a 4K result is timed on it during detection, so they
	// start below normal priority, and are built again at normal priority
	// when that times out: on an M5 whose cores were all busy, the low 4K
	// build had not finished in a minute, kept to the busy efficiency
	// cores, while a normal one took 5 s. Without the 4K input there is no
	// 4K and no GPU tone mapping. The processor's own test builds the 1080p
	// input only while nothing plays, and its low runner is its normal one.
	var r hardwareProbeResult
	if in.heavy {
		r = p.low(p.ctx, args, 20*time.Second)
		if errors.Is(r.err, context.DeadlineExceeded) && p.ctx.Err() == nil {
			p.log.Info("probe input timed out below normal priority; building it at normal priority", "input", in.name)
			r = p.run(p.ctx, args, 60*time.Second)
		}
	} else {
		r = p.run(p.ctx, args, 15*time.Second)
	}
	if r.err == nil {
		if st, err := os.Stat(path); err != nil {
			r.err = err
		} else if !st.Mode().IsRegular() || st.Size() == 0 {
			r.err = errors.New("synthetic input was not written")
		}
	}
	if r.err != nil {
		// A build that was cut short can leave part of a file behind.
		_ = os.Remove(path)
	}
	if p.fixtures == nil {
		p.fixtures = map[string]error{}
	}
	// gpuWorks and speed4K both want the 4K input; one that failed is not
	// built again.
	p.fixtures[in.name] = r.err
	if !p.record(in.codec, "fixture", r, 0) {
		return "", r.err
	}
	return path, nil
}

// removeInputs deletes what fixture built.
func (p *hardwareProbe) removeInputs() {
	if p.dir != "" {
		_ = os.RemoveAll(p.dir)
	}
}

// Requiring the hardware pixel format before hwupload makes silent software
// decode fallback fail this probe; it does not add a GPU/CPU frame round trip.
func strictDecodeFilter(p pipeline) string {
	for i, a := range p.decode {
		if a == "-hwaccel_output_format" && i+1 < len(p.decode) {
			return "format=" + p.decode[i+1]
		}
	}
	return "null"
}

func (p *hardwareProbe) gpuWorks(encoder string, path pipeline, toneMap bool) bool {
	stage := "decode-scale"
	if toneMap {
		stage = "decode-tonemap"
	}
	in := smallInput
	if toneMap {
		in = hdrInput
	}
	input, err := p.fixture(in)
	if err != nil {
		return p.record(encoder, stage, hardwareProbeResult{err: err}, 0)
	}
	spec := Spec{Video: VideoPlan{Codec: "h264", Width: 256, Height: 144, BitDepth: 8}}
	if toneMap {
		// 4K to 360p, the smallest rung, which Rockchip's RGA scales in
		// one pass; it can't shrink a picture more than 8 times in one.
		spec.Video = VideoPlan{Codec: "h264", Width: 640, Height: 360, HDR: "hdr10", BitDepth: 10, ToneMap: true}
	}
	return p.record(encoder, stage, p.run(p.ctx, p.gpuCheckArgs(encoder, path, input, spec), 15*time.Second), 0)
}

// gpuCheckArgs convert one frame of input as spec says on path's GPU chain.
func (p *hardwareProbe) gpuCheckArgs(encoder string, path pipeline, input string, spec Spec) []string {
	a := append(append([]string(nil), path.decode...), path.devices...)
	a = append(a, "-i", input, "-frames:v", "1", "-an", "-vf", strictDecodeFilter(path)+","+strings.Join(gpuChain(path, spec, false), ","), "-c:v", encoder)
	_, output := encoderDeviceArgsOn(encoder, p.device, p.platform(), p.renderNodeFor)
	a = append(a, output...)
	return append(a, "-f", "null", "-")
}

// gpuTenBit reports whether path's GPU chain takes a 10-bit SDR source to
// an 8-bit picture as it does an 8-bit one: decoders and scalers that take
// 8-bit frames don't all take 10-bit ones (some of Rockchip's RGA scalers
// don't), and a play that fails on the GPU starts again on the processor,
// paying twice at every start and seek. probed is false when the check
// couldn't run, as without libx265 to build its input; nothing is known
// then, and 10-bit sources stay on the GPU as before.
func (p *hardwareProbe) gpuTenBit(encoder string, path pipeline) (works, probed bool) {
	const stage = "decode-scale-10bit"
	input, err := p.fixture(tenBitInput)
	if err != nil {
		p.record(encoder, stage, hardwareProbeResult{err: err}, 0)
		return false, false
	}
	spec := Spec{Video: VideoPlan{Codec: "h264", Width: 256, Height: 144, BitDepth: 10}}
	return p.record(encoder, stage, p.run(p.ctx, p.gpuCheckArgs(encoder, path, input, spec), 15*time.Second), 0), true
}

func (p *hardwareProbe) pipelineBenchmarkArgs(c Capabilities, input string) []string {
	path, gpu := pipelineOnOS(c.HWAccel, c.Device, p.platform(), p.renderNodeFor)
	gpu = gpu && c.GPUFilters && c.gpuToneMap
	var a, f []string
	if gpu {
		a = append(append(a, path.decode...), path.devices...)
		spec := Spec{Video: VideoPlan{Codec: "h264", Width: 3840, Height: 2160, HDR: "hdr10", BitDepth: 10, ToneMap: true}}
		f = append([]string{strictDecodeFilter(path)}, gpuChain(path, spec, false)...)
	} else {
		init, _ := encoderDeviceArgsOn(c.Encoder, c.Device, p.platform(), p.renderNodeFor)
		a = append(a, init...)
		f = append([]string{"scale=3840:2160"}, ToneMapFilters()...)
		f = append(f, "format=yuv420p")
		if upload := EncoderUploadFilter(c.Encoder, c.Device, false); upload != "" {
			f = append(f, upload)
		}
	}
	a = append(a, "-stream_loop", "-1", "-i", input, "-an", "-vf", strings.Join(f, ","), "-c:v", c.Encoder)
	a = append(a, encoderArgs(c.Encoder, 20_000_000, 2160, false)...)
	_, output := encoderDeviceArgsOn(c.Encoder, c.Device, p.platform(), p.renderNodeFor)
	a = append(a, output...)
	return append(a, benchmarkOutput(fourKBenchmarkFrames)...)
}

// fourKBenchmarkFrames is how many frames the 4K test converts: two seconds
// of a film.
const fourKBenchmarkFrames = 48

// benchmarkOutput ends a timed test after frames frames, which ffmpeg
// reports every 50 ms (pipelineFPS) and writes nowhere.
func benchmarkOutput(frames int) []string {
	return []string{"-frames:v", strconv.Itoa(frames), "-g", "120", "-progress", "pipe:1", "-stats_period", "0.05", "-nostats", "-f", "null", "-"}
}

// fourKWorthTesting reports whether the 4K test can come to anything on
// c's encoder. On a Rockchip board it can't without the Mali GPU's tone
// mapping: the CPU filters would map 4K HDR on the board's small cores,
// far below real time, for the whole 30 s the test allows, at normal
// priority, at every start. Nor where MPP won't encode a 2160p picture, as
// it may refuse to on boards whose encoder is rated for 1080p at most (the
// RK3566, RK3568 and RK3399). The skip is recorded as the 4K test's diagnostic, and the 1080p test
// sets the limit instead.
func (p *hardwareProbe) fourKWorthTesting(c Capabilities) bool {
	if c.HWAccel != "rkmpp" {
		return true
	}
	const stage = "4k-pipeline"
	if !c.gpuToneMap {
		p.record(c.Encoder, stage, hardwareProbeResult{err: errors.New("not run: HDR can't be tone mapped on this board's GPU, and the processor is far too slow to map 4K")}, 0)
		return false
	}
	r := p.run(p.ctx, p.encoderProbeArgsAt(c.Encoder, "3840x2160"), 15*time.Second)
	if !p.record(c.Encoder, "encode-2160p", r, 0) {
		p.record(c.Encoder, stage, hardwareProbeResult{err: errors.New("not run: the encoder can't encode a 2160p picture")}, 0)
		return false
	}
	return true
}

// speed4K runs at normal priority, as playback sessions do. Below it (nice,
// and macOS's background policy, which keeps a process to the efficiency
// cores), a Mac busy with other work converted at as little as a tenth of
// the rate a session got.
func (p *hardwareProbe) speed4K(c Capabilities) float64 {
	input, err := p.fixture(hdrInput)
	if err == nil && !c.gpuToneMap && !c.zscale {
		err = errors.New("no HDR-to-SDR filter path is available")
	}
	if err != nil {
		p.record(c.Encoder, "4k-pipeline", hardwareProbeResult{err: err}, 0)
		return 0
	}
	r := p.run(p.ctx, p.pipelineBenchmarkArgs(c, input), 30*time.Second)
	fps := 0.0
	if r.err == nil {
		fps, r.err = pipelineFPS(r, fourKBenchmarkFrames)
	}
	p.record(c.Encoder, "4k-pipeline", r, fps)
	return fps
}

// The processor's test converts softwareBenchmarkFrames frames, ten seconds
// of a film, and stops at softwareBenchmarkTime, whichever comes first: about
// two seconds on a 4-core machine, and never more than five on a slower one,
// which is timed over the frames it converted.
const (
	softwareBenchmarkFrames = 240
	softwareBenchmarkTime   = 5 * time.Second
)

// softwareBenchmarkArgs is what a play converted on the processor runs for
// a 1080p film (session.go's args for libx264), on filmInput played over
// and over. Software conversions are 1080p at most (MaxHeight).
func softwareBenchmarkArgs(input string) []string {
	a := []string{"-stream_loop", "-1", "-i", input, "-an", "-vf", "scale=1920:1080,format=yuv420p", "-c:v", "libx264"}
	a = append(a, encoderArgs("libx264", 0, 1080, false)...)
	return append(a, benchmarkOutput(softwareBenchmarkFrames)...)
}

// hardwareBenchmarkTime bounds the 1080p test on a hardware encoder, which
// can take a second to open its decoder and encoder before the first frame
// (pipelineFPS doesn't count that).
const hardwareBenchmarkTime = 10 * time.Second

// pipeline1080Args is what a play of an 8-bit 1080p film converted to the
// 1080p rung runs on c's hardware encoder (session.go's args): on the GPU
// chain where c has one, else decoded and scaled on the processor and
// handed to the encoder, on filmInput played over and over.
func (p *hardwareProbe) pipeline1080Args(c Capabilities, input string) []string {
	path, gpu := pipelineOnOS(c.HWAccel, c.Device, p.platform(), p.renderNodeFor)
	var a, f []string
	if gpu && c.GPUFilters {
		a = append(append(a, path.decode...), path.devices...)
		spec := Spec{Video: VideoPlan{Codec: "h264", Width: 1920, Height: 1080, BitDepth: 8}}
		f = append([]string{strictDecodeFilter(path)}, gpuChain(path, spec, false)...)
	} else {
		init, _ := encoderDeviceArgsOn(c.Encoder, c.Device, p.platform(), p.renderNodeFor)
		a = append(a, init...)
		f = []string{"scale=1920:1080", "format=yuv420p"}
		if upload := EncoderUploadFilter(c.Encoder, c.Device, false); upload != "" {
			f = append(f, upload)
		}
	}
	a = append(a, "-stream_loop", "-1", "-i", input, "-an", "-vf", strings.Join(f, ","), "-c:v", c.Encoder)
	a = append(a, encoderArgs(c.Encoder, 0, 1080, false)...)
	_, output := encoderDeviceArgsOn(c.Encoder, c.Device, p.platform(), p.renderNodeFor)
	a = append(a, output...)
	return append(a, benchmarkOutput(softwareBenchmarkFrames)...)
}

// speed1080 converts a 1080p film to the 1080p rung on c's encoder, for
// softwareBenchmarkFrames frames or until its time runs out, and gives the
// frames a second of what it converted. On the processor (libx264) it is
// the processor's test, which runs only while nothing plays
// (measureSoftwareSpeed), so it neither slows a play nor is slowed by one;
// ConversionsForSoftwareSpeed turns it into a limit. On a hardware encoder
// that has no 4K result, as on boards whose encoder stops at 1080p, it runs
// with the rest of detection, like the 4K test, and
// ConversionsForHardwareSpeed turns it into a limit. Both run at normal
// priority, as plays do.
func (p *hardwareProbe) speed1080(c Capabilities) float64 {
	const stage = "1080p-pipeline"
	input, err := p.fixture(filmInput)
	if err != nil {
		p.record(c.Encoder, stage, hardwareProbeResult{err: err}, 0)
		return 0
	}
	software := c.HWAccel == "software"
	args, limit := softwareBenchmarkArgs(input), softwareBenchmarkTime
	if !software {
		args, limit = p.pipeline1080Args(c, input), hardwareBenchmarkTime
	}
	r := p.run(p.ctx, args, limit)
	cut := errors.Is(r.err, context.DeadlineExceeded) && p.ctx.Err() == nil
	fps, untimed := 0.0, false
	if r.err == nil || cut {
		fps, r.err = pipelineFPS(r, softwareBenchmarkFrames)
		// A hardware encoder that converted nothing in its time is
		// broken, not slow: no speed, as for any other failure.
		untimed = r.err != nil && cut && software
	}
	if untimed {
		// The test had all its time and converted too few frames to time:
		// libx264 holds its first frames back to look ahead, and on a slow
		// enough processor none, or one report's worth, came out before the
		// end. Such a processor is given untimedFPS, and with it a limit of
		// one, not no speed and the eight conversions there were before.
		r.err, fps = nil, untimedFPS
	}
	p.record(c.Encoder, stage, r, fps)
	if untimed {
		p.diagnostics[len(p.diagnostics)-1].Detail = fmt.Sprintf("too few frames were converted in %v to time them; counted as %v fps", softwareBenchmarkTime, untimedFPS)
	}
	return fps
}

// untimedFPS is the speed of a test that ran its whole time without
// converting enough frames to time (speed1080).
const untimedFPS = 1.0

// measureSoftwareSpeed runs the processor's test (speed1080) once gate lets
// it, and again from the start when gate stops it, as it does when a play
// starts. It waits for a hardware probe running for another detection, as
// they wait for each other. It returns what the test came to and its
// diagnostics, or ctx's error when the detection ends first.
func measureSoftwareSpeed(ctx context.Context, gate bgwork.Gate, ffmpeg string, log *slog.Logger, run hardwareProbeRun) (float64, []HardwareDiagnostic, error) {
	var fps float64
	var diagnostics []HardwareDiagnostic
	err := gate.Run(ctx, func(ctx context.Context) error {
		select {
		case hardwareProbeSlot <- struct{}{}:
			defer func() { <-hardwareProbeSlot }()
		case <-ctx.Done():
			return ctx.Err()
		}
		// Detection found libx264 in ffmpeg's list of encoders; fixture
		// asks the list for the encoder it builds the input with.
		p := hardwareProbe{ctx: ctx, ffmpeg: ffmpeg, log: log, run: run, low: run, encoders: " libx264 "}
		defer p.removeInputs()
		measured := p.speed1080(Capabilities{Encoder: "libx264", HWAccel: "software"})
		// The gate looks for plays once a second, so one that started in
		// the test's last second shared the processor with it unseen. Such
		// a test measured less than the processor does and runs again once
		// nothing plays.
		if gate.Busy != nil && gate.Busy() {
			return bgwork.ErrBusy
		}
		fps, diagnostics = measured, p.diagnostics
		return nil
	})
	return fps, diagnostics, err
}

// pipelineFPS times the frames alone: from the first progress block that
// reports frames to the end of the run. Starting ffmpeg, opening the input
// and creating the decoder and encoder sessions come before the first frame,
// once per session; on a busy machine they can take longer than the frames.
// A run ends with want frames, or, when its timeout stopped it
// (context.DeadlineExceeded), at its last progress block.
func pipelineFPS(r hardwareProbeResult, want int) (float64, error) {
	cut := errors.Is(r.err, context.DeadlineExceeded)
	frames, first, last, ended := 0, -1, 0, false
	var from, to time.Duration
	for i, line := range strings.Split(r.output, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "frame="); ok {
			frames, _ = strconv.Atoi(strings.TrimSpace(v))
		}
		v, ok := strings.CutPrefix(line, "progress=")
		if !ok || i >= len(r.at) {
			continue
		}
		if first < 0 && frames > 0 {
			first, from = frames, r.at[i]
		}
		last, to, ended = frames, r.at[i], v == "end"
	}
	switch {
	case ended && last != want, !ended && !cut:
		return 0, fmt.Errorf("the pipeline did not report all %d encoded frames", want)
	case first < 0:
		return 0, errors.New("the pipeline encoded no frame in the time the test allows")
	case first == last || to <= from:
		return 0, fmt.Errorf("the pipeline reported %d frames at once, so they could not be timed", last)
	}
	return math.Floor(float64(last-first)/(to-from).Seconds()*10) / 10, nil
}
