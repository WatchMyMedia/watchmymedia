package plexsync

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/events"
)

// Sending watched marks made here to Plex: an admin turns it on per linked
// person, and each person can turn it off for themselves. The watch-state
// service queues a row with each mark; the send worker (sender.go) sends it
// with the person's own credential. These are the switches and what
// Settings shows of the outcomes.

// Outcomes of a row, as the rows and the counts keep them.
const (
	OutcomeSent             = "sent"
	OutcomeAlreadyWatched   = "already_watched"
	OutcomeNotOnPlex        = "not_on_plex"
	OutcomeNeedsCloserMatch = "needs_closer_match"
	OutcomeNoAccess         = "no_access"
	OutcomeCouldntSend      = "couldnt_send"
	OutcomeDropped          = "dropped"
)

var sendOutcomes = []string{OutcomeSent, OutcomeAlreadyWatched, OutcomeNotOnPlex, OutcomeNeedsCloserMatch, OutcomeNoAccess, OutcomeCouldntSend, OutcomeDropped}

// Why a waiting row hasn't gone yet, kept in its outcome until it is done.
const (
	holdReconnect = "needs_reconnect"     // the connection needs reconnecting
	holdAuthorize = "needs_authorization" // the admin who connected it is gone
	holdPIN       = "needs_pin"           // a Home profile that has a PIN now
	holdRefused   = "access_refused"      // Plex refused the person's credential
	holdReach     = "unavailable"         // Plex couldn't be reached
	holdIndex     = "index_pending"       // the library hasn't been read yet
)

// sendWindow is how long outcomes are kept, and how long a row waits for
// Plex before it counts as Couldn't send.
const sendWindow = 7 * 24 * time.Hour

// PlexSendCounts sort marks sent to Plex by what happened to them.
type PlexSendCounts struct {
	Sent             int64 `json:"sent" doc:"Marked played on Plex."`
	AlreadyWatched   int64 `json:"alreadyWatched" doc:"Marked watched here when Plex already showed it watched: nothing to change."`
	NotOnPlex        int64 `json:"notOnPlex" doc:"No item in a linked Plex library matches it."`
	NeedsCloserMatch int64 `json:"needsCloserMatch" doc:"Only Plex editions, or items the import wouldn't trust (conflicting IDs, several matches, another episode order), match it."`
	NoAccess         int64 `json:"noAccess" doc:"The matching Plex library isn't one this person can see in Plex."`
	CouldntSend      int64 `json:"couldntSend" doc:"Plex couldn't be reached, or refused the person, for 7 days. Send again tries them again."`
	Dropped          int64 `json:"dropped" doc:"Not sent: sending was turned off, the person unlinked, or the item unwatched or changed here before it went."`
}

func (c *PlexSendCounts) add(outcome string, n int64) {
	switch outcome {
	case OutcomeSent:
		c.Sent += n
	case OutcomeAlreadyWatched:
		c.AlreadyWatched += n
	case OutcomeNotOnPlex:
		c.NotOnPlex += n
	case OutcomeNeedsCloserMatch:
		c.NeedsCloserMatch += n
	case OutcomeNoAccess:
		c.NoAccess += n
	case OutcomeCouldntSend:
		c.CouldntSend += n
	case OutcomeDropped:
		c.Dropped += n
	}
}

// PlexSendExample is one mark and what happened to it. Titles are this
// server's, read when asked; the rows hold none.
type PlexSendExample struct {
	Outcome  string    `json:"outcome" enum:"sent,already_watched,not_on_plex,needs_closer_match,no_access,couldnt_send,dropped"`
	Kind     string    `json:"kind" enum:"play,mark" doc:"play: a play here reached the end, sent even when Plex showed it watched. mark: marked watched here."`
	ItemType string    `json:"itemType" enum:"movie,episode"`
	ItemID   int64     `json:"itemId"`
	Title    string    `json:"title" doc:"The movie's or episode's title here; empty when it is gone."`
	Show     string    `json:"show" doc:"The episode's show; empty for a movie."`
	Season   int64     `json:"season"`
	Episode  int64     `json:"episode"`
	At       time.Time `json:"at" doc:"When it was sent or settled."`
}

