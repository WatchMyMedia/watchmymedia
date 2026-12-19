package worker

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// waitFile waits until dir holds name, as Windows tells of changes in the
// folder, or until ctx ends.
func waitFile(ctx context.Context, dir, name string) error {
	path := filepath.Join(dir, name)
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h, err := windows.FindFirstChangeNotification(dir, false, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_LAST_WRITE)
		if err != nil {
			// A folder it may not watch: look again after a pause.
			if !sleep(ctx, 250*time.Millisecond) {
				return ctx.Err()
			}
			continue
		}
		// It may have come before the watch began.
		if _, err := os.Stat(path); err == nil {
			_ = windows.FindCloseChangeNotification(h)
			return nil
		}
		ended, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			_ = windows.FindCloseChangeNotification(h)
			return err
		}
		stop := context.AfterFunc(ctx, func() { _ = windows.SetEvent(ended) })
		_, _ = windows.WaitForMultipleObjects([]windows.Handle{h, ended}, false, windows.INFINITE)
		stop()
		_ = windows.CloseHandle(ended)
		_ = windows.FindCloseChangeNotification(h)
	}
}
