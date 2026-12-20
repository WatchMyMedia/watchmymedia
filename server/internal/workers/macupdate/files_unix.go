//go:build unix

package macupdate

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// openNoFollow opens path to read, refusing a link, and without waiting for
// a writer if it is a pipe: what is read from it is checked for a regular
// file.
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) //nolint:gosec // G304: a file in the installer's private folder
}

// createNew makes path, which must not exist, the installer's alone.
func createNew(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // G304: a file in the installer's private folder
}

// removeFile removes path, a link itself rather than what it leads to; one
// that isn't there is fine.
func removeFile(path string) error {
	if err := unix.Unlink(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// mapFile maps the regular file at path, which must be length bytes long,
// to read, without following a link.
func mapFile(path string, length int64) ([]byte, func(), error) {
	f, err := openNoFollow(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return nil, nil, err
	case !fi.Mode().IsRegular():
		return nil, nil, fmt.Errorf("not a file")
	case fi.Size() != length || length <= 0 || length > maxDownload:
		return nil, nil, fmt.Errorf("%d bytes, not %d", fi.Size(), length)
	}
	b, err := unix.Mmap(int(f.Fd()), 0, int(length), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		return nil, nil, err
	}
	return b, func() { _ = unix.Munmap(b) }, nil
}

// lock holds dir's lock until unlock is called, or refuses at once
// (ErrBusy) while another install holds it.
func lock(dir string) (unlock func(), err error) {
	f, err := os.OpenFile(dir+"/lock", os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // G304: the installer's private folder
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}

// holdDir opens the folder at path, not a link, to hold it.
func holdDir(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

// entryOf is the identity of the folder name in the held folder dir, not a
// link.
func entryOf(dir *os.File, name string) (entry, error) {
	e, folder, err := identity(dir, name)
	if err == nil && !folder {
		return entry{}, fmt.Errorf("%s isn't a folder", name)
	}
	return e, err
}

// identity is the identity of whatever name is in the held folder dir, a
// link itself rather than what it leads to, and whether it is a folder.
func identity(dir *os.File, name string) (e entry, folder bool, err error) {
	var st unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return entry{}, false, err
	}
	return entry{uint64(st.Dev), uint64(st.Ino)}, st.Mode&syscall.S_IFMT == syscall.S_IFDIR, nil //nolint:gosec,unconvert // G115: identities, compared alone
}

// syncDir writes the folder at path's names to the disk: on macOS through
// to the disk's own cache, as File.Sync does.
func syncDir(path string) error {
	f, err := holdDir(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// sameEntry fails unless path still names the held folder dir, and its
// entry name is still was.
func sameEntry(dir *os.File, path, name string, was entry) error {
	var held, at unix.Stat_t
	if err := unix.Fstat(int(dir.Fd()), &held); err != nil {
		return err
	}
	if err := unix.Lstat(path, &at); err != nil {
		return fmt.Errorf("the staging folder: %w", err)
	}
	if held.Dev != at.Dev || held.Ino != at.Ino {
		return errors.New("another folder was put in the staging folder's place")
	}
	now, err := entryOf(dir, name)
	if err != nil {
		return err
	}
	if now != was {
		return errors.New("another copy was put in the checked one's place")
	}
	return nil
}

// removeAll removes path and all it holds, a link itself rather than what
// it leads to, clearing the flags that lock a file first; one that isn't
// there is fine.
func removeAll(path string) error {
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}
	clearFlags(path)
	return os.RemoveAll(path)
}

// leftoverPrefix begins the name of what clearAway moved aside.
const leftoverPrefix = "leftover-"

// clearAway removes name in dir. One that still won't go is renamed to a
// new name beginning leftoverPrefix, out of the way, for a later run to
// remove.
func clearAway(dir, name string) error {
	path := filepath.Join(dir, name)
	err := removeAll(path)
	if err == nil {
		return nil
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	if rerr := os.Rename(path, filepath.Join(dir, leftoverPrefix+hex.EncodeToString(b[:]))); rerr != nil {
		return errors.Join(err, rerr)
	}
	return nil
}

// linkedOut fails when a file in the folder at path, not a link to one, has
// a name outside it: a hard link made elsewhere, through which whoever made
// it could change the file once it has been checked. Names it has inside
// the folder are counted, so a release with two names for one file passes.
func linkedOut(path string) error {
	type ident struct{ dev, ino uint64 }
	links := map[ident]uint64{}
	seen := map[ident]uint64{}
	first := map[ident]string{}
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		var st unix.Stat_t
		if err := unix.Lstat(p, &st); err != nil {
			return err
		}
		id := ident{uint64(st.Dev), uint64(st.Ino)} //nolint:gosec,unconvert // G115: identities, compared alone
		links[id] = uint64(st.Nlink)
		seen[id]++
		if _, ok := first[id]; !ok {
			first[id] = p
		}
		return nil
	})
	if err != nil {
		return err
	}
	for id, n := range links {
		if n > seen[id] {
			rel, _ := filepath.Rel(path, first[id])
			return fmt.Errorf("%s has %d names, %d of them outside the app", rel, n, n-seen[id])
		}
	}
	return nil
}
