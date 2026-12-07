package plexsync

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/plex"
	"watchmymedia/server/internal/watchstate"
)

// Checking earlier marks: what people watched here before sending was on
// is never sent by itself. An admin checks what would be sent, sees the
// counts and examples, and Send queues exactly what the check found. A
// check runs in the background, is held 15 minutes, belongs to the admin's
// session and is used once, as previews are.

// PlexSendCheckStart says whose earlier marks to check.
type PlexSendCheckStart struct {
	UserIDs []int64 `json:"userIds" maxItems:"200" nullable:"false" doc:"Linked people with sending on; empty for all of them."`
}

// PlexSendCheck is a check of earlier marks.
type PlexSendCheck struct {
	ID         string                `json:"id"`
	Status     string                `json:"status" enum:"running,complete,failed,stale,sent" doc:"stale: the links or the switches changed since; start another. sent: Send used it."`
	Reason     string                `json:"reason,omitempty" doc:"Why it failed, as a reason code."`
	Generation int64                 `json:"generation" doc:"The links' generation it was made from."`
	StartedAt  time.Time             `json:"startedAt"`
	FinishedAt *time.Time            `json:"finishedAt,omitempty"`
	ExpiresAt  *time.Time            `json:"expiresAt,omitempty" doc:"Send refuses it from then on."`
	People     []PlexSendCheckPerson `json:"people" nullable:"false" doc:"One per person checked, once complete."`
}

// PlexSendCheckPerson is one person's earlier marks.
type PlexSendCheckPerson struct {
	UserID     int64                  `json:"userId"`
	UserName   string                 `json:"userName"`
	PlexUserID int64                  `json:"plexUserId"`
	Status     string                 `json:"status" enum:"complete,incomplete,failed" doc:"incomplete: some linked libraries couldn't be read, and their marks are left out. failed: nothing could be read for this person."`
	Reason     string                 `json:"reason" doc:"Why it isn't complete, as a reason code; empty when it is."`
	Counts     PlexSendCheckCounts    `json:"counts"`
	Examples   []PlexSendCheckExample `json:"examples" nullable:"false" doc:"Up to five of each category."`
}

// PlexSendCheckCounts sort a person's watched movies and episodes in the
// linked libraries.
type PlexSendCheckCounts struct {
	WillSend         int64 `json:"willSend" doc:"Marked watched here, matched on Plex and unwatched there: Send marks them played."`
	AlreadyWatched   int64 `json:"alreadyWatched" doc:"Plex shows them watched already."`
	NotOnPlex        int64 `json:"notOnPlex" doc:"No item in a linked Plex library matches them."`
	NeedsCloserMatch int64 `json:"needsCloserMatch" doc:"Only Plex editions, or items the import wouldn't trust, match them."`
	NoAccess         int64 `json:"noAccess" doc:"The matching Plex library isn't one this person can see in Plex."`
	FromPlex         int64 `json:"fromPlex" doc:"Marks the Plex import brought here: never sent back."`
}

// PlexSendCheckExample is one item in a category. Titles are this server's.
type PlexSendCheckExample struct {
	Category string `json:"category" enum:"willSend,alreadyWatched,notOnPlex,needsCloserMatch,noAccess,fromPlex"`
	ItemType string `json:"itemType" enum:"movie,episode"`
	ItemID   int64  `json:"itemId"`
	Title    string `json:"title"`
	Show     string `json:"show" doc:"The episode's show; empty for a movie."`
	Season   int64  `json:"season"`
	Episode  int64  `json:"episode"`
}

// sendCheck is a check in memory: what it found, whose it is, and the
// marks Send would queue.
type sendCheck struct {
	cancel    context.CancelFunc
	result    PlexSendCheck
	done      chan struct{}
	requester Requester
	switches  string
	marks     []checkedMark
}

type checkedMark struct {
	userID, plexUserID int64
	itemType           string
	itemID, revision   int64
}

