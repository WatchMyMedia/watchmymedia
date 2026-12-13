// Package core is the Gateway every AI feature asks a model through, and
// what Settings reads and changes: the keys' records, the switches, each
// person's access, the server key's limit and the count of what was used.
//
// It decides whose key a call uses: the person's own when they have one
// and own keys are allowed, and then never the server's, even when theirs
// is refused; otherwise the server's when an admin lets them use it. A
// person's key is read from the key store only inside a call that person
// caused. Nothing here returns a key, and nothing logs one: a key leaves
// the store as a keystore.Secret and goes straight to the provider's
// client.
package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/ai/provider"
	"watchmymedia/server/internal/db"
)

// Options are what a Service is built from.
type Options struct {
	DB       *sql.DB
	Queries  *db.Queries
	Keys     *keystore.Store
	Provider *provider.Client
	Log      *slog.Logger
	// Changed tells apps that what a person has of AI may have changed, so
	// they read it again: that person's own devices, or everyone's when
	// userID is 0. Nil tells no one.
	Changed func(userID int64)
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Location is the time zone a month is counted in; nil is the
	// server's own.
	Location *time.Location
	// Timeout is how long a call may take; CheckTimeout how long asking a
	// provider for a key's models may. Zero is two minutes, and twenty
	// seconds.
	Timeout      time.Duration
	CheckTimeout time.Duration
}

// Service is the real ai.Gateway.
type Service struct {
	conn         *sql.DB
	q            *db.Queries
	keys         *keystore.Store
	provider     *provider.Client
	log          *slog.Logger
	changed      func(userID int64)
	now          func() time.Time
	loc          *time.Location
	timeout      time.Duration
	checkTimeout time.Duration
}

var _ ai.Gateway = (*Service)(nil)

