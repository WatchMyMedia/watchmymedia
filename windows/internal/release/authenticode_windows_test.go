package release

import (
	"bytes"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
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
	// GitHub's runners reach the certificates' authorities, so Windows
	// learned that none was revoked.
	if !s.Revocation {
		t.Errorf("%s: Windows didn't check its certificates' revocation", signed)
	}
	// Its timestamp is an RFC 3161 one, the kind a SHA-256 signature
	// takes, as a release's is: Windows found and checked it.
	if kind, err := timestampKind(signed); err != nil || kind != "RFC 3161" {
		t.Errorf("%s: its timestamp is %q, %v", signed, kind, err)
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

// The version an installer says it is comes from its version resource; a
// file with none says nothing.
func TestAFilesVersionIsWhatItsVersionResourceSays(t *testing.T) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if v, err := FileVersion(filepath.Join(sys, "kernel32.dll")); err != nil || !strings.HasPrefix(v, "10.") {
		t.Errorf("kernel32.dll says %q: %v", v, err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if v, err := FileVersion(exe); err == nil {
		t.Errorf("a file with no version resource says %q", v)
	}
}

// A release's installer passes the check every PC makes before it runs
// one: release.yml runs this on the signed installer before attaching it,
// and CI's update test on the installer it signed for the run.
func TestTheInstallerPassesTheAppsOwnCheck(t *testing.T) {
	file, v := os.Getenv("WATCHMYMEDIA_INSTALLER"), os.Getenv("WATCHMYMEDIA_INSTALLER_VERSION")
	if file == "" {
		t.Skip("WATCHMYMEDIA_INSTALLER names a built installer")
	}
	if err := Authenticode(file); err != nil {
		t.Fatal(err)
	}
	if err := SaysVersion(file, v, FileVersion); err != nil {
		t.Fatal(err)
	}
}

// A signature is refused when Windows learned a certificate was revoked,
// and taken without that check only when Windows couldn't ask.
func TestOnlyAnUnknownRevocationIsCheckedAgainWithout(t *testing.T) {
	for code, unknown := range map[windows.Handle]bool{
		windows.CERT_E_REVOCATION_FAILURE:   true,
		windows.CRYPT_E_REVOCATION_OFFLINE:  true,
		windows.CRYPT_E_NO_REVOCATION_CHECK: true,
		windows.CERT_E_REVOKED:              false,
		windows.CRYPT_E_REVOKED:             false,
		windows.TRUST_E_NOSIGNATURE:         false,
		windows.TRUST_E_BAD_DIGEST:          false,
		windows.CERT_E_EXPIRED:              false,
	} {
		err := fmt.Errorf("its signature isn't valid: %w", syscall.Errno(code))
		if revocationUnknown(err) != unknown {
			t.Errorf("%#x: unknown %v", uintptr(code), !unknown)
		}
	}
	if revocationUnknown(errors.New("CERT_E_REVOCATION_FAILURE")) {
		t.Error("took words for Windows' answer")
	}
}

// timestampKind is the kind of timestamp a program's signature holds, read
// from its certificate table apart from Windows: "RFC 3161" for one in the
// signature's unauthenticated attributes (1.3.6.1.4.1.311.3.3.1), else
// "Authenticode" for an older counter-signature (1.2.840.113549.1.9.6).
func timestampKind(file string) (string, error) {
	f, err := pe.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var dir pe.DataDirectory
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		dir = h.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
	case *pe.OptionalHeader32:
		dir = h.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
	}
	if dir.Size == 0 {
		return "", errors.New("no certificate table")
	}
	r, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer r.Close()
	table := make([]byte, dir.Size)
	if _, err = r.ReadAt(table, int64(dir.VirtualAddress)); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	switch {
	case bytes.Contains(table, []byte{0x06, 0x0a, 0x2b, 0x06, 0x01, 0x04, 0x01, 0x82, 0x37, 0x03, 0x03, 0x01}):
		return "RFC 3161", nil
	case bytes.Contains(table, []byte{0x06, 0x09, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x09, 0x06}):
		return "Authenticode", nil
	}
	return "", nil
}
