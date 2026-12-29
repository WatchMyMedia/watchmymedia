package api

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/lists"
	"watchmymedia/server/internal/watchstate"
)

// Acting on several titles at once (API level 52): marking them watched or
// unwatched, taking them off Continue watching, saving them to a
// watchlist, deleting them and choosing who can watch them, each in one
// call. Apps don't loop over the single routes, which stay as they are.

// maxSelection is the most titles one bulk call takes: what a selection
// holds at most in the apps. It is a guess at what a person picks at once,
// kept in one place to change.
const maxSelection = 500

// undoFor is how long a bulk change's Undo is good for. A mark's sends to
// Plex wait longer than this, so an Undo drops them before they go.
const undoFor = time.Minute

// Undo kinds: which route takes a token back.
const (
	undoWatch     = "watch"
	undoWatchlist = "watchlist"
)

// undoStore holds the Undo of each bulk change for a minute. It is in
// memory: after a restart Undo says it is too late, as it does after the
// minute.
type undoStore struct {
	mu      sync.Mutex
	entries map[string]undoEntry
}

type undoEntry struct {
	userID int64
	kind   string
	until  time.Time
	undo   func(ctx context.Context) (UndoResult, error)
}

func newUndoStore() *undoStore { return &undoStore{entries: map[string]undoEntry{}} }

// put keeps an Undo for the person and returns its token and when it ends.
func (s *undoStore) put(userID int64, kind string, undo func(ctx context.Context) (UndoResult, error)) (string, time.Time) {
	token := rand.Text()
	until := time.Now().Add(undoFor)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, e := range s.entries {
		if now.After(e.until) {
			delete(s.entries, k)
		}
	}
	s.entries[token] = undoEntry{userID: userID, kind: kind, until: until, undo: undo}
	return token, until
}

// take hands out the person's Undo once, while it is good.
func (s *undoStore) take(userID int64, kind, token string) (func(ctx context.Context) (UndoResult, error), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[token]
	if !ok || e.userID != userID || e.kind != kind {
		return nil, false
	}
	delete(s.entries, token)
	if time.Now().After(e.until) {
		return nil, false
	}
	return e.undo, true
}

// UndoInput takes a bulk change back.
type UndoInput struct {
	Body struct {
		Undo string `json:"undo" minLength:"1" maxLength:"64" doc:"The undo token the change answered with."`
	}
}

// UndoResult is what an Undo put back.
type UndoResult struct {
	Restored int `json:"restored" doc:"Movies, episodes or watchlist titles put back as they were."`
	Kept     int `json:"kept" doc:"Those changed again since the change (played, marked, saved or taken off elsewhere), or gone, which stay as they are now."`
}

type UndoOutput struct{ Body UndoResult }

// undoExpired is the refusal of an Undo that is too late: the minute
// passed, the server restarted, it was used, or it is another person's.
func undoExpired() error {
	return problem(http.StatusGone, undoExpiredType, "It is too late to undo that.")
}

// tooMany refuses a selection larger than the apps' most.
func tooMany() error {
	return problem(http.StatusUnprocessableEntity, selectionTooLargeType, fmt.Sprintf("Select up to %d titles at once.", maxSelection))
}

// BulkWatchInput is a bulk mark or Continue watching change.
type BulkWatchInput struct {
	Body struct {
		Action   string  `json:"action" enum:"watched,unwatched,hide,unhide" doc:"watched and unwatched as markWatched and markUnwatched; hide and unhide as hideFromContinueWatching and showInContinueWatching."`
		Movies   []int64 `json:"movies,omitempty" required:"false" nullable:"false" doc:"Movie IDs."`
		Episodes []int64 `json:"episodes,omitempty" required:"false" nullable:"false" doc:"Episode IDs."`
		Shows    []int64 `json:"shows,omitempty" required:"false" nullable:"false" doc:"Show IDs: a show is its episodes, as markShowWatched marks them. For hide and unhide a show is skipped: Continue watching holds movies and episodes."`
		Through  int64   `json:"through,omitempty" required:"false" doc:"Mark watched up to here: an episode ID, alone and with action watched. It marks that episode and, in the show's numbered seasons, every one before it that has aired or has a file here, earlier seasons included. Specials are left out, and a special marks only itself. 404 when the person can't see it."`
		Preview  bool    `json:"preview,omitempty" required:"false" doc:"Count what the change would act on and change nothing, for a question asked first (a TV's \"Mark 16 episodes watched?\"). No undo token."`
	}
}

