package access

import (
	"path/filepath"
	"testing"
)

// testLibrary is a small library over three folders: films, films in 4K
// and a kids' shelf, with a show whose episodes are on both sides of 1080p.
func testLibrary() *Library {
	p := func(parts ...string) string {
		return filepath.Join(append([]string{string(filepath.Separator)}, parts...)...)
	}
	r := func(s string) string { return s }
	lib := &Library{
		Folders: []Folder{
			{ID: 1, LibraryID: 1, Path: p("media", "movies")},
			{ID: 2, LibraryID: 1, Path: p("media", "movies-4k")},
			{ID: 3, LibraryID: 1, Path: p("media", "kids")},
			{ID: 4, LibraryID: 2, Path: p("media", "tv")},
			// A folder whose name starts like another's must not take in its files.
			{ID: 5, LibraryID: 1, Path: p("media", "movies 2")},
		},
		Movies: map[int64]Title{
			1: {Kind: KindMovie, ID: 1, TMDBID: 101, Name: "The Long Tide", Rating: r("PG-13")},
			2: {Kind: KindMovie, ID: 2, TMDBID: 102, Name: "Only in 4K", Rating: r("PG")},
			3: {Kind: KindMovie, ID: 3, TMDBID: 103, Name: "Paper Boats", Rating: r("G")},
			4: {Kind: KindMovie, ID: 4, TMDBID: 104, Name: "Night Run", Rating: r("R")},
			5: {Kind: KindMovie, ID: 5, TMDBID: 105, Name: "Unrated Home Video", Rating: ""},
			6: {Kind: KindMovie, ID: 6, TMDBID: 106, Name: "In Movies 2", Rating: r("G")},
		},
		Shows: map[int64]Title{
			1: {Kind: KindShow, ID: 1, TMDBID: 201, Name: "Harbour Lights", Rating: r("TV-PG")},
		},
		Files: []File{
			{ID: 1, Path: p("media", "movies", "Long Tide.mkv"), Height: 1080, MovieID: 1},
			{ID: 2, Path: p("media", "movies-4k", "Long Tide.mkv"), Height: 2160, MovieID: 1},
			{ID: 3, Path: p("media", "movies-4k", "Only.mkv"), Height: 2160, MovieID: 2},
			{ID: 4, Path: p("media", "kids", "Paper Boats.mkv"), Height: 720, MovieID: 3},
			{ID: 5, Path: p("media", "movies", "Night Run.mkv"), Height: 1080, MovieID: 4},
			{ID: 6, Path: p("media", "movies", "Home.mkv"), Height: 480, MovieID: 5},
			{ID: 7, Path: p("media", "tv", "Harbour", "S01E01.mkv"), Height: 1080, EpisodeID: 11, ShowID: 1},
			{ID: 8, Path: p("media", "tv", "Harbour", "S01E02.mkv"), Height: 2160, EpisodeID: 12, ShowID: 1},
			{ID: 9, Path: p("media", "movies 2", "Six.mkv"), Height: 1080, MovieID: 6},
		},
	}
	return lib
}

func visible(d *Decision) (movies, shows, episodes []int64) {
	for _, set := range []struct {
		m   map[int64]struct{}
		out *[]int64
	}{{d.Movies, &movies}, {d.Shows, &shows}, {d.Episodes, &episodes}} {
		for id := range set.m {
			*set.out = append(*set.out, id)
		}
	}
	return movies, shows, episodes
}

func TestNoLimitsSeesEverything(t *testing.T) {
	d := Decide(testLibrary(), Unlimited())
	if d.Final.Movies != 6 || d.Final.Shows != 1 || d.Final.Episodes != 2 {
		t.Fatalf("unlimited sees %+v, want 6 movies, 1 show, 2 episodes", d.Final)
	}
	if Unlimited().Limited() {
		t.Fatal("Unlimited limits something")
	}
}

