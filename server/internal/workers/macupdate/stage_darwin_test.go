//go:build darwin

package macupdate

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// stageCase is a private folder, an image of an app, and where Stage
// mounts and copies it.
type stageCase struct {
	dir, dmg, mnt, dest string
}

func newStageCase(t *testing.T, src string) stageCase {
	t.Helper()
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	if src == "" {
		src = t.TempDir()
		makeApp(t, src, testID, "3.3.1")
	}
	dmg := filepath.Join(t.TempDir(), "image.dmg")
	createImage(t, dmg, "-volname", "WatchMyMedia", "-srcfolder", src, "-format", "UDZO")
	dir, err := Private(filepath.Join(t.TempDir(), "update"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, stageName), 0o700); err != nil {
		t.Fatal(err)
	}
	c := stageCase{dir: dir, dmg: dmg, mnt: filepath.Join(dir, "mount"), dest: filepath.Join(dir, stageName, AppName)}
	t.Cleanup(func() { _ = detach(c.mnt, c.dmg) })
	return c
}

// detached fails unless nothing is attached at c's mount point or of its
// image, and the mount point is gone. err is what Stage said: to say that it
// couldn't let go of the image is one failure, and to leave it attached and
// say nothing another.
func (c stageCase) detached(t *testing.T, err error) {
	t.Helper()
	if err != nil && strings.Contains(err.Error(), "detaching") {
		t.Fatalf("it couldn't let go of the image, and says so: %v", err)
	}
	if mounted(c.mnt) {
		t.Error("still mounted, and it said nothing")
	}
	letGo(t, c.mnt, c.dmg)
	if _, err := os.Lstat(c.mnt); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the mount point stays: %v", err)
	}
}

// hook sets afterAttach for the test.
func hook(t *testing.T, f func(mnt string)) {
	t.Helper()
	afterAttach = f
	t.Cleanup(func() { afterAttach = nil })
}

// This Mac attaches with diskutil from macOS 26 (hdiutil's attach and
// detach are deprecated there), hdiutil before; either way read-only, out
// of the Finder's sight and opening nothing.
func TestTheImageIsAttachedReadOnlyAndOutOfSight(t *testing.T) {
	for _, tc := range []struct {
		os       string
		diskutil bool
	}{{"26.0", true}, {"27.3", true}, {"30", true}, {"15.7.2", false}, {"14.0", false}, {"", false}} {
		if got := diskutilImages(tc.os); got != tc.diskutil {
			t.Errorf("macOS %q takes diskutil: %v", tc.os, got)
		}
	}
	tool, args := attachCommand("27.3", "/m", "/i.dmg")
	if got := append([]string{tool}, args...); !slices.Equal(got, []string{diskutil, "image", "attach", "--readOnly", "--nobrowse", "--mountPoint", "/m", "/i.dmg"}) {
		t.Errorf("on 27.3: %v", got)
	}
	tool, args = attachCommand("15.7", "/m", "/i.dmg")
	if got := append([]string{tool}, args...); !slices.Equal(got, []string{hdiutil, "attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", "/m", "/i.dmg"}) {
		t.Errorf("on 15.7: %v", got)
	}
	for _, tc := range []struct {
		os    string
		force bool
		want  []string
	}{
		{"27.3", false, []string{diskutil, "eject", "/m"}},
		{"27.3", true, []string{diskutil, "eject", "force", "/m"}},
		{"15.7", false, []string{hdiutil, "detach", "/m"}},
		{"15.7", true, []string{hdiutil, "detach", "-force", "/m"}},
	} {
		tool, args := detachCommand(tc.os, "/m", tc.force)
		if got := append([]string{tool}, args...); !slices.Equal(got, tc.want) {
			t.Errorf("detaching on %s, force %v: %v", tc.os, tc.force, got)
		}
	}

	c := newStageCase(t, "")
	t.Logf("this Mac runs macOS %s and attaches with %s", Mac{}.OS(), map[bool]string{true: "diskutil", false: "hdiutil"}[diskutilImages(Mac{}.OS())])
	looked := false
	hook(t, func(mnt string) {
		looked = true
		var st unix.Statfs_t
		if err := unix.Statfs(mnt, &st); err != nil {
			t.Error(err)
			return
		}
		if st.Flags&unix.MNT_RDONLY == 0 {
			t.Error("attached writable")
		}
		if st.Flags&unix.MNT_DONTBROWSE == 0 {
			t.Error("attached where the Finder shows it")
		}
	})
	if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
		t.Fatal(err)
	}
	if !looked {
		t.Error("never attached")
	}
	if v := versionOf(t, c.dest); v != "3.3.1" {
		t.Errorf("copied %q", v)
	}
	c.detached(t, nil)
}

