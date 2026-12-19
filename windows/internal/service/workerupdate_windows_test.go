package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A private folder has its permissions from the moment it is made; one
// that is ours is kept, with what is in it, and anything else at the path
// is replaced.
func TestAPrivateFolderIsMadeWithItsPermissionsOrKeptWhenOurs(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	me := user.User.Sid
	// No owner in it: only SYSTEM may make SYSTEM the owner, and only an
	// elevated administrator Administrators.
	sddl := "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + me.String() + ")(A;;0x100081;;;BU)"
	dacl := func(dir string) string {
		t.Helper()
		sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		return sd.String()
	}
	root := t.TempDir()

	dir := filepath.Join(root, "new")
	if err := privateDir(dir, sddl, me); err != nil {
		t.Fatal(err)
	}
	if got := dacl(dir); !strings.Contains(got, "D:P") || !strings.Contains(got, ";;;BU)") || !strings.Contains(got, me.String()) {
		t.Errorf("made with %s", got)
	}

	// A file where the folder goes is someone else's.
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(file, sddl, me); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(file); err != nil || !fi.IsDir() {
		t.Errorf("a file was left: %v", err)
	}

	// A folder of this account's, as the service's own is when it made it.
	kept := filepath.Join(root, "kept")
	if err := os.Mkdir(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "machine-id"), []byte("machine-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(kept, sddl, me); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(kept, "machine-id")); err != nil {
		t.Errorf("a folder that is ours lost what was in it: %v", err)
	}

	// Not an owner it trusts: the folder goes. An elevated administrator's
	// folders are Administrators', which it always trusts.
	sd, err := windows.GetNamedSecurityInfo(kept, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if owner, _, err := sd.Owner(); err != nil || ours(owner, nil) {
		t.Skip("this account's folders are Administrators'")
	}
	if err := privateDir(kept, sddl); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(kept, "machine-id")); !os.IsNotExist(err) {
		t.Errorf("a folder someone else made was kept: %v", err)
	}
}
