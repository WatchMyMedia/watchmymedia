package playback

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/bgwork"
	"watchmymedia/server/internal/ffexec"
	"watchmymedia/server/internal/hwdevice"
)

// Detecting what ffmpeg can do takes a few seconds (test encodes on every
// hardware path, a timed 4K encode), longer on a machine whose drivers
// make the tests time out. The server listens meanwhile: DetectInBackground
// runs it, and what needs the result waits for it (Capabilities). The last
// result is kept in a file and used at once while ffmpeg, the preference
// and the build are the same, and detection then runs again to catch a
// GPU that has come or gone. Where it finds no hardware encoder, the
// processor's own test runs after it, once nothing plays, and sets the
// conversion limit (measureSoftware).

// capsWait is how long Capabilities waits for detection before it answers
// with the software defaults.
const capsWait = 30 * time.Second

// defaultCaps is what a transcode uses before detection says otherwise:
// libx264 at 1080p, as when detection finds no hardware.
func defaultCaps(ffmpeg string) Capabilities {
	return Capabilities{FFmpeg: ffmpeg, Encoders: []string{}, Encoder: "libx264", HWAccel: "software", MaxHeight: 1080}
}

// Capabilities is what ffmpeg can do, waiting (up to capsWait) for
// detection to finish.
func (m *Manager) Capabilities() Capabilities {
	return m.CapabilitiesContext(context.Background())
}

// CapabilitiesContext also stops waiting when this playback attempt ends.
// Canceling one viewer must not cancel server-wide encoder detection.
func (m *Manager) CapabilitiesContext(ctx context.Context) Capabilities {
	m.capsMu.Lock()
	ready := m.capsReady
	m.capsMu.Unlock()
	t := time.NewTimer(capsWait)
	defer t.Stop()
	select {
	case <-ready:
	case <-t.C:
		m.log.Warn("encoder detection is taking long; using software defaults meanwhile")
	case <-m.ctx.Done():
	case <-ctx.Done():
	}
	return m.currentCaps()
}

// currentCaps is what is known now, without waiting: for building a
// session's command line, whose decision has already waited.
func (m *Manager) currentCaps() Capabilities {
	m.capsMu.Lock()
	defer m.capsMu.Unlock()
	c := m.caps
	c.Encoders = slices.Clone(c.Encoders)
	if c.Encoders == nil {
		c.Encoders = []string{}
	}
	c.Diagnostics = append([]HardwareDiagnostic(nil), c.Diagnostics...)
	c.Device = hwdevice.Index(c.Device)
	return c
}

// SetAdapterScanner configures bounded inventory discovery before serving.
// Nil keeps the existing behavior on platforms without native enumeration.
func (m *Manager) SetAdapterScanner(scan hwdevice.Scanner) {
	m.capsMu.Lock()
	defer m.capsMu.Unlock()
	m.adapterScan = scan
}

func (m *Manager) HardwareAdapters() *hwdevice.Inventory {
	m.capsMu.Lock()
	defer m.capsMu.Unlock()
	if m.adapters == nil {
		return nil
	}
	i := m.adapters.Clone()
	return &i
}

func (m *Manager) setAdapters(gen int, i hwdevice.Inventory) bool {
	m.capsMu.Lock()
	defer m.capsMu.Unlock()
	if gen != m.capsGen {
		return false
	}
	copy := i.Clone()
	m.adapters = &copy
	return true
}

// newDetection starts a detection that supersedes any before it, and
// returns its number for setCaps.
func (m *Manager) newDetection() int {
	m.capsMu.Lock()
	defer m.capsMu.Unlock()
	return m.newDetectionLocked()
}

func (m *Manager) newDetectionLocked() int {
	m.capsGen++
	if m.capsCancel != nil {
		m.capsCancel()
	}
	m.wakeCapsLocked()
	return m.capsGen
}

// wakeCapsLocked wakes those waiting for a detection's result.
func (m *Manager) wakeCapsLocked() {
	select {
	case <-m.capsReady:
	default:
		close(m.capsReady)
	}
}

// setCaps stores detection gen's result, unless a newer detection has
// started, and wakes those waiting. The conversion limit follows the result
// first: a play woken before it did was let in, or refused, by the limit
// from before the detection.
func (m *Manager) setCaps(gen int, c Capabilities) bool {
	m.capsMu.Lock()
	if gen != m.capsGen {
		m.capsMu.Unlock()
		return false
	}
	m.caps = c
	m.capsMu.Unlock()
	m.followSpeed(c)
	m.capsMu.Lock()
	defer m.capsMu.Unlock()
	if gen == m.capsGen { // a newer detection has woken them itself
		m.wakeCapsLocked()
	}
	return true
}

