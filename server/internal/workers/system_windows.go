package workers

import (
	"context"

	"golang.org/x/sys/windows/registry"

	"watchmymedia/server/internal/hwdevice"
	"watchmymedia/server/internal/playback"
)

// machineModel is the PC's model as its firmware gives it.
func machineModel(context.Context) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer func() { _ = k.Close() }()
	name, _, _ := k.GetStringValue("SystemProductName")
	return name
}

// The PCI vendors of the graphics cards each kind of hardware converts on.
var gpuVendors = map[string]uint32{"nvenc": 0x10de, "qsv": 0x8086, "amf": 0x1002}

// gpuName is the name Windows gives the graphics card caps convert on: the
// one at caps' index, else the first of its maker's.
func gpuName(ctx context.Context, caps playback.Capabilities, scan hwdevice.Scanner) string {
	vendor, ok := gpuVendors[caps.HWAccel]
	if !ok || scan == nil {
		return ""
	}
	namespace := "directx"
	if caps.HWAccel == "nvenc" {
		namespace = "cuda"
	}
	var first string
	for _, a := range scan(ctx).Adapters {
		if a.Namespace != namespace || (a.VendorID != 0 && a.VendorID != vendor) {
			continue
		}
		if caps.Device != nil && a.Index == *caps.Device {
			return a.Name
		}
		if first == "" {
			first = a.Name
		}
	}
	return first
}
