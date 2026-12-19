package service

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// The worker service's folder, and its key, are where Windows keeps
// ProgramData, whatever the environment says: whoever could set the
// variable for the service could otherwise move them.
func TestTheWorkerFolderIsWhereWindowsKeepsProgramData(t *testing.T) {
	want, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ProgramData", t.TempDir())
	if dir, err := WorkerDir(); err != nil || dir != filepath.Join(want, "WatchMyMedia Worker") {
		t.Errorf("%q %v, not in %s", dir, err, want)
	}
}
