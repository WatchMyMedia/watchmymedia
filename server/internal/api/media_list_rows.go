package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/lists"
	"watchmymedia/server/internal/memo"
)

// listsState is what the list routes keep between requests: the
// libraries' items for library lists, previews' fetches and TMDB's genres.
type listsState struct {
	library libraryItemsCache
	// matches and cards keep what lists' entries match in the library,
	// and those titles' cards, until the library changes.
	matches      genCache[listMatches]
	movieCards   genCache[BrowseItem]
	showCards    genCache[BrowseItem]
	preview      *memo.Map[string, lists.Result]
	previewGroup memo.Group
	genres       *memo.Map[string, []MediaListGenre]
	genreGroup   memo.Group
	// fetches limits what members' lists fetch from MDBList.
	fetches *listFetchLimits
}

func newListsState() *listsState {
	return &listsState{
		library:      libraryItemsCache{m: map[int64]libraryItemsEntry{}},
		preview:      memo.NewMap[string, lists.Result](5*time.Minute, 64),
		previewGroup: memo.Group{Timeout: time.Minute},
		genres:       memo.NewMap[string, []MediaListGenre](24*time.Hour, 4),
		genreGroup:   memo.Group{Timeout: 30 * time.Second},
		fetches:      newListFetchLimits(),
	}
}

// genCache keeps values by ID while the libraries are unchanged: for the
// library generation lists.Service counts while it runs, and at most ten
// minutes. Without a running service nothing is kept.
type genCache[V any] struct {
	mu  sync.Mutex
	gen uint64
	m   map[int64]genEntry[V]
}

type genEntry[V any] struct {
	at time.Time
	v  V
}

// generation is the libraries' generation now, and whether values may be
// kept for it.
func generation(deps Deps) (uint64, bool) {
	if deps.Lists == nil {
		return 0, false
	}
	return deps.Lists.LibraryGeneration()
}

func (c *genCache[V]) get(gen uint64, id int64) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[id]
	if !ok || c.gen != gen || time.Since(e.at) > 10*time.Minute {
		var zero V
		return zero, false
	}
	return e.v, true
}

func (c *genCache[V]) put(gen uint64, id int64, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || c.gen != gen || len(c.m) >= 20000 {
		c.m, c.gen = map[int64]genEntry[V]{}, gen
	}
	c.m[id] = genEntry[V]{at: time.Now(), v: v}
}

// listMatches are what a list's entries match in the library, for every
// screen: entries per media type, and each entry the library has, once
// per library that has it, in rank order. version says which of the
// list's fetches it is.
type listMatches struct {
	version string
	totals  map[string]listCounts
	refs    []rankRef
}

func listVersion(l db.MediaList) string { return deref(l.FetchedAt) + "|" + l.UpdatedAt }