// BulkWatchResult counts what a bulk change acted on and changed.
type BulkWatchResult struct {
	Movies    int        `json:"movies" doc:"Movies it acted on."`
	Shows     int        `json:"shows" doc:"Shows it acted on, through their episodes."`
	Episodes  int        `json:"episodes" doc:"Episodes it acted on, a show's and through's included."`
	Changed   int        `json:"changed" doc:"Of those, the ones that weren't as it leaves them: not watched before a mark, with something to clear before an unmark, on Continue watching before hide, off it before unhide. 0 with preview."`
	Skipped   int        `json:"skipped" doc:"IDs it left out, which the server doesn't say more about: not here, not one the person can see, a show for hide or unhide, or named twice."`
	Undo      string     `json:"undo,omitempty" required:"false" doc:"Send it to undoBulkWatch while undoUntil lasts to put back exactly what was there. Absent when nothing changed, and with preview."`
	UndoUntil *time.Time `json:"undoUntil,omitempty" required:"false" doc:"When undo ends: a minute after the change, or sooner at a restart."`
}

type BulkWatchOutput struct{ Body BulkWatchResult }

// WatchlistBulkInput saves several titles to a watchlist, or takes them
// off.
type WatchlistBulkInput struct {
	ID   int64 `path:"id" doc:"The watchlist's ID."`
	Body struct {
		Action string               `json:"action" enum:"add,remove"`
		Titles []WatchlistBulkTitle `json:"titles" nullable:"false" doc:"In the order the person selected them; added titles go on in that order."`
	}
}

// WatchlistBulkTitle is one title of a bulk watchlist change.
type WatchlistBulkTitle struct {
	MediaType string `json:"mediaType" enum:"movie,tv"`
	TMDBID    int64  `json:"tmdbId" minimum:"1"`
	WatchlistTitleDetails
}

// WatchlistBulkResult is what a bulk watchlist change did.
type WatchlistBulkResult struct {
	Changed   int        `json:"changed" doc:"Titles added, or taken off."`
	Already   int        `json:"already" doc:"add: titles already there, which keep their place. remove: titles that weren't there."`
	DidNotFit int        `json:"didNotFit" doc:"add: titles left off because the watchlist was full, the last sent first."`
	Skipped   int        `json:"skipped" doc:"add: titles the server has no record of that came without a name, and titles named twice."`
	Watchlist Watchlist  `json:"watchlist" doc:"The watchlist as it is now."`
	Undo      string     `json:"undo,omitempty" required:"false" doc:"Send it to undoWatchlistBulk while undoUntil lasts. Absent when nothing changed."`
	UndoUntil *time.Time `json:"undoUntil,omitempty" required:"false"`
}

type WatchlistBulkOutput struct{ Body WatchlistBulkResult }

