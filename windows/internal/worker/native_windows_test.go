package worker

import (
	"errors"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWin32Layouts(t *testing.T) {
	// These sizes match the Windows SDK's on x64; a missing field or
	// padding hands Windows the wrong memory.
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("x64 tray")
	}
	for name, pair := range map[string][2]uintptr{
		"CREDENTIALW":                  {unsafe.Sizeof(credential{}), 80},
		"DNS_SERVICE_BROWSE_REQUEST":   {unsafe.Sizeof(serviceRequest{}), 32},
		"DNS_SERVICE_INSTANCE":         {unsafe.Sizeof(serviceInstance{}), 72},
		"DNS_SERVICE_INSTANCE.wPort":   {unsafe.Offsetof(serviceInstance{}.Port), 32},
		"DNS_SERVICE_INSTANCE.keys":    {unsafe.Offsetof(serviceInstance{}.Keys), 48},
		"CREDENTIALW.CredentialBlob":   {unsafe.Offsetof(credential{}.Blob), 40},
		"CREDENTIALW.Persist":          {unsafe.Offsetof(credential{}.Persist), 48},
		"CREDENTIALW.TargetAlias":      {unsafe.Offsetof(credential{}.TargetAlias), 64},
		"DNS_SERVICE_INSTANCE.dwIndex": {unsafe.Offsetof(serviceInstance{}.InterfaceIndex), 64},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s: %d, want %d", name, pair[0], pair[1])
		}
	}
}

func TestTheKeyIsKeptInTheCredentialManager(t *testing.T) {
	c := Credentials{Target: "WatchMyMedia/worker-test-" + strconv.FormatInt(time.Now().UnixNano(), 36)}
	t.Cleanup(func() { _ = c.Delete() })
	if k, err := c.Load(); err != nil || k != "" {
		t.Fatalf("a key before one was kept: %q %v", k, err)
	}
	if err := c.Save("wmmw_machine-key"); errors.Is(err, windows.ERROR_NO_SUCH_LOGON_SESSION) {
		t.Skip("this account has no logon session to keep credentials in")
	} else if err != nil {
		t.Fatal(err)
	}
	if k, err := c.Load(); err != nil || k != "wmmw_machine-key" {
		t.Fatalf("%q %v", k, err)
	}
	if err := c.Delete(); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(); err != nil {
		t.Errorf("deleting a key that's gone: %v", err)
	}
	if k, _ := c.Load(); k != "" {
		t.Errorf("deleted, still %q", k)
	}
}