// matchesOf reads lists' matches, from the cache where it has them. A
// watchlist's are in its own order (savedOrder); other lists' by rank.
func matchesOf(ctx context.Context, deps Deps, ls []db.MediaList) (map[int64]listMatches, error) {
	gen, live := generation(deps)
	out := map[int64]listMatches{}
	var need []int64
	watchlist := map[int64]bool{}
	for _, l := range ls {
		watchlist[l.ID] = lists.IsWatchlist(l)
		if m, ok := deps.listsState.matches.get(gen, l.ID); live && ok && m.version == listVersion(l) {
			out[l.ID] = m
			continue
		}
		need = append(need, l.ID)
		out[l.ID] = listMatches{version: listVersion(l), totals: map[string]listCounts{}}
	}
	if len(need) == 0 {
		return out, nil
	}
	totals, err := deps.Queries.CountMediaListEntries(ctx, need)
	if err != nil {
		return nil, err
	}
	for _, t := range totals {
		m := out[t.ListID]
		n := listCounts{entries: int(t.Entries)}
		if t.NotFound != nil {
			n.notFound = int(*t.NotFound)
		}
		m.totals[t.MediaType] = n
	}
	movies, err := deps.Queries.ListMediaListMovieRanks(ctx, need)
	if err != nil {
		return nil, err
	}
	for _, r := range movies {
		m := out[r.ListID]
		m.refs = append(m.refs, rankRef{rank: r.Rank, id: r.ID, libraryID: r.LibraryID, at: savedOrArrived(deref(r.SavedAt), r.ArrivedAt)})
		out[r.ListID] = m
	}
	shows, err := deps.Queries.ListMediaListShowRanks(ctx, need)
	if err != nil {
		return nil, err
	}
	for _, r := range shows {
		m := out[r.ListID]
		m.refs = append(m.refs, rankRef{rank: r.Rank, show: true, id: r.ID, libraryID: r.LibraryID, at: savedOrArrived(deref(r.SavedAt), r.ArrivedAt)})
		out[r.ListID] = m
	}
	for _, id := range need {
		m := out[id]
		slices.SortStableFunc(m.refs, func(a, b rankRef) int { return int(a.rank - b.rank) })
		if watchlist[id] {
			m.refs = savedOrder(m.refs)
		}
		out[id] = m
		if live {
			deps.listsState.matches.put(gen, id, m)
		}
	}
	return out, nil
}

// libraryItemsCache keeps each library's grid items for library lists,
// until the library changes (lists.Service counts changes while it runs)
// or ten minutes pass. Without a running service nothing is kept.
type libraryItemsCache struct {
	mu sync.Mutex
	m  map[int64]libraryItemsEntry
}

type libraryItemsEntry struct {
	gen   uint64
	at    time.Time
	items []BrowseItem
}

// items is a copy of lib's items, which the caller may mark and sort.
func (c *libraryItemsCache) items(ctx context.Context, deps Deps, lib db.Library) ([]BrowseItem, error) {
	var gen uint64
	live := false
	if deps.Lists != nil {
		gen, live = deps.Lists.LibraryGeneration()
	}
	if live {
		c.mu.Lock()
		e, ok := c.m[lib.ID]
		c.mu.Unlock()
		if ok && e.gen == gen && time.Since(e.at) < 10*time.Minute {
			return slices.Clone(e.items), nil
		}
	}
	items, err := libraryItems(ctx, deps, lib)
	if err != nil {
		return nil, err
	}
	if live {
		c.mu.Lock()
		c.m[lib.ID] = libraryItemsEntry{gen: gen, at: time.Now(), items: items}
		c.mu.Unlock()
	}
	return slices.Clone(items), nil
}

// libraryListItems is a library list's items: its library's movies or
// shows through the browse filter and sort it saved, those the person can
// see, marked for them. The library's items are shared by everyone, so the
// person's are picked after they are read.
func libraryListItems(ctx context.Context, deps Deps, l db.MediaList, marks *watchMarks) ([]BrowseItem, error) {
	p := lists.DecodeParams(l.Params)
	lib, err := deps.Queries.GetLibrary(ctx, p.LibraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return []BrowseItem{}, nil
	}
	if err != nil {
		return nil, err
	}
	items, err := deps.listsState.library.items(ctx, deps, lib)
	if err != nil {
		return nil, err
	}
	items = access.Filter(access.From(ctx), items, func(it BrowseItem) (string, int64) { return it.Kind, it.ID })
	marks.apply(items)
	items, _ = filterItems(items, &ItemsInput{Filter: p.Filter, Genre: p.Genre, Decade: p.Decade})
	by := lists.LibrarySort(p)
	order, err := titleOrderFor(ctx, deps, by)
	if err != nil {
		return nil, err
	}
	sortItems(items, by, order)
	return items, nil
}

// listCounts are a list's entries, those the library has, and those TMDB
// couldn't find.
type listCounts struct {
	entries, inLibrary, notFound int
}

