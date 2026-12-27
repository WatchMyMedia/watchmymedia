package activity

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/sorting"
)

// The library's titles with what was watched of each and what its files
// take, for an admin deciding what the disks should hold. Listing only:
// nothing here changes or deletes anything.

// The titles a list of them can keep to.
const (
	// TitlesWatched are the ones watched in the period.
	TitlesWatched = "watched"
	// TitlesNever are the ones nobody is known to have watched, ever.
	TitlesNever = "never"
	// TitlesYear are the ones watched once, but not in the last year.
	TitlesYear = "year"
	// TitlesLeft are the ones begun several times in the period that nobody
	// ever finished.
	TitlesLeft = "left"
	// TitlesConverted are the ones converted every time.
	TitlesConverted = "converted"
)

// TitlesQuery picks the titles to list, and their order.
type TitlesQuery struct {
	Days      int // 0 is all time
	LibraryID int64
	// Kind is movie, show, or "" for both.
	Kind string
	// Filter is one of the constants above; "" is TitlesWatched.
	Filter string
	Q      string
	// Sort is title, viewings, people, time, last, finished, played or
	// size; "" is viewings. Order is asc, desc, or "" for the sort's own.
	Sort, Order string
	// Name is what a title sorts as when titles go by name; nil is the
	// title in lower case.
	Name   func(kind string, id int64, title string) string
	Cursor string
	Limit  int
}

// LibraryTitle is a movie or a show, and the files the library has of it.
type LibraryTitle struct {
	Kind       string `json:"kind" enum:"movie,show"`
	ID         int64  `json:"id" doc:"The movie's or the show's id."`
	Title      string `json:"title"`
	Year       int64  `json:"year,omitempty" required:"false"`
	PosterPath string `json:"posterPath,omitempty" required:"false"`
	LibraryID  int64  `json:"libraryId,omitempty" required:"false" doc:"The library it is in. A title in two libraries is two lines, each with its own files and viewings; one in two folders of a library is one."`
	Library    string `json:"library,omitempty" required:"false" doc:"That library's name."`
	Episodes   int64  `json:"episodes,omitempty" required:"false" doc:"A show's episodes: those the library has a file of and, on the show's own page, any other someone has watched. Specials are not counted."`
	FileCount  int64  `json:"fileCount" doc:"How many video files it has, all of a show's together. Trailers and files that are missing are not counted, and a file that holds two episodes is one."`
	Bytes      int64  `json:"bytes" doc:"What those files take on disk."`
}

// TitlePlays is how a title's viewings went. A show's are all its episodes'.
type TitlePlays struct {
	Viewings int64 `json:"viewings" doc:"Viewings in the history, each counted once however many sittings it took. One still going on is not counted."`
	People   int64 `json:"people" doc:"On a list: the different people whose viewings those are. On a title's own page: everyone in watchers, who may have watched it before the history starts."`
	PlayedMs int64 `json:"playedMs" doc:"Time watched, over every sitting."`
	Finished int64 `json:"finished" doc:"Of viewings, those watched to the end."`
	// The three below add up to viewings.
	Original         int64      `json:"original" doc:"Of viewings, those sent as the file is: played directly, or only repackaged."`
	SoundConverted   int64      `json:"soundConverted" doc:"Of viewings, those with only the sound converted."`
	PictureConverted int64      `json:"pictureConverted" doc:"Of viewings, those with the picture converted."`
	LastAt           *time.Time `json:"lastAt,omitempty" required:"false" doc:"When it was last watched, whatever the period: when its newest viewing started, in the history or brought from Plex, or without one when a play last left someone's place or finish. Absent when that isn't known."`
	EverWatched      bool       `json:"everWatched" doc:"Someone is known to have watched at least some of it, ever: a viewing, a place in it or a watched mark, theirs or brought from Plex. True without lastAt when all that says so is a mark, someone whose history isn't recorded, or a play of one of its files from before the file was matched to it."`
}

// TitleLine is one title of the list.
type TitleLine struct {
	LibraryTitle
	TitlePlays
	Reason *ConversionReason `json:"reason,omitempty" required:"false" doc:"Set on a title converted every time in the period, three viewings or more: the reason most of them had, and what that mostly came from."`
}