func TestFolders(t *testing.T) {
	l := Unlimited()
	l.AllFolders = false
	l.Folders = map[int64]bool{3: true, 4: true}
	d := Decide(testLibrary(), l)
	for _, id := range []int64{1, 2, 4, 5, 6} {
		if _, ok := d.Movies[id]; ok {
			t.Errorf("movie %d is outside the ticked folders but visible", id)
		}
	}
	if _, ok := d.Movies[3]; !ok {
		t.Error("Paper Boats is in a ticked folder but hidden")
	}
	if d.Final.Shows != 1 {
		t.Errorf("the TV folder is ticked: shows %d, want 1", d.Final.Shows)
	}
	// An undecided folder counts as not ticked.
	l.Folders = map[int64]bool{1: true, 2: false}
	d = Decide(testLibrary(), l)
	if _, ok := d.Movies[6]; ok {
		t.Error(`"movies 2" is undecided but its film is visible: a folder name that starts like another's took its files in`)
	}
}

func TestQuality(t *testing.T) {
	l := Unlimited()
	l.MaxQuality = "1080p"
	lib := testLibrary()
	d := Decide(lib, l)
	if _, ok := d.Movies[2]; ok {
		t.Error("a film only in 4K is visible at 1080p")
	}
	if _, ok := d.Movies[1]; !ok {
		t.Error("The Long Tide has a 1080p file but is hidden")
	}
	if _, ok := d.Episodes[12]; ok {
		t.Error("an episode only in 4K is visible at 1080p")
	}
	if d.Final.Shows != 1 {
		t.Error("the show has a 1080p episode and should stay")
	}
	if d.QualityOnly.Movies != 1 || d.QualityOnly.Episodes != 1 {
		t.Errorf("only above the quality: %+v, want 1 movie, 1 episode", d.QualityOnly)
	}
	v := Preview(9, l, lib)
	h1080, h2160 := int64(1080), int64(2160)
	if !v.File(lib.Files[0].Path, &h1080, 1, 0) || v.File(lib.Files[1].Path, &h2160, 1, 0) {
		t.Error("at 1080p the 1080p file should be offered and the 4K one not")
	}
	// Converting down offers everything and caps the play.
	l.ConvertAbove = true
	d = Decide(lib, l)
	if _, ok := d.Movies[2]; !ok {
		t.Error("converting down: a film only in 4K should be offered")
	}
	if Preview(9, l, lib).MaxHeight() != 1080 {
		t.Error("converting down should still cap the play at 1080")
	}
}

func TestRatingBands(t *testing.T) {
	lib := testLibrary()
	for _, c := range []struct {
		band   string
		movies []int64
	}{
		{BandLittleKids, []int64{3, 5, 6}},
		{BandOlderKids, []int64{2, 3, 5, 6}},
		{BandTeens, []int64{1, 2, 3, 5, 6}},
		{BandNone, []int64{1, 2, 3, 4, 5, 6}},
	} {
		l := Unlimited()
		l.RatingBand = c.band
		l.MovieRatings, l.ShowRatings = BandRatings(c.band)
		d := Decide(lib, l)
		if len(d.Movies) != len(c.movies) {
			m, _, _ := visible(d)
			t.Errorf("%q: movies %v, want %v", c.band, m, c.movies)
		}
		for _, id := range c.movies {
			if _, ok := d.Movies[id]; !ok {
				t.Errorf("%q hides movie %d", c.band, id)
			}
		}
	}
	// The show is TV-PG: hidden for little kids, shown for older kids.
	l := Unlimited()
	l.MovieRatings, l.ShowRatings = BandRatings(BandLittleKids)
	if Decide(lib, l).Final.Shows != 0 {
		t.Error("a TV-PG show is visible for little kids")
	}
	l.MovieRatings, l.ShowRatings = BandRatings(BandOlderKids)
	if Decide(lib, l).Final.Shows != 1 {
		t.Error("a TV-PG show is hidden for older kids")
	}
}

func TestUnrated(t *testing.T) {
	lib := testLibrary()
	l := Unlimited()
	l.MovieRatings, l.ShowRatings = BandRatings(BandLittleKids)
	if _, ok := Decide(lib, l).Movies[5]; !ok {
		t.Error("titles with no rating are shown unless hidden")
	}
	l.HideUnrated = true
	if _, ok := Decide(lib, l).Movies[5]; ok {
		t.Error("hide titles with no rating is on but one shows")
	}
	// An unmatched file follows the no-rating switch.
	v := Preview(9, l, lib)
	if v.File(lib.Files[5].Path, nil, 0, 0) {
		t.Error("an unmatched file shows while titles with no rating are hidden")
	}
	// A rating the bands don't know counts as none.
	nr := "NR"
	if Rating(&nr) != "" || Rating(nil) != "" {
		t.Error("NR and a rating not looked up should both read as no rating")
	}
}