// rankRef is a list entry the library has: its movie or show. at is
// where a watchlist's entry goes in its order (savedOrder).
type rankRef struct {
	rank      int64
	show      bool
	id        int64
	libraryID int64
	at        string
}

// savedOrArrived is a watchlist entry's place in its order: when it was
// saved, or when the title reached the library if that was later. Both
// are database timestamps, which sort as text.
func savedOrArrived(saved, arrived string) string {
	return max(saved, arrived)
}

// savedOrder puts a watchlist's matches, in rank order, in the
// watchlist's order: newest first by savedOrArrived, so a title that
// arrives after it was saved goes to the front, the New badge on its
// card. A title in two libraries counts from its first arrival, so its
// copies keep one place, side by side; among equal times the newer saved
// (the lower rank) comes first.
func savedOrder(refs []rankRef) []rankRef {
	first := map[int64]string{}
	for _, r := range refs {
		if at, ok := first[r.rank]; !ok || r.at < at {
			first[r.rank] = r.at
		}
	}
	for i := range refs {
		refs[i].at = first[refs[i].rank]
	}
	slices.SortStableFunc(refs, func(a, b rankRef) int {
		if c := strings.Compare(b.at, a.at); c != 0 {
			return c
		}
		return int(a.rank - b.rank)
	})
	return refs
}

// rankedItem is a list entry the library has, as its card.
type rankedItem struct {
	rank int64
	item BrowseItem
}

// listData is what some lists hold for a screen, read once for its layout
// and its rows: each list's counts, which of its entries the library has,
// and library lists' items. matches, types and prefer are what ranks were
// picked from, for Home to pick a watchlist's again without what Continue
// watching shows.
//
// All of it is for the request's viewer: a title they can see in no
// library is not counted or drawn, and its entry is in hidden, so a list's
// page leaves it out rather than showing it as missing. The matches are
// shared by everyone, so the viewer's are picked here, after they are read.
type listData struct {
	counts  map[int64]listCounts
	ranks   map[int64][]rankRef
	library map[int64][]BrowseItem
	marks   *watchMarks
	matches map[int64]listMatches
	types   []string
	prefer  int64
	viewer  *access.Viewer
	// hidden are each list's entries, by rank, that the library has and
	// the viewer can see in none of its libraries; nil without limits.
	hidden map[int64]map[int64]bool
}

// kind is a list entry's match as the viewer's limits name it.
func (r rankRef) kind() string {
	if r.show {
		return access.KindShow
	}
	return access.KindMovie
}

// ofTypes reports whether a match is of the screen's media types.
func (d listData) ofTypes(r rankRef) bool {
	return r.show && slices.Contains(d.types, "tv") || !r.show && slices.Contains(d.types, "movie")
}

// hiddenRanks are the entries of refs of the screen's types that the
// library has and the viewer can see no copy of.
func (d listData) hiddenRanks(refs []rankRef) map[int64]bool {
	seen := map[int64]bool{}
	for _, r := range refs {
		if d.ofTypes(r) {
			seen[r.rank] = seen[r.rank] || d.viewer.Title(r.kind(), r.id)
		}
	}
	out := map[int64]bool{}
	for rank, visible := range seen {
		if !visible {
			out[rank] = true
		}
	}
	return out
}