// The image is detached on every way out of Stage: stopped part way, with
// a file on it held open (forced off), or failing.
func TestStageDetachesOnEveryWayOut(t *testing.T) {
	t.Run("stopped", func(t *testing.T) {
		c := newStageCase(t, "")
		ctx, cancel := context.WithCancel(context.Background())
		hook(t, func(string) { cancel() })
		err := (Mac{}).Stage(ctx, c.dmg, c.mnt, c.dest)
		if err == nil {
			t.Error("copied once stopped")
		}
		c.detached(t, err)
	})
	t.Run("busy", func(t *testing.T) {
		c := newStageCase(t, "")
		var held *os.File
		hook(t, func(mnt string) {
			f, err := os.Open(filepath.Join(mnt, AppName, "Contents", "Info.plist"))
			if err != nil {
				t.Error(err)
				return
			}
			held = f
		})
		if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
			t.Fatal(err)
		}
		if held == nil {
			t.Fatal("nothing held open")
		}
		defer func() { _ = held.Close() }()
		c.detached(t, nil)
	})
	t.Run("not mounted", func(t *testing.T) {
		// What attaching left at the mount point isn't the image: here
		// the volume went, and an app was put in the folder.
		c := newStageCase(t, "")
		hook(t, func(mnt string) {
			if err := eject(mnt, c.dmg); err != nil {
				t.Error(err)
			}
			if err := os.MkdirAll(filepath.Join(mnt, AppName, "Contents"), 0o700); err != nil {
				t.Error(err)
			}
		})
		err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest)
		if err == nil || !strings.Contains(err.Error(), "didn't mount") {
			t.Errorf("%v", err)
		}
		if _, err := os.Lstat(c.dest); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("copied what was in the folder: %v", err)
		}
		_ = os.RemoveAll(c.mnt)
	})
}

// holdDisk opens the disk of the image at dmg, as the system's own services
// do, and gives its device.
func holdDisk(t *testing.T, dmg string) (disk string, held *os.File) {
	t.Helper()
	var disks []string
	if !soon(func() bool { disks = disksOf(t, dmg); return len(disks) == 1 }) {
		t.Fatalf("%s is attached as %q", dmg, disks)
	}
	held, err := os.Open(disks[0])
	if err != nil {
		t.Fatal(err)
	}
	return disks[0], held
}

// waits stands in for the waits between tries to eject, for the test.
func waits(t *testing.T, f func(n int)) {
	t.Helper()
	was, n := ejectWait, 0
	ejectWait = func(time.Duration) { n++; f(n) }
	t.Cleanup(func() { ejectWait = was })
}

// Something that has the image's disk open when it is ejected has its
// volume taken off and the image left attached, with nothing at the mount
// point to name it by. It is ejected once the disk is let go of, and the
// app copied out of it is used.
func TestAnImageWhoseDiskIsOpenIsEjectedOnceItIsnt(t *testing.T) {
	c := newStageCase(t, "")
	var held *os.File
	hook(t, func(string) { _, held = holdDisk(t, c.dmg) })
	tries := 0
	waits(t, func(n int) {
		tries = n
		if mounted(c.mnt) {
			t.Error("the volume is still on: this isn't the case the test is for")
		}
		if n == 3 {
			_ = held.Close()
		}
	})
	if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
		t.Fatal(err)
	}
	if tries != 3 {
		t.Errorf("waited %d times, want 3", tries)
	}
	if v := versionOf(t, c.dest); v != "3.3.1" {
		t.Errorf("copied %q", v)
	}
	c.detached(t, nil)
}

// A disk that is never let go of is given up on, and said.
func TestAnImageThatCantBeEjectedIsSaid(t *testing.T) {
	c := newStageCase(t, "")
	var disk string
	var held *os.File
	hook(t, func(string) { disk, held = holdDisk(t, c.dmg) })
	all, tries := ejectWaits, 0
	ejectWaits = all[:3]
	t.Cleanup(func() { ejectWaits = all })
	waits(t, func(n int) { tries = n })
	err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest)
	_ = held.Close()
	ejectDisk(t, disk)
	if CodeOf(err) != CodeFailed || !strings.Contains(err.Error(), "detaching image.dmg") {
		t.Errorf("%v", err)
	}
	if tries != 3 {
		t.Errorf("waited %d times, want 3", tries)
	}
}

