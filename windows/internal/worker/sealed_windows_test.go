package worker

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestTheServicesKeyIsSealedOnDisk(t *testing.T) {
	s := Sealed{Path: filepath.Join(t.TempDir(), "key")}
	if k, err := s.Load(); k != "" || err != nil {
		t.Fatalf("a key with no file: %q %v", k, err)
	}
	const key = "machine-key-made-by-the-program"
	if err := s.Save(key); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(s.Path)
	if err != nil || bytes.Contains(b, []byte(key)) {
		t.Fatalf("the file holds the key as it is: %v", err)
	}
	if k, err := s.Load(); k != key || err != nil {
		t.Errorf("read back %q: %v", k, err)
	}
	// A file that isn't sealed, or sealed by something else, is refused.
	if err := os.WriteFile(s.Path, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Error("took a key that wasn't sealed")
	}
	if err := s.Delete(); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(); err != nil {
		t.Errorf("deleting nothing: %v", err)
	}
}

// A key.tmp someone made first, open to everyone, never becomes the key:
// the key goes in a file made new, with its folder's permissions.
func TestTheKeyIsNeverWrittenIntoAFileMadeFirst(t *testing.T) {
	s := Sealed{Path: filepath.Join(t.TempDir(), "key")}
	if err := os.WriteFile(s.Path+".tmp", []byte("left here"), 0o600); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	everyone, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(s.Path+".tmp", windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, everyone, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("machine-key"); err != nil {
		t.Fatal(err)
	}
	got, err := windows.GetNamedSecurityInfo(s.Path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.String(), ";;;WD)") {
		t.Errorf("the key took the permissions of a file made first: %s", got)
	}
}