// loadListData reads lists' entries of types. A title in two libraries
// counts once, from the library prefer when it has it, else the first.
// marks marks library lists' items (and filters them, for unwatched);
// when nil and a library list needs them, they are read here.
func loadListData(ctx context.Context, deps Deps, ls []db.MediaList, types []string, prefer int64, marks *watchMarks) (listData, error) {
	d := listData{counts: map[int64]listCounts{}, ranks: map[int64][]rankRef{}, library: map[int64][]BrowseItem{}, marks: marks,
		types: types, prefer: prefer, viewer: access.From(ctx)}
	if d.viewer.Limited() {
		d.hidden = map[int64]map[int64]bool{}
	}
	var ids []int64
	for _, l := range ls {
		if l.SourceKind != lists.KindLibrary {
			ids = append(ids, l.ID)
			continue
		}
		if d.marks == nil {
			var err error
			if d.marks, err = loadWatchMarks(ctx, deps); err != nil {
				return d, err
			}
		}
		items, err := libraryListItems(ctx, deps, l, d.marks)
		if err != nil {
			return d, err
		}
		d.library[l.ID] = items
		d.counts[l.ID] = listCounts{entries: len(items), inLibrary: len(items)}
	}
	if len(ids) == 0 {
		return d, nil
	}
	var fetched []db.MediaList
	for _, l := range ls {
		if l.SourceKind != lists.KindLibrary {
			fetched = append(fetched, l)
		}
	}
	var err error
	if d.matches, err = matchesOf(ctx, deps, fetched); err != nil {
		return d, err
	}
	for _, id := range ids {
		m := d.matches[id]
		var n listCounts
		for _, t := range types {
			n.entries += m.totals[t].entries
			n.notFound += m.totals[t].notFound
		}
		refs := d.pick(m.refs, nil)
		n.inLibrary = len(refs)
		// What the viewer can't see isn't on the list for them, and someone
		// who gets nothing from outside the library has only what is in it.
		if d.viewer.Limited() {
			d.hidden[id] = d.hiddenRanks(m.refs)
			n.entries -= len(d.hidden[id])
			if noOutsideTitles(d.viewer) {
				n.entries, n.notFound = n.inLibrary, 0
			}
		}
		d.counts[id], d.ranks[id] = n, refs
	}
	return d, nil
}

