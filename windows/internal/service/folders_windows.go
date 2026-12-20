package service

import (
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The services' folders sit in ProgramData, where every user of the PC may
// make folders and files. A folder someone else made first is theirs: as
// its owner they may change who opens it whenever they like, and reach
// what the service keeps there (the worker's key, sealed for the machine,
// which any program on the PC may unseal). So each folder is made with its
// owner and permissions in the one call that makes it, and one already
// there is taken only when it is a plain folder that SYSTEM,
// Administrators or the service's own account owns. Permissions are set
// on a handle opened without following links, never by path: a link made
// in place of a folder would otherwise hand them to wherever it points.

const (
	fixDelete = "Delete it as an administrator, then try again."
	fixOwner  = "As an administrator, make Administrators its owner in its Properties › Security › Advanced, or delete it, then try again."
)

// folderSDDL is a folder's owner and permissions: Administrators own it;
// SYSTEM, Administrators and account have full control of it and all in
// it; more follows, such as the PC's users' entry.
func folderSDDL(account *windows.SID, more string) string {
	return "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + account.String() + ")" + more
}

// SDDL entries for the PC's users: list this folder only (the worker's,
// whose control.json they read), or read everything in it (Logs).
const (
	usersList = "(A;;0x100081;;;BU)"
	usersRead = "(A;OICI;0x1200a9;;;BU)"
)

// secureDir makes dir with sddl's owner and permissions, or takes the
// folder there and gives it them, when it is a plain folder owned by
// SYSTEM, Administrators or one of owners. Its parent must be secure
// already: nothing checks above it.
func secureDir(dir, sddl string, owners ...*windows.SID) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	err = makeDir(dir, sd)
	if err == nil || !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	h, err := openNoFollow(dir, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		return fmt.Errorf("open %s: %w", dir, err)
	}
	defer windows.CloseHandle(h)
	if err := plainFolder(h, dir); err != nil {
		return err
	}
	cur, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := cur.Owner()
	if err != nil {
		return err
	}
	if !trustedOwner(owner, owners) {
		return &NotOursError{dir, "was made by another account, which could still change who may open it", fixOwner}
	}
	return setSecurity(h, sd)
}

// makeDir makes dir with sd's owner and permissions, in the call that
// makes it: no one else ever has it open. ERROR_ALREADY_EXISTS when
// something is there.
func makeDir(dir string, sd *windows.SECURITY_DESCRIPTOR) error {
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return windows.CreateDirectory(p, &sa)
}

// trustedOwner: SYSTEM, Administrators or one of owners. Anyone else could
// have kept a handle open that still changes who may open it.
func trustedOwner(owner *windows.SID, owners []*windows.SID) bool {
	if owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		return true
	}
	for _, o := range owners {
		if o != nil && owner.Equals(o) {
			return true
		}
	}
	return false
}

// onlyOurs: nobody but SYSTEM, Administrators and owners can have changed
// the open file or folder h at path. It isn't a link, and lets says no
// one else owns it or may change it. What SYSTEM reads from it is then
// theirs.
func onlyOurs(h windows.Handle, path string, owners ...*windows.SID) error {
	a, err := attributes(h)
	if err != nil {
		return err
	}
	if a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return &NotOursError{path, "is a link to another place", fixDelete}
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if open, err := lets(sd, owners...); err != nil || open {
		if err == nil {
			err = &NotOursError{path, "may be changed by accounts other than SYSTEM and Administrators", fixOwner}
		}
		return err
	}
	return nil
}

// readOurs opens dir\name to read when both the folder and the file are
// onlyOurs, so that what SYSTEM reads there no other account can have
// written; a folder that isn't is never looked into.
func readOurs(dir, name string, owners ...*windows.SID) (*os.File, error) {
	if err := ourFolder(dir, owners...); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, name)
	h, err := openNoFollow(file, windows.GENERIC_READ|windows.READ_CONTROL)
	if err != nil {
		return nil, err
	}
	if err := onlyOurs(h, file, owners...); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return os.NewFile(uintptr(h), file), nil
}

// ourFolder says why dir isn't a plain folder onlyOurs, or nil: one that
// nobody but SYSTEM, Administrators and owners made or may change, so
// that nothing in it was put there by anyone else.
func ourFolder(dir string, owners ...*windows.SID) error {
	h, err := openNoFollow(dir, windows.READ_CONTROL)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := plainFolder(h, dir); err != nil {
		return err
	}
	return onlyOurs(h, dir, owners...)
}

