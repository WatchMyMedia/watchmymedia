package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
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
	if err := os.WriteFile(filepath.Join(dir, "machine-id"), []byte("machine-1\n"), 0o600); err != nil {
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
	got := dacl(t, path)
	_, aces, ok := strings.Cut(got, "(")
	if !strings.HasPrefix(got, "D:") || strings.Contains(got, "NO_ACCESS_CONTROL") || !ok {
		t.Fatalf("%s has the DACL %s", path, got)
	}
	for ace := range strings.SplitSeq(strings.TrimSuffix(aces, ")"), ")(") {
		if f := strings.Split(ace, ";"); len(f) < 2 || !strings.Contains(f[1], "ID") {
			t.Errorf("%s has an entry of its own: %s, in %s", path, ace, got)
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

// SYSTEM won't run the app from one still open.
func TestAnInstallFolderIsClosedToThePCsUsers(t *testing.T) {
	elevated(t)
	dir := filepath.Join(t.TempDir(), "WatchMyMedia")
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

	if err := SecureInstallDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := installDirClosed(exe); err != nil {
		t.Errorf("still open: %v; %s, %s", err, dacl(t, dir), dacl(t, exe))
	}
	inheritedOnly(t, exe)

	// A link in it, or a file another account made, is refused and kept.
	elsewhere := t.TempDir()
	link := filepath.Join(dir, "ffmpeg.exe")
	junction(t, link, elsewhere)
	before := dacl(t, elsewhere)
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
