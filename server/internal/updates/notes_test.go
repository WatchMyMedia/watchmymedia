package updates

import (
	"testing"
	"testing/fstest"
)

func TestCurrentNotes(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"notes/.gitkeep":   {},
		"notes/3.6.0.md":   {Data: []byte("What 3.6.0 changes.\n\n- One thing\n")},
		"notes/3.6.1.md":   {Data: []byte("\n\n")},
		"notes/README.txt": {Data: []byte("not notes")},
	}
	for _, c := range []struct {
		version, want string
		ok            bool
	}{
		{"v3.6.0", "What 3.6.0 changes.\n\n- One thing", true},
		{"3.6.0", "What 3.6.0 changes.\n\n- One thing", true},
		// A pre-release has the notes of the release it leads to.
		{"v3.6.0-rc.1", "What 3.6.0 changes.\n\n- One thing", true},
		// No release, or none of this one's.
		{"dev", "", false},
		{"v3.6.0-4-gabc1234", "", false},
		{"v3.6.0-dirty", "", false},
		{"v3.5.2", "", false},
		{"v3.6.1", "", false},
		{"", "", false},
	} {
		if got, ok := currentNotes(fsys, c.version); got != c.want || ok != c.ok {
			t.Errorf("currentNotes(%q) = %q, %v; want %q, %v", c.version, got, ok, c.want, c.ok)
		}
	}
	// A build without notes has the folder's placeholder alone.
	if got, ok := currentNotes(fstest.MapFS{"notes/.gitkeep": {}}, "v3.6.0"); ok || got != "" {
		t.Errorf("a build without notes has %q", got)
	}
}
