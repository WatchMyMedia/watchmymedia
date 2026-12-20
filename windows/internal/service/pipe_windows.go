package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"regexp"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A Listener is the pipe a step connects to. Only user, SYSTEM and
// Administrators may open it, only from this PC, and its random name has
// this one instance, so no one else can stand in for either end.
type Listener struct {
	h    windows.Handle
	Name string
}

// pipeName is the only shape of name Dial opens: never a file.
var pipeName = regexp.MustCompile(`^\\\\\.\\pipe\\WatchMyMedia-[0-9a-f]{32}$`)

// Listen makes a pipe for a step that runs as another account, which user
// started or runs for.
func Listen(user *windows.SID) (*Listener, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	name := `\\.\pipe\WatchMyMedia-` + hex.EncodeToString(b[:])
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;" + user.String() + ")")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(name), windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 64<<10, 64<<10, 0, &sa)
	if err != nil {
		return nil, err
	}
	return &Listener{h: h, Name: name}, nil
}

// Accept waits for the step to connect, or for ended to close, as when its
// process ends without connecting.
func (l *Listener) Accept(ended <-chan struct{}) (*Link, error) {
	done := make(chan error, 1)
	go func() {
		err := windows.ConnectNamedPipe(l.h, nil)
		if errors.Is(err, windows.ERROR_PIPE_CONNECTED) || errors.Is(err, windows.ERROR_NO_DATA) {
			err = nil // it connected first, and may have sent all it had
		}
		done <- err
	}()
	var err error
	select {
	case err = <-done:
	case <-ended:
		// Connect to it here, so that ConnectNamedPipe returns. With its one
		// instance taken, the step did connect, and what it sent is there.
		f, e := os.OpenFile(l.Name, os.O_RDWR, 0)
		err = <-done
		if e == nil {
			f.Close()
			err = errors.New("the step ended without connecting")
		}
	}
	if err != nil {
		return nil, err
	}
	h := l.h
	l.h = 0 // the Link has it now
	return NewLink(os.NewFile(uintptr(h), l.Name)), nil
}

// Close closes a pipe no step connected to.
func (l *Listener) Close() error {
	if l.h == 0 {
		return nil
	}
	err := windows.CloseHandle(l.h)
	l.h = 0
	return err
}

// Dial connects a step to the pipe named on its command line, as no more
// than identification, so the end that made it can't act as this
// account. It returns that end's user, for a step that works for them,
// when this account may read it (0 otherwise, as for a step that runs as
// the desktop's user for an administrator).
func Dial(name string) (*Link, windows.Token, error) {
	if !pipeName.MatchString(name) {
		return nil, 0, errors.New("-pipe names no WatchMyMedia pipe")
	}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(name), windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return nil, 0, err
	}
	if t, err := windows.GetFileType(h); err != nil || t != windows.FILE_TYPE_PIPE {
		windows.CloseHandle(h)
		return nil, 0, errors.New("-pipe isn't a pipe")
	}
	asker, _ := pipeUser(h)
	return NewLink(os.NewFile(uintptr(h), name)), asker, nil
}

// pipeUser is the token of the process that made the pipe h is open on.
func pipeUser(h windows.Handle) (windows.Token, error) {
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(h, &pid); err != nil {
		return 0, err
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(p)
	var token windows.Token
	err = windows.OpenProcessToken(p, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE|windows.TOKEN_DUPLICATE, &token)
	return token, err
}
