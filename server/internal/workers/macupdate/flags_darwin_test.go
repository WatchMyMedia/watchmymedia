//go:build darwin

package macupdate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A locked file (chflags uchg) in the app that is replaced, or a locked
// folder, doesn't leave the old app behind once the new one has passed its
// first start: the flags are cleared and it is removed, and the next
// install goes ahead.
func TestALockedFileInTheOldAppIsRemoved(t *testing.T) {
	ti := newTestInstall(t)
	ti.fs.add(release{version: "3.3.1", body: image("3.3.1")})
	ti.fs.add(release{version: "3.3.2", body: image("3.3.2")})
	locked := filepath.Join(ti.app, "Contents", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(ti.app, "Contents", "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "inside"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, locked} {
		if err := unix.Chflags(p, unix.UF_IMMUTABLE); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		dir, _ := filepath.EvalSymlinks(ti.in.Dir)
		_ = filepath.WalkDir(filepath.Dir(dir), func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Type()&os.ModeSymlink == 0 {
				_ = unix.Chflags(p, 0)
			}
			return nil
		})
	})
	ctx := context.Background()
	if err := ti.in.Install(ctx, "3.3.1", ti.quiesce); err != nil {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(ti.in.Dir)
	if names := entryNames(t, dir); slices.ContainsFunc(names, func(n string) bool { return n == stageName || strings.HasPrefix(n, leftoverPrefix) }) {
		t.Errorf("the old app stays: %v", names)
	}
	// It is kept until the new app's first start, which removes it.
	ti.in.Running = "3.3.1"
	if err := ti.in.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	if names := entryNames(t, dir); slices.ContainsFunc(names, func(n string) bool { return n == keptName || strings.HasPrefix(n, leftoverPrefix) }) {
		t.Errorf("the old app stays: %v", names)
	}
	ti.later(time.Hour)
	if err := ti.in.Install(ctx, "3.3.2", ti.quiesce); err != nil {
		t.Errorf("the next install: %v", err)
	}
}

// A folder of the tree swapped for a link to another while clearFlags
// walks it (by another process of the account, or as root by anyone who
// can write the tree) never has the other's flags cleared: each name is
// opened from its folder's descriptor, never by a path through the link.
func TestClearFlagsFollowsNoFolderSwappedForALink(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{filepath.Join(app, "Contents", "sub"), filepath.Join(outside, "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "file"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := unix.Chflags(filepath.Join(d, "file"), unix.UF_IMMUTABLE); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Type()&os.ModeSymlink == 0 {
				_ = unix.Chflags(p, 0)
			}
			return nil
		})
	})
	contents := filepath.Join(app, "Contents")
	listed = func(path string) {
		if path != contents {
			return
		}
		if err := os.Rename(contents, contents+".aside"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, contents); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { listed = nil })
	clearFlags(app)
	flags := func(p string) uint32 {
		var st unix.Stat_t
		if err := unix.Lstat(p, &st); err != nil {
			t.Fatal(err)
		}
		return st.Flags
	}
	if flags(filepath.Join(outside, "sub", "file"))&unix.UF_IMMUTABLE == 0 {
		t.Error("the flags of a file outside the tree were cleared through a link")
	}
	if flags(filepath.Join(contents+".aside", "sub", "file"))&unix.UF_IMMUTABLE != 0 {
		t.Error("the tree's own file is still locked")
	}
}

// A link in the tree, to a folder or a file outside it, is never followed:
// what it leads to keeps its flags.
func TestClearFlagsFollowsNoLinkInTheTree(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{filepath.Join(app, "Contents"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(outside, "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, outside} {
		if err := unix.Chflags(p, unix.UF_IMMUTABLE); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = unix.Chflags(file, 0); _ = unix.Chflags(outside, 0) })
	for name, to := range map[string]string{"folder": outside, "file": file} {
		if err := os.Symlink(to, filepath.Join(app, "Contents", name)); err != nil {
			t.Fatal(err)
		}
	}
	clearFlags(app)
	for _, p := range []string{file, outside} {
		var st unix.Stat_t
		if err := unix.Lstat(p, &st); err != nil {
			t.Fatal(err)
		}
		if st.Flags&unix.UF_IMMUTABLE == 0 {
			t.Errorf("%s had its flags cleared through a link in the tree", p)
		}
	}
}
