package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The install folder. WatchMyMedia.exe runs as SYSTEM from it, for the
// update task and the services. Program Files is closed to the PC's users,
// but a folder chosen elsewhere, such as C:\WatchMyMedia, takes C:\'s grant
// to every signed-in user to change what's in it, and one of them could
// put their own program in WatchMyMedia's place. The installer has
// SecureInstallDir close it before it copies a file, and the services and
// the update task refuse a folder that is still open (installDirClosed).
// Both refuse a folder under one the PC's users could rename, since they
// could then put a folder of their own in its place (aboveClosed).
const installSDDL = "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"

// trustedInstaller owns Program Files.
var trustedInstaller, _ = serviceSID("TrustedInstaller")

// fixInstall is what to do about an install folder WatchMyMedia won't run
// from.
const fixInstall = "Install WatchMyMedia in Program Files, or in a new folder at the top of a drive, then try again."

// installFiles are the names the installer puts in its folder, each also
// as the NAME.old its MoveAside keeps: the only things SecureInstallDir
// closes in a folder that has something in it already.
var installFiles = []string{"WatchMyMedia.exe", "watchmymedia-server.exe", "ffmpeg.exe", "ffprobe.exe", "VERSION",
	"FFMPEG-LICENSE.md", "WinSparkle.dll", "WINSPARKLE-LICENSE.txt", "WINSPARKLE-VERSION", "uninstall.exe"}

