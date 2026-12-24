//go:build darwin

package macupdate

import (
	"bytes"
	"context"
	"debug/macho"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const testID = "media.watchmy.test"

// testTrust trusts what the tests make: ad-hoc signed, so by identifier
// alone, and with Gatekeeper's assessment off, which refuses anything ad
// hoc.
func testTrust(fs *feedServer) Trust {
	return Trust{Key: fs.public(), Identifier: testID, App: `identifier "` + testID + `"`, Helper: `identifier "watchmymedia"`,
		Constraint: testConstraint}
}

// testConstraint is the launch constraint the tests' apps carry and
// testTrust requires. An ad hoc helper has no team, but Check holds the
// plist to the trust alone.
var testConstraint = map[string]string{"team-identifier": "ABCDE12345", "signing-identifier": "watchmymedia"}

// servicePlist is a service's launchd plist for the app id, with entries
// (XML within its dict) such as constraintXML's.
func servicePlist(id, entries string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + id + `.worker</string>
<key>BundleProgram</key><string>Contents/Helpers/watchmymedia</string>
` + entries + `
<key>RunAtLoad</key><true/>
</dict></plist>
`
}

// constraintXML is a SpawnConstraint of c's strings.
func constraintXML(c map[string]string) string {
	s := "<key>SpawnConstraint</key><dict>"
	for _, k := range slices.Sorted(maps.Keys(c)) {
		s += "<key>" + k + "</key><string>" + c[k] + "</string>"
	}
	return s + "</dict>"
}

// writeService writes the app's service plist with entries.
func writeService(t *testing.T, app, id, entries string) {
	t.Helper()
	path := filepath.Join(app, ServicePlist(id))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(servicePlist(id, entries)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeApp makes a throwaway app in dir, signed ad hoc, saying it is
// version and identifier id, with its service bound to testConstraint.
func makeApp(t *testing.T, dir, id, version string) string {
	t.Helper()
	return makeAppWith(t, dir, id, version, func(app string) { writeService(t, app, id, constraintXML(testConstraint)) })
}

// makeAppWith is makeApp with the service made by service, which is given
// the app before it is signed.
func makeAppWith(t *testing.T, dir, id, version string, service func(app string)) string {
	t.Helper()
	app := filepath.Join(dir, AppName)
	for _, d := range []string{"MacOS", "Helpers", "Resources"} {
		if err := os.MkdirAll(filepath.Join(app, "Contents", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, exe := range []string{"MacOS/WatchMyMedia", "Helpers/watchmymedia"} {
		b, err := os.ReadFile("/usr/bin/true")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, "Contents", exe), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>WatchMyMedia</string>
<key>CFBundleIdentifier</key><string>%s</string>
<key>CFBundleName</key><string>WatchMyMedia</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>NSBonjourServices</key><array><string>_watchmymedia._tcp</string></array>
<key>LSUIElement</key><true/>
<key>CFBundleShortVersionString</key><string>%s</string>
<key>CFBundleVersion</key><string>1</string>
</dict></plist>
`, id, version)
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Resources", "notes.txt"), []byte(version), 0o644); err != nil {
		t.Fatal(err)
	}
	service(app)
	sh(t, "codesign", "--force", "--sign", "-", "--identifier", "watchmymedia", filepath.Join(app, "Contents", "Helpers", "watchmymedia"))
	sh(t, "codesign", "--force", "--sign", "-", app)
	return app
}

// makeImage is a disk image of an app of version, laid out as the
// release's: the app and a link to /Applications.
func makeImage(t *testing.T, id, version string) []byte {
	t.Helper()
	return makeImageWith(t, id, version, func(app string) { writeService(t, app, id, constraintXML(testConstraint)) })
}

// makeImageWith is makeImage with the app's service made by service.
func makeImageWith(t *testing.T, id, version string, service func(app string)) []byte {
	t.Helper()
	src := t.TempDir()
	makeAppWith(t, src, id, version, service)
	if err := os.Symlink("/Applications", filepath.Join(src, "Applications")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "image.dmg")
	createImage(t, out, "-volname", "WatchMyMedia", "-srcfolder", src, "-format", "UDZO")
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// createImage has hdiutil make a disk image at path. It does so on a disk of
// its own, attached under the same path, and on a busy Mac it can fail
// because something has that disk open, or leave it attached, which looks
// like an update that didn't let go of its image: so it is let go of here,
// and a failure is tried again.
func createImage(t *testing.T, path string, args ...string) {
	t.Helper()
	args = append(append([]string{"create", "-quiet", "-ov"}, args...), path)
	for try := 1; ; try++ {
		out, err := tool("hdiutil", args...)
		for _, disk := range disksOf(t, path) {
			ejectDisk(t, disk)
		}
		if err == nil {
			return
		}
		if try == 5 {
			t.Fatalf("hdiutil %v: %v\n%s", args, err, out)
		}
		time.Sleep(time.Second)
	}
}

// disksOf are the disks of the image at path, while it is attached.
func disksOf(t *testing.T, path string) (disks []string) {
	t.Helper()
	all, err := images(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range all {
		if i.file == realPath(path) {
			disks = append(disks, i.disk)
		}
	}
	return disks
}

// ejectDisk ejects an image by its disk, trying again as eject does: the
// system's services may have it open besides whoever just let go of it.
func ejectDisk(t *testing.T, disk string) {
	t.Helper()
	command, args := detachCommand(Mac{}.OS(), disk, false)
	var out []byte
	var err error
	for range 30 {
		if out, err = tool(command, args...); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("%s %v: %v\n%s", command, args, err, out)
}

// toolTime bounds each system tool a test runs itself. Disk images can
// stall while other images are made or attached beside them, as by
// another run of these tests: an hdiutil create once kept this package
// waiting out go test's ten minutes, and went on running, its image
// attached, after the test binary was killed. Past toolTime the tool and
// what it started are killed and the test fails saying so.
const toolTime = 3 * time.Minute

func sh(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := tool(name, args...); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

// tool runs name in a process group of its own, killed whole past
// toolTime, and gives what it wrote.
func tool(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), toolTime)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return out, fmt.Errorf("did not finish in %s; a disk image may be stuck (hdiutil info lists them)", toolTime)
	}
	return out, err
}

// soon waits up to ten seconds for so. The system's list of what is attached
// can be behind on a busy Mac: it has missed an image attached a moment
// before, and still had one, off its mount point, when eject said it had gone.
func soon(so func() bool) bool {
	for range 40 {
		if so() {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return so()
}

// letGo fails unless nothing attached has any of paths, as an image or a
// mount point.
func letGo(t *testing.T, paths ...string) {
	t.Helper()
	var out string
	if !soon(func() bool {
		out = attached(t)
		return !slices.ContainsFunc(paths, func(p string) bool { return strings.Contains(out, p) })
	}) {
		t.Errorf("still attached, and nothing said so:\n%s", out)
	}
}

// attached is what hdiutil info says is attached.
func attached(t *testing.T) string {
	t.Helper()
	out, err := tool("hdiutil", "info")
	if err != nil {
		t.Fatalf("hdiutil info: %v\n%s", err, out)
	}
	return string(out)
}

func versionOf(t *testing.T, app string) string {
	t.Helper()
	out, err := exec.CommandContext(context.Background(), plutil, "-convert", "xml1", "-o", "-", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil {
		t.Fatal(err)
	}
	info, err := plistStrings(out)
	if err != nil {
		t.Fatal(err)
	}
	return info["CFBundleShortVersionString"]
}

func TestWholePathUpAndDown(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: makeImage(t, testID, "3.3.1")})
	fs.add(release{version: "3.3.0", body: makeImage(t, testID, "3.3.0")})
	root := t.TempDir()
	apps := filepath.Join(root, "Applications")
	if err := os.Mkdir(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	app := makeApp(t, apps, testID, "3.3.0")
	// A release build's own version is its tag's, v3.3.0; the feed and the
	// app say 3.3.0. Up as a tag names the version, down as the feed does.
	in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "v3.3.0",
		Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: Mac{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	drained := false
	quiesce := func(context.Context) (func(), error) { drained = true; return func() {}, nil }
	ctx := context.Background()

	if err := in.Install(ctx, "v3.3.1", quiesce); err != nil {
		t.Fatal(err)
	}
	if v := versionOf(t, app); v != "3.3.1" || !drained {
		t.Fatalf("installed %s, drained %v", v, drained)
	}
	sh(t, "codesign", "--verify", "--deep", "--strict", app)
	if b, _ := os.ReadFile(filepath.Join(app, "Contents", "Resources", "notes.txt")); string(b) != "3.3.1" {
		t.Errorf("the new app's files: %q", b)
	}
	dir, _ := filepath.EvalSymlinks(in.Dir)
	for _, left := range []string{"stage", "mount"} {
		if _, err := os.Lstat(filepath.Join(dir, left)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind: %v", left, err)
		}
	}
	letGo(t, dir)

	// Down, to a server that went back.
	in.Running = "v3.3.1"
	if err := in.Install(ctx, "3.3.0", quiesce); err != nil {
		t.Fatal(err)
	}
	if v := versionOf(t, app); v != "3.3.0" {
		t.Fatalf("installed %s going down", v)
	}
	sh(t, "codesign", "--verify", "--deep", "--strict", app)
}

func TestAnAppSignedByAnotherIdentityIsRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("runs codesign")
	}
	dir := t.TempDir()
	app := makeApp(t, dir, testID, "3.3.1")
	ctx := context.Background()
	fs := newFeedServer(t)
	if err := (Mac{}).Check(ctx, app, testTrust(fs), "3.3.1"); err != nil {
		t.Fatalf("the test's own trust: %v", err)
	}
	// The release build's trust: a Developer ID of the team. An ad-hoc
	// signature isn't one.
	release, err := trustFor(base64.StdEncoding.EncodeToString(fs.public()), "ABCDE12345", testID)
	if err != nil {
		t.Fatal(err)
	}
	release.Assess = false
	if err := (Mac{}).Check(ctx, app, release, "3.3.1"); CodeOf(err) != CodeNotSigned {
		t.Errorf("an ad-hoc app against the team's requirement: %v", err)
	}
	// The app's requirement and the helper's each refuse it alone, the
	// rest of the trust the test's own.
	appOnly, helperOnly := testTrust(fs), testTrust(fs)
	appOnly.App, helperOnly.Helper = release.App, release.Helper
	for name, trust := range map[string]Trust{"app": appOnly, "helper": helperOnly} {
		if err := (Mac{}).Check(ctx, app, trust, "3.3.1"); CodeOf(err) != CodeNotSigned || DetailOf(err) != "" || !strings.Contains(err.Error(), "isn't signed as the release is") {
			t.Errorf("an ad-hoc app against the team's requirement for the %s alone: %v", name, err)
		}
	}
	// Gatekeeper refuses it too, whatever the requirement.
	assess := testTrust(fs)
	assess.Assess = true
	if err := (Mac{}).Check(ctx, app, assess, "3.3.1"); CodeOf(err) != CodeNotSigned {
		t.Errorf("an ad-hoc app through Gatekeeper: %v", err)
	}
	// Another app, and this app changed after signing.
	if err := (Mac{}).Check(ctx, makeApp(t, t.TempDir(), "media.watchmy.other", "3.3.1"), testTrust(fs), "3.3.1"); CodeOf(err) != CodeNotSigned {
		t.Errorf("another app: %v", err)
	}
	// Signed under the app's identifier, but its Info.plist names another.
	other := makeApp(t, t.TempDir(), "media.watchmy.other", "3.3.1")
	sh(t, "codesign", "--force", "--sign", "-", "--identifier", testID, other)
	if err := (Mac{}).Check(ctx, other, testTrust(fs), "3.3.1"); CodeOf(err) != CodeNotSigned || !strings.Contains(err.Error(), "media.watchmy.other") {
		t.Errorf("another app signed under the app's identifier: %v", err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Resources", "notes.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Check(ctx, app, testTrust(fs), "3.3.1"); CodeOf(err) != CodeNotSigned {
		t.Errorf("an app changed after signing: %v", err)
	}
}

// Code nested in the app other than the helper, changed after it was
// signed, is refused: the app's own seal names the nested code's
// signature, not its pages, which only a check of the nested code finds.
func TestNestedCodeChangedAfterSigningIsRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("runs codesign")
	}
	app := makeApp(t, t.TempDir(), testID, "3.3.1")
	other := filepath.Join(app, "Contents", "Helpers", "other")
	b, err := os.ReadFile("/usr/bin/true")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, b, 0o755); err != nil { //nolint:gosec // G306: a test's program
		t.Fatal(err)
	}
	sh(t, "codesign", "--force", "--sign", "-", "--identifier", "other", other)
	sh(t, "codesign", "--force", "--sign", "-", app)
	fs := newFeedServer(t)
	if err := (Mac{}).Check(context.Background(), app, testTrust(fs), "3.3.1"); err != nil {
		t.Fatalf("before the change: %v", err)
	}
	changeCode(t, other)
	if err := (Mac{}).Check(context.Background(), app, testTrust(fs), "3.3.1"); CodeOf(err) != CodeNotSigned {
		t.Errorf("nested code changed after signing: %v", err)
	}
}

// changeCode changes a byte of each architecture's code in the program at
// path, leaving its signature as it was.
func changeCode(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a test's program
	if err != nil {
		t.Fatal(err)
	}
	var at []int64
	if fat, err := macho.NewFatFile(bytes.NewReader(b)); err == nil {
		for _, a := range fat.Arches {
			if s := a.Section("__text"); s != nil {
				at = append(at, int64(a.Offset)+int64(s.Offset))
			}
		}
	} else if f, err := macho.NewFile(bytes.NewReader(b)); err == nil {
		if s := f.Section("__text"); s != nil {
			at = append(at, int64(s.Offset))
		}
	}
	if len(at) == 0 {
		t.Fatal("no code to change")
	}
	for _, o := range at {
		b[o] ^= 0xff
	}
	if err := os.WriteFile(path, b, 0o755); err != nil { //nolint:gosec // G306: a test's program
		t.Fatal(err)
	}
}

func TestTheAppsOwnVersionMustBeTheOneAsked(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	fs := newFeedServer(t)
	// The feed's 3.3.1 is a genuine image of 3.3.2.
	fs.add(release{version: "3.3.1", body: makeImage(t, testID, "3.3.2")})
	root := t.TempDir()
	app := makeApp(t, root, testID, "3.3.0")
	in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
		Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: Mac{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	err := in.Install(context.Background(), "3.3.1", func(context.Context) (func(), error) {
		t.Error("drained for an app of another version")
		return func() {}, nil
	})
	if CodeOf(err) != CodeNotSigned || !strings.Contains(err.Error(), `"3.3.2"`) {
		t.Errorf("%v", err)
	}
	if v := versionOf(t, app); v != "3.3.0" {
		t.Errorf("installed %s", v)
	}
}

func TestAnImageWithoutTheAppIsDetached(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "readme"), []byte("no app here"), 0o644); err != nil {
		t.Fatal(err)
	}
	dmg := filepath.Join(t.TempDir(), "x.dmg")
	createImage(t, dmg, "-volname", "Other", "-srcfolder", src, "-format", "UDZO")
	dir, err := Private(filepath.Join(t.TempDir(), "update"))
	if err != nil {
		t.Fatal(err)
	}
	mnt := filepath.Join(dir, "mount")
	if err := (Mac{}).Stage(context.Background(), dmg, mnt, filepath.Join(dir, "x.app")); CodeOf(err) != CodeNotSigned {
		t.Errorf("%v", err)
	}
	if _, err := os.Lstat(mnt); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the mount point stays: %v", err)
	}
	letGo(t, mnt)
}

func TestTheInstalledAppMustBeAFolderItCanWrite(t *testing.T) {
	root := t.TempDir()
	dir, err := Private(filepath.Join(root, "update"))
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(real, AppName), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.app")
	if err := os.Symlink(filepath.Join(real, AppName), link); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Writable(link, dir); CodeOf(err) != CodeNotWritable {
		t.Errorf("a link for the app: %v", err)
	}
	staged := filepath.Join(dir, "stage", AppName)
	if err := os.MkdirAll(staged, 0o700); err != nil {
		t.Fatal(err)
	}
	held, err := holdDir(filepath.Dir(staged))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	rootHeld, err := holdDir(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rootHeld.Close() }()
	// Swap follows neither name: the link and the folder trade places,
	// and what the link leads to stays where it is.
	if err := (Mac{}).Swap(held, AppName, rootHeld, filepath.Base(link)); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || !fi.IsDir() {
		t.Errorf("at the link's name: %v %v", fi, err)
	}
	if fi, err := os.Lstat(staged); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("at the staged name: %v %v", fi, err)
	}
	if fi, err := os.Lstat(filepath.Join(real, AppName)); err != nil || !fi.IsDir() {
		t.Errorf("what the link leads to: %v %v", fi, err)
	}
	if err := (Mac{}).Swap(held, AppName, rootHeld, filepath.Base(link)); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Writable(filepath.Join(real, AppName), dir); err != nil {
		t.Errorf("an app it can write: %v", err)
	}
	if err := os.Chmod(real, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(real, 0o755) }()
	if err := (Mac{}).Writable(filepath.Join(real, AppName), dir); CodeOf(err) != CodeNotWritable {
		t.Errorf("a folder it can't write: %v", err)
	}
}

func TestPlistStrings(t *testing.T) {
	info, err := plistStrings([]byte(`<?xml version="1.0"?><plist version="1.0"><dict>
<key>A</key><string>a</string>
<key>List</key><array><string>not top</string></array>
<key>Nested</key><dict><key>B</key><string>not top</string></dict>
<key>Flag</key><true/>
<key>C</key><string>c</string>
</dict></plist>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(info) != 2 || info["A"] != "a" || info["C"] != "c" {
		t.Errorf("%v", info)
	}
	// A nested dict naming the top's keys changes nothing, before or after
	// them.
	info, err = plistStrings([]byte(`<?xml version="1.0"?><plist version="1.0"><dict>
<key>Early</key><dict><key>CFBundleShortVersionString</key><string>9.9.9</string><key>CFBundleIdentifier</key><string>evil</string></dict>
<key>CFBundleShortVersionString</key><string>3.3.1</string>
<key>Late</key><array><dict><key>CFBundleShortVersionString</key><string>9.9.8</string></dict><string>9.9.7</string></array>
<key>Last</key><dict><key>CFBundleShortVersionString</key><string>9.9.6</string></dict>
</dict></plist>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(info) != 1 || info["CFBundleShortVersionString"] != "3.3.1" {
		t.Errorf("%v", info)
	}
}

// syncs records, by identity, what is written to the disk and what has
// the disk write out its cache, in order, and still does both.
func syncs(t *testing.T) *[]string {
	t.Helper()
	var did []string
	was, wasFull := fsync, fullFsync
	t.Cleanup(func() { fsync, fullFsync = was, wasFull })
	of := func(fd int) string {
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			t.Error(err)
		}
		return fmt.Sprint(st.Dev, ":", st.Ino)
	}
	fsync = func(fd int) error { did = append(did, "fsync "+of(fd)); return was(fd) }
	fullFsync = func(fd int) error { did = append(did, "full "+of(fd)); return wasFull(fd) }
	return &did
}

// syncID is what syncs name path as, not following a link.
func syncID(t *testing.T, path string) string {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(st.Dev, ":", st.Ino)
}

// Sync writes every file and folder of the copy to the disk, links aside,
// and then has the disk write out its cache: power lost after the swap
// can't leave the new app short.
func TestSyncWritesEveryFileThenTheDisk(t *testing.T) {
	app := filepath.Join(t.TempDir(), AppName)
	files := []string{app, filepath.Join(app, "Contents"), filepath.Join(app, "Contents", "Info.plist"), filepath.Join(app, "Contents", "MacOS"), filepath.Join(app, "Contents", "MacOS", "tool")}
	for _, d := range []string{files[1], files[3]} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{files[2], files[4]} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("MacOS/tool", filepath.Join(app, "Contents", "link")); err != nil {
		t.Fatal(err)
	}
	did := syncs(t)
	if err := (Mac{}).Sync(app); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, f := range files {
		want = append(want, "fsync "+syncID(t, f))
	}
	want = append(want, "full "+syncID(t, app))
	if !slices.Equal(*did, want) {
		t.Errorf("wrote %v, want %v", *did, want)
	}
}

// Swap writes both folders to the disk, then has the disk write out its
// cache.
func TestSwapWritesBothFoldersThenTheDisk(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{filepath.Join(a, "x"), filepath.Join(b, "y")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ha, err := holdDir(a)
	if err != nil {
		t.Fatal(err)
	}
	defer ha.Close()
	hb, err := holdDir(b)
	if err != nil {
		t.Fatal(err)
	}
	defer hb.Close()
	did := syncs(t)
	if err := (Mac{}).Swap(ha, "x", hb, "y"); err != nil {
		t.Fatal(err)
	}
	want := []string{"fsync " + syncID(t, a), "fsync " + syncID(t, b), "full " + syncID(t, b)}
	if !slices.Equal(*did, want) {
		t.Errorf("wrote %v, want %v", *did, want)
	}
}

// A swap refused for permission, or because the app is on another volume
// than the installer's folder, is the app's folder not writable, which the
// person can put right; any other refusal is a failure.
func TestARefusedSwapSaysWhy(t *testing.T) {
	for _, errno := range []unix.Errno{unix.EACCES, unix.EPERM, unix.EXDEV} {
		if err := swapRefused(errno); CodeOf(err) != CodeNotWritable || !errors.Is(err, errno) {
			t.Errorf("%v: %v", errno, err)
		}
	}
	if err := swapRefused(unix.EIO); CodeOf(err) != CodeFailed {
		t.Errorf("EIO: %v", err)
	}
}

// A link at the mount point is no volume mounted there, wherever it leads:
// detach never ejects the volume a link planted there leads to.
func TestALinkIsNoMountPoint(t *testing.T) {
	if !mounted("/dev") {
		t.Fatal("/dev, a volume of its own, isn't taken as one")
	}
	link := filepath.Join(t.TempDir(), "mnt")
	if err := os.Symlink("/dev", link); err != nil {
		t.Fatal(err)
	}
	if mounted(link) {
		t.Error("a link to a volume is taken as a volume mounted at it")
	}
}

// The quarantine comes off everything in the copy, links themselves
// included, and off nothing a link leads to.
func TestUnquarantineFollowsNoLink(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	outside, inside, link := filepath.Join(root, "outside"), filepath.Join(app, "file"), filepath.Join(app, "link")
	for _, p := range []string{outside, inside} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil { //nolint:gosec // G306: a test's file
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	const q = "com.apple.quarantine"
	val := []byte("0083;00000000;Test;")
	for _, p := range []string{outside, inside, link} {
		if err := unix.Lsetxattr(p, q, val, 0); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if err := unquarantine(app); err != nil {
		t.Fatal(err)
	}
	has := func(p string) bool {
		_, err := unix.Lgetxattr(p, q, nil)
		return err == nil
	}
	if has(inside) || has(link) {
		t.Errorf("still quarantined: the file %v, the link %v", has(inside), has(link))
	}
	if !has(outside) {
		t.Error("the quarantine came off a file outside the copy, through a link")
	}
}