func TestNamesWinOverRatingNotFiles(t *testing.T) {
	lib := testLibrary()
	l := Unlimited()
	l.RatingBand = BandOlderKids
	l.MovieRatings, l.ShowRatings = BandRatings(BandOlderKids)
	l.MaxQuality = "1080p"
	l.Titles = []TitleRule{
		{Kind: KindMovie, TMDBID: 101, Allow: true},  // PG-13, allowed by name
		{Kind: KindMovie, TMDBID: 103, Allow: false}, // G, hidden by name
		{Kind: KindMovie, TMDBID: 102, Allow: true},  // only in 4K: a name never brings it back
	}
	d := Decide(lib, l)
	if _, ok := d.Movies[1]; !ok {
		t.Error("a PG-13 film allowed by name is hidden by Older kids")
	}
	if _, ok := d.Movies[3]; ok {
		t.Error("a G film hidden by name is visible")
	}
	if _, ok := d.Movies[2]; ok {
		t.Error("a film only above the quality came back by name")
	}
	if ok, why := Explain(lib, l, KindMovie, 2); ok || why != ReasonQuality {
		t.Errorf("Explain(only in 4K) = %v %s, want false quality", ok, why)
	}
	if ok, why := Explain(lib, l, KindMovie, 1); !ok || why != ReasonAllowed {
		t.Errorf("Explain(allowed by name) = %v %s", ok, why)
	}
	if ok, why := Explain(lib, l, KindMovie, 4); ok || why != ReasonRating {
		t.Errorf("Explain(R for older kids) = %v %s", ok, why)
	}
}

func TestATitleInTwoFolders(t *testing.T) {
	lib := testLibrary()
	l := Unlimited()
	l.AllFolders = false
	l.Folders = map[int64]bool{2: true} // only the 4K folder
	l.MaxQuality = "1080p"
	d := Decide(lib, l)
	if _, ok := d.Movies[1]; ok {
		t.Error("The Long Tide's file in the ticked folder is above the quality; its 1080p file is in a folder not ticked: it should be hidden")
	}
	if ok, why := Explain(lib, l, KindMovie, 1); ok || why != ReasonQuality {
		t.Errorf("Explain = %v %s, want quality", ok, why)
	}
}

func TestCustomRatings(t *testing.T) {
	// R allowed without NC-17, and shows up to TV-14.
	l := Unlimited()
	l.RatingBand = BandCustom
	l.MovieRatings = UpTo(MovieRatings, "R")
	l.ShowRatings = UpTo(ShowRatings, "TV-14")
	if !l.ratingAllows("R") || l.ratingAllows("NC-17") || l.ratingAllows("TV-MA") || !l.ratingAllows("TV-14") {
		t.Errorf("custom ratings %v %v", l.MovieRatings, l.ShowRatings)
	}
	if UpTo(MovieRatings, "X") != nil {
		t.Error("an unknown highest rating should allow nothing rather than everything")
	}
}

func TestNilViewerAllowsEverything(t *testing.T) {
	var v *Viewer
	if !v.Movie(1) || !v.Show(1) || !v.Episode(1) || !v.File("/x", nil, 0, 0) || !v.LiveTV() || v.MaxQuality() != "" || v.Limited() {
		t.Fatal("a nil viewer must allow everything")
	}
}

func TestUnder(t *testing.T) {
	for _, c := range []struct {
		dir, path string
		want      bool
	}{
		{"/k", "/k/Film.mkv", true},
		{"/k", "/k", true},
		{"/k/", "/k/a/b.mkv", true},
		{"/k", "/kids/Film.mkv", false},
		{"/movies", "/movies 2/Film.mkv", false},
	} {
		if got := Under(c.dir, c.path); got != c.want {
			t.Errorf("Under(%q, %q) = %v", c.dir, c.path, got)
		}
	}
	if filepath.Separator == '\\' {
		if !Under(`D:/Media`, `D:\Media\Film.mkv`) || !Under(`D:\Media`, `D:/Media/Film.mkv`) || Under(`D:\Media`, `D:\Media 2\Film.mkv`) {
			t.Error("on Windows either separator should count, and a folder whose name starts like another's should not")
		}
	}
}
