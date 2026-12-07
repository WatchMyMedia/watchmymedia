package ratings

import (
	"slices"
	"strings"
	"testing"
)

// TestFormat words one score from each source as the apps show and say it.
func TestFormat(t *testing.T) {
	for _, c := range []struct {
		source  string
		value   float64
		votes   int64
		link    string
		want    Rating
		comment string
	}{
		{source: "tomatoes", value: 92, votes: 312, link: "https://www.rottentomatoes.com/m/a_film",
			want: Rating{Source: "tomatoes", Label: "RT", Name: "Rotten Tomatoes", Display: "92%", Spoken: "Rotten Tomatoes, 92 percent",
				Score: 92, Votes: 312, VotesText: "312 reviews", URL: "https://www.rottentomatoes.com/m/a_film"}},
		{source: "popcorn", value: 88, votes: 5214,
			want: Rating{Source: "popcorn", Label: "RT Audience", Name: "Rotten Tomatoes Audience", Display: "88%", Spoken: "Rotten Tomatoes audience, 88 percent",
				Score: 88, Votes: 5214, VotesText: "5,214 ratings"}},
		{source: "imdb", value: 7.8, votes: 184210, link: "https://www.imdb.com/title/tt0000001/",
			want: Rating{Source: "imdb", Label: "IMDb", Name: "IMDb", Display: "7.8", Spoken: "IMDb, 7.8 out of 10",
				Score: 78, Votes: 184210, VotesText: "184,210 votes", URL: "https://www.imdb.com/title/tt0000001/"}},
		{source: "imdb", value: 8, votes: 1, comment: "a whole number keeps its decimal; one vote is singular",
			want: Rating{Source: "imdb", Label: "IMDb", Name: "IMDb", Display: "8.0", Spoken: "IMDb, 8.0 out of 10", Score: 80, Votes: 1, VotesText: "1 vote"}},
		{source: "metacritic", value: 73, votes: 1,
			want: Rating{Source: "metacritic", Label: "Metacritic", Name: "Metacritic", Display: "73", Spoken: "Metacritic, 73 out of 100",
				Score: 73, Votes: 1, VotesText: "1 review"}},
		{source: "metacriticuser", value: 8.1, votes: 1204,
			want: Rating{Source: "metacriticuser", Label: "Metacritic Users", Name: "Metacritic Users", Display: "8.1", Spoken: "Metacritic users, 8.1 out of 10",
				Score: 81, Votes: 1204, VotesText: "1,204 ratings"}},
		{source: "letterboxd", value: 4.1, votes: 1234567,
			want: Rating{Source: "letterboxd", Label: "Letterboxd", Name: "Letterboxd", Display: "4.1", Spoken: "Letterboxd, 4.1 out of 5",
				Score: 82, Votes: 1234567, VotesText: "1,234,567 ratings"}},
		{source: "trakt", value: 81, votes: 950,
			want: Rating{Source: "trakt", Label: "Trakt", Name: "Trakt", Display: "81%", Spoken: "Trakt, 81 percent", Score: 81, Votes: 950, VotesText: "950 votes"}},
		{source: "tmdb", value: 7.84, votes: 22000, comment: "rounded to one decimal",
			want: Rating{Source: "tmdb", Label: "TMDB", Name: "The Movie Database", Display: "7.8", Spoken: "The Movie Database, 7.8 out of 10", Score: 78, Votes: 22000, VotesText: "22,000 votes"}},
		{source: "rogerebert", value: 3.5, votes: 1, link: "https://www.rogerebert.com/reviews/a-film", comment: "one critic: no votes",
			want: Rating{Source: "rogerebert", Label: "Roger Ebert", Name: "Roger Ebert", Display: "3.5/4", Spoken: "Roger Ebert, 3.5 out of 4",
				Score: 88, URL: "https://www.rogerebert.com/reviews/a-film"}},
		{source: "rogerebert", value: 4,
			want: Rating{Source: "rogerebert", Label: "Roger Ebert", Name: "Roger Ebert", Display: "4/4", Spoken: "Roger Ebert, 4 out of 4", Score: 100}},
		{source: "myanimelist", value: 8.6, votes: 40,
			want: Rating{Source: "myanimelist", Label: "MyAnimeList", Name: "MyAnimeList", Display: "8.6", Spoken: "MyAnimeList, 8.6 out of 10", Score: 86, Votes: 40, VotesText: "40 ratings"}},
	} {
		got, ok := Format(c.source, c.value, c.votes, c.link)
		if !ok || got != c.want {
			t.Errorf("Format(%s, %v, %d) = %+v, %v; want %+v (%s)", c.source, c.value, c.votes, got, ok, c.want, c.comment)
		}
	}
	if _, ok := Format("newsite", 5, 10, ""); ok {
		t.Error("a source the server doesn't word was worded")
	}
	tmdbWant := Rating{Source: "tmdb", Label: "TMDB", Name: "The Movie Database", Display: "6.9", Spoken: "The Movie Database, 6.9 out of 10", Score: 69, Votes: 1834, VotesText: "1,834 votes"}
	if got, ok := TMDB(6.94, 1834); !ok || got != tmdbWant {
		t.Errorf("TMDB(6.94, 1834) = %+v, %v", got, ok)
	}
	if _, ok := TMDB(0, 3); ok {
		t.Error("TMDB worded a title without a score")
	}
}

