package mdblist

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// ListRef names a list: its numeric ID, or its owner and slug.
type ListRef struct {
	ID   int
	User string
	Slug string
}

// Path is the list's address on the API.
func (r ListRef) Path() string {
	if r.ID > 0 {
		return "/lists/" + strconv.Itoa(r.ID)
	}
	return "/lists/" + url.PathEscape(r.User) + "/" + url.PathEscape(r.Slug)
}

// ListInfo is what MDBList says about a list.
type ListInfo struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	UserName  string `json:"user_name"`
	Slug      string `json:"slug"`
	MediaType string `json:"mediatype"`
	Items     int    `json:"items"`
}

// URL is the list's page on mdblist.com.
func (i ListInfo) URL() string {
	if i.UserName == "" || i.Slug == "" {
		return ""
	}
	return "https://mdblist.com/lists/" + url.PathEscape(i.UserName) + "/" + url.PathEscape(i.Slug)
}

// Info is /lists/{id} or /lists/{user}/{name}: the list's name and owner.
// MDBList answers with an array, of two lists when a list has a movie
// half and a show half.
func (c *Client) Info(ctx context.Context, ref ListRef) (ListInfo, error) {
	var out []ListInfo
	if err := c.Get(ctx, ref.Path(), nil, &out); err != nil {
		return ListInfo{}, err
	}
	if len(out) == 0 {
		return ListInfo{}, ErrNotFound
	}
	return out[0], nil
}

// ListItem is a title on a list.
type ListItem struct {
	Rank        Int    `json:"rank"`
	Title       string `json:"title"`
	ReleaseYear Int    `json:"release_year"`
	MediaType   string `json:"mediatype"` // movie or show
	IMDbID      string `json:"imdb_id"`
	TVDBID      Int    `json:"tvdb_id"`
	TMDBID      Int    `json:"tmdb_id"`
	Poster      string `json:"poster"`
	IDs         struct {
		TMDB Int    `json:"tmdb"`
		IMDb string `json:"imdb"`
		TVDB Int    `json:"tvdb"`
	} `json:"ids"`
}

// Items is a list's titles in rank order, at most limit (MDBList gives up
// to 1,000 a call). Its reply holds movies and shows apart; they are put
// back together by rank.
func (c *Client) Items(ctx context.Context, ref ListRef, limit int) ([]ListItem, error) {
	q := url.Values{"limit": {strconv.Itoa(max(limit, 1))}, "append_to_response": {"poster"}}
	var raw json.RawMessage
	if err := c.Get(ctx, ref.Path()+"/items", q, &raw); err != nil {
		return nil, err
	}
	var items []ListItem
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("mdblist: decode items: %w", err)
		}
	} else {
		var split struct {
			Movies []ListItem `json:"movies"`
			Shows  []ListItem `json:"shows"`
		}
		if err := json.Unmarshal(raw, &split); err != nil {
			return nil, fmt.Errorf("mdblist: decode items: %w", err)
		}
		for i := range split.Shows {
			if split.Shows[i].MediaType == "" {
				split.Shows[i].MediaType = "show"
			}
		}
		for i := range split.Movies {
			if split.Movies[i].MediaType == "" {
				split.Movies[i].MediaType = "movie"
			}
		}
		items = append(split.Movies, split.Shows...)
	}
	slices.SortStableFunc(items, func(a, b ListItem) int { return int(a.Rank) - int(b.Rank) })
	return items, nil
}

// Int reads a whole number MDBList may send as a number, a string of
// digits or null.
type Int int64

func (f *Int) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		if x, ferr := strconv.ParseFloat(s, 64); ferr == nil {
			*f = Int(x)
			return nil
		}
		// Not a number (an ID such as "m917496"): no value.
		*f = 0
		return nil //nolint:nilerr // an unreadable ID is no ID, not a failed reply
	}
	*f = Int(n)
	return nil
}

// Number reads a number MDBList may send as a number, a string or null;
// nil when there is none.
type Number struct{ V *float64 }

func (n *Number) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	n.V = nil
	if s == "" || s == "null" {
		return nil
	}
	if x, err := strconv.ParseFloat(s, 64); err == nil {
		n.V = &x
	}
	return nil
}

// Text reads a string MDBList may send as a number or null in its place;
// "" when it isn't a string. A score's url is one: IMDb's is a number.
type Text string

func (t *Text) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = ""
	}
	*t = Text(s)
	return nil
}
