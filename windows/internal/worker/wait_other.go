//go:build !windows

package worker

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// waitFile waits until dir holds name. Away from Windows, only the tests
// run, so it looks again after a growing pause.
func waitFile(ctx context.Context, dir, name string) error {
	delay := 10 * time.Millisecond
	for {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return nil
		}
		if !sleep(ctx, delay) {
			return ctx.Err()
		}
		delay = min(delay*2, 200*time.Millisecond)
	}
}