// New builds the Gateway.
func New(o Options) *Service {
	s := &Service{conn: o.DB, q: o.Queries, keys: o.Keys, provider: o.Provider, log: o.Log, changed: o.Changed,
		now: o.Now, loc: o.Location, timeout: o.Timeout, checkTimeout: o.CheckTimeout}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.changed == nil {
		s.changed = func(int64) {}
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.loc == nil {
		s.loc = time.Local
	}
	if s.timeout <= 0 {
		s.timeout = 2 * time.Minute
	}
	if s.checkTimeout <= 0 {
		s.checkTimeout = 20 * time.Second
	}
	return s
}

// Access is what an admin allows a person.
const (
	AccessNone   = "none"
	AccessOwn    = "own"
	AccessServer = "server"
)

// view is what decides a call for one person, read at the time of asking.
type view struct {
	settings db.AiSetting
	// off holds the features an admin turned off; one not in it is on.
	off      map[ai.Feature]bool
	person   db.GetAIPersonRow
	switches map[ai.Feature]bool
	own      *db.AiKey
	server   *db.AiKey
}

func (s *Service) load(ctx context.Context, set db.AiSetting, userID int64) (*view, error) {
	v := &view{settings: set, off: map[ai.Feature]bool{}, switches: map[ai.Feature]bool{}}
	features, err := s.q.ListAIFeatureSwitches(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range features {
		v.off[ai.Feature(f.Feature)] = f.Enabled == 0
	}
	if v.person, err = s.q.GetAIPerson(ctx, userID); err != nil {
		return nil, fmt.Errorf("ai: account %d: %w", userID, err)
	}
	switches, err := s.q.ListAIUserSwitches(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, sw := range switches {
		v.switches[ai.Feature(sw.Feature)] = sw.Enabled == 1
	}
	if v.own, err = optional(s.q.GetAIUserKey(ctx, &userID)); err != nil {
		return nil, err
	}
	if v.server, err = optional(s.q.GetAIServerKey(ctx)); err != nil {
		return nil, err
	}
	return v, nil
}

func optional(k db.AiKey, err error) (*db.AiKey, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// accessOf is the access an admin set, or what the account starts with:
// admins the server's key, accounts with limits nothing, everyone else
// their own key.
func accessOf(isAdmin, limited bool, set string) string {
	switch {
	case set != "":
		return set
	case isAdmin:
		return AccessServer
	case limited:
		return AccessNone
	}
	return AccessOwn
}

func (v *view) access() string {
	return accessOf(v.person.IsAdmin == 1, v.person.Limited == 1, v.person.Access)
}

// switchOn is the person's own switch for a feature: on unless they turned
// it off, except Tonight, which sends what they watched and is off until
// they turn it on.
func (v *view) switchOn(f ai.Feature) bool {
	if on, set := v.switches[f]; set {
		return on
	}
	return f != ai.Tonight
}

// ownUsable is the person's own key while own keys are allowed. Turned
// off, it stays stored and unused.
func (v *view) ownUsable() *db.AiKey {
	if v.settings.OwnKeys == 1 {
		return v.own
	}
	return nil
}

// needsForm says whether a feature's calls fill a form. Every feature's
// do: the server checks what a model answers against what it sent, part by
// part, which takes an answer in parts. So on a model that fills no forms
// each feature is said to be unavailable, rather than failing when used.
func needsForm(f ai.Feature) bool { return f.Valid() }

// resolve is the key a call for the person and f uses, or why there is no
// call: the order the Gateway documents.
func (v *view) resolve(p ai.Person, f ai.Feature) (*db.AiKey, *ai.Error) {
	switch {
	case v.settings.Enabled == 0:
		return nil, ai.ErrOff
	case !f.Valid() || v.off[f]:
		return nil, ai.ErrFeatureOff
	case f.AdminOnly() && !p.Admin:
		return nil, ai.ErrAdminOnly
	case v.access() == AccessNone:
		return nil, ai.ErrNoAccess
	case !f.AdminOnly() && !v.switchOn(f):
		return nil, ai.ErrTurnedOff
	}
	k := v.ownUsable()
	if k == nil && v.access() == AccessServer {
		k = v.server
	}
	switch {
	case k == nil && v.access() == AccessOwn && v.settings.OwnKeys == 0:
		return nil, ai.ErrOwnKeysOff
	case k == nil:
		return nil, ai.ErrNoKey
	}
	key := keyOf(k)
	switch {
	case k.RefusedAt != "":
		// Theirs or the server's, a refused key is not tried again until
		// it is checked, and a person's own is never replaced by the
		// server's.
		return nil, &ai.Error{Reason: ai.ReasonKeyRefused, Key: &key, Detail: refusedWords(key.Provider, k.Refusal)}
	case needsForm(f) && !key.Forms:
		return nil, &ai.Error{Reason: ai.ReasonUnsupported, Key: &key}
	}
	return k, nil
}

func keyOf(k *db.AiKey) ai.Key {
	return ai.Key{
		Whose: ai.Whose(k.Whose), Provider: ai.Provider(k.Provider), Model: k.Model, ModelName: k.ModelName,
		Pictures: k.Pictures == 1, Forms: k.Forms == 1, Price: provider.PriceOf(ai.Provider(k.Provider), k.Model),
	}
}

// month is the calendar month t is in, in the server's time zone.
func (s *Service) month(t time.Time) (since, until time.Time) {
	y, m, _ := t.In(s.loc).Date()
	since = time.Date(y, m, 1, 0, 0, 0, 0, s.loc)
	return since, since.AddDate(0, 1, 0)
}

// budget is the server key's limit as it stands for one person.
type budget struct {
	// limit is the month's tokens for everyone and share one person's part
	// of it; zero is no limit.
	limit, share int64
	used, mine   int64
	until        time.Time
}

func (b budget) spent() bool      { return b.limit > 0 && b.used >= b.limit }
func (b budget) shareSpent() bool { return b.limit > 0 && b.mine >= b.share }

func (b budget) sharePercent() int {
	if b.share <= 0 {
		return 0
	}
	return int(min(b.mine*100/b.share, 100))
}

func shareOf(set db.AiSetting) int64 {
	return max(set.MonthlyTokens*set.SharePercent/100, 1)
}

func (s *Service) budget(ctx context.Context, set db.AiSetting, userID int64) (budget, error) {
	since, until := s.month(s.now())
	b := budget{limit: set.MonthlyTokens, until: until}
	if b.limit <= 0 {
		return b, nil
	}
	b.share = shareOf(set)
	var err error
	if b.used, err = s.q.SumAIServerTokens(ctx, db.SumAIServerTokensParams{Since: db.FormatTime(since), Until: db.FormatTime(until)}); err != nil {
		return b, err
	}
	b.mine, err = s.q.SumAIShareTokens(ctx, db.SumAIShareTokensParams{UserID: &userID, Since: db.FormatTime(since), Until: db.FormatTime(until)})
	return b, err
}

// limited is the limit's refusal of a call on the server's key: the month's
// limit reached, or the person's share of it. A call in a run, as Find
// matches makes them, counts toward the month and not against a share.
func limited(b budget, key ai.Key, inRun bool) *ai.Error {
	switch {
	case b.spent():
		return &ai.Error{Reason: ai.ReasonLimit, Key: &key, Until: b.until, Detail: "This server's AI key has reached its limit for the month."}
	case !inRun && b.shareSpent():
		return &ai.Error{Reason: ai.ReasonLimit, Key: &key, Until: b.until, Detail: "You have used your share of this server's AI key for the month."}
	}
	return nil
}

// Ready says which key a call for p and f would use now, or why Ask would
// refuse before calling.
func (s *Service) Ready(ctx context.Context, p ai.Person, f ai.Feature) (ai.Key, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return ai.Key{}, err
	}
	if set.Enabled == 0 {
		return ai.Key{}, ai.ErrOff
	}
	v, err := s.load(ctx, set, p.ID)
	if err != nil {
		return ai.Key{}, err
	}
	k, refusal := v.resolve(p, f)
	if refusal != nil {
		return ai.Key{}, refusal
	}
	key := keyOf(k)
	if key.Whose == ai.Server {
		b, err := s.budget(ctx, set, p.ID)
		if err != nil {
			return ai.Key{}, err
		}
		if refusal := limited(b, key, f == ai.Match); refusal != nil {
			return ai.Key{}, refusal
		}
	}
	return key, nil
}

var languageTag = regexp.MustCompile(`^[A-Za-z0-9]{2,8}(-[A-Za-z0-9]{1,8}){0,4}$`)

// Thinking is counted in what a model writes, so the cap sent leaves room
// for it above the answer the feature asked for.
var thinkingRoom = map[ai.Effort]int{ai.EffortLow: 2000, ai.EffortMedium: 4000, ai.EffortHigh: 8000}

const (
	defaultAnswer = 2000
	maxWritten    = 16000
)

// Ask makes one call for p and feature f, on the key p's calls use, and
// counts it.
func (s *Service) Ask(ctx context.Context, p ai.Person, f ai.Feature, r ai.Request) (ai.Reply, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return ai.Reply{}, err
	}
	if set.Enabled == 0 {
		return ai.Reply{}, ai.ErrOff
	}
	v, err := s.load(ctx, set, p.ID)
	if err != nil {
		return ai.Reply{}, err
	}
	k, refusal := v.resolve(p, f)
	if refusal != nil {
		return ai.Reply{}, refusal
	}
	key := keyOf(k)
	fail := func(reason ai.Reason, detail string) *ai.Error {
		return &ai.Error{Reason: reason, Key: &key, Detail: ai.Sentence(detail)}
	}
	switch {
	case strings.TrimSpace(r.Instructions) == "" || (r.Input == "" && r.Shared == ""):
		return ai.Reply{}, errors.New("ai: a request needs instructions and input")
	case (len(r.Schema) > 0 && !key.Forms) || (len(r.Picture) > 0 && !key.Pictures):
		return ai.Reply{}, fail(ai.ReasonUnsupported, "")
	}
	if len(r.Schema) > 0 {
		// A schema one provider would refuse is the feature's mistake,
		// found here whichever provider the key is from.
		if err := ai.CheckSchema(r.Schema); err != nil {
			return ai.Reply{}, err
		}
	}
	if key.Whose == ai.Server {
		b, err := s.budget(ctx, set, p.ID)
		if err != nil {
			return ai.Reply{}, err
		}
		if refusal := limited(b, key, r.Run != ""); refusal != nil {
			return ai.Reply{}, refusal
		}
	}
	name := key.Provider.Name()
	// The one place a key is read for a call: after everything above has
	// said this person's call uses this key.
	secret, err := s.secret(k)
	if err != nil {
		s.refuse(ctx, k, provider.KindRefused)
		return ai.Reply{}, fail(ai.ReasonKeyRefused, "The key is no longer stored on this server. Add it again.")
	}

	call := provider.Call{
		Model: k.Model, Instructions: r.Instructions, Shared: r.Shared, Input: r.Input, Picture: r.Picture, Schema: r.Schema,
		Effort: r.Effort, CacheKey: r.CacheKey,
	}
	if languageTag.MatchString(r.Language) {
		call.Instructions += "\n\nAnswer in the language with the BCP 47 tag " + r.Language + "."
	}
	if call.Effort != ai.EffortLow && call.Effort != ai.EffortMedium && call.Effort != ai.EffortHigh {
		call.Effort = ai.EffortMedium
	}
	answer := r.MaxTokens
	if answer <= 0 {
		answer = defaultAnswer
	}
	call.MaxTokens = min(answer+thinkingRoom[call.Effort], maxWritten)

	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	started := time.Now()
	res, err := s.provider.Ask(callCtx, provider.Credential{Provider: key.Provider, Key: secret, Address: k.Address}, call)
	// Read before the cancel, after which the context always has an error.
	timedOut := errors.Is(callCtx.Err(), context.DeadlineExceeded)
	cancel()
	took := time.Since(started)

	reply := ai.Reply{Stop: res.Stop, Usage: res.Usage, Key: key}
	outcome := "ok"
	var failure *ai.Error
	switch kind := provider.KindOf(err); {
	case err == nil && len(r.Schema) > 0:
		form, ok := formOf(res.Text)
		switch {
		case ok:
			reply.Form = form
		case res.Stop == ai.StopLength:
			outcome, failure = "provider", fail(ai.ReasonProvider, name+"'s answer was too long to finish.")
		default:
			outcome, failure = "provider", fail(ai.ReasonProvider, name+" answered without filling in the form.")
		}
	case err == nil:
		reply.Text = res.Text
		if res.Stop == ai.StopLength {
			outcome = "length"
		}
	case kind == provider.KindDeclined:
		outcome, failure = "declined", fail(ai.ReasonDeclined, name+" declined to answer this.")
	case kind == provider.KindRefused || kind == provider.KindNoCredit:
		outcome, failure = "key-refused", fail(ai.ReasonKeyRefused, refusedWords(key.Provider, string(kind)))
		s.refuse(ctx, k, kind)
	case kind == provider.KindUnreachable && timedOut:
		outcome, failure = "provider", fail(ai.ReasonProvider, name+" didn't answer in time.")
	case kind == provider.KindUnreachable:
		outcome, failure = "provider", fail(ai.ReasonProvider, "The server couldn't reach "+name+".")
	case kind == provider.KindNoQuota:
		// Not the key's fault and not a moment's wait: the key stays in
		// use, and the words say what would get an answer.
		outcome, failure = "provider", fail(ai.ReasonProvider, name+" won't answer with "+provider.NameOf(key.Provider, k.Model)+
			" on this key's plan. Choose another model, or check the plan with "+name+".")
	case kind == provider.KindBusy:
		outcome, failure = "provider", fail(ai.ReasonProvider, name+" is busy. Try again in a moment.")
	default:
		outcome, failure = "provider", fail(ai.ReasonProvider, name+" couldn't answer.")
	}
	if failure != nil && err != nil {
		// The provider's own words, with the key already taken out, are
		// for the log; people get the server's.
		failure.Err = err
	}
	s.count(ctx, set, p.ID, f, k, r.Run, res.Usage, outcome, took, err)
	if failure != nil {
		return ai.Reply{Usage: res.Usage, Key: key}, failure
	}
	return reply, nil
}

// secret reads a key from the store. An address that takes no key has no
// file.
func (s *Service) secret(k *db.AiKey) (keystore.Secret, error) {
	if k.KeyRef == "" {
		return keystore.Secret{}, nil
	}
	return s.keys.Get(k.KeyRef)
}

// formOf is a filled form from an answer: a JSON object, out of the fence
// some models put around one.
func formOf(text string) (json.RawMessage, bool) {
	text = strings.TrimSpace(text)
	if rest, fenced := strings.CutPrefix(text, "```"); fenced {
		if _, body, ok := strings.Cut(rest, "\n"); ok {
			text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), "```"))
		}
	}
	if !strings.HasPrefix(text, "{") || !json.Valid([]byte(text)) {
		return nil, false
	}
	return json.RawMessage(text), true
}

