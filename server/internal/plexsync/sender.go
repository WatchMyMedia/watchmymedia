package plexsync

import (
	"context"
	"database/sql"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/plex"
	"watchmymedia/server/internal/watchstate"
)

// The send worker. The watch-state service queues a row with each mark made
// here; once it is due (two minutes later, so a mark undone in that time
// sends nothing) the worker takes a batch of one person's rows and, for
// each, checks it is still wanted, finds the Plex items in the index, reads
// each with the person's own credential and marks it played when that is
// needed. Each mark adds a view on Plex, so a row is never sent twice: it
// is leased before its requests, and a row whose earlier try may have
// reached Plex is checked first against the item's view count, kept from
// just before that try, and its last viewed time.
// Every request the worker makes, to the Plex server and to plex.tv, goes
// one at a time, at most five a second (pace): the marks and the reads
// before them, and reading a library again to index it, page by page and
// show by show. An import, which an admin starts, reads at full speed. No
// database transaction is open while a request is.

const (
	sendBatch      = 100
	sendLease      = 10 * time.Minute
	sendSpacing    = 200 * time.Millisecond
	sendMaxGap     = 6 * time.Hour
	sendTick       = 15 * time.Second
	sendExpiryPage = 500
	// sendClockSlack allows for the Plex server's clock being behind this
	// one: a last viewed time this much before a try still counts as the
	// try's own mark.
	sendClockSlack = 5 * time.Minute
)

// sendLoop runs the send worker until ctx ends. Rows a stopped server left
// leased are due again at once, and checked against Plex before they are
// sent.
func (s *Service) sendLoop(ctx context.Context) {
	defer s.work.Done()
	if err := s.q.ReleasePlexSendLeases(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("plex: releasing sends failed", "reason", reasonCode(err))
	}
	t := time.NewTicker(sendTick)
	defer t.Stop()
	for {
		if err := s.sendDue(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("plex: sending failed", "reason", reasonCode(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-s.sendWake:
		case <-t.C:
		}
	}
}

// signalSend wakes the send worker.
func (s *Service) signalSend() {
	select {
	case s.sendWake <- struct{}{}:
	default:
	}
}

// sendDue settles rows that waited seven days, then sends everyone's due
// rows, a batch of one person's at a time.
func (s *Service) sendDue(ctx context.Context) error {
	ctx = sendWorkerContext(ctx)
	if err := s.expireSends(ctx); err != nil {
		return err
	}
	for range 1000 {
		if err := ctx.Err(); err != nil {
			return err
		}
		now := stamp(s.now())
		var connection, user int64
		next, err := s.q.NextDuePlexSend(ctx, now)
		switch {
		case err == nil:
			connection, user = next.ConnectionID, next.UserID
		case errors.Is(err, sql.ErrNoRows):
			cut, err := s.q.NextExpiredPlexSend(ctx, now)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			connection, user = cut.ConnectionID, cut.UserID
		default:
			return err
		}
		did, err := s.sendBatch(ctx, connection, user)
		if err != nil || !did {
			return err
		}
	}
	return nil
}

// expireSends counts rows that waited seven days as Couldn't send, and
// forgets outcomes older than seven days; the counts stay.
func (s *Service) expireSends(ctx context.Context) error {
	now := s.now()
	before := stamp(now.Add(-sendWindow))
	for {
		rows, err := s.q.ListExpiredPlexSends(ctx, before)
		if err != nil {
			return err
		}
		changed := map[[2]int64]bool{}
		err = s.q.Transaction(ctx, func(q *db.Queries) error {
			for _, r := range rows {
				if err := finishSend(ctx, q, r, OutcomeCouldntSend, nil, now); err != nil {
					return err
				}
				changed[[2]int64{r.ConnectionID, r.UserID}] = true
			}
			return nil
		})
		if err != nil {
			return err
		}
		for k := range changed {
			s.publishSending(ctx, k[0], k[1])
		}
		if len(rows) < sendExpiryPage {
			break
		}
	}
	return s.q.DeleteFinishedPlexSends(ctx, before)
}

// finishSend settles a row and counts it, unless something else settled it
// first (a switch turned off while it was being sent).
func finishSend(ctx context.Context, q *db.Queries, r db.PlexSendQueue, outcome string, keys []string, now time.Time) error {
	sentAt := ""
	if outcome == OutcomeSent {
		sentAt = stamp(now)
	}
	n, err := q.FinishPlexSend(ctx, db.FinishPlexSendParams{Outcome: outcome, PlexKeys: strings.Join(keys, ","), SentAt: sentAt, FinishedAt: stamp(now), ID: r.ID})
	if err != nil || n == 0 {
		return err
	}
	return q.AddPlexSendCount(ctx, db.AddPlexSendCountParams{ConnectionID: r.ConnectionID, UserID: r.UserID, Outcome: outcome, N: int64(1)})
}

// sendWorker marks a context as the send worker's: every request to Plex
// made under it waits its turn (pacedTransport).
type sendWorker struct{}

func sendWorkerContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, sendWorker{}, true)
}

