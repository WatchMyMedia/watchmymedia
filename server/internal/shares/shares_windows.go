//go:build windows

package shares

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	mpr                = windows.NewLazySystemDLL("mpr.dll")
	addConnection2W    = mpr.NewProc("WNetAddConnection2W")
	cancelConnection2W = mpr.NewProc("WNetCancelConnection2W")
)

// netResource is NETRESOURCEW.
type netResource struct {
	Scope, Type, DisplayType, Usage uint32
	LocalName, RemoteName           *uint16
	Comment, Provider               *uint16
}

const (
	resourceTypeDisk  = 1
	connectTemporary  = 0x4
	errorSuccess      = 0
	cancelForce       = 1
	driveNoRootDir    = 1
	cryptUIForbidden  = windows.CRYPTPROTECT_UI_FORBIDDEN
	sealEntropyString = "WatchMyMedia share sign-in"
)

type systemConnector struct{}

// connect is "net use \\host\share /user:user password" without a drive
// letter, for the service's own logon session. CONNECT_TEMPORARY: the
// server connects again each time it starts, so Windows remembers nothing.
func (systemConnector) connect(remote, user string, password Secret) error {
	r, err := windows.UTF16PtrFromString(remote)
	if err != nil {
		return err
	}
	u, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return err
	}
	pw, err := windows.UTF16FromString(password.Reveal())
	if err != nil {
		return err
	}
	defer clear(pw)
	res := netResource{Type: resourceTypeDisk, RemoteName: r}
	code, _, _ := addConnection2W.Call(uintptr(unsafe.Pointer(&res)), uintptr(unsafe.Pointer(&pw[0])), uintptr(unsafe.Pointer(u)), connectTemporary)
	if code != errorSuccess {
		return windows.Errno(code)
	}
	return nil
}

func (systemConnector) cancel(remote string) error {
	r, err := windows.UTF16PtrFromString(remote)
	if err != nil {
		return err
	}
	code, _, _ := cancelConnection2W.Call(uintptr(unsafe.Pointer(r)), 0, cancelForce)
	if code != errorSuccess {
		return windows.Errno(code)
	}
	return nil
}

// systemSealer encrypts with DPAPI for the account the server runs as:
// only that account, on this PC, can open it again.
type systemSealer struct{}

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func (systemSealer) seal(plain []byte) ([]byte, error) {
	entropy := []byte(sealEntropyString)
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(plain), nil, blob(entropy), 0, nil, cryptUIForbidden, &out); err != nil {
		return nil, err
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }()
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

func (systemSealer) open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("empty")
	}
	entropy := []byte(sealEntropyString)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(sealed), nil, blob(entropy), 0, nil, cryptUIForbidden, &out); err != nil {
		return nil, err
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }()
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// securePath gives path an access list of its own that lets in only the
// account the server runs as, inheriting nothing from the data folder, as
// the other secrets' folders have.
func securePath(path string, dir bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	inherit := uint32(windows.NO_INHERITANCE)
	if dir {
		inherit = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.SET_ACCESS,
		Inheritance:       inherit,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
		},
	}}, nil)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// MappedDrive reports a path on a drive letter this server doesn't have,
// as a letter someone mapped in their own account is to a service.
func MappedDrive(path string) bool {
	d := DriveLetter(path)
	if d == "" {
		return false
	}
	root, err := windows.UTF16PtrFromString(d + `\`)
	if err != nil {
		return false
	}
	return windows.GetDriveType(root) == driveNoRootDir
}