// PlexSendingPerson is one linked person's sending, as Settings shows it.
type PlexSendingPerson struct {
	UserID     int64             `json:"userId" doc:"The local account."`
	UserName   string            `json:"userName"`
	PlexUserID int64             `json:"plexUserId"`
	Kind       string            `json:"kind" enum:"owner,account,managed"`
	Enabled    bool              `json:"enabled" doc:"The admin's switch, off until an admin turns it on."`
	TurnedOff  bool              `json:"turnedOff" doc:"The person turned sending off for themselves, which wins over enabled."`
	Sending    bool              `json:"sending" doc:"Enabled and not turned off: marks made here are sent."`
	Status     string            `json:"status" enum:"ready,on_hold,needs_pin,access_refused,retrying" doc:"As of the last try. on_hold: the connection needs reconnecting, and marks wait. needs_pin: a Home profile with a PIN now; access_refused: Plex refused the person's credential; retrying: Plex couldn't be reached. Their marks wait, and count as Couldn't send after 7 days."`
	Waiting    int64             `json:"waiting" doc:"Marks queued and not sent yet."`
	Retryable  int64             `json:"retryable" doc:"Marks that couldn't be sent that Send again would queue."`
	LastWeek   PlexSendCounts    `json:"lastWeek" doc:"What happened to marks in the last 7 days."`
	Total      PlexSendCounts    `json:"total" doc:"What happened to marks since the connection was made."`
	Examples   []PlexSendExample `json:"examples" nullable:"false" doc:"The last 7 days, latest first: up to three of each outcome."`
}

// PlexSending is sending for everyone linked on a connection.
type PlexSending struct {
	ConnectionID int64               `json:"connectionId"`
	Generation   int64               `json:"generation" doc:"The links' generation; send it back when switching."`
	Status       string              `json:"status" enum:"connected,needs_reconnect,needs_authorization" doc:"The connection's. Anything but connected holds every send: marks wait, and count as Couldn't send after 7 days."`
	Waiting      int64               `json:"waiting" doc:"Marks waiting, everyone's together."`
	People       []PlexSendingPerson `json:"people" nullable:"false" doc:"Everyone linked, in Plex user order."`
}

// PlexSendingUpdate turns sending on or off for linked people.
type PlexSendingUpdate struct {
	Generation int64               `json:"generation" doc:"The generation last read; a change made from an older one is refused (409)."`
	People     []PlexSendingSwitch `json:"people" minItems:"1" maxItems:"200" nullable:"false"`
}

// PlexSendingSwitch is the admin's switch for one linked person.
type PlexSendingSwitch struct {
	UserID  int64 `json:"userId" minimum:"1" doc:"A local account linked on this connection."`
	Enabled bool  `json:"enabled" doc:"Turning it off drops the person's waiting marks. Nothing already on Plex is taken back."`
}

// PlexSendRetry is Send again for marks that couldn't be sent.
type PlexSendRetry struct {
	UserIDs []int64 `json:"userIds" maxItems:"200" nullable:"false" doc:"The people whose marks to send again; empty for everyone."`
}

// PlexSendQueued says how many marks were queued.
type PlexSendQueued struct {
	Queued int64 `json:"queued"`
}

// MyPlexSending is a person's own sending.
type MyPlexSending struct {
	Available  bool              `json:"available" doc:"Linked to a Plex person with the admin's switch on. Otherwise there is nothing to show."`
	On         bool              `json:"on" doc:"The person's own switch: on unless they turned it off. Kept when they are unlinked and linked again."`
	Sending    bool              `json:"sending" doc:"Available and on: marks made here are sent."`
	Server     string            `json:"server" doc:"The name of the Plex server their marks go to; with several, the first linked. Empty when not available."`
	TurnedOnBy string            `json:"turnedOnBy" doc:"The name of the admin whose switch turned sending on for them, on that server. Empty when not available, or when that account is gone."`
	Status     string            `json:"status" enum:"ready,on_hold,needs_pin,access_refused,retrying" doc:"As PlexSendingPerson's, as of the last try: on_hold, the Plex connection needs an admin to reconnect it; needs_pin, their Home profile has a PIN now; access_refused, Plex refused their access; retrying, Plex couldn't be reached. Linked to several Plex servers, the one that needs most doing."`
	Waiting    int64             `json:"waiting" doc:"Marks queued and not sent yet."`
	LastWeek   PlexSendCounts    `json:"lastWeek" doc:"What happened to their marks in the last 7 days."`
	Recent     []PlexSendExample `json:"recent" nullable:"false" doc:"The last 7 days, latest first, at most 10."`
}

// MyPlexSendingUpdate is a person's own switch.
type MyPlexSendingUpdate struct {
	On bool `json:"on" doc:"Turning it off drops their waiting marks; nothing already on Plex is taken back."`
}

// PlexSendingChanged asks Settings to read sending again: to admins, and
// to the person whose sending changed.
type PlexSendingChanged struct {
	ConnectionID int64 `json:"connectionId"`
}