// TestEverySourceWorded keeps the table whole: every source has a label,
// a name, a scale and an example worded in full, with votes where the
// source counts them.
func TestEverySourceWorded(t *testing.T) {
	for _, s := range sources {
		if s.label == "" || s.full == "" || s.top <= 0 || s.host == "" || s.example <= 0 || s.example > s.top {
			t.Errorf("%s is missing a part: %+v", s.name, s)
		}
		if (s.exampleVotes > 0) != (s.votes[0] != "") {
			t.Errorf("%s's example votes %d; it counts %q", s.name, s.exampleVotes, s.votes)
		}
		example, _, ok := Example(s.name)
		if !ok || example.Label != s.label || example.Name != s.full || example.Display != s.display(s.example) || example.Spoken == "" ||
			(example.VotesText == "") != (s.exampleVotes == 0) || example.URL != "" {
			t.Errorf("Example(%s) = %+v, %v", s.name, example, ok)
		}
	}
	for _, n := range DefaultSources {
		if !Known(n) {
			t.Errorf("default source %s isn't worded", n)
		}
	}
	want := Rating{Source: "tomatoes", Label: "RT", Name: "Rotten Tomatoes", Display: "92%", Spoken: "Rotten Tomatoes, 92 percent", Score: 92, Votes: 312, VotesText: "312 reviews"}
	if example, note, _ := Example("tomatoes"); example != want || note != "" {
		t.Errorf("RT's preview = %+v, note %q", example, note)
	}
	if _, note, _ := Example("letterboxd"); note != "films only" {
		t.Errorf("Letterboxd's note %q", note)
	}
	if _, _, ok := Example("newsite"); ok {
		t.Error("an example for a source the server doesn't word")
	}
	if !slices.Equal(All()[:4], DefaultSources) {
		t.Errorf("Settings lists %v first; want the defaults", All()[:4])
	}
}

