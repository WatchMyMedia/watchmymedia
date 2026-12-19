package winui

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A tray an install opens again is never elevated, even in a session whose
// own token is an administrator's, as the runner's is (and a PC's with UAC
// off): it opens as a standard user, where it used to be left closed.
func TestATrayOpensAsAStandardUserFromAnElevatedDesktop(t *testing.T) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &self); err != nil {
		t.Fatal(err)
	}
	defer self.Close()
	if !self.IsElevated() {
		if os.Getenv("CI") != "" {
			t.Fatal("CI's runner should run this elevated, as its desktop is")
		}
		t.Skip("needs an elevated token, as CI's runner has")
	}
	token, how, err := asUser(self)
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if token.IsElevated() || how == "" {
		t.Fatalf("still elevated (%q)", how)
	}
	me, _ := self.GetTokenUser()
	them, err := token.GetTokenUser()
	if err != nil || !them.User.Sid.Equals(me.User.Sid) {
		t.Fatalf("not the same person: %v %v", them, err)
	}
	admins, _ := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	groups, err := token.GetTokenGroups()
	if err != nil {
		t.Fatal(err)
	}
	denyOnly := false
	for _, g := range groups.AllGroups() {
		if g.Sid.Equals(admins) {
			denyOnly = g.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY != 0 && g.Attributes&windows.SE_GROUP_ENABLED == 0
		}
	}
	if !denyOnly {
		t.Fatal("Administrators still grants access")
	}
	var n uint32
	_ = windows.GetTokenInformation(token, windows.TokenIntegrityLevel, nil, 0, &n)
	buf := make([]byte, n)
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, &buf[0], n, &n); err != nil {
		t.Fatal(err)
	}
	medium, _ := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0])); !label.Label.Sid.Equals(medium) {
		t.Fatalf("integrity %s, not medium", label.Label.Sid)
	}
	// Windows runs a program with it, which sees itself as a standard user.
	cmd := exec.Command(`C:\Windows\System32\whoami.exe`, "/groups")
	cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(token)}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "S-1-16-8192") {
		t.Fatalf("whoami doesn't run at medium integrity:\n%s", out)
	}
}

// The groups made deny-only are the ones UAC filters, and no others: the
// person's own groups still let them in where they may go.
func TestOnlyAnAdministratorsGroupsAreDenied(t *testing.T) {
	for sid, admin := range map[string]bool{
		"S-1-5-32-544": true, "S-1-5-32-551": true, "S-1-5-114": true, "S-1-5-21-1-2-3-512": true, "S-1-5-21-1-2-3-519": true,
		"S-1-5-32-545": false, "S-1-5-11": false, "S-1-5-21-1-2-3-513": false, "S-1-5-21-1-2-3-1001": false, "S-1-1-0": false,
	} {
		s, err := windows.StringToSid(sid)
		if err != nil {
			t.Fatal(err)
		}
		if administrators(s) != admin {
			t.Errorf("%s: %v", sid, !admin)
		}
	}
}