func registerBulkWatch(h huma.API, deps Deps) {
	huma.Register(h, huma.Operation{
		OperationID: "bulkWatch",
		Method:      http.MethodPost,
		Path:        Prefix + "/watch/bulk",
		Summary:     "Mark several movies, shows and episodes watched or unwatched, or take them off Continue watching",
		Description: fmt.Sprintf("One change for all of them, as marking a season is: one watch.changed event an item type, and a mark queued for Plex for each item it turns watched. "+
			"Titles leave watchlists that remove what is watched, as they do today. "+
			"Anything the person can't see is skipped, and counted with what isn't here. Up to %d IDs in all (selection-too-large). "+
			"The reply carries an undo token good for a minute. From API level 52.", maxSelection),
		Tags: []string{"watch"},
	}, func(ctx context.Context, in *BulkWatchInput) (*BulkWatchOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		b := in.Body
		if len(b.Movies)+len(b.Episodes)+len(b.Shows) > maxSelection {
			return nil, tooMany()
		}
		if b.Through != 0 && (b.Action != watchstate.ActionWatched || len(b.Movies)+len(b.Episodes)+len(b.Shows) > 0) {
			return nil, huma.Error422UnprocessableEntity("through goes alone, with action watched")
		}
		sel, err := bulkSelection(ctx, deps, b.Action, b.Movies, b.Episodes, b.Shows, b.Through)
		if err != nil {
			return nil, err
		}
		out := BulkWatchResult{Movies: len(sel.movies), Shows: len(sel.shows), Episodes: sel.episodeCount, Skipped: sel.skipped}
		if b.Preview || len(sel.movies)+len(sel.episodes)+len(sel.shows) == 0 {
			return &BulkWatchOutput{Body: out}, nil
		}
		res, snap, err := deps.Watch.Bulk(ctx, watchstate.BulkChange{UserID: user.ID, Action: b.Action, Movies: sel.movies, Episodes: sel.episodes, Shows: sel.shows})
		if err != nil {
			return nil, err
		}
		out.Changed = res.Changed
		if !snap.Empty() {
			token, until := deps.undo.put(user.ID, undoWatch, func(ctx context.Context) (UndoResult, error) {
				r, err := deps.Watch.Restore(ctx, snap)
				return UndoResult{Restored: r.Restored, Kept: r.Kept}, err
			})
			out.Undo, out.UndoUntil = token, &until
		}
		return &BulkWatchOutput{Body: out}, nil
	})

	huma.Register(h, huma.Operation{
		OperationID: "undoBulkWatch",
		Method:      http.MethodPost,
		Path:        Prefix + "/watch/bulk/undo",
		Summary:     "Put back what a bulk mark or Continue watching change replaced",
		Description: "Each movie and episode goes back exactly as it was, a place partway through included, with the marks that were waiting to go to Plex, unless it has changed since; those stay as they are now and are counted as kept. " +
			"410 (undo-expired) after the minute, after a restart, once used, or for a token that isn't the person's. From API level 52.",
		Tags: []string{"watch"},
	}, func(ctx context.Context, in *UndoInput) (*UndoOutput, error) {
		user, err := currentUser(ctx)
		if err != nil {
			return nil, err
		}
		undo, ok := deps.undo.take(user.ID, undoWatch, in.Body.Undo)
		if !ok {
			return nil, undoExpired()
		}
		r, err := undo(ctx)
		return &UndoOutput{Body: r}, err
	})

}

func registerBulkWatchlist(h huma.API, deps Deps) {
	wl := func(id, method, path, summary, description string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary,
			Description: description + " From API level 52.", Tags: []string{"watchlists"}}
	}
	huma.Register(h, wl("bulkWatchlist", http.MethodPost, "/me/watchlists/{id}/titles/bulk", "Save several movies and shows to a watchlist, or take them off",
		fmt.Sprintf("One change for all of them. add puts them on in the order sent, each as saveToWatchlist would, and stops when the watchlist holds %d (didNotFit). "+
			"Up to %d titles (selection-too-large). Sends lists.changed to the person. The reply carries an undo token good for a minute.", lists.MaxWatchlistTitles, maxSelection)),
		func(ctx context.Context, in *WatchlistBulkInput) (*WatchlistBulkOutput, error) {
			u, l, err := ownWatchlist(ctx, deps, in.ID)
			if err != nil {
				return nil, err
			}
			if len(in.Body.Titles) > maxSelection {
				return nil, tooMany()
			}
			var titles []lists.Title
			seen := map[string]bool{}
			out := WatchlistBulkResult{}
			for _, t := range in.Body.Titles {
				key := titleRef{t.MediaType, t.TMDBID}.key()
				if seen[key] {
					out.Skipped++
					continue
				}
				seen[key] = true
				titles = append(titles, savedTitle(t.MediaType, t.TMDBID, &t.WatchlistTitleDetails))
			}
			var undo func(ctx context.Context) (UndoResult, error)
			if in.Body.Action == "add" {
				saved, err := deps.Lists.SaveAllToWatchlist(ctx, l, titles)
				if err != nil {
					return nil, watchlistError(err)
				}
				out.Changed, out.Already, out.DidNotFit = len(saved.Added), saved.Already, saved.DidNotFit
				out.Skipped += saved.Unknown
				if len(saved.Added) > 0 {
					undo = func(ctx context.Context) (UndoResult, error) {
						n, kept, err := deps.Lists.TakeBack(ctx, l, saved.Added)
						if n > 0 {
							publishListChanged(deps.Bus, l)
						}
						return UndoResult{Restored: n, Kept: kept}, err
					}
				}
			} else {
				removed, err := deps.Lists.RemoveAllFromWatchlist(ctx, l, titles)
				if err != nil {
					return nil, err
				}
				out.Changed, out.Already = len(removed), len(titles)-len(removed)
				if len(removed) > 0 {
					undo = func(ctx context.Context) (UndoResult, error) {
						changed, n, err := lists.RestoreEntries(ctx, deps.Queries, removed)
						for _, l := range changed {
							publishListChanged(deps.Bus, l)
						}
						return UndoResult{Restored: n, Kept: len(removed) - n}, err
					}
				}
			}
			if out.Changed > 0 {
				publishListChanged(deps.Bus, l)
			}
			if undo != nil {
				token, until := deps.undo.put(u.ID, undoWatchlist, undo)
				out.Undo, out.UndoUntil = token, &until
			}
			view, err := watchlistOutput(ctx, deps, u.ID, l)
			if err != nil {
				return nil, err
			}
			out.Watchlist = view.Body
			return &WatchlistBulkOutput{Body: out}, nil
		})

	huma.Register(h, wl("undoWatchlistBulk", http.MethodPost, "/me/watchlists/titles/undo", "Put back what a bulk watchlist change replaced",
		"add: takes off the titles it put on, unless they were taken off or saved again since. remove: puts the titles back at their places, unless they were saved there again since. 410 (undo-expired) as undoBulkWatch."),
		func(ctx context.Context, in *UndoInput) (*UndoOutput, error) {
			user, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			undo, ok := deps.undo.take(user.ID, undoWatchlist, in.Body.Undo)
			if !ok {
				return nil, undoExpired()
			}
			r, err := undo(ctx)
			return &UndoOutput{Body: r}, err
		})
}

