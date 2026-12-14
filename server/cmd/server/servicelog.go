package main

import (
	"os"
	"sync"
)

// rotatingLog is the Windows service's log file: when it reaches its limit
// it becomes <name>.1, replacing the one before. The server holds the only
// handle, so Windows lets it rename the file.
type rotatingLog struct {
	mu          sync.Mutex
	file        *os.File
	path        string
	size, limit int64
}

func newRotatingLog(path string, limit int64) (*rotatingLog, error) {
	l := &rotatingLog{path: path, limit: limit}
	return l, l.open()
}

func (l *rotatingLog) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // G304: the server's own data folder
	if err != nil {
		return err
	}
	l.file = f
	if st, err := f.Stat(); err == nil {
		l.size = st.Size()
	}
	return nil
}

func (l *rotatingLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size >= l.limit {
		if err := l.file.Close(); err != nil {
			return 0, err
		}
		_ = os.Remove(l.path + ".1")                           //nolint:gosec // G703: the server's own data folder
		if err := os.Rename(l.path, l.path+".1"); err != nil { //nolint:gosec // G703: the server's own data folder
			_ = l.open()
			return 0, err
		}
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.file.Write(b)
	l.size += int64(n)
	return n, err
}
