//go:build unix

package claim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The service's own log, which launchd opens as root and never trims, is
// kept to a size and one older file: copied to its .1.log through a file
// of its own renamed into place, then emptied. Only while the service's
// standard error is the one file at that path: a link planted there, a
// second name for the file, or another file is left alone, as emptying
// it would empty whatever the link led to.
func TestKeptLog(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T, path string) *os.File {
		t.Helper()
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	write := func(t *testing.T, f *os.File, path string, lines ...string) {
		t.Helper()
		w := &keptLog{f: f, path: path, max: 32}
		for _, l := range lines {
			if _, err := w.Write([]byte(l + "\n")); err != nil {
				t.Fatal(err)
			}
		}
	}
	read := func(path string) string {
		b, _ := os.ReadFile(path) //nolint:gosec // G304: the test's own file
		return string(b)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "Worker.log")
	f := open(t, path)
	// A link where the older file goes is replaced, not followed.
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, []byte("kept\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "Worker.1.log")); err != nil {
		t.Fatal(err)
	}
	write(t, f, path, "the first line of the log", "the second, past the size", "the third")
	if got := read(filepath.Join(dir, "Worker.1.log")); got != "the first line of the log\nthe second, past the size\n" {
		t.Errorf("the older file: %q", got)
	}
	if got := read(path); got != "the third\n" {
		t.Errorf("the log: %q", got)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "Worker.1.log")); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o644 || read(other) != "kept\n" {
		t.Errorf("the older file is %v %v, the link's file %q", fi.Mode(), err, read(other))
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Errorf("left behind: %v", entries)
	}

	for _, tc := range []struct {
		what  string
		plant func(t *testing.T, dir, path string) *os.File
	}{
		{"a link at the log's path", func(t *testing.T, dir, path string) *os.File {
			target := filepath.Join(dir, "root's file")
			f := open(t, target)
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
			return f
		}},
		{"a second name for the file", func(t *testing.T, dir, path string) *os.File {
			target := filepath.Join(dir, "root's file")
			f := open(t, target)
			if err := os.Link(target, path); err != nil {
				t.Fatal(err)
			}
			return f
		}},
		{"another file", func(t *testing.T, dir, path string) *os.File {
			open(t, path)
			return open(t, filepath.Join(dir, "root's file"))
		}},
	} {
		t.Run(tc.what, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "Worker.log")
			f := tc.plant(t, dir, path)
			write(t, f, path, "a line long enough to pass the size", "another")
			// It says once that it can't, in the log, and empties nothing.
			if got := read(filepath.Join(dir, "root's file")); !strings.HasPrefix(got, "a line long enough to pass the size\nthe service's log isn't kept to a size") || !strings.HasSuffix(got, "\nanother\n") {
				t.Errorf("the file was emptied: %q", got)
			}
			if _, err := os.Lstat(filepath.Join(dir, "Worker.1.log")); err == nil {
				t.Error("copied")
			}
		})
	}
}
