package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/plex"
)

// Marking is the probe's one write. It answers what Plex does when an item is
// marked played for a person: which request it takes, whether the view count
// rises each time, whether a position is cleared, whether Play History gains
// an entry, and whether marking for one person leaves the owner's own state
// alone. Each item is named by the caller, read first, and marked only if
// that person can read it.

const maxMarks = 5

var markEntry = regexp.MustCompile(`^(owner|home:[1-9][0-9]{0,18}|shared:[1-9][0-9]{0,18})=([1-9][0-9]{0,18})$`)

type markTarget struct {
	as     string // owner, home or shared
	userID int64  // the Plex user ID of a Home profile or invited account
	key    string // the item's rating key
}

type markConfig struct {
	targets []markTarget
	method  string
	twice   bool
	// watched also marks an item the person has watched or started. Off,
	// such an item is skipped: unmarking it afterwards would lose their count
	// or their place.
	watched bool
	// undo marks each item unplayed again once it has been read after the
	// mark, with the same person's credential.
	undo bool
}

// parseMarkConfig runs before any request. Its errors never include the
// environment's values.
func parseMarkConfig(getenv func(string) string) (markConfig, error) {
	cfg := markConfig{method: http.MethodPut}
	switch getenv("WMM_PLEX_PROBE_MARK_METHOD") {
	case "", http.MethodPut:
	case http.MethodGet:
		cfg.method = http.MethodGet
	default:
		return markConfig{}, errors.New("invalid mark method; use PUT or GET; no requests made")
	}
	switch getenv("WMM_PLEX_PROBE_MARK_TWICE") {
	case "", "0":
	case "1":
		cfg.twice = true
	default:
		return markConfig{}, errors.New("invalid mark twice setting; use 1 or leave it unset; no requests made")
	}
	switch getenv("WMM_PLEX_PROBE_MARK_WATCHED") {
	case "", "0":
	case "1":
		cfg.watched = true
	default:
		return markConfig{}, errors.New("invalid mark watched setting; use 1 or leave it unset; no requests made")
	}
	switch getenv("WMM_PLEX_PROBE_MARK_UNDO") {
	case "", "0":
	case "1":
		cfg.undo = true
	default:
		return markConfig{}, errors.New("invalid mark undo setting; use 1 or leave it unset; no requests made")
	}
	entries := strings.Split(getenv("WMM_PLEX_PROBE_MARKS"), ",")
	if len(entries) == 0 || len(entries) > maxMarks || entries[0] == "" {
		return markConfig{}, fmt.Errorf("give one to %d marks as who=ratingKey; no requests made", maxMarks)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		m := markEntry.FindStringSubmatch(entry)
		if m == nil || seen[m[1]] {
			return markConfig{}, errors.New("invalid or repeated mark; use owner=KEY, home:ID=KEY or shared:ID=KEY, one each; no requests made")
		}
		seen[m[1]] = true
		target := markTarget{as: m[1], key: m[2]}
		if who, id, ok := strings.Cut(m[1], ":"); ok {
			target.as = who
			target.userID, _ = strconv.ParseInt(id, 10, 64)
		}
		cfg.targets = append(cfg.targets, target)
	}
	return cfg, nil
}

// markState is what Plex says about the item for the person. The last viewed
// time is reported relative to the mark, never as a date.
type markState struct {
	ViewCount   *int64 `json:"viewCount"`
	HasPosition bool   `json:"hasPosition"`
	// PositionSeconds is the resume position, in whole seconds, when Plex
	// holds one.
	PositionSeconds *int64 `json:"positionSeconds,omitempty"`
	// SecondsAfterMark is the item's last viewed time minus the time just
	// before the first mark, in seconds; omitted when Plex gives none.
	SecondsAfterMark *int64 `json:"lastViewedSecondsAfterMark,omitempty"`
}

type markCall struct {
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
}

type markResult struct {
	As         string     `json:"as"`
	ItemType   string     `json:"itemType,omitempty"`
	Edition    bool       `json:"edition,omitempty"`
	Credential capability `json:"credential"`
	Before     *markState `json:"before,omitempty"`
	Mark       markCall   `json:"mark"`
	SecondMark *markCall  `json:"secondMark,omitempty"`
	After      *markState `json:"after,omitempty"`
	// OwnerStateUnchanged compares the owner's view count of the same item
	// before and after marking it for someone else.
	OwnerStateUnchanged *bool      `json:"ownerStateUnchanged,omitempty"`
	History             capability `json:"history"`
	// HistoryEntries counts Play History entries for this item and person
	// from just before the mark.
	HistoryEntries *int `json:"historyEntriesSinceMark,omitempty"`
	// Undo and AfterUndo report marking the item unplayed again, when asked.
	Undo      *markCall  `json:"undo,omitempty"`
	AfterUndo *markState `json:"afterUndo,omitempty"`
}

