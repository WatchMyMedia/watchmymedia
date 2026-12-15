package playback

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestServiceNotesAnUnreachableEncoder(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	m := &Manager{log: slog.New(slog.NewTextHandler(&log, nil))}
	nvenc := Capabilities{Encoder: "h264_nvenc", HWAccel: "nvenc"}
	software := Capabilities{Encoder: "libx264", HWAccel: "software"}

	c := software
	m.noteUnreachable(&c, nvenc)
	if c.HardwareUnreachable != "" {
		t.Fatalf("a server that isn't a service noted %q", c.HardwareUnreachable)
	}

	m.SetWindowsService(true)
	m.noteUnreachable(&c, nvenc)
	if c.HardwareUnreachable != "h264_nvenc" || !strings.Contains(log.String(), "level=WARN") {
		t.Fatalf("noted %q, log %s", c.HardwareUnreachable, log.String())
	}
	// The next start reads that detection back, and keeps saying so.
	next := software
	m.noteUnreachable(&next, c)
	if next.HardwareUnreachable != "h264_nvenc" {
		t.Fatalf("kept %q", next.HardwareUnreachable)
	}
	// An encoder that works again clears it.
	again := nvenc
	m.noteUnreachable(&again, c)
	if again.HardwareUnreachable != "" {
		t.Fatalf("kept %q with the encoder working", again.HardwareUnreachable)
	}
}
