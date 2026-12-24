//go:build darwin

package macupdate

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The system's tools, by absolute path, each with a limit on how long it
// may take.
const (
	hdiutil  = "/usr/bin/hdiutil"
	diskutil = "/usr/sbin/diskutil"
	ditto    = "/usr/bin/ditto"
	codesign = "/usr/bin/codesign"
	spctl    = "/usr/sbin/spctl"
	plutil   = "/usr/bin/plutil"
	chmod    = "/bin/chmod"

	attachTime = 10 * time.Minute
	detachTime = time.Minute
	copyTime   = 10 * time.Minute
	checkTime  = 10 * time.Minute
)

// Mac is the System of this Mac.
type Mac struct{}

// toolEnv is the whole of the tools' environment: nothing of the
// installer's, which a launch daemon's plist or the person's shell set.
var toolEnv = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C"}

// run runs tool with args in a clean environment, from /, with nothing on
// its input, and fails with what it said when it fails or takes longer
// than limit.
func run(ctx context.Context, limit time.Duration, tool string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...) //nolint:gosec // G204: the system's own tools, by absolute path
	cmd.Env = toolEnv
	cmd.Dir = "/"
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	// What it starts goes with it: hdiutil's helpers outlive hdiutil.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Run(); err != nil {
		said := strings.TrimSpace(errs.String())
		if len(said) > 400 {
			said = said[:400] + "…"
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s took longer than %s", filepath.Base(tool), limit)
		}
		return nil, fmt.Errorf("%s: %w: %s", filepath.Base(tool), err, said)
	}
	return out.Bytes(), nil
}

// Writable fails unless the installer, running as its own account, can
// write app and the folder app is in, and its private folder dir is on
// the same disk, where the staged copy can be swapped in. It never asks
// for a password: an app that isn't this account's to replace says so.
func (Mac) Writable(app, dir string) error {
	var st, parent, own unix.Stat_t
	if err := unix.Lstat(app, &st); err != nil {
		return fail(CodeNotWritable, "the installed app: %w", err)
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return fail(CodeNotWritable, "%s isn't a folder", app)
	}
	folder := filepath.Dir(app)
	for _, p := range []string{folder, app} {
		if err := unix.Access(p, unix.W_OK); err != nil {
			return fail(CodeNotWritable, "%s can't be written by this account: %w", p, err)
		}
	}
	if err := unix.Stat(folder, &parent); err != nil {
		return fail(CodeNotWritable, "%s: %w", folder, err)
	}
	if err := unix.Stat(dir, &own); err != nil {
		return fail(CodeFailed, "%s: %w", dir, err)
	}
	if parent.Dev != own.Dev || st.Dev != own.Dev {
		return fail(CodeNotWritable, "%s isn't on the same disk as %s", app, dir)
	}
	return nil
}

// freed, when set, is called once Stage has freed the mount point, before
// it makes it; tests stand in.
var freed func(mnt string)

