package plexsync

import (
	"context"
	"strconv"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/plex"
	"watchmymedia/server/internal/watchstate"
)

// The index from local items to Plex items, for sending: the import's own
// matcher run on the owner's read of each linked Plex library, so both
// directions agree on which item is which. Rating keys belong to the Plex
// server, not to a person, so one index serves everyone. An import run
// rebuilds the libraries it reads as the owner; the send worker reads the
// rest itself, at most once an hour and only while marks wait.

// Kinds of index entry. Only exact entries are marked; the others say why
// an item isn't.
const (
	indexExact   = "exact"   // the import's match
	indexEdition = "edition" // a Plex edition of the movie: left out
	indexDoubt   = "doubt"   // the IDs or numbers point here, but the import wouldn't trust them
)

// indexMaxAge is how old a library's read may be before the send worker
// reads it again; indexRetry is how soon it tries again after a read that
// failed, or after Plex said a matched item is gone.
const (
	indexMaxAge = time.Hour
	indexRetry  = 10 * time.Minute
)

type indexEntry struct {
	ratingKey   int64
	itemType    string
	itemID      int64
	match       string
	fingerprint string
}

// indexItems matches every item of one Plex library to the local library
// it is linked to and lists the local items each points to.
func (m *matcher) indexItems(ctx context.Context, libraryID int64, items []plex.Item) ([]indexEntry, error) {
	var out []indexEntry
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key, err := strconv.ParseInt(item.RatingKey, 10, 64)
		if err != nil || key <= 0 {
			continue
		}
		fp := itemFingerprint(item)
		f, err := m.match(ctx, libraryID, item)
		if err != nil {
			return nil, err
		}
		if f.category == "matched" {
			out = append(out, indexEntry{key, f.target.ItemType, f.target.ItemID, indexExact, fp})
			continue
		}
		if item.Type == "movie" && item.EditionTitle != "" {
			plain := item
			plain.EditionTitle = ""
			g, err := m.movie(ctx, libraryID, plain)
			if err != nil {
				return nil, err
			}
			if g.category == "matched" {
				out = append(out, indexEntry{key, watchstate.Movie, g.target.ItemID, indexEdition, fp})
				continue
			}
		}
		ids, itemType, err := m.candidates(ctx, libraryID, item)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			out = append(out, indexEntry{key, itemType, id, indexDoubt, fp})
		}
	}
	return out, nil
}

// candidates are the local items an item's IDs or numbers point to when
// the matcher wouldn't trust any of them: for a movie, those with its TMDB
// or IMDb ID; for an episode, its show's episode with the same numbers,
// whatever order Plex numbers the show in.
func (m *matcher) candidates(ctx context.Context, libraryID int64, item plex.Item) ([]int64, string, error) {
	seen := map[int64]bool{}
	var out []int64
	add := func(id int64) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if item.Type == "episode" {
		if item.SeasonNumber == nil || item.EpisodeNumber == nil {
			return nil, watchstate.Episode, nil
		}
		show, err := m.show(ctx, item.GrandparentRatingKey)
		if err != nil || show.tmdb == 0 {
			return nil, watchstate.Episode, err
		}
		rows, err := m.q.MatchEpisode(ctx, db.MatchEpisodeParams{LibraryID: libraryID, TmdbID: show.tmdb, Season: *item.SeasonNumber, Episode: *item.EpisodeNumber})
		if err != nil {
			return nil, watchstate.Episode, err
		}
		for _, r := range rows {
			add(r.ID)
		}
		return out, watchstate.Episode, nil
	}
	ids := item.ExternalIDs
	if tmdb, err := strconv.ParseInt(ids.TMDB, 10, 64); err == nil {
		rows, err := m.q.MatchMovieByTMDB(ctx, db.MatchMovieByTMDBParams{LibraryID: libraryID, TmdbID: tmdb})
		if err != nil {
			return nil, watchstate.Movie, err
		}
		for _, id := range rows {
			add(id)
		}
	}
	if ids.IMDb != "" {
		rows, err := m.q.MatchMoviesByIMDb(ctx, db.MatchMoviesByIMDbParams{LibraryID: libraryID, ImdbID: &ids.IMDb})
		if err != nil {
			return nil, watchstate.Movie, err
		}
		for _, r := range rows {
			add(r.ID)
		}
	}
	return out, watchstate.Movie, nil
}

// saveIndex replaces one library's entries with what a read found, under
// the source epoch the read was made in. Matching is done before, so the
// write lock is held only for the writes, and only what changed is
// written. A rebaseline since the read leaves the index as it is.
func (s *Service) saveIndex(ctx context.Context, connection int64, epoch string, section plex.LibrarySection, libraryID int64, entries []indexEntry) error {
	sectionID, err := strconv.ParseInt(section.ID, 10, 64)
	if err != nil {
		return err
	}
	type key struct {
		rating   int64
		itemType string
		item     int64
	}
	fresh := make(map[key]indexEntry, len(entries))
	for _, e := range entries {
		fresh[key{e.ratingKey, e.itemType, e.itemID}] = e
	}
	return s.q.Transaction(ctx, func(q *db.Queries) error {
		c, err := q.GetPlexConnection(ctx, connection)
		if err != nil {
			return err
		}
		if c.SourceEpoch != epoch {
			return nil
		}
		old, err := q.ListPlexIndexSection(ctx, db.ListPlexIndexSectionParams{ConnectionID: connection, SectionID: sectionID})
		if err != nil {
			return err
		}
		for _, o := range old {
			k := key{o.RatingKey, o.ItemType, o.ItemID}
			e, ok := fresh[k]
			if !ok {
				if err := q.DeletePlexIndexEntry(ctx, db.DeletePlexIndexEntryParams{ConnectionID: connection, SectionID: sectionID, RatingKey: o.RatingKey, ItemType: o.ItemType, ItemID: o.ItemID}); err != nil {
					return err
				}
				continue
			}
			if o.SourceEpoch == epoch && o.LibraryID == libraryID && o.Match == e.match && o.Fingerprint == e.fingerprint {
				delete(fresh, k)
			}
		}
		for _, e := range fresh {
			if err := q.UpsertPlexIndexEntry(ctx, db.UpsertPlexIndexEntryParams{ConnectionID: connection, SourceEpoch: epoch, SectionID: sectionID, RatingKey: e.ratingKey,
				LibraryID: libraryID, ItemType: e.itemType, ItemID: e.itemID, Match: e.match, Fingerprint: e.fingerprint}); err != nil {
				return err
			}
		}
		return q.SavePlexIndexSection(ctx, db.SavePlexIndexSectionParams{ConnectionID: connection, SectionID: sectionID, SectionUuid: section.UUID,
			LibraryID: libraryID, SourceEpoch: epoch, ReadAt: stamp(s.now())})
	})
}

