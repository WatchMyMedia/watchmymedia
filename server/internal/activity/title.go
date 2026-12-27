package activity

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/probe"
)

// EpisodeNumber is where an episode stands in its show.
type EpisodeNumber struct {
	SeasonNumber  int64 `json:"seasonNumber"`
	EpisodeNumber int64 `json:"episodeNumber"`
}

// FurthestEpisode is how far someone has come in a show.
type FurthestEpisode struct {
	EpisodeNumber
	Place    int64 `json:"place" doc:"Which of the show's episodes it is, in order: 14 for the fourteenth of them (episodes)."`
	Finished bool  `json:"finished" doc:"They watched it to the end."`
}

// TitleWatcher is one person who has watched a title.
type TitleWatcher struct {
	User     UserRef          `json:"user" doc:"With id 0 for someone whose account is gone, by the name their plays kept."`
	Viewings int64            `json:"viewings" doc:"Their viewings in the history. 0 for someone it has none of, whom their own place or watched mark, or Plex, says watched it."`
	PlayedMs int64            `json:"playedMs" doc:"The time those took."`
	LastAt   *time.Time       `json:"lastAt,omitempty" required:"false" doc:"When they last watched it, as the title's own lastAt says it. Absent when only a watched mark says they did."`
	Finished bool             `json:"finished" doc:"They have watched it to the end: the movie, or every episode of the show the library has a file of, specials not counted."`
	Stopped  *StoppedAt       `json:"stopped,omitempty" required:"false" doc:"A movie they have not finished: where they stopped."`
	Furthest *FurthestEpisode `json:"furthest,omitempty" required:"false" doc:"A show: the last of its episodes, in order, that they have watched any of. Absent for someone who has watched only specials, or only marked episodes that are not listed here."`
	Episodes int64            `json:"episodes,omitempty" required:"false" doc:"A show: how many of its episodes they have finished, specials not counted."`
}

// StoppedAt is where in a file someone stopped.
type StoppedAt struct {
	PositionMs int64 `json:"positionMs"`
	DurationMs int64 `json:"durationMs" doc:"How long the whole of it is; 0 when not known."`
}

// TitleEpisode is one of a show's episodes, and who got to it.
type TitleEpisode struct {
	ID       int64  `json:"id,omitempty" required:"false" doc:"The episode's id. Absent when the library no longer lists it."`
	Number   int64  `json:"number"`
	Title    string `json:"title"`
	Gone     bool   `json:"gone,omitempty" required:"false" doc:"The library has no file of it, but someone has watched it."`
	People   int64  `json:"people" doc:"How many people have watched any of it, of the show's watchers."`
	Finished int64  `json:"finished" doc:"How many of them watched it to the end."`
	Viewings int64  `json:"viewings" doc:"Its viewings in the history."`
	Troubled int64  `json:"troubled" doc:"Of those, the ones that had trouble, as the history marks them."`
}

// TitleSeason is a season of a show: its episodes the library has a file of,
// or that someone has watched.
type TitleSeason struct {
	Number   int64          `json:"number" doc:"0 for specials."`
	Name     string         `json:"name,omitempty" required:"false"`
	Episodes []TitleEpisode `json:"episodes" nullable:"false"`
}

