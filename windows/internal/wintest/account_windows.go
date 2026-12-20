package wintest

import (
	"crypto/rand"
	"fmt"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// AddAccount makes a throwaway local account with a full name, deleted when
// the test ends (NetUserAdd, NetUserSetInfo, NetUserDel), and gives its
// name and SID. It takes an elevated administrator, as CI's runner is.
func AddAccount(t testing.TB, full string) (string, *windows.SID) {
	t.Helper()
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("wmm%x", b)
	password := fmt.Sprintf("Wm1!%x%x", b, b)
	netapi := windows.NewLazySystemDLL("netapi32.dll")
	add, set, del := netapi.NewProc("NetUserAdd"), netapi.NewProc("NetUserSetInfo"), netapi.NewProc("NetUserDel")
	n, _ := windows.UTF16PtrFromString(name)
	pw, _ := windows.UTF16PtrFromString(password)
	f, _ := windows.UTF16PtrFromString(full)
	// USER_INFO_1, and USER_INFO_1011 for the full name.
	info := struct {
		name, password    *uint16
		passwordAge, priv uint32
		homeDir, comment  *uint16
		flags             uint32
		scriptPath        *uint16
	}{name: n, password: pw, priv: 1, flags: 0x1 | 0x10000} // USER_PRIV_USER; UF_SCRIPT, UF_DONT_EXPIRE_PASSWD
	var bad uint32
	if r, _, _ := add.Call(0, 1, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&bad))); r != 0 {
		t.Fatalf("NetUserAdd: %d (field %d)", r, bad)
	}
	t.Cleanup(func() {
		if r, _, _ := del.Call(0, uintptr(unsafe.Pointer(n))); r != 0 {
			t.Errorf("NetUserDel %s: %d", name, r)
		}
	})
	if r, _, _ := set.Call(0, uintptr(unsafe.Pointer(n)), 1011, uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&bad))); r != 0 {
		t.Fatalf("NetUserSetInfo: %d", r)
	}
	sid, _, _, err := windows.LookupSID("", name)
	if err != nil {
		t.Fatal(err)
	}
	return name, sid
}

// AddProfile gives the account name, sid a profile, as its first sign-in
// would, without signing it in: its registry is in the profile's
// NTUSER.DAT, not loaded. The profile is deleted when the test ends, before
// the account (CreateProfile, DeleteProfile).
func AddProfile(t testing.TB, name string, sid *windows.SID) {
	t.Helper()
	userenv := windows.NewLazySystemDLL("userenv.dll")
	create, remove := userenv.NewProc("CreateProfile"), userenv.NewProc("DeleteProfileW")
	s, _ := windows.UTF16PtrFromString(sid.String())
	n, _ := windows.UTF16PtrFromString(name)
	var path [windows.MAX_PATH]uint16
	if r, _, _ := create.Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&path[0])), uintptr(len(path))); r != 0 {
		t.Fatalf("CreateProfile %s: %#x", name, r)
	}
	t.Cleanup(func() {
		if r, _, err := remove.Call(uintptr(unsafe.Pointer(s)), 0, 0); r == 0 {
			t.Errorf("DeleteProfile %s: %v", name, err)
		}
	})
}
