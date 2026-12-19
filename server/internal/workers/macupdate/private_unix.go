//go:build unix

package macupdate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// Private makes dir, the installer's own folder, when it isn't there, and
// checks that no account but this one (and root) can write it or any
// folder above it. It returns dir with no links in it, which the installer
// uses from then on: since nobody else can write a folder on that path,
// nobody else can put a link or a file of their own on it either, between
// a check and the swap.
//
// A folder above that another account owns, or that lets others write
// without the sticky bit (which keeps them to their own entries), is
// refused. The folder itself must be this account's and 0700: one that
// isn't is removed with all it holds, never followed, and made again,
// since what is in it can't be trusted.
func Private(dir string) (string, error) {
	uid := os.Geteuid()
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(real) {
		return "", fmt.Errorf("%s isn't an absolute path", real)
	}
	// Every folder above it.
	for p := filepath.Dir(real); ; p = filepath.Dir(p) {
		if err := trusted(p, uid); err != nil {
			return "", err
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	var st unix.Stat_t
	if err := unix.Lstat(real, &st); err != nil {
		return "", err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR || int(st.Uid) != uid || st.Mode&0o077 != 0 {
		// Made by someone else, or open to others: start again.
		if err := os.RemoveAll(real); err != nil {
			return "", fmt.Errorf("%s isn't this account's alone and can't be removed: %w", real, err)
		}
		if err := os.Mkdir(real, 0o700); err != nil {
			return "", err
		}
		if err := unix.Lstat(real, &st); err != nil {
			return "", err
		}
		if int(st.Uid) != uid || st.Mode&0o077 != 0 {
			return "", fmt.Errorf("%s can't be made this account's alone", real)
		}
	}
	if err := clearACL(real); err != nil {
		return "", err
	}
	return real, nil
}

// trusted refuses a folder on the private folder's path that another
// account could change: owned by anyone but root and uid, or writable by
// its group or others without the sticky bit.
func trusted(p string, uid int) error {
	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		return err
	}
	switch {
	case st.Mode&syscall.S_IFMT != syscall.S_IFDIR:
		return fmt.Errorf("%s isn't a folder", p)
	case st.Uid != 0 && int(st.Uid) != uid:
		return fmt.Errorf("%s belongs to another account (%d)", p, st.Uid)
	case st.Mode&0o022 != 0 && st.Mode&syscall.S_ISVTX == 0:
		return fmt.Errorf("%s lets others write in it (%o)", p, st.Mode&0o7777)
	}
	return nil
}