// removeOurs removes dir, but its keep, when it is ourFolder; a folder
// someone else made or may change in WatchMyMedia's place is theirs, and
// stays, named in the error. Gone already, it is nil.
func removeOurs(dir, keep string, owners ...*windows.SID) error {
	if err := ourFolder(dir, owners...); err != nil {
		if gone(err) {
			return nil
		}
		return err
	}
	return forceRemoveAll(dir, keep)
}

// serviceSID is the SID Windows gives a service's own account, NT
// SERVICE\name, whether or not the service is there to look it up (after
// it was removed, say): S-1-5-80 and the SHA-1 of the name in capitals,
// in UTF-16, as five numbers.
func serviceSID(name string) (*windows.SID, error) {
	var b []byte
	for _, c := range utf16.Encode([]rune(strings.ToUpper(name))) {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	sum := sha1.Sum(b) //nolint:gosec // G401: how Windows names a service's account, not a check
	n := make([]string, 5)
	for i := range n {
		n[i] = strconv.FormatUint(uint64(binary.LittleEndian.Uint32(sum[4*i:])), 10)
	}
	return windows.StringToSid("S-1-5-80-" + strings.Join(n, "-"))
}

// openNoFollow opens path itself, a link rather than what it points to,
// folders too.
func openNoFollow(path string, access uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

// attributes are an open file's attributes.
func attributes(h windows.Handle) (uint32, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return 0, err
	}
	return info.FileAttributes, nil
}

// plainFolder refuses a link or a file where a folder should be.
func plainFolder(h windows.Handle, dir string) error {
	a, err := attributes(h)
	switch {
	case err != nil:
		return err
	case a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0:
		return &NotOursError{dir, "is a link to another place", fixDelete}
	case a&windows.FILE_ATTRIBUTE_DIRECTORY == 0:
		return &NotOursError{dir, "is a file, not a folder", fixDelete}
	}
	return nil
}

// setSecurity gives an open file sd's owner, when it has one, and its
// permissions, protected from its parent's.
func setSecurity(h windows.Handle, sd *windows.SECURITY_DESCRIPTOR) error {
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		owner = nil
	} else {
		info |= windows.OWNER_SECURITY_INFORMATION
	}
	return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, info, owner, nil, dacl, nil)
}

// forceRemoveAll removes a folder the server or the worker made, as an
// administrator, though some of it is closed to administrators: the server
// keeps the Plex grants, AI keys and share sign-ins in folders only its own
// account may open. Taking ownership of those first, as Windows lets an
// administrator, opens them. Each file is looked at through a handle that
// doesn't follow links, and a link is removed itself, never what it points
// to. keep is a name at the top to leave.
func forceRemoveAll(dir, keep string) error {
	enablePrivileges("SeBackupPrivilege", "SeRestorePrivilege", "SeTakeOwnershipPrivilege")
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)")
	if err != nil {
		return err
	}
	if keep == "" {
		return removeTree(dir, sd)
	}
	entries, err := children(dir, sd)
	if err != nil {
		if gone(err) {
			return nil
		}
		return err
	}
	var errs []error
	for _, e := range entries {
		if !strings.EqualFold(e.Name(), keep) {
			if err := removeTree(filepath.Join(dir, e.Name()), sd); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// removeTree removes p and all in it; a link it removes alone.
func removeTree(p string, sd *windows.SECURITY_DESCRIPTOR) error {
	a, err := attributesOf(p)
	if err != nil && !gone(err) {
		takeOver(p, sd)
		a, err = attributesOf(p)
	}
	if err != nil {
		if gone(err) {
			return nil
		}
		return err
	}
	if a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 && a&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		entries, err := children(p, sd)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := removeTree(filepath.Join(p, e.Name()), sd); err != nil {
				return err
			}
		}
	}
	if err = os.Remove(p); err != nil && !gone(err) {
		takeOver(p, sd)
		if err = os.Remove(p); gone(err) {
			err = nil
		}
	}
	return err
}

// children lists a folder, taking it over when it is closed.
func children(dir string, sd *windows.SECURITY_DESCRIPTOR) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !gone(err) {
		takeOver(dir, sd)
		entries, err = os.ReadDir(dir)
	}
	return entries, err
}

func gone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}

// takeOver gives p to Administrators with sd's permissions, but never a
// link, nor a file with another name elsewhere (a hard link): its
// permissions are that other file's too.
func takeOver(p string, sd *windows.SECURITY_DESCRIPTOR) {
	h, err := openNoFollow(p, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) == nil && info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 &&
		(info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 || info.NumberOfLinks == 1) {
		_ = setSecurity(h, sd)
	}
}

// attributesOf are path's own attributes, a link's rather than its
// target's.
func attributesOf(path string) (uint32, error) {
	h, err := openNoFollow(path, windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	return attributes(h)
}