// An image is let go of when the system no longer has it, not when a tool
// says so: one that says so without is asked again, and what is still attached
// in the end is said.
func TestAToolsWordIsNotTaken(t *testing.T) {
	says := func(t *testing.T, times int) (asked *int) {
		t.Helper()
		asked = new(int)
		ejectCommand = func(osVersion, at string, force bool) (string, []string) {
			if *asked++; *asked <= times {
				return "/usr/bin/true", nil
			}
			return detachCommand(osVersion, at, force)
		}
		t.Cleanup(func() { ejectCommand = detachCommand })
		return asked
	}
	t.Run("twice", func(t *testing.T) {
		c := newStageCase(t, "")
		tries, asked := 0, says(t, 2)
		waits(t, func(n int) { tries = n })
		if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
			t.Fatal(err)
		}
		if tries < 2 || *asked < 3 {
			t.Errorf("asked %d times, after %d waits", *asked, tries)
		}
		c.detached(t, nil)
	})
	t.Run("always", func(t *testing.T) {
		c := newStageCase(t, "")
		asked := says(t, 1000)
		waits(t, func(int) {})
		err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest)
		if CodeOf(err) != CodeFailed || !strings.Contains(err.Error(), "detaching image.dmg: the image is still attached") {
			t.Errorf("%v", err)
		}
		if *asked != len(ejectWaits)+1 {
			t.Errorf("asked %d times, want %d", *asked, len(ejectWaits)+1)
		}
	})
}

// An image an earlier run left attached with nothing mounted, which no mount
// point tells of, is let go of before the next update: this version's, and
// another's in the updater's folder. One that is somebody else's stays.
func TestAnImageLeftUnmountedIsFreed(t *testing.T) {
	c, other := newStageCase(t, ""), newStageCase(t, "")
	earlier := filepath.Join(c.dir, "earlier.dmg") // a copy: a file that is attached isn't attached again
	sh(t, "/bin/cp", other.dmg, earlier)
	unmounted := func(dmg string) {
		t.Helper()
		mnt := filepath.Join(t.TempDir(), "mount")
		if err := os.Mkdir(mnt, 0o700); err != nil {
			t.Fatal(err)
		}
		command, args := attachCommand(Mac{}.OS(), mnt, dmg)
		sh(t, command, args...)
		sh(t, diskutil, "unmount", "force", mnt)
		if mounted(mnt) || !soon(func() bool { return len(disksOf(t, dmg)) == 1 }) {
			t.Fatalf("%s is attached as %q, mounted %v", dmg, disksOf(t, dmg), mounted(mnt))
		}
	}
	for _, dmg := range []string{c.dmg, earlier, other.dmg} {
		unmounted(dmg)
	}
	if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
		t.Fatal(err)
	}
	c.detached(t, nil)
	letGo(t, earlier)
	if disks := disksOf(t, other.dmg); len(disks) != 1 {
		t.Errorf("somebody else's image is attached as %q", disks)
	}
}

// What the system lists of an image: its file by its real name, its whole
// disk, which comes first, and where its volumes are.
func TestImagesIn(t *testing.T) {
	folder, _ := filepath.EvalSymlinks(t.TempDir())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	found, err := imagesIn([]byte(`<?xml version="1.0"?><plist version="1.0"><dict>
<key>framework</key><string>1</string>
<key>images</key><array>
<dict><key>image-path</key><string>` + link + `/a.dmg</string><key>writeable</key><false/>
<key>system-entities</key><array>
<dict><key>content-hint</key><string>GUID_partition_scheme</string><key>dev-entry</key><string>/dev/disk7</string></dict>
<dict><key>dev-entry</key><string>/dev/disk8s1</string><key>mount-point</key><string>` + link + `/mount</string></dict>
</array></dict>
<dict><key>image-path</key><string>/elsewhere/b.dmg</string><key>system-entities</key><array><dict><key>dev-entry</key><string>/dev/disk9</string></dict></array></dict>
<dict><key>image-path</key><string>/elsewhere/going.dmg</string><key>system-entities</key><array/></dict>
</array></dict></plist>`))
	if err != nil || len(found) != 2 {
		t.Fatalf("%+v, %v", found, err)
	}
	if a := found[0]; a.file != folder+"/a.dmg" || a.disk != "/dev/disk7" || !slices.Equal(a.mounts, []string{folder + "/mount"}) {
		t.Errorf("%+v", a)
	}
	if b := found[1]; b.file != "/elsewhere/b.dmg" || b.disk != "/dev/disk9" || b.mounts != nil {
		t.Errorf("%+v", b)
	}
	for _, c := range []struct {
		mnt, dmg string
		has      []bool
	}{
		{folder + "/other/mount", folder + "/a.dmg", []bool{true, false}},   // by its file
		{link + "/mount", "/elsewhere/c.dmg", []bool{true, false}},          // by its folder, and where it is mounted
		{folder + "/other/mount", "/elsewhere/c.dmg", []bool{false, false}}, // neither
	} {
		for i, img := range found {
			if got := newAttachment(c.mnt, c.dmg).has(img); got != c.has[i] {
				t.Errorf("%s at %s has %s: %v", c.dmg, c.mnt, img.file, got)
			}
		}
	}
	if _, err := imagesIn([]byte("no list")); err == nil {
		t.Error("no error for what is no list")
	}
}

