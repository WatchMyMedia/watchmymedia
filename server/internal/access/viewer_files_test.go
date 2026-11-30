package access

import (
	"path/filepath"
	"testing"
)

// PresentFile answers by id what File answers from a file's path, height
// and title, for every file of the library.
func TestPresentFileAgreesWithFile(t *testing.T) {
	lib := testLibrary()
	// An unmatched file, which follows the no-rating switch.
	lib.Files = append(lib.Files, File{ID: 10, Path: filepath.Join(lib.Folders[0].Path, "Unknown.mkv"), Height: 720})
	for _, l := range []*Limits{
		{AllFolders: false, Folders: map[int64]bool{1: true, 4: true}, MaxQuality: "1080p", MovieRatings: []string{"G", "PG", "PG-13"}, LiveTV: true},
		{AllFolders: true, HideUnrated: true, Titles: []TitleRule{{Kind: KindMovie, TMDBID: 101, Allow: false}}, LiveTV: true},
		{AllFolders: true, MaxQuality: "720p", ConvertAbove: true, LiveTV: true},
	} {
		v := Preview(7, l, lib)
		for _, f := range lib.Files {
			h := f.Height
			if got, want := v.PresentFile(f.ID), v.File(f.Path, &h, f.MovieID, f.EpisodeID); got != want {
				t.Errorf("limits %+v: file %d is %v by id and %v by File", l, f.ID, got, want)
			}
		}
	}
	var none *Viewer
	if !none.PresentFile(1) {
		t.Error("someone without limits can't play a file")
	}
}
