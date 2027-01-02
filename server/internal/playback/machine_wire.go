package playback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// What a machine other than this server is sent to run a play's runs:
// the run (MarshalJob), from which it builds ffmpeg's arguments with its
// own capabilities and paths, never an argument list; and what it sends
// back: its capabilities (MarshalCapabilities), which the play is decided
// with, and the run's files (RunSender).

// jobForm is a Job as it is sent: everything its arguments are built from
// (ffmpegArgs, encoderOf), and no path on this server.
type jobForm struct {
	Session        string    `json:"session"`
	Run            int       `json:"run"`
	Mode           Mode      `json:"mode"`
	StartMs        int64     `json:"startMs"`
	MaxBitrate     int64     `json:"maxBitrate,omitempty"`
	Video          videoForm `json:"video"`
	Audio          audioForm `json:"audio"`
	BurnIn         int       `json:"burnIn"`
	BurnInImage    bool      `json:"burnInImage,omitempty"`
	BurnInSub      int       `json:"burnInSub,omitempty"`
	BurnInTimingMs int64     `json:"burnInTimingMs,omitempty"`
	FrameRate      float64   `json:"frameRate,omitempty"`
	PreRollMs      int64     `json:"preRollMs,omitempty"`
	FileStartUs    *int64    `json:"fileStartUs,omitempty"`
	// Source and Sidecar are the extensions of the library file and of the
	// subtitle file burned in ("" without one).
	Source      string `json:"source"`
	Sidecar     string `json:"sidecar,omitempty"`
	LowPriority bool   `json:"lowPriority,omitempty"`
	Awaited     bool   `json:"awaited,omitempty"`
}

// videoForm is a VideoPlan with what the API leaves out of it.
type videoForm struct {
	VideoPlan
	KeepDV      bool `json:"keepDV,omitempty"`
	StripDV     bool `json:"stripDV,omitempty"`
	Deinterlace bool `json:"deinterlace,omitempty"`
	Turned      bool `json:"turned,omitempty"`
}

// audioForm is an AudioPlan with what the API leaves out of it.
type audioForm struct {
	AudioPlan
	None           bool         `json:"none,omitempty"`
	Bitrate        int64        `json:"bitrate,omitempty"`
	SourceLayout   string       `json:"sourceLayout,omitempty"`
	SourceChannels int          `json:"sourceChannels,omitempty"`
	Filters        AudioFilters `json:"filters,omitzero"`
	SourceRate     int          `json:"sourceRate,omitempty"`
}

// MarshalJob is job as another machine is sent it: only a run that may run
// elsewhere (a VOD play converting its video) can be.
func MarshalJob(job Job) ([]byte, error) {
	sp := job.spec
	if !placeable(sp) || sp.soundOnly || sp.initOnly || sp.run <= 0 {
		return nil, errNotPlaceable
	}
	return json.Marshal(jobForm{
		Session: job.Session, Run: sp.run, Mode: sp.Mode, StartMs: sp.StartMs, MaxBitrate: sp.MaxBitrate,
		Video: videoForm{VideoPlan: sp.Video, KeepDV: sp.Video.KeepDV, StripDV: sp.Video.StripDV, Deinterlace: sp.Video.Deinterlace, Turned: sp.Video.Turned},
		Audio: audioForm{AudioPlan: sp.Audio, None: sp.Audio.None, Bitrate: sp.Audio.Bitrate, SourceLayout: sp.Audio.sourceLayout, SourceChannels: sp.Audio.sourceChannels,
			Filters: sp.Audio.filters, SourceRate: sp.Audio.sourceRate},
		BurnIn: sp.BurnIn, BurnInImage: sp.BurnInImage, BurnInSub: sp.BurnInSub, BurnInTimingMs: sp.BurnInTimingMs,
		FrameRate: sp.VOD.FrameRate, PreRollMs: sp.preRollMs, FileStartUs: sp.VOD.StartUs, Source: filepath.Ext(sp.Path), Sidecar: filepath.Ext(sp.BurnInFile),
		LowPriority: job.LowPriority, Awaited: job.Awaited,
	})
}

// UnmarshalJob reads a job MarshalJob wrote, on the machine that runs it.
// It names no file: the machine opens its own (Args), and Inputs says what
// they are. A job from a server of another version is refused rather than
// run with what this one doesn't know.
func UnmarshalJob(b []byte) (Job, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var f jobForm
	if err := d.Decode(&f); err != nil {
		return Job{}, fmt.Errorf("read the job: %w", err)
	}
	if !safeExt(f.Source) || !safeExt(f.Sidecar) {
		return Job{}, errors.New("read the job: an input's extension is not one")
	}
	v, a := f.Video.VideoPlan, f.Audio.AudioPlan
	v.KeepDV, v.StripDV, v.Deinterlace, v.Turned = f.Video.KeepDV, f.Video.StripDV, f.Video.Deinterlace, f.Video.Turned
	a.None = f.Audio.None
	a.Bitrate, a.sourceLayout, a.sourceChannels, a.filters, a.sourceRate = f.Audio.Bitrate, f.Audio.SourceLayout, f.Audio.SourceChannels, f.Audio.Filters, f.Audio.SourceRate
	sp := Spec{Mode: f.Mode, StartMs: f.StartMs, MaxBitrate: f.MaxBitrate, Video: v, Audio: a,
		BurnIn: f.BurnIn, BurnInImage: f.BurnInImage, BurnInSub: f.BurnInSub, BurnInTimingMs: f.BurnInTimingMs,
		VOD: &VODOptions{FrameRate: f.FrameRate, StartUs: f.FileStartUs}, Path: "source" + f.Source, run: f.Run, preRollMs: f.PreRollMs}
	if f.Sidecar != "" {
		sp.BurnInFile = "sidecar" + f.Sidecar
	}
	if !placeable(sp) || f.Run <= 0 {
		return Job{}, errNotPlaceable
	}
	return Job{Session: f.Session, LowPriority: f.LowPriority, Awaited: f.Awaited, spec: sp}, nil
}