// The system gives a gone disk's name to the next one attached, which is
// never ejected in its place.
func TestADeviceIsItsOwn(t *testing.T) {
	p := filepath.Join(t.TempDir(), "disk9s1")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	d := device{path: p, file: file}
	if !d.there() {
		t.Error("it is there")
	}
	next := p + ".next"
	if err := os.WriteFile(next, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, p); err != nil {
		t.Fatal(err)
	}
	if d.there() {
		t.Error("another of its name is taken for it")
	}
	if (device{path: p}).there() || (device{}).there() {
		t.Error("one never seen is taken to be there")
	}
	// A folder with nothing mounted on it is on this Mac's own disk, which
	// is no image's.
	if d := deviceOf(t.TempDir()); d.path != "" || d.there() {
		t.Errorf("a folder is taken to be mounted from %s", d.path)
	}
}

// An image an earlier run left attached at the mount point (the daemon
// was killed while it copied) is detached first.
func TestAStaleMountIsFreed(t *testing.T) {
	c := newStageCase(t, "")
	if err := os.Mkdir(c.mnt, 0o700); err != nil {
		t.Fatal(err)
	}
	tool, args := attachCommand(Mac{}.OS(), c.mnt, c.dmg)
	sh(t, tool, args...)
	if !mounted(c.mnt) {
		t.Fatal("the stale image isn't mounted")
	}
	if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
		t.Fatal(err)
	}
	c.detached(t, nil)
	// And a file at the mount point's name is no mount point.
	if err := os.WriteFile(c.mnt, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(c.dest); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
		t.Fatal(err)
	}
	c.detached(t, nil)
}

// An image whose app is a link (to another app in it) is refused, and so
// is the copy keeping the image's access lists or quarantine.
func TestTheImagesAppIsCopiedAsItself(t *testing.T) {
	t.Run("a link", func(t *testing.T) {
		src := t.TempDir()
		real := filepath.Join(src, "Real")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		makeApp(t, real, testID, "3.3.1")
		if err := os.Symlink(filepath.Join("Real", AppName), filepath.Join(src, AppName)); err != nil {
			t.Fatal(err)
		}
		c := newStageCase(t, src)
		err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest)
		if CodeOf(err) != CodeNotSigned {
			t.Errorf("%v", err)
		}
		if _, err := os.Lstat(c.dest); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("copied: %v", err)
		}
		c.detached(t, err)
	})
	t.Run("access lists and quarantine", func(t *testing.T) {
		src := t.TempDir()
		app := makeApp(t, src, testID, "3.3.1")
		notes := filepath.Join(app, "Contents", "Resources", "notes.txt")
		sh(t, "xattr", "-w", "com.apple.quarantine", "0081;00000000;Test;", notes)
		sh(t, "chmod", "+a", "group:everyone allow write", notes)
		c := newStageCase(t, src)
		// The image keeps both on macOS 27.3; what this system's image
		// leaves out can't be checked.
		var quarantined, listed bool
		hook(t, func(mnt string) {
			on := filepath.Join(mnt, AppName, "Contents", "Resources", "notes.txt")
			quarantined, listed = hasQuarantine(on), hasACL(t, on)
		})
		if err := (Mac{}).Stage(context.Background(), c.dmg, c.mnt, c.dest); err != nil {
			t.Fatal(err)
		}
		if !quarantined && !listed {
			t.Skip("this system's images keep neither a quarantine nor an access list")
		}
		copied := filepath.Join(c.dest, "Contents", "Resources", "notes.txt")
		if quarantined && hasQuarantine(copied) {
			t.Error("the copy keeps the quarantine")
		}
		if listed && hasACL(t, copied) {
			t.Error("the copy keeps the access list")
		}
		t.Logf("the image kept a quarantine %v, an access list %v", quarantined, listed)
		c.detached(t, nil)
	})
}

func hasQuarantine(path string) bool {
	_, err := unix.Lgetxattr(path, "com.apple.quarantine", nil)
	return err == nil
}