// SecureInstallDir makes dir, or closes it when it exists: only SYSTEM and
// Administrators may change it, and the PC's users may run what is in it.
// It closes only a folder of its own: a new one, one that is empty, or
// WatchMyMedia's install (InstallLocation's, or with WatchMyMedia.exe in
// it) holding only installFiles. It refuses one of Windows' own folders or
// a drive (systemFolder), a folder with anything else in it, and a folder
// or file another account made or that is a link or has another name, and
// checks all of that before it changes anything, so a refusal leaves
// everything as it was. Until the folder is closed, the PC's users may
// still add to it: each file checked is held so that no one can write,
// rename or delete it, and one someone has open to write is refused; once
// the folder is closed it is listed again, and anything that came
// meanwhile is refused.
func SecureInstallDir(dir string) error {
	dir = filepath.Clean(dir)
	if why := systemFolder(dir); why != "" {
		return &NotOursError{dir, why, fixInstall}
	}
	if err := aboveClosed(dir); err != nil {
		return err
	}
	// Held without sharing delete, the folder can't be renamed or swapped
	// for another while it is looked at and closed (openHeld).
	h, err := openHeld(dir, windows.FILE_LIST_DIRECTORY|windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
	if gone(err) {
		return secureDir(dir, installSDDL, trustedInstaller) // made new, with nothing in it
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := plainFolder(h, dir); err != nil {
		return err
	}
	if err := ownedByUs(h, dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 && !installedIn(dir, entries) {
		return &NotOursError{dir, "has files in it, and isn't where WatchMyMedia is installed", fixInstall}
	}
	type file struct {
		h windows.Handle
		p string
	}
	files := make([]file, 0, len(entries))
	defer func() {
		for _, f := range files {
			windows.CloseHandle(f.h)
		}
	}()
	for _, e := range entries {
		f := filepath.Join(dir, e.Name())
		if !installFile(e.Name()) {
			return &NotOursError{f, "isn't WatchMyMedia's", fixInstall}
		}
		// Sharing only read: a file someone has open to write, or to
		// delete, can't be held, and no one opens one so while it is.
		fh, err := openHeld(f, windows.FILE_READ_DATA|windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER, windows.FILE_SHARE_READ)
		if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return &NotOursError{f, "is open in another program", fixOpen}
		}
		if err != nil {
			return err
		}
		files = append(files, file{fh, f})
		if err := plainFile(fh, f); err != nil {
			return err
		}
	}
	// Everything checked: now the folder, then what is in it.
	sd, err := windows.SecurityDescriptorFromString(installSDDL)
	if err != nil {
		return err
	}
	if err := setSecurity(h, sd); err != nil {
		return err
	}
	if secureInstallClosing != nil {
		secureInstallClosing(dir)
	}
	// Closed: no one else adds to it now. Anything not checked came while
	// it was looked at.
	now, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range now {
		f := filepath.Join(dir, e.Name())
		if !slices.ContainsFunc(files, func(c file) bool { return strings.EqualFold(c.p, f) }) {
			return &NotOursError{f, "was put there while WatchMyMedia closed the folder", fixInstall}
		}
	}
	empty, err := emptyACL()
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := inheritOne(f.h, f.p, empty); err != nil {
			return err
		}
	}
	return nil
}

// secureInstallClosing, when a test sets it, runs as SecureInstallDir has
// checked what is in the folder and is closing it: what someone else
// could do then.
var secureInstallClosing func(dir string)

// fixOpen is what to do about an installed file another program has open.
const fixOpen = "Close it, then try again."

// openHeld opens path, not following a link, sharing only what share
// says, and never delete: no one may rename or delete it while it is
// open. Windows keeps to a handle's sharing only when it may read, write,
// run or delete what it opened, so access must hold one of those
// (FILE_READ_DATA, which is FILE_LIST_DIRECTORY for a folder).
func openHeld(path string, access, share uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(p, access, share&^windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

// aboveClosed refuses a folder below one that anyone but SYSTEM,
// Administrators or Windows owns, or may rename or delete (DELETE on it,
// FILE_DELETE_CHILD on the one above, or the right to change either's
// permissions), or that is a link, up to the top of its drive: whoever
// could would put a folder of their own in its place, with their program
// where WatchMyMedia's was. A drive's grant to every user to make a folder
// at its top is no such right, and nor is DELETE on the top itself
// (aboveWhy).
func aboveClosed(dir string) error {
	for p := filepath.Dir(dir); ; p = filepath.Dir(p) {
		h, err := openNoFollow(p, windows.READ_CONTROL)
		if gone(err) {
			return &NotOursError{p, "doesn't exist", fixInstall}
		}
		if err != nil {
			return err
		}
		err = holdsUp(h, p)
		windows.CloseHandle(h)
		if err != nil || filepath.Dir(p) == p {
			return err
		}
	}
}

// renames are the rights that let an account rename or delete a folder,
// or what is in it, or give itself those rights.
const renames = windows.DELETE | fileDeleteChild | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL

// holdsUp: the open folder p above an install folder is no link, and only
// SYSTEM, Administrators or Windows made it or may rename what is in it.
func holdsUp(h windows.Handle, p string) error {
	a, err := attributes(h)
	if err != nil {
		return err
	}
	if a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return &NotOursError{p, "is a link to another place", fixInstall}
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	why, err := aboveWhy(sd, filepath.Dir(p) == p)
	if err == nil && why != "" {
		err = &NotOursError{p, why, fixInstall}
	}
	return err
}

// aboveWhy is why a folder with sd can't be above an install folder: it
// is another account's, or it lets anyone but SYSTEM, Administrators or
// Windows rename it or what is in it. "" when it can. A drive's top can't
// be renamed or deleted, so DELETE on it is nothing to refuse: a drive
// Windows formats lets every signed-in user modify its top, and so delete
// it.
func aboveWhy(sd *windows.SECURITY_DESCRIPTOR, top bool) (string, error) {
	owner, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	if !trustedOwner(owner, []*windows.SID{trustedInstaller}) {
		return "is another account's, which could rename the folders in it", nil
	}
	mask, why := windows.ACCESS_MASK(renames), "lets the PC's users rename it, or the folders in it"
	if top {
		mask, why = renames&^windows.DELETE, "lets the PC's users rename the folders in it"
	}
	if open, err := letsDo(sd, mask, trustedInstaller); err != nil || !open {
		return "", err
	}
	return why, nil
}

// inheritOne has the open file take its folder's permissions alone: an
// empty DACL that isn't protected, never a NULL one, which lets everyone
// in.
func inheritOne(h windows.Handle, p string, empty *windows.ACL) error {
	if empty == nil {
		return errors.New("no empty DACL to give " + p)
	}
	return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, empty, nil)
}

// systemFolder is why dir is no folder to install in: a whole drive, or
// one of Windows' own folders (Program Files, ProgramData, Users, or
// Windows or anything in it), whose permissions SecureInstallDir would
// otherwise change for everything that uses them. "" when it may be.
func systemFolder(dir string) string {
	vol := filepath.VolumeName(dir)
	if vol == "" || !filepath.IsAbs(dir) {
		return "isn't a whole path to a folder"
	}
	if dir == vol || dir == vol+`\` {
		return "is a whole drive"
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Windows, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86,
		windows.FOLDERID_ProgramData, windows.FOLDERID_UserProfiles, windows.FOLDERID_Public} {
		known, err := windows.KnownFolderPath(id, 0)
		if err != nil || known == "" {
			continue
		}
		known = filepath.Clean(known)
		inside := id == windows.FOLDERID_Windows && strings.HasPrefix(strings.ToLower(dir), strings.ToLower(known)+`\`)
		if strings.EqualFold(dir, known) || inside {
			return "is one of Windows' own folders"
		}
	}
	return ""
}

// installedIn: dir is where WatchMyMedia is installed, as the registry
// says, or WatchMyMedia.exe is in it.
func installedIn(dir string, entries []os.DirEntry) bool {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\WatchMyMedia`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		at, _, err := k.GetStringValue("InstallLocation")
		k.Close()
		if err == nil && at != "" && strings.EqualFold(filepath.Clean(at), dir) {
			return true
		}
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), "WatchMyMedia.exe") {
			return true
		}
	}
	return false
}

