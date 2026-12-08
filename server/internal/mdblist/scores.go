package mdblist

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// MaxBatch is the most TMDB IDs one lookup sends, as Kometa's client
// sends them; a lookup of any size counts as one request.
const MaxBatch = 100

// Score is one source's score for a title, as MDBList sends it.
type Score struct {
	// Source is MDBList's name for it; RT's audience score, which MDBList
	// has called tomatoesaudience and popcorn, is always popcorn here.
	Source string
	// Value is the score as the source gives it; nil when MDBList has
	// none. The scale is the source's own, except that MDBList has sent
	// Letterboxd's out of 10 in batch replies and TMDB's out of 100: the
	// caller, which knows each scale, puts those right.
	Value *float64
	// Score is MDBList's 0-100 for it; nil when it sent none.
	Score *float64
	Votes int64
	// URL is what MDBList sent as the url when it is text: a path on the
	// source's site (/m/lantern), not an address. IMDb's is a number,
	// which is no URL.
	URL string
}

// Title is a title's scores by its TMDB ID.
type Title struct {
	TMDBID int64
	Scores []Score
}

// Scores looks up titles' scores by TMDB ID, at most MaxBatch at once;
// kind is movie or show. Titles MDBList doesn't have are left out of the
// reply.
func (c *Client) Scores(ctx context.Context, kind string, ids []int64) ([]Title, error) {
	if kind != "movie" && kind != "show" {
		return nil, fmt.Errorf("mdblist: no lookup for %q", kind)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > MaxBatch {
		return nil, fmt.Errorf("mdblist: %d IDs in one lookup, past %d", len(ids), MaxBatch)
	}
	var raw []json.RawMessage
	if err := c.Post(ctx, "/tmdb/"+kind+"/", nil, map[string]any{"ids": ids}, &raw); err != nil {
		return nil, err
	}
	out := make([]Title, 0, len(raw))
	for _, r := range raw {
		// Scalars are read whatever their type, since one surprise, such
		// as IMDb's url as a number (seen 2026-12-08), would otherwise
		// lose the whole lookup. The title's id is MDBList's own (469990
		// beside TMDB's 603), so it is never read as the TMDB ID.
		var t struct {
			TMDBID  Int `json:"tmdbid"`
			TMDBID2 Int `json:"tmdb_id"`
			IDs     struct {
				TMDB Int `json:"tmdb"`
			} `json:"ids"`
			Ratings []struct {
				Source Text   `json:"source"`
				Value  Number `json:"value"`
				Score  Number `json:"score"`
				Votes  Int    `json:"votes"`
				URL    Text   `json:"url"`
			} `json:"ratings"`
		}
		if err := json.Unmarshal(r, &t); err != nil {
			return nil, fmt.Errorf("%w: decode scores: %w", ErrBadReply, err)
		}
		id := int64(firstInt(t.TMDBID, t.TMDBID2, t.IDs.TMDB))
		if id <= 0 {
			continue
		}
		title := Title{TMDBID: id, Scores: make([]Score, 0, len(t.Ratings))}
		for _, s := range t.Ratings {
			src := strings.ToLower(strings.TrimSpace(string(s.Source)))
			if src == "tomatoesaudience" {
				src = "popcorn"
			}
			if src == "" || none(s.Value.V, s.Score.V, int64(s.Votes)) {
				continue
			}
			title.Scores = append(title.Scores, Score{Source: src, Value: s.Value.V, Score: s.Score.V, Votes: max(0, int64(s.Votes)), URL: strings.TrimSpace(string(s.URL))})
		}
		out = append(out, title)
	}
	return out, nil
}

// none is MDBList's way of saying a source has no score for a title: a
// null value with a null or zero score, or zero for all three.
func none(value, score *float64, votes int64) bool {
	zero := func(v *float64) bool { return v == nil || *v == 0 }
	return (value == nil && zero(score)) || (zero(value) && zero(score) && votes == 0)
}

func firstInt(v ...Int) Int {
	for _, n := range v {
		if n > 0 {
			return n
		}
	}
	return 0
}
