package winui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A tray an install opens again runs with the session's own token, as
// Windows gives it: where the person's desktop runs elevated, as the
// runner's does (and a PC's with UAC off), that is their administrator's
// token, the one their tray had, and no other.
func TestATrayOpensWithAnElevatedSessionsOwnToken(t *testing.T) {
	self := elevatedDesktop(t)
	token, how, err := asUser(self)
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if !token.IsElevated() || !strings.Contains(how, "elevated") {
		t.Fatalf("not the session's own elevated token (%q)", how)
	}
	sameToken(t, token, self)
}

// Under UAC the session's token is the person's standard user one, and the
// tray opens with it: never the linked administrator's.
func TestATrayOpensWithAUACSessionsStandardUserToken(t *testing.T) {
	limited := standardUser(t, elevatedDesktop(t))
	token, how, err := asUser(limited)
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if token.IsElevated() || how != "" {
		t.Fatalf("raised from a standard user's token (%q)", how)
	}
	sameToken(t, token, limited)
}

// sameToken: got is want, as a program started with it sees itself: the
// same person, signed in once (one logon session), with the same groups in
// force, elevation and integrity.
func sameToken(t *testing.T, got, want windows.Token) {
	t.Helper()
	if logon(t, got) != logon(t, want) {
		t.Error("another sign-in's token, as the linked one would be")
	}
	if got.IsElevated() != want.IsElevated() {
		t.Errorf("elevated %v, not %v", got.IsElevated(), want.IsElevated())
	}
	if a, b := integrity(t, got), integrity(t, want); a != b {
		t.Errorf("integrity %s, not %s", a, b)
	}
	if a, b := inForce(t, got), inForce(t, want); !slices.Equal(a, b) {
		t.Errorf("groups in force %v, not %v", a, b)
	}
}

// tokenStatistics is TOKEN_STATISTICS, which x/sys doesn't declare.
type tokenStatistics struct {
	TokenID, AuthenticationID        windows.LUID
	ExpirationTime                   int64
	TokenType, ImpersonationLevel    uint32
	DynamicCharged, DynamicAvailable uint32
	GroupCount, PrivilegeCount       uint32
	ModifiedID                       windows.LUID
}

func logon(t *testing.T, token windows.Token) windows.LUID {
	t.Helper()
	var s tokenStatistics
	var n uint32
	if err := windows.GetTokenInformation(token, windows.TokenStatistics, (*byte)(unsafe.Pointer(&s)), uint32(unsafe.Sizeof(s)), &n); err != nil {
		t.Fatal(err)
	}
	return s.AuthenticationID
}

func integrity(t *testing.T, token windows.Token) string {
	t.Helper()
	var n uint32
	_ = windows.GetTokenInformation(token, windows.TokenIntegrityLevel, nil, 0, &n)
	buf := make([]byte, n)
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, &buf[0], n, &n); err != nil {
		t.Fatal(err)
	}
	return (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0])).Label.Sid.String()
}

func inForce(t *testing.T, token windows.Token) []string {
	t.Helper()
	groups, err := token.GetTokenGroups()
	if err != nil {
		t.Fatal(err)
	}
	var in []string
	for _, g := range groups.AllGroups() {
		if g.Attributes&windows.SE_GROUP_ENABLED != 0 {
			in = append(in, g.Sid.String())
		}
	}
	slices.Sort(in)
	return in
}

// elevatedDesktop is this test's own token, an administrator's, as the
// runner's desktop is; it skips on a PC whose desktop isn't elevated.
func elevatedDesktop(t *testing.T) windows.Token {
	t.Helper()
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &self); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { self.Close() })
	if !self.IsElevated() {
		if os.Getenv("CI") != "" {
			t.Fatal("CI's runner should run this elevated, as its desktop is")
		}
		t.Skip("needs an elevated token, as CI's runner has")
	}
	return self
}

// standardUser stands in for the token UAC gives a person in a session:
// admin's, with the administrators' groups only to deny access, no
// privilege but passing through folders, at medium integrity.
func standardUser(t *testing.T, admin windows.Token) windows.Token {
	t.Helper()
	groups, err := admin.GetTokenGroups()
	if err != nil {
		t.Fatal(err)
	}
	var deny []windows.SIDAndAttributes
	for _, g := range groups.AllGroups() {
		if uacFilters(g.Sid) {
			deny = append(deny, windows.SIDAndAttributes{Sid: g.Sid})
		}
	}
	if len(deny) == 0 {
		t.Fatal("an administrator's token without Administrators")
	}
	const disableMaxPrivilege, luaToken = 0x1, 0x4
	var token windows.Token
	if r, _, e := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken").Call(uintptr(admin), disableMaxPrivilege|luaToken,
		uintptr(len(deny)), uintptr(unsafe.Pointer(&deny[0])), 0, 0, 0, 0, uintptr(unsafe.Pointer(&token))); r == 0 {
		t.Fatal(e)
	}
	t.Cleanup(func() { token.Close() })
	medium, _ := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: medium, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(token, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size()); err != nil {
		t.Fatal(err)
	}
	if token.IsElevated() {
		t.Fatal("the stand-in for UAC's standard user token is still elevated")
	}
	return token
}

// uacFilters: a group whose members UAC runs as a standard user, as it
// lists them: the PC's own Administrators, Power Users and operators, an
// administrator signed in with a local account, and a domain's
// administrators and controllers.
func uacFilters(sid *windows.SID) bool {
	s := sid.String()
	if s == "S-1-5-114" {
		return true
	}
	if rid, ok := strings.CutPrefix(s, "S-1-5-32-"); ok {
		return slices.Contains([]string{"544", "547", "548", "549", "550", "551", "552", "554", "556", "557", "569"}, rid)
	}
	if strings.HasPrefix(s, "S-1-5-21-") {
		rid := s[strings.LastIndexByte(s, '-')+1:]
		return slices.Contains([]string{"498", "512", "516", "517", "518", "519", "520", "521"}, rid)
	}
	return false
}
