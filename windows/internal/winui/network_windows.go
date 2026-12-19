package winui

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Whether Windows treats the PC's network as public, which hides the
// devices on it from each other: then setup can't find the server, and
// says how to make the network private. Windows' Network List Manager
// knows, through COM.

var (
	ole32            = windows.NewLazySystemDLL("ole32.dll")
	coCreateInstance = ole32.NewProc("CoCreateInstance")
	networkList      = windows.GUID{Data1: 0xDCB00C01, Data2: 0x570F, Data3: 0x4A9B, Data4: [8]byte{0x8D, 0x69, 0x19, 0x9F, 0xDB, 0xA5, 0x72, 0x3B}}
	iNetworkList     = windows.GUID{Data1: 0xDCB00000, Data2: 0x570F, Data3: 0x4A9B, Data4: [8]byte{0x8D, 0x69, 0x19, 0x9F, 0xDB, 0xA5, 0x72, 0x3B}}
)

// method calls a COM object's method by its place in the object's table.
func method(obj unsafe.Pointer, index int, args ...uintptr) uintptr {
	table := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(table, index*int(unsafe.Sizeof(uintptr(0)))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

// comRelease is IUnknown::Release.
func comRelease(obj unsafe.Pointer) { method(obj, 2) }

// publicNetwork: every network the PC is connected to is public. It
// reports false when Windows can't say.
func publicNetwork() bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil {
		return false
	}
	defer windows.CoUninitialize()
	var manager unsafe.Pointer
	if r, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&networkList)), 0, 1 /* CLSCTX_INPROC_SERVER */, uintptr(unsafe.Pointer(&iNetworkList)), uintptr(unsafe.Pointer(&manager))); r != 0 || manager == nil {
		return false
	}
	defer comRelease(manager)
	var list unsafe.Pointer
	// INetworkListManager::GetNetworks(NLM_ENUM_NETWORK_CONNECTED)
	if method(manager, 7, 1, uintptr(unsafe.Pointer(&list))) != 0 || list == nil {
		return false
	}
	defer comRelease(list)
	public, found := true, false
	for {
		var network unsafe.Pointer
		var fetched uint32
		// IEnumNetworks::Next
		if method(list, 8, 1, uintptr(unsafe.Pointer(&network)), uintptr(unsafe.Pointer(&fetched))) != 0 || fetched == 0 {
			break
		}
		var category int32 = -1
		method(network, 18, uintptr(unsafe.Pointer(&category))) // INetwork::GetCategory
		comRelease(network)
		found = true
		if category != 0 { // NLM_NETWORK_CATEGORY_PUBLIC
			public = false
		}
	}
	return found && public
}
