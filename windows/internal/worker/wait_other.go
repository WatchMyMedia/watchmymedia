//go:build !windows

package worker

import (
	"context"
	"path/filepath"
	"time"
)

// waitFile waits as the Windows one does. Away from Windows, only the
// tests run, so it looks again after a growing pause.
func waitFile(ctx context.Context, dir, name string, since time.Time, wait time.Duration) error {
	path := filepath.Join(dir, name)
	deadline := time.Now().Add(wait)
	delay := 10 * time.Millisecond
	for !fresh(path, since) {
		left := time.Until(deadline)
		if left <= 0 {
			return ctx.Err()
		}
		if !sleep(ctx, min(delay, left)) {
			return ctx.Err()
		}
		delay = min(delay*2, 200*time.Millisecond)
	}
	return ctx.Err()
}