// Stage mounts dmg read-only, out of sight and without opening anything, at
// mnt, a folder made new in the private folder, copies the app in it to
// dest with ditto, and detaches it whatever happens.
func (Mac) Stage(ctx context.Context, dmg, mnt, dest string) (err error) {
	if err := freeMountPoint(mnt, dmg); err != nil {
		return fail(CodeFailed, "the mount point: %w", err)
	}
	if freed != nil {
		freed(mnt)
	}
	// Made new: what was put there since (a folder, a link to one
	// elsewhere) is never mounted on.
	if err := os.Mkdir(mnt, 0o700); err != nil {
		return fail(CodeFailed, "the mount point: %w", err)
	}
	tool, args := attachCommand(Mac{}.OS(), mnt, dmg)
	_, err = run(ctx, attachTime, tool, args...)
	// Detached on every way out: an attach stopped part way (its time ran
	// out, or the install was stopped) may have attached the image all the
	// same. One attached after this is let go of by the next run.
	defer func() {
		if derr := detach(mnt, dmg); derr != nil {
			err = errors.Join(err, fail(CodeFailed, "detaching %s: %w", filepath.Base(dmg), derr))
		}
	}()
	if err != nil {
		return fail(CodeFailed, "mounting %s: %w", filepath.Base(dmg), err)
	}
	if afterAttach != nil {
		afterAttach(mnt)
	}
	if !mounted(mnt) {
		return fail(CodeFailed, "%s didn't mount at %s", filepath.Base(dmg), mnt)
	}
	src := filepath.Join(mnt, AppName)
	var st unix.Stat_t
	if err := unix.Lstat(src, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return fail(CodeNotSigned, "%s has no %s", filepath.Base(dmg), AppName)
	}
	// No access lists or quarantine from the image: the copy is the
	// installer's until it is given the installed app's owner.
	if _, err := run(ctx, copyTime, ditto, "--noacl", "--noqtn", src, dest); err != nil {
		return fail(CodeFailed, "copying the app out: %w", err)
	}
	// On macOS 27.3 ditto keeps a quarantined file's quarantine whatever it
	// is told (--noqtn, --noextattr): it is taken off here.
	if err := unquarantine(dest); err != nil {
		return fail(CodeFailed, "the copy's quarantine: %w", err)
	}
	return nil
}

// unquarantine takes the quarantine off everything at path, links
// themselves included.
func unquarantine(path string) error {
	return filepath.WalkDir(path, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := unix.Lremovexattr(p, "com.apple.quarantine"); err != nil && !errors.Is(err, unix.ENOATTR) {
			return err
		}
		return nil
	})
}

// afterAttach, when tests set it, is called with the mount point once an
// image is attached, to look at it.
var afterAttach func(mnt string)

// diskutilImages reports whether a Mac of macOS osVersion attaches images
// with diskutil image: macOS 26 and later, where hdiutil's attach and
// detach are deprecated in its favour. Before, diskutil has no image verb.
func diskutilImages(osVersion string) bool {
	return osVersion != "" && !olderSystem(osVersion, "26")
}

// attachCommand attaches dmg read-only at mnt, where the Finder doesn't
// show it and nothing opens it. hdiutil says so with -readonly, -nobrowse
// and -noautoopen. diskutil image attach has --readOnly and --nobrowse but
// no option of its own for opening: a disk image's volume is opened by the
// Finder, which doesn't see a volume attached with --nobrowse.
func attachCommand(osVersion, mnt, dmg string) (string, []string) {
	if diskutilImages(osVersion) {
		return diskutil, []string{"image", "attach", "--readOnly", "--nobrowse", "--mountPoint", mnt, dmg}
	}
	return hdiutil, []string{"attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mnt, dmg}
}

// detachCommand detaches the image whose volume is mounted at, or whose
// device is, at, forcing it when force.
func detachCommand(osVersion, at string, force bool) (string, []string) {
	if diskutilImages(osVersion) {
		if force {
			return diskutil, []string{"eject", "force", at}
		}
		return diskutil, []string{"eject", at}
	}
	if force {
		return hdiutil, []string{"detach", "-force", at}
	}
	return hdiutil, []string{"detach", at}
}

// mounted reports whether a volume is mounted at mnt: it is on another disk
// than the folder it is in.
func mounted(mnt string) bool {
	var st, parent unix.Stat_t
	return unix.Lstat(mnt, &st) == nil && unix.Stat(filepath.Dir(mnt), &parent) == nil && st.Dev != parent.Dev
}

// detach lets go of the image dmg, mounted at mnt or not, and removes the
// mount point.
func detach(mnt, dmg string) error {
	if err := eject(mnt, dmg); err != nil {
		return err
	}
	if err := os.Remove(mnt); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ejectWaits are the waits between eject's tries, 26 seconds in all, and
// ejectWait makes one; tests stand in.
var (
	ejectWaits = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond,
		1500 * time.Millisecond, 3 * time.Second, 5 * time.Second, 5 * time.Second, 5 * time.Second, 5 * time.Second}
	ejectWait = time.Sleep
)

// ejectCommand is detachCommand; tests stand in.
var ejectCommand = detachCommand

// eject ejects the image dmg, mounted at mnt or not, and any other the
// updater attached (attachment.has). The tools take the volume off first and
// then let go of the image's disk, which the system refuses while anything
// has the disk open; its own services open every disk that is attached, to
// read what is on it. The image is then still attached with nothing at mnt to
// name it by, so it is tried again by its disk. A volume that stays on has a
// file open: it is forced off.
//
// It is done when there is nothing left of them, whatever a tool said: images
// stayed attached that nothing had reported.
func eject(mnt, dmg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*detachTime)
	defer cancel()
	osVersion, a := Mac{}.OS(), newAttachment(mnt, dmg)
	var first, last error
	for try := 0; ; try++ {
		if try > 0 {
			if a.left(ctx) == "" {
				return nil
			}
			if last == nil {
				last = errors.New("the image is still attached")
			}
			first = cmp.Or(first, last)
			if try > len(ejectWaits) || ctx.Err() != nil {
				return errors.Join(first, last, a.unread)
			}
			ejectWait(ejectWaits[try-1])
		}
		// Looked up at each try: the system gives a gone disk's name to the
		// next one.
		at := a.left(ctx)
		if at == "" {
			return nil
		}
		tool, args := ejectCommand(osVersion, at, try > 0 && at == a.mnt)
		_, last = run(ctx, detachTime, tool, args...)
	}
}

