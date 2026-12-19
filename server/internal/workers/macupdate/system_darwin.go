//go:build darwin

package macupdate

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The system's tools, by absolute path, each with a limit on how long it
// may take.
const (
	hdiutil  = "/usr/bin/hdiutil"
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

// run runs tool with args in a clean environment, from /, with nothing on
// its input, and fails with what it said when it fails or takes longer
// than limit.
func run(ctx context.Context, limit time.Duration, tool string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...) //nolint:gosec // G204: the system's own tools, by absolute path
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C"}
	cmd.Dir = "/"
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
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

// clearACL takes any access list off the private folder, so nothing gives
// another account a way in that its owner and mode don't.
func clearACL(dir string) error {
	_, err := run(context.Background(), time.Minute, chmod, "-N", dir)
	return err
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

// Stage mounts dmg read-only, out of sight and without opening anything, at
// mnt, a folder made new in the private folder, copies the app in it to
// dest with ditto, and detaches it whatever happens.
func (Mac) Stage(ctx context.Context, dmg, mnt, dest string) (err error) {
	if err := freeMountPoint(ctx, mnt); err != nil {
		return fail(CodeFailed, "the mount point: %w", err)
	}
	if err := os.Mkdir(mnt, 0o700); err != nil {
		return fail(CodeFailed, "the mount point: %w", err)
	}
	if _, err := run(ctx, attachTime, hdiutil, "attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mnt, dmg); err != nil {
		_ = os.Remove(mnt)
		return fail(CodeFailed, "mounting %s: %w", filepath.Base(dmg), err)
	}
	defer func() {
		if derr := detach(mnt); derr != nil {
			err = errors.Join(err, fail(CodeFailed, "detaching %s: %w", filepath.Base(dmg), derr))
		}
	}()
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
	return nil
}

// mounted reports whether a volume is mounted at mnt: it is on another disk
// than the folder it is in.
func mounted(mnt string) bool {
	var st, parent unix.Stat_t
	return unix.Lstat(mnt, &st) == nil && unix.Stat(filepath.Dir(mnt), &parent) == nil && st.Dev != parent.Dev
}

// detach detaches the volume at mnt, forcing it when it won't go, and
// removes the mount point.
func detach(mnt string) error {
	ctx := context.Background()
	if mounted(mnt) {
		if _, err := run(ctx, detachTime, hdiutil, "detach", mnt); err != nil {
			if _, ferr := run(ctx, detachTime, hdiutil, "detach", "-force", mnt); ferr != nil {
				return errors.Join(err, ferr)
			}
		}
	}
	if err := os.Remove(mnt); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// freeMountPoint detaches and removes a mount point an earlier try left.
func freeMountPoint(_ context.Context, mnt string) error {
	var st unix.Stat_t
	if err := unix.Lstat(mnt, &st); errors.Is(err, unix.ENOENT) {
		return nil
	}
	if st.Mode&syscall.S_IFMT == syscall.S_IFDIR && mounted(mnt) {
		if err := detach(mnt); err != nil {
			return err
		}
		return nil
	}
	// Not mounted: whatever is there (a link included) goes.
	return os.RemoveAll(mnt)
}

// Own gives everything at path, which the installer just made from a
// checked image, the owner and group of the installed app, following no
// link: a link is given the owner itself.
func (Mac) Own(path, app string) error {
	var st unix.Stat_t
	if err := unix.Lstat(app, &st); err != nil {
		return fail(CodeNotWritable, "the installed app: %w", err)
	}
	uid, gid := int(st.Uid), int(st.Gid)
	err := filepath.WalkDir(path, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return unix.Lchown(p, uid, gid)
	})
	if err != nil {
		return fail(CodeNotWritable, "giving the new app the installed one's owner (%d:%d): %w", uid, gid, err)
	}
	return nil
}

// Check refuses the staged app unless it is the release asked for, signed
// by the team: codesign checks the whole bundle against the app's
// requirement and the helper the daemon runs as root against the team's,
// Gatekeeper accepts it, and its Info.plist names the app and the version.
func (Mac) Check(ctx context.Context, path string, trust Trust, version string) error {
	if _, err := run(ctx, checkTime, codesign, "--verify", "--deep", "--strict", "-R="+trust.App, path); err != nil {
		return fail(CodeNotSigned, "the new app isn't signed as the release is: %w", err)
	}
	helper := filepath.Join(path, "Contents", "Helpers", "watchmymedia")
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
	return nil
}

// Swap exchanges staged and app in one step, through the folders they are
// in, opened once: neither name is followed if it is a link.
func (Mac) Swap(staged, app string) error {
	from, err := unix.Open(filepath.Dir(staged), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(CodeFailed, "the staging folder: %w", err)
	}
	defer func() { _ = unix.Close(from) }()
	to, err := unix.Open(filepath.Dir(app), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(CodeNotWritable, "the installed app's folder: %w", err)
	}
	defer func() { _ = unix.Close(to) }()
	var st unix.Stat_t
	if err := unix.Fstatat(to, filepath.Base(app), &st, unix.AT_SYMLINK_NOFOLLOW); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return fail(CodeFailed, "%s isn't the installed app's folder", app)
	}
	if err := unix.RenameatxNp(from, filepath.Base(staged), to, filepath.Base(app), unix.RENAME_SWAP); err != nil {
		if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EXDEV) {
			return fail(CodeNotWritable, "swapping in the new app: %w", err)
		}
		return fail(CodeFailed, "swapping in the new app: %w", err)
	}
	return nil
}

// OS is this Mac's macOS version.
func (Mac) OS() string {
	v, _ := unix.Sysctl("kern.osproductversion")
	return v
}

// plistStrings is the top level's string values in an XML property list.
func plistStrings(b []byte) (map[string]string, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	out := map[string]string{}
	depth, key := 0, ""
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			// plist > dict > key, string and the rest: the top dict's
			// entries are at 2 within it.
			if depth != 2 {
				depth++
				continue
			}
			switch t.Name.Local {
			case "key", "string":
				var text string
				if err := d.DecodeElement(&text, &t); err != nil {
					return nil, err
				}
				if t.Name.Local == "key" {
					key = text
				} else if key != "" {
					out[key], key = text, ""
				}
			default:
				if err := d.Skip(); err != nil {
					return nil, err
				}
				key = ""
			}
		case xml.EndElement:
			depth--
		}
	}
}