func TestNormalize(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		source       string
		value, score *float64
		want         float64
		ok           bool
	}{
		{"imdb", f(7.8), f(78), 7.8, true},
		{"imdb", nil, f(78), 7.8, true},
		{"tomatoes", f(92), f(92), 92, true},
		// Letterboxd out of 10 and TMDB out of 100, as MDBList's batch
		// replies have sent them, read from the score.
		{"letterboxd", f(8.2), f(82), 4.1, true},
		{"tmdb", f(78), f(78), 7.8, true},
		// The same with no score: from the nearest wider scale.
		{"letterboxd", f(8.2), nil, 4.1, true},
		{"tmdb", f(78), nil, 7.8, true},
		// A score that rounds differently is not a scale change.
		{"rogerebert", f(3.5), f(88), 3.5, true},
		{"metacriticuser", f(8.1), f(80), 8.1, true},
		{"metacritic", f(150), nil, 0, false},
		{"imdb", f(-1), nil, 0, false},
		{"imdb", nil, nil, 0, false},
		{"imdb", nil, f(0), 0, false},
		// A source the server doesn't word is kept as sent, to show once
		// it does.
		{"newsite", f(5), f(50), 5, true},
		{"newsite", nil, f(50), 50, true},
		{"newsite", nil, nil, 0, false},
	} {
		got, ok := Normalize(c.source, c.value, c.score)
		if ok != c.ok || (ok && (got-c.want > 1e-9 || c.want-got > 1e-9)) {
			t.Errorf("Normalize(%s, %v, %v) = %v, %v; want %v, %v", c.source, valueOf(c.value), valueOf(c.score), got, ok, c.want, c.ok)
		}
	}
	if Score("newsite", 5, f(64)) != 64 || Score("newsite", 5, nil) != 0 || Score("imdb", 7.84, nil) != 78 || Score("tomatoes", 120, nil) != 100 {
		t.Error("Score didn't put values on 0 to 100")
	}
}

func valueOf(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

// TestLinks keeps only https links on each source's own site.
func TestLinks(t *testing.T) {
	for link, want := range map[string]bool{
		"https://www.imdb.com/title/tt0000001/": true,
		"https://imdb.com/title/tt0000001/":     true,
		"https://m.imdb.com/title/tt0000001/":   true,
		"http://www.imdb.com/title/tt0000001/":  false,
		"https://notimdb.com/title/tt0000001/":  false,
		"https://example.com/imdb.com":          false,
		"https://imdb.com.example.com/":         false,
		"https://user@www.imdb.com/":            false,
		"javascript:alert(1)":                   false,
		"":                                      false,
	} {
		got, _ := Format("imdb", 7, 0, link)
		if (got.URL != "") != want {
			t.Errorf("link %q kept = %v; want %v", link, got.URL != "", want)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := Validate([]string{"imdb", "tomatoes"}); err != nil {
		t.Fatal(err)
	}
	many := slices.Repeat([]string{"imdb"}, MaxSources+1)
	for _, bad := range [][]string{nil, {}, {"imdb", "imdb"}, {"newsite"}, {"IMDb"}, many} {
		if err := Validate(bad); err == nil {
			t.Errorf("Validate(%v) passed", bad)
		}
	}
	if err := Validate([]string{"imdb", "imdb"}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("a source chosen twice: %v", err)
	}
}

func TestLead(t *testing.T) {
	src, v := "tomatoes", 92.0
	r := Lead(&src, &v)
	if r == nil || r.Display != "92%" || r.Label != "RT" || r.Votes != 0 || r.URL != "" {
		t.Errorf("Lead = %+v", r)
	}
	if Lead(nil, &v) != nil || Lead(&src, nil) != nil {
		t.Error("a title with no lead has one")
	}
	other := "newsite"
	if Lead(&other, &v) != nil {
		t.Error("an unworded source leads")
	}
}

func TestNextAt(t *testing.T) {
	now := mustDate("2026-12-07")
	for released, want := range map[string]int{
		"2026-12-01": 2,  // just out
		"2027-03-01": 2,  // not out yet
		"2026-10-15": 2,  // 53 days
		"2026-08-01": 7,  // months
		"2025-12-31": 7,  // within the year
		"2020-05-05": 30, // older
		"":           30,
		"unknown":    30,
	} {
		if got := NextAt(released, now).Sub(now) / day; int(got) != want {
			t.Errorf("NextAt(%q) is %d days; want %d", released, got, want)
		}
	}
}
