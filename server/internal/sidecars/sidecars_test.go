package sidecars

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestIndexKeepsEachFoldersSubtitles(t *testing.T) {
	x := New()
	if _, ok := x.Names("/m/Heat"); ok {
		t.Fatal("an unseen folder was known")
	}
	x.Set("/m/Heat/", []string{"Heat.mkv", "Heat.fr.srt", "notes.txt", "Heat.en.SRT", "Heat.ass"})
	if names, ok := x.Names("/m/Heat"); !ok || !slices.Equal(names, []string{"Heat.ass", "Heat.en.SRT", "Heat.fr.srt"}) {
		t.Fatalf("names %v %v", names, ok)
	}
	x.Set("/m/Ronin", nil)
	if names, ok := x.Names("/m/Ronin"); !ok || len(names) != 0 {
		t.Fatalf("a folder with none: %v %v", names, ok)
	}
	var none *Index
	none.Set("/m", []string{"a.srt"})
	none.Refresh("/m")
	if _, ok := none.Names("/m"); ok {
		t.Fatal("a nil index knew a folder")
	}
}

func TestRefreshReadsRegularFilesOnly(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Heat.en.srt", "Heat.mkv"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "Heat.en.srt"), filepath.Join(dir, "Heat.fr.srt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "Extras.srt"), 0o755); err != nil {
		t.Fatal(err)
	}
	x := New()
	x.Refresh(dir)
	if names, _ := x.Names(dir); !slices.Equal(names, []string{"Heat.en.srt"}) {
		t.Fatalf("names %v", names)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	x.Refresh(dir)
	if _, ok := x.Names(dir); ok {
		t.Fatal("a folder that can't be read stayed known")
	}
}