// Own gives every file and folder of the copy, top to bottom, the
// installed app's owner and group, a link itself and never what it leads
// to, and takes write away from the group and others.
func TestOwnGivesTheAppsOwnerAndTakesWriteAway(t *testing.T) {
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	gid := -1
	for _, g := range groups {
		if g != os.Getgid() {
			gid = g
			break
		}
	}
	if gid < 0 {
		t.Skip("this account is in no other group")
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	app := filepath.Join(root, "Applications", AppName)
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(app, -1, gid); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outside, 0o666); err != nil {
		t.Fatal(err)
	}
	var before unix.Stat_t
	if err := unix.Stat(outside, &before); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(root, "stage", AppName)
	deep := filepath.Join(staged, "Contents", "Resources", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(staged, "Contents", "Resources", "tool")
	for path, mode := range map[string]os.FileMode{exe: 0o777, filepath.Join(deep, "file"): 0o666} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(deep, 0o777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(staged, "Contents", "Resources", "out")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Own(staged, app); err != nil {
		t.Fatal(err)
	}
	n := 0
	_ = filepath.WalkDir(staged, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		n++
		var st unix.Stat_t
		if err := unix.Lstat(p, &st); err != nil {
			t.Fatal(err)
		}
		if int(st.Uid) != os.Geteuid() || int(st.Gid) != gid {
			t.Errorf("%s is %d:%d", p, st.Uid, st.Gid)
		}
		if st.Mode&syscall.S_IFMT != syscall.S_IFLNK && st.Mode&0o022 != 0 {
			t.Errorf("%s is %o", p, st.Mode&0o7777)
		}
		return nil
	})
	if n != 7 {
		t.Errorf("walked %d", n)
	}
	if fi, err := os.Stat(exe); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("the program is %v %v", fi.Mode(), err)
	}
	var st unix.Stat_t
	if err := unix.Stat(outside, &st); err != nil || st.Gid != before.Gid || st.Mode&0o777 != 0o666 {
		t.Errorf("what the link leads to was changed: %d %o %v", st.Gid, st.Mode&0o777, err)
	}
}

