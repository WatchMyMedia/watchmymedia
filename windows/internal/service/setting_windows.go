package service

import (
	"context"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Setting is a switch kept as a number in the registry: on unless it says
// 0. Keep awake is one, twice: the worker service's, for the PC, which its
// users may read and an administrator changes (-service worker-keep-awake),
// and a signed-in worker's, that person's own.
type Setting struct {
	root       registry.Key
	path, name string
}

var (
	ServiceKeepAwake = Setting{registry.LOCAL_MACHINE, machineKey, "WorkerKeepAwake"}
	AppKeepAwake     = Setting{registry.CURRENT_USER, `Software\WatchMyMedia`, "KeepAwake"}
)

// machineKey holds what WatchMyMedia keeps for the whole PC: the service's
// Keep awake, the trays to reopen after an update, and below it the update
// task's record (UpdateKey).
const machineKey = `SOFTWARE\WatchMyMedia`

// WatchMachine calls changed whenever any of it changes, until ctx ends.
func WatchMachine(ctx context.Context, changed func()) error {
	return Setting{root: registry.LOCAL_MACHINE, path: machineKey}.Watch(ctx, changed)
}

func (s Setting) On() bool {
	k, err := registry.OpenKey(s.root, s.path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(s.name)
	return err != nil || v != 0
}

func (s Setting) Set(on bool) error {
	k, _, err := registry.CreateKey(s.root, s.path, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	v := uint32(0)
	if on {
		v = 1
	}
	return k.SetDWordValue(s.name, v)
}

// Watch calls changed whenever a value in the setting's key, or a key
// below it, changes, as Windows tells it (RegNotifyChangeKeyValue), until
// ctx ends: what the PC's WatchMyMedia keeps is read again as it changes,
// not on a timer. It returns at once if the key can't be opened.
func (s Setting) Watch(ctx context.Context, changed func()) error {
	k, err := registry.OpenKey(s.root, s.path, registry.NOTIFY|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	ev, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)
	stop := context.AfterFunc(ctx, func() { _ = windows.SetEvent(ev) })
	defer stop()
	const what = windows.REG_NOTIFY_CHANGE_LAST_SET | windows.REG_NOTIFY_CHANGE_NAME | windows.REG_NOTIFY_THREAD_AGNOSTIC
	for {
		if err := windows.RegNotifyChangeKeyValue(windows.Handle(k), true, what, ev, true); err != nil {
			return err
		}
		if _, err := windows.WaitForSingleObject(ev, windows.INFINITE); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		changed()
	}
}