func (s *Service) publishSending(ctx context.Context, connection int64, users ...int64) {
	if s.bus == nil {
		return
	}
	to := map[int64]bool{}
	if all, err := s.q.ListUsers(ctx); err == nil {
		for _, u := range all {
			if u.IsAdmin == 1 {
				to[u.ID] = true
			}
		}
	}
	for _, u := range users {
		to[u] = true
	}
	for u := range to {
		s.bus.Publish(events.Event{Type: "plex.sending.changed", Data: PlexSendingChanged{ConnectionID: connection}, To: &events.Audience{UserID: u, Private: true}})
	}
}

// connectionStatus is a connection's status as Settings shows it.
func (s *Service) connectionStatus(ctx context.Context, c db.PlexConnection) string {
	switch {
	case c.CredentialRef == nil:
		return "needs_reconnect"
	case !s.authorized(ctx, c):
		return "needs_authorization"
	}
	return "connected"
}

// Sending reads sending for everyone linked on a connection.
func (s *Service) Sending(ctx context.Context, id int64) (PlexSending, error) {
	c, err := s.connection(ctx, id)
	if err != nil {
		return PlexSending{}, err
	}
	links, err := s.q.ListPlexSendLinks(ctx, id)
	if err != nil {
		return PlexSending{}, err
	}
	out := PlexSending{ConnectionID: id, Generation: c.Generation, Status: s.connectionStatus(ctx, c), People: []PlexSendingPerson{}}
	since := stamp(s.now().Add(-sendWindow))
	for _, l := range links {
		p := PlexSendingPerson{UserID: l.UserID, UserName: l.UserName, PlexUserID: l.PlexUserID, Kind: l.Kind,
			Enabled: l.SendWatched == 1, TurnedOff: l.TurnedOff == 1, Status: "ready", Examples: []PlexSendExample{}}
		p.Sending = p.Enabled && !p.TurnedOff
		holds, err := s.personCounts(ctx, id, l.UserID, since, &p.Waiting, &p.LastWeek)
		if err != nil {
			return PlexSending{}, err
		}
		p.Status = personStatus(out.Status, c.Problem, p.Waiting, holds)
		total, err := s.q.GetPlexSendCounts(ctx, db.GetPlexSendCountsParams{ConnectionID: id, UserID: l.UserID})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return PlexSending{}, err
		}
		p.Total = PlexSendCounts{Sent: total.Sent, AlreadyWatched: total.AlreadyWatched, NotOnPlex: total.NotOnPlex,
			NeedsCloserMatch: total.NeedsCloserMatch, NoAccess: total.NoAccess, CouldntSend: total.CouldntSend, Dropped: total.Dropped}
		retry, err := s.q.CountRetryablePlexSends(ctx, db.CountRetryablePlexSendsParams{ConnectionID: id, UserID: l.UserID})
		if err != nil {
			return PlexSending{}, err
		}
		for _, r := range retry {
			p.Retryable += r.N
		}
		for _, outcome := range sendOutcomes {
			ex, err := s.examples(ctx, id, l.UserID, outcome, since, 3)
			if err != nil {
				return PlexSending{}, err
			}
			p.Examples = append(p.Examples, ex...)
		}
		slices.SortStableFunc(p.Examples, func(a, b PlexSendExample) int { return b.At.Compare(a.At) })
		out.Waiting += p.Waiting
		out.People = append(out.People, p)
	}
	return out, nil
}

// personStatus is a person's sending status on a connection, from why
// their waiting rows wait.
func personStatus(connection, problem string, waiting int64, holds map[string]bool) string {
	switch {
	case sendHold(connection, problem) != "" && waiting > 0:
		return "on_hold"
	case holds[holdPIN]:
		return "needs_pin"
	case holds[holdRefused]:
		return "access_refused"
	case holds[holdReach]:
		return "retrying"
	}
	return "ready"
}

// statusRank orders statuses by how much they need doing, for a person
// sending to several Plex servers.
var statusRank = map[string]int{"ready": 0, "retrying": 1, "on_hold": 2, "needs_pin": 3, "access_refused": 4}

// personCounts adds one person's waiting rows and last week's outcomes on
// a connection, and returns why the waiting ones are held.
func (s *Service) personCounts(ctx context.Context, connection, user int64, since string, waiting *int64, week *PlexSendCounts) (map[string]bool, error) {
	rows, err := s.q.CountPlexSendsByOutcome(ctx, db.CountPlexSendsByOutcomeParams{ConnectionID: connection, UserID: user, Since: since})
	if err != nil {
		return nil, err
	}
	holds := map[string]bool{}
	for _, r := range rows {
		if r.Status == "done" {
			week.add(r.Outcome, r.N)
			continue
		}
		*waiting += r.N
		holds[r.Outcome] = true
	}
	return holds, nil
}

