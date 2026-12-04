package playback

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"watchmymedia/server/internal/sidecars"
)

// A play start takes a video's subtitle files from the scanner's index when
// it has seen the folder, and lists the folder only when it hasn't.
func TestSidecarsForUsesTheIndex(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "Heat (1995).mkv")
	if err := os.WriteFile(filepath.Join(dir, "Heat (1995).en.srt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	idx := sidecars.New()
	if got := SidecarsFor(idx, video); !reflect.DeepEqual(got, FindSidecars(video)) || len(got) != 1 {
		t.Fatalf("an unseen folder: %+v", got)
	}
	idx.Set(dir, []string{"Heat (1995).fr.forced.srt", "Other (2000).en.srt"})
	got := SidecarsFor(idx, video)
	if len(got) != 1 || !got[0].Forced || !strings.HasSuffix(got[0].Path, "Heat (1995).fr.forced.srt") || filepath.Dir(got[0].Path) != dir {
		t.Fatalf("from the index: %+v", got)
	}
	idx.Refresh(dir)
	if got := SidecarsFor(idx, video); !reflect.DeepEqual(got, FindSidecars(video)) {
		t.Fatalf("the index and the folder differ: %+v vs %+v", got, FindSidecars(video))
	}
	if got := SidecarsFor(nil, video); !reflect.DeepEqual(got, FindSidecars(video)) {
		t.Fatalf("no index: %+v", got)
	}
}