// TitleFile is one of a title's video files.
type TitleFile struct {
	ID         int64  `json:"id"`
	Name       string `json:"name" doc:"The file's name, without its folder."`
	Container  string `json:"container,omitempty" required:"false"`
	VideoCodec string `json:"videoCodec,omitempty" required:"false"`
	AudioCodec string `json:"audioCodec,omitempty" required:"false" doc:"Its first sound track's."`
	// The two below tell apart sound of one codec: DTS from DTS-HD.
	AudioProfile  string `json:"audioProfile,omitempty" required:"false" doc:"That track's profile, as ffprobe names it (DTS-HD MA, LC); absent when it has none."`
	AudioChannels int    `json:"audioChannels,omitempty" required:"false" doc:"That track's channels: 6 for 5.1. Absent when not known."`
	Width         int64  `json:"width,omitempty" required:"false"`
	Height        int64  `json:"height,omitempty" required:"false"`
	HDR           string `json:"hdr,omitempty" required:"false" doc:"Its kind of HDR, as the file's own page has it; absent without any."`
	DurationMs    int64  `json:"durationMs,omitempty" required:"false"`
	Bytes         int64  `json:"bytes"`
	// Episodes has more than one for a file that holds two episodes.
	Episodes []EpisodeNumber `json:"episodes,omitempty" required:"false" nullable:"false" doc:"A show's: the episodes it holds, in order."`
}

// TitleDevice is a device a title was converted for.
type TitleDevice struct {
	Device           Device  `json:"device"`
	User             UserRef `json:"user" doc:"Whose it is."`
	Viewings         int64   `json:"viewings" doc:"Its viewings of the title in the history."`
	SoundConverted   int64   `json:"soundConverted" doc:"Of those, the ones with only the sound converted."`
	PictureConverted int64   `json:"pictureConverted" doc:"Of those, the ones with the picture converted."`
	// Reason is absent only for plays that kept no reason.
	Reason *ConversionReason `json:"reason,omitempty" required:"false" doc:"The reason most of the converted ones had."`
}

// TitleDetail is a movie's or a show's own page, for all the time the
// history goes back.
type TitleDetail struct {
	LibraryTitle
	TitlePlays
	Troubled    int64          `json:"troubled" required:"false" doc:"Of viewings, the ones that had trouble, as the history marks them."`
	Gone        bool           `json:"gone,omitempty" required:"false" doc:"The library has no file of it now: it is gone, or still listed with none of its files found, as when a drive is off. What is here is from the history."`
	Watchers    []TitleWatcher `json:"watchers" nullable:"false" doc:"Everyone who has watched it, who did last first, and last those only a watched mark says did. Someone whose history isn't recorded is named only for viewings the history has from before."`
	Seasons     []TitleSeason  `json:"seasons" nullable:"false" doc:"A show's seasons that have an episode to list, in order, with specials last. Empty for a movie."`
	Conversions Conversions    `json:"conversions" doc:"Why its viewings had their sound or picture converted, and what each reason mostly came from, as the statistics' cards have it for a period."`
	Devices     []TitleDevice  `json:"devices" nullable:"false" doc:"The devices it was converted for, the most converted viewings first. One that is gone is not listed."`
	Files       []TitleFile    `json:"files" nullable:"false" doc:"Its files (fileCount), a show's in the order of its episodes, a movie's largest first."`
	TitleKept
}

// Title is a movie's or a show's own page: sql.ErrNoRows for one that
// neither the library nor the history has.
func (t *Tracker) Title(ctx context.Context, kind string, id int64) (TitleDetail, error) {
	d := TitleDetail{Kind: kind, ID: id, Watchers: []TitleWatcher{}, Seasons: []TitleSeason{}, Conversions: Conversions{Reasons: []ConversionReason{}},
		Devices: []TitleDevice{}, Files: []TitleFile{}}
	if t.db == nil {
		return d, sql.ErrNoRows
	}
	page := titlePage{t: t, d: &d, show: kind == "show", watchers: map[watcher]*titleWatcher{}, devices: map[int64]*titleDevice{},
		byID: map[int64]*titleEpisode{}, byNumber: map[EpisodeNumber]*titleEpisode{}}
	for _, read := range []func(context.Context) error{page.library, page.history, page.states, page.plex, page.finish} {
		if err := read(ctx); err != nil {
			return d, err
		}
	}
	return d, nil
}