// DetectInBackground detects encoders for the hwaccel preference without
// blocking, using the result kept in cacheFile (when it is not "") until
// the detection finishes. Call it before the server takes requests.
func (m *Manager) DetectInBackground(pref, cacheFile string) {
	m.DetectOnDeviceInBackground(pref, nil, cacheFile)
}

// DetectOnDeviceInBackground probes a selected adapter. Every generation owns
// its context; changing preference cancels obsolete probes and cannot publish
// their results. A browser disconnect does not abandon a committed preference.
func (m *Manager) DetectOnDeviceInBackground(pref string, device *int, cacheFile string) {
	m.detectInBackground(pref, device, cacheFile, detectCached)
}

// detectMode is what a detection leaves in place until it finishes.
type detectMode int

const (
	detectCached detectMode = iota // the cached result of the last one
	detectNew                      // nothing: the preference has changed
	detectAnew                     // everything, a GPU's rest included
)

func (m *Manager) detectInBackground(pref string, device *int, cacheFile string, mode detectMode) {
	m.capsMu.Lock()
	if m.ctx.Err() != nil {
		m.capsMu.Unlock()
		return
	}
	gen := m.newDetectionLocked()
	m.capsPref, m.capsDevice = pref, hwdevice.Index(device)
	last := m.caps
	if mode != detectAnew {
		m.recovery.gpu.Clear()
		m.caps = defaultCaps(m.ffmpeg)
		m.capsReady = make(chan struct{})
	}
	if cacheFile != "" {
		m.capsFile = cacheFile
	}
	file := m.capsFile
	ctx, cancel := context.WithCancel(m.ctx)
	m.capsCancel = cancel
	device = hwdevice.Index(device)
	scan := m.adapterScan
	if scan != nil {
		i := hwdevice.Inventory{Supported: true, Adapters: []hwdevice.Adapter{}, Diagnostics: []hwdevice.EnumerationDiagnostic{}}
		if m.adapters != nil {
			i = m.adapters.Clone()
		}
		i.Checking = true
		m.adapters = &i
	}
	m.detectWG.Add(1)
	m.capsMu.Unlock()
	go func() {
		defer m.detectWG.Done()
		defer cancel()
		key := capsKeyForDevice(ctx, m.ffmpeg, pref, device)
		var before Capabilities
		if mode == detectCached {
			if c, ok := loadCaps(file, key); ok && m.setCaps(gen, c) {
				before = c
				m.logCaps("transcoder (from last detection; detecting again)", c)
			}
		}
		if scan != nil {
			i := scan(ctx)
			if ctx.Err() != nil {
				m.setAdapters(gen, hwdevice.Inventory{Supported: true, Adapters: []hwdevice.Adapter{}, Diagnostics: []hwdevice.EnumerationDiagnostic{}})
				return
			}
			i.Checking = false
			m.setAdapters(gen, i)
		}
		c := DetectOnDevice(ctx, m.ffmpeg, pref, device, m.log)
		if ctx.Err() != nil {
			m.setCaps(gen, m.currentCaps())
			return
		}
		m.noteUnreachable(&c, before)
		c.keepProcessorSpeed(before, last)
		if !m.setCaps(gen, c) {
			return
		}
		if mode == detectAnew {
			m.recovery.gpu.Clear()
		}
		m.logCaps("transcoder", c)
		storeCaps(file, key, c)
		if measured, ok := m.measureSoftware(ctx, c); ok && m.setCaps(gen, measured) {
			m.log.Info("transcoder speed on the processor", "speed_1080p", max(measured.speed1080, measured.processor1080), "conversions", m.cpuLimit.Load())
			storeCaps(file, key, measured)
		}
	}()
}

// keepProcessorSpeed gives a detection's result the processor's speed from
// the one before it: the cached one, kept for the same ffmpeg and the same
// share of the processor, or for a GPU's machine also the last of this
// process. measureSoftware then doesn't run its test again. Its diagnostic
// comes with it, so admins still see it.
func (c *Capabilities) keepProcessorSpeed(cached, last Capabilities) {
	switch {
	case c.HWAccel != "software":
		c.processor1080 = cmp.Or(cached.processor1080, last.processor1080)
	case cached.HWAccel == "software" && cached.speed1080 > 0:
		c.speed1080 = cached.speed1080
		c.Diagnostics = append(slices.Clone(c.Diagnostics), speedDiagnostics(cached.Diagnostics)...)
	}
}