type markSession struct {
	deps       authProbeDeps
	opts       plex.Options
	origin     string
	machine    string
	owner      plex.Account
	cloud      plex.Credential
	resource   plex.Resource
	ownerToken string
	config     markConfig
}

func (s markSession) now() time.Time {
	if s.deps.now != nil {
		return s.deps.now()
	}
	return time.Now()
}

func (s markSession) run(ctx context.Context) ([]markResult, int) {
	results := make([]markResult, 0, len(s.config.targets))
	ownerPMS, err := plex.NewClient(s.origin, s.ownerToken, s.opts)
	if err != nil {
		return results, 1
	}
	identity, err := plex.NewClient(s.origin, "", s.opts)
	if err == nil {
		_, err = identity.VerifyIdentity(ctx, s.machine)
	}
	if err != nil {
		for _, t := range s.config.targets {
			results = append(results, markResult{As: t.as, Credential: capability{Status: "not_run", Reason: "pms_identity_" + plex.ErrorKind(err)}, Mark: markCall{Status: "not_run"}, History: capability{Status: "not_run"}})
		}
		return results, 1
	}
	inventory, inventoryErr := ownerPMS.HistoryAccounts(ctx)
	code := 0
	for _, t := range s.config.targets {
		result := s.mark(ctx, ownerPMS, inventory, inventoryErr, t)
		if result.Mark.Status != "accepted" || (result.SecondMark != nil && result.SecondMark.Status != "accepted") || result.After == nil || result.History.Status != "read_complete" ||
			(s.config.undo && (result.Undo == nil || result.Undo.Status != "accepted" || result.AfterUndo == nil)) {
			code = 1
		}
		results = append(results, result)
	}
	return results, code
}

func (s markSession) mark(ctx context.Context, ownerPMS *plex.Client, inventory []plex.HistoryAccount, inventoryErr error, t markTarget) markResult {
	result := markResult{As: t.as, Mark: markCall{Status: "not_run"}, History: capability{Status: "not_run"}}
	person, token, subject, err := s.personClient(ctx, ownerPMS, t)
	if err != nil {
		result.Credential = capability{Status: "failed", Reason: plex.ErrorKind(err)}
		return result
	}
	result.Credential = capability{Status: "derived"}
	before, err := person.Metadata(ctx, t.key)
	if err != nil {
		result.Mark = markCall{Status: "not_run", Reason: "item_" + plex.ErrorKind(err)}
		return result
	}
	if before.Type != "movie" && before.Type != "episode" {
		result.Mark = markCall{Status: "not_run", Reason: "unsupported_item_type"}
		return result
	}
	result.ItemType, result.Edition = before.Type, before.EditionTitle != ""
	if !s.config.watched {
		// Plex leaves the view count out of an item nobody has viewed, so a
		// missing count with no last viewed time is never viewed. A missing
		// count with a last viewed time is a state Plex hasn't explained.
		watched, known := before.Watched()
		switch {
		case !known && before.LastViewedAt != nil:
			result.Mark = markCall{Status: "not_run", Reason: "state_unknown"}
		case watched:
			result.Mark = markCall{Status: "not_run", Reason: "already_watched"}
		case before.ViewOffsetMS != nil && *before.ViewOffsetMS > 0:
			result.Mark = markCall{Status: "not_run", Reason: "in_progress"}
		}
		if result.Mark.Reason != "" {
			return result
		}
	}
	var ownerBefore *int64
	ownerRead := false
	if t.as != "owner" {
		ownerItem, err := ownerPMS.Metadata(ctx, t.key)
		if err != nil {
			result.Mark = markCall{Status: "not_run", Reason: "owner_item_" + plex.ErrorKind(err)}
			return result
		}
		ownerBefore, ownerRead = ownerItem.ViewCount, true
	}
	start := s.now().UTC().Truncate(time.Second)
	result.Before = state(before, start)
	result.Mark = call(person.MarkPlayed(ctx, t.key, s.config.method))
	if result.Mark.Status != "accepted" {
		return result
	}
	if s.config.twice {
		second := call(person.MarkPlayed(ctx, t.key, s.config.method))
		result.SecondMark = &second
	}
	// Give the server a moment to write what the mark changes.
	if err := s.deps.wait(ctx, 2*time.Second); err != nil {
		return result
	}
	if after, err := person.Metadata(ctx, t.key); err == nil {
		result.After = state(after, start)
	}
	if ownerRead {
		if ownerItem, err := ownerPMS.Metadata(ctx, t.key); err == nil {
			same := sameCount(ownerBefore, ownerItem.ViewCount)
			result.OwnerStateUnchanged = &same
		}
	}
	result.History = s.history(ctx, ownerPMS, inventory, inventoryErr, subject, before, start, &result)
	if s.config.undo {
		s.undo(ctx, person, token, t.key, start, &result)
	}
	return result
}

