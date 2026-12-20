// Package power keeps the PC from sleeping while WatchMyMedia works: a
// Windows power request, which lets the display turn off. The tray holds
// one while its server streams or its worker converts, and the worker's
// service holds one while it converts.
package power

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32     = windows.NewLazySystemDLL("kernel32.dll")
	powerCreate  = kernel32.NewProc("PowerCreateRequest")
	powerSet     = kernel32.NewProc("PowerSetRequest")
	powerClear   = kernel32.NewProc("PowerClearRequest")
	systemStatus = kernel32.NewProc("GetSystemPowerStatus")
)

const systemRequired = 1 // PowerRequestSystemRequired

// Request is one power request; the zero value holds nothing. Use it from
// one goroutine, or the tray's message loop.
type Request struct{ h windows.Handle }

// Hold keeps the PC awake, saying why in powercfg /requests, until Release.
func (r *Request) Hold(reason string) {
	if r.h != 0 {
		return
	}
	text, err := windows.UTF16PtrFromString(reason)
	if err != nil {
		return
	}
	// REASON_CONTEXT with POWER_REQUEST_CONTEXT_SIMPLE_STRING.
	ctx := struct {
		Version, Flags uint32
		Text           *uint16
		Reserved       [2]uintptr
	}{Flags: 1, Text: text}
	h, _, _ := powerCreate.Call(uintptr(unsafe.Pointer(&ctx)))
	if h == 0 || h == ^uintptr(0) {
		return
	}
	if r1, _, _ := powerSet.Call(h, systemRequired); r1 == 0 {
		_ = windows.CloseHandle(windows.Handle(h))
		return
	}
	r.h = windows.Handle(h)
}

// Release lets the PC sleep again.
func (r *Request) Release() {
	if r.h == 0 {
		return
	}
	powerClear.Call(uintptr(r.h), systemRequired)
	_ = windows.CloseHandle(r.h)
	r.h = 0
}

// Set holds or releases.
func (r *Request) Set(on bool, reason string) {
	if on {
		r.Hold(reason)
	} else {
		r.Release()
	}
}

// OnPower: the PC runs on mains power, or Windows can't say (a desktop).
func OnPower() bool {
	var s struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	if r, _, _ := systemStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return true
	}
	return s.ACLineStatus != 0 // 1 on power, 255 unknown
}