// TitleFigures count the titles of the period and the library, whatever
// else the list is kept to: each is the total of the list with that filter.
type TitleFigures struct {
	Titles             int64 `json:"titles" doc:"The movies and shows the library has a file of."`
	Watched            int64 `json:"watched" doc:"Of titles, those watched in the period."`
	Never              int64 `json:"never" doc:"Of titles, those nobody is known to have watched, ever, whatever the period."`
	NeverBytes         int64 `json:"neverBytes" doc:"What their files take on disk."`
	NotInYear          int64 `json:"notInYear" doc:"Of titles, those someone has watched but nobody in the last 365 days, whatever the period. None of them is one of never."`
	NotInYearBytes     int64 `json:"notInYearBytes" doc:"What their files take on disk."`
	ConvertedEveryTime int64 `json:"convertedEveryTime" doc:"Of titles, those with three viewings or more in the period, none of them played as the file is."`
}

// TitleKept says how far back what a title's figures are made of goes.
type TitleKept struct {
	KeptFrom  string `json:"keptFrom,omitempty" required:"false" doc:"Set when plays are kept for less long than the period asks for: the first day, YYYY-MM-DD, the viewings here cover."`
	KnownFrom string `json:"knownFrom,omitempty" required:"false" doc:"The first day, YYYY-MM-DD, the server knows of every viewing from. Of what was watched before it, it knows what people's places and watched marks say, and what was brought from Plex: a title nobody has either for counts as never watched. Absent when nothing has been watched yet."`
}

// TitleList is a page of the library's titles.
type TitleList struct {
	Items      []TitleLine   `json:"items" nullable:"false"`
	NextCursor string        `json:"nextCursor,omitempty" required:"false" doc:"Pass it as cursor for the next page; absent on the last."`
	Total      int64         `json:"total" doc:"How many titles the list has, over every page."`
	Figures    *TitleFigures `json:"figures,omitempty" required:"false" doc:"The first page only."`
	TitleKept
}

// severalViewings is how many viewings say something of a title that was
// never finished, or always converted: once or twice is chance.
const severalViewings = 3

// yearDays is the year of TitlesYear: today and the days before it, so many
// in all.
const yearDays = 365

// titleID is a movie or a show.
type titleID struct {
	show bool
	id   int64
}

func (l *LibraryTitle) key() titleID { return titleID{show: l.Kind == "show", id: l.ID} }

// known is what the server knows of a title having been watched, or of one
// person having watched it: the newest time each thing that can say so has,
// or "".
//
// The history of a title alone can't answer. It is trimmed
// (Config.RetentionDays), an admin can delete from it, it starts when the
// server did, and it has neither what was watched from a download away from
// home nor what someone whose history isn't recorded watched. Each person's
// watch state has all of that for as long as their account and the title are
// there, though only the last time, and Plex's own history may have been
// brought over. And a file played before it was matched to the title has its
// plays under the file, with no watch state at all. So the rules are:
//
//   - A title was never watched when none of these says anything.
//   - It was last watched when its newest viewing started, in the history or
//     Plex's. Without one it was when a play last left someone's place or
//     finish, and not when a mark was made, which says that something was
//     watched and not when.
//   - It has not been watched in a year when it was watched, and every one of
//     these is older than that, marks too.
//
// A mark's time is that of its last change: marking a season watched again
// moves the ones a play had made. That is why a viewing's time comes first.
// The last rule errs one way on purpose, as people clear out what it lists:
// a mark made this year may be of something watched on Plex this year, so
// the title waits until the mark is a year old too.
type known struct {
	// viewed is when the newest viewing started, in the history or Plex's.
	viewed string
	// placed is when a play last left someone's place in it, or finished it.
	placed string
	// unnamed is placed for someone whose history isn't recorded. It counts,
	// and isn't told.
	unnamed string
	// marked is when a watched mark was made that no play here made: by hand,
	// or brought from Plex. A play's own becomes one when its file goes.
	marked string
	// filed says that a file it has now was played, whatever the file was
	// matched to then, and lately that this was in the last year. They count,
	// and aren't told: the history may have that play under another name.
	filed, lately bool
	// finished says somebody watched it to the end, or marked it as watched.
	finished bool
}

// unwatched is what is known of a title nothing says was watched.
var unwatched known

// watchedState is the condition that a watch state (w) says something was
// watched: a mark, or a place as far in as the shortest play the history
// keeps, which is bound to it.
const watchedState = "(w.completed = 1 OR w.position_ms >= MAX(?, 1))"