// indexRead is an owner's read of a linked library that an import run
// made, kept to index it.
type indexRead struct {
	section   plex.LibrarySection
	libraryID int64
	items     []plex.Item
}

// indexCapture collects an import run's owner reads while anyone on the
// connection sends, with the run's matcher, whose show lookups it reuses.
type indexCapture struct {
	m     *matcher
	reads []indexRead
}

// indexRun indexes the libraries an import run read as the owner. A
// failure is logged and leaves the rest to the send worker: the import
// goes on either way.
func (s *Service) indexRun(ctx context.Context, c db.PlexConnection, capture *indexCapture) {
	if capture == nil || capture.m == nil {
		return
	}
	for _, r := range capture.reads {
		entries, err := capture.m.indexItems(ctx, r.libraryID, r.items)
		if err == nil {
			err = s.saveIndex(ctx, c.ID, c.SourceEpoch, r.section, r.libraryID, entries)
		}
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("plex: indexing a library for sending failed", "reason", reasonCode(err))
			}
			return
		}
		s.noteIndexRead(c.ID, r.section.ID)
	}
}

// staleIndex lists the linked libraries whose index can't be used as it
// is: never read, linked again since (another section or local library),
// read before a rebaseline, or read more than an hour ago.
func (s *Service) staleIndex(ctx context.Context, c db.PlexConnection, libs []db.ListPlexLibraryLinksRow) ([]db.ListPlexLibraryLinksRow, error) {
	read, err := s.q.ListPlexIndexSections(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	bySection := make(map[int64]db.PlexItemIndexSection, len(read))
	for _, r := range read {
		bySection[r.SectionID] = r
	}
	var out []db.ListPlexLibraryLinksRow
	for _, l := range libs {
		r, ok := bySection[l.SectionID]
		if !ok || !usableIndex(r, l, c.SourceEpoch) || s.now().Sub(db.ParseTime(r.ReadAt)) > indexMaxAge {
			out = append(out, l)
		}
	}
	return out, nil
}

// usableIndex says whether a library's last read still describes the link.
func usableIndex(r db.PlexItemIndexSection, l db.ListPlexLibraryLinksRow, epoch string) bool {
	return r.SectionUuid == l.SectionUuid && r.LibraryID == l.LibraryID && r.SourceEpoch == epoch
}

// noteIndexRead and mayReadIndex keep the worker's reads of a library at
// most one per indexRetry, whatever their outcome; staleIndex keeps them
// to once an hour while the index is fresh.
func (s *Service) noteIndexRead(connection int64, section string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indexReads == nil {
		s.indexReads = map[string]time.Time{}
	}
	s.indexReads[strconv.FormatInt(connection, 10)+":"+section] = s.now()
}

func (s *Service) mayReadIndex(connection int64, section string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.indexReads[strconv.FormatInt(connection, 10)+":"+section]
	return !ok || s.now().Sub(last) >= indexRetry
}

// readIndex reads linked libraries as the owner and indexes them, and
// says which it read: one read in the last indexRetry is left as it is. A
// library Plex no longer has as linked (another UUID or type) is left
// unindexed, so its marks wait and then count as Couldn't send, as a
// changed link does for the import.
func (s *Service) readIndex(ctx context.Context, o *owner, m *matcher, libs []db.ListPlexLibraryLinksRow) ([]int64, error) {
	var read []int64
	sections := make(map[string]plex.LibrarySection, len(o.sections))
	for _, sec := range o.sections {
		sections[sec.ID] = sec
	}
	for _, l := range libs {
		id := strconv.FormatInt(l.SectionID, 10)
		if !s.mayReadIndex(o.conn.ID, id) {
			continue
		}
		s.noteIndexRead(o.conn.ID, id)
		read = append(read, l.SectionID)
		sec, ok := sections[id]
		if !ok || sec.UUID != l.SectionUuid || localType(sec.Type) != l.LibraryType {
			continue
		}
		snap, err := o.pms.Snapshot(ctx, sec, sectionPaging)
		if err != nil {
			return read, err
		}
		entries, err := m.indexItems(ctx, l.LibraryID, snap.Items)
		if err != nil {
			return read, err
		}
		if err := s.saveIndex(ctx, o.conn.ID, o.conn.SourceEpoch, sec, l.LibraryID, entries); err != nil {
			return read, err
		}
	}
	return read, nil
}