// safeExt reports whether ext is a file extension a machine may name its
// copy of an input with: "" or a dot and letters and digits.
func safeExt(ext string) bool {
	if ext == "" {
		return true
	}
	if len(ext) > 16 || ext[0] != '.' {
		return false
	}
	for _, r := range ext[1:] {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return len(ext) > 1
}

// Inputs are the extensions of what the run reads: the library file's,
// and the burned-in subtitle file's ("" without one). A machine that reads
// them through the server names its copies with them, so ffmpeg knows
// their kind as it does here.
func (j Job) Inputs() (source, sidecar string) {
	return filepath.Ext(j.spec.Path), filepath.Ext(j.spec.BurnInFile)
}

// EmbeddedText reports whether the run burns in a text track from inside
// its library file, and which (an ffprobe stream index of the file, whose
// ID is fileID on this server): another machine burns it in from a copy
// of the track alone (Subtitles.BurnIn, Files.TextSubtitlesAlone) rather
// than reading the whole file twice.
func (j Job) EmbeddedText() (fileID int64, stream int, ok bool) {
	sp := j.spec
	if sp.BurnIn < 0 || sp.BurnInImage || sp.BurnInFile != "" {
		return 0, 0, false
	}
	return sp.FileID, sp.BurnIn, true
}

// MarshalCapabilities is c whole, for a machine to send the server it
// converts for: Decide and ffmpeg's arguments read more of it than the
// API shows.
func MarshalCapabilities(c Capabilities) ([]byte, error) { return json.Marshal(formOf(c)) }

// UnmarshalCapabilities reads what MarshalCapabilities wrote.
func UnmarshalCapabilities(b []byte) (Capabilities, error) {
	var f capsForm
	if err := json.Unmarshal(b, &f); err != nil {
		return Capabilities{}, fmt.Errorf("read the capabilities: %w", err)
	}
	if f.Caps.Encoder == "" {
		return Capabilities{}, errors.New("read the capabilities: no encoder")
	}
	return f.capabilities(), nil
}

// ConversionLimit is how many video conversions a machine with c runs at
// once when nobody set a number: what its measured speed gives, else
// defaultConversions (measuredConversions).
func ConversionLimit(c Capabilities) int {
	if n, ok := measuredConversions(c); ok {
		return n
	}
	return defaultConversions
}

// DetectMachine detects what this machine's ffmpeg converts with, as the
// server detects its own (DetectOnDeviceInBackground), and measures the
// processor when it converts there, for a machine that converts for a
// server. The detection is kept in cacheFile ("" keeps none): the
// processor's speed kept there stands on the next start.
func DetectMachine(ctx context.Context, ffmpeg, pref string, device *int, cacheFile string, log *slog.Logger) Capabilities {
	m := NewManager(ffmpeg, "", defaultCaps(ffmpeg), 0, 0, log)
	defer m.cancel()
	m.forServer = true
	stop := context.AfterFunc(ctx, m.cancel)
	defer stop()
	m.DetectOnDeviceInBackground(pref, device, cacheFile)
	m.detectWG.Wait()
	return m.currentCaps()
}

// A RunSender sends what a run's ffmpeg finished in a folder of its own,
// on a machine other than this server, into the session's folder, as
// Machine.Run asks: the init segment before the playlist first appears,
// each piece before the playlist that lists it, and the playlist whole, as
// ffmpeg last wrote it. Call Send as ffmpeg works and, once it has exited
// by itself, Finish. Pieces are deleted from Dir once sent.
type RunSender struct {
	// Dir is the run's own folder, and Name its files' prefix (Job.Name).
	Dir, Name string
	// Put sends size bytes from body into the session's folder as name,
	// whole: it appears there only once all of it has arrived.
	Put func(name string, body io.Reader, size int64) error

	sent     []byte // the playlist as last sent
	pieces   int    // how many pieces were sent
	initSent bool
}

// Send sends what ffmpeg's playlist lists that was not sent yet.
func (s *RunSender) Send() error {
	f, err := openPlaylist(filepath.Join(s.Dir, s.Name+".m3u8"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	pl, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil || bytes.Equal(pl, s.sent) {
		return err
	}
	if !s.initSent {
		if err := s.putFile(s.Name + "-init.mp4"); err != nil {
			return err
		}
		s.initSent = true
	}
	var listed []string
	for line := range strings.Lines(string(pl)) {
		if l := strings.TrimSpace(line); l != "" && !strings.HasPrefix(l, "#") {
			listed = append(listed, l)
		}
	}
	for _, name := range listed[min(s.pieces, len(listed)):] {
		if err := s.putFile(name); err != nil {
			return err
		}
		_ = os.Remove(filepath.Join(s.Dir, name))
		s.pieces++
	}
	if err := s.Put(s.Name+".m3u8", bytes.NewReader(pl), int64(len(pl))); err != nil {
		return err
	}
	s.sent = pl
	return nil
}

// Finish sends the rest after ffmpeg exited by itself: its last playlist,
// published as the server publishes its own ffmpeg's (finishPlaylist).
func (s *RunSender) Finish() error {
	if err := finishPlaylist(filepath.Join(s.Dir, s.Name+".m3u8")); err != nil {
		return err
	}
	return s.Send()
}

func (s *RunSender) putFile(name string) error {
	f, err := os.Open(filepath.Join(s.Dir, name))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	return s.Put(name, f, info.Size())
}