// state adds a watch state: whether a play here left it, whether the
// person's history is recorded, and when it last changed.
func (k *known) state(played, recorded, finished bool, at string) {
	k.finished = k.finished || finished
	switch {
	case !played:
		k.marked = max(k.marked, at)
	case !recorded:
		k.unnamed = max(k.unnamed, at)
	default:
		k.placed = max(k.placed, at)
	}
}

// ever says whether anyone has watched it.
func (k *known) ever() bool { return k.filed || k.newest() != "" }

// newest is the newest time anything that has one says it was watched.
func (k *known) newest() string { return max(k.viewed, k.placed, k.unnamed, k.marked) }

// last is when it was last watched, or "" when that isn't known.
func (k *known) last() string { return cmp.Or(k.viewed, k.placed) }

// lastAt is that for a reply.
func (k *known) lastAt() *time.Time {
	if last := k.last(); last != "" {
		return new(db.ParseTime(last))
	}
	return nil
}

// notSince says whether it was watched, and all that says so is older than
// the start of the last year.
func (k *known) notSince(year string) bool { return k.ever() && !k.lately && k.newest() < year }

// knownFrom is the first day whose viewings are all in the history, or ""
// while it has none: from when the server began to keep it, or as far back as
// plays are kept.
func (t *Tracker) knownFrom(ctx context.Context) (string, error) {
	first, err := t.began(ctx)
	if kept := t.Config().RetentionDays; kept > 0 && first != "" {
		first = max(first, t.trimCutoff(kept))
	}
	return first, err
}

// watcher is a person, or for an account that is gone the name their plays
// kept, which is all that tells two of those apart.
type watcher struct {
	id   int64
	name string
}

func watcherOf(id sql.NullInt64, name string) watcher {
	if id.Valid {
		return watcher{id: id.Int64}
	}
	return watcher{name: name}
}

// titleHistory is which title each item of the history is of, when each
// title's newest viewing started, and the files that have been played, with
// whether they were in the last year. Shared once cached: to be read only.
type titleHistory struct {
	of    map[int64]titleID
	last  map[titleID]string
	files map[int64]bool
}

// filePlay is the newest play of a media file (f) that has ended. Its id is
// all there is to have without opening the play's row, of which every file
// would need one; and as plays are added when they start, of two the later
// has the higher.
const filePlay = `(SELECT p.id FROM plays p INDEXED BY plays_media_file_idx
	WHERE p.media_file_id = f.id AND p.id NOT IN (SELECT r.id FROM plays r INDEXED BY plays_open_idx WHERE r.stopped_at IS NULL)
	ORDER BY p.id DESC LIMIT 1)`

// titleHistory reads the newest viewing of every item of the history, and
// the newest play of every file, a look at an index for each: what it costs
// goes by what has been watched and the files, not the years of plays.
func (t *Tracker) titleHistory(ctx context.Context) (titleHistory, error) {
	return cached(t, "titles", func() (titleHistory, error) {
		out := titleHistory{of: map[int64]titleID{}, last: map[titleID]string{}, files: map[int64]bool{}}
		type item struct {
			id          int64
			movie, show sql.NullInt64
			last        sql.NullString
		}
		items, err := readAll(ctx, t.db, func(rows *sql.Rows, i *item) error { return rows.Scan(&i.id, &i.movie, &i.show, &i.last) }, `
			SELECT h.id, h.movie_id, h.show_id,
				(SELECT MAX(p.started_at) FROM plays p INDEXED BY plays_latest_item_idx WHERE p.history_item_id = h.id AND p.group_latest = 1)
			FROM history_items h WHERE h.movie_id IS NOT NULL OR h.show_id IS NOT NULL`)
		if err != nil {
			return out, err
		}
		for _, i := range items {
			key := titleID{show: i.show.Valid, id: cmp.Or(i.show.Int64, i.movie.Int64)}
			out.of[i.id] = key
			if i.last.Valid {
				out.last[key] = max(out.last[key], i.last.String)
			}
		}
		type file struct {
			id     int64
			lately sql.NullBool
		}
		files, err := readAll(ctx, t.db, func(rows *sql.Rows, f *file) error { return rows.Scan(&f.id, &f.lately) }, `
			WITH year AS MATERIALIZED (SELECT COALESCE((SELECT y.id FROM plays y INDEXED BY plays_started_idx
				WHERE y.started_at >= ? ORDER BY y.started_at, y.id LIMIT 1), 9223372036854775807) AS first)
			SELECT f.id, `+filePlay+` >= year.first FROM year CROSS JOIN media_files f INDEXED BY media_files_trickplay_idx`, t.since(yearDays))
		for _, f := range files {
			if f.lately.Valid {
				out.files[f.id] = f.lately.Bool
			}
		}
		return out, err
	})
}