// attachment is what the updater has attached: the image it mounts at mnt.
type attachment struct {
	mnt    string
	files  []string // the images' own, by their real paths
	disk   device   // the image's disk, or its volume until the system has listed it
	unread error    // why the system's list couldn't be read, last time
}

func newAttachment(mnt, dmg string) *attachment {
	return &attachment{mnt: mnt, files: []string{realPath(dmg)}, disk: deviceOf(mnt)}
}

// has reports whether an image is the updater's: its file is one known to
// be, or is in the updater's private folder, which mnt is in and where
// every version is downloaded, or it is mounted at mnt.
func (a *attachment) has(i attachedImage) bool {
	return slices.Contains(a.files, i.file) || filepath.Dir(i.file) == filepath.Dir(realPath(a.mnt)) || slices.Contains(i.mounts, realPath(a.mnt))
}

// left is what to eject next: the mount point while a volume is mounted
// there, or else the disk of an image that is still attached. It is "" when
// nothing is left: the system lists no such image, and the disk last seen
// is gone too, as the list can be behind. When there is no reading the list,
// that disk alone decides.
func (a *attachment) left(ctx context.Context) string {
	var disk string
	attached, err := images(ctx)
	a.unread = err
	for _, i := range attached {
		if !a.has(i) {
			continue
		}
		if !slices.Contains(a.files, i.file) {
			a.files = append(a.files, i.file)
		}
		if disk == "" {
			disk, a.disk = i.disk, deviceAt(i.disk)
		}
	}
	switch {
	case mounted(a.mnt):
		return a.mnt
	case disk != "":
		return disk
	case a.disk.there():
		return a.disk.path
	}
	return ""
}

// attachedImage is a disk image the system has attached.
type attachedImage struct {
	file   string // its real path
	disk   string // the whole disk's device
	mounts []string
}

// images are the disk images attached now. diskutil has no list of them.
func images(ctx context.Context) ([]attachedImage, error) {
	out, err := run(ctx, detachTime, hdiutil, "info", "-plist")
	if err != nil {
		return nil, err
	}
	return imagesIn(out)
}

