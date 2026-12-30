package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/livetv/dvr"
)

// Deleting several titles at once, for admins: one dialog built from one
// preview, then one run in the background, a movie or a show at a time,
// so each Radarr and Sonarr is asked once a movie or show, Seerr is told
// once, and each folder is scanned once. One run at a time on a server;
// what it did is kept for the page that comes back to it, until the next
// run or a restart.
//
// The run keeps to the preview the admin was shown, named by the check
// the preview gave: it deletes only the titles that preview said go, and
// only from the apps that answered for them. When an app itself failed
// (it didn't answer, refused the key, or its settings couldn't be read),
// every title of that app's is left out, since the dialog couldn't say
// what it would do with them (where its files go, and how much). When
// only one title's call failed (an app that no longer has it), that title
// alone is left out. A title no app manages stays. What either app says
// when a call fails goes to the log; the page gets plain words
// (integrations.Trouble).

// Delete run events: to admins, on any network, as the run moves on and
// when it ends. getBulkDelete has the detail.
const (
	DeleteProgressEvent = "delete.progress"
	DeleteFinishedEvent = "delete.finished"
)

// DeleteProgress is the delete.progress event.
type DeleteProgress struct {
	ID      string `json:"id"`
	State   string `json:"state" enum:"running,stopping"`
	Titles  int    `json:"titles"`
	Done    int    `json:"done"`
	Current string `json:"current,omitempty" doc:"The title in hand."`
	Files   int    `json:"files"`
	Size    int64  `json:"size"`
}

// DeleteFinished is the delete.finished event.
type DeleteFinished struct {
	ID     string `json:"id"`
	State  string `json:"state" enum:"finished,stopped"`
	Titles int    `json:"titles"`
	Done   int    `json:"done"`
	Files  int    `json:"files"`
	Size   int64  `json:"size"`
	Failed int    `json:"failed"`
	Kept   int    `json:"kept"`
}

// BulkDeleteSelection is what an admin selected to delete.
type BulkDeleteSelection struct {
	Movies     []int64  `json:"movies,omitempty" required:"false" nullable:"false" doc:"Movie IDs."`
	Shows      []int64  `json:"shows,omitempty" required:"false" nullable:"false" doc:"Show IDs: the whole show goes, its episodes listed in episodes with it."`
	Episodes   []int64  `json:"episodes,omitempty" required:"false" nullable:"false" doc:"Episode IDs, of any shows: grouped by show, one delete a show."`
	Recordings []string `json:"recordings,omitempty" required:"false" nullable:"false" doc:"Finished Live TV recordings, as deleteLiveTVRecordingFile deletes them."`
}

func (s BulkDeleteSelection) count() int {
	return len(s.Movies) + len(s.Shows) + len(s.Episodes) + len(s.Recordings)
}

type BulkDeletePreviewInput struct{ Body BulkDeleteSelection }

// BulkDeleteInput starts a run.
type BulkDeleteInput struct {
	Body struct {
		BulkDeleteSelection
		Check       string `json:"check,omitempty" required:"false" doc:"The check of the preview the admin was shown (previewBulkDelete's check), which the run keeps to. Without it, or once it is used or old, nothing starts (delete-unchecked)."`
		Keep        bool   `json:"keep,omitempty" required:"false" doc:"Movies and shows: keep them in Radarr and Sonarr, unmonitored, and delete only the files the app lists. Off removes them from the app with their folders."`
		Exclude     bool   `json:"exclude,omitempty" required:"false" doc:"Movies and shows removed from the app: don't add them again from import lists."`
		RecordAgain bool   `json:"recordAgain,omitempty" required:"false" doc:"Recordings, and recorded files among the titles: allow them to be recorded again."`
	}
}

// BulkDeleteApp is one Radarr's or Sonarr's part in a delete of several.
type BulkDeleteApp struct {
	ConnectionID int64  `json:"connectionId"`
	Connection   string `json:"connection" doc:"The connection's name: Radarr 4K."`
	Kind         string `json:"kind" enum:"radarr,sonarr"`
	Titles       int    `json:"titles" doc:"Movies and shows it holds files of."`
	Files        int    `json:"files" doc:"Files it lists and deletes."`
	Size         int64  `json:"size"`
	Extra        int    `json:"extra" doc:"Files in the folders of the movies and shows that go which the app doesn't list. They go too when the titles are removed from the app."`
	RecycleBin   string `json:"recycleBin,omitempty" required:"false" doc:"Where the app moves what it deletes; empty when it deletes for good."`
	RecycleDays  int    `json:"recycleDays,omitempty" required:"false" doc:"Days the recycling bin keeps files; 0 when it is never emptied."`
	Unreachable  int    `json:"unreachable,omitempty" required:"false" doc:"Its titles left out because the app itself failed (it didn't answer, refused the API key, or its settings couldn't be read): they are in leftOut, not counted in titles, and the run doesn't delete them."`
	Error        string `json:"error,omitempty" required:"false" doc:"Why all its titles were left out, in plain words to follow its name: \"it didn't answer\", \"it refused the API key\". Never the app's address; the server's log has the detail. Empty when only some titles failed: those carry their own error in leftOut."`
}