// measureSoftware runs the processor's test (measureSoftwareSpeed) after a
// detection, when the conversion limit follows the measured speed
// (transcode.max_sessions 0), and returns c with its result: what sets the
// limit where there is no hardware encoder, and how many plays the
// processor takes from a GPU that fails where there is one
// (processorLimit). A machine that converts for a server gives a failing
// GPU's plays back to it, so there only the first counts. The test waits until no conversion, remux, download or Live
// TV stream is running or starting, and starts again after one interrupts
// it; plays never wait for it, since detection has published c already. ok
// is false when it didn't run to the end. It doesn't run when c carries a
// speed kept for the same key: the test takes every core for up to 5 s,
// which a small machine would otherwise spend at every start.
func (m *Manager) measureSoftware(ctx context.Context, c Capabilities) (Capabilities, bool) {
	software := c.HWAccel == "software"
	if !m.autoLimit || !slices.Contains(c.Encoders, "libx264") || (software && c.speed1080 > 0) || (!software && (c.processor1080 > 0 || m.forServer)) {
		return c, false
	}
	gate := bgwork.Gate{Busy: func() bool { return m.Running() > 0 }}
	fps, diagnostics, err := measureSoftwareSpeed(ctx, gate, m.ffmpeg, m.log, probeRunner(m.ffmpeg, false))
	if err != nil {
		return c, false
	}
	if !software {
		// Its diagnostics are about an encoder the machine doesn't use.
		c.processor1080 = fps
		return c, fps > 0
	}
	c.Diagnostics = append(slices.Clone(c.Diagnostics), diagnostics...)
	if fps > 0 {
		c.speed1080 = fps
	}
	return c, true
}

// speedDiagnostics are the processor's test's diagnostics among d.
func speedDiagnostics(d []HardwareDiagnostic) []HardwareDiagnostic {
	var out []HardwareDiagnostic
	for _, x := range d {
		if x.Stage == "1080p-pipeline" && x.Encoder == "libx264" {
			out = append(out, x)
		}
	}
	return out
}

// SetHardwarePreferenceInBackground is used after the preference is committed.
func (m *Manager) SetHardwarePreferenceInBackground(pref string, device *int) {
	m.detectInBackground(pref, device, "", detectNew)
}

// detectAgain looks again at what the server converts with, with the
// preference it last did: a GPU that keeps failing may have gone. Nobody
// waits for it: the GPU rests, and plays convert on the processor, until it
// is done.
func (m *Manager) detectAgain() {
	m.capsMu.Lock()
	pref, device := m.capsPref, m.capsDevice
	m.capsMu.Unlock()
	m.detectInBackground(pref, device, "", detectAnew)
}

// SetPreference preserves the existing default-adapter entry point.
func (m *Manager) SetPreference(ctx context.Context, pref string) Capabilities {
	return m.SetHardwarePreference(ctx, pref, nil)
}

func (m *Manager) SetHardwarePreference(ctx context.Context, pref string, device *int) Capabilities {
	m.SetHardwarePreferenceInBackground(pref, device)
	return m.CapabilitiesContext(ctx)
}

// SetWindowsService says the server runs as a Windows service, in session
// 0 under an account of its own, where a graphics driver may not let it
// reach the encoder it used before.
func (m *Manager) SetWindowsService(on bool) {
	m.capsMu.Lock()
	m.windowsService = on
	m.capsMu.Unlock()
}

// noteUnreachable marks a detection of a Windows service that found no
// hardware encoder where the last detection, from before the server ran as
// a service, had one. It is a warning, not a failure: converting falls back
// to the processor, and playing files as they are isn't affected.
func (m *Manager) noteUnreachable(c *Capabilities, before Capabilities) {
	m.capsMu.Lock()
	service := m.windowsService
	m.capsMu.Unlock()
	if !service || c.HWAccel != "software" {
		return
	}
	switch {
	case before.HWAccel != "" && before.HWAccel != "software":
		c.HardwareUnreachable = before.Encoder
	case before.HardwareUnreachable != "":
		c.HardwareUnreachable = before.HardwareUnreachable
	default:
		return
	}
	m.log.Warn("hardware encoder not reachable from the Windows service; converting uses the processor", "encoder", c.HardwareUnreachable)
}

func (m *Manager) logCaps(msg string, c Capabilities) {
	device := -1
	if c.Device != nil {
		device = *c.Device
	}
	m.log.Info(msg, "encoder", c.Encoder, "hevc", c.HEVCEncoder, "hwaccel", c.HWAccel, "gpu_filters", c.GPUFilters,
		"device", device, "max_height", c.MaxHeight, "speed_4k", c.Speed4K, "speed_1080p", c.speed1080, "tonemap", c.ToneMap, "dovi_tonemap", c.DoviToneMap, "libass", c.LibASS)
}