func refusedWords(p ai.Provider, refusal string) string {
	if refusal == string(provider.KindNoCredit) {
		return ai.Sentence(p.Name() + " won't answer with this key until its account has credit.")
	}
	return ai.Sentence(p.Name() + " refused the key.")
}

// refuse marks a key as refused by its provider, so nothing is asked with
// it until it is checked again, and tells whoever it is in use for.
func (s *Service) refuse(ctx context.Context, k *db.AiKey, kind provider.Kind) {
	ctx = context.WithoutCancel(ctx)
	refusal := string(provider.KindRefused)
	if kind == provider.KindNoCredit {
		refusal = string(kind)
	}
	if err := s.q.SetAIKeyRefused(ctx, db.SetAIKeyRefusedParams{RefusedAt: db.FormatTime(s.now()), Refusal: refusal, ID: k.ID}); err != nil {
		s.log.WarnContext(ctx, "could not mark an AI key refused", "whose", k.Whose, "err", err)
		return
	}
	s.keyChanged(k)
}

// keyChanged tells the people a key is in use for.
func (s *Service) keyChanged(k *db.AiKey) {
	if k.UserID != nil {
		s.changed(*k.UserID)
		return
	}
	s.changed(0)
}

// count records a call that reached a provider: when, for whom, whose key,
// the feature, the model, the tokens, how it ended and how long it took.
// Never what was sent or what came back. It runs to the end even when the
// person has left, since the tokens were used either way.
func (s *Service) count(ctx context.Context, set db.AiSetting, userID int64, f ai.Feature, k *db.AiKey, run string, u ai.Usage, outcome string, took time.Duration, cause error) {
	ctx = context.WithoutCancel(ctx)
	now := s.now()
	err := s.q.InsertAICall(ctx, db.InsertAICallParams{
		At: db.FormatTime(now), UserID: &userID, Whose: k.Whose, Feature: string(f), Provider: k.Provider, Model: k.Model,
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
		Outcome: outcome, DurationMs: took.Milliseconds(), Run: run,
	})
	if err != nil {
		s.log.WarnContext(ctx, "could not count an AI call", "err", err)
	}
	if outcome != "key-refused" {
		if err := s.q.TouchAIKey(ctx, db.TouchAIKeyParams{LastUsedAt: db.FormatTime(now), ID: k.ID}); err != nil {
			s.log.WarnContext(ctx, "could not note an AI key's use", "err", err)
		}
	}
	if k.Whose != string(ai.Server) {
		// Of a person's own key the server's log says that a call failed,
		// and nothing of where the key is from or what it was used for.
		if cause != nil {
			s.log.WarnContext(ctx, "an AI call on a person's own key failed", "user_id", userID, "outcome", outcome)
		}
		return
	}
	attrs := []any{"feature", string(f), "provider", k.Provider, "model", k.Model, "user_id", userID,
		"tokens", u.Tokens(), "outcome", outcome, "ms", took.Milliseconds()}
	if cause != nil {
		s.log.WarnContext(ctx, "an AI call on the server's key failed", append(attrs, "err", cause)...)
	} else {
		s.log.DebugContext(ctx, "AI call on the server's key", attrs...)
	}
	if set.MonthlyTokens <= 0 || u.Tokens() == 0 {
		return
	}
	// Tell apps when this call used up the month or the person's share,
	// so their pages say so before the next question does.
	b, err := s.budget(ctx, set, userID)
	if err != nil {
		return
	}
	switch {
	case b.spent() && b.used-u.Tokens() < b.limit:
		if err := s.q.SetAILimitReached(ctx, db.FormatTime(now)); err != nil {
			s.log.WarnContext(ctx, "could not note the AI limit reached", "err", err)
		}
		s.changed(0)
	case run == "" && b.shareSpent() && b.mine-u.Tokens() < b.share:
		s.changed(userID)
	}
}

