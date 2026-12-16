// Package hwdevice validates an explicit hardware adapter preference shared by
// config, settings and playback. Indices belong to an encoder backend, not to
// a universal list of GPUs: CUDA for NVENC, DirectX for Windows QSV and AMF.
// VideoToolbox and Rockchip's MPP have one device each and take no index.
package hwdevice

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
)

// Backends are the hardware preferences the server takes, in
// transcode.hwaccel, the settings API and probe-transcoder: auto and
// software, then each hardware encoder's family. Rockchip's MPP (rkmpp) is
// in jellyfin-ffmpeg's arm64 builds, on boards such as the RK3588.
var Backends = []string{"auto", "software", "videotoolbox", "nvenc", "qsv", "vaapi", "amf", "rkmpp"}

// Known reports whether accel is one of Backends.
func Known(accel string) bool { return slices.Contains(Backends, accel) }

// BackendList is Backends for a message: "auto, software, … amf or rkmpp".
func BackendList() string {
	return strings.Join(Backends[:len(Backends)-1], ", ") + " or " + Backends[len(Backends)-1]
}

// Index copies an explicit index. Nil and -1 select the backend's default.
func Index(device *int) *int {
	if device == nil || *device == -1 {
		return nil
	}
	n := *device
	return &n
}

func Validate(accel string, device *int) error { return validate(accel, device, runtime.GOOS) }

// ValidateOn is Validate for a platform (a GOOS value), for probes that
// stand in for another machine.
func ValidateOn(accel string, device *int, platform string) error {
	return validate(accel, device, platform)
}

func validate(accel string, device *int, platform string) error {
	if accel != "" && !Known(accel) {
		return fmt.Errorf("unknown hardware backend %q", accel)
	}
	if device == nil || *device == -1 {
		return nil
	}
	if *device < 0 || *device > 2147483647 {
		return fmt.Errorf("hardware device must be -1 (default) or a nonnegative adapter index")
	}
	switch accel {
	case "nvenc":
		return nil
	case "amf":
		if platform == "windows" {
			return nil
		}
		return fmt.Errorf("explicit %s adapter indices are supported on Windows only", accel)
	case "qsv":
		// A DirectX adapter index on Windows, a render node number on Linux.
		if platform == "windows" || platform == "linux" {
			return nil
		}
		return fmt.Errorf("explicit %s adapter indices are supported on Windows and Linux only", accel)
	case "vaapi":
		// The render node number: N is /dev/dri/renderD128+N.
		if platform == "linux" {
			return nil
		}
		return fmt.Errorf("explicit %s render nodes are supported on Linux only", accel)
	default:
		return fmt.Errorf("an explicit adapter requires nvenc, qsv, vaapi or amf; choose a hardware backend before its device")
	}
}