func (s *Service) examples(ctx context.Context, connection, user int64, outcome, since string, limit int64) ([]PlexSendExample, error) {
	rows, err := s.q.ListPlexSendExamples(ctx, db.ListPlexSendExamplesParams{ConnectionID: connection, UserID: user, Outcome: outcome, Since: since, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]PlexSendExample, 0, len(rows))
	for _, r := range rows {
		out = append(out, PlexSendExample{Outcome: r.Outcome, Kind: r.Kind, ItemType: r.ItemType, ItemID: r.ItemID, Title: r.Title,
			Show: r.ShowTitle, Season: r.Season, Episode: r.Episode, At: db.ParseTime(r.FinishedAt)})
	}
	return out, nil
}

// SetSending turns sending on or off for linked people. Turning it on
// needs a connection that can send and a person Plex lets in now (not a
// Home profile with a PIN); turning it off drops their waiting marks.
func (s *Service) SetSending(ctx context.Context, id int64, who Requester, in PlexSendingUpdate) (PlexSending, error) {
	seen := map[int64]bool{}
	for _, p := range in.People {
		if seen[p.UserID] {
			return PlexSending{}, fail(Invalid, "duplicate_user")
		}
		seen[p.UserID] = true
	}
	c, err := s.connection(ctx, id)
	if err != nil {
		return PlexSending{}, err
	}
	if c.Generation != in.Generation {
		return PlexSending{}, fail(Conflict, "stale_generation")
	}
	links, err := s.q.ListPlexUserLinks(ctx, id)
	if err != nil {
		return PlexSending{}, err
	}
	byUser := make(map[int64]db.PlexUserLink, len(links))
	for _, l := range links {
		byUser[l.UserID] = l
	}
	var turningOn []db.PlexUserLink
	for _, p := range in.People {
		l, ok := byUser[p.UserID]
		if !ok {
			return PlexSending{}, fail(Invalid, "user_not_linked")
		}
		if p.Enabled && l.SendWatched == 0 {
			turningOn = append(turningOn, l)
		}
	}
	if len(turningOn) > 0 {
		if status := s.connectionStatus(ctx, c); status != "connected" {
			return PlexSending{}, fail(Conflict, status)
		}
		// Plex says now whether each person can be marked as themselves.
		o, err := s.openOwner(ctx, c)
		if err != nil {
			return PlexSending{}, err
		}
		people, err := s.people(ctx, o)
		if err != nil {
			return PlexSending{}, err
		}
		for _, l := range turningOn {
			i := slices.IndexFunc(people, func(p PlexPerson) bool { return p.PlexUserID == l.PlexUserID })
			if i < 0 || people[i].Status != StatusReady || people[i].Kind != l.Kind {
				return PlexSending{}, fail(Invalid, "plex_user_not_ready")
			}
		}
	}
	now := stamp(s.now())
	var setBy *int64
	if who.UserID > 0 {
		setBy = &who.UserID
	}
	err = s.q.Transaction(ctx, func(q *db.Queries) error {
		cur, err := q.GetPlexConnection(ctx, id)
		if err != nil {
			return err
		}
		if cur.Generation != in.Generation {
			return fail(Conflict, "stale_generation")
		}
		for _, p := range in.People {
			n, err := q.SetPlexSendSwitch(ctx, db.SetPlexSendSwitchParams{SendWatched: db.BoolInt(p.Enabled), SendSetBy: setBy, SendSetAt: now, ConnectionID: id, UserID: p.UserID})
			if err != nil {
				return err
			}
			if n == 0 {
				return fail(Conflict, "stale_generation")
			}
		}
		return dropUnsendable(ctx, q, id, 0, now)
	})
	if err != nil {
		return PlexSending{}, err
	}
	users := make([]int64, 0, len(in.People))
	for _, p := range in.People {
		users = append(users, p.UserID)
	}
	s.publishSending(ctx, id, users...)
	s.signalSend()
	return s.Sending(ctx, id)
}

// dropUnsendable drops, and counts, the waiting rows of people on a
// connection who are no longer linked to the same Plex person with sending
// on: user 0 means everyone. Run in the transaction that changed it.
func dropUnsendable(ctx context.Context, q *db.Queries, connection, user int64, now string) error {
	drops, err := q.CountWaitingPlexSendsToDrop(ctx, db.CountWaitingPlexSendsToDropParams{ConnectionID: connection, UserID: user})
	if err != nil {
		return err
	}
	for _, d := range drops {
		if err := q.AddPlexSendCount(ctx, db.AddPlexSendCountParams{ConnectionID: d.ConnectionID, UserID: d.UserID, Outcome: OutcomeDropped, N: d.N}); err != nil {
			return err
		}
	}
	return q.DropWaitingPlexSendsFor(ctx, db.DropWaitingPlexSendsForParams{Now: now, ConnectionID: connection, UserID: user})
}

