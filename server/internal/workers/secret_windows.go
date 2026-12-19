//go:build windows

package workers

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	var users windows.ACCESS_MASK
	if readers {
		users = windows.GENERIC_READ
	}
	sa, err := protected(windows.NO_INHERITANCE, users)
	if err != nil {
		return nil, err
	}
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

// MakeFolder makes the worker's folder, dir, when there is none, with an
// access list of its own from the moment it exists, which what is made in
// it inherits: the account the worker runs as, SYSTEM and Administrators.
// The PC's users may list the folder, to read control.json, and nothing
// below it. In ProgramData, where a service's folder goes, a folder made
// the plain way lets every user add files to it, and update.json there
// would have the updater, run as SYSTEM, install what a user named.
//
// A folder that is there already is checked (folderIsOwn), and one that
// isn't the worker's own is refused, and the worker doesn't start.
func MakeFolder(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	sa, err := protected(windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT, windows.GENERIC_READ|windows.GENERIC_EXECUTE)
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(name, sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return &os.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	return folderIsOwn(dir)
}

// writes are the rights to a folder that let whoever has them put files
// in it, or take them away, or change who may.
const writes = fileAddFile | fileAddSubdirectory | fileDeleteChild | windows.DELETE |
	windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_WRITE | windows.GENERIC_ALL

// A folder's rights to add a file, add a folder and delete what is in it
// (winnt.h), which x/sys/windows doesn't name.
const (
	fileAddFile         = 0x2
	fileAddSubdirectory = 0x4
	fileDeleteChild     = 0x40
)

// folderIsOwn refuses dir unless it is the worker's own: a folder, not a
// link or junction to one somewhere else, owned by SYSTEM, Administrators
// or the account the worker runs as, and not letting every user of the PC,
// or everyone signed in to it, write there. Whoever owns a folder may
// change its access list, and a junction's target is whatever its maker
// chose, so either would let a user put an update.json where the updater,
// run as SYSTEM, reads it.
func folderIsOwn(dir string) error {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(name)
	switch {
	case err != nil:
		return &os.PathError{Op: "read the attributes of", Path: dir, Err: err}
	case attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0:
		return fmt.Errorf("%s is a link or junction to another folder: make the worker's folder a folder of its own", dir)
	case attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0:
		return fmt.Errorf("%s is not a folder", dir)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return &os.PathError{Op: "read the access list of", Path: dir, Err: err}
	}
	return accessIsOwn(dir, sd)
}

// accessIsOwn is folderIsOwn's reading of the folder's owner and access
// list.
func accessIsOwn(dir string, sd *windows.SECURITY_DESCRIPTOR) error {
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return fmt.Errorf("%s has no owner: give it to SYSTEM, Administrators or the worker's account", dir)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	owners := []*windows.SID{user.User.Sid}
	for _, k := range []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid} {
		sid, err := windows.CreateWellKnownSid(k)
		if err != nil {
			return err
		}
		owners = append(owners, sid)
	}
	if !slices.ContainsFunc(owners, owner.Equals) {
		return fmt.Errorf("%s is owned by %s, who could let anyone write there: give it to SYSTEM, Administrators or the worker's account", dir, owner)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return fmt.Errorf("%s has no access list, so every user of the PC may write there: give it one that lets only SYSTEM, Administrators and the worker's account write", dir)
	}
	var everyone []*windows.SID
	for _, k := range []windows.WELL_KNOWN_SID_TYPE{windows.WinBuiltinUsersSid, windows.WinWorldSid, windows.WinAuthenticatedUserSid, windows.WinInteractiveSid} {
		sid, err := windows.CreateWellKnownSid(k)
		if err != nil {
			return err
		}
		everyone = append(everyone, sid)
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Mask&writes == 0 {
			continue
		}
		// The entry's SID begins at SidStart, as Windows lays an entry out.
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)) //nolint:gosec // G103: reading the SID inside the entry GetAce returned
		if slices.ContainsFunc(everyone, sid.Equals) {
			return fmt.Errorf("%s lets %s write there, so anyone signed in to the PC could change what the worker reads and installs: let only SYSTEM, Administrators and the worker's account write", dir, sid)
		}
	}
	return nil
}

// protected is a file's or folder's access list, set as it is made and
// inheriting nothing from above: the account the worker runs as, SYSTEM
// and Administrators, with inherit, and with users other than 0 the PC's
// users, with that access and only to the file or folder itself.
func protected(inherit uint32, users windows.ACCESS_MASK) (*windows.SecurityAttributes, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	grant := func(sid *windows.SID, access windows.ACCESS_MASK, inherit uint32) windows.EXPLICIT_ACCESS {
		return windows.EXPLICIT_ACCESS{AccessPermissions: access, AccessMode: windows.GRANT_ACCESS, Inheritance: inherit,
			Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_UNKNOWN, TrusteeValue: windows.TrusteeValueFromSID(sid)}}
	}
	entries := []windows.EXPLICIT_ACCESS{grant(user.User.Sid, windows.GENERIC_ALL, inherit)}
	for _, k := range []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid, windows.WinBuiltinUsersSid} {
		sid, err := windows.CreateWellKnownSid(k)
		if err != nil {
			return nil, err
		}
		switch {
		case k != windows.WinBuiltinUsersSid:
			entries = append(entries, grant(sid, windows.GENERIC_ALL, inherit))
		case users != 0:
			entries = append(entries, grant(sid, users, windows.NO_INHERITANCE))
		}
	}
	acl, err := windows.ACLFromEntries(entries, nil)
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
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

// twoControlFiles: on Windows, a worker run as a service is read by the
// tray of whoever is signed in, who may not be an administrator.
const twoControlFiles = true
