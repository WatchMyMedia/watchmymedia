package service

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The install folder. WatchMyMedia.exe runs as SYSTEM from it, for the
// update task and the services. Program Files is closed to the PC's users,
// but a folder chosen elsewhere, such as C:\WatchMyMedia, takes C:\'s grant
// to every signed-in user to change what's in it, and one of them could
// put their own program in WatchMyMedia's place. The installer has
// SecureInstallDir close it before it copies a file, and the services and
// the update task refuse a folder that is still open (installDirClosed).
const installSDDL = "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"

// trustedInstaller owns Program Files.
var trustedInstaller, _ = windows.StringToSid("S-1-5-80-956008885-3418522649-1831038044-1850103781-227147838")

// fixInstall is what to do about an install folder WatchMyMedia won't run
// from.
const fixInstall = "Install WatchMyMedia in Program Files, or in a new folder, then try again."

// SecureInstallDir makes dir, or closes it when it exists: only SYSTEM and
// Administrators may change it, and the PC's users may run what is in it.
// It refuses a folder, or anything in it, that another account made or
// that is a link, and leaves them as they were.
func SecureInstallDir(dir string) error {
	if err := secureDir(dir, installSDDL, trustedInstaller); err != nil {
		return err
	}
	return inheritBelow(dir)
}

// inheritBelow has everything in dir take dir's permissions alone, after
// checking that SYSTEM, Administrators or Windows made it and that it is
// no link and has no other name, through a handle that doesn't follow
// links.
func inheritBelow(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	empty, err := emptyACL()
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		h, err := openNoFollow(p, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
		if err != nil {
			return err
		}
		err = inheritOne(h, p, empty)
		windows.CloseHandle(h)
		if err != nil {
			return err
		}
		if e.IsDir() {
			if err = inheritBelow(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// emptyACL is a DACL with no entries of its own. Windows' SetEntriesInAcl
// (ACLFromEntries) makes none from no entries: it answers a NULL ACL,
// which SetSecurityInfo would take as everyone may do anything.
func emptyACL() (*windows.ACL, error) {
	sd, err := windows.SecurityDescriptorFromString("D:")
	if err != nil {
		return nil, err
	}
	acl, _, err := sd.DACL()
	if err == nil && acl == nil {
		err = errors.New("windows made no empty DACL")
	}
	return acl, err
}

func inheritOne(h windows.Handle, p string, empty *windows.ACL) error {
	if empty == nil {
		// Never a NULL DACL, which lets everyone in.
		return errors.New("no empty DACL to give " + p)
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	switch {
	case info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0:
		return &NotOursError{p, "is a link to somewhere else", fixInstall}
	case info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 && info.NumberOfLinks > 1:
		return &NotOursError{p, "is also a file somewhere else", fixInstall}
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if !trustedOwner(owner, []*windows.SID{trustedInstaller}) {
		return &NotOursError{p, "was made by another account", fixInstall}
	}
	// An empty DACL that isn't protected: only what the folder passes down.
	return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, empty, nil)
}

// fileDeleteChild lets an account delete what is in a folder.
const fileDeleteChild = 0x40

// changes is what lets an account change a file or a folder's contents.
const changes = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA | fileDeleteChild |
	windows.FILE_WRITE_ATTRIBUTES | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_WRITE | windows.GENERIC_ALL

// installDirClosed refuses to have SYSTEM run WatchMyMedia from a folder,
// the one exe is in, that anyone but SYSTEM, Administrators or Windows may
// change, or that they didn't make.
func installDirClosed(exe string) error {
	dir := filepath.Dir(exe)
	for _, p := range []string{dir, exe} {
		h, err := openNoFollow(p, windows.READ_CONTROL)
		if err != nil {
			return err
		}
		sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		windows.CloseHandle(h)
		if err != nil {
			return err
		}
		if open, err := lets(sd, trustedInstaller); err != nil || open {
			if err == nil {
				err = &NotOursError{p, "lets the PC's users change it", fixInstall}
			}
			return err
		}
	}
	return nil
}

// lets: sd lets an account other than SYSTEM, Administrators or owners
// change what it guards, its permissions or its owner, or add to it or
// delete in it, or none of them owns it. A grant for what a folder holds
// later (inherit only) isn't for it, and a denial takes nothing away; a
// grant of any other kind, by object or condition, counts as letting, as
// none of WatchMyMedia's has one.
func lets(sd *windows.SECURITY_DESCRIPTOR, owners ...*windows.SID) (bool, error) {
	owner, _, err := sd.Owner()
	if err != nil {
		return false, err
	}
	if !trustedOwner(owner, owners) {
		return true, nil
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return false, err
	}
	if acl == nil {
		return true, nil // no DACL: anyone may
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return false, err
		}
		switch t := ace.Header.AceType; {
		case ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0:
		case t == windows.ACCESS_DENIED_ACE_TYPE, t == 0x6, t == 0xa, t == 0xc: // denials, by object or condition too
		case t != windows.ACCESS_ALLOWED_ACE_TYPE:
			return true, nil
		case ace.Mask&changes != 0 && !trustedOwner((*windows.SID)(unsafe.Pointer(&ace.SidStart)), owners):
			return true, nil
		}
	}
	return false, nil
}
