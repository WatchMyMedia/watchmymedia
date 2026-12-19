package workers

import (
	"context"
	"encoding/json"
	"os/exec"
	"time"

	"golang.org/x/sys/unix"

	"watchmymedia/server/internal/hwdevice"
	"watchmymedia/server/internal/playback"
)

// machineModel is the Mac's name, such as Mac mini, else its model
// identifier.
func machineModel(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/system_profiler", "-json", "SPHardwareDataType").Output()
	if err == nil {
		var report struct {
			Hardware []struct {
				Name string `json:"machine_name"`
			} `json:"SPHardwareDataType"`
		}
		if json.Unmarshal(out, &report) == nil && len(report.Hardware) > 0 && report.Hardware[0].Name != "" {
			return report.Hardware[0].Name
		}
	}
	model, _ := unix.Sysctl("hw.model")
	return model
}

// gpuName is the chip the Mac converts on, such as Apple M4.
func gpuName(context.Context, playback.Capabilities, hwdevice.Scanner) string {
	name, _ := unix.Sysctl("machdep.cpu.brand_string")
	return name
}
