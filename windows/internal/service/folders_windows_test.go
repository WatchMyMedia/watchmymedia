package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/worker"
)

func me(t *testing.T) *windows.SID {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Sid
}

// elevated: the folders' owner is Administrators, which only an elevated
// administrator may set, as the installer and the update task are.
func elevated(t *testing.T) {
	t.Helper()
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs an elevated administrator, as CI's runner is")
	}
}

// closedBase is a folder at the top of the system drive that only SYSTEM
// and Administrators may change, as every folder above an install folder
// must be (aboveClosed). A test's own temporary folder is in the runner's
// profile, which the runner's account owns.
func closedBase(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp(os.Getenv("SystemDrive")+`\`, "WatchMyMedia test ")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	protect(t, base, "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)")
	return base
}

// protect gives p sddl's owner, when it names one, and its DACL alone.
func protect(t *testing.T, p, sddl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, _ := sd.Owner()
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if owner != nil {
		info |= windows.OWNER_SECURITY_INFORMATION
	}
	if err := windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, info, owner, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

// refusedFor: err refuses p, for why.
func refusedFor(t *testing.T, err error, p, why string) {
	t.Helper()
	var n *NotOursError
	if !errors.As(err, &n) || !strings.EqualFold(n.Dir, p) || n.Why != why {
		t.Errorf("want %s refused because it %s, got %v", p, why, err)
	}
}

func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
}

func dacl(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

// toldToMove: err refuses p, above dir, where WatchMyMedia is installed,
// and says how to move it.
func toldToMove(t *testing.T, err error, p, dir string) {
	t.Helper()
	var n *NotOursError
	if !errors.As(err, &n) || !strings.EqualFold(n.Dir, p) || n.Fix != fixMove(dir) {
		t.Fatalf("want %s refused, with how to move %s, got %v", p, dir, err)
	}
	if !strings.HasSuffix(n.Error(), " so WatchMyMedia won't keep its files there. Install WatchMyMedia in Program Files, or in a new folder at the top of a drive, then delete "+dir+".") {
		t.Errorf("the message doesn't say how to move the install: %s", n.Error())
	}
}

func notOurs(t *testing.T, err error, dir, fix string) {
	t.Helper()
	var n *NotOursError
	if !errors.As(err, &n) || !strings.EqualFold(n.Dir, dir) || n.Fix != fix {
		t.Fatalf("want %s refused, got %v", dir, err)
	}
	if !strings.HasPrefix(n.Error(), dir+" ") || !strings.Contains(n.Error(), "then try again.") {
		t.Errorf("the message names neither the folder nor the fix: %s", n.Error())
	}
}

// A folder is made with its permissions in the call that makes it, owned
// by Administrators; one already there is taken when it is a plain folder
// SYSTEM, Administrators or the service's account owns, with what is in
// it.
func TestAFolderIsMadeWithItsPermissionsOrTakenWhenOurs(t *testing.T) {
	elevated(t)
	sid := me(t)
	dir := filepath.Join(t.TempDir(), "WatchMyMedia Worker")
	if err := secureDir(dir, folderSDDL(sid, usersList), sid); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if owner, _, err := sd.Owner(); err != nil || !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		t.Errorf("owned by %v", owner)
	}
	if got := sd.String(); !strings.Contains(got, "D:P") || !strings.Contains(got, "(A;;0x100081;;;BU)") {
		t.Errorf("made with %s", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "machine-id"), []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := secureDir(dir, folderSDDL(sid, usersList), sid); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "machine-id")); err != nil {
		t.Errorf("a folder of ours lost what was in it: %v", err)
	}
}

// Anything else in a folder's place is refused, named, and left as it was:
// a file, a link (the worker's Key or Logs made a junction to another
// folder, which keeps its permissions), and a folder another account made,
// which could still change who may open it.
func TestAFolderSomeoneElseMadeIsRefused(t *testing.T) {
	elevated(t)
	sid := me(t)
	root := t.TempDir()

	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	notOurs(t, secureDir(file, folderSDDL(sid, ""), sid), file, fixDelete)
	if fi, err := os.Lstat(file); err != nil || fi.IsDir() {
		t.Errorf("the file was changed: %v", err)
	}

	for _, name := range []string{"Key", "Logs"} {
		t.Run(name+" as a junction", func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "WatchMyMedia Worker")
			if err := workerFolders(dir, sid); err != nil {
				t.Fatal(err)
			}
			elsewhere := t.TempDir()
			before := dacl(t, elsewhere)
			sub := filepath.Join(dir, name)
			if err := os.Remove(sub); err != nil {
				t.Fatal(err)
			}
			junction(t, sub, elsewhere)
			notOurs(t, workerFolders(dir, sid), sub, fixDelete)
			if after := dacl(t, elsewhere); after != before {
				t.Errorf("the folder the link points to was changed: %s, was %s", after, before)
			}
		})
	}

	// Users, the group every user of the PC is in, as its owner: a
	// standard user who made it first.
	theirs := filepath.Join(root, "theirs")
	if err := os.Mkdir(theirs, 0o700); err != nil {
		t.Fatal(err)
	}
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	enablePrivileges("SeRestorePrivilege")
	if err := windows.SetNamedSecurityInfo(theirs, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, users, nil, nil, nil); err != nil {
		t.Fatalf("make Users its owner: %v", err)
	}
	before := dacl(t, theirs)
	notOurs(t, secureDir(theirs, folderSDDL(sid, ""), sid), theirs, fixOwner)
	if after := dacl(t, theirs); after != before {
		t.Errorf("a folder someone else made was changed: %s, was %s", after, before)
	}
}

// SYSTEM follows the service's update.json to any version, so it reads it
// only from a folder, and a file, that nobody but SYSTEM, Administrators
// and the service's account can have written: not one a standard user
// made first, may write in or may change who opens, nor a link.
func TestTheServicesAskIsReadOnlyWhereNoOneElseWrites(t *testing.T) {
	elevated(t)
	sid := me(t)
	enablePrivileges("SeRestorePrivilege")
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	set := func(t *testing.T, path, sddl string) {
		t.Helper()
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			t.Fatal(err)
		}
		d, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, d, nil); err != nil {
			t.Fatal(err)
		}
	}
	ours := func(t *testing.T) (dir, file string) {
		t.Helper()
		dir = filepath.Join(t.TempDir(), "WatchMyMedia Worker")
		if err := secureDir(dir, folderSDDL(sid, usersList), sid); err != nil {
			t.Fatal(err)
		}
		file = filepath.Join(dir, UpdateFile)
		if err := os.WriteFile(file, []byte(`{"version": "3.3.1"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if v, err := serviceAsk(dir, sid); err != nil || v != "3.3.1" {
			t.Fatalf("its own ask: %q %v", v, err)
		}
		return dir, file
	}
	refused := func(t *testing.T, dir string) {
		t.Helper()
		var n *NotOursError
		if v, err := serviceAsk(dir, sid); !errors.As(err, &n) || v != "" {
			t.Errorf("read %q (%v)", v, err)
		}
	}

	t.Run("the PC's users may change the file", func(t *testing.T) {
		dir, file := ours(t)
		set(t, file, "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x12019f;;;BU)")
		refused(t, dir)
	})
	t.Run("the PC's users may add to the folder", func(t *testing.T) {
		dir, _ := ours(t)
		set(t, dir, "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;;0x100083;;;BU)")
		refused(t, dir)
	})
	t.Run("a standard user owns the file", func(t *testing.T) {
		dir, file := ours(t)
		if err := windows.SetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, users, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		refused(t, dir)
	})
	t.Run("a standard user made the folder first", func(t *testing.T) {
		dir, _ := ours(t)
		if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, users, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		refused(t, dir)
	})
	t.Run("a link in the folder's place", func(t *testing.T) {
		theirs, _ := ours(t)
		link := filepath.Join(t.TempDir(), "WatchMyMedia Worker")
		junction(t, link, theirs)
		refused(t, link)
	})
	t.Run("nothing asked", func(t *testing.T) {
		dir, file := ours(t)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if _, err := serviceAsk(dir, sid); !gone(err) {
			t.Errorf("no file: %v", err)
		}
		if _, err := serviceAsk(filepath.Join(dir, "none"), sid); !gone(err) {
			t.Errorf("no folder: %v", err)
		}
	})
}

// Removing a folder removes the links in it, and the link it is, never
// what they point to.
func TestRemovingAFolderLeavesWhatItsLinksPointTo(t *testing.T) {
	elevated(t)
	elsewhere := t.TempDir()
	precious := filepath.Join(elsewhere, "precious")
	if err := os.WriteFile(precious, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "WatchMyMedia Worker")
	if err := os.MkdirAll(filepath.Join(dir, "Logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(dir, "Key"), elsewhere)
	if err := forceRemoveAll(dir, "Logs"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(precious); err != nil {
		t.Fatalf("removed what a link in it pointed to: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Logs")); err != nil {
		t.Errorf("Logs went: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "Key")); !os.IsNotExist(err) {
		t.Errorf("the link stayed: %v", err)
	}

	link := filepath.Join(t.TempDir(), "WatchMyMedia Worker Update")
	junction(t, link, elsewhere)
	if err := forceRemoveAll(link, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(precious); err != nil {
		t.Fatalf("removed what the folder, a link, pointed to: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Errorf("the link stayed: %v", err)
	}
}

// A folder WatchMyMedia is installed in elsewhere than Program Files takes
// C:\'s grant to every user to change it: the installer closes it, and
// inheritedOnly: path's DACL is there, not NULL, and has only what its
// folder passes down.
func inheritedOnly(t *testing.T, path string) {
	t.Helper()
	// Read from the ACL itself: Windows may give a new file's owner and
	// group with its DACL however it is asked.
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		t.Fatalf("%s has the DACL %s: %v", path, sd, err)
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			t.Fatal(err)
		}
		if ace.Header.AceFlags&windows.INHERITED_ACE == 0 {
			t.Errorf("%s has an entry of its own, entry %d in %s", path, i, sd)
		}
	}
}

// Windows makes no ACL from no entries (SetEntriesInAcl answers a NULL
// one, which ACLFromEntries then reads), and a NULL DACL lets everyone in:
// the empty DACL is made from SDDL, and nothing is given a nil one.
func TestAFileIsNeverGivenANullDACL(t *testing.T) {
	empty, err := emptyACL()
	if err != nil || empty == nil || empty.AceCount != 0 {
		t.Fatalf("the empty DACL: %v %v", empty, err)
	}
	p := filepath.Join(t.TempDir(), "WatchMyMedia.exe")
	if err := os.WriteFile(p, []byte("the app"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := dacl(t, p)
	h, err := openNoFollow(p, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if inheritOne(h, p, nil) == nil {
		t.Error("gave a file a nil DACL")
	}
	if after := dacl(t, p); after != before {
		t.Errorf("the file's DACL changed: %s, was %s", after, before)
	}
}

// SYSTEM won't run the app from a folder the PC's users could change, and
// the installer never closes one in place: it moves it aside, and installs
// in a new one, closed from its making.
func TestAnInstallFolderIsClosedToThePCsUsers(t *testing.T) {
	elevated(t)
	dir := filepath.Join(closedBase(t), "WatchMyMedia")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "WatchMyMedia.exe")
	if err := os.WriteFile(exe, []byte("the app"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The installer runs as Administrators, who own what it makes.
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, exe} {
		if err := windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, admins, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	// As C:\ grants, to a folder made in it: Authenticated Users may change it.
	open, err := windows.SecurityDescriptorFromString("D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;AU)")
	if err != nil {
		t.Fatal(err)
	}
	openDACL, _, _ := open.DACL()
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, openDACL, nil); err != nil {
		t.Fatal(err)
	}
	notOurs(t, installDirClosed(exe), dir, fixInstall)

	before := dacl(t, dir)
	if err := SecureInstallDir(dir); !errors.Is(err, ErrOpenInstallDir) {
		t.Fatalf("a folder the PC's users could change: %v", err)
	}
	if after := dacl(t, dir); after != before {
		t.Errorf("closed in place: %s, was %s", after, before)
	}
	if aside, err := MoveInstallDirAside(dir); err != nil || aside != dir+" (old)" {
		t.Fatalf("moved aside to %q: %v", aside, err)
	}
	if err := os.WriteFile(exe, []byte("the app, new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installDirClosed(exe); err != nil {
		t.Errorf("still open: %v; %s, %s", err, dacl(t, dir), dacl(t, exe))
	}
	inheritedOnly(t, exe)
	// Closed already, it is checked and closed again, as before.
	if err := SecureInstallDir(dir); err != nil {
		t.Fatal(err)
	}

	// A link in it, or a file another account made, is refused and kept.
	elsewhere := t.TempDir()
	link := filepath.Join(dir, "ffmpeg.exe")
	junction(t, link, elsewhere)
	before = dacl(t, elsewhere)
	notOurs(t, SecureInstallDir(dir), link, fixInstall)
	if after := dacl(t, elsewhere); after != before {
		t.Errorf("what the link points to was changed: %s, was %s", after, before)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	enablePrivileges("SeRestorePrivilege")
	if err := windows.SetNamedSecurityInfo(exe, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, users, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	notOurs(t, SecureInstallDir(dir), exe, fixInstall)
}

// objectID is which file or folder p is, whatever its name.
func objectID(t *testing.T, p string) [3]uint32 {
	t.Helper()
	h, err := openNoFollow(p, windows.READ_CONTROL)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		t.Fatal(err)
	}
	return [3]uint32{info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow}
}

// mapToWrite maps p to write and closes its handles, as a program of one
// of the PC's users could have before an install: the view outlasts any
// change of permissions, and writes the file whatever they say.
func mapToWrite(t *testing.T, p string, size int) []byte {
	t.Helper()
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	m, err := windows.CreateFileMapping(h, nil, windows.PAGE_READWRITE, 0, 0, nil)
	windows.CloseHandle(h)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := windows.MapViewOfFile(m, windows.FILE_MAP_WRITE, 0, 0, 0)
	windows.CloseHandle(m)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.UnmapViewOfFile(addr) })
	return unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&addr))), size)
}

// A folder the PC's users could change goes aside whole, through the
// handle it was checked by, and a new one takes its place: nothing anyone
// opened in the old one, such as a file mapped to write, reaches the new.
// One held open stays, unchanged, and the refusal says to restart the PC.
// What was aside is removed once the install is done, but for what isn't
// WatchMyMedia's, which it names; a link goes, never what it points to.
func TestAnOpenInstallFolderGoesAsideWithWhatWasOpenInIt(t *testing.T) {
	elevated(t)
	base := closedBase(t)
	const open = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;AU)"
	dir := filepath.Join(base, "WatchMyMedia")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"WatchMyMedia.exe", "uninstall.exe"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("the old "+n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	protect(t, dir, open)
	view := mapToWrite(t, filepath.Join(dir, "uninstall.exe"), len("the old uninstall.exe"))
	was := objectID(t, dir)

	// Held open, it stays as it was.
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	held, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = MoveInstallDirAside(dir)
	windows.CloseHandle(held)
	var inUse *InUseError
	if !errors.As(err, &inUse) || !strings.EqualFold(inUse.Dir, dir) || !strings.HasPrefix(err.Error(), dir+" ") ||
		!strings.HasSuffix(err.Error(), "Restart the PC, then run the installer again.") {
		t.Errorf("held open: %v", err)
	}
	if objectID(t, dir) != was {
		t.Fatal("a folder held open was moved")
	}

	if err := SecureInstallDir(dir); !errors.Is(err, ErrOpenInstallDir) {
		t.Fatalf("a folder the PC's users could change: %v", err)
	}
	aside, err := MoveInstallDirAside(dir)
	if err != nil || aside != dir+" (old)" {
		t.Fatalf("moved aside to %q: %v", aside, err)
	}
	if objectID(t, aside) != was || objectID(t, dir) == was {
		t.Error("the folder in its place isn't new")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("the new folder holds %v: %v", entries, err)
	}
	if got := dacl(t, dir); !strings.Contains(got, "(A;OICI;0x1200a9;;;BU)") || strings.Contains(got, ";;;AU)") {
		t.Errorf("made with %s", got)
	}
	copy(view, "written")
	if got, err := os.ReadFile(filepath.Join(aside, "uninstall.exe")); err != nil || !strings.HasPrefix(string(got), "written") {
		t.Errorf("the view doesn't write the file aside: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "uninstall.exe")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the new folder has the old file: %v", err)
	}

	// Again: the next name, as the first is taken.
	if err := os.WriteFile(filepath.Join(dir, "WatchMyMedia.exe"), []byte("the app"), 0o600); err != nil {
		t.Fatal(err)
	}
	protect(t, dir, open)
	if again, err := MoveInstallDirAside(dir); err != nil || again != dir+" (old 2)" {
		t.Errorf("moved aside again to %q: %v", again, err)
	}
	// An empty one goes: nothing to keep.
	empty := filepath.Join(base, "Empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	protect(t, empty, open)
	if aside, err := MoveInstallDirAside(empty); err != nil || aside != "" {
		t.Errorf("an empty folder was kept aside as %q: %v", aside, err)
	}
	if _, err := os.Stat(empty + " (old)"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an empty folder was kept: %v", err)
	}
	if _, err := os.Stat(empty); err != nil {
		t.Error(err)
	}

	// Once the install is done.
	elsewhere := filepath.Join(base, "Elsewhere")
	if err := os.Mkdir(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(elsewhere, "keep.txt")
	if err := os.WriteFile(kept, []byte("someone's"), 0o600); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(aside, "ffmpeg.exe"), elsewhere)
	if err := os.WriteFile(filepath.Join(aside, "notes.txt"), []byte("someone's"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The file still mapped may stay too.
	if err := RemoveOldInstallDir(aside); err == nil || !strings.Contains(err.Error(), "notes.txt") || !strings.Contains(err.Error(), "stayed in it") {
		t.Errorf("what isn't WatchMyMedia's: %v", err)
	}
	for _, n := range []string{"WatchMyMedia.exe", "ffmpeg.exe"} {
		if _, err := os.Lstat(filepath.Join(aside, n)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s stayed: %v", n, err)
		}
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("what a link pointed to was removed: %v", err)
	}
	if err := os.Remove(filepath.Join(aside, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	// The view goes as the program that mapped it ends.
	if err := windows.UnmapViewOfFile(uintptr(unsafe.Pointer(&view[0]))); err != nil {
		t.Fatal(err)
	}
	if err := RemoveOldInstallDir(aside); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(aside); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder aside stayed: %v", err)
	}
	if err := RemoveOldInstallDir(dir); err == nil || err.Error() != dir+" isn't a folder WatchMyMedia moved aside, so it was left as it is." {
		t.Errorf("removed a folder it didn't move aside: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("a folder it didn't move aside went: %v", err)
	}
}

// The folders above an install folder, up to its drive, are closed too:
// a standard user who could rename one could put a folder of their own in
// its place, with their program where WatchMyMedia's was.
func TestTheFoldersAboveAnInstallFolderAreClosedToo(t *testing.T) {
	elevated(t)
	base := closedBase(t)
	apps := filepath.Join(base, "Apps")
	if err := os.Mkdir(apps, 0o700); err != nil {
		t.Fatal(err)
	}
	closed := "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"
	protect(t, apps, closed)
	dir := filepath.Join(apps, "WatchMyMedia")
	if err := SecureInstallDir(dir); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "WatchMyMedia.exe")
	if err := os.WriteFile(exe, []byte("the app"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installDirClosed(exe); err != nil {
		t.Fatal(err)
	}
	// As a folder made at the top of a drive gets: Authenticated Users may
	// change it, and so rename it.
	protect(t, apps, "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;AU)")
	toldToMove(t, installDirClosed(exe), apps, dir)
	toldToMove(t, SecureInstallDir(dir), apps, dir)
	notOurs(t, SecureInstallDir(filepath.Join(apps, "New")), apps, fixInstall)
	if _, err := os.Stat(filepath.Join(apps, "New")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("made a folder under one the PC's users may rename: %v", err)
	}
	// A grant to make folders in it, as a drive's top gives, renames nothing.
	protect(t, apps, "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;;0x4;;;AU)(A;OICIIO;0x1301bf;;;AU)")
	if err := installDirClosed(exe); err != nil {
		t.Errorf("a grant to make folders: %v", err)
	}
	protect(t, apps, closed)
	// Deleting what is in the folder above renames this one.
	protect(t, base, "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;;0x40;;;AU)")
	toldToMove(t, installDirClosed(exe), base, dir)
	protect(t, base, closed)
	// One another account owns, though it grants nothing.
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	enablePrivileges("SeRestorePrivilege")
	if err := windows.SetNamedSecurityInfo(apps, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, users, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	refusedFor(t, installDirClosed(exe), apps, "is another account's, which could rename the folders in it")
	protect(t, apps, closed)
	// A folder that isn't there is named, with what to do.
	missing := filepath.Join(base, "Missing")
	notOurs(t, SecureInstallDir(filepath.Join(missing, "WatchMyMedia")), missing, fixInstall)
	refusedFor(t, SecureInstallDir(filepath.Join(missing, "WatchMyMedia")), missing, "doesn't exist")
	// A link above it.
	linked := filepath.Join(base, "Linked")
	junction(t, linked, apps)
	toldToMove(t, installDirClosed(filepath.Join(linked, "WatchMyMedia", "WatchMyMedia.exe")), linked, filepath.Join(linked, "WatchMyMedia"))
	if err := installDirClosed(exe); err != nil {
		t.Error(err)
	}
}

// What a folder above an install folder may grant, by its permissions:
// nothing that renames it or what is in it, or that gives anyone that
// right. A drive's top can't be renamed or deleted, so there DELETE is no
// such right, as Windows 11 grants it to every signed-in user (Modify) on
// every drive it formats; deleting what is in the top still is.
func TestWhatAFolderAboveAnInstallFolderMayGrant(t *testing.T) {
	const closed = "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"
	const formatted = "O:BAD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)"
	const renameIt, renameIn = "lets the PC's users rename it, or the folders in it", "lets the PC's users rename the folders in it"
	for _, c := range []struct {
		sddl string
		top  bool
		why  string
	}{
		{closed, false, ""},
		{closed, true, ""},
		{formatted, true, ""},
		{formatted, false, renameIt},
		{closed + "(A;;0x40;;;AU)", true, renameIn},
		{closed + "(A;;0x40;;;AU)", false, renameIt},
		{closed + "(A;;WD;;;AU)", true, renameIn},
		{closed + "(A;;WO;;;AU)", true, renameIn},
		{closed + "(A;;GA;;;AU)", true, renameIn},
		{closed + "(A;;WD;;;AU)", false, renameIt},
		{closed + "(A;;WO;;;AU)", false, renameIt},
		{closed + "(A;;GA;;;AU)", false, renameIt},
		{"O:BU" + closed[len("O:BA"):], true, "is another account's, which could rename the folders in it"},
	} {
		sd, err := windows.SecurityDescriptorFromString(c.sddl)
		if err != nil {
			t.Fatal(err)
		}
		if why, err := aboveWhy(sd, c.top); err != nil || why != c.why {
			t.Errorf("%s (top %v): %q, %v; want %q", c.sddl, c.top, why, err, c.why)
		}
	}
}

// A whole drive and Windows' own folders are never closed: their
// permissions are what everything else on the PC goes by. Only checked,
// never handed to SecureInstallDir, which would change them if it were
// wrong.
func TestWindowsOwnFoldersAreNeverInstalledIn(t *testing.T) {
	var refused []string
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Windows, windows.FOLDERID_System, windows.FOLDERID_ProgramFiles,
		windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramData, windows.FOLDERID_UserProfiles} {
		p, err := windows.KnownFolderPath(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		refused = append(refused, p, strings.ToUpper(p), p+`\`)
	}
	sys := os.Getenv("SystemDrive")
	refused = append(refused, sys, sys+`\`, `\\server\share`, `WatchMyMedia`, filepath.Join(os.Getenv("SystemRoot"), "Temp", "WatchMyMedia"))
	for _, p := range refused {
		if why := systemFolder(filepath.Clean(p)); why == "" {
			t.Errorf("%s may be installed in", p)
		}
	}
	pf, _ := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	for _, p := range []string{filepath.Join(pf, "WatchMyMedia"), sys + `\WatchMyMedia`, filepath.Join(t.TempDir(), "WatchMyMedia")} {
		if why := systemFolder(p); why != "" {
			t.Errorf("%s %s", p, why)
		}
	}
}

// An install folder is closed only when it is WatchMyMedia's: new, empty,
// or holding only what the installer puts there with WatchMyMedia.exe
// among it. Anything else is refused before anything changes: the folder
// and every file in it keep the permissions they had.
func TestAnInstallFolderIsCheckedWholeBeforeItIsClosed(t *testing.T) {
	elevated(t)
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		t.Fatal(err)
	}
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	enablePrivileges("SeRestorePrivilege")
	own := func(t *testing.T, p string, by *windows.SID) {
		t.Helper()
		if err := windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, by, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	// folder makes a folder the installer's account owns, with files in it,
	// each the installer's unless named in theirs.
	folder := func(t *testing.T, names []string, theirs ...string) string {
		t.Helper()
		dir := filepath.Join(closedBase(t), "WatchMyMedia")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		own(t, dir, admins)
		for _, n := range names {
			p := filepath.Join(dir, n)
			if strings.HasSuffix(n, `\`) {
				if err := os.Mkdir(p, 0o700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(p, []byte(n), 0o600); err != nil {
				t.Fatal(err)
			}
			own(t, p, admins)
		}
		for _, n := range theirs {
			own(t, filepath.Join(dir, n), users)
		}
		return dir
	}
	refuse := func(t *testing.T, dir, refused string) {
		t.Helper()
		before := map[string]string{dir: dacl(t, dir)}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			before[p] = dacl(t, p)
		}
		notOurs(t, SecureInstallDir(dir), refused, fixInstall)
		for p, was := range before {
			if now := dacl(t, p); now != was {
				t.Errorf("%s was changed before the refusal: %s, was %s", p, now, was)
			}
		}
	}

	t.Run("another program's file beside WatchMyMedia's", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "notes.txt"})
		refuse(t, dir, filepath.Join(dir, "notes.txt"))
	})
	// Until the folder is closed, the PC's users may add to it: a file
	// checked can't be renamed away and another put in its place, and one
	// added meanwhile is refused.
	t.Run("a file added while it closes", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "uninstall.exe"})
		var renamed error
		secureInstallClosing = func(dir string) {
			renamed = os.Rename(filepath.Join(dir, "uninstall.exe"), filepath.Join(dir, "away.exe"))
			if err := os.WriteFile(filepath.Join(dir, "ffmpeg-helper.dll"), []byte("theirs"), 0o600); err != nil {
				t.Error(err)
			}
		}
		defer func() { secureInstallClosing = nil }()
		err := SecureInstallDir(dir)
		if renamed == nil {
			t.Error("a file it checked was renamed away while the folder closed")
		}
		notOurs(t, err, filepath.Join(dir, "ffmpeg-helper.dll"), fixInstall)
	})
	// A file someone has open to write is never held, and none is opened
	// so while it is: they could write it after the folder closed.
	t.Run("a file open to write before it closes", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "uninstall.exe"})
		f, err := os.OpenFile(filepath.Join(dir, "uninstall.exe"), os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		notOurs(t, SecureInstallDir(dir), filepath.Join(dir, "uninstall.exe"), fixOpen)
	})
	t.Run("a file opened to write while it closes", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "uninstall.exe"})
		var opened error
		secureInstallClosing = func(dir string) {
			f, err := os.OpenFile(filepath.Join(dir, "uninstall.exe"), os.O_WRONLY, 0)
			if opened = err; err == nil {
				f.Close()
			}
		}
		defer func() { secureInstallClosing = nil }()
		if err := SecureInstallDir(dir); err != nil || opened == nil {
			t.Errorf("a file it held was opened to write: %v, %v", err, opened)
		}
	})
	t.Run("the folder renamed while it closes", func(t *testing.T) {
		dir := folder(t, nil)
		var renamed error
		secureInstallClosing = func(dir string) { renamed = os.Rename(dir, dir+" away") }
		defer func() { secureInstallClosing = nil }()
		if err := SecureInstallDir(dir); err != nil || renamed == nil {
			t.Errorf("the folder was renamed away while it closed: %v, %v", err, renamed)
		}
	})
	// SYSTEM runs nothing from a closed folder that holds anything else,
	// or a file someone else made, whenever it came.
	t.Run("anything else in a closed folder", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "ffmpeg.exe"})
		if err := SecureInstallDir(dir); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, "WatchMyMedia.exe")
		if err := installDirClosed(exe); err != nil {
			t.Fatal(err)
		}
		extra := filepath.Join(dir, "avcodec-61.dll")
		if err := os.WriteFile(extra, []byte("theirs"), 0o600); err != nil {
			t.Fatal(err)
		}
		notOurs(t, installDirClosed(exe), extra, fixInstall)
		if err := os.Remove(extra); err != nil {
			t.Fatal(err)
		}
		own(t, filepath.Join(dir, "ffmpeg.exe"), users)
		notOurs(t, installDirClosed(exe), filepath.Join(dir, "ffmpeg.exe"), fixInstall)
	})
	// Nor from one holding, under an installed file's name, what an
	// administrator made but isn't a plain file: its permissions say
	// nothing of what it is.
	t.Run("what isn't a plain file in a closed folder", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe"})
		if err := SecureInstallDir(dir); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, "WatchMyMedia.exe")
		elsewhere := filepath.Join(filepath.Dir(dir), "elsewhere.exe")
		if err := os.WriteFile(elsewhere, []byte("elsewhere"), 0o600); err != nil {
			t.Fatal(err)
		}
		probe := filepath.Join(dir, "ffprobe.exe")
		if err := os.Link(elsewhere, probe); err != nil {
			t.Fatal(err)
		}
		refusedFor(t, installDirClosed(exe), probe, "is also a file somewhere else")
		if err := os.Remove(probe); err != nil {
			t.Fatal(err)
		}
		ffmpeg := filepath.Join(dir, "ffmpeg.exe")
		if err := os.Mkdir(ffmpeg, 0o700); err != nil {
			t.Fatal(err)
		}
		refusedFor(t, installDirClosed(exe), ffmpeg, "is a folder, which WatchMyMedia doesn't install")
		if err := os.Remove(ffmpeg); err != nil {
			t.Fatal(err)
		}
		junction(t, ffmpeg, filepath.Dir(dir))
		refusedFor(t, installDirClosed(exe), ffmpeg, "is a link to somewhere else")
		if err := os.Remove(ffmpeg); err != nil {
			t.Fatal(err)
		}
		if err := installDirClosed(exe); err != nil {
			t.Error(err)
		}
	})
	t.Run("a folder in it", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", `ffmpeg.exe\`})
		refuse(t, dir, filepath.Join(dir, "ffmpeg.exe"))
	})
	t.Run("another program's folder, with a name WatchMyMedia uses", func(t *testing.T) {
		dir := folder(t, []string{"VERSION"})
		refuse(t, dir, dir)
	})
	// One the PC's users could change, in a folder they couldn't, is never
	// closed in place either.
	t.Run("a file the PC's users could change", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "uninstall.exe"})
		protect(t, filepath.Join(dir, "uninstall.exe"), "D:PAI(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1301bf;;;AU)")
		before := dacl(t, dir)
		if err := SecureInstallDir(dir); !errors.Is(err, ErrOpenInstallDir) {
			t.Errorf("closed in place: %v", err)
		}
		if after := dacl(t, dir); after != before {
			t.Errorf("the folder was changed: %s, was %s", after, before)
		}
	})
	t.Run("a file another account made, after WatchMyMedia's", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "ffmpeg.exe"}, "ffmpeg.exe")
		refuse(t, dir, filepath.Join(dir, "ffmpeg.exe"))
	})
	t.Run("WatchMyMedia's install, with what an update moved aside", func(t *testing.T) {
		dir := folder(t, []string{"WatchMyMedia.exe", "WatchMyMedia.exe.old", "ffmpeg.exe", "VERSION", "uninstall.exe"})
		if err := SecureInstallDir(dir); err != nil {
			t.Fatal(err)
		}
		if err := installDirClosed(filepath.Join(dir, "WatchMyMedia.exe")); err != nil {
			t.Error(err)
		}
		inheritedOnly(t, filepath.Join(dir, "WatchMyMedia.exe.old"))
	})
	t.Run("an empty folder", func(t *testing.T) {
		dir := folder(t, nil)
		if err := SecureInstallDir(dir); err != nil {
			t.Fatal(err)
		}
		if got := dacl(t, dir); !strings.Contains(got, "(A;OICI;0x1200a9;;;BU)") {
			t.Errorf("closed with %s", got)
		}
	})
	t.Run("a new folder", func(t *testing.T) {
		dir := filepath.Join(closedBase(t), "WatchMyMedia")
		if err := SecureInstallDir(dir); err != nil {
			t.Fatal(err)
		}
		if got := dacl(t, dir); !strings.Contains(got, "(A;OICI;0x1200a9;;;BU)") {
			t.Errorf("made with %s", got)
		}
	})
}

// The installer, as SYSTEM or an administrator, empties the /REASON= file
// it writes: it takes only installer-said.txt in the update folder, and
// only while that folder, and the file if it is there, are SYSTEM's and
// Administrators' alone.
func TestTheInstallerSaysWhyOnlyInTheUpdateFolder(t *testing.T) {
	elevated(t)
	work := filepath.Join(t.TempDir(), "WatchMyMedia Worker Update")
	if err := secureDir(work, updateDirSDDL); err != nil {
		t.Fatal(err)
	}
	said := filepath.Join(work, InstallerSaid)
	if err := reasonFileIn(work, said); err != nil {
		t.Fatalf("the update folder's: %v", err)
	}
	if err := reasonFileIn(work, strings.ToUpper(said)); err != nil {
		t.Errorf("in capitals: %v", err)
	}
	for _, p := range []string{filepath.Join(work, "other.txt"), filepath.Join(work, "..", InstallerSaid),
		filepath.Join(os.Getenv("SystemRoot"), "win.ini"), filepath.Join(t.TempDir(), InstallerSaid)} {
		if reasonFileIn(work, p) == nil {
			t.Errorf("took %s", p)
		}
	}
	// A link where the file goes is refused, as is a folder the PC's users
	// may change.
	elsewhere := t.TempDir()
	junction(t, said, elsewhere)
	if reasonFileIn(work, said) == nil {
		t.Error("took a link in the file's place")
	}
	if err := os.Remove(said); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;BU)")
	if err != nil {
		t.Fatal(err)
	}
	open, _, _ := sd.DACL()
	if err := windows.SetNamedSecurityInfo(work, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, open, nil); err != nil {
		t.Fatal(err)
	}
	if reasonFileIn(work, said) == nil {
		t.Error("took a folder the PC's users may change")
	}
}

// The service writes the server and the machine's id the tray carried
// through new files: a link left in a file's place is replaced, and the
// file it led to keeps what it held. What a tray can't have made is
// refused before anything is written.
func TestTheWorkersFilesAreWrittenNewAndCheckedFirst(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	dir, elsewhere := t.TempDir(), t.TempDir()
	for _, name := range []string{worker.FollowedFile, worker.MachineIDFile} {
		other := filepath.Join(elsewhere, name)
		if err := os.WriteFile(other, []byte("someone else's"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(other, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	server := []byte(`{"id":"srv-1","name":"Robin's server","address":"http://192.0.2.10:27587"}`)
	if err := workerFiles(dir, WorkerPrep{Server: server, MachineID: id}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{worker.FollowedFile: string(server), worker.MachineIDFile: id} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != want {
			t.Errorf("%s holds %q, %v", name, b, err)
		}
		if b, _ := os.ReadFile(filepath.Join(elsewhere, name)); string(b) != "someone else's" {
			t.Errorf("wrote %s through its link: %q", name, b)
		}
	}
	for _, prep := range []WorkerPrep{
		{Server: []byte("not JSON"), MachineID: id},
		{Server: server, MachineID: "machine-1"},
		{Server: server, MachineID: id + "\r\nnext"},
	} {
		empty := t.TempDir()
		if err := workerFiles(empty, prep); err == nil {
			t.Errorf("took %+v", prep)
		}
		if names, _ := os.ReadDir(empty); len(names) != 0 {
			t.Errorf("wrote %v for %+v", names, prep)
		}
	}
}

// A service's account is named by its SID, which Windows makes from the
// service's name: the same whether or not the service is there to look up.
func TestAServicesAccountIsKnownByItsName(t *testing.T) {
	looked, _, _, err := windows.LookupSID("", `NT SERVICE\TrustedInstaller`)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := serviceSID("TrustedInstaller"); err != nil || !got.Equals(looked) || got.String() != "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464" {
		t.Errorf("TrustedInstaller is %v, %v; Windows says %v", got, err, looked)
	}
	if trustedInstaller == nil || !trustedInstaller.Equals(looked) {
		t.Errorf("the install folder's checks trust %v as TrustedInstaller, not %v", trustedInstaller, looked)
	}
	a, _ := serviceSID("WatchMyMediaWorker")
	b, _ := serviceSID("watchmymediaworker")
	if a == nil || !a.Equals(b) {
		t.Error("a service's name is the same in any case")
	}
}

// Taking a file over to remove it never changes a file it is a hard link
// to: the two share their permissions.
func TestTakingOverNeverChangesAHardLinksOtherFile(t *testing.T) {
	elevated(t)
	elsewhere := filepath.Join(t.TempDir(), "system.dll")
	if err := os.WriteFile(elsewhere, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "worker.log")
	if err := os.Link(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	before := dacl(t, elsewhere)
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	takeOver(link, sd)
	if after := dacl(t, elsewhere); after != before {
		t.Errorf("taking over a hard link changed the file it shares: %s, was %s", after, before)
	}
	plain := filepath.Join(t.TempDir(), "plain.log")
	if err := os.WriteFile(plain, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	takeOver(plain, sd)
	if got := dacl(t, plain); !strings.Contains(got, "D:P") {
		t.Errorf("a plain file wasn't taken over: %s", got)
	}
}

// An uninstall or a switch back removes the worker's folders only when
// they are WatchMyMedia's: one a standard user made first at their name
// stays, with all in it.
func TestOnlyOurFoldersAreRemoved(t *testing.T) {
	elevated(t)
	enablePrivileges("SeRestorePrivilege")
	account := me(t)
	ours := filepath.Join(t.TempDir(), "WatchMyMedia Worker")
	if err := workerFolders(ours, account); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ours, "Logs", "worker.log"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeOurs(ours, "Logs", account); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ours, "Logs", "worker.log")); err != nil {
		t.Errorf("the logs kept went: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ours, "Key")); !os.IsNotExist(err) {
		t.Errorf("the key's folder stayed: %v", err)
	}
	if err := removeOurs(ours, "", account); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Errorf("our folder stayed: %v", err)
	}
	if err := removeOurs(ours, "", account); err != nil {
		t.Errorf("a folder already gone: %v", err)
	}

	theirs := filepath.Join(t.TempDir(), "WatchMyMedia Worker Update")
	if err := os.Mkdir(theirs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(theirs, "theirs.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(theirs, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, users, nil, nil, nil); err != nil {
		t.Fatalf("make Users its owner: %v", err)
	}
	notOurs(t, removeOurs(theirs, ""), theirs, fixOwner)
	if _, err := os.Stat(filepath.Join(theirs, "theirs.txt")); err != nil {
		t.Errorf("removed what was in a folder someone else made: %v", err)
	}
}

// A failure's reference names its step only with Windows' error number:
// a folder refused says what's wrong in words, and its reference is the
// time alone.
func TestAReferenceNamesAStepOnlyWithItsNumber(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&stepError{"StartService", windows.Errno(1053)}, "StartService, error 1053"},
		{windows.Errno(1072), "error 1072"},
		{&stepError{"CreateDirectory", &NotOursError{Dir: `C:\ProgramData\WatchMyMedia Worker`}}, ""},
		{errors.New("the worker service didn't start"), ""},
	} {
		if got := reference(c.err); got != c.want {
			t.Errorf("%v: %q, not %q", c.err, got, c.want)
		}
	}
}
