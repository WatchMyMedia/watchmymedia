package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// openToUsers is what a folder at the top of a drive Windows 11 formats
// gets: Authenticated Users may change, and so rename, it.
const openToUsers = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;AU)"

// closedToUsers lets only SYSTEM and Administrators change a folder.
const closedToUsers = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"

// deniedToAdmins closes a folder to Administrators too, as one of the PC's
// users may close their own.
const deniedToAdmins = "D:P(D;OICI;FA;;;BA)(A;OICI;FA;;;SY)"

// folderIn makes name in base with files in it, each holding its name.
func folderIn(t *testing.T, base, name string, files ...string) string {
	t.Helper()
	dir := filepath.Join(base, name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// ownedByUsers gives p to the PC's Users group, another account.
func ownedByUsers(t *testing.T, p string) {
	t.Helper()
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	enablePrivileges("SeRestorePrivilege")
	if err := windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, users, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
}

// deniedToUs closes p to Administrators, opened again when the test ends
// if it is still there.
func deniedToUs(t *testing.T, p string) {
	t.Helper()
	protect(t, p, deniedToAdmins)
	t.Cleanup(func() {
		if sd, err := windows.SecurityDescriptorFromString(closedToUsers); err == nil {
			acl, _, _ := sd.DACL()
			_ = windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
		}
	})
}

// dropPrivileges turns off what an earlier step turned on, as an installer
// starts with them off.
func dropPrivileges(t *testing.T, names ...string) {
	t.Helper()
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	for _, name := range names {
		var luid windows.LUID
		n, _ := windows.UTF16PtrFromString(name)
		if err := windows.LookupPrivilegeValue(nil, n, &luid); err != nil {
			t.Fatal(err)
		}
		tp := windows.Tokenprivileges{PrivilegeCount: 1}
		tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid}
		if err := windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// keptAsItWas: dir is the folder it was, with nothing moved aside beside it.
func keptAsItWas(t *testing.T, dir string, was [3]uint32) {
	t.Helper()
	if objectID(t, dir) != was {
		t.Errorf("%s was moved or made anew", dir)
	}
	if aside, _ := filepath.Glob(dir + " (old*)"); len(aside) > 0 {
		t.Errorf("%s was moved aside: %v", dir, aside)
	}
}

// A folder goes aside only when it is WatchMyMedia's install, or empty, in
// a place it may be, and plain and an administrator's; every other is left
// as it was, named in the refusal. One closed even to Administrators still
// goes. Making the folder anew, which another program may beat it to, is
// refused naming the folder too.
func TestAFolderGoesAsideOnlyWhenItIsWatchMyMediasToMove(t *testing.T) {
	elevated(t)
	base := closedBase(t)

	pf := os.Getenv("ProgramFiles")
	_, err := MoveInstallDirAside(pf)
	refusedFor(t, err, pf, "is one of Windows' own folders")

	apps := folderIn(t, base, "Apps")
	dir := folderIn(t, apps, "WatchMyMedia", "WatchMyMedia.exe")
	protect(t, apps, openToUsers)
	was := objectID(t, dir)
	_, err = MoveInstallDirAside(dir)
	toldToMove(t, err, apps, dir)
	keptAsItWas(t, dir, was)
	protect(t, apps, closedToUsers)

	target := folderIn(t, base, "Target", "WatchMyMedia.exe")
	link := filepath.Join(base, "Link")
	junction(t, link, target)
	was = objectID(t, target)
	_, err = MoveInstallDirAside(link)
	refusedFor(t, err, link, "is a link to another place")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeIrregular == 0 && fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was moved: %v", err)
	}
	keptAsItWas(t, target, was)

	theirs := folderIn(t, base, "Theirs")
	ownedByUsers(t, theirs)
	was = objectID(t, theirs)
	_, err = MoveInstallDirAside(theirs)
	refusedFor(t, err, theirs, "was made by another account")
	keptAsItWas(t, theirs, was)

	// Someone else's files, or WatchMyMedia's with someone else's.
	notes := folderIn(t, base, "Notes", "notes.txt")
	was = objectID(t, notes)
	_, err = MoveInstallDirAside(notes)
	refusedFor(t, err, notes, "has files in it, and isn't where WatchMyMedia is installed")
	keptAsItWas(t, notes, was)
	mixed := folderIn(t, base, "Mixed", "WatchMyMedia.exe", "notes.txt")
	was = objectID(t, mixed)
	_, err = MoveInstallDirAside(mixed)
	refusedFor(t, err, filepath.Join(mixed, "notes.txt"), "isn't WatchMyMedia's")
	keptAsItWas(t, mixed, was)

	full := folderIn(t, base, "Full", "WatchMyMedia.exe")
	folderIn(t, base, "Full (old)")
	for i := 2; i <= 99; i++ {
		folderIn(t, base, fmt.Sprintf("Full (old %d)", i))
	}
	was = objectID(t, full)
	_, err = MoveInstallDirAside(full)
	refusedFor(t, err, full, "has 99 folders moved aside beside it")
	var n *NotOursError
	if !errors.As(err, &n) || n.Fix != "Delete them, then try again." {
		t.Errorf("99 folders aside: %v", err)
	}
	if objectID(t, full) != was {
		t.Error("a folder with 99 aside beside it was moved or made anew")
	}
	if _, err := os.Stat(filepath.Join(full, "WatchMyMedia.exe")); err != nil {
		t.Error(err)
	}

	// Closed even to Administrators, and listed and moved all the same.
	denied := folderIn(t, base, "Denied")
	deniedToUs(t, denied)
	was = objectID(t, denied)
	dropPrivileges(t, "SeBackupPrivilege", "SeRestorePrivilege")
	if aside, err := MoveInstallDirAside(denied); err != nil || aside != "" {
		t.Fatalf("a folder closed to Administrators: aside %q, %v", aside, err)
	}
	if objectID(t, denied) == was {
		t.Error("a folder closed to Administrators wasn't made anew")
	}

	// Gone meanwhile: made anew, closed from its making.
	gone := filepath.Join(base, "Gone")
	if aside, err := MoveInstallDirAside(gone); err != nil || aside != "" {
		t.Fatalf("a folder that isn't there: aside %q, %v", aside, err)
	}
	if sd := dacl(t, gone); !strings.Contains(sd, "(A;OICI;FA;;;SY)") || strings.Contains(sd, ";AU)") {
		t.Errorf("made anew as %s", sd)
	}
	// Made by another program as WatchMyMedia makes it: gone, then moved.
	moveAsideRemaking = func(dir string) { _ = os.Mkdir(dir, 0o700) }
	t.Cleanup(func() { moveAsideRemaking = nil })
	beaten := filepath.Join(base, "Beaten")
	_, err = MoveInstallDirAside(beaten)
	refusedFor(t, err, beaten, "was made by another program as WatchMyMedia made it anew")
	kept := folderIn(t, base, "Kept", "WatchMyMedia.exe")
	aside, err := MoveInstallDirAside(kept)
	refusedFor(t, err, kept, "was made by another program as WatchMyMedia made it anew")
	if aside != kept+" (old)" || !strings.HasSuffix(err.Error(), " The folder that was there is kept aside as "+kept+" (old).") {
		t.Errorf("the folder kept aside isn't named: %q, %v", aside, err)
	}
	if _, err := os.Stat(filepath.Join(aside, "WatchMyMedia.exe")); err != nil {
		t.Error(err)
	}
	// Or that can't be made, for another reason: the folder it goes in went.
	parent := folderIn(t, base, "Parent")
	moveAsideRemaking = func(dir string) { _ = os.Remove(filepath.Dir(dir)) }
	unmade := filepath.Join(parent, "WatchMyMedia")
	_, err = MoveInstallDirAside(unmade)
	refusedFor(t, err, unmade, "couldn't be made anew (The system cannot find the path specified)")
	moveAsideRemaking = nil
}

// After an install, a folder it kept aside is removed only when it is the
// one it moved there, plain and an administrator's, in a place it may be;
// otherwise it is left as it is, saying why. What it couldn't remove is
// named once, in words for after a good install.
func TestAnOldFolderIsRemovedOnlyWhenItIsTheOneMovedAside(t *testing.T) {
	elevated(t)
	base := closedBase(t)
	says := func(err error, want string) {
		t.Helper()
		if err == nil || err.Error() != want {
			t.Errorf("got %v\nwant %s", err, want)
		}
	}
	kept := func(aside, why string) string {
		return aside + ", which an earlier WatchMyMedia was installed in, is kept: " + why + ". Delete it when you like."
	}
	stays := func(p string) {
		t.Helper()
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}

	notes := folderIn(t, base, "Notes", "WatchMyMedia.exe")
	says(RemoveOldInstallDir(notes), notes+" isn't a folder WatchMyMedia moved aside, so it was left as it is.")
	stays(filepath.Join(notes, "WatchMyMedia.exe"))

	apps := folderIn(t, base, "Apps")
	under := folderIn(t, apps, "WatchMyMedia (old)", "WatchMyMedia.exe")
	protect(t, apps, openToUsers)
	says(RemoveOldInstallDir(under), kept(under, apps+" lets the PC's users rename it, or the folders in it"))
	stays(filepath.Join(under, "WatchMyMedia.exe"))
	protect(t, apps, closedToUsers)

	if err := RemoveOldInstallDir(filepath.Join(base, "Gone (old)")); err != nil {
		t.Errorf("a folder already gone: %v", err)
	}

	target := folderIn(t, base, "Target", "WatchMyMedia.exe")
	link := filepath.Join(base, "Link (old)")
	junction(t, link, target)
	says(RemoveOldInstallDir(link), link+" is a link to another place, not the folder WatchMyMedia moved aside, so it was left as it is.")
	stays(link)
	stays(filepath.Join(target, "WatchMyMedia.exe"))

	theirs := folderIn(t, base, "Theirs (old)", "WatchMyMedia.exe")
	ownedByUsers(t, theirs)
	says(RemoveOldInstallDir(theirs), theirs+" was made by another account, not the folder WatchMyMedia moved aside, so it was left as it is.")
	stays(filepath.Join(theirs, "WatchMyMedia.exe"))

	left := folderIn(t, base, "Left (old)", "WatchMyMedia.exe", "notes.txt")
	says(RemoveOldInstallDir(left), kept(left, "notes.txt stayed in it"))
	stays(filepath.Join(left, "notes.txt"))
	if _, err := os.Stat(filepath.Join(left, "WatchMyMedia.exe")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("WatchMyMedia's file stayed: %v", err)
	}

	// Windows' words end with a period, which isn't doubled.
	used := folderIn(t, base, "Used (old)", "WatchMyMedia.exe")
	name, _ := windows.UTF16PtrFromString(used)
	held, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = RemoveOldInstallDir(used)
	windows.CloseHandle(held)
	if err == nil || !strings.HasPrefix(err.Error(), used+", which an earlier WatchMyMedia was installed in, is kept: ") ||
		!strings.HasSuffix(err.Error(), ". Delete it when you like.") || strings.Contains(err.Error(), "..") {
		t.Errorf("held open: %v", err)
	}
	stays(filepath.Join(used, "WatchMyMedia.exe"))

	// Closed even to Administrators: removed all the same.
	denied := folderIn(t, base, "Denied (old)")
	deniedToUs(t, denied)
	dropPrivileges(t, "SeBackupPrivilege", "SeRestorePrivilege")
	if err := RemoveOldInstallDir(denied); err != nil {
		t.Errorf("a folder closed to Administrators: %v", err)
	}
	if _, err := os.Stat(denied); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder closed to Administrators stayed: %v", err)
	}
}

// WatchMyMedia installed under a folder the PC's users could rename is
// told to install where it may and delete the old folder, which the
// installer then moves it from; a folder with nothing in it yet is told to
// install elsewhere.
func TestAnInstallUnderAFolderThePCsUsersCouldRenameIsToldToMove(t *testing.T) {
	elevated(t)
	base := closedBase(t)
	tools := folderIn(t, base, "Tools")
	dir := filepath.Join(tools, "WatchMyMedia")
	if err := SecureInstallDir(dir); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "WatchMyMedia.exe")
	if err := os.WriteFile(exe, []byte("the app"), 0o600); err != nil {
		t.Fatal(err)
	}
	protect(t, tools, openToUsers)
	want := tools + " lets the PC's users rename it, or the folders in it, so WatchMyMedia won't keep its files there." +
		" Install WatchMyMedia in Program Files, or in a new folder at the top of a drive, then delete " + dir + "."
	for _, err := range []error{SecureInstallDir(dir), CheckInstallDir(dir), installDirClosed(exe)} {
		if err == nil || err.Error() != want {
			t.Errorf("got %v\nwant %s", err, want)
		}
	}
	notOurs(t, SecureInstallDir(filepath.Join(tools, "New")), tools, fixInstall)
	protect(t, tools, closedToUsers)
	if err := CheckInstallDir(dir); err != nil {
		t.Errorf("closed again: %v", err)
	}
}

