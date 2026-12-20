//go:build darwin

package macupdate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The private folder's own access list is cleared, and one on a folder
// above that lets another account write is refused.
func TestPrivateAndAccessLists(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(root, "update")
	if _, err := Private(dir); err != nil {
		t.Fatal(err)
	}
	sh(t, "chmod", "+a", "group:everyone allow add_file,delete_child", dir)
	if !hasACL(t, dir) {
		t.Fatal("no access list to clear")
	}
	if _, err := Private(dir); err != nil {
		t.Fatal(err)
	}
	if hasACL(t, dir) {
		t.Error("the access list stays")
	}
	above := filepath.Join(root, "above")
	if err := os.Mkdir(above, 0o700); err != nil {
		t.Fatal(err)
	}
	sh(t, "chmod", "+a", "group:everyone allow add_subdirectory", above)
	if _, err := Private(filepath.Join(above, "update")); err == nil || !strings.Contains(err.Error(), "access list") {
		t.Errorf("below a folder whose access list lets everyone write: %v", err)
	}
	me := map[string]bool{"user:root": true, "user:me": true}
	for _, tc := range []struct {
		listing string
		ok      bool
	}{
		{"drwx------  2 me  staff  64 Dec 19 04:25 /x", true},
		{"drwx------  2 me  staff  64 Dec 19 04:25 /x\n 0: group:everyone deny delete", true},
		{"drwx------  2 me  staff  64 Dec 19 04:25 /x\n 0: user:me allow add_file", true},
		{"drwx------  2 me  staff  64 Dec 19 04:25 /x\n 0: group:everyone allow list,search", true},
		{"drwx------  2 me  staff  64 Dec 19 04:25 /x\n 0: group:staff allow add_file", false},
		{"drwx------  2 me  staff  64 Dec 19 04:25 /x\n 0: user:other inherited allow delete_child", false},
		{"drwx------  2 me  staff  64 Dec 19 04:25 /x\n 0: group:everyone deny delete\n 1: user:other allow writesecurity", false},
	} {
		if err := aclRefuses("/x", tc.listing, me); (err == nil) != tc.ok {
			t.Errorf("%q: %v", tc.listing, err)
		}
	}
}

func hasACL(t *testing.T, path string) bool {
	t.Helper()
	out, err := exec.CommandContext(context.Background(), ls, "-lde", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(strings.TrimSpace(string(out)), "\n") > 0
}