// titlePage is a title's page being put together: what the library has of
// it, then each viewing, then what else says somebody watched it.
type titlePage struct {
	t    *Tracker
	d    *TitleDetail
	show bool
	// listed is set for a title the library lists, with a file or not.
	listed bool
	// items are what people's watch states of it are of: the movie, or the
	// show's episodes.
	items    []int64
	all      known
	watchers map[watcher]*titleWatcher
	devices  map[int64]*titleDevice
	why      reasonCount
	episodes []*titleEpisode
	byID     map[int64]*titleEpisode
	byNumber map[EpisodeNumber]*titleEpisode
}

// titleWatcher is one person's part in a title.
type titleWatcher struct {
	TitleWatcher
	known
	// stopped is where they last stopped, and when that was.
	stopped   StoppedAt
	stoppedAt string
	// got are the episodes they have watched any of, and whether to the end.
	got map[*titleEpisode]bool
}

type titleDevice struct {
	TitleDevice
	why reasonCount
}

// titleEpisode is an episode being put together. One is on the page when the
// library has a file of it, or somebody watched it. A watched mark alone
// doesn't put it there: marking a show watched marks what aired, and that
// may be seasons the library never had.
type titleEpisode struct {
	TitleEpisode
	at            EpisodeNumber
	seasonName    string
	file, watched bool
	// place is which of the show's episodes it is, 0 for a special.
	place int64
}

func (p *titlePage) addEpisode(e *titleEpisode) *titleEpisode {
	e.Number = e.at.EpisodeNumber
	p.episodes, p.byNumber[e.at] = append(p.episodes, e), e
	if e.ID != 0 {
		p.byID[e.ID] = e
	}
	return e
}

func (p *titlePage) watcher(who watcher, name string) *titleWatcher {
	w := p.watchers[who]
	if w == nil {
		w = &titleWatcher{User: UserRef{ID: who.id, Name: name}, got: map[*titleEpisode]bool{}}
		p.watchers[who] = w
	}
	return w
}

// library reads the title and its files, and a show's episodes.
func (p *titlePage) library(ctx context.Context) error {
	from := "movies"
	if p.show {
		from = "shows"
	} else {
		p.items = []int64{p.d.ID}
	}
	err := p.t.db.QueryRowContext(ctx, `
		SELECT m.title, COALESCE(m.year, 0), COALESCE(m.poster_path, ''), l.id, l.name
		FROM `+from+` m CROSS JOIN libraries l ON l.id = m.library_id WHERE m.id = ?`, p.d.ID).
		Scan(&p.d.Title, &p.d.Year, &p.d.PosterPath, &p.d.LibraryID, &p.d.Library)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	p.listed = err == nil
	if err != nil {
		return err
	}
	const file = `f.id, f.path, COALESCE(f.container, ''), COALESCE(f.video_codec, ''), COALESCE(f.audio_codec, ''), COALESCE(f.width, 0), COALESCE(f.height, 0),
		f.hdr, COALESCE(f.duration_ms, 0), f.size, COALESCE(f.probe, ''), ` + filePlay + ` IS NOT NULL`
	scan := func(rows *sql.Rows, f *TitleFile, more ...any) error {
		var path, probed string
		var played bool
		err := rows.Scan(append(more, &f.ID, &path, &f.Container, &f.VideoCodec, &f.AudioCodec, &f.Width, &f.Height, &f.HDR, &f.DurationMs, &f.Bytes, &probed, &played)...)
		f.Name, p.all.filed = filepath.Base(path), p.all.filed || played
		// The first track's, whose codec the row has too.
		if info, bad := probe.Parse(probed); bad == nil && len(info.Audio) > 0 {
			f.AudioProfile, f.AudioChannels = info.Audio[0].Profile, info.Audio[0].Channels
		}
		return err
	}
	if !p.show {
		files, err := readAll(ctx, p.t.db, func(rows *sql.Rows, f *TitleFile) error { return scan(rows, f) }, `
			SELECT `+file+` FROM media_files f INDEXED BY media_files_movie_idx
			WHERE f.movie_id = ? AND f.status = 'present' AND f.extra_kind IS NULL ORDER BY f.size DESC, f.id`, p.d.ID)
		p.d.Files = append(p.d.Files, files...)
		return err
	}
	episodes, err := readAll(ctx, p.t.db, func(rows *sql.Rows, e *titleEpisode) error {
		return rows.Scan(&e.ID, &e.at.SeasonNumber, &e.seasonName, &e.at.EpisodeNumber, &e.Title)
	}, `
		SELECT e.id, se.number, se.name, e.number, e.title FROM seasons se CROSS JOIN episodes e ON e.season_id = se.id
		WHERE se.show_id = ? ORDER BY se.number, e.number`, p.d.ID)
	if err != nil {
		return err
	}
	for i := range episodes {
		p.items = append(p.items, p.addEpisode(&episodes[i]).ID)
	}
	type held struct {
		TitleFile
		episode int64
	}
	files, err := readAll(ctx, p.t.db, func(rows *sql.Rows, h *held) error { return scan(rows, &h.TitleFile, &h.episode) }, `
		SELECT e.id, `+file+` FROM seasons se CROSS JOIN episodes e ON e.season_id = se.id
			CROSS JOIN episode_files ef ON ef.episode_id = e.id CROSS JOIN media_files f ON f.id = ef.media_file_id
		WHERE se.show_id = ? AND f.status = 'present' ORDER BY se.number = 0, se.number, e.number, f.size DESC, f.id`, p.d.ID)
	at := map[int64]int{} // a file that holds two episodes comes twice
	for _, h := range files {
		e := p.byID[h.episode]
		if e == nil { // added since
			continue
		}
		e.file = true
		i, had := at[h.ID]
		if !had {
			i, at[h.ID] = len(p.d.Files), len(p.d.Files)
			p.d.Files = append(p.d.Files, h.TitleFile)
		}
		p.d.Files[i].Episodes = append(p.d.Files[i].Episodes, e.at)
	}
	return err
}