// As the person logged in, a copy can't be given another account: an app
// that isn't theirs (as one an administrator installed as root) is refused
// rather than replaced with a copy that is theirs.
func TestOwnRefusesWhatItCantGiveTheAppsOwner(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can give any owner")
	}
	var st unix.Stat_t
	if err := unix.Lstat("/usr", &st); err != nil || int(st.Uid) == os.Geteuid() {
		t.Skipf("/usr isn't another account's: %v", err)
	}
	staged := filepath.Join(t.TempDir(), AppName)
	if err := os.MkdirAll(filepath.Join(staged, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Own(staged, "/usr"); CodeOf(err) != CodeNotWritable {
		t.Errorf("given to %d:%d: %v", st.Uid, st.Gid, err)
	}
}

// A file of the copy swapped for a link after Own looked at it (by another
// process, as the copy is written) is changed as the link, never through
// it: what it leads to keeps its mode.
func TestOwnChangesNothingThroughALinkSwappedIn(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	app := filepath.Join(root, "Applications", AppName)
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	staged := filepath.Join(root, "stage", AppName)
	file := filepath.Join(staged, "Contents", "file")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{outside, file} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	owning = func(p string) {
		if p != file {
			return
		}
		if err := os.Remove(file); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(outside, file); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { owning = nil })
	_ = (Mac{}).Own(staged, app)
	if fi, err := os.Stat(outside); err != nil || fi.Mode().Perm() != 0o666 {
		t.Errorf("what the link leads to was changed: %v %v", fi.Mode(), err)
	}
}

// As the person logged in, an app whose group they aren't in (made in
// /Users/Shared or /private/tmp, where what is made takes the folder's
// group, wheel) is replaced all the same: the copy keeps their group.
func TestOwnKeepsTheAccountsGroupWhereItMust(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can give any group")
	}
	apps, err := os.MkdirTemp("/private/tmp", "wmm-own-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(apps) })
	var st unix.Stat_t
	if err := unix.Stat(apps, &st); err != nil {
		t.Fatal(err)
	}
	if groups, _ := os.Getgroups(); slices.Contains(groups, int(st.Gid)) {
		t.Skipf("this account is in the folder's group (%d)", st.Gid)
	}
	app := filepath.Join(apps, AppName)
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := Private(filepath.Join(apps, "update"))
	if err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(dir, stageName, AppName)
	if err := os.MkdirAll(filepath.Join(staged, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(staged, -1, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Writable(app, dir); err != nil {
		t.Fatalf("Writable: %v", err)
	}
	if err := (Mac{}).Own(staged, app); err != nil {
		t.Errorf("an app of this account's, in a group it isn't in: %v", err)
	}
}

// codesign is strict: a link out of the bundle is refused. And the helper
// the launch daemon runs is a file of the bundle's own, never a link,
// though codesign follows one to what it leads to.
func TestCheckRefusesWhatCodesignAloneWouldTake(t *testing.T) {
	if testing.Short() {
		t.Skip("runs codesign")
	}
	ctx := context.Background()
	fs := newFeedServer(t)
	app := makeApp(t, t.TempDir(), testID, "3.3.1")
	if err := os.Symlink("/etc/hosts", filepath.Join(app, "Contents", "Resources", "hosts")); err != nil {
		t.Fatal(err)
	}
	sh(t, "codesign", "--force", "--sign", "-", app)
	if err := (Mac{}).Check(ctx, app, testTrust(fs), "3.3.1"); CodeOf(err) != CodeNotSigned {
		t.Errorf("a link out of the bundle: %v", err)
	}

	app = makeApp(t, t.TempDir(), testID, "3.3.1")
	helper := filepath.Join(app, "Contents", "Helpers", "watchmymedia")
	elsewhere := filepath.Join(app, "Contents", "Resources", "helper")
	if err := os.Rename(helper, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../Resources/helper", helper); err != nil {
		t.Fatal(err)
	}
	sh(t, "codesign", "--force", "--sign", "-", app)
	// codesign on macOS 27.3 takes it, following the link.
	for _, args := range [][]string{
		{"--verify", "--deep", "--strict", "-R=identifier \"" + testID + "\"", app},
		{"--verify", "--strict", "-R=identifier \"watchmymedia\"", helper},
	} {
		if out, err := exec.CommandContext(context.Background(), "codesign", args...).CombinedOutput(); err != nil {
			t.Logf("codesign refuses it here too: %v %s", err, out)
		}
	}
	if err := (Mac{}).Check(ctx, app, testTrust(fs), "3.3.1"); CodeOf(err) != CodeNotSigned || !strings.Contains(err.Error(), "helper") {
		t.Errorf("a helper that is a link: %v", err)
	}
}

// A file of the copy that also has a name outside it, which another
// process of the account made while it was staged, is refused: through
// that name it could be changed once checked. codesign takes it.
func TestCheckRefusesAFileLinkedFromOutside(t *testing.T) {
	if testing.Short() {
		t.Skip("runs codesign")
	}
	ctx := context.Background()
	fs := newFeedServer(t)
	root := t.TempDir()
	app := makeApp(t, root, testID, "3.3.1")
	if err := (Mac{}).Check(ctx, app, testTrust(fs), "3.3.1"); err != nil {
		t.Fatalf("the app as made: %v", err)
	}
	link := filepath.Join(root, "helper-link")
	if err := os.Link(filepath.Join(app, "Contents", "Helpers", "watchmymedia"), link); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, "codesign", "--verify", "--deep", "--strict", app).CombinedOutput(); err != nil {
		t.Logf("codesign refuses it here too: %v %s", err, out)
	}
	err := (Mac{}).Check(ctx, app, testTrust(fs), "3.3.1")
	if CodeOf(err) != CodeNotSigned || !strings.Contains(err.Error(), "outside the app") {
		t.Errorf("a helper with a name outside the app: %v", err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Check(ctx, app, testTrust(fs), "3.3.1"); err != nil {
		t.Errorf("once that name is gone: %v", err)
	}
}

// The new app is put in place only from the disk the installed app is on:
// a rename can't swap across disks.
func TestWritableNeedsTheSameDisk(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	img := filepath.Join(t.TempDir(), "rw.dmg")
	createImage(t, img, "-size", "8m", "-fs", "HFS+", "-volname", "Other")
	vol, _ := filepath.EvalSymlinks(t.TempDir())
	vol = filepath.Join(vol, "vol")
	if err := os.Mkdir(vol, 0o700); err != nil {
		t.Fatal(err)
	}
	tool, args := attachCommand(Mac{}.OS(), vol, img)
	if diskutilImages(Mac{}.OS()) {
		args = slices.DeleteFunc(args, func(a string) bool { return a == "--readOnly" })
	} else {
		args = slices.DeleteFunc(args, func(a string) bool { return a == "-readonly" })
	}
	sh(t, tool, args...)
	t.Cleanup(func() { _ = detach(vol, img) })
	app := filepath.Join(vol, AppName)
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := Private(filepath.Join(t.TempDir(), "update"))
	if err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Writable(app, dir); CodeOf(err) != CodeNotWritable || !strings.Contains(err.Error(), "same disk") {
		t.Errorf("an app on another disk: %v", err)
	}
}

// The system's tools get an environment of their own, none of the
// installer's, and are stopped with all they started past their time.
func TestToolsRunAloneAndInTime(t *testing.T) {
	t.Setenv("DYLD_INSERT_LIBRARIES", "/nowhere.dylib")
	t.Setenv("WMM_TEST_SECRET", "x")
	out, err := run(context.Background(), time.Minute, "/usr/bin/env")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(strings.TrimSpace(string(out)), "\n"); !slices.Equal(got, toolEnv) {
		t.Errorf("the tool's environment: %q", got)
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	start := time.Now()
	_, err = run(context.Background(), 300*time.Millisecond, "/bin/sh", "-c", "/bin/sleep 60 & echo $! > "+pidFile+"; /bin/sleep 60")
	if err == nil || !strings.Contains(err.Error(), "took longer") {
		t.Errorf("past its time: %v", err)
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("stopped after %s", took)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("what the tool started outlived it")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Another process of the installer's own account rewrites the staged
// helper while the plays are waited for: it is found before the swap,
// and the installed app is left as it was.
func TestATamperedCopyIsNotInstalled(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: makeImage(t, testID, "3.3.1")})
	root := t.TempDir()
	apps := filepath.Join(root, "Applications")
	if err := os.Mkdir(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	app := makeApp(t, apps, testID, "3.3.0")
	in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
		Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: Mac{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	quiesce := func(context.Context) (func(), error) {
		dir, _ := filepath.EvalSymlinks(in.Dir)
		helper := filepath.Join(dir, stageName, AppName, "Contents", "Helpers", "watchmymedia")
		if err := os.WriteFile(helper, []byte("#!/bin/sh\necho not WatchMyMedia's\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return func() {}, nil
	}
	if err := in.Install(context.Background(), "3.3.1", quiesce); CodeOf(err) != CodeNotSigned {
		t.Errorf("%v", err)
	}
	if v := versionOf(t, app); v != "3.3.0" {
		t.Errorf("installed %s", v)
	}
	sh(t, "codesign", "--verify", "--deep", "--strict", app)
}

// Check takes the app's own folder, never a link to one, which codesign
// and the others would follow.
func TestCheckRefusesALinkToAnApp(t *testing.T) {
	if testing.Short() {
		t.Skip("runs codesign")
	}
	fs := newFeedServer(t)
	root := t.TempDir()
	real := makeApp(t, filepath.Join(root, "elsewhere"), testID, "3.3.1")
	link := filepath.Join(root, AppName)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := (Mac{}).Check(context.Background(), real, testTrust(fs), "3.3.1"); err != nil {
		t.Fatalf("the app itself: %v", err)
	}
	if err := (Mac{}).Check(context.Background(), link, testTrust(fs), "3.3.1"); CodeOf(err) != CodeNotSigned {
		t.Errorf("a link at the app's place: %v", err)
	}
}

// linkAtSwap puts a link to a good copy outside the private folder at the
// staged name as the swap comes (after the last check of the copy's
// identity), as another process of the person's account could.
type linkAtSwap struct {
	Mac
	t     *testing.T
	other string
	n     int
}

func (l *linkAtSwap) Swap(from *os.File, name string, to *os.File, toName string) error {
	if l.n++; l.n == 1 {
		linkInstead(l.t, from, name, l.other)
	}
	return l.Mac.Swap(from, name, to, toName)
}

// A link swapped in for the checked copy is swapped back out: the app's
// name never holds a link to a folder the person's other processes can
// change.
func TestALinkSwappedInIsSwappedBack(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: makeImage(t, testID, "3.3.1")})
	root := t.TempDir()
	apps := filepath.Join(root, "Applications")
	if err := os.Mkdir(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	app := makeApp(t, apps, testID, "3.3.0")
	other := makeApp(t, filepath.Join(root, "mine"), testID, "3.3.1")
	sys := &linkAtSwap{t: t, other: other}
	in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
		Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: sys, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	err := in.Install(context.Background(), "3.3.1", func(context.Context) (func(), error) { return func() {}, nil })
	if CodeOf(err) != CodeFailed || !strings.Contains(err.Error(), "put back") {
		t.Errorf("a link swapped in: %v", err)
	}
	if sys.n != 2 {
		t.Errorf("%d swaps, not the swap and the one back", sys.n)
	}
	if fi, err := os.Lstat(app); err != nil || !fi.IsDir() {
		t.Errorf("the installed app is %v (%v)", fi, err)
	}
	if v := versionOf(t, app); v != "3.3.0" {
		t.Errorf("installed %s", v)
	}
}

// In the app's way the staging folder is the person's: another process of
// that account can open a file of the staged copy before its checks and
// write through it after them, once the app is in place. The next start
// checks the app again before anything runs from it, finds it changed and
// puts the old app back; a hard link made while it was staged is refused
// before the swap.
func TestTheNextStartPutsBackAnAppWrittenAfterItsChecks(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: makeImage(t, testID, "3.3.1")})
	root := t.TempDir()
	apps := filepath.Join(root, "Applications")
	if err := os.Mkdir(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	app := makeApp(t, apps, testID, "3.3.0")
	in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
		Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: Mac{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	staged := func(parts ...string) string {
		dir, _ := filepath.EvalSymlinks(in.Dir)
		return filepath.Join(append([]string{dir, stageName, AppName, "Contents"}, parts...)...)
	}

	// A hard link made while the plays are waited for.
	link := filepath.Join(root, "notes-link")
	err := in.Install(context.Background(), "3.3.1", func(context.Context) (func(), error) {
		if err := os.Link(staged("Resources", "notes.txt"), link); err != nil {
			t.Fatal(err)
		}
		return func() {}, nil
	})
	if CodeOf(err) != CodeNotSigned || !strings.Contains(err.Error(), "outside the app") {
		t.Errorf("a hard link made while staged: %v", err)
	}
	if v := versionOf(t, app); v != "3.3.0" {
		t.Errorf("installed %s", v)
	}

	// A descriptor opened while the plays are waited for, written once the
	// app is in place.
	in.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	var held *os.File
	err = in.Install(context.Background(), "3.3.1", func(context.Context) (func(), error) {
		f, err := os.OpenFile(staged("Helpers", "watchmymedia"), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		held = f
		return func() {}, nil
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	defer func() { _ = held.Close() }()
	if _, err := held.WriteAt([]byte("#!/bin/sh\necho not WatchMyMedia's\n"), 0); err != nil {
		t.Fatal(err)
	}
	if v := versionOf(t, app); v != "3.3.1" {
		t.Fatalf("installed %s", v)
	}
	in.Running = "3.3.1"
	if err := in.Confirm(context.Background()); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("the next start: %v", err)
	}
	if v := versionOf(t, app); v != "3.3.0" {
		t.Errorf("installed %s, not the old app put back", v)
	}
	sh(t, "codesign", "--verify", "--deep", "--strict", app)
	dir, _ := filepath.EvalSymlinks(in.Dir)
	rec := loadRecord(dir)
	if tr := rec.try("3.3.1"); tr == nil || tr.Code != CodeNotSigned {
		t.Errorf("recorded %+v", tr)
	}
}

// The image is mounted only on a mount point made new: a folder, or a link
// to one elsewhere, put there once the last was freed is never mounted on.
func TestTheMountPointIsMadeNew(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	elsewhere := filepath.Join(root, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, put := range map[string]func(mnt string) error{
		"a folder":      func(mnt string) error { return os.Mkdir(mnt, 0o700) },
		"a link to one": func(mnt string) error { return os.Symlink(elsewhere, mnt) },
	} {
		mnt := filepath.Join(root, "mount")
		_ = os.RemoveAll(mnt)
		freed = func(m string) {
			if err := put(m); err != nil {
				t.Error(err)
			}
		}
		err := (Mac{}).Stage(t.Context(), filepath.Join(root, "none.dmg"), mnt, filepath.Join(root, "stage", AppName))
		if err == nil || !strings.Contains(err.Error(), "the mount point") {
			t.Errorf("%s at the mount point: %v", name, err)
		}
	}
	freed = nil
}

// A helper rewritten through a descriptor held from staging, after every
// check, would run at the next start with its own check inside it. The Mac
// app checks the worker program's signature before it runs it and refuses
// that one, as codesign does here against the helper's requirement, then
// runs the kept app's program, which passes the same check, to put the old
// app back (PutBack): the written helper goes with the refused app.
func TestARefusedHelperHasTheKeptAppPutBack(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images")
	}
	fs := newFeedServer(t)
	fs.add(release{version: "3.3.1", body: makeImage(t, testID, "3.3.1")})
	root := t.TempDir()
	apps := filepath.Join(root, "Applications")
	if err := os.Mkdir(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	app := makeApp(t, apps, testID, "3.3.0")
	ctx := context.Background()
	in := &Installer{App: app, Dir: filepath.Join(root, "update"), Running: "3.3.0",
		Trust: testTrust(fs), Fetch: fs.fetcher(), Sys: Mac{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var held *os.File
	err := in.Install(ctx, "3.3.1", func(context.Context) (func(), error) {
		dir, _ := filepath.EvalSymlinks(in.Dir)
		f, err := os.OpenFile(filepath.Join(dir, stageName, AppName, "Contents", "Helpers", HelperName), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		held = f
		return func() {}, nil
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	t.Cleanup(func() { _ = held.Close() })
	if err := held.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := held.WriteAt([]byte("#!/bin/sh\nexit 0\n"), 0); err != nil {
		t.Fatal(err)
	}
	refused := func(app string) error {
		_, err := run(ctx, checkTime, codesign, "--verify", "--strict", "-R="+in.Trust.Helper, filepath.Join(app, "Contents", "Helpers", HelperName))
		return err
	}
	if refused(app) == nil {
		t.Fatal("the helper written after the checks passes the app's check")
	}
	dir, _ := filepath.EvalSymlinks(in.Dir)
	kept := filepath.Join(dir, keptName, AppName)
	if err := refused(kept); err != nil {
		t.Fatalf("the kept app's helper fails the app's check: %v", err)
	}
	in.Running, in.App = "3.3.0", kept
	if err := in.PutBack(ctx, "3.3.1", func(context.Context) (func(), error) { return func() {}, nil }); err != nil {
		t.Fatal(err)
	}
	if v := versionOf(t, app); v != "3.3.0" || refused(app) != nil || in.App != app {
		t.Errorf("installed %s, its helper refused: %v", v, refused(app))
	}
	r := loadRecord(dir)
	if tr := r.try("3.3.1"); tr == nil || tr.Code != CodeNotSigned || tr.Detail != DetailHelper {
		t.Errorf("recorded %+v", tr)
	}
	if _, err := os.Lstat(filepath.Join(dir, keptName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refused app stays: %v", err)
	}
}