// imagesIn are the images in what hdiutil info says.
func imagesIn(list []byte) ([]attachedImage, error) {
	info, err := plistOf(list)
	if err != nil {
		return nil, fmt.Errorf("the attached images: %w", err)
	}
	var found []attachedImage
	for _, one := range info.at("images").Nodes {
		i := attachedImage{file: realPath(one.at("image-path").Text)}
		// The whole disk is listed first, and what is on it after.
		for _, entry := range one.at("system-entities").Nodes {
			i.disk = cmp.Or(i.disk, entry.at("dev-entry").Text)
			if mnt := entry.at("mount-point").Text; mnt != "" {
				i.mounts = append(i.mounts, realPath(mnt))
			}
		}
		if i.disk != "" {
			found = append(found, i)
		}
	}
	return found, nil
}

// realPath is p with no link in the folder it is in, to compare: the system
// lists a file by either of its names. p itself may be gone.
func realPath(p string) string {
	if dir, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(dir, filepath.Base(p))
	}
	return filepath.Clean(p)
}

// device is a disk's or a volume's in /dev, and the file it was there: the
// system gives its name to the next disk once it is gone.
type device struct {
	path string
	file fs.FileInfo
}

// deviceOf is the device of the volume mounted at mnt, or none.
func deviceOf(mnt string) device {
	var st unix.Statfs_t
	if err := unix.Statfs(mnt, &st); err != nil || unix.ByteSliceToString(st.Mntonname[:]) != realPath(mnt) {
		return device{} // with nothing mounted there, it is this Mac's own disk
	}
	return deviceAt(unix.ByteSliceToString(st.Mntfromname[:]))
}

// deviceAt is the device at path now.
func deviceAt(path string) device {
	d := device{path: path}
	d.file, _ = os.Stat(path)
	return d
}

// there reports whether d is still the device it was.
func (d device) there() bool {
	now, err := os.Stat(d.path)
	return err == nil && d.file != nil && os.SameFile(d.file, now)
}

// freeMountPoint lets go of what an earlier try left attached, and removes
// whatever is at the mount point, a link included.
func freeMountPoint(mnt, dmg string) error {
	if err := eject(mnt, dmg); err != nil {
		return err
	}
	return os.RemoveAll(mnt)
}

// owning, when set, is called with each path Own has looked at, before it
// changes it; tests stand in.
var owning func(path string)

// Own gives everything at path, which the installer just made from a
// checked image, the owner and group of the installed app, following no
// link (a link is given them itself), and takes write away from its group
// and others: no account but the owner can change the helper the launch
// daemon runs as root. What has them already is left as it is. As the
// person logged in, a group they aren't in can't be given, as for an app
// in /Users/Shared: the copy keeps theirs, its owner being what Writable
// checked.
func (Mac) Own(path, app string) error {
	var st unix.Stat_t
	if err := unix.Lstat(app, &st); err != nil {
		return fail(CodeNotWritable, "the installed app: %w", err)
	}
	uid, gid := st.Uid, st.Gid
	root := os.Geteuid() == 0
	err := filepath.WalkDir(path, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		var cur unix.Stat_t
		if err := unix.Lstat(p, &cur); err != nil {
			return err
		}
		if owning != nil {
			owning(p)
		}
		if cur.Uid != uid || cur.Gid != gid {
			if err := unix.Lchown(p, int(uid), int(gid)); err != nil {
				if root || !errors.Is(err, unix.EPERM) || cur.Uid != uid {
					return err
				}
			}
		}
		if cur.Mode&syscall.S_IFMT != syscall.S_IFLNK && cur.Mode&0o022 != 0 {
			return unix.Fchmodat(unix.AT_FDCWD, p, uint32(cur.Mode&0o7777&^0o022), unix.AT_SYMLINK_NOFOLLOW)
		}
		return nil
	})
	if err != nil {
		return fail(CodeNotWritable, "giving the new app the installed one's owner (%d:%d): %w", uid, gid, err)
	}
	return nil
}

// Sync writes every file and folder at path to the disk, without following
// a link, and then has the disk write out what it holds in its cache: power
// lost after the swap can't leave the new app's files short.
func (Mac) Sync(path string) error {
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		return syncFile(p)
	})
	if err != nil {
		return err
	}
	return fullSync(path)
}