// history adds every viewing there is.
func (p *titlePage) history(ctx context.Context) error {
	newest := ""
	err := p.t.titleViewings(ctx, p.show, []int64{p.d.ID}, "", func(v *titleViewing) {
		if !p.listed && v.started > newest {
			newest = v.started
			if p.d.Title, p.d.Year, p.d.PosterPath = v.name, v.year, v.poster; p.show {
				p.d.Title = v.show
			}
		}
		p.d.viewing(v.mode, v.finished)
		p.d.PlayedMs += v.playedMs
		if v.hadTrouble {
			p.d.Troubled++
		}
		p.all.viewed = max(p.all.viewed, v.started)
		w := p.watcher(watcherOf(v.user, v.userName), v.userName)
		w.Viewings++
		w.PlayedMs += v.playedMs
		w.viewed, w.finished = max(w.viewed, v.started), w.finished || v.finished
		w.stop(v.stopped, v.started)
		if e := p.episodeOf(v); e != nil {
			e.watched = true
			e.Viewings++
			if v.hadTrouble {
				e.Troubled++
			}
			w.got[e] = w.got[e] || v.finished
		}
		device := &titleDevice{}
		if v.device.Valid {
			if had := p.devices[v.device.Int64]; had != nil {
				device = had
			}
			p.devices[v.device.Int64] = device
		}
		device.Viewings++
		switch sent(v.mode) {
		case "original":
			return
		case "audio":
			device.SoundConverted++
		default:
			device.PictureConverted++
		}
		device.why.add(&v.convertedPlay)
		p.why.add(&v.convertedPlay)
	})
	if err == nil && !p.listed && p.d.Viewings == 0 {
		return sql.ErrNoRows
	}
	return err
}

