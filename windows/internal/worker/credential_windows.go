package worker

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Credentials keeps the key in the Windows Credential Manager, as a generic
// credential of the signed-in person's that stays on this PC.
type Credentials struct{ Target string }

// KeyTarget is the credential the app keeps the key in.
const KeyTarget = "WatchMyMedia/worker"

var (
	advapi32   = windows.NewLazySystemDLL("advapi32.dll")
	credRead   = advapi32.NewProc("CredReadW")
	credWrite  = advapi32.NewProc("CredWriteW")
	credDelete = advapi32.NewProc("CredDeleteW")
	credFree   = advapi32.NewProc("CredFree")
)

// credential is CREDENTIALW.
type credential struct {
	Flags, Type    uint32
	TargetName     *uint16
	Comment        *uint16
	LastWritten    windows.Filetime
	BlobSize       uint32
	Blob           *byte
	Persist        uint32
	AttributeCount uint32
	Attributes     uintptr
	TargetAlias    *uint16
	UserName       *uint16
}

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2 // this person's, on this PC only
)

func (c Credentials) Load() (string, error) {
	target, err := windows.UTF16PtrFromString(c.Target)
	if err != nil {
		return "", err
	}
	var p *credential
	if r, _, err := credRead.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&p))); r == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return "", nil
		}
		return "", err
	}
	defer credFree.Call(uintptr(unsafe.Pointer(p)))
	return string(unsafe.Slice(p.Blob, p.BlobSize)), nil
}

func (c Credentials) Save(key string) error {
	if key == "" {
		return errors.New("no key to keep")
	}
	target, err := windows.UTF16PtrFromString(c.Target)
	if err != nil {
		return err
	}
	blob := []byte(key)
	cred := credential{Type: credTypeGeneric, TargetName: target, BlobSize: uint32(len(blob)), Blob: &blob[0], Persist: credPersistLocalMachine}
	if r, _, err := credWrite.Call(uintptr(unsafe.Pointer(&cred)), 0); r == 0 {
		return err
	}
	return nil
}

func (c Credentials) Delete() error {
	target, err := windows.UTF16PtrFromString(c.Target)
	if err != nil {
		return err
	}
	if r, _, err := credDelete.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0); r == 0 && !errors.Is(err, windows.ERROR_NOT_FOUND) {
		return err
	}
	return nil
}