// pick is what a screen draws of a list's matches: those of its types that
// the viewer can see, one per entry (the screen's own library's copy, else
// the first), leaving out entries any copy of which skip names.
func (d listData) pick(refs []rankRef, skip func(rankRef) bool) []rankRef {
	skipped := map[int64]bool{}
	if skip != nil {
		for _, r := range refs {
			if skip(r) {
				skipped[r.rank] = true
			}
		}
	}
	var out []rankRef
	for _, r := range refs {
		if skipped[r.rank] || !d.ofTypes(r) || !d.viewer.Title(r.kind(), r.id) {
			continue
		}
		if k := len(out) - 1; k >= 0 && out[k].rank == r.rank {
			if r.libraryID == d.prefer && out[k].libraryID != d.prefer {
				out[k] = r
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// without is d with ls's watchlists picked again, leaving out the movies
// and shows Home's Continue watching shows, so a title isn't on Home
// twice. The rows are cut to their 20 after, so they stay full; the
// counts under them are the watchlists' own.
func (d listData) without(ls []*db.MediaList, continuing []ContinueItem) listData {
	movies, shows := map[int64]bool{}, map[int64]bool{}
	for _, c := range continuing {
		switch {
		case c.MovieID != nil:
			movies[*c.MovieID] = true
		case c.ShowID != nil:
			shows[*c.ShowID] = true
		}
	}
	if len(movies)+len(shows) == 0 {
		return d
	}
	skip := func(r rankRef) bool { return r.show && shows[r.id] || !r.show && movies[r.id] }
	ranks := maps.Clone(d.ranks)
	for _, l := range ls {
		if lists.IsWatchlist(*l) {
			ranks[l.ID] = d.pick(d.matches[l.ID].refs, skip)
		}
	}
	d.ranks = ranks
	return d
}

// cards are the first limit (0: every) entries the library has of each
// list, as cards in rank order, marked for the person. Only those cards
// are read.
func (d listData) cards(ctx context.Context, deps Deps, listIDs []int64, limit int) (map[int64][]rankedItem, error) {
	var movies, shows []int64
	for _, id := range listIDs {
		refs := d.ranks[id]
		if limit > 0 {
			refs = refs[:min(len(refs), limit)]
		}
		for _, r := range refs {
			if r.show {
				shows = append(shows, r.id)
			} else {
				movies = append(movies, r.id)
			}
		}
	}
	movieCards, err := movieCardsByID(ctx, deps, movies)
	if err != nil {
		return nil, err
	}
	showCards, err := showCardsByID(ctx, deps, shows)
	if err != nil {
		return nil, err
	}
	out := map[int64][]rankedItem{}
	for _, id := range listIDs {
		refs := d.ranks[id]
		if limit > 0 {
			refs = refs[:min(len(refs), limit)]
		}
		items := make([]BrowseItem, 0, len(refs))
		ranks := make([]int64, 0, len(refs))
		for _, r := range refs {
			card, ok := movieCards[r.id]
			if r.show {
				card, ok = showCards[r.id]
			}
			if ok {
				items = append(items, card)
				ranks = append(ranks, r.rank)
			}
		}
		d.marks.apply(items)
		ranked := make([]rankedItem, len(items))
		for i := range items {
			ranked[i] = rankedItem{rank: ranks[i], item: items[i]}
		}
		out[id] = ranked
	}
	return out, nil
}

// movieCardsByID are some movies' cards, unmarked, from the cache when it
// has them. Movies with no file present have none.
func movieCardsByID(ctx context.Context, deps Deps, ids []int64) (map[int64]BrowseItem, error) {
	gen, live := generation(deps)
	out := map[int64]BrowseItem{}
	var need []int64
	for _, id := range ids {
		if it, ok := deps.listsState.movieCards.get(gen, id); live && ok {
			out[id] = it
		} else {
			need = append(need, id)
		}
	}
	if len(need) == 0 {
		return out, nil
	}
	rows, err := deps.Queries.ListMovieCardsByIDs(ctx, slices.Compact(slices.Sorted(slices.Values(need))))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		it := movieItem(db.ListMovieItemsRow(r))
		out[r.ID] = it
		if live {
			deps.listsState.movieCards.put(gen, r.ID, it)
		}
	}
	return out, nil
}

// showCardsByID are some shows' cards, unmarked, from the cache when it has
// them. Shows with no episode file present have none.
func showCardsByID(ctx context.Context, deps Deps, ids []int64) (map[int64]BrowseItem, error) {
	gen, live := generation(deps)
	out := map[int64]BrowseItem{}
	var need []int64
	for _, id := range ids {
		if it, ok := deps.listsState.showCards.get(gen, id); live && ok {
			out[id] = it
		} else {
			need = append(need, id)
		}
	}
	if len(need) == 0 {
		return out, nil
	}
	rows, err := deps.Queries.ListShowCardsByIDs(ctx, slices.Compact(slices.Sorted(slices.Values(need))))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		it := showItem(db.ListShowItemsRow(r))
		out[r.ID] = it
		if live {
			deps.listsState.showCards.put(gen, r.ID, it)
		}
	}
	return out, nil
}

// listCountsOf counts lists' entries of both kinds, for their pages.
func listCountsOf(ctx context.Context, deps Deps, ls []db.MediaList) (map[int64]listCounts, error) {
	d, err := loadListData(ctx, deps, ls, []string{"movie", "tv"}, 0, nil)
	return d.counts, err
}

// rowItems is how many items a row draws.
const rowItems = 20

// listScreenRows fills the rows of lists for a screen: the first 20 of
// each list's entries the library has, in the list's order, marked for
// the person, with how many it has and where the list is from.
func listScreenRows(ctx context.Context, deps Deps, d listData, ls []*db.MediaList) (map[int64]ScreenRow, error) {
	out := map[int64]ScreenRow{}
	var ids []int64
	for _, l := range ls {
		if l.SourceKind != lists.KindLibrary {
			ids = append(ids, l.ID)
		}
	}
	cards, err := d.cards(ctx, deps, ids, rowItems)
	if err != nil {
		return nil, err
	}
	for _, l := range ls {
		row := listRow(deps, l)
		n := d.counts[l.ID]
		if l.SourceKind == lists.KindLibrary {
			items := d.library[l.ID]
			if len(items) == 0 {
				continue
			}
			row.Items = items[:min(len(items), rowItems)]
			row.Subtitle = fmt.Sprintf("%s · From %s", plural(len(items), "title"), row.Source.Name)
			out[l.ID] = row
			continue
		}
		ranked := cards[l.ID]
		if len(ranked) == 0 {
			continue
		}
		row.Items = make([]BrowseItem, len(ranked))
		ranks := make([]int64, len(ranked))
		for i, r := range ranked {
			row.Items[i], ranks[i] = r.item, r.rank
		}
		row.Subtitle = listRowLine(row, n)
		if lists.IsTonight(*l) {
			if err := dressTonightRow(ctx, deps, l, &row, ranks); err != nil {
				return nil, err
			}
		}
		out[l.ID] = row
	}
	return out, nil
}

// listRow is a list's row without its items. A watchlist's has no
// source: it is the person's own.
func listRow(deps Deps, l *db.MediaList) ScreenRow {
	row := ScreenRow{
		ID: listRowID(l.ID), Style: RowStylePoster, Title: l.Name, ListID: l.ID,
		SeeAll: &ScreenRowLink{Kind: "list", ListID: l.ID},
	}
	if lists.IsWatchlist(*l) {
		return row
	}
	if lists.IsTonight(*l) {
		// Its picks are its own: no page beyond the row.
		row.SeeAll, row.Style = nil, RowStyleWide
		row.Source = &ScreenRowSource{Kind: lists.KindTonight, Name: "AI"}
		return row
	}
	p := lists.DecodeParams(l.Params)
	name := l.SourceKind
	if deps.Lists != nil {
		name = deps.Lists.Name(l.SourceKind, p)
	}
	row.Source = &ScreenRowSource{Kind: l.SourceKind, Name: name, URL: l.SourceUrl}
	return row
}

// listRowLine is the line under a fetched list's row: how many of its
// titles of the screen's types the library has, and where it is from. A
// watchlist's says only how many, and nothing when the library has all.
func listRowLine(row ScreenRow, n listCounts) string {
	if row.Source != nil {
		return fmt.Sprintf("%d of %d · From %s", n.inLibrary, n.entries, row.Source.Name)
	}
	if n.inLibrary >= n.entries {
		return ""
	}
	return fmt.Sprintf("%d of %d in your library", n.inLibrary, n.entries)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// libraryItemsByTMDB are the library's cards for some TMDB IDs of each
// media type, one per title (from the first library that has a copy the
// person can see), marked for them, and the titles the library has that
// they can see no copy of.
func libraryItemsByTMDB(ctx context.Context, deps Deps, entries []lists.Entry, marks *watchMarks) (map[string]BrowseItem, map[string]bool, error) {
	var movies, shows []int64
	for _, e := range entries {
		switch {
		case !e.Found():
		case e.MediaType == "movie":
			movies = append(movies, e.TMDBID)
		case e.MediaType == "tv":
			shows = append(shows, e.TMDBID)
		}
	}
	out, hidden := map[string]BrowseItem{}, map[string]bool{}
	v := access.From(ctx)
	keep := func(kind string, tmdbID int64, it BrowseItem) {
		k := fmt.Sprintf("%s/%d", kind, tmdbID)
		if !v.Title(it.Kind, it.ID) {
			hidden[k] = true
			return
		}
		if _, ok := out[k]; !ok {
			out[k] = it
		}
	}
	if len(movies) > 0 {
		rows, err := deps.Queries.ListMovieItemsByTMDB(ctx, movies)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			keep("movie", r.TmdbID, movieItem(db.ListMovieItemsRow{ID: r.ID, LibraryID: r.LibraryID, TmdbID: r.TmdbID, Title: r.Title, Year: r.Year, ReleaseDate: r.ReleaseDate,
				Overview: r.Overview, RuntimeMin: r.RuntimeMin, Genres: r.Genres, Rating: r.Rating, PosterPath: r.PosterPath, BackdropPath: r.BackdropPath,
				ContentRating: r.ContentRating, FileCount: r.FileCount, AddedAt: r.AddedAt, MaxHeight: r.MaxHeight, HasHdr: r.HasHdr, TotalSize: r.TotalSize,
				LeadSource: r.LeadSource, LeadValue: r.LeadValue}))
		}
	}
	if len(shows) > 0 {
		rows, err := deps.Queries.ListShowItemsByTMDB(ctx, shows)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			keep("tv", r.TmdbID, showItem(db.ListShowItemsRow{ID: r.ID, LibraryID: r.LibraryID, TmdbID: r.TmdbID, Title: r.Title, Year: r.Year, Overview: r.Overview,
				Status: r.Status, Genres: r.Genres, Rating: r.Rating, PosterPath: r.PosterPath, BackdropPath: r.BackdropPath, LastAirDate: r.LastAirDate,
				NextAirDate: r.NextAirDate, ContentRating: r.ContentRating, EpisodeCount: r.EpisodeCount, AddedAt: r.AddedAt, MaxHeight: r.MaxHeight,
				HasHdr: r.HasHdr, TotalSize: r.TotalSize, SeasonCount: r.SeasonCount, LeadSource: r.LeadSource, LeadValue: r.LeadValue}))
		}
	}
	for k, it := range out {
		one := []BrowseItem{it}
		marks.apply(one)
		out[k] = one[0]
		delete(hidden, k)
	}
	return out, hidden, nil
}

func entryKey(e lists.Entry) string { return fmt.Sprintf("%s/%d", e.MediaType, e.TMDBID) }

// apiEntry is a list entry as the API shows it.
func apiEntry(e lists.Entry) MediaListEntry {
	v := MediaListEntry{Rank: e.Rank, MediaType: e.MediaType, TMDBID: e.TMDBID, IMDbID: e.IMDbID, Title: e.Title, Year: e.Year, PosterPath: e.PosterPath, Found: e.Found()}
	if e.AddedAt != "" {
		v.AddedAt = new(db.ParseTime(e.AddedAt))
	}
	return v
}

// requestStates fills in what Request would do for the entries the
// library doesn't have, the way searchRequestable says it, when the person
// may request that kind: requested or downloading when a request is open,
// else requestable. It reads the open requests once for all of them. With
// Seerr, whose state comes from Seerr one title at a time, missing titles
// are requestable here and the request dialog's lookup says more.
func requestStates(ctx context.Context, deps Deps, u auth.User, entries []MediaListEntry) {
	s := deps.Integrations
	if s == nil {
		return
	}
	p := person(ctx, u)
	var movies, shows bool
	seerr := s.Seerr()
	if seerr {
		a := s.SeerrAccess(ctx, p)
		movies, shows = a.Movies, a.Shows
	} else {
		movies, shows = s.Requests()
	}
	if !movies && !shows {
		return
	}
	open := map[string]string{}
	if !seerr {
		rows, err := deps.Queries.ListOpenRequests(ctx)
		if err != nil {
			deps.Log.WarnContext(ctx, "could not read open requests for a list", "err", err)
		}
		for _, r := range rows {
			k := fmt.Sprintf("%s/%d", r.MediaType, r.TmdbID)
			if r.Status == "approved" {
				open[k] = "downloading"
			} else if open[k] == "" {
				open[k] = "requested"
			}
		}
	}
	for i := range entries {
		e := &entries[i]
		switch {
		case !e.Found, (e.MediaType == "movie" && !movies) || (e.MediaType == "tv" && !shows):
		case e.Item != nil:
			e.RequestState = "available"
		default:
			e.RequestState = "requestable"
			if st, ok := open[fmt.Sprintf("%s/%d", e.MediaType, e.TMDBID)]; ok {
				e.RequestState = st
			}
		}
	}
}
