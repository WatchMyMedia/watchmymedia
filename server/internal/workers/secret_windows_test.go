//go:build windows

package workers

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// The worker's folder is made with an access list of its own, which
// inherits nothing from above: in ProgramData a folder made the plain way
// lets every user add files. A folder that is there already and lets the
// PC's users write is refused, and the worker doesn't start.
func TestWorkerFolderOnWindows(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "Worker")
	if err := MakeFolder(dir); err != nil {
		t.Fatal(err)
	}
	if err := MakeFolder(dir); err != nil {
		t.Errorf("made again: %v", err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if control, _, err := sd.Control(); err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("the folder inherits its access list: %v %v", control, err)
	}
	// What the worker makes in it is its own.
	jobs := filepath.Join(dir, "jobs")
	if err := os.Mkdir(jobs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := folderIsOwn(jobs); err != nil {
		t.Errorf("a folder in it: %v", err)
	}

	open := filepath.Join(t.TempDir(), "Open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	users, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
	if err != nil {
		t.Fatal(err)
	}
	sd, err = windows.GetNamedSecurityInfo(open, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	old, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	// As ProgramData gives a folder made in it.
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{AccessPermissions: fileAddFile | fileAddSubdirectory, AccessMode: windows.GRANT_ACCESS,
		Inheritance: windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee:     windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_WELL_KNOWN_GROUP, TrusteeValue: windows.TrusteeValueFromSID(users)}}}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(open, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	if err := MakeFolder(open); err == nil || !strings.Contains(err.Error(), "write there") {
		t.Errorf("a folder every user may write to: %v", err)
	}
}

// A folder owned by someone other than SYSTEM, Administrators or the
// worker's account is refused, as its owner may change who can write
// there, and so is a junction to a folder, whose target its maker chose,
// even one that is the worker's own.
func TestWorkerFolderOwnerAndLinks(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "Worker")
	if err := MakeFolder(dir); err != nil {
		t.Fatal(err)
	}
	made, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := made.DACL()
	if err != nil {
		t.Fatal(err)
	}
	ownedBy := func(k windows.WELL_KNOWN_SID_TYPE) error {
		t.Helper()
		sid, err := windows.CreateWellKnownSid(k)
		if err != nil {
			t.Fatal(err)
		}
		sd, err := windows.NewSecurityDescriptor()
		if err != nil {
			t.Fatal(err)
		}
		if err := sd.SetOwner(sid, false); err != nil {
			t.Fatal(err)
		}
		if err := sd.SetDACL(dacl, true, false); err != nil {
			t.Fatal(err)
		}
		return accessIsOwn(dir, sd)
	}
	for _, k := range []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid} {
		if err := ownedBy(k); err != nil {
			t.Errorf("owned by %v: %v", k, err)
		}
	}
	for _, k := range []windows.WELL_KNOWN_SID_TYPE{windows.WinBuiltinUsersSid, windows.WinAuthenticatedUserSid, windows.WinWorldSid} {
		if err := ownedBy(k); err == nil || !strings.Contains(err.Error(), "is owned by") {
			t.Errorf("owned by %v: %v", k, err)
		}
	}

	// A junction needs no privilege to make, so any user can make one.
	link := filepath.Join(t.TempDir(), "Linked")
	if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", link, dir).CombinedOutput(); err != nil { //nolint:gosec // G204: the test's own folders
		t.Fatalf("mklink: %v %s", err, out)
	}
	if err := MakeFolder(link); err == nil || !strings.Contains(err.Error(), "link or junction") {
		t.Errorf("a junction to the worker's folder: %v", err)
	}
	file := filepath.Join(t.TempDir(), "File")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := folderIsOwn(file); err == nil {
		t.Error("a file taken as the folder")
	}
}
