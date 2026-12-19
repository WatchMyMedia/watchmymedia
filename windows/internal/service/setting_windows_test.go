package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// A switch is on until it's turned off, and whoever watches its key hears
// of a change at once: the service's Keep awake applies as an
// administrator changes it, not at the program's next change.
func TestASettingIsOnUntilTurnedOffAndItsChangesAreHeard(t *testing.T) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	path := `Software\WatchMyMedia test ` + hex.EncodeToString(b)
	s := Setting{registry.CURRENT_USER, path, "KeepAwake"}
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, path) })
	if !s.On() {
		t.Error("off before anyone chose")
	}
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	heard := make(chan struct{}, 8)
	ended := make(chan error, 1)
	go func() { ended <- s.Watch(ctx, func() { heard <- struct{}{} }) }()
	time.Sleep(100 * time.Millisecond) // the watch is set
	if err := s.Set(false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-heard:
	case <-time.After(5 * time.Second):
		t.Fatal("the change wasn't heard")
	}
	if s.On() {
		t.Error("on after turning it off")
	}
	cancel()
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still watching after it was told to stop")
	}
	gone := Setting{registry.CURRENT_USER, path + `\none`, "KeepAwake"}
	if gone.Watch(context.Background(), func() {}) == nil {
		t.Error("watched a key that isn't there")
	}
}