// Only the top of a drive on this PC is one no one can rename. A drive
// made from a folder (subst) is that folder, which a grant to delete it
// renames, as it would anywhere else.
func TestOnlyADrivesOwnTopIsOneNoOneCanRename(t *testing.T) {
	elevated(t)
	top := os.Getenv("SystemDrive") + `\`
	h, err := openNoFollow(top, windows.READ_CONTROL)
	if err != nil {
		t.Fatal(err)
	}
	if !volumeTop(h, top) {
		t.Errorf("%s isn't taken for a drive's top", top)
	}
	windows.CloseHandle(h)

	base := closedBase(t)
	folder := folderIn(t, base, "Drive")
	protect(t, folder, "O:BA"+openToUsers)
	letter := ""
	drives, err := windows.GetLogicalDrives()
	if err != nil {
		t.Fatal(err)
	}
	for c := 'W'; c >= 'H'; c-- {
		if drives&(1<<(c-'A')) == 0 {
			letter = string(c) + ":"
			break
		}
	}
	if letter == "" {
		t.Fatal("no drive letter is free")
	}
	if out, err := exec.Command("subst", letter, folder).CombinedOutput(); err != nil {
		t.Fatalf("subst: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("subst", letter, "/D").Run() })
	made := letter + `\`
	h, err = openNoFollow(made, windows.READ_CONTROL)
	if err != nil {
		t.Fatal(err)
	}
	if volumeTop(h, made) {
		t.Errorf("%s, made from %s, is taken for a drive's top", made, folder)
	}
	windows.CloseHandle(h)
	refusedFor(t, aboveClosed(filepath.Join(made, "WatchMyMedia")), made, "lets the PC's users rename it, or the folders in it")
}