// BulkDeleteTitle names a title in a delete of several.
type BulkDeleteTitle struct {
	Type        string `json:"type" enum:"movie,show,episodes,recording"`
	ID          int64  `json:"id,omitempty" required:"false" doc:"The movie or show."`
	RecordingID string `json:"recordingId,omitempty" required:"false"`
	Title       string `json:"title"`
}

// BulkDeleteLeftOut is a title a delete of several leaves out because an
// app that holds it couldn't say what it would do with it.
type BulkDeleteLeftOut struct {
	BulkDeleteTitle
	ConnectionID int64  `json:"connectionId,omitempty" required:"false" doc:"When this title alone failed: the app whose call for it failed. Absent when the app itself failed (its apps entry has unreachable and error)."`
	Connection   string `json:"connection,omitempty" required:"false"`
	Error        string `json:"error,omitempty" required:"false" doc:"When this title alone failed: why, in plain words to follow the app's name (\"it no longer has it\", \"it had an error\")."`
}

// BulkOtherEpisode is an episode not selected whose file goes with one that is: a file can hold two episodes.
type BulkOtherEpisode struct {
	ShowID  int64  `json:"showId"`
	Show    string `json:"show"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
}

// BulkDeletePreview says what deleting a selection would do, read from the
// apps now.
type BulkDeletePreview struct {
	Movies         int                 `json:"movies" doc:"Movies selected and found, those in kept and leftOut among them: take those away for the movies that go."`
	Shows          int                 `json:"shows" doc:"Whole shows selected and found, those in kept and leftOut among them."`
	Episodes       int                 `json:"episodes" doc:"Episodes, of shows not going whole, those of the shows in kept and leftOut among them."`
	Recordings     int                 `json:"recordings" doc:"Finished recordings selected, which all go."`
	Skipped        int                 `json:"skipped" doc:"IDs left out: not here, named twice, or a recording not finished."`
	Files          int                 `json:"files" doc:"Files that go, across every app and the recordings."`
	Size           int64               `json:"size"`
	Apps           []BulkDeleteApp     `json:"apps" nullable:"false" doc:"Each app that holds some of it."`
	RecordedFiles  int                 `json:"recordedFiles" doc:"Files WatchMyMedia recorded, which the server deletes itself, not to a recycling bin."`
	RecordedSize   int64               `json:"recordedSize"`
	Trailers       int                 `json:"trailers" doc:"The movies' trailer files, which go with them."`
	OtherEpisodes  []BulkOtherEpisode  `json:"otherEpisodes" nullable:"false"`
	KeptFiles      int                 `json:"keptFiles" doc:"Files of the titles that go which no app holds. They stay."`
	Kept           []BulkDeleteTitle   `json:"kept" nullable:"false" doc:"Titles no Radarr or Sonarr manages, with no recordings to delete. They stay."`
	LeftOut        []BulkDeleteLeftOut `json:"leftOut,omitempty" required:"false" nullable:"false" doc:"Titles an app that holds them couldn't say what it would do with: every title of an app that failed itself (its unreachable and error say which and why), or one title whose own call failed (its connection and error say). They stay: the run leaves them out, even if the app answers by then."`
	Choices        BulkDeleteChoices   `json:"choices"`
	Seerr          string              `json:"seerr,omitempty" required:"false" doc:"The Seerr that is told, once a movie or show."`
	Running        bool                `json:"running" doc:"A delete of several is running on the server: another can't start until it ends."`
	MaxSelection   int                 `json:"maxSelection" doc:"The most titles one delete of several takes."`
	SelectedTitles int                 `json:"selectedTitles" doc:"What the run counts to: the movies, shows (a show once, however many of its episodes go) and recordings that go, not those in kept or leftOut."`
	Check          string              `json:"check,omitempty" required:"false" doc:"Names this preview for startBulkDelete, which keeps to it. Used once, and good for ten minutes."`
}

// BulkDeleteChoices are a delete of several's choices at their defaults.
type BulkDeleteChoices struct {
	Keep    bool `json:"keep" doc:"Keep movies and shows in the app, unmonitored. Off."`
	Exclude bool `json:"exclude" doc:"Don't add them again from import lists. Off."`
}

type BulkDeletePreviewOutput struct{ Body BulkDeletePreview }

// BulkDeleteItem is one movie, show or recording of a run.
type BulkDeleteItem struct {
	BulkDeleteTitle
	Episodes int                       `json:"episodes,omitempty" required:"false" doc:"episodes: how many of the show's episodes."`
	State    string                    `json:"state" enum:"waiting,deleting,deleted,failed,kept,stopped" doc:"kept: no app manages it, so it stays. stopped: the run was stopped before it."`
	Files    int                       `json:"files"`
	Size     int64                     `json:"size"`
	Errors   []integrations.DeleteDone `json:"errors,omitempty" required:"false" nullable:"false" doc:"The apps that couldn't delete it, and why in plain words to follow the app's name (\"it didn't answer\"); the others went ahead."`
	Error    string                    `json:"error,omitempty" required:"false" doc:"Why it failed, when nothing went, in plain words to follow a colon. The server's log has the detail."`
}

// BulkDeleteRun is a delete of several, running or ended.
type BulkDeleteRun struct {
	ID         string           `json:"id"`
	State      string           `json:"state" enum:"running,stopping,finished,stopped"`
	By         string           `json:"by" doc:"The admin who started it."`
	StartedAt  time.Time        `json:"startedAt"`
	FinishedAt *time.Time       `json:"finishedAt,omitempty" required:"false"`
	Titles     int              `json:"titles" doc:"Movies, shows and recordings the run deletes, a show once however many of its episodes go: what done counts to. Titles no app manages (kept) aren't among them."`
	Done       int              `json:"done" doc:"Of titles, those the run has been through."`
	Movies     int              `json:"movies" doc:"Movies the run deletes, not those kept."`
	Shows      int              `json:"shows" doc:"Whole shows the run deletes, not those kept."`
	Episodes   int              `json:"episodes" doc:"Episodes the run deletes, of shows not going whole."`
	Recordings int              `json:"recordings"`
	Files      int              `json:"files" doc:"Files deleted so far."`
	Size       int64            `json:"size"`
	Failed     int              `json:"failed" doc:"Titles at least one app couldn't delete."`
	Kept       int              `json:"kept" doc:"Titles no Radarr or Sonarr manages, which stayed: their items are kept from the start."`
	Items      []BulkDeleteItem `json:"items" nullable:"false" doc:"In the order the run takes them, with those kept among them. Titles the preview left out aren't here."`
}

type BulkDeleteRunOutput struct{ Body BulkDeleteRun }

// bulkDeletes is the server's delete of several: the one running, or the
// last one.
type bulkDeletes struct {
	mu   sync.Mutex
	run  *BulkDeleteRun
	stop bool
	// done closes when the running one ends, for tests.
	done chan struct{}
	// checked are the last previews, newest last, which a run keeps to.
	checked []checkedSelection
}

// checkedSelection is what a preview said of one admin's selection: what
// goes, and from which apps. A run that names its token, by the same admin
// and of the same selection, deletes that and nothing else.
type checkedSelection struct {
	token  string
	user   int64
	key    string
	at     time.Time
	groups map[string]checkedGroup
}

// checkedGroup is a title the preview said goes, from apps, or stays
// (kept), because no app manages it. A title left out isn't one.
type checkedGroup struct {
	kept bool
	apps []int64
}

// A preview is kept for the run that follows it for checkedFor. Of one
// admin's selection, the newest checkedSame are kept: a dialog asks again
// when its window comes back to the front, and each answer has its own
// check, so a dialog open on another device keeps its own. maxChecked
// bounds them for every admin together. A check that is gone only asks
// the dialog to preview again (delete-unchecked).
const (
	checkedFor  = 10 * time.Minute
	checkedSame = 4
	maxChecked  = 64
)

// remember keeps a preview for the run that names its token.
func (b *bulkDeletes) remember(c checkedSelection) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.checked = slices.DeleteFunc(b.checked, func(x checkedSelection) bool { return c.at.Sub(x.at) > checkedFor })
	// Checks are kept oldest first: drop the oldest of the same selection
	// past the newest checkedSame-1, to make room for c.
	same := func(x checkedSelection) bool { return x.user == c.user && x.key == c.key }
	drop := 0
	for _, x := range b.checked {
		if same(x) {
			drop++
		}
	}
	drop -= checkedSame - 1
	b.checked = slices.DeleteFunc(b.checked, func(x checkedSelection) bool {
		if drop > 0 && same(x) {
			drop--
			return true
		}
		return false
	})
	b.checked = append(b.checked, c)
	if n := len(b.checked) - maxChecked; n > 0 {
		b.checked = slices.Delete(b.checked, 0, n)
	}
}

// findChecked returns the place of the preview a run of key by user names
// by token, if it is still good. b.mu is held.
func (b *bulkDeletes) findChecked(token string, user int64, key string, now time.Time) (int, bool) {
	if token == "" {
		return 0, false
	}
	i := slices.IndexFunc(b.checked, func(x checkedSelection) bool { return x.token == token })
	if i < 0 {
		return 0, false
	}
	if c := b.checked[i]; c.user != user || c.key != key || now.Sub(c.at) > checkedFor {
		return 0, false
	}
	return i, true
}

// selectionKey names a selection whatever the order of its IDs.
func selectionKey(s BulkDeleteSelection) string {
	ids := func(v []int64) string {
		c := slices.Clone(v)
		slices.Sort(c)
		return fmt.Sprint(slices.Compact(c))
	}
	r := slices.Clone(s.Recordings)
	slices.Sort(r)
	return ids(s.Movies) + ids(s.Shows) + ids(s.Episodes) + fmt.Sprintf("%q", slices.Compact(r))
}

func (b *bulkDeletes) snapshot() (BulkDeleteRun, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run == nil {
		return BulkDeleteRun{}, false
	}
	r := *b.run
	r.Items = slices.Clone(b.run.Items)
	return r, true
}

func (b *bulkDeletes) running() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.run != nil && (b.run.State == "running" || b.run.State == "stopping")
}

// deleteGroup is one movie, show (whole or some of its episodes) or
// recording of a delete of several.
type deleteGroup struct {
	title     BulkDeleteTitle
	episodes  int
	target    integrations.DeleteTarget
	recording dvr.Recording
	// kept and apps are what the preview said, for a run: no app manages
	// it, or the apps that answered for it, which it is deleted from.
	kept bool
	apps []int64
}

// key names the group in a checkedSelection.
func (g deleteGroup) key() string {
	if g.title.Type == "recording" {
		return "recording/" + g.title.RecordingID
	}
	return fmt.Sprint(g.title.Type, "/", g.title.ID)
}

// deleteGroups resolves a selection into what a run takes, in order:
// movies, then shows, then recordings, each once. An episode of a show
// that goes whole goes with it.
func deleteGroups(ctx context.Context, deps Deps, u auth.User, sel BulkDeleteSelection) ([]deleteGroup, int, error) {
	var out []deleteGroup
	skipped := 0
	seen := map[string]bool{}
	once := func(key string) bool {
		if seen[key] {
			skipped++
			return false
		}
		seen[key] = true
		return true
	}
	for _, id := range sel.Movies {
		if !once(fmt.Sprint("movie/", id)) {
			continue
		}
		t, err := deleteTarget(ctx, deps.Queries, "movie", id, 0)
		if err != nil {
			if isNotFound(err) {
				skipped++
				continue
			}
			return nil, 0, err
		}
		out = append(out, deleteGroup{title: BulkDeleteTitle{Type: "movie", ID: id, Title: t.Title}, target: t})
	}
	whole := map[int64]bool{}
	for _, id := range sel.Shows {
		if !once(fmt.Sprint("show/", id)) {
			continue
		}
		t, err := deleteTarget(ctx, deps.Queries, "show", id, 0)
		if err != nil {
			if isNotFound(err) {
				skipped++
				continue
			}
			return nil, 0, err
		}
		whole[id] = true
		out = append(out, deleteGroup{title: BulkDeleteTitle{Type: "show", ID: id, Title: t.Title}, target: t})
	}
	byShow := map[int64][]db.Episode{}
	var shows []int64
	for _, id := range sel.Episodes {
		if !once(fmt.Sprint("episode/", id)) {
			continue
		}
		if !access.From(ctx).Episode(id) {
			skipped++
			continue
		}
		e, err := deps.Queries.GetEpisode(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			skipped++
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		if whole[e.ShowID] {
			continue
		}
		if _, ok := byShow[e.ShowID]; !ok {
			shows = append(shows, e.ShowID)
		}
		byShow[e.ShowID] = append(byShow[e.ShowID], e)
	}
	for _, id := range shows {
		t, err := episodesTarget(ctx, deps.Queries, id, byShow[id])
		if err != nil {
			return nil, 0, err
		}
		show := t.Title
		t.Title += fmt.Sprintf(" · %d episodes", len(t.Picks))
		out = append(out, deleteGroup{title: BulkDeleteTitle{Type: "episodes", ID: id, Title: show}, episodes: len(t.Picks), target: t})
	}
	if len(sel.Recordings) > 0 && deps.Recordings == nil {
		skipped += len(sel.Recordings)
		return out, skipped, nil
	}
	for _, id := range sel.Recordings {
		if !once("recording/" + id) {
			continue
		}
		r, err := deps.Recordings.Get(ctx, id, recordingActor(ctx, u))
		if errors.Is(err, dvr.ErrMissing) || err == nil && (!recordingSeen(ctx, deps, r, "") || r.State != "done" && r.State != "partial") {
			skipped++
			continue
		}
		if err != nil {
			return nil, 0, recordingError(err)
		}
		title := r.Title
		if r.EpisodeTitle != "" {
			title += " · " + r.EpisodeTitle
		}
		out = append(out, deleteGroup{title: BulkDeleteTitle{Type: "recording", RecordingID: id, Title: title}, recording: r})
	}
	return out, skipped, nil
}

func isNotFound(err error) bool {
	se, ok := errors.AsType[huma.StatusError](err)
	return ok && se.GetStatus() == http.StatusNotFound
}

// episodesTarget is several episodes of one show, for one delete.
func episodesTarget(ctx context.Context, q *db.Queries, showID int64, eps []db.Episode) (integrations.DeleteTarget, error) {
	t, err := deleteTarget(ctx, q, "show", showID, 0)
	if err != nil {
		return t, err
	}
	t.Type, t.Files = "episodes", nil
	bySeason := map[int64][]db.Episode{}
	var seasons []int64
	for _, e := range eps {
		if _, ok := bySeason[e.SeasonID]; !ok {
			seasons = append(seasons, e.SeasonID)
		}
		bySeason[e.SeasonID] = append(bySeason[e.SeasonID], e)
	}
	for _, id := range seasons {
		se, err := q.GetSeason(ctx, id)
		if err != nil {
			return t, err
		}
		files, err := q.ListSeasonEpisodeFiles(ctx, id)
		if err != nil {
			return t, err
		}
		for _, e := range bySeason[id] {
			pk := integrations.EpisodePick{Season: int(se.Number), Episode: int(e.Number)}
			for _, f := range files {
				if f.EpisodeID == e.ID && f.Status == "present" {
					pk.Files = append(pk.Files, f.Path)
					if !slices.Contains(t.Files, f.Path) {
						t.Files = append(t.Files, f.Path)
					}
				}
			}
			t.Picks = append(t.Picks, pk)
		}
	}
	slices.SortFunc(t.Picks, func(a, b integrations.EpisodePick) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Episode, b.Episode))
	})
	return t, nil
}

// groupPreview is what deleting one group would do.
type groupPreview struct {
	p   integrations.DeletePreview
	rec recordingFiles
	err error
}

func previewGroup(ctx context.Context, deps Deps, g deleteGroup) groupPreview {
	if g.title.Type == "recording" {
		return groupPreview{}
	}
	rec, err := splitRecordings(ctx, deps, g.target.Files)
	if err != nil {
		return groupPreview{err: err}
	}
	p := integrations.DeletePreview{Apps: []integrations.DeleteApp{}, Kept: len(rec.rest)}
	if deps.Integrations != nil && rec.asksApps() {
		p = deps.Integrations.PreviewDelete(ctx, rec.forApps(g.target))
	}
	if len(rec.paths) > 0 {
		p.Managed = true
	}
	return groupPreview{p: p, rec: rec}
}

// previewDeleteAll previews every group, a few at a time.
func previewDeleteAll(ctx context.Context, deps Deps, groups []deleteGroup) []groupPreview {
	out := make([]groupPreview, len(groups))
	var wg sync.WaitGroup
	work := make(chan int)
	for range min(4, len(groups)) {
		wg.Go(func() {
			for i := range work {
				out[i] = previewGroup(ctx, deps, groups[i])
			}
		})
	}
	for i := range groups {
		work <- i
	}
	close(work)
	wg.Wait()
	return out
}

func registerBulkDelete(h huma.API, deps Deps) {
	op := func(id, method, path, summary, description string) huma.Operation {
		return adminOp(h, huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary,
			Description: description + " Admins only, whoever getDeleteSettings lets delete one title. From API level 52.", Tags: []string{"delete"}})
	}

	huma.Register(h, op("previewBulkDelete", http.MethodPost, "/delete/bulk/preview", "Say what deleting several movies, shows, episodes and recordings would do",
		fmt.Sprintf("Asks each Radarr and Sonarr about each movie and show now, as previewDelete does for one, and adds it up for one dialog: what goes, from which app, to its recycling bin or for good; "+
			"what goes with it (an episode not selected that shares a file, files in a folder the app doesn't list, trailers); and what stays (titles no app manages, files no app holds). Up to %d titles (selection-too-large).", maxSelection)),
		func(ctx context.Context, in *BulkDeletePreviewInput) (*BulkDeletePreviewOutput, error) {
			u, err := requireAdmin(ctx)
			if err != nil {
				return nil, err
			}
			if in.Body.count() > maxSelection {
				return nil, tooMany()
			}
			groups, skipped, err := deleteGroups(ctx, deps, u, in.Body)
			if err != nil {
				return nil, err
			}
			out := BulkDeletePreview{Skipped: skipped, Apps: []BulkDeleteApp{}, OtherEpisodes: []BulkOtherEpisode{}, Kept: []BulkDeleteTitle{}, LeftOut: []BulkDeleteLeftOut{},
				Running: deps.deletes.running(), MaxSelection: maxSelection}
			previews := previewDeleteAll(ctx, deps, groups)
			// An app that failed itself (no answer, a refused key, its
			// settings unread) is left out for all its titles, so the
			// dialog shows no part of it it couldn't say all of. A call
			// that failed for one title, such as for a movie the app no
			// longer has while the server's list of its titles is behind,
			// leaves out that title alone.
			unanswered := map[int64]error{}
			for i, gp := range previews {
				if gp.err != nil {
					return nil, gp.err
				}
				for _, a := range gp.p.Apps {
					if a.Error == "" {
						continue
					}
					err := cmp.Or(a.Err, errors.New(a.Error))
					if !integrations.AppFailed(err) {
						logBy(ctx, deps.Log, slog.LevelWarn, "delete of several: an app failed for one title, so it is left out", u,
							"integration", a.Connection, "title", groups[i].title.Title, "err", err)
						continue
					}
					if _, ok := unanswered[a.ConnectionID]; !ok {
						unanswered[a.ConnectionID] = err
						logBy(ctx, deps.Log, slog.LevelWarn, "delete of several: an app didn't answer, so its titles are left out", u,
							"integration", a.Connection, "err", err)
					}
				}
			}
			apps := map[int64]int{}
			appOf := func(a integrations.DeleteApp) *BulkDeleteApp {
				at, ok := apps[a.ConnectionID]
				if !ok {
					at = len(out.Apps)
					apps[a.ConnectionID] = at
					out.Apps = append(out.Apps, BulkDeleteApp{ConnectionID: a.ConnectionID, Connection: a.Connection, Kind: a.Kind})
				}
				return &out.Apps[at]
			}
			check := checkedSelection{token: rand.Text(), user: u.ID, key: selectionKey(in.Body), at: time.Now(), groups: map[string]checkedGroup{}}
			for i, gp := range previews {
				g := groups[i]
				p := gp.p
				switch g.title.Type {
				case "movie":
					out.Movies++
				case "show":
					out.Shows++
				case "episodes":
					out.Episodes += g.episodes
				case "recording":
					out.Recordings++
					out.RecordedFiles++
					out.RecordedSize += g.recording.Bytes
					out.Files++
					out.Size += g.recording.Bytes
					out.SelectedTitles++
					check.groups[g.key()] = checkedGroup{}
					continue
				}
				if !p.Managed {
					out.Kept = append(out.Kept, g.title)
					check.groups[g.key()] = checkedGroup{kept: true}
					continue
				}
				if slices.ContainsFunc(p.Apps, func(a integrations.DeleteApp) bool { return unanswered[a.ConnectionID] != nil }) {
					out.LeftOut = append(out.LeftOut, BulkDeleteLeftOut{BulkDeleteTitle: g.title})
					for _, a := range p.Apps {
						if unanswered[a.ConnectionID] != nil {
							appOf(a).Unreachable++
						}
					}
					continue
				}
				if at := slices.IndexFunc(p.Apps, func(a integrations.DeleteApp) bool { return a.Error != "" }); at >= 0 {
					a := p.Apps[at]
					out.LeftOut = append(out.LeftOut, BulkDeleteLeftOut{BulkDeleteTitle: g.title, ConnectionID: a.ConnectionID, Connection: a.Connection,
						Error: integrations.Trouble(cmp.Or(a.Err, errors.New(a.Error)))})
					continue
				}
				out.SelectedTitles++
				var from []int64
				out.RecordedFiles += len(gp.rec.paths)
				out.RecordedSize += gp.rec.bytes
				out.Files += len(gp.rec.paths)
				out.Size += gp.rec.bytes
				out.KeptFiles += p.Kept
				out.Trailers += len(g.target.Trailers)
				if p.Seerr != "" {
					out.Seerr = p.Seerr
				}
				for _, a := range p.Apps {
					from = append(from, a.ConnectionID)
					b := appOf(a)
					b.Titles++
					b.Files += a.Files
					b.Size += a.Size
					b.Extra += a.Extra
					b.RecycleBin, b.RecycleDays = a.RecycleBin, a.RecycleDays
					out.Files += a.Files
					out.Size += a.Size
					for _, o := range a.Others {
						other := BulkOtherEpisode{ShowID: g.title.ID, Show: g.title.Title, Season: o.Season, Episode: o.Episode}
						if !slices.Contains(out.OtherEpisodes, other) {
							out.OtherEpisodes = append(out.OtherEpisodes, other)
						}
					}
				}
				check.groups[g.key()] = checkedGroup{apps: from}
			}
			for id, err := range unanswered {
				if at, ok := apps[id]; ok {
					out.Apps[at].Error = integrations.Trouble(err)
				}
			}
			deps.deletes.remember(check)
			out.Check = check.token
			return &BulkDeletePreviewOutput{Body: out}, nil
		})

	start := op("startBulkDelete", http.MethodPost, "/delete/bulk", "Delete several movies, shows, episodes and recordings in the background",
		fmt.Sprintf("Answers at once with the run, which takes a movie or a show at a time: each app that holds it unmonitors it and deletes it once, as a single delete does, its open requests close, Seerr is told once, and its folder is scanned once. "+
			"A show's episodes are one delete. Recordings, and recorded files among the titles, go as they do alone. Progress goes out as delete.progress and the end as delete.finished; getBulkDelete has the detail, kept after the run ends. "+
			"It keeps to the preview named by check, which previewBulkDelete gave the same admin for the same selection: it deletes only the titles that said go, from the apps that answered for each, and leaves out the rest, even if an app answers by then. "+
			"A check is used once and is good for ten minutes; without a good one nothing starts (delete-unchecked): preview again. When the preview let nothing go (every title kept or left out), nothing starts (delete-nothing), the check stays and the last run's record is kept. "+
			"One run at a time on a server (delete-running). Up to %d titles (selection-too-large). Away from trusted networks requires HTTPS and password confirmation.", maxSelection))
	start.DefaultStatus = http.StatusAccepted
	huma.Register(h, start, func(ctx context.Context, in *BulkDeleteInput) (*BulkDeleteRunOutput, error) {
		if err := requireConfirmed(ctx, deps, "startBulkDelete", nil); err != nil {
			return nil, err
		}
		u, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		if in.Body.count() > maxSelection {
			return nil, tooMany()
		}
		groups, _, err := deleteGroups(ctx, deps, u, in.Body.BulkDeleteSelection)
		if err != nil {
			return nil, err
		}
		b := deps.deletes
		b.mu.Lock()
		if b.run != nil && (b.run.State == "running" || b.run.State == "stopping") {
			b.mu.Unlock()
			return nil, problem(http.StatusConflict, deleteRunningType, "A delete of several is running already: wait for it to end, or stop it.")
		}
		at, ok := b.findChecked(in.Body.Check, u.ID, selectionKey(in.Body.BulkDeleteSelection), time.Now())
		if !ok {
			b.mu.Unlock()
			return nil, problem(http.StatusPreconditionRequired, deleteUncheckedType, "These need checking again before they’re deleted. Close this and try again.")
		}
		check := b.checked[at]
		var taken []deleteGroup
		left, going := 0, 0
		for _, g := range groups {
			c, ok := check.groups[g.key()]
			if !ok {
				left++
				continue
			}
			g.kept, g.apps = c.kept, c.apps
			taken = append(taken, g)
			if !g.kept {
				going++
			}
		}
		if going == 0 {
			// A run of nothing would replace the last run's record and
			// tell every admin it finished. The check stays: it says the
			// same thing again.
			b.mu.Unlock()
			return nil, problem(http.StatusUnprocessableEntity, deleteNothingType,
				"None of these can be deleted now, so nothing was started.")
		}
		b.checked = slices.Delete(b.checked, at, at+1)
		run := &BulkDeleteRun{ID: rand.Text(), State: "running", By: u.Name, StartedAt: time.Now().UTC(), Items: make([]BulkDeleteItem, len(taken))}
		for i, g := range taken {
			run.Items[i] = BulkDeleteItem{BulkDeleteTitle: g.title, Episodes: g.episodes, State: "waiting"}
			if g.kept {
				run.Items[i].State = "kept"
				run.Kept++
				continue
			}
			run.Titles++
			switch g.title.Type {
			case "movie":
				run.Movies++
			case "show":
				run.Shows++
			case "episodes":
				run.Episodes += g.episodes
			case "recording":
				run.Recordings++
			}
		}
		b.run, b.stop, b.done = run, false, make(chan struct{})
		snap := *run
		snap.Items = slices.Clone(run.Items)
		b.mu.Unlock()
		o := integrations.DeleteOptions{Keep: in.Body.Keep, Exclude: in.Body.Exclude, RecordAgain: in.Body.RecordAgain}
		logBy(ctx, deps.Log, slog.LevelInfo, "delete of several started", u, "run", run.ID, "titles", run.Titles,
			"movies", run.Movies, "shows", run.Shows, "episodes", run.Episodes, "recordings", run.Recordings, "kept", run.Kept, "left_out", left,
			"keep", o.Keep, "exclusion", o.Exclude)
		go runBulkDelete(context.WithoutCancel(ctx), deps, u, taken, o)
		return &BulkDeleteRunOutput{Body: snap}, nil
	})

	huma.Register(h, op("getBulkDelete", http.MethodGet, "/delete/bulk", "The delete of several that is running, or the last one",
		"What it has done so far, title by title. 404 when none has run since the server started."),
		func(ctx context.Context, _ *struct{}) (*BulkDeleteRunOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			r, ok := deps.deletes.snapshot()
			if !ok {
				return nil, huma.Error404NotFound("no delete of several has run")
			}
			return &BulkDeleteRunOutput{Body: r}, nil
		})

	stop := op("stopBulkDelete", http.MethodPost, "/delete/bulk/stop", "Stop the delete of several after the title in hand",
		"The movie or show being deleted finishes; the rest stay. 404 when none is running.")
	huma.Register(h, stop, func(ctx context.Context, _ *struct{}) (*BulkDeleteRunOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		b := deps.deletes
		b.mu.Lock()
		if b.run == nil || b.run.State != "running" && b.run.State != "stopping" {
			b.mu.Unlock()
			return nil, huma.Error404NotFound("no delete of several is running")
		}
		b.stop, b.run.State = true, "stopping"
		b.mu.Unlock()
		publishDeleteProgress(deps)
		r, _ := b.snapshot()
		return &BulkDeleteRunOutput{Body: r}, nil
	})
}

// runBulkDelete takes a run's groups one at a time.
func runBulkDelete(ctx context.Context, deps Deps, u auth.User, groups []deleteGroup, o integrations.DeleteOptions) {
	b := deps.deletes
	by := person(ctx, u)
	defer func() {
		b.mu.Lock()
		r := b.run
		now := time.Now().UTC()
		r.FinishedAt = &now
		r.State = "finished"
		if b.stop {
			r.State = "stopped"
		}
		fin := DeleteFinished{ID: r.ID, State: r.State, Titles: r.Titles, Done: r.Done, Files: r.Files, Size: r.Size, Failed: r.Failed, Kept: r.Kept}
		done := b.done
		b.mu.Unlock()
		logBy(ctx, deps.Log, slog.LevelInfo, "delete of several ended", u, "run", fin.ID, "state", fin.State, "titles", fin.Titles, "done", fin.Done,
			"files", fin.Files, "bytes", fin.Size, "failed", fin.Failed, "kept", fin.Kept)
		if deps.Bus != nil {
			deps.Bus.Publish(events.Event{Type: DeleteFinishedEvent, Data: fin, To: &events.Audience{Anywhere: true}})
		}
		close(done)
	}()
	for i, g := range groups {
		if g.kept {
			continue
		}
		b.mu.Lock()
		if b.stop {
			for j := i; j < len(groups); j++ {
				if b.run.Items[j].State == "waiting" {
					b.run.Items[j].State = "stopped"
				}
			}
			b.mu.Unlock()
			return
		}
		b.run.Items[i].State = "deleting"
		b.mu.Unlock()
		publishDeleteProgress(deps)
		item := deleteOne(ctx, deps, by, g, o)
		b.mu.Lock()
		item.BulkDeleteTitle, item.Episodes = b.run.Items[i].BulkDeleteTitle, b.run.Items[i].Episodes
		b.run.Items[i] = item
		b.run.Done++
		b.run.Files += item.Files
		b.run.Size += item.Size
		switch {
		case item.State == "kept":
			// No app holds it by now, as the preview said one did.
			b.run.Kept++
		case item.State == "failed" || len(item.Errors) > 0:
			b.run.Failed++
		}
		b.mu.Unlock()
		publishDeleteProgress(deps)
	}
}

// deleteOne deletes one group as a single delete would, from the apps the
// preview said, and says why in plain words when it fails: the detail is
// logged.
func deleteOne(ctx context.Context, deps Deps, by integrations.Person, g deleteGroup, o integrations.DeleteOptions) BulkDeleteItem {
	item := BulkDeleteItem{State: "deleted"}
	fail := func(err error) BulkDeleteItem {
		item.State, item.Error = "failed", integrations.Trouble(err)
		deps.Log.Warn("delete of several: a title couldn't be deleted", "by", by.Name, "item", g.title.Title, "err", err)
		return item
	}
	if g.title.Type == "recording" {
		if err := deps.Recordings.DeleteRecording(ctx, g.recording.ID, o.RecordAgain); err != nil {
			return fail(err)
		}
		item.Files, item.Size = 1, g.recording.Bytes
		return item
	}
	rec, err := splitRecordings(ctx, deps, g.target.Files)
	if err != nil {
		return fail(err)
	}
	if len(rec.paths) > 0 {
		n, bytes, err := deps.Recordings.DeletePaths(ctx, rec.paths, o.RecordAgain)
		item.Files, item.Size = n, bytes
		if err != nil {
			return fail(err)
		}
	}
	// No app answered for it in the preview (its recordings were all it
	// had): none is asked now, though one may hold it since.
	if !rec.asksApps() || len(g.apps) == 0 {
		if item.Files == 0 {
			item.State = "kept"
		}
		return item
	}
	if deps.Integrations == nil {
		if item.Files == 0 {
			item.State = "kept"
		}
		return item
	}
	o.Connections = g.apps
	res, err := deps.Integrations.DeleteInRun(ctx, by, rec.forApps(g.target), o)
	for _, a := range res.Apps {
		if a.Error != "" {
			a.Error, a.Err = integrations.Trouble(cmp.Or(a.Err, errors.New(a.Error))), nil
			item.Errors = append(item.Errors, a)
			continue
		}
		item.Files += a.Files
		item.Size += a.Size
	}
	switch {
	case err == nil:
	case integrations.IsNotManaged(err):
		if item.Files == 0 {
			item.State = "kept"
		}
	case item.Files > 0:
		// The recordings went and every app failed: Errors says which.
	default:
		return fail(err)
	}
	return item
}

func publishDeleteProgress(deps Deps) {
	b := deps.deletes
	b.mu.Lock()
	r := b.run
	ev := DeleteProgress{ID: r.ID, State: r.State, Titles: r.Titles, Done: r.Done, Files: r.Files, Size: r.Size}
	for _, it := range r.Items {
		if it.State == "deleting" {
			ev.Current = it.Title
		}
	}
	b.mu.Unlock()
	if deps.Bus != nil && (ev.State == "running" || ev.State == "stopping") {
		deps.Bus.Publish(events.Event{Type: DeleteProgressEvent, Data: ev, To: &events.Audience{Anywhere: true}})
	}
}