// RetrySending is Send again: marks that couldn't be sent wait again, for
// another seven days, for the people named or everyone.
func (s *Service) RetrySending(ctx context.Context, id int64, in PlexSendRetry) (PlexSendQueued, error) {
	if _, err := s.connection(ctx, id); err != nil {
		return PlexSendQueued{}, err
	}
	users := in.UserIDs
	if len(users) == 0 {
		users = []int64{0}
	}
	var queued int64
	now := stamp(s.now())
	err := s.q.Transaction(ctx, func(q *db.Queries) error {
		queued = 0
		for _, u := range users {
			counts, err := q.CountRetryablePlexSends(ctx, db.CountRetryablePlexSendsParams{ConnectionID: id, UserID: u})
			if err != nil {
				return err
			}
			for _, c := range counts {
				if err := q.AddPlexSendCount(ctx, db.AddPlexSendCountParams{ConnectionID: id, UserID: c.UserID, Outcome: OutcomeCouldntSend, N: -c.N}); err != nil {
					return err
				}
				queued += c.N
			}
			if err := q.RetryPlexSends(ctx, db.RetryPlexSendsParams{Now: now, ConnectionID: id, UserID: u}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return PlexSendQueued{}, err
	}
	if queued > 0 {
		s.publishSending(ctx, id, in.UserIDs...)
		s.signalSend()
	}
	return PlexSendQueued{Queued: queued}, nil
}

// MySending reads a person's own sending, on every server they are linked
// to.
func (s *Service) MySending(ctx context.Context, user int64) (MyPlexSending, error) {
	off, err := s.q.GetPlexSendPreference(ctx, user)
	if err != nil {
		return MyPlexSending{}, err
	}
	out := MyPlexSending{On: off == 0, Status: "ready", Recent: []PlexSendExample{}}
	links, err := s.q.ListPlexUserSendLinks(ctx, user)
	if err != nil {
		return MyPlexSending{}, err
	}
	since := stamp(s.now().Add(-sendWindow))
	for _, l := range links {
		var waiting int64
		holds, err := s.personCounts(ctx, l.ConnectionID, user, since, &waiting, &out.LastWeek)
		if err != nil {
			return MyPlexSending{}, err
		}
		out.Waiting += waiting
		if l.SendWatched == 1 {
			if !out.Available {
				out.Server, out.TurnedOnBy = l.ServerName, l.SetByName
			}
			out.Available = true
			c, err := s.connection(ctx, l.ConnectionID)
			if err != nil {
				return MyPlexSending{}, err
			}
			if st := personStatus(s.connectionStatus(ctx, c), c.Problem, waiting, holds); statusRank[st] > statusRank[out.Status] {
				out.Status = st
			}
		}
		for _, outcome := range sendOutcomes {
			ex, err := s.examples(ctx, l.ConnectionID, user, outcome, since, 10)
			if err != nil {
				return MyPlexSending{}, err
			}
			out.Recent = append(out.Recent, ex...)
		}
	}
	slices.SortStableFunc(out.Recent, func(a, b PlexSendExample) int { return b.At.Compare(a.At) })
	if len(out.Recent) > 10 {
		out.Recent = out.Recent[:10]
	}
	out.Sending = out.Available && out.On
	return out, nil
}

// SetMySending is a person's own switch. Off drops their waiting marks.
func (s *Service) SetMySending(ctx context.Context, user int64, in MyPlexSendingUpdate) (MyPlexSending, error) {
	links, err := s.q.ListPlexUserSendLinks(ctx, user)
	if err != nil {
		return MyPlexSending{}, err
	}
	now := stamp(s.now())
	err = s.q.Transaction(ctx, func(q *db.Queries) error {
		if err := q.SetPlexSendPreference(ctx, db.SetPlexSendPreferenceParams{UserID: user, Off: db.BoolInt(!in.On)}); err != nil {
			return err
		}
		if in.On {
			return nil
		}
		for _, l := range links {
			if err := dropUnsendable(ctx, q, l.ConnectionID, user, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return MyPlexSending{}, err
	}
	for _, l := range links {
		s.publishSending(ctx, l.ConnectionID, user)
	}
	return s.MySending(ctx, user)
}