// Status is what p has of the AI features now.
func (s *Service) Status(ctx context.Context, p ai.Person) (ai.Status, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return ai.Status{}, err
	}
	if set.Enabled == 0 {
		// One read, and the reply every app has always had.
		return ai.OffStatus(), nil
	}
	v, err := s.load(ctx, set, p.ID)
	if err != nil {
		return ai.Status{}, err
	}
	return s.status(ctx, v, p)
}

func (s *Service) status(ctx context.Context, v *view, p ai.Person) (ai.Status, error) {
	st := ai.Status{Features: make([]ai.FeatureStatus, 0, len(ai.Features))}
	var inUse *db.AiKey
	own := v.ownUsable()
	switch {
	case v.access() == AccessNone:
		st.State = ai.StateNoAccess
	case own != nil && own.RefusedAt != "":
		st.State, inUse = ai.StateFailing, own
	case own != nil:
		st.State, inUse = ai.StateOwn, own
	case v.access() == AccessServer && v.server != nil:
		st.State, inUse = ai.StateServer, v.server
	default:
		st.State = ai.StateNone
	}
	var b budget
	if inUse != nil {
		key := keyOf(inUse)
		st.Key = &ai.StatusKey{Whose: string(key.Whose), Provider: string(key.Provider), ProviderName: key.Provider.Name(),
			Model: key.Model, ModelName: key.ModelName, Pictures: key.Pictures}
		if key.Whose == ai.Server {
			var err error
			if b, err = s.budget(ctx, v.settings, p.ID); err != nil {
				return ai.Status{}, err
			}
			if b.limit > 0 {
				st.Share = &ai.Share{UsedPercent: b.sharePercent(), Until: b.until.UTC()}
			}
		}
	}
	for _, f := range ai.Features {
		fs := ai.FeatureStatus{Feature: string(f)}
		if _, refusal := v.resolve(p, f); refusal != nil {
			fs.Reason = string(refusal.Reason)
		} else {
			fs.Available = true
			if b.spent() || (f != ai.Match && b.shareSpent()) {
				until := b.until.UTC()
				fs.Until = &until
			}
		}
		st.Features = append(st.Features, fs)
	}
	admin, err := s.q.GetAIAdminName(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ai.Status{}, err
	}
	st.Admin = admin
	return st, nil
}