// viewing counts a viewing by how it was sent and whether it was finished.
func (p *TitlePlays) viewing(mode string, finished bool) {
	p.Viewings++
	switch sent(mode) {
	case "original":
		p.Original++
	case "audio":
		p.SoundConverted++
	default:
		p.PictureConverted++
	}
	if finished {
		p.Finished++
	}
}

// titleCounts are each title's viewings of a period, with the history they
// were counted by. Shared once cached: to be read only.
type titleCounts struct {
	titleHistory
	plays map[titleID]TitlePlays
}

// titlePlays counts each title's viewings of a period, as the cards count
// theirs, in one pass over the index those are read from. A play's row is
// opened only when the account it was on is gone, for the name.
//
// It reads which title each item is of itself, and hands that on: counted by
// a history read before the last play ended, a title first watched then
// would have no viewings for as long as the count is kept.
func (t *Tracker) titlePlays(ctx context.Context, days int) (titleCounts, error) {
	return cached(t, fmt.Sprintf("titles:%d", days), func() (titleCounts, error) {
		var out titleCounts
		var err error
		if out.titleHistory, err = t.titleHistory(ctx); err != nil {
			return out, err
		}
		where, args := scope(StatsQuery{}, t.since(days), "")
		//nolint:gosec // G202: the clauses joined in are fixed text; every value is a bound argument.
		rows, err := t.db.QueryContext(ctx, `
			SELECT p.user_id, CASE WHEN p.user_id IS NULL THEN p.user_name ELSE '' END, p.history_item_id, p.mode, p.completed, p.played_ms, p.group_latest
			FROM plays p INDEXED BY plays_stats_idx WHERE `+where+` AND `+finished, args...)
		if err != nil {
			return out, err
		}
		defer func() { _ = rows.Close() }()
		type part struct {
			TitlePlays
			people map[watcher]struct{}
		}
		parts := map[titleID]*part{}
		for rows.Next() {
			var (
				user              sql.NullInt64
				name, mode        string
				item, played      int64
				completed, latest bool
			)
			if err := rows.Scan(&user, &name, &item, &mode, &completed, &played, &latest); err != nil {
				return out, err
			}
			key, ok := out.of[item]
			if !ok { // a file matched to nothing is no title, nor is one whose id is another's now
				continue
			}
			p := parts[key]
			if p == nil {
				p = &part{people: map[watcher]struct{}{}}
				parts[key] = p
			}
			p.PlayedMs += played
			p.people[watcherOf(user, name)] = struct{}{}
			if latest {
				p.viewing(mode, completed)
			}
		}
		out.plays = make(map[titleID]TitlePlays, len(parts))
		for key, p := range parts {
			p.People = int64(len(p.people))
			out.plays[key] = p.TitlePlays
		}
		return out, rows.Err()
	})
}

// library is the titles a library, or every one, has a file of. It is read
// from indexes that hold all but the titles' own names, and afresh each
// time: history's cache doesn't know when a scan or a deletion changes it.
type library struct {
	titles []LibraryTitle
	// played are the titles with a file that has been played, and whether one
	// was in the last year.
	played map[titleID]bool
	// showOf is the show of every episode, with a file or not.
	showOf map[int64]int64
}

