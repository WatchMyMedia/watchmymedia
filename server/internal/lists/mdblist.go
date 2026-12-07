package lists

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"watchmymedia/server/internal/mdblist"
	"watchmymedia/server/internal/tmdb"
)

// MDBList's refusals, worded for a list's page. The client in
// internal/mdblist, which review scores share, answers with its own
// errors; mdbErr words them.
var (
	ErrMDBListKey      = &RefusedError{Reason: "MDBList refused the key"}
	ErrMDBListNotFound = &RefusedError{Reason: "MDBList has no such list; it may be private or deleted"}
	ErrMDBListNoKey    = &RefusedError{Reason: "An admin can add an MDBList key in Settings › Lists"}
	// ErrMDBListDenied is a list refused while MDBList accepts the key.
	ErrMDBListDenied = &RefusedError{Reason: "MDBList won't share this list with the server's key; it may be private"}
)

// mdbErr words what MDBList answered for a list's page.
func mdbErr(err error) error {
	switch {
	case errors.Is(err, mdblist.ErrKey):
		return ErrMDBListKey
	case errors.Is(err, mdblist.ErrDenied):
		return ErrMDBListDenied
	case errors.Is(err, mdblist.ErrNotFound):
		return ErrMDBListNotFound
	case errors.Is(err, mdblist.ErrNoKey):
		return ErrMDBListNoKey
	}
	return err
}

var mdbName = regexp.MustCompile(`^[A-Za-z0-9_.~-]{1,100}$`)

// ParseMDBListRef reads a list's ID, "user/name", or its mdblist.com link
// ("https://mdblist.com/lists/user/name").
func ParseMDBListRef(ref string) (mdblist.ListRef, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return mdblist.ListRef{}, invalid("Enter the MDBList list's ID, user/name, or its link")
	}
	if n, err := strconv.Atoi(ref); err == nil && n > 0 {
		return mdblist.ListRef{ID: n}, nil
	}
	path := ref
	if strings.Contains(ref, "mdblist.com") {
		raw := ref
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") != "mdblist.com" {
			return mdblist.ListRef{}, invalid("That isn't a link to a list on mdblist.com")
		}
		p, ok := strings.CutPrefix(strings.Trim(u.Path, "/"), "lists/")
		if !ok {
			return mdblist.ListRef{}, invalid("That link isn't to an MDBList list")
		}
		path = p
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 2 && mdbName.MatchString(parts[0]) && mdbName.MatchString(parts[1]) {
		return mdblist.ListRef{User: parts[0], Slug: parts[1]}, nil
	}
	return mdblist.ListRef{}, invalid("That isn't an MDBList list's ID, user/name, or link")
}

// MDBListSource makes lists from MDBList's lists, which follow IMDb's,
// Rotten Tomatoes' and Letterboxd's charts among others. Titles carry
// TMDB IDs; those that only carry IMDb or TheTVDB IDs are found on TMDB.
type MDBListSource struct {
	Client *mdblist.Client
	find   *resolver
}

// newMDBListSource is a source on client that finds titles without a TMDB
// ID through t.
func newMDBListSource(client *mdblist.Client, r *resolver) *MDBListSource {
	return &MDBListSource{Client: client, find: r}
}

func (*MDBListSource) Kind() string       { return KindMDBList }
func (*MDBListSource) Name(Params) string { return "MDBList" }

func (s *MDBListSource) Validate(r Request) error {
	_, err := ParseMDBListRef(r.Params.Ref)
	return err
}

func (s *MDBListSource) Fetch(ctx context.Context, r Request) (Result, error) {
	ref, err := ParseMDBListRef(r.Params.Ref)
	if err != nil {
		return Result{}, err
	}
	if !s.Client.Configured() {
		return Result{}, ErrMDBListNoKey
	}
	limit := min(max(r.Limit, 1), MaxEntries)
	link := ""
	if ref.User != "" {
		link = mdblist.ListInfo{UserName: ref.User, Slug: ref.Slug}.URL()
	} else {
		info, err := s.Client.Info(ctx, ref)
		if err != nil {
			return Result{}, mdbErr(err)
		}
		link = info.URL()
	}
	// Ask for more than the limit when the list is of both kinds and only
	// one is kept.
	ask := limit
	if r.MediaType != "all" {
		ask = min(2*limit, 1000)
	}
	items, err := s.Client.Items(ctx, ref, ask)
	if err != nil {
		return Result{}, mdbErr(err)
	}
	entries := make([]Entry, 0, len(items))
	for _, it := range items {
		kind := "movie"
		if it.MediaType == "show" || it.MediaType == "tv" {
			kind = "tv"
		}
		if !keeps(r.MediaType, kind) {
			continue
		}
		e := Entry{MediaType: kind, Title: it.Title, Year: int64(it.ReleaseYear), IMDbID: firstOf(it.IDs.IMDb, it.IMDbID), PosterPath: tmdbPoster(it.Poster)}
		e.TMDBID = int64(it.IDs.TMDB)
		if e.TMDBID == 0 {
			e.TMDBID = int64(it.TMDBID)
		}
		if e.TMDBID == 0 {
			found, ok, err := s.resolve(ctx, it, kind)
			if err != nil && ctx.Err() != nil {
				return Result{}, err
			}
			if ok {
				e.TMDBID, e.MediaType = int64(found.ID), found.MediaType
				if e.PosterPath == "" {
					e.PosterPath = found.PosterPath
				}
			}
		}
		entries = append(entries, e)
		if len(entries) >= limit {
			break
		}
	}
	return Result{Entries: finish(entries, r.MediaType, limit), URL: link}, nil
}

// resolve finds a title with no TMDB ID by its IMDb, then TheTVDB, ID.
func (s *MDBListSource) resolve(ctx context.Context, it mdblist.ListItem, kind string) (tmdb.ListItem, bool, error) {
	if s.find == nil {
		return tmdb.ListItem{}, false, nil
	}
	if imdb := firstOf(it.IDs.IMDb, it.IMDbID); imdb != "" {
		if got, ok, err := s.find.find(ctx, "imdb_id", imdb, kind); ok || err != nil {
			return got, ok, err
		}
	}
	tvdb := int64(it.IDs.TVDB)
	if tvdb == 0 {
		tvdb = int64(it.TVDBID)
	}
	if tvdb > 0 {
		return s.find.find(ctx, "tvdb_id", strconv.FormatInt(tvdb, 10), kind)
	}
	return tmdb.ListItem{}, false, nil
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

var tmdbImage = regexp.MustCompile(`^https://image\.tmdb\.org/t/p/[a-z0-9]+(/[A-Za-z0-9_-]+\.(?:jpg|png|webp))$`)

// tmdbPoster is the TMDB poster path in an MDBList poster address, or ""
// when the poster is from elsewhere: apps load posters through the
// server's TMDB image cache.
func tmdbPoster(link string) string {
	if m := tmdbImage.FindStringSubmatch(link); m != nil {
		return m[1]
	}
	return ""
}
