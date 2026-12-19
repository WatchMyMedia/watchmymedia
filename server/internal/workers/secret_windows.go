//go:build windows

package workers

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// createFile makes path new, with an access list of its own from the
// moment it exists, inheriting nothing from the worker's folder: the
// account the worker runs as, SYSTEM and Administrators, who run and
// switch a worker installed as a service, and with readers also every user
// of the PC, read only. The tray of a worker run as a service reads
// control.json that way, while its key and the control token that changes
// its server stay with Administrators. Set as the file is made, so no one
// else can open it in between.
func createFile(path string, readers bool) (*os.File, error) {
	acl, err := fileACL(readers)
	if err != nil {
		return nil, err
	}
	sd, err := windows.NewSecurityDescriptor()
	if err != nil {
		return nil, err
	}
	if err := sd.SetDACL(acl, true, false); err != nil {
		return nil, err
	}
	if err := sd.SetControl(windows.SE_DACL_PROTECTED, windows.SE_DACL_PROTECTED); err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// fileACL is the access list createFile gives a file.
func fileACL(readers bool) (*windows.ACL, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	grant := func(sid *windows.SID, access windows.ACCESS_MASK) windows.EXPLICIT_ACCESS {
		return windows.EXPLICIT_ACCESS{AccessPermissions: access, AccessMode: windows.GRANT_ACCESS, Inheritance: windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_UNKNOWN, TrusteeValue: windows.TrusteeValueFromSID(sid)}}
	}
	entries := []windows.EXPLICIT_ACCESS{grant(user.User.Sid, windows.GENERIC_ALL)}
	known := []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid}
	if readers {
		known = append(known, windows.WinBuiltinUsersSid)
	}
	for _, k := range known {
		sid, err := windows.CreateWellKnownSid(k)
		if err != nil {
			return nil, err
		}
		access := windows.ACCESS_MASK(windows.GENERIC_ALL)
		if k == windows.WinBuiltinUsersSid {
			access = windows.GENERIC_READ
		}
		entries = append(entries, grant(sid, access))
	}
	return windows.ACLFromEntries(entries, nil)
}

// twoControlFiles: on Windows, a worker run as a service is read by the
// tray of whoever is signed in, who may not be an administrator.
const twoControlFiles = true