func (t *Tracker) library(ctx context.Context, id int64, played map[int64]bool) (library, error) {
	lib := library{played: map[titleID]bool{}, showOf: map[int64]int64{}}
	type pair struct{ a, b int64 }
	scan := func(rows *sql.Rows, p *pair) error { return rows.Scan(&p.a, &p.b) }
	present, err := readAll(ctx, t.db, scan, `
		SELECT f.id, f.size FROM media_files f INDEXED BY media_files_trickplay_idx WHERE f.status = 'present' AND f.extra_kind IS NULL`)
	if err != nil {
		return lib, err
	}
	sizes := make(map[int64]int64, len(present))
	for _, f := range present {
		sizes[f.a] = f.b
	}
	all := map[titleID]*LibraryTitle{}
	add := func(l *LibraryTitle, file int64) {
		if size, ok := sizes[file]; ok && l != nil {
			l.FileCount++
			l.Bytes += size
			if lately, ok := played[file]; ok {
				lib.played[l.key()] = lib.played[l.key()] || lately
			}
		}
	}
	titles, err := readAll(ctx, t.db, func(rows *sql.Rows, l *LibraryTitle) error {
		return rows.Scan(&l.Kind, &l.ID, &l.LibraryID, &l.Library, &l.Title, &l.Year, &l.PosterPath)
	}, `
		SELECT 'movie', m.id, l.id, l.name, m.title, COALESCE(m.year, 0), COALESCE(m.poster_path, '')
		FROM movies m CROSS JOIN libraries l ON l.id = m.library_id WHERE ?1 IN (0, m.library_id)
		UNION ALL
		SELECT 'show', s.id, l.id, l.name, s.title, COALESCE(s.year, 0), COALESCE(s.poster_path, '')
		FROM shows s CROSS JOIN libraries l ON l.id = s.library_id WHERE ?1 IN (0, s.library_id)`, id)
	if err != nil {
		return lib, err
	}
	for i := range titles {
		all[titles[i].key()] = &titles[i]
	}
	movies, err := readAll(ctx, t.db, scan, `
		SELECT f.movie_id, f.id FROM media_files f INDEXED BY media_files_movie_idx WHERE f.movie_id IS NOT NULL`)
	if err != nil {
		return lib, err
	}
	for _, f := range movies {
		add(all[titleID{id: f.a}], f.b)
	}
	// An episode with no file, whose file is 0 here, is still one somebody
	// may have watched.
	type episode struct {
		show, id, file int64
		special        bool
	}
	episodes, err := readAll(ctx, t.db, func(rows *sql.Rows, e *episode) error { return rows.Scan(&e.show, &e.special, &e.id, &e.file) }, `
		SELECT se.show_id, se.number = 0, e.id, COALESCE(ef.media_file_id, 0)
		FROM seasons se CROSS JOIN episodes e ON e.season_id = se.id LEFT JOIN episode_files ef ON ef.episode_id = e.id
		ORDER BY se.show_id, se.number, e.number`)
	if err != nil {
		return lib, err
	}
	// A file that holds two episodes is one file, and an episode with two
	// files one episode.
	counted := map[int64]bool{}
	var last int64
	for _, e := range episodes {
		lib.showOf[e.id] = e.show
		show := all[titleID{show: true, id: e.show}]
		if _, here := sizes[e.file]; !here || show == nil {
			continue
		}
		if !e.special && e.id != last {
			show.Episodes++
			last = e.id
		}
		if !counted[e.file] {
			counted[e.file] = true
			add(show, e.file)
		}
	}
	for _, l := range titles {
		if l.FileCount > 0 {
			lib.titles = append(lib.titles, l)
		}
	}
	return lib, nil
}

