package sorting

import "testing"

func TestTitleAndLetter(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		title      string
		skip, kept string // the sort title with articles left out, and kept
		letterSkip string
		letterKept string
	}{
		{"The Matrix", "Matrix", "The Matrix", "M", "T"},
		{"the office", "office", "the office", "O", "T"},
		{"A Quiet Place", "Quiet Place", "A Quiet Place", "Q", "A"},
		{"An Education", "Education", "An Education", "E", "A"},
		{"THE NIGHT DESK", "NIGHT DESK", "THE NIGHT DESK", "N", "T"},
		{"Alien", "Alien", "Alien", "A", "A"},
		{"Annie Hall", "Annie Hall", "Annie Hall", "A", "A"},
		{"A.I.", "A.I.", "A.I.", "A", "A"},
		{"Theodore", "Theodore", "Theodore", "T", "T"},
		{"The", "The", "The", "T", "T"},
		{"9 Songs", "9 Songs", "9 Songs", "#", "#"},
		{"(500) Days", "(500) Days", "(500) Days", "#", "#"},
		{"'Allo 'Allo!", "'Allo 'Allo!", "'Allo 'Allo!", "#", "#"},
		{"Élite", "Élite", "Élite", "#", "#"},
		{"The 100", "100", "The 100", "#", "T"},
		{"Ōoku", "Ōoku", "Ōoku", "#", "#"},
		{"", "", "", "#", "#"},
	} {
		if got := Title(c.title, true); got != c.skip {
			t.Errorf("Title(%q, skip) = %q, want %q", c.title, got, c.skip)
		}
		if got := Title(c.title, false); got != c.kept {
			t.Errorf("Title(%q, keep) = %q, want %q", c.title, got, c.kept)
		}
		if got := Letter(Title(c.title, true)); got != c.letterSkip {
			t.Errorf("letter of %q, skip = %q, want %q", c.title, got, c.letterSkip)
		}
		if got := Letter(Title(c.title, false)); got != c.letterKept {
			t.Errorf("letter of %q, keep = %q, want %q", c.title, got, c.letterKept)
		}
	}
}

func TestArticles(t *testing.T) {
	t.Parallel()
	var none *Articles
	if !none.Skip() {
		t.Error("a nil switch should leave articles out")
	}
	a := NewArticles(true)
	if !a.Skip() {
		t.Error("NewArticles(true) keeps articles")
	}
	a.Set(false)
	if a.Skip() {
		t.Error("Set(false) still leaves articles out")
	}
	if NewArticles(false).Skip() {
		t.Error("NewArticles(false) leaves articles out")
	}
}
