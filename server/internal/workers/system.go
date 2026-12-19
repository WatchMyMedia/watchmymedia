package workers

import (
	"context"
	"runtime"
	"strings"

	"watchmymedia/server/internal/hwdevice"
	"watchmymedia/server/internal/playback"
)

// ThisSystem is what this machine runs on, as the server's admin sees it
// when the machine asks to join: its system, architecture and model.
func ThisSystem(ctx context.Context) System {
	return System{OS: runtime.GOOS, Arch: runtime.GOARCH, Model: modelName(machineModel(ctx))}
}

// GPUName names what caps convert on as the system names it, else by the
// kind of hardware; "" for the processor. scan lists the graphics cards on
// Windows, and is nil elsewhere.
func GPUName(ctx context.Context, caps playback.Capabilities, scan hwdevice.Scanner) string {
	if software(caps) {
		return ""
	}
	if name := modelName(gpuName(ctx, caps, scan)); name != "" {
		return name
	}
	return gpuOf(caps)
}

// modelName is a name the system gave, cut to what a request keeps, or ""
// for a placeholder firmware leaves.
func modelName(s string) string {
	s = strings.TrimSpace(strings.Trim(s, "\x00"))
	switch strings.ToLower(s) {
	case "", "to be filled by o.e.m.", "system product name", "default string", "not applicable", "none":
		return ""
	}
	return System{Model: s}.clean().Model
}
