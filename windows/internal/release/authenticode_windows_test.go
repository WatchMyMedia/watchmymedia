package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Windows itself reads a signature: one in a program signed with an
// embedded Authenticode signature, as an installer is, and none in a file
// that has none. GitHub's Windows runners have PowerShell 7 and Git.
func TestWindowsReadsWhoSignedAProgram(t *testing.T) {
	var signed string
	for _, p := range []string{os.Getenv("ProgramFiles") + `\PowerShell\7\pwsh.exe`, os.Getenv("ProgramFiles") + `\Git\cmd\git.exe`} {
		if _, err := os.Stat(p); err == nil {
			signed = p
			break
		}
	}
	if signed == "" {
		t.Skip("no program here with an embedded signature")
	}
	s, err := Verify(signed)
	if err != nil {
		t.Fatalf("%s: %v", signed, err)
	}
	if s.Signer == nil || s.Root == nil || s.Signer.Subject.CommonName == "" || !s.Timestamped || Thumbprint(s.Root) == Thumbprint(s.Signer) {
		t.Errorf("%s: %+v", signed, s)
	}
	// Signed by another publisher, Microsoft or Git's: not WatchMyMedia's.
	if err := Authenticode(signed); err == nil || !strings.Contains(err.Error(), "isn't WatchMyMedia's") {
		t.Errorf("took %s as WatchMyMedia's: %v", s.Signer.Subject, err)
	}
	cut := filepath.Join(t.TempDir(), "cut.exe")
	b, _ := os.ReadFile(signed)
	if err := os.WriteFile(cut, b[:len(b)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(cut); err == nil {
		t.Error("a cut program's signature was valid")
	}
	if Authenticode(cut) == nil {
		t.Error("took a cut program")
	}
}

// A program with no signature at all, as this test is, is refused.
func TestAnUnsignedProgramIsntWatchMyMedias(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(self); err == nil {
		t.Error("an unsigned program had a valid signature")
	}
	if err := Authenticode(self); err == nil {
		t.Error("took an unsigned program as WatchMyMedia's")
	}
}
