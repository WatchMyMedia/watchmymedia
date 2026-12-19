package service

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A step and the tray talk over a pipe made for it: the step finds who
// made it, never opens anything but a WatchMyMedia pipe, and the tray stops
// waiting when the step ends without connecting.
func TestAStepTalksOnlyOverItsOwnPipe(t *testing.T) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	l, err := Listen(u.User.Sid)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	other, err := Listen(u.User.Sid) // another name, another pipe
	if err != nil {
		t.Fatal(err)
	}
	other.Close()
	got := make(chan Message, 1)
	go func() {
		link, asker, err := Dial(l.Name)
		if err != nil {
			t.Error(err)
			got <- Message{}
			return
		}
		defer link.Close()
		if asker == 0 {
			t.Error("the step doesn't know who asked")
		} else {
			if who, err := asker.GetTokenUser(); err != nil || !windows.EqualSid(who.User.Sid, u.User.Sid) {
				t.Errorf("asked by %v: %v", who, err)
			}
			asker.Close()
		}
		m, _ := link.Receive()
		tell(link, Progress{Stage: StageMove, Finished: true, OK: true})
		got <- m
	}()
	link, err := l.Accept(make(chan struct{}))
	if err != nil {
		t.Fatal(err)
	}
	_ = link.Send(Message{Worker: &WorkerPrep{Key: "wmmw_k"}})
	if m := <-got; m.Worker == nil || m.Worker.Key != "wmmw_k" {
		t.Errorf("the step got %+v", m)
	}
	if m, err := link.Receive(); err != nil || m.Progress == nil || !m.Progress.OK {
		t.Errorf("the tray got %+v %v", m, err)
	}
	link.Close()

	for _, name := range []string{`C:\Windows\win.ini`, `\\.\pipe\other`, `\\.\pipe\WatchMyMedia-` + strings.Repeat("0", 32) + `\..\x`} {
		if _, _, err := Dial(name); err == nil {
			t.Errorf("opened %s", name)
		}
	}

	quiet, err := Listen(u.User.Sid)
	if err != nil {
		t.Fatal(err)
	}
	defer quiet.Close()
	ended := make(chan struct{})
	close(ended)
	if _, err := quiet.Accept(ended); err == nil {
		t.Error("accepted a step that never connected")
	}
}