// installFile: name is one of installFiles, or the .old MoveAside keeps of
// one.
func installFile(name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".old")
	for _, f := range installFiles {
		if strings.EqualFold(name, f) {
			return true
		}
	}
	return false
}

// ownedByUs: SYSTEM, Administrators or Windows (TrustedInstaller) owns h.
func ownedByUs(h windows.Handle, p string) error {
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
	return nil
}

// plainFile refuses a link, a folder, a file with another name elsewhere
// (a hard link) and one another account made, where an installed file
// should be.
func plainFile(h windows.Handle, p string) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	switch {
	case info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0:
		return &NotOursError{p, "is a link to somewhere else", fixInstall}
	case info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0:
		return &NotOursError{p, "is a folder, which WatchMyMedia doesn't install", fixInstall}
	case info.NumberOfLinks > 1:
		return &NotOursError{p, "is also a file somewhere else", fixInstall}
	}
	return ownedByUs(h, p)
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

// fileDeleteChild lets an account delete what is in a folder.
const fileDeleteChild = 0x40

// changes is what lets an account change a file or a folder's contents.
const changes = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA | fileDeleteChild |
	windows.FILE_WRITE_ATTRIBUTES | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_WRITE | windows.GENERIC_ALL

// installDirClosed refuses to have SYSTEM run WatchMyMedia from a folder,
// the one exe is in, that anyone but SYSTEM, Administrators or Windows may
// change, or that they didn't make, or that holds anything but the files
// the installer puts there, each one theirs alone too.
func installDirClosed(exe string) error {
	dir := filepath.Dir(exe)
	if err := aboveClosed(dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	check := []string{dir, exe}
	for _, e := range entries {
		f := filepath.Join(dir, e.Name())
		if !installFile(e.Name()) {
			return &NotOursError{f, "isn't WatchMyMedia's", fixInstall}
		}
		if !strings.EqualFold(f, exe) {
			check = append(check, f)
		}
	}
	for i, p := range check {
		h, err := openNoFollow(p, windows.READ_CONTROL)
		if err != nil {
			return err
		}
		err = closedTo(h, p, i > 0)
		windows.CloseHandle(h)
		if err != nil {
			return err
		}
	}
	return nil
}

// closedTo: only SYSTEM, Administrators or Windows made the open h and
// may change it, and a file is a plain one (plainFile).
func closedTo(h windows.Handle, p string, file bool) error {
	if file {
		if err := plainFile(h, p); err != nil {
			return err
		}
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if open, err := lets(sd, trustedInstaller); err != nil || open {
		if err == nil {
			err = &NotOursError{p, "lets the PC's users change it", fixInstall}
		}
		return err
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
	return letsDo(sd, changes, owners...)
}

// letsDo: sd lets an account other than SYSTEM, Administrators or owners
// do any of mask to what it guards, or none of them owns it, as lets says.
func letsDo(sd *windows.SECURITY_DESCRIPTOR, mask windows.ACCESS_MASK, owners ...*windows.SID) (bool, error) {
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
		case ace.Mask&mask != 0 && !trustedOwner((*windows.SID)(unsafe.Pointer(&ace.SidStart)), owners):
			return true, nil
		}
	}
	return false, nil
}
