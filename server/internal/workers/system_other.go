//go:build !darwin && !linux && !windows

package workers

import (
	"context"

	"watchmymedia/server/internal/hwdevice"
	"watchmymedia/server/internal/playback"
)

func machineModel(context.Context) string { return "" }

func gpuName(context.Context, playback.Capabilities, hwdevice.Scanner) string { return "" }