// episodeOf is the episode a viewing is of: the library's by its id, or by
// its number for one matched afresh since, or one the library doesn't have.
func (p *titlePage) episodeOf(v *titleViewing) *titleEpisode {
	if !p.show {
		return nil
	}
	if e := p.byID[v.episode]; e != nil {
		return e
	}
	if !v.season.Valid || !v.number.Valid {
		return nil
	}
	at := EpisodeNumber{SeasonNumber: v.season.Int64, EpisodeNumber: v.number.Int64}
	if e := p.byNumber[at]; e != nil {
		return e
	}
	return p.addEpisode(&titleEpisode{Title: v.name, at: at})
}

func (w *titleWatcher) stop(where StoppedAt, at string) {
	if at > w.stoppedAt {
		w.stopped, w.stoppedAt = where, at
	}
}

// itemType is what the title's watch states and Plex's viewings are of.
func (p *titlePage) itemType() string {
	if p.show {
		return "episode"
	}
	return "movie"
}

// states adds what people's own places and watched marks say.
func (p *titlePage) states(ctx context.Context) error {
	rows, err := p.t.db.QueryContext(ctx, `
		SELECT w.user_id, u.name, u.record_history = 1, w.item_id, w.media_file_id IS NOT NULL, w.completed, w.position_ms, w.duration_ms, w.updated_at
		FROM json_each(?) j CROSS JOIN watch_state w INDEXED BY watch_state_item_idx ON w.item_type = ? AND w.item_id = j.value
		CROSS JOIN users u ON u.id = w.user_id WHERE `+watchedState, jsonText(p.items), p.itemType(), p.t.Config().MinPlay.Milliseconds())
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			user                        UserRef
			item                        int64
			recorded, played, completed bool
			where                       StoppedAt
			at                          string
		)
		if err := rows.Scan(&user.ID, &user.Name, &recorded, &item, &played, &completed, &where.PositionMs, &where.DurationMs, &at); err != nil {
			return err
		}
		p.all.state(played, recorded, completed, at)
		if !recorded {
			continue
		}
		w := p.watcher(watcher{id: user.ID}, user.Name)
		w.state(played, recorded, completed, at)
		if !completed {
			w.stop(where, at)
		}
		if e := p.byID[item]; p.show && e != nil {
			e.watched = e.watched || played
			w.got[e] = w.got[e] || completed
		}
	}
	return rows.Err()
}

// plex adds the viewings brought from Plex.
func (p *titlePage) plex(ctx context.Context) error {
	rows, err := p.t.db.QueryContext(ctx, `
		SELECT v.user_id, u.name, v.item_id, MAX(v.viewed_at)
		FROM json_each(?) j CROSS JOIN plex_history_events v INDEXED BY plex_history_item_idx ON v.item_type = ? AND v.item_id = j.value
		CROSS JOIN users u ON u.id = v.user_id GROUP BY v.user_id, v.item_id`, jsonText(p.items), p.itemType())
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var user UserRef
		var item int64
		var at string
		if err := rows.Scan(&user.ID, &user.Name, &item, &at); err != nil {
			return err
		}
		p.all.plex(at)
		w := p.watcher(watcher{id: user.ID}, user.Name)
		w.plex(at)
		if e := p.byID[item]; p.show && e != nil {
			e.watched, w.got[e] = true, true
		}
	}
	return rows.Err()
}