// known reads what says each title has been watched, beside the history.
// People's watch states and Plex's history are each read whole, once.
func (t *Tracker) known(ctx context.Context, lib library, viewed map[titleID]string) (map[titleID]*known, error) {
	out := make(map[titleID]*known, len(viewed))
	title := func(key titleID) *known {
		if out[key] == nil {
			out[key] = &known{}
		}
		return out[key]
	}
	for key, at := range viewed {
		title(key).viewed = at
	}
	for key, lately := range lib.played {
		k := title(key)
		k.filed, k.lately = true, lately
	}
	of := func(episode bool, item int64) *known {
		if !episode {
			return title(titleID{id: item})
		}
		if show, ok := lib.showOf[item]; ok {
			return title(titleID{show: true, id: show})
		}
		return &known{}
	}
	states, err := t.db.QueryContext(ctx, `
		SELECT w.item_type = 'episode', w.item_id, w.media_file_id IS NOT NULL, w.completed,
			w.user_id NOT IN (SELECT id FROM users WHERE record_history = 0), w.updated_at
		FROM watch_state w WHERE `+watchedState, t.Config().MinPlay.Milliseconds())
	if err != nil {
		return nil, err
	}
	defer func() { _ = states.Close() }()
	for states.Next() {
		var episode, played, completed, recorded bool
		var item int64
		var at string
		if err := states.Scan(&episode, &item, &played, &completed, &recorded, &at); err != nil {
			return nil, err
		}
		of(episode, item).state(played, recorded, completed, at)
	}
	if err := states.Err(); err != nil {
		return nil, err
	}
	plex, err := t.db.QueryContext(ctx, `
		SELECT v.item_type = 'episode', v.item_id, v.viewed_at FROM plex_history_events v WHERE v.item_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = plex.Close() }()
	for plex.Next() {
		var episode bool
		var item int64
		var at string
		if err := plex.Scan(&episode, &item, &at); err != nil {
			return nil, err
		}
		of(episode, item).plex(at)
	}
	return out, plex.Err()
}

// plex adds a viewing brought from Plex, which keeps only finished ones.
func (k *known) plex(at string) { k.viewed, k.finished = max(k.viewed, at), true }

// titleList is every title a query lists, in its order, with the figures of
// its period and library.
type titleList struct {
	lines   []orderedTitle
	order   titleOrder
	figures TitleFigures
	kept    TitleKept
	since   string
}

func (t *Tracker) titleList(ctx context.Context, q TitlesQuery) (titleList, error) {
	out := titleList{order: orderOf(q), since: t.since(q.Days)}
	if t.db == nil {
		return out, nil
	}
	first, err := t.knownFrom(ctx)
	if err != nil {
		return out, err
	}
	out.kept = TitleKept{KeptFrom: t.keptFrom(q.Days), KnownFrom: first}
	counts, err := t.titlePlays(ctx, q.Days)
	if err != nil {
		return out, err
	}
	filter, words := cmp.Or(q.Filter, TitlesWatched), strings.Fields(db.Fold(q.Q))
	// Somebody may have finished a title before the period, and begun it
	// again since, which leaves their own place saying they have not.
	var ever titleCounts
	if filter == TitlesLeft {
		if ever, err = t.titlePlays(ctx, 0); err != nil {
			return out, err
		}
	}
	lib, err := t.library(ctx, q.LibraryID, counts.files)
	if err != nil {
		return out, err
	}
	known, err := t.known(ctx, lib, counts.last)
	if err != nil {
		return out, err
	}
	yearAgo := t.since(yearDays)
	for _, title := range lib.titles {
		key := title.key()
		k := cmp.Or(known[key], &unwatched)
		l := TitleLine{LibraryTitle: title, TitlePlays: counts.plays[key]}
		// A viewing that ended between the two reads is one all the same.
		l.LastAt, l.EverWatched = k.lastAt(), k.ever() || l.Viewings > 0
		is := titleIs{
			// It has a viewing in the period, or was last watched in it
			// where the history doesn't see.
			watched:   l.Viewings > 0 || l.EverWatched && (out.since == "" || k.last() >= out.since),
			never:     !l.EverWatched,
			year:      k.notSince(yearAgo),
			left:      l.Viewings >= severalViewings && ever.plays[key].Finished == 0 && !k.finished,
			converted: l.Viewings >= severalViewings && l.Original == 0,
		}
		out.figures.count(&l, is)
		if is.in(filter) && (q.Kind == "" || q.Kind == l.Kind) && hasWords(l.Title, words) {
			out.lines = append(out.lines, orderedTitle{TitleLine: l, place: out.order.of(&l), converted: is.converted})
		}
	}
	slices.SortFunc(out.lines, func(a, b orderedTitle) int { return out.order.compare(&a.place, &b.place) })
	return out, nil
}

// titleIs says which of the filters a title is in; left only when that is
// the list's.
type titleIs struct{ watched, never, year, left, converted bool }

func (is titleIs) in(filter string) bool {
	switch filter {
	case TitlesNever:
		return is.never
	case TitlesYear:
		return is.year
	case TitlesLeft:
		return is.left
	case TitlesConverted:
		return is.converted
	default:
		return is.watched
	}
}

// count adds a title to the figures it is in.
func (f *TitleFigures) count(l *TitleLine, is titleIs) {
	f.Titles++
	if is.watched {
		f.Watched++
	}
	if is.never {
		f.Never++
		f.NeverBytes += l.Bytes
	}
	if is.year {
		f.NotInYear++
		f.NotInYearBytes += l.Bytes
	}
	if is.converted {
		f.ConvertedEveryTime++
	}
}

// titleOrder is the order of a list of titles.
type titleOrder struct {
	by   string
	desc bool
	name func(kind string, id int64, title string) string
}

func orderOf(q TitlesQuery) titleOrder {
	o := titleOrder{by: cmp.Or(q.Sort, "viewings"), name: q.Name}
	o.desc = q.Order == "desc" || q.Order == "" && o.by != "title"
	if o.name == nil {
		o.name = func(_ string, _ int64, title string) string { return sorting.Key(title) }
	}
	return o
}

// titlePlace is where a title stands in an order. A cursor holds the last
// title's of its page, so the next one starts after it even when that title
// has moved or gone since.
type titlePlace struct {
	By   string
	Desc bool `json:",omitempty"`
	// None is set for a title with nothing to go by, which comes last
	// whichever way the order goes.
	None bool `json:",omitempty"`
	// Value is what it is sorted by and Of, for a share, how many viewings
	// that is out of: of two alike, the one with more says more.
	Value int64 `json:",omitempty"`
	Of    int64 `json:",omitempty"`
	// Name is what it sorts as by name, as much of it as an order needs.
	Name string
	Show bool  `json:",omitempty"`
	ID   int64 `json:"-"` // the cursor's own
}

// placeName is how much of a title an order by name goes by, in characters:
// a cursor is part of an address, which can't be any length.
const placeName = 200

type orderedTitle struct {
	TitleLine
	place titlePlace
	// converted is set for a title converted every time, whose line has
	// the reason.
	converted bool
}

func (o *titleOrder) of(l *TitleLine) titlePlace {
	p := titlePlace{By: o.by, Desc: o.desc, Name: o.name(l.Kind, l.ID, l.Title), Show: l.Kind == "show", ID: l.ID}
	if len(p.Name) > placeName {
		if name := []rune(p.Name); len(name) > placeName {
			p.Name = string(name[:placeName])
		}
	}
	share := func(n int64) {
		if p.None, p.Of = l.Viewings == 0, l.Viewings; !p.None {
			p.Value = n * 1_000_000 / l.Viewings
		}
	}
	switch o.by {
	case "viewings":
		p.Value = l.Viewings
	case "people":
		p.Value = l.People
	case "time":
		p.Value = l.PlayedMs
	case "size":
		p.Value = l.Bytes
	case "last":
		if p.None = l.LastAt == nil; !p.None {
			p.Value = l.LastAt.UnixMilli()
		}
	case "finished":
		share(l.Finished)
	case "played":
		share(l.SoundConverted + l.PictureConverted)
	}
	return p
}

func (o *titleOrder) compare(a, b *titlePlace) int {
	if a.None != b.None {
		if a.None {
			return 1
		}
		return -1
	}
	value, name := cmp.Compare(a.Value, b.Value), strings.Compare(a.Name, b.Name)
	if o.desc {
		value = -value
		if o.by == "title" {
			name = -name
		}
	}
	return cmp.Or(value, cmp.Compare(b.Of, a.Of), name, cmp.Compare(db.BoolInt(a.Show), db.BoolInt(b.Show)), cmp.Compare(a.ID, b.ID))
}

// after is where in the lines the page after a cursor starts.
func (l *titleList) after(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	c, ok := decodeCursor(s)
	var p titlePlace
	if !ok || json.Unmarshal([]byte(c.place), &p) != nil || p.By != l.order.by || p.Desc != l.order.desc {
		return 0, ErrBadCursor
	}
	p.ID = c.id
	at, there := slices.BinarySearchFunc(l.lines, &p, func(line orderedTitle, p *titlePlace) int { return l.order.compare(&line.place, p) })
	if there {
		at++
	}
	return at, nil
}

// Titles lists the library's titles with what was watched of each: a page of
// them, and with the first the figures of the period and the library.
func (t *Tracker) Titles(ctx context.Context, q TitlesQuery) (TitleList, error) {
	out := TitleList{Items: []TitleLine{}}
	all, err := t.titleList(ctx, q)
	if err != nil {
		return out, err
	}
	from, err := all.after(q.Cursor)
	if err != nil {
		return out, err
	}
	out.Total, out.TitleKept = int64(len(all.lines)), all.kept
	if q.Cursor == "" {
		out.Figures = &all.figures
	}
	page := all.lines[from:]
	if q.Limit > 0 && len(page) > q.Limit {
		page = page[:q.Limit]
		last := page[len(page)-1].place
		out.NextCursor = encodeCursor(cursor{place: jsonText(last), id: last.ID})
	}
	if err := t.titleReasons(ctx, page, all.since); err != nil {
		return out, err
	}
	for _, l := range page {
		out.Items = append(out.Items, l.TitleLine)
	}
	return out, nil
}

// titlesAtOnce is how many titles an export looks up the reasons of at once.
const titlesAtOnce = 500

// EachTitle calls fn for every title the query lists, in its order, up to
// its limit.
func (t *Tracker) EachTitle(ctx context.Context, q TitlesQuery, fn func(TitleLine) error) error {
	all, err := t.titleList(ctx, q)
	if err != nil {
		return err
	}
	lines := all.lines
	if q.Limit > 0 {
		lines = lines[:min(len(lines), q.Limit)]
	}
	for page := range slices.Chunk(lines, titlesAtOnce) {
		if err := t.titleReasons(ctx, page, all.since); err != nil {
			return err
		}
		for i := range page {
			if err := fn(page[i].TitleLine); err != nil {
				return err
			}
		}
	}
	return nil
}

// titleViewing is one viewing of a title, with what the history says of it.
type titleViewing struct {
	convertedPlay
	title          int64
	userName       string
	episode        int64 // the item's id: an episode's, or the movie's
	season, number sql.NullInt64
	name, show     string
	year           int64
	poster         string
	mode, started  string
	finished       bool
	playedMs       int64
	stopped        StoppedAt
	hadTrouble     bool
}

// titleViewings calls fn for every viewing of some movies, or some shows,
// that started from a time on. It goes from each title to its viewings by
// two indexes, so it reads theirs alone, however long the history.
func (t *Tracker) titleViewings(ctx context.Context, shows bool, ids []int64, since string, fn func(*titleViewing)) error {
	by := "INDEXED BY history_items_movie_idx ON h.movie_id"
	if shows {
		by = "INDEXED BY history_items_show_idx ON h.show_id"
	}
	rows, err := t.db.QueryContext(ctx, `
		SELECT j.value, h.item_id, h.season_number, h.episode_number, h.title, h.show_title, COALESCE(h.year, 0), h.poster_path,
			p.user_id, COALESCE(u.name, p.user_name), p.device_id, p.mode, p.reasons, p.quality, p.auto, p.started_at, p.completed, p.group_played_ms,
			p.end_position_ms, p.duration_ms, COALESCE(`+viewingTroubled+`, 0)
		FROM json_each(?) j
		CROSS JOIN history_items h `+by+` = j.value
		CROSS JOIN plays p INDEXED BY plays_latest_item_idx ON p.history_item_id = h.id AND p.group_latest = 1 AND p.started_at >= ?
		LEFT JOIN users u ON u.id = p.user_id`, jsonText(ids), since)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v titleViewing
		if err := rows.Scan(&v.title, &v.episode, &v.season, &v.number, &v.name, &v.show, &v.year, &v.poster,
			&v.user, &v.userName, &v.device, &v.mode, &v.reasons, &v.quality, &v.auto, &v.started, &v.finished, &v.playedMs,
			&v.stopped.PositionMs, &v.stopped.DurationMs, &v.hadTrouble); err != nil {
			return err
		}
		fn(&v)
	}
	return rows.Err()
}

// titleReasons finds the reason most viewings of each title converted every
// time had, and what that mostly came from. It reads those titles' viewings
// and no others.
func (t *Tracker) titleReasons(ctx context.Context, lines []orderedTitle, since string) error {
	why, ids := map[titleID]*reasonCount{}, map[bool][]int64{}
	for i := range lines {
		if key := lines[i].key(); lines[i].converted {
			why[key], ids[key.show] = &reasonCount{}, append(ids[key.show], key.id)
		}
	}
	for show, ids := range ids {
		if err := t.titleViewings(ctx, show, ids, since, func(v *titleViewing) {
			why[titleID{show: show, id: v.title}].add(&v.convertedPlay)
		}); err != nil {
			return err
		}
	}
	var reasons []*ConversionReason
	for i := range lines {
		if c := why[lines[i].key()]; c != nil {
			if done := c.done(); len(done.Reasons) > 0 {
				lines[i].Reason = &done.Reasons[0]
				reasons = append(reasons, lines[i].Reason)
			}
		}
	}
	return t.sources(ctx, reasons)
}

// hasWords says whether a title has every one of some folded words in it.
func hasWords(title string, words []string) bool {
	if len(words) == 0 {
		return true
	}
	title = db.Fold(title)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(title, w) })
}