// syncFile writes the file or folder at p, not a link, to the disk.
func syncFile(p string) error {
	fd, err := unix.Open(p, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	return fsync(fd)
}

// fsync writes what fd has open to the disk, and fullFsync has the disk
// write out its cache; tests stand in.
var (
	fsync     = unix.Fsync
	fullFsync = func(fd int) error {
		_, err := unix.FcntlInt(uintptr(fd), unix.F_FULLFSYNC, 0)
		return err
	}
)

// fullSync has the disk p is on write out its cache: fsync on macOS leaves
// what it wrote in the drive's (F_FULLFSYNC).
func fullSync(p string) error {
	fd, err := unix.Open(p, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	return fullFsync(fd)
}

// Check refuses the staged app unless it is the release asked for, signed
// by the team: codesign checks the whole bundle against the app's
// requirement and the helper the daemon runs as root against the team's,
// Gatekeeper accepts it, and its Info.plist names the app and the version.
func (Mac) Check(ctx context.Context, path string, trust Trust, version string) error {
	// The app's own folder, not a link to one: codesign and the others
	// follow a link to whatever it leads to.
	var app unix.Stat_t
	if err := unix.Lstat(path, &app); err != nil || app.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return fail(CodeNotSigned, "%s isn't an app's folder", path)
	}
	if _, err := run(ctx, checkTime, codesign, "--verify", "--deep", "--strict", "-R="+trust.App, path); err != nil {
		return fail(CodeNotSigned, "the new app isn't signed as the release is: %w", err)
	}
	helper := filepath.Join(path, "Contents", "Helpers", HelperName)
	var st unix.Stat_t
	if err := unix.Lstat(helper, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return fail(CodeNotSigned, "the new app has no helper program")
	}
	if _, err := run(ctx, checkTime, codesign, "--verify", "--strict", "-R="+trust.Helper, helper); err != nil {
		return fail(CodeNotSigned, "the new app's helper isn't signed as the release is: %w", err)
	}
	if trust.Assess {
		if _, err := run(ctx, checkTime, spctl, "--assess", "--type", "execute", path); err != nil {
			return fail(CodeNotSigned, "Gatekeeper refuses the new app: %w", err)
		}
	}
	out, err := run(ctx, time.Minute, plutil, "-convert", "xml1", "-o", "-", filepath.Join(path, "Contents", "Info.plist"))
	if err != nil {
		return fail(CodeNotSigned, "the new app's Info.plist: %w", err)
	}
	info, err := plistStrings(out)
	if err != nil {
		return fail(CodeNotSigned, "the new app's Info.plist: %w", err)
	}
	if id := info["CFBundleIdentifier"]; id != trust.Identifier {
		return fail(CodeNotSigned, "the new app is %q, not %q", id, trust.Identifier)
	}
	if v := info["CFBundleShortVersionString"]; v != version {
		return fail(CodeNotSigned, "the new app is version %q, not %s", v, version)
	}
	if err := checkConstraint(ctx, path, trust); err != nil {
		return err
	}
	// Last, after the tools' minutes: a file with a name outside the app
	// can be changed through that name once it is checked.
	if err := linkedOut(path); err != nil {
		return fail(CodeNotSigned, "the new app: %w", err)
	}
	return nil
}

// checkConstraint holds the app's service plist to trust.Constraint. The
// daemon runs the helper as root from the installed app, whose folder the
// administrator's account can write; launchd checks the helper's signature
// against the plist's SpawnConstraint before each start (macOS 14 and
// later), so an app whose plist lacks it, or names another team or
// program, is not installed. The signature seals the plist: Check runs this
// after codesign has verified the app.
func checkConstraint(ctx context.Context, app string, trust Trust) error {
	refuse := func(format string, args ...any) error {
		return &Error{Code: CodeNotSigned, Detail: DetailLaunchConstraint, Err: fmt.Errorf(format, args...)}
	}
	plist := filepath.Join(app, ServicePlist(trust.Identifier))
	var st unix.Stat_t
	if err := unix.Lstat(plist, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return refuse("the new app has no service plist %s", ServicePlist(trust.Identifier))
	}
	out, err := run(ctx, time.Minute, plutil, "-extract", "SpawnConstraint", "json", "-o", "-", plist)
	if err != nil {
		return refuse("the new app's service has no launch constraint: %w", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		return refuse("the new app's service's launch constraint: %w", err)
	}
	if !sameConstraint(got, trust.Constraint) {
		return refuse("the new app's service runs a helper under %.200s, not %v", out, trust.Constraint)
	}
	return nil
}

// sameConstraint is whether a plist's SpawnConstraint, as JSON, is want:
// the same keys, each a string with want's value. A constraint with more
// keys, or keys of another kind (an $or of facts), is not want's, and no
// constraint at all never passes.
func sameConstraint(got map[string]any, want map[string]string) bool {
	if len(want) == 0 || len(got) != len(want) {
		return false
	}
	for k, v := range want {
		// Equal only to a string of v's value: a missing key is nil, and a
		// list or a number another type.
		if got[k] != any(v) {
			return false
		}
	}
	return true
}

// Swap exchanges the entry name of the held folder from with the entry
// toName of the held folder to, in one step, whatever they are: neither
// name is followed if it is a link. The installer says what each must
// hold, before and after. Both folders are then written to the disk.
func (Mac) Swap(from *os.File, name string, to *os.File, toName string) error {
	f, t := int(from.Fd()), int(to.Fd())
	if err := unix.RenameatxNp(f, name, t, toName, unix.RENAME_SWAP); err != nil {
		return swapRefused(err)
	}
	if err := errors.Join(fsync(f), fsync(t)); err != nil {
		return fail(CodeFailed, "writing the swap to the disk: %w", err)
	}
	if err := fullFsync(t); err != nil {
		return fail(CodeFailed, "writing the swap to the disk: %w", err)
	}
	return nil
}

// swapRefused is the failure of a swap the system refused: one it won't
// make where the app is, for want of permission or with the app on another
// volume than the installer's folder, is not_writable, which the person
// can put right by moving the app; anything else failed.
func swapRefused(err error) error {
	if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EXDEV) {
		return fail(CodeNotWritable, "swapping in the new app: %w", err)
	}
	return fail(CodeFailed, "swapping in the new app: %w", err)
}

// OS is this Mac's macOS version.
func (Mac) OS() string {
	v, _ := unix.Sysctl("kern.osproductversion")
	return v
}

// plistNode is an element of an XML property list.
type plistNode struct {
	XMLName xml.Name
	Text    string      `xml:",chardata"`
	Nodes   []plistNode `xml:",any"`
}

// plistOf is the top level of an XML property list.
func plistOf(b []byte) (plistNode, error) {
	var list plistNode
	if err := xml.Unmarshal(b, &list); err != nil {
		return plistNode{}, err
	}
	if len(list.Nodes) == 0 {
		return plistNode{}, nil
	}
	return list.Nodes[0], nil
}

// entries are a dict's keys and values.
func (n plistNode) entries() iter.Seq2[string, plistNode] {
	return func(yield func(string, plistNode) bool) {
		if n.XMLName.Local != "dict" {
			return
		}
		for i := 0; i+1 < len(n.Nodes); i += 2 {
			if n.Nodes[i].XMLName.Local != "key" || !yield(n.Nodes[i].Text, n.Nodes[i+1]) {
				return
			}
		}
	}
}

// at is a dict's value at key, empty when it has none.
func (n plistNode) at(key string) plistNode {
	for k, v := range n.entries() {
		if k == key {
			return v
		}
	}
	return plistNode{}
}

// plistStrings is the top level's string values in an XML property list.
func plistStrings(b []byte) (map[string]string, error) {
	top, err := plistOf(b)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, v := range top.entries() {
		if v.XMLName.Local == "string" {
			out[k] = v.Text
		}
	}
	return out, nil
}