// sendSwitches sums up who sends on a connection: a check made before a
// switch changed is stale.
func (s *Service) sendSwitches(ctx context.Context, id int64) (string, error) {
	links, err := s.q.ListPlexSendLinks(ctx, id)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, l := range links {
		if l.SendWatched == 1 && l.TurnedOff == 0 {
			b.WriteString(strconv.FormatInt(l.UserID, 10) + ":" + strconv.FormatInt(l.PlexUserID, 10) + ";")
		}
	}
	return b.String(), nil
}

// StartSendCheck checks the earlier marks of linked people with sending on,
// in the background; GetSendCheck reads it. One runs per connection at a
// time.
func (s *Service) StartSendCheck(ctx context.Context, id int64, who Requester, in PlexSendCheckStart) (PlexSendCheck, error) {
	c, err := s.connection(ctx, id)
	if err != nil {
		return PlexSendCheck{}, err
	}
	if reason := sendHold(s.connectionStatus(ctx, c), c.Problem); reason != "" {
		return PlexSendCheck{}, fail(Conflict, reason)
	}
	links, err := s.q.ListPlexSendLinks(ctx, id)
	if err != nil {
		return PlexSendCheck{}, err
	}
	var people []db.ListPlexSendLinksRow
	for _, l := range links {
		if l.SendWatched == 1 && l.TurnedOff == 0 && (len(in.UserIDs) == 0 || slices.Contains(in.UserIDs, l.UserID)) {
			people = append(people, l)
		}
	}
	for _, u := range in.UserIDs {
		if !slices.ContainsFunc(people, func(l db.ListPlexSendLinksRow) bool { return l.UserID == u }) {
			return PlexSendCheck{}, fail(Invalid, "user_not_sending")
		}
	}
	if len(people) == 0 {
		return PlexSendCheck{}, fail(Conflict, "nobody_sending")
	}
	switches, err := s.sendSwitches(ctx, id)
	if err != nil {
		return PlexSendCheck{}, err
	}
	cid, err := randomHex(16)
	if err != nil {
		return PlexSendCheck{}, err
	}
	s.mu.Lock()
	if s.closing || s.base.Err() != nil {
		s.mu.Unlock()
		return PlexSendCheck{}, fail(Conflict, "server_stopping")
	}
	if p := s.sendChecks[id]; p != nil && p.result.Status == "running" {
		s.mu.Unlock()
		return PlexSendCheck{}, fail(Conflict, "check_running")
	}
	run, cancel := context.WithTimeout(s.base, previewTimeout)
	p := &sendCheck{cancel: cancel, done: make(chan struct{}), requester: who, switches: switches,
		result: PlexSendCheck{ID: cid, Status: "running", Generation: c.Generation, StartedAt: s.now(), People: []PlexSendCheckPerson{}}}
	s.sendChecks[id] = p
	s.work.Add(1)
	started := p.result
	s.mu.Unlock()
	go func() {
		defer s.work.Done()
		defer close(p.done)
		defer cancel()
		result, marks, err := s.runSendCheck(run, c, people)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.sendChecks[id] != p {
			return
		}
		done := s.now()
		expires := done.Add(previewTTL)
		p.result.FinishedAt, p.result.ExpiresAt = &done, &expires
		if err != nil {
			p.result.Status, p.result.Reason = "failed", reasonCode(err)
			s.log.Info("plex: send check failed", "connection", id, "reason", p.result.Reason)
			return
		}
		p.result.Status, p.result.People, p.marks = "complete", result, marks
	}()
	return started, nil
}