// finish puts the page together from what was read.
func (p *titlePage) finish(ctx context.Context) error {
	d := p.d
	d.FileCount = int64(len(d.Files))
	for _, f := range d.Files {
		d.Bytes += f.Bytes
	}
	d.Gone = d.FileCount == 0
	p.placeEpisodes()
	for _, w := range p.watchers {
		p.finishWatcher(w)
	}
	watchers := slices.SortedFunc(maps.Values(p.watchers), func(a, b *titleWatcher) int {
		return cmp.Or(strings.Compare(b.last(), a.last()), strings.Compare(a.User.Name, b.User.Name), cmp.Compare(a.User.ID, b.User.ID))
	})
	for _, w := range watchers {
		d.Watchers = append(d.Watchers, w.TitleWatcher)
	}
	d.People, d.LastAt, d.EverWatched = int64(len(watchers)), p.all.lastAt(), p.all.ever()
	for _, e := range p.episodes {
		if n := len(d.Seasons); n == 0 || d.Seasons[n-1].Number != e.at.SeasonNumber {
			d.Seasons = append(d.Seasons, TitleSeason{Number: e.at.SeasonNumber, Name: e.seasonName, Episodes: []TitleEpisode{}})
		}
		season := &d.Seasons[len(d.Seasons)-1]
		season.Name = cmp.Or(season.Name, e.seasonName)
		season.Episodes = append(season.Episodes, e.TitleEpisode)
	}
	d.Conversions = p.why.done()
	if err := p.t.sources(ctx, d.Conversions.reasons()); err != nil {
		return err
	}
	if err := p.finishDevices(ctx); err != nil {
		return err
	}
	var err error
	d.KeptFrom = p.t.keptFrom(0)
	d.KnownFrom, err = p.t.knownFrom(ctx)
	return err
}

// placeEpisodes keeps the episodes the page has, in order with specials
// last, and numbers those that are not specials.
func (p *titlePage) placeEpisodes() {
	p.episodes = slices.DeleteFunc(p.episodes, func(e *titleEpisode) bool { return !e.file && !e.watched })
	special := func(e *titleEpisode) int64 { return db.BoolInt(e.at.SeasonNumber == 0) }
	slices.SortFunc(p.episodes, func(a, b *titleEpisode) int {
		return cmp.Or(cmp.Compare(special(a), special(b)), cmp.Compare(a.at.SeasonNumber, b.at.SeasonNumber), cmp.Compare(a.Number, b.Number))
	})
	for _, e := range p.episodes {
		e.Gone = !e.file
		if e.at.SeasonNumber != 0 {
			p.d.Episodes++
			e.place = p.d.Episodes
		}
	}
}

// finishWatcher says how far one person has come, and counts them at each
// episode they got to.
func (p *titlePage) finishWatcher(w *titleWatcher) {
	w.LastAt = w.lastAt()
	if !p.show {
		if w.Finished = w.finished; !w.Finished && w.stopped.PositionMs > 0 {
			w.Stopped = &w.stopped
		}
		return
	}
	all := true
	for _, e := range p.episodes {
		finished, got := w.got[e]
		if got {
			e.People++
		}
		if finished {
			e.Finished++
		}
		if e.place == 0 {
			continue
		}
		if got {
			w.Furthest = &FurthestEpisode{EpisodeNumber: e.at, Place: e.place, Finished: finished}
		}
		if finished {
			w.Episodes++
		} else if e.file || p.d.Gone {
			all = false
		}
	}
	w.Finished = all && w.Episodes > 0
}

// finishDevices names the devices the title was converted for.
func (p *titlePage) finishDevices(ctx context.Context) error {
	converted := map[int64]*tally{}
	for id, d := range p.devices {
		if d.SoundConverted+d.PictureConverted > 0 {
			converted[id] = &tally{}
		}
	}
	named, err := p.t.deviceParts(ctx, converted)
	if err != nil {
		return err
	}
	for _, part := range named {
		d := p.devices[part.Device.ID]
		d.Device, d.User = *part.Device, *part.User
		if why := d.why.done(); len(why.Reasons) > 0 {
			why.forget()
			d.Reason = &why.Reasons[0]
		}
		p.d.Devices = append(p.d.Devices, d.TitleDevice)
	}
	slices.SortFunc(p.d.Devices, func(a, b TitleDevice) int {
		return cmp.Or(cmp.Compare(b.SoundConverted+b.PictureConverted, a.SoundConverted+a.PictureConverted), cmp.Compare(b.Viewings, a.Viewings), cmp.Compare(a.Device.ID, b.Device.ID))
	})
	p.d.Devices = p.d.Devices[:min(len(p.d.Devices), partsShown)]
	return nil
}
