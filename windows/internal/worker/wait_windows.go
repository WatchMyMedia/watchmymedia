package worker

import (
	"context"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// waitFile waits until dir holds name written at another time than since
// (see fresh), as Windows tells of changes in the folder, or in the folder
// it goes in while it isn't there yet; or until wait has passed, when it
// returns nil all the same for the caller to try what's there. It returns
// ctx's error once ctx ends.
func waitFile(ctx context.Context, dir, name string, since time.Time, wait time.Duration) error {
	path := filepath.Join(dir, name)
	deadline := time.Now().Add(wait)
	for {
		if fresh(path, since) {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil
		}
		h, err := windows.FindFirstChangeNotification(dir, false, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_LAST_WRITE)
		if err != nil {
			// Not made yet: its making is a change in the folder above.
			h, err = windows.FindFirstChangeNotification(filepath.Dir(dir), false, windows.FILE_NOTIFY_CHANGE_DIR_NAME)
		}
		if err != nil {
			// Nothing it may watch: the wait alone.
			if !sleep(ctx, left) {
				return ctx.Err()
			}
			continue
		}
		// It may have come before the watch began.
		if fresh(path, since) {
			_ = windows.FindCloseChangeNotification(h)
			return nil
		}
		ended, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			_ = windows.FindCloseChangeNotification(h)
			return err
		}
		stop := context.AfterFunc(ctx, func() { _ = windows.SetEvent(ended) })
		_, _ = windows.WaitForMultipleObjects([]windows.Handle{h, ended}, false, uint32(left.Milliseconds())+1)
		stop()
		_ = windows.CloseHandle(ended)
		_ = windows.FindCloseChangeNotification(h)
	}
}