// GetSendCheck reads a check. One made before the links or the switches
// changed is stale; one past its time is gone.
func (s *Service) GetSendCheck(ctx context.Context, id int64, checkID string) (PlexSendCheck, error) {
	c, err := s.connection(ctx, id)
	if err != nil {
		return PlexSendCheck{}, err
	}
	switches, err := s.sendSwitches(ctx, id)
	if err != nil {
		return PlexSendCheck{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.sendChecks[id]
	if p == nil || p.result.ID != checkID {
		return PlexSendCheck{}, fail(NotFound, "check_not_found")
	}
	if p.result.ExpiresAt != nil && !p.result.ExpiresAt.After(s.now()) {
		delete(s.sendChecks, id)
		return PlexSendCheck{}, fail(NotFound, "check_not_found")
	}
	if p.result.Status != "sent" && (p.result.Generation != c.Generation || p.switches != switches) {
		p.cancel()
		p.marks = nil
		p.result = PlexSendCheck{ID: p.result.ID, Status: "stale", Generation: p.result.Generation, StartedAt: p.result.StartedAt,
			FinishedAt: p.result.FinishedAt, ExpiresAt: p.result.ExpiresAt, People: []PlexSendCheckPerson{}}
	}
	return p.result, nil
}

// SendChecked queues what a complete check found, once, for the admin
// session that made it. Each mark is checked again when it is sent: one
// unwatched since, or whose sending was turned off, is dropped then.
func (s *Service) SendChecked(ctx context.Context, id int64, who Requester, checkID string) (PlexSendQueued, error) {
	c, err := s.connection(ctx, id)
	if err != nil {
		return PlexSendQueued{}, err
	}
	switches, err := s.sendSwitches(ctx, id)
	if err != nil {
		return PlexSendQueued{}, err
	}
	s.mu.Lock()
	p := s.sendChecks[id]
	if p == nil || p.result.ID != checkID || p.result.Status != "complete" || p.result.ExpiresAt == nil || !p.result.ExpiresAt.After(s.now()) {
		s.mu.Unlock()
		return PlexSendQueued{}, fail(Conflict, "check_not_ready")
	}
	if who.UserID <= 0 || who.Session == "" || p.requester != who {
		s.mu.Unlock()
		return PlexSendQueued{}, fail(Conflict, "check_session_changed")
	}
	if p.result.Generation != c.Generation || p.switches != switches {
		s.mu.Unlock()
		return PlexSendQueued{}, fail(Conflict, "stale_check")
	}
	marks := p.marks
	p.result.Status, p.marks = "sent", nil
	s.mu.Unlock()
	now := stamp(s.now())
	var queued int64
	err = s.q.Transaction(ctx, func(q *db.Queries) error {
		queued = 0
		for _, m := range marks {
			n, err := q.InsertPlexSendNow(ctx, db.InsertPlexSendNowParams{ConnectionID: id, UserID: m.userID, PlexUserID: m.plexUserID,
				ItemType: m.itemType, ItemID: m.itemID, Revision: m.revision, ChangedAt: now, QueuedAt: now, DueAt: now})
			if err != nil {
				return err
			}
			queued += n
		}
		return nil
	})
	if err != nil {
		return PlexSendQueued{}, err
	}
	users := []int64{}
	for _, m := range marks {
		if !slices.Contains(users, m.userID) {
			users = append(users, m.userID)
		}
	}
	s.publishSending(ctx, id, users...)
	s.signalSend()
	return PlexSendQueued{Queued: queued}, nil
}

// checkEntry is one index entry of a local item.
type checkEntry struct {
	section, ratingKey int64
	match              string
}

// runSendCheck sorts each person's watched movies and episodes in the
// linked libraries: marks the import brought from Plex are never offered,
// and the rest are looked up in the index and in the person's own read of
// each library they can see. One request to Plex at a time.
func (s *Service) runSendCheck(ctx context.Context, c db.PlexConnection, people []db.ListPlexSendLinksRow) ([]PlexSendCheckPerson, []checkedMark, error) {
	o, err := s.openOwner(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	everyone, err := s.people(ctx, o)
	if err != nil {
		return nil, nil, err
	}
	libs, err := s.q.ListPlexLibraryLinks(ctx, c.ID)
	if err != nil {
		return nil, nil, err
	}
	m := &matcher{q: s.q, owner: o.pms, shows: map[string]*showIDs{}}
	stale, err := s.staleIndex(ctx, c, libs)
	if err != nil {
		return nil, nil, err
	}
	if len(stale) > 0 {
		if _, err := s.readIndex(ctx, o, m, stale); err != nil {
			return nil, nil, err
		}
	}
	read, err := s.q.ListPlexIndexSections(ctx, c.ID)
	if err != nil {
		return nil, nil, err
	}
	// The index of every usable library, by local item.
	index := map[string][]checkEntry{}
	indexed := map[int64]bool{}
	for _, r := range read {
		for _, l := range libs {
			if l.SectionID != r.SectionID || !usableIndex(r, l, c.SourceEpoch) {
				continue
			}
			indexed[l.SectionID] = true
			entries, err := s.q.ListPlexIndexSection(ctx, db.ListPlexIndexSectionParams{ConnectionID: c.ID, SectionID: l.SectionID})
			if err != nil {
				return nil, nil, err
			}
			for _, e := range entries {
				if e.SourceEpoch == c.SourceEpoch && e.LibraryID == l.LibraryID {
					k := e.ItemType + ":" + strconv.FormatInt(e.ItemID, 10)
					index[k] = append(index[k], checkEntry{e.SectionID, e.RatingKey, e.Match})
				}
			}
		}
	}
	sections := make(map[string]plex.LibrarySection, len(o.sections))
	for _, sec := range o.sections {
		sections[sec.ID] = sec
	}
	var out []PlexSendCheckPerson
	var marks []checkedMark
	for _, l := range people {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		u := PlexSendCheckPerson{UserID: l.UserID, UserName: l.UserName, PlexUserID: l.PlexUserID, Status: "complete", Examples: []PlexSendCheckExample{}}
		i := slices.IndexFunc(everyone, func(p PlexPerson) bool { return p.PlexUserID == l.PlexUserID })
		switch {
		case i < 0:
			u.Status, u.Reason = "failed", "not_on_server"
		case everyone[i].Status != StatusReady:
			u.Status, u.Reason = "failed", everyone[i].Status
		case everyone[i].Kind != l.Kind:
			u.Status, u.Reason = "failed", "conflicting_kind"
		}
		if u.Status == "failed" {
			out = append(out, u)
			continue
		}
		person := everyone[i]
		client, err := s.personClient(ctx, o, person)
		if err != nil {
			if retryablePlexError(err) {
				return nil, nil, plexFailed(err)
			}
			u.Status, u.Reason = "failed", reasonCode(err)
			out = append(out, u)
			continue
		}
		visible := map[int64]bool{}
		if person.access == accessOwner {
			for _, sec := range o.sections {
				if n, err := strconv.ParseInt(sec.ID, 10, 64); err == nil {
					visible[n] = true
				}
			}
		} else {
			secs, err := client.Libraries(ctx)
			if err != nil {
				if retryablePlexError(err) {
					return nil, nil, plexFailed(err)
				}
				u.Status, u.Reason = "failed", reasonCode(err)
				out = append(out, u)
				continue
			}
			for _, sec := range secs {
				if n, err := strconv.ParseInt(sec.ID, 10, 64); err == nil {
					visible[n] = true
				}
			}
		}
		// What Plex shows this person, from their own read of each
		// library they can see.
		onPlex := map[[2]int64]plex.Item{}
		for _, lib := range libs {
			if !visible[lib.SectionID] || !indexed[lib.SectionID] {
				continue
			}
			sec, ok := sections[strconv.FormatInt(lib.SectionID, 10)]
			if !ok {
				continue
			}
			snap, err := client.Snapshot(ctx, sec, sectionPaging)
			if err != nil {
				if ctx.Err() != nil {
					return nil, nil, ctx.Err()
				}
				if retryablePlexError(err) {
					return nil, nil, plexFailed(err)
				}
				u.Status, u.Reason = "incomplete", reasonCode(err)
				visible[lib.SectionID] = false
				continue
			}
			for _, item := range snap.Items {
				if key, err := strconv.ParseInt(item.RatingKey, 10, 64); err == nil {
					onPlex[[2]int64{lib.SectionID, key}] = item
				}
			}
		}
		seenLibrary := map[int64]bool{}
		for _, lib := range libs {
			if seenLibrary[lib.LibraryID] {
				continue
			}
			seenLibrary[lib.LibraryID] = true
			complete := true
			for _, other := range libs {
				if other.LibraryID == lib.LibraryID && !indexed[other.SectionID] {
					complete = false
				}
			}
			if !complete {
				u.Status, u.Reason = "incomplete", holdIndex
				continue
			}
			watched, err := s.q.ListLocalWatched(ctx, db.ListLocalWatchedParams{UserID: l.UserID, LibraryID: lib.LibraryID})
			if err != nil {
				return nil, nil, err
			}
			for _, w := range watched {
				category := s.checkItem(w, index[w.ItemType+":"+strconv.FormatInt(w.ItemID, 10)], visible, onPlex)
				switch category {
				case "willSend":
					u.Counts.WillSend++
					marks = append(marks, checkedMark{userID: l.UserID, plexUserID: l.PlexUserID, itemType: w.ItemType, itemID: w.ItemID, revision: w.Revision})
				case "alreadyWatched":
					u.Counts.AlreadyWatched++
				case "notOnPlex":
					u.Counts.NotOnPlex++
				case "needsCloserMatch":
					u.Counts.NeedsCloserMatch++
				case "noAccess":
					u.Counts.NoAccess++
				case "fromPlex":
					u.Counts.FromPlex++
				}
				if err := s.checkExample(ctx, &u, category, w.ItemType, w.ItemID); err != nil {
					return nil, nil, err
				}
			}
		}
		out = append(out, u)
	}
	return out, marks, nil
}

// checkItem sorts one watched item of a person's.
func (s *Service) checkItem(w db.ListLocalWatchedRow, entries []checkEntry, visible map[int64]bool, onPlex map[[2]int64]plex.Item) string {
	if w.Owner != "local" && w.Owner != "" {
		return "fromPlex"
	}
	noAccess, closer, found, unwatched := false, false, false, false
	for _, e := range entries {
		switch {
		case e.match != indexExact:
			closer = true
		case !visible[e.section]:
			noAccess = true
		default:
			item, ok := onPlex[[2]int64{e.section, e.ratingKey}]
			if !ok {
				continue
			}
			found = true
			if !watchedOnPlex(item) {
				unwatched = true
			}
		}
	}
	switch {
	case unwatched:
		return "willSend"
	case found:
		return "alreadyWatched"
	case noAccess:
		return "noAccess"
	case closer:
		return "needsCloserMatch"
	}
	return "notOnPlex"
}

// checkExample adds an item to its category's examples, up to five, with
// its title here.
func (s *Service) checkExample(ctx context.Context, u *PlexSendCheckPerson, category, itemType string, itemID int64) error {
	n := 0
	for _, e := range u.Examples {
		if e.Category == category {
			n++
		}
	}
	if n >= maxExamples {
		return nil
	}
	e := PlexSendCheckExample{Category: category, ItemType: itemType, ItemID: itemID}
	switch itemType {
	case watchstate.Movie:
		m, err := s.q.GetMovie(ctx, itemID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		e.Title = m.Title
	case watchstate.Episode:
		ep, err := s.q.GetEpisode(ctx, itemID)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		e.Title, e.Episode = ep.Title, ep.Number
		if se, err := s.q.GetSeason(ctx, ep.SeasonID); err == nil {
			e.Season = se.Number
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if sh, err := s.q.GetShow(ctx, ep.ShowID); err == nil {
			e.Show = sh.Title
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	u.Examples = append(u.Examples, e)
	return nil
}
