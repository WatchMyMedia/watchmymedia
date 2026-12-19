//go:build unix

package claim

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// DaemonLog is the file launchd keeps the service's output in: its job's
// StandardOutPath and StandardErrorPath.
const DaemonLog = "/Library/Logs/WatchMyMedia Worker.log"

// maxDaemonLog is the size DaemonLog is kept to, with one older file.
const maxDaemonLog = 5 << 20

// KeptLog writes to f, the service's standard error, and keeps the file
// at path to a few megabytes and one older file beside it (its .1.log), as
// launchd keeps nothing to a size. It does so only while f is that file,
// one file with one name: launchd opened it as root, and a link planted
// at path would have it truncate whatever the link led to. The older file
// is written new under a name of its own and renamed into place, so
// nothing at its name is followed either.
func KeptLog(f *os.File, path string) io.Writer {
	return &keptLog{f: f, path: path, max: maxDaemonLog}
}

// keptLog is KeptLog's writer.
type keptLog struct {
	mu   sync.Mutex
	f    *os.File
	path string
	max  int64
	// off: the file couldn't be kept, and isn't tried again.
	off bool
}

func (k *keptLog) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	n, err := k.f.Write(p)
	if k.off {
		return n, err
	}
	if fi, statErr := k.f.Stat(); statErr == nil && fi.Size() > k.max {
		if keepErr := keepLog(k.f, k.path); keepErr != nil {
			k.off = true
			_, _ = io.WriteString(k.f, "the service's log isn't kept to a size: "+keepErr.Error()+"\n")
		}
	}
	return n, err
}

// errNotTheLog is f not being the one file at path.
var errNotTheLog = errors.New("its standard error is not the log file alone")

// keepLog copies the file at path, which f is open on, to the older file
// beside it, and empties f.
func keepLog(f *os.File, path string) error {
	open, err := f.Stat()
	if err != nil {
		return err
	}
	src, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	named, err := src.Stat()
	if err != nil {
		return err
	}
	st, ok := named.Sys().(*syscall.Stat_t)
	if !ok || !named.Mode().IsRegular() || !os.SameFile(open, named) || uint64(st.Nlink) != 1 { //nolint:unconvert // Nlink is uint16 on macOS
		return errNotTheLog
	}
	older := strings.TrimSuffix(path, ".log") + ".1.log"
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(older)+"-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, src)
	err = errors.Join(err, tmp.Chmod(named.Mode().Perm()), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), older)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}
