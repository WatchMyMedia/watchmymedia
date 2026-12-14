package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotatingLogKeepsOneOlderFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	l, err := newRotatingLog(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.file.Close() })
	for _, line := range []string{"first line\n", "second line\n", "third line\n"} {
		if _, err := l.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "third line\n" {
		t.Errorf("server.log = %q, want only the newest line", got)
	}
	older, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if string(older) != "second line\n" {
		t.Errorf("server.log.1 = %q, want the line before", older)
	}
}
