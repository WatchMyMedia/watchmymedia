package workers

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"watchmymedia/server/internal/hwdevice"
	"watchmymedia/server/internal/playback"
)

// machineModel is the board's model (a Raspberry Pi's, a Rockchip
// board's), else the one the firmware gives.
func machineModel(context.Context) string {
	for _, file := range []string{"/proc/device-tree/model", "/sys/devices/virtual/dmi/id/product_name"} {
		if b, err := os.ReadFile(file); err == nil && modelName(string(b)) != "" {
			return string(b)
		}
	}
	return ""
}

// gpuName is an NVIDIA card's name, as its driver gives it; the others
// are named by their kind.
func gpuName(_ context.Context, caps playback.Capabilities, _ hwdevice.Scanner) string {
	if caps.HWAccel != "nvenc" {
		return ""
	}
	files, _ := filepath.Glob("/proc/driver/nvidia/gpus/*/information")
	for _, file := range files {
		b, err := os.ReadFile(file) //nolint:gosec // G304: the driver's own file
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(b)) {
			if name, ok := strings.CutPrefix(line, "Model:"); ok {
				return strings.TrimSpace(name)
			}
		}
	}
	return ""
}
