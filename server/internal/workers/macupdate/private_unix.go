//go:build unix

package macupdate

import (
	"errors"
	"fmt"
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
// A folder above that another account owns, that lets others write
// without the sticky bit (which keeps them to their own entries), or whose
// access list lets another account write, is refused. The folder itself
// must be this account's and 0700: one that isn't, or a link or a file at
// its name, is removed (a link itself, never what it leads to) with all it
// holds, and made again, since what is in it can't be trusted.
func Private(dir string) (string, error) {
	uid := os.Geteuid()
	return private(dir, uid, func(p string) error { return trusted(p, uid) })
}

// private is Private for the account uid, which trust checks each folder
// above for.
func private(dir string, uid int, trust func(p string) error) (string, error) {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	// The links above it are resolved; one at its own name is not.
	above, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(above) {
		return "", fmt.Errorf("%s isn't an absolute path", above)
	}
	real := filepath.Join(above, filepath.Base(dir))
	for p := above; ; p = filepath.Dir(p) {
		if err := trust(p); err != nil {
			return "", err
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	var st unix.Stat_t
	err = unix.Lstat(real, &st)
	if errors.Is(err, unix.ENOENT) {
		if err := os.Mkdir(real, 0o700); err != nil {
			return "", err
		}
		err = unix.Lstat(real, &st)
	}
	if err != nil {
		return "", err
	}
	if !ownFolder(&st, uid) {
		// Made by someone else, open to others, or not a folder: start
		// again.
		if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
			err = removeAll(real)
		} else {
			err = removeFile(real)
		}
		if err != nil {
			return "", fmt.Errorf("%s isn't this account's alone and can't be removed: %w", real, err)
		}
		if err := os.Mkdir(real, 0o700); err != nil {
			return "", err
		}
		if err := unix.Lstat(real, &st); err != nil {
			return "", err
		}
		if !ownFolder(&st, uid) {
			return "", fmt.Errorf("%s can't be made this account's alone", real)
		}
	}
	if err := clearACL(real); err != nil {
		return "", err
	}
	return real, nil
}

// ownFolder reports whether st is a folder of uid's that nobody else may
// open.
func ownFolder(st *unix.Stat_t, uid int) bool {
	return st.Mode&syscall.S_IFMT == syscall.S_IFDIR && int(st.Uid) == uid && st.Mode&0o077 == 0
}

// trusted refuses a folder on the private folder's path that another
// account could change: owned by anyone but root and uid, writable by its
// group or others without the sticky bit, or by another account through
// its access list.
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
	return aclLetsOthersWrite(p)
}
