//go:build darwin

package macupdate

import (
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// locking is the flags that stop a file being removed or its folder
// emptied: immutable and append-only, the owner's and the system's.
const locking = unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND

// clearFlags takes the locking flags off everything at path, through each
// file opened without following a link; what can't be opened or changed is
// left as it is.
func clearFlags(path string) {
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return nil //nolint:nilerr // what can't be read stays as it is
		}
		fd, err := unix.Open(p, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil //nolint:nilerr // as above
		}
		defer func() { _ = unix.Close(fd) }()
		var st unix.Stat_t
		if unix.Fstat(fd, &st) == nil && st.Flags&locking != 0 {
			_ = unix.Fchflags(fd, int(st.Flags&^locking))
		}
		return nil
	})
}
