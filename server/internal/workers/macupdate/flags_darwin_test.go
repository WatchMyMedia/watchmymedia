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
// folder, doesn't leave the old app behind: the flags are cleared and it
// is removed, and the next install goes ahead.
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
	ti.in.Running = "3.3.1"
	ti.later(time.Hour)
	if err := ti.in.Install(ctx, "3.3.2", ti.quiesce); err != nil {
		t.Errorf("the next install: %v", err)
	}
}