// capsKey says which ffmpeg, preference and share of the processor
// (processorShare) a kept detection is for. A detection kept from before
// the processor's share was part of the key has neither, so it doesn't
// match and the speed is measured once more.
type capsKey struct {
	Revision int    `json:"revision"`
	Device   int    `json:"device"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	ModTime  int64  `json:"modTime"`
	Version  string `json:"version"`
	Pref     string `json:"pref"`
	CPUs     int    `json:"cpus,omitempty"`
	CPUQuota int    `json:"cpuQuota,omitempty"`
}

// Revision 2 invalidates detections made by the old encoder-only 4K test;
// revision 3 those that timed ffmpeg's start-up with the 4K frames;
// revision 4 those made before VAAPI had a GPU pipeline to prove;
// revision 5 those made before the sound filters were listed;
// revision 6 those made before 10-bit frames were checked on the GPU and
// a hardware encoder without a 4K result was timed at 1080p.
const hardwareProbeRevision = 6

func capsKeyForDevice(ctx context.Context, ffmpeg, pref string, device *int) capsKey {
	path, err := exec.LookPath(ffmpeg)
	if err != nil {
		return capsKey{}
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	st, err := os.Stat(path)
	if err != nil {
		return capsKey{}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := ffexec.Command(ctx, path, ffexec.FFmpegArgs("-version")...).Output()
	if err != nil {
		return capsKey{}
	}
	version, _, _ := strings.Cut(string(out), "\n")
	index := -1
	if device != nil {
		index = *device
	}
	cpus, quota := processorShare()
	return capsKey{Revision: hardwareProbeRevision, Device: index, Path: path, Size: st.Size(), ModTime: st.ModTime().UnixNano(), Version: strings.TrimSpace(version), Pref: pref,
		CPUs: cpus, CPUQuota: quota}
}

// capsFile is a kept detection: the key it was made for, and the
// capabilities in their full form.
type capsFile struct {
	Key capsKey `json:"key"`
	capsForm
}

// capsForm is Capabilities with the unexported fields beside them, for
// the detection kept on disk and the capabilities a machine sends.
type capsForm struct {
	Caps        Capabilities         `json:"caps"`
	ZScale      bool                 `json:"zscale"`
	GPUToneMap  bool                 `json:"gpuToneMap"`
	DoviStrip   bool                 `json:"doviStrip"`
	TenBitOnCPU bool                 `json:"tenBitOnCPU,omitempty"`
	Audio       AudioFilters         `json:"audioFilters"`
	Speed1080   float64              `json:"speed1080,omitempty"`
	Processor   float64              `json:"processor1080,omitempty"`
	Diagnostics []HardwareDiagnostic `json:"diagnostics,omitempty"`
}

func formOf(c Capabilities) capsForm {
	return capsForm{Caps: c, ZScale: c.zscale, GPUToneMap: c.gpuToneMap, DoviStrip: c.doviStrip, TenBitOnCPU: c.tenBitOnCPU, Audio: c.audio, Speed1080: c.speed1080, Processor: c.processor1080, Diagnostics: c.Diagnostics}
}

func (f capsForm) capabilities() Capabilities {
	c := f.Caps
	c.zscale, c.gpuToneMap, c.doviStrip, c.tenBitOnCPU, c.audio, c.speed1080, c.processor1080 = f.ZScale, f.GPUToneMap, f.DoviStrip, f.TenBitOnCPU, f.Audio, f.Speed1080, f.Processor
	c.Diagnostics = f.Diagnostics
	if c.Encoders == nil {
		c.Encoders = []string{}
	}
	return c
}

func loadCaps(file string, key capsKey) (Capabilities, bool) {
	if file == "" || key == (capsKey{}) {
		return Capabilities{}, false
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return Capabilities{}, false
	}
	var f capsFile
	if json.Unmarshal(b, &f) != nil || f.Key != key || f.Caps.Encoder == "" {
		return Capabilities{}, false
	}
	return f.capabilities(), true
}

func storeCaps(file string, key capsKey, c Capabilities) {
	if file == "" || key == (capsKey{}) {
		return
	}
	b, err := json.Marshal(capsFile{Key: key, capsForm: formOf(c)})
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*.tmp")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	if cerr := tmp.Close(); werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		return
	}
	if os.Rename(tmp.Name(), file) != nil {
		_ = os.Remove(tmp.Name())
	}
}