// undo marks the item unplayed again for the person, with the credential that
// marked it, and reads what Plex then holds.
func (s markSession) undo(ctx context.Context, person *plex.Client, token, key string, start time.Time, result *markResult) {
	undone := call(unmarkPlayed(ctx, s.origin, token, s.opts, key))
	result.Undo = &undone
	if undone.Status != "accepted" {
		return
	}
	if err := s.deps.wait(ctx, 2*time.Second); err != nil {
		return
	}
	if after, err := person.Metadata(ctx, key); err == nil {
		result.AfterUndo = state(after, start)
	}
}

// personClient gives the person's own server credential, as the import reads
// with it: the owner's, an invited account's shared credential, or a Home
// profile's own credential after a switch from the owner. A credential that
// turns out to be the owner's is refused for anyone else.
func (s markSession) personClient(ctx context.Context, ownerPMS *plex.Client, t markTarget) (*plex.Client, string, plex.Account, error) {
	if t.as == "owner" {
		return ownerPMS, s.ownerToken, s.owner, nil
	}
	if t.userID == s.owner.ID {
		return nil, "", plex.Account{}, &plex.Error{Kind: "identity_mismatch"}
	}
	account, err := plex.NewClient(s.deps.accountOrigin, s.cloud.Token(), s.opts)
	if err != nil {
		return nil, "", plex.Account{}, err
	}
	var token string
	switch t.as {
	case "shared":
		cred, err := account.SharedUserCredential(ctx, s.machine, t.userID)
		if err != nil {
			return nil, "", plex.Account{}, err
		}
		token = cred.Token()
	case "home":
		profile, err := account.SwitchHomeUser(ctx, t.userID, "")
		if err != nil {
			return nil, "", plex.Account{}, err
		}
		check, err := plex.NewClient(s.deps.accountOrigin, profile.Token(), s.opts)
		if err != nil {
			return nil, "", plex.Account{}, err
		}
		verified, err := check.Account(ctx)
		if err != nil {
			return nil, "", plex.Account{}, err
		}
		if verified.ID != t.userID {
			return nil, "", plex.Account{}, &plex.Error{Kind: "identity_mismatch"}
		}
		resources, err := plex.NewClient(s.deps.clientsOrigin, profile.Token(), s.opts)
		if err != nil {
			return nil, "", plex.Account{}, err
		}
		list, err := resources.Resources(ctx)
		if err != nil {
			return nil, "", plex.Account{}, err
		}
		matches := 0
		for _, r := range list {
			if r.MachineIdentifier == s.machine {
				matches++
				if !r.Owned {
					token = r.Credential.Token()
				}
			}
		}
		if matches != 1 {
			token = ""
		}
	}
	if token == "" || token == s.ownerToken || token == s.cloud.Token() {
		return nil, "", plex.Account{}, &plex.Error{Kind: "identity_mismatch"}
	}
	client, err := plex.NewClient(s.origin, token, s.opts)
	if err != nil {
		return nil, "", plex.Account{}, err
	}
	return client, token, plex.Account{ID: t.userID}, nil
}

// history counts the person's Play History entries for the item since the
// mark, read with the owner's credential and the person's history account.
func (s markSession) history(ctx context.Context, ownerPMS *plex.Client, inventory []plex.HistoryAccount, inventoryErr error, subject plex.Account, item plex.Item, start time.Time, result *markResult) capability {
	if inventoryErr != nil {
		return capability{Status: "failed", Reason: "inventory_" + plex.ErrorKind(inventoryErr)}
	}
	id, err := plex.ResolveHistoryIdentity(s.owner, s.resource, subject, inventory)
	if err != nil {
		return capability{Status: "failed", Reason: plex.ErrorKind(err)}
	}
	events, err := ownerPMS.History(ctx, plex.HistoryQuery{AccountID: int64(id.LocalID), SectionID: item.LibrarySectionID, Since: start.Add(-5 * time.Second)})
	if err != nil {
		return capability{Status: "failed", Reason: plex.ErrorKind(err)}
	}
	n := 0
	for _, e := range events.Events {
		if e.Item.RatingKey == item.RatingKey {
			n++
		}
	}
	result.HistoryEntries = &n
	return capability{Status: "read_complete"}
}

func state(item plex.Item, start time.Time) *markState {
	out := &markState{ViewCount: item.ViewCount, HasPosition: item.ViewOffsetMS != nil && *item.ViewOffsetMS > 0}
	if out.HasPosition {
		seconds := *item.ViewOffsetMS / 1000
		out.PositionSeconds = &seconds
	}
	if item.LastViewedAt != nil && *item.LastViewedAt > 0 {
		d := *item.LastViewedAt - start.Unix()
		out.SecondsAfterMark = &d
	}
	return out
}

func call(err error) markCall {
	if err == nil {
		return markCall{Status: "accepted"}
	}
	out := markCall{Status: "failed", Reason: plex.ErrorKind(err)}
	if pe, ok := errors.AsType[*plex.Error](err); ok {
		out.HTTPStatus = pe.StatusCode
	}
	return out
}

func sameCount(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