// pacedClient is c with the send worker's requests held to its pace. A nil
// c is what the Plex client would use without one.
func (s *Service) pacedClient(c *http.Client) *http.Client {
	paced := http.Client{}
	if c != nil {
		paced = *c
	}
	base := paced.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	paced.Transport = &pacedTransport{s: s, base: base}
	return &paced
}

// pacedTransport holds each request made under the send worker's context
// until its turn (pace), and sends everything else at once. Holding it here
// paces every request the worker makes, whichever code reads, however many
// pages a read takes, and a request sent again.
type pacedTransport struct {
	s    *Service
	base http.RoundTripper
}

func (t *pacedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Context().Value(sendWorker{}) != nil {
		if err := t.s.pace(r.Context()); err != nil {
			if r.Body != nil {
				_ = r.Body.Close()
			}
			return nil, err
		}
	}
	return t.base.RoundTrip(r)
}

func (t *pacedTransport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// pace keeps the worker's requests to Plex at least sendSpacing apart,
// counted from when the last one went rather than from when it was due. A
// wake-up that comes late, on a busy machine or with Windows' coarser
// timers, would otherwise let the next request follow it sooner, and one
// later than the spacing let two go together. A request whose context has
// ended takes no turn.
func (s *Service) pace(ctx context.Context) error {
	for {
		s.paceMu.Lock()
		wait := time.Until(s.sendLast.Add(s.sendSpacing))
		if wait <= 0 {
			err := ctx.Err()
			if err == nil {
				s.sendLast = time.Now()
			}
			s.paceMu.Unlock()
			return err
		}
		s.paceMu.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// sendBatch leases and sends a batch of one person's due rows. It reports
// whether there was anything to lease.
func (s *Service) sendBatch(ctx context.Context, connection, user int64) (bool, error) {
	now := s.now()
	lease := stamp(now.Add(sendLease))
	rows, err := s.q.LeaseStalePlexSends(ctx, db.LeaseStalePlexSendsParams{LeaseUntil: lease, UserID: user, Now: stamp(now), ConnectionID: connection, Batch: sendBatch})
	if err != nil {
		return false, err
	}
	if len(rows) < sendBatch {
		due, err := s.q.LeasePlexSends(ctx, db.LeasePlexSendsParams{LeaseUntil: lease, UserID: user, Now: stamp(now), ConnectionID: connection, Batch: int64(sendBatch - len(rows))})
		if err != nil {
			return false, err
		}
		rows = append(rows, due...)
	}
	if len(rows) == 0 {
		return false, nil
	}
	b := &batch{s: s, user: user, rows: rows, reread: map[int64]bool{}}
	err = b.run(ctx, connection)
	if ctx.Err() != nil {
		// Leased rows are due again when the server starts.
		return true, ctx.Err()
	}
	s.publishSending(ctx, connection, user)
	if err != nil {
		return true, err
	}
	s.log.Info("plex: sent watched marks", "rows", len(rows), "sent", b.counts[OutcomeSent], "held", b.held)
	return true, nil
}

// batch is one person's leased rows on one connection.
type batch struct {
	s      *Service
	user   int64
	rows   []db.PlexSendQueue
	c      db.PlexConnection
	o      *owner
	m      *matcher
	client *plex.Client
	// visible are the Plex libraries the person can read, by section ID.
	visible map[int64]bool
	// libs are the connection's linked libraries; indexed, those whose
	// index describes their link now.
	libs    []db.ListPlexLibraryLinksRow
	indexed map[int64]bool
	// reread holds the libraries read again in this batch after Plex said a
	// matched item was gone.
	reread map[int64]bool
	counts map[string]int
	held   int
}

// hold is why rows wait instead of being sent now, and for how long at
// least. all says it stops the rest of the batch: the person's credential
// or Plex itself, not one item.
type hold struct {
	reason string
	after  time.Duration
	all    bool
}

func (b *batch) run(ctx context.Context, connection int64) error {
	b.counts = map[string]int{}
	c, err := b.s.connection(ctx, connection)
	if err != nil {
		if e, ok := errors.AsType[*Error](err); ok && e.Kind == NotFound {
			return nil // the rows went with it
		}
		return err
	}
	b.c = c
	for i, r := range b.rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		wanted, err := b.wanted(ctx, r)
		if err != nil {
			return err
		}
		if !wanted {
			if err := b.finish(ctx, r, OutcomeDropped, nil); err != nil {
				return err
			}
			continue
		}
		if h := b.open(ctx); h != nil {
			return b.holdRest(ctx, b.rows[i:], *h)
		}
		outcome, keys, h, err := b.send(ctx, &b.rows[i])
		if err != nil {
			return err
		}
		if h != nil {
			if h.all {
				return b.holdRest(ctx, b.rows[i:], *h)
			}
			if err := b.hold(ctx, r, *h); err != nil {
				return err
			}
			continue
		}
		if err := b.finish(ctx, r, outcome, keys); err != nil {
			return err
		}
	}
	return nil
}

// wanted checks a row again just before it is sent: the person still
// linked to the same Plex person with sending on, not turned off by them,
// and the item still watched here under a local guard no older than the
// row.
func (b *batch) wanted(ctx context.Context, r db.PlexSendQueue) (bool, error) {
	f, err := b.s.q.GetPlexSendFacts(ctx, r.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// State with no guard is a local choice an older server recorded.
	local := f.GuardOwner == "local" || f.GuardOwner == ""
	return f.SendingOn == 1 && f.TurnedOff == 0 && f.Watched == 1 && local && f.GuardRevision >= r.Revision, nil
}

// open readies the batch's credential, libraries and index the first time
// a row needs them. A hold says why nothing can be sent now.
func (b *batch) open(ctx context.Context) *hold {
	if b.client != nil {
		return nil
	}
	if reason := sendHold(b.s.connectionStatus(ctx, b.c), b.c.Problem); reason != "" {
		return &hold{reason: reason, all: true}
	}
	o, err := b.s.openOwner(ctx, b.c)
	if err != nil {
		return holdFor(err, holdReconnect)
	}
	people, err := b.s.people(ctx, o)
	if err != nil {
		return holdFor(err, holdReconnect)
	}
	plexUser := b.rows[0].PlexUserID
	var person *PlexPerson
	for i := range people {
		if people[i].PlexUserID == plexUser {
			person = &people[i]
		}
	}
	switch {
	case person == nil:
		return &hold{reason: holdRefused, all: true}
	case person.Status == StatusNeedsPIN:
		return &hold{reason: holdPIN, all: true}
	case person.Status != StatusReady:
		return &hold{reason: holdRefused, all: true}
	}
	client, err := b.s.personClient(ctx, o, *person)
	if err != nil {
		return holdFor(err, holdRefused)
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
			if ctx.Err() != nil {
				return holdFor(err, holdReach)
			}
			return holdFor(err, holdRefused)
		}
		for _, sec := range secs {
			if n, err := strconv.ParseInt(sec.ID, 10, 64); err == nil {
				visible[n] = true
			}
		}
	}
	libs, err := b.s.q.ListPlexLibraryLinks(ctx, b.c.ID)
	if err != nil {
		return holdFor(err, holdReach)
	}
	b.o, b.client, b.visible, b.libs = o, client, visible, libs
	b.m = &matcher{q: b.s.q, owner: o.pms, shows: map[string]*showIDs{}}
	stale, err := b.s.staleIndex(ctx, b.c, libs)
	if err == nil && len(stale) > 0 {
		var read []int64
		read, err = b.s.readIndex(ctx, o, b.m, stale)
		// Read in this batch: an item Plex says is gone from one is gone.
		for _, sec := range read {
			b.reread[sec] = true
		}
	}
	if err != nil {
		if ctx.Err() != nil || retryablePlexError(err) {
			return holdFor(err, holdReach)
		}
		b.s.log.Warn("plex: indexing a library for sending failed", "reason", reasonCode(err))
	}
	return b.loadIndexed(ctx)
}

func (b *batch) loadIndexed(ctx context.Context) *hold {
	read, err := b.s.q.ListPlexIndexSections(ctx, b.c.ID)
	if err != nil {
		return holdFor(err, holdReach)
	}
	b.indexed = map[int64]bool{}
	for _, r := range read {
		for _, l := range b.libs {
			if l.SectionID == r.SectionID && usableIndex(r, l, b.c.SourceEpoch) {
				b.indexed[l.SectionID] = true
			}
		}
	}
	return nil
}

// sendHold is why a connection can send nothing now: it needs signing in
// again, the admin who connected it is gone, or an import stopped it (a
// Plex server that looks rebuilt), whose keys can't be trusted until an
// admin checks it.
func sendHold(status, problem string) string {
	switch {
	case status == "needs_authorization":
		return holdAuthorize
	case status != "connected", problem != "":
		return holdReconnect
	}
	return ""
}

// holdFor turns an error opening the person's credential, or reading Plex,
// into a hold: Plex out of reach waits as long as it asks; anything else
// is refused as reason says.
func holdFor(err error, reason string) *hold {
	if retryablePlexError(err) || errors.Is(err, context.DeadlineExceeded) {
		h := &hold{reason: holdReach, all: true}
		if e, ok := errors.AsType[*Error](plexFailed(err)); ok {
			h.after = e.RetryAfter
		}
		return h
	}
	if e, ok := errors.AsType[*Error](err); ok && (e.Code == "needs_reconnect" || e.Code == "needs_authorization") {
		return &hold{reason: e.Code, all: true}
	}
	return &hold{reason: reason, all: true}
}

// send marks a row's Plex items played where that is needed and says what
// happened, or why the row waits.
func (b *batch) send(ctx context.Context, r *db.PlexSendQueue) (string, []string, *hold, error) {
	t, err := targetFor(ctx, b.s.q, r.ItemType, r.ItemID)
	if errors.Is(err, sql.ErrNoRows) {
		return OutcomeDropped, nil, nil, nil
	}
	if err != nil {
		return "", nil, nil, err
	}
	done := map[string]string{} // section:key → sent, already or gone
	for attempt := 0; ; attempt++ {
		entries, err := b.s.q.ListPlexIndexForItem(ctx, db.ListPlexIndexForItemParams{ItemType: r.ItemType, ItemID: r.ItemID, ConnectionID: b.c.ID, SourceEpoch: b.c.SourceEpoch})
		if err != nil {
			return "", nil, nil, err
		}
		var exact []db.ListPlexIndexForItemRow
		noAccess, closer := false, false
		for _, e := range entries {
			switch {
			case e.Match != indexExact:
				closer = true
			case !b.visible[e.SectionID]:
				noAccess = true
			default:
				exact = append(exact, e)
			}
		}
		var missing []int64
		for _, e := range exact {
			key := strconv.FormatInt(e.SectionID, 10) + ":" + strconv.FormatInt(e.RatingKey, 10)
			if done[key] != "" {
				continue
			}
			state, h, err := b.markOne(ctx, r, t, e)
			if err != nil || h != nil {
				return "", nil, h, err
			}
			done[key] = state
			if state == "gone" {
				missing = append(missing, e.SectionID)
			}
		}
		// Plex said a matched item is gone, or is another item now: the
		// library is read again and the row tried once more. One read in
		// the last indexRetry, before this batch, is read again when that
		// time is up.
		if attempt == 0 && len(missing) > 0 {
			again, wait := b.readAgain(ctx, missing)
			if again {
				for k, v := range done {
					if v == "gone" {
						delete(done, k)
					}
				}
				continue
			}
			if wait && !reached(done) {
				return "", nil, &hold{reason: holdIndex, after: indexRetry}, nil
			}
		}
		var sent, already []string
		for k, v := range done {
			switch v {
			case "sent":
				sent = append(sent, k)
			case "already":
				already = append(already, k)
			}
		}
		slices.Sort(sent)
		switch {
		case len(sent) > 0:
			return OutcomeSent, sent, nil, nil
		case len(already) > 0:
			return OutcomeAlreadyWatched, nil, nil, nil
		case noAccess:
			return OutcomeNoAccess, nil, nil, nil
		case closer:
			return OutcomeNeedsCloserMatch, nil, nil, nil
		case len(exact) == 0 && !b.indexedFor(t.Identity.LibraryID):
			// A library of the item's isn't indexed yet: wait for it.
			return "", nil, &hold{reason: holdIndex}, nil
		}
		return OutcomeNotOnPlex, nil, nil, nil
	}
}

// reached says whether any Plex item of a row was marked or found watched.
func reached(done map[string]string) bool {
	for _, v := range done {
		if v != "gone" {
			return true
		}
	}
	return false
}

// indexedFor says whether every Plex library linked to a local one has a
// usable index, so an item of it found in none is not on Plex.
func (b *batch) indexedFor(libraryID int64) bool {
	for _, l := range b.libs {
		if l.LibraryID == libraryID && !b.indexed[l.SectionID] {
			return false
		}
	}
	return true
}

// readAgain reads libraries again after Plex said a matched item in them
// is gone, once per library per batch, and says whether to look again.
// wait says a library was read in the last indexRetry before this batch,
// so it isn't read again yet.
func (b *batch) readAgain(ctx context.Context, sections []int64) (again, wait bool) {
	var libs []db.ListPlexLibraryLinksRow
	for _, l := range b.libs {
		for _, sec := range sections {
			switch {
			case l.SectionID != sec, b.reread[sec]:
			case !b.s.mayReadIndex(b.c.ID, strconv.FormatInt(sec, 10)):
				wait = true
			default:
				b.reread[sec] = true
				libs = append(libs, l)
			}
		}
	}
	if len(libs) == 0 {
		return false, wait
	}
	if _, err := b.s.readIndex(ctx, b.o, b.m, libs); err != nil {
		if ctx.Err() == nil {
			b.s.log.Warn("plex: indexing a library for sending failed", "reason", reasonCode(err))
		}
		return false, wait
	}
	return b.loadIndexed(ctx) == nil, wait
}

// markOne reads one Plex item with the person's credential, checks it is
// still the local item, and marks it played when the row needs it: always
// for a play, only when Plex shows it unwatched for a mark. It says sent,
// already or gone.
func (b *batch) markOne(ctx context.Context, r *db.PlexSendQueue, t watchstate.Target, e db.ListPlexIndexForItemRow) (string, *hold, error) {
	key := strconv.FormatInt(e.RatingKey, 10)
	item, err := b.client.Metadata(ctx, key)
	if err != nil {
		return b.failed(ctx, err)
	}
	if item.LibrarySectionID != strconv.FormatInt(e.SectionID, 10) {
		return "gone", nil, nil
	}
	f, err := b.m.match(ctx, t.Identity.LibraryID, item)
	if err != nil {
		if retryablePlexError(err) {
			return "", holdFor(err, holdReach), nil
		}
		return "", nil, err
	}
	if f.category != "matched" || f.target.ItemType != r.ItemType || f.target.ItemID != r.ItemID {
		return "gone", nil, nil
	}
	var views int64
	if item.ViewCount != nil {
		views = *item.ViewCount
	}
	entry := strconv.FormatInt(e.SectionID, 10) + ":" + key
	tried := parseAttemptViews(r.AttemptViews)
	// An earlier try of this item that was cut off, or whose reply was
	// lost, may have reached Plex: a view added since, last viewed at or
	// after the row's first try, is that try's. A play started in Plex
	// moves the last viewed time but adds no view, so it isn't taken for
	// the mark.
	if before, ok := tried[entry]; ok && views > before && r.AttemptedAt != "" && item.LastViewedAt != nil &&
		!time.Unix(*item.LastViewedAt, 0).Before(db.ParseTime(r.AttemptedAt).Add(-sendClockSlack)) {
		return "sent", nil, nil
	}
	if r.Kind == watchstate.SendMark && watchedOnPlex(item) {
		return "already", nil, nil
	}
	tried[entry] = views
	now := stamp(b.s.now())
	r.AttemptViews = formatAttemptViews(tried)
	if err := b.s.q.MarkPlexSendAttempted(ctx, db.MarkPlexSendAttemptedParams{Now: now, AttemptViews: r.AttemptViews, ID: r.ID}); err != nil {
		return "", nil, err
	}
	if r.AttemptedAt == "" {
		r.AttemptedAt = now
	}
	if err := b.client.MarkWatched(ctx, key); err != nil {
		return b.failed(ctx, err)
	}
	return "sent", nil, nil
}

// failed sorts an error from Plex about one item: gone, a hold, or the
// batch's end.
func (b *batch) failed(ctx context.Context, err error) (string, *hold, error) {
	switch {
	case ctx.Err() != nil:
		return "", nil, ctx.Err()
	case plex.ErrorKind(err) == "unavailable":
		return "gone", nil, nil
	case isAuthorization(err):
		return "", &hold{reason: holdRefused, all: true}, nil
	case retryablePlexError(err):
		return "", holdFor(err, holdReach), nil
	}
	// Plex refused this one request: it is tried again later, and counts
	// as Couldn't send after seven days.
	return "", &hold{reason: holdReach}, nil
}

// watchedOnPlex reads Plex's view of an item for a mark: watched only with
// a view count above 0. Plex leaves the count out for an item nobody has
// finished; one started and not finished has a last viewed time and a
// position but no count, and is not watched.
func watchedOnPlex(i plex.Item) bool {
	return i.ViewCount != nil && *i.ViewCount > 0
}

// parseAttemptViews reads a row's attempt_views: each Plex item tried, as
// section:ratingKey, and its view count just before its last try.
func parseAttemptViews(s string) map[string]int64 {
	out := map[string]int64{}
	for part := range strings.SplitSeq(s, ",") {
		entry, n, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		if views, err := strconv.ParseInt(n, 10, 64); err == nil {
			out[entry] = views
		}
	}
	return out
}

func formatAttemptViews(m map[string]int64) string {
	parts := make([]string, 0, len(m))
	for entry, views := range m {
		parts = append(parts, entry+"="+strconv.FormatInt(views, 10))
	}
	slices.Sort(parts)
	return strings.Join(parts, ",")
}

func (b *batch) finish(ctx context.Context, r db.PlexSendQueue, outcome string, keys []string) error {
	b.counts[outcome]++
	now := b.s.now()
	return b.s.q.Transaction(ctx, func(q *db.Queries) error {
		return finishSend(ctx, q, r, outcome, keys, now)
	})
}

// hold puts a row back to wait, with a growing gap, unless a newer row for
// the item waits already, which replaces it.
func (b *batch) hold(ctx context.Context, r db.PlexSendQueue, h hold) error {
	b.held++
	due := stamp(b.s.now().Add(max(sendGap(r.Attempts), h.after)))
	return b.s.q.Transaction(ctx, func(q *db.Queries) error {
		newer, err := q.HasWaitingPlexSend(ctx, db.HasWaitingPlexSendParams{UserID: r.UserID, ItemType: r.ItemType, ItemID: r.ItemID, ConnectionID: r.ConnectionID})
		if err != nil {
			return err
		}
		if newer {
			return q.DeletePlexSend(ctx, r.ID)
		}
		_, err = q.WaitPlexSend(ctx, db.WaitPlexSendParams{DueAt: due, Outcome: h.reason, ID: r.ID})
		return err
	})
}

func (b *batch) holdRest(ctx context.Context, rows []db.PlexSendQueue, h hold) error {
	for _, r := range rows {
		if err := b.hold(ctx, r, h); err != nil {
			return err
		}
	}
	return nil
}

// sendGap is how long a row waits after its attempts'th try: a minute,
// doubling to six hours, with a little jitter so rows spread out.
func sendGap(attempts int64) time.Duration {
	gap := sendMaxGap
	if attempts >= 1 && attempts < 10 {
		gap = min(time.Minute<<uint(attempts-1), sendMaxGap)
	}
	return gap + rand.N(30*time.Second) //nolint:gosec // G404: jitter, not a secret
}