// selection is a bulk change's items the person can see, each once.
type selection struct {
	movies, episodes, shows []int64
	// episodeCount is the episodes it acts on, a show's included.
	episodeCount int
	skipped      int
}

// bulkSelection resolves what a bulk change acts on: the movies, episodes
// and shows the person can see that are here, each once. through is Mark
// watched up to here's episode. Everything else is counted as skipped,
// without saying why.
func bulkSelection(ctx context.Context, deps Deps, action string, movies, episodes, shows []int64, through int64) (selection, error) {
	v := access.From(ctx)
	var sel selection
	if through != 0 {
		if err := watchable(ctx, deps, watchstate.Episode, through); err != nil {
			return sel, err
		}
		ids, err := deps.Watch.Through(ctx, through)
		if err != nil {
			return sel, err
		}
		sel.episodes, sel.episodeCount = ids, len(ids)
		return sel, nil
	}
	pick := func(ids []int64, sees func(int64) bool, here func(context.Context, []int64) ([]int64, error)) ([]int64, error) {
		var asked []int64
		seen := map[int64]bool{}
		for _, id := range ids {
			if seen[id] || !sees(id) {
				sel.skipped++
				continue
			}
			seen[id] = true
			asked = append(asked, id)
		}
		found, err := existingIn(ctx, asked, here)
		if err != nil {
			return nil, err
		}
		var out []int64
		for _, id := range asked {
			if found[id] {
				out = append(out, id)
			} else {
				sel.skipped++
			}
		}
		return out, nil
	}
	var err error
	if sel.movies, err = pick(movies, v.Movie, deps.Queries.ListExistingMovieIDs); err != nil {
		return sel, err
	}
	if sel.episodes, err = pick(episodes, v.Episode, deps.Queries.ListExistingEpisodeIDs); err != nil {
		return sel, err
	}
	counted := make(map[int64]bool, len(sel.episodes))
	for _, id := range sel.episodes {
		counted[id] = true
	}
	if action == watchstate.ActionHide || action == watchstate.ActionUnhide {
		sel.skipped += len(shows)
		sel.episodeCount = len(counted)
		return sel, nil
	}
	if sel.shows, err = pick(shows, v.Show, deps.Queries.ListExistingShowIDs); err != nil {
		return sel, err
	}
	for _, id := range sel.shows {
		eps, err := deps.Watch.ShowEpisodes(ctx, id, action == watchstate.ActionWatched)
		if err != nil {
			return sel, err
		}
		for _, e := range eps {
			counted[e] = true
		}
	}
	sel.episodeCount = len(counted)
	return sel, nil
}

// existingIn says which of some ids here finds, a chunk at a time.
func existingIn(ctx context.Context, ids []int64, here func(context.Context, []int64) ([]int64, error)) (map[int64]bool, error) {
	out := make(map[int64]bool, len(ids))
	for chunk := range slices.Chunk(ids, maxSelection) {
		got, err := here(ctx, chunk)
		if err != nil {
			return nil, err
		}
		for _, id := range got {
			out[id] = true
		}
	}
	return out, nil
}
