package worker

import (
	"context"
	"errors"
	"flag"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The tray in service mode, as a standard user of the PC: the update test
// on hosted Windows runs this as one, against the worker service, with the
// service's folder as its one argument (`-- <folder>`). It sees the status
// and pauses through the file the PC's users may read, can't read the
// token for anything more, and so asks for an administrator to leave.
func TestAStandardUserWatchesTheService(t *testing.T) {
	if flag.NArg() != 1 {
		t.Skip("the update test runs this as a standard user, with the service's folder")
	}
	dir := flag.Arg(0)
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("run as an administrator, not a standard user")
	}
	if _, err := ReadAdminControl(dir); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("a standard user read the token for everything: %v", err)
	}
	changed := make(chan struct{}, 1)
	asked := false
	c := New(Config{Dir: dir, OnChange: func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, Admin: func(context.Context, string, Choice) (Status, error) {
		// Windows would ask for an administrator here; nobody answers.
		asked = true
		return Status{}, errors.New("declined")
	}})
	if !c.Watching() {
		t.Fatal("not watching the service")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitView(t, c, changed, "the service's play", func(v View) bool { return v.Have && v.Status.Plays == 1 })
	for _, paused := range []bool{true, false} {
		if err := c.Change(context.Background(), Settings{Paused: &paused}); err != nil {
			t.Fatalf("pausing %v: %v", paused, err)
		}
		waitView(t, c, changed, "paused as asked", func(v View) bool { return v.Status.Paused == paused })
	}
	leave, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	if _, err := c.Leave(leave); err == nil || !asked {
		t.Errorf("left without an administrator: %v, asked %v", err, asked)
	}
}
