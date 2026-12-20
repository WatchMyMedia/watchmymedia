package release

import (
	"bytes"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unsafe"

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

// Windows is asked first whether any certificate in the chain was revoked,
// and again without asking only when it couldn't find out: a revoked
// answer, or any other fault, is the answer.
func TestRevocationIsAskedFirstAndARevokedAnswerStands(t *testing.T) {
	was := verifyAs
	defer func() { verifyAs = was }()
	signed := Signature{Timestamped: true}
	for _, c := range []struct {
		name       string
		first      error // Windows' answer when it checks revocation
		asked      []uint32
		ok, checks bool
	}{
		{"checked", nil, []uint32{windows.WTD_REVOKE_WHOLECHAIN}, true, true},
		{"no network to the authority", syscall.Errno(windows.CRYPT_E_REVOCATION_OFFLINE), []uint32{windows.WTD_REVOKE_WHOLECHAIN, windows.WTD_REVOKE_NONE}, true, false},
		{"revoked", syscall.Errno(windows.CERT_E_REVOKED), []uint32{windows.WTD_REVOKE_WHOLECHAIN}, false, false},
		{"tampered with", syscall.Errno(windows.TRUST_E_BAD_DIGEST), []uint32{windows.WTD_REVOKE_WHOLECHAIN}, false, false},
	} {
		var asked []uint32
		verifyAs = func(file string, revocation uint32) (Signature, error) {
			asked = append(asked, revocation)
			if revocation == windows.WTD_REVOKE_NONE {
				return signed, nil
			}
			if c.first != nil {
				return Signature{}, fmt.Errorf("its signature isn't valid: %w", c.first)
			}
			return signed, nil
		}
		s, err := Verify("installer.exe")
		if (err == nil) != c.ok || s.Revocation != c.checks || !slices.Equal(asked, c.asked) {
			t.Errorf("%s: %v, revocation checked %v, asked %v", c.name, err, s.Revocation, asked)
		}
	}
	// And what Windows is asked to do with each.
	var info windows.WinTrustFileInfo
	if d := trustData(&info, windows.WTD_REVOKE_WHOLECHAIN); d.RevocationChecks != windows.WTD_REVOKE_WHOLECHAIN ||
		d.ProvFlags&windows.WTD_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT == 0 || d.StateAction != windows.WTD_STATEACTION_VERIFY ||
		d.FileOrCatalogOrBlobOrSgnrOrCert != unsafe.Pointer(&info) || d.Size != uint32(unsafe.Sizeof(d)) {
		t.Errorf("asked with revocation: %+v", d)
	}
	if d := trustData(&info, windows.WTD_REVOKE_NONE); d.RevocationChecks != windows.WTD_REVOKE_NONE || d.ProvFlags != 0 {
		t.Errorf("asked without: %+v", d)
	}
}

// A signature is timestamped only when Windows found a counter-signer and
// no fault in it: a timestamp it couldn't check counts for nothing.
func TestATimestampCountsOnlyWhenWindowsCheckedIt(t *testing.T) {
	size := uint32(unsafe.Sizeof(cryptProviderSgnr{}))
	for _, c := range []struct {
		name    string
		errs    []uint32 // each counter-signer's fault, 0 for none
		stride  uint32
		stamped bool
	}{
		{"none", nil, size, false},
		{"one Windows checked", []uint32{0}, size, true},
		{"one with a fault", []uint32{uint32(windows.CERT_E_EXPIRED)}, size, false},
		{"a fault, then one checked", []uint32{uint32(windows.TRUST_E_BAD_DIGEST), 0}, size, true},
		{"described in a way this app doesn't know", []uint32{0}, 8, false},
	} {
		counters := make([]cryptProviderSgnr, max(len(c.errs), 1))
		for i, e := range c.errs {
			counters[i] = cryptProviderSgnr{size: c.stride, err: e}
		}
		sg := cryptProviderSgnr{size: size, counterSigners: uint32(len(c.errs))}
		if len(c.errs) > 0 {
			sg.counterSigner = unsafe.Pointer(&counters[0])
		}
		if got := timestamped(&sg); got != c.stamped {
			t.Errorf("%s: timestamped %v", c.name, got)
		}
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
