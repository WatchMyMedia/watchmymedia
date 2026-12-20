package winui

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/windows/internal/service"
	"watchmymedia/windows/internal/worker"
)

// rect is where a control is in its window, in pixels.
func (w *window) rect(id uint16) windows.Rect {
	var r windows.Rect
	getWindowRect.Call(w.item(id), uintptr(unsafe.Pointer(&r)))
	mapWindowPoints.Call(0, w.hwnd, uintptr(unsafe.Pointer(&r)), 2)
	return r
}

// defID is the button Enter presses, as the dialog says (DM_GETDEFID).
func (w *window) defID() uint16 {
	return uint16(call(sendMessage, w.hwnd, 0x400 /* DM_GETDEFID */, 0, 0))
}

// commonControls6 has this thread make controls as the app does: the
// app's manifest asks for Common Controls 6, and a test program has no
// manifest, so its controls are the old ones, which don't know messages
// such as CB_SETMINVISIBLE and send no NM_CUSTOMDRAW for a button. Call it
// on a locked thread before the window is made, and the function it
// returns before the thread is unlocked.
func commonControls6(t *testing.T) func() {
	t.Helper()
	manifest := filepath.Join(t.TempDir(), "controls.manifest")
	if err := os.WriteFile(manifest, []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
</assembly>
`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	ctx := struct { // ACTCTXW
		size, flags    uint32
		source         *uint16
		arch, language uint16
		dir, resource  *uint16
		app            *uint16
		module         uintptr
	}{source: u16(manifest)}
	ctx.size = uint32(unsafe.Sizeof(ctx))
	h, _, err := kernel32.NewProc("CreateActCtxW").Call(uintptr(unsafe.Pointer(&ctx)))
	if h == uintptr(windows.InvalidHandle) {
		t.Fatalf("Windows made no activation context for Common Controls 6: %v", err)
	}
	var cookie uintptr
	if r, _, err := kernel32.NewProc("ActivateActCtx").Call(h, uintptr(unsafe.Pointer(&cookie))); r == 0 {
		kernel32.NewProc("ReleaseActCtx").Call(h)
		t.Fatalf("Common Controls 6 wasn't activated: %v", err)
	}
	return func() {
		kernel32.NewProc("DeactivateActCtx").Call(0, cookie)
		kernel32.NewProc("ReleaseActCtx").Call(h)
	}
}

// openSetup makes setup's window, hidden, for a test.
func openTestSetup(t *testing.T) *setupWindow {
	t.Helper()
	s := &setupWindow{w: testWorker(t)}
	s.window = &window{tmpl: setupTemplate(), init: s.init, command: s.command, message: s.message}
	h := s.open()
	if h == 0 {
		t.Fatal("Windows didn't make setup's window")
	}
	t.Cleanup(func() { s.stopBrowsing(); s.fill(false); destroyWindow.Call(h) })
	return s
}

// A fault is a card in place of the step: its mark, a heading that wraps
// onto the lines it needs, its words, and its fixes under them, left to
// right, each as wide as its words; Enter presses the one the fault marks
// as its default, or none.
func TestAFaultsFixesSitUnderItsWordsInOrder(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := openTestSetup(t)
	long := "Robin's server only lets in machines on its own network, which this PC isn't on today"
	sc := worker.Screen{Step: 2, Mark: worker.MarkWarning, Heading: long, Body: "Its key no longer works there. Ask again to have an admin approve it.",
		Acts: []worker.Button{{Act: worker.ActAskAgain, Text: "Ask again", Default: true}, {Act: worker.ActChoose, Text: "Choose another server"}}, Back: true}
	s.present(sc)
	heading, body, a0, a1, mark := s.rect(idHeading), s.rect(idBody), s.rect(idAct0), s.rect(idAct1), s.rect(idMark)
	_, line := s.pixels(0, 10)
	if heading.Bottom-heading.Top < 2*line {
		t.Errorf("a long heading has %d pixels, less than two lines", heading.Bottom-heading.Top)
	}
	if body.Top < heading.Bottom || a0.Top < body.Bottom || a1.Left <= a0.Right || a0.Top != a1.Top {
		t.Errorf("heading %v, words %v, fixes %v %v", heading, body, a0, a1)
	}
	if !s.visible(idMark) || a0.Left != heading.Left || heading.Left <= mark.Right-1 {
		t.Errorf("the mark %v beside heading %v and fixes %v", mark, heading, a0)
	}
	if s.text(idAct0) != "Ask again" || s.text(idAct1) != "Choose another server" || s.visible(idPrimary) || s.defID() != idAct0 {
		t.Errorf("fixes %q, %q; default %d", s.text(idAct0), s.text(idAct1), s.defID())
	}
	if w := s.textWidth(idAct1, "Choose another server"); s.rect(idAct1).Right-s.rect(idAct1).Left < int32(w) {
		t.Error("a fix narrower than its words")
	}
	// Back alone at the foot, at its right.
	back := s.rect(idBack)
	right, _ := s.pixels(setupLeft+setupWidth, 0)
	if !s.visible(idBack) || back.Right != right || back.Top <= a0.Bottom {
		t.Errorf("Back at %v", back)
	}
	// A card whose fix is plain: Enter presses nothing.
	sc.Acts = []worker.Button{{Act: worker.ActInstall, Text: "Install WatchMyMedia 3.3.1…", Shield: true}}
	s.present(sc)
	if s.defID() == idAct0 || s.defID() == idPrimary {
		t.Errorf("a plain fix is the default: %d", s.defID())
	}
	if w := s.textWidth(idAct0, sc.Acts[0].Text); s.rect(idAct0).Right-s.rect(idAct0).Left < int32(w)+16 {
		t.Error("the shielded fix is clipped")
	}
	if s.visible(idAct1) {
		t.Error("a second fix left showing")
	}
}

// Back stands just left of the page's own button, Other at the far left,
// and the step is drawn as dots whose words a screen reader says.
func TestTheFootAndTheStepsDots(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := openTestSetup(t)
	s.present(worker.Screen{Step: 3, Check: true, Heading: "This PC now helps Robin's server", Body: "Robin's server sends it plays.",
		Rows:    [][2]string{{"Starts", "When you sign in"}},
		Primary: worker.Button{Act: worker.ActDone, Text: "Done", Default: true}, Other: worker.Button{Act: worker.ActSettings, Text: "Open Settings"}})
	other, done := s.rect(idOther), s.rect(idPrimary)
	left, _ := s.pixels(setupLeft, 0)
	right, _ := s.pixels(setupLeft+setupWidth, 0)
	if other.Left != left || done.Right != right || s.visible(idBack) || s.defID() != idPrimary {
		t.Errorf("Open Settings %v, Done %v, default %d", other, done, s.defID())
	}
	if !s.visible(idCheck) || s.send(idCheck, 0x171 /* STM_GETICON */, 0, 0) == 0 || s.rect(idCheck).Bottom > s.rect(idHeading).Top {
		t.Error("no check above the heading")
	}
	if !s.visible(idStep) || s.text(idStep) != "Step 3 of 3" || s.rect(idStep).Bottom > s.rect(idCheck).Top {
		t.Errorf("the step's dots: %q", s.text(idStep))
	}
	s.present(worker.Screen{Step: 1, Heading: "Which server will this PC help?", Back: true,
		Primary: worker.Button{Act: worker.ActContinue, Text: "Continue", Default: true}})
	back, cont := s.rect(idBack), s.rect(idPrimary)
	gap, _ := s.pixels(buttonGap+1, 0)
	if back.Right >= cont.Left || cont.Left-back.Right > gap || cont.Right != right || s.visible(idOther) {
		t.Errorf("Back %v beside Continue %v", back, cont)
	}
	// Testing: a bar that fills, and Done greyed, not the default.
	s.present(worker.Screen{Step: 3, Heading: "Setting up this PC", Filling: true, Primary: worker.Button{Act: worker.ActDone, Text: "Done", Disabled: true}})
	if !s.visible(idFill) || s.visible(idBusy) || s.enabled(idPrimary) || s.defID() == idPrimary || s.filling.IsZero() {
		t.Error("the test's bar")
	}
	if style := call(getWindowLongPtr, s.item(idFill), ^uintptr(15)); style&pbsMarquee != 0 {
		t.Error("the test's bar is a marquee")
	}
}

// The Left notice stands above the step, which goes on under it.
func TestLeftIsANoticeAboveTheStep(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := openTestSetup(t)
	u := worker.Setup{Role: worker.RoleWorker, Left: &worker.Server{ID: "srv-1", Name: "Robin's server"}, Looked: true, Found: 1}
	v := worker.View{Phase: worker.PhaseRunning, Have: true, Status: worker.Status{State: worker.StateFinding}}
	sc := u.Screen(u.Page(v, time.Now()), v, worker.Details{})
	s.present(sc)
	if !s.visible(idAboveHead) || s.text(idAboveHead) != "Left Robin's server" || !strings.HasPrefix(s.text(idAboveBody), "Robin's server didn't answer") ||
		s.rect(idAboveBody).Bottom > s.rect(idStep).Top || s.text(idHeading) != "Which server will this PC help?" || s.visible(idMark) {
		t.Errorf("the notice: %q %q over %q", s.text(idAboveHead), s.text(idAboveBody), s.text(idHeading))
	}
}

// With one server that can be chosen, it's picked, beside one that can't.
func TestTheOneServerThatCanBeChosenIsPicked(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := openTestSetup(t)
	s.act(worker.ActRole)
	s.browsed.Lock()
	s.found = []worker.Server{{ID: "srv-2", Name: "Jo's laptop", Address: "http://192.0.2.40:27587", Version: "3.2.3"},
		{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}}
	s.browsed.Unlock()
	s.render()
	if c := s.chosen(); c == nil || c.ID != "srv-1" || !s.enabled(idPrimary) {
		t.Errorf("picked %+v", c)
	}
}

// Settings: the state's dot, Plays at once's list nine long before it
// scrolls, On or Off before each switch, and Leave's words in red. Its
// window is made with Common Controls 6, as the app's is: the old list
// keeps no count of lines to show.
func TestSettingsHasItsDotAndRedLeave(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer commonControls6(t)()
	w := testWorker(t)
	set := &settingsWindow{w: w, starts: -1}
	set.window = &window{tmpl: settingsTemplate(), init: set.init, command: set.command, message: set.message}
	h := set.open()
	if h == 0 {
		t.Fatal("Windows didn't make Settings' window")
	}
	defer destroyWindow.Call(h)
	if set.send(idSetDot, 0x171 /* STM_GETICON */, 0, 0) == 0 {
		t.Error("no dot before the status")
	}
	if n := set.send(idPlays, cbGetMinVisible, 0, 0); n != playsShown {
		t.Errorf("Plays at once shows %d before it scrolls", n)
	}
	if style := call(getWindowLongPtr, set.item(idUpdate), ^uintptr(15)); style&bsLeftText == 0 {
		t.Error("On or Off after the switch")
	}
	// Leave draws its words in red over Windows' own face.
	dc := call(gdi32.NewProc("CreateCompatibleDC"), 0)
	defer gdi32.NewProc("DeleteDC").Call(dc)
	const cx, cy = 160, 30
	pix := make([]uint32, cx*cy)
	bmp := bitmapOf(pix, cx) // a square big enough
	if bmp == 0 {
		t.Fatal("no bitmap")
	}
	defer deleteObject.Call(bmp)
	old := call(selectObject, dc, bmp)
	defer selectObject.Call(dc, old)
	nm := nmCustomDraw{nmhdr: nmhdr{From: set.item(idLeave), ID: idLeave, Code: nmCustomDrawCode}, Stage: cddsPrePaint, DC: dc,
		Rect: windows.Rect{Right: cx, Bottom: cy}}
	if got := redWords(&nm, false); got != cdrfSkipDefault {
		t.Fatalf("Windows was left to draw it: %d", got)
	}
	red := false
	var out [cx * cx]uint32
	header := struct {
		size                 uint32
		width, height        int32
		planes, bits         uint16
		compression, image   uint32
		xPerMeter, yPerMeter int32
		used, important      uint32
	}{size: 40, width: cx, height: -cx, planes: 1, bits: 32}
	selectObject.Call(dc, old)
	gdi32.NewProc("GetDIBits").Call(dc, bmp, 0, cx, uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(&header)), 0)
	for _, p := range out[:cx*cy] {
		r, g, b := p>>16&0xff, p>>8&0xff, p&0xff
		red = red || r > 150 && g < 100 && b < 100
	}
	if !red {
		t.Error("Leave's words aren't red")
	}
}

// The tooltip of a worker is its menu's first line, without the app's
// name before it; a question has no sign beside it; a failed switch has
// no default button and the sign for information by its reference.
func TestTheTooltipAndTheDialogs(t *testing.T) {
	w := testWorker(t)
	if got := w.app.tip(); got != "Not set up yet" {
		t.Errorf("the tooltip: %q", got)
	}
	d := askDialog(0, worker.Ask{Instruction: "Run it before anyone signs in?", Button: "Run as a service", Shield: true})
	if d.icon != 0 || d.shield != askYes || d.defaultButton != askYes {
		t.Errorf("the question: icon %x, shield %d", d.icon, d.shield)
	}
	f := failedDialog(service.Progress{Message: "The worker service didn't start.", Reference: "StartService, error 1053"}, "Couldn't switch to a service", "the worker runs from your account, as before")
	if f.defaultButton != idClose || f.footerIcon != tdInformationIcon || !strings.HasPrefix(f.footer, "Reference: StartService, error 1053") {
		t.Errorf("the failure: default %d, footer %q", f.defaultButton, f.footer)
	}
}

// A menu's status line is bold, as its default item, with its dot. The
// line is disabled, as the menus add it, so asking for the default has to
// count disabled items (GMDI_USEDISABLED): by default Windows skips them.
func TestAStatusLineIsBoldWithItsDot(t *testing.T) {
	m := call(createMenu)
	if m == 0 {
		t.Fatal("no menu")
	}
	defer destroyMenu.Call(m)
	appendMenu.Call(m, 2, 0, uintptr(unsafe.Pointer(u16("Ready to convert"))))
	appendMenu.Call(m, 2, 0, uintptr(unsafe.Pointer(u16("For Robin's server"))))
	statusLine(m, 0, worker.ToneOK)
	if got := int32(call(user32.NewProc("GetMenuDefaultItem"), m, 1 /* by position */, 1 /* GMDI_USEDISABLED */)); got != 0 {
		t.Errorf("the default item is %d", got)
	}
	for at, want := range []bool{true, false} {
		info := menuItemInfo{mask: 0x1 | 0x80} // MIIM_STATE | MIIM_BITMAP
		info.size = uint32(unsafe.Sizeof(info))
		if r := call(user32.NewProc("GetMenuItemInfoW"), m, uintptr(at), 1, uintptr(unsafe.Pointer(&info))); r == 0 {
			t.Fatalf("no item %d", at)
		}
		if bold := info.state&0x1000 != 0; bold != want { // MFS_DEFAULT
			t.Errorf("line %d bold: %v", at, bold)
		}
		if dot := info.bitmap != 0; dot != want {
			t.Errorf("line %d has a dot: %v", at, dot)
		}
	}
}

// The person's name comes from the first place that has one: a domain's
// display name, this PC's full name for the account, the account's name.
// Off a domain Windows keeps no display name, and the PC's full name is
// where an account signed in with a Microsoft account has its name.
func TestThePersonsNameIsTheFirstThereIs(t *testing.T) {
	if n := displayName(); n == "" || strings.Contains(n, "\\") {
		t.Errorf("the person's name: %q", n)
	}
	_ = fullName() // Windows answers, whatever this runner's account keeps
	was := [3]func() string{domainName, fullName, accountName}
	defer func() { domainName, fullName, accountName = was[0], was[1], was[2] }()
	for _, c := range []struct{ domain, full, account, want string }{
		{"Robin Example", "Robin E", "robin", "Robin Example"},
		{"", "Robin E", "robin", "Robin E"},
		{"", " \u202e ", "robin", "robin"},
		{"", "", "robin", "robin"},
		{"", "", "", ""},
	} {
		domainName = func() string { return c.domain }
		fullName = func() string { return c.full }
		accountName = func() string { return c.account }
		if got := displayName(); got != c.want {
			t.Errorf("%q, %q, %q: %q", c.domain, c.full, c.account, got)
		}
	}
}

// The full name is looked up only for one of this PC's own accounts: a
// domain's account away from its domain may share its name with one of
// the PC's, whose full name is someone else's.
func TestAFullNameIsOnlyThisPCsAccounts(t *testing.T) {
	was := [3]any{samName, computerName, fullNameOf}
	defer func() {
		samName, computerName, fullNameOf = was[0].(func() string), was[1].(func() string), was[2].(func(string) string)
	}()
	for _, c := range []struct{ sam, computer, asked string }{
		{`PC-ROBIN\robin`, "PC-ROBIN", "robin"},
		{`pc-robin\robin`, "PC-ROBIN", "robin"},
		{`EXAMPLE\robin`, "PC-ROBIN", ""},
		{`robin`, "PC-ROBIN", ""},
		{`PC-ROBIN\robin`, "", ""},
	} {
		var asked string
		samName = func() string { return c.sam }
		computerName = func() string { return c.computer }
		fullNameOf = func(account string) string { asked = account; return "Robin Example" }
		got := fullName()
		if asked != c.asked || (got != "") != (c.asked != "") {
			t.Errorf("%s on %s: asked for %q, got %q", c.sam, c.computer, asked, got)
		}
	}
}

// fullNameOf reads the full name Windows keeps for one of this PC's
// accounts: a throwaway one, made with a full name and deleted after.
func TestAnAccountsFullNameIsReadFromThisPC(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("making an account needs an elevated administrator, as CI's runner is")
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("wmm%x", b)
	password := fmt.Sprintf("Wm1!%x%x", b, b)
	addAccount(t, name, password, "Robin Example")
	if got := fullNameOf(name); got != "Robin Example" {
		t.Errorf("the full name of %s: %q", name, got)
	}
	if got := fullNameOf(name + "x"); got != "" {
		t.Errorf("an account that isn't there: %q", got)
	}
	if pc := computerName(); pc == "" || localAccount(samName(), pc) == "" {
		t.Errorf("this runner's own account, %q on %q, isn't the PC's", samName(), pc)
	}
}

// addAccount makes a local account with a full name, deleted when the
// test ends (NetUserAdd, NetUserSetInfo, NetUserDel).
func addAccount(t *testing.T, name, password, full string) {
	t.Helper()
	netapi := windows.NewLazySystemDLL("netapi32.dll")
	add, set, del := netapi.NewProc("NetUserAdd"), netapi.NewProc("NetUserSetInfo"), netapi.NewProc("NetUserDel")
	n, _ := windows.UTF16PtrFromString(name)
	pw, _ := windows.UTF16PtrFromString(password)
	f, _ := windows.UTF16PtrFromString(full)
	// USER_INFO_1, and USER_INFO_1011 for the full name.
	info := struct {
		name, password    *uint16
		passwordAge, priv uint32
		homeDir, comment  *uint16
		flags             uint32
		scriptPath        *uint16
	}{name: n, password: pw, priv: 1, flags: 0x1 | 0x10000} // USER_PRIV_USER; UF_SCRIPT, UF_DONT_EXPIRE_PASSWD
	var bad uint32
	if r, _, _ := add.Call(0, 1, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&bad))); r != 0 {
		t.Fatalf("NetUserAdd: %d (field %d)", r, bad)
	}
	t.Cleanup(func() {
		if r, _, _ := del.Call(0, uintptr(unsafe.Pointer(n))); r != 0 {
			t.Errorf("NetUserDel %s: %d", name, r)
		}
	})
	if r, _, _ := set.Call(0, uintptr(unsafe.Pointer(n)), 1011, uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&bad))); r != 0 {
		t.Fatalf("NetUserSetInfo: %d", r)
	}
}
