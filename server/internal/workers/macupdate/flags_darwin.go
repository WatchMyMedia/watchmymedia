//go:build darwin

package macupdate

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// locking is the flags that stop a file being removed or its folder
// emptied: immutable and append-only, the owner's and the system's.
const locking = unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND

// clearFlags takes the locking flags off everything at path, each opened
// from its folder's descriptor without following a link: a folder in the
// tree swapped for a link while it is walked leads nowhere else. What
// can't be opened or changed is left as it is.
func clearFlags(path string) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	clearFlagsAt(fd, path, 0)
}

// maxFlagsDepth is the deepest clearFlags goes, a descriptor held for each
// folder above.
const maxFlagsDepth = 128

// listed, when set, is called with each folder's path once clearFlags has
// listed it; tests stand in.
var listed func(path string)

// clearFlagsAt clears the locking flags of what fd has open, path, and of
// everything in it, and closes fd.
func clearFlagsAt(fd int, path string, depth int) {
	defer func() { _ = unix.Close(fd) }()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil {
		return
	}
	if st.Flags&locking != 0 {
		_ = unix.Fchflags(fd, int(st.Flags&^locking))
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR || depth >= maxFlagsDepth {
		return
	}
	dup, err := unix.Dup(fd)
	if err != nil {
		return
	}
	d := os.NewFile(uintptr(dup), path)
	names, _ := d.Readdirnames(-1)
	_ = d.Close()
	if listed != nil {
		listed(path)
	}
	for _, name := range names {
		child, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			continue // a link, or what can't be opened
		}
		clearFlagsAt(child, filepath.Join(path, name), depth+1)
	}
}
