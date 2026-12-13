package core_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/core"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/ai/provider/providertest"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

// zone is the server's time zone in these tests, five hours behind UTC, so
// a month that has turned in UTC has not turned here.
var zone = time.FixedZone("test", -5*3600)

// env is a Gateway on a fresh database, a key store in a temporary folder
// and the stand-in providers, with three accounts: an admin, a member and
// an account with limits.
type env struct {
	t     *testing.T
	conn  *sql.DB
	q     *db.Queries
	dir   string
	stand *providertest.Server
	svc   *core.Service
	log   *syncBuffer

	mu      sync.Mutex
	now     time.Time
	changed []int64

	admin, member, kid ai.Person
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func newEnv(t *testing.T, adjust ...func(*core.Options)) *env {
	t.Helper()
	conn, q := dbtest.Open(t)
	e := &env{t: t, conn: conn, q: q, dir: t.TempDir(), stand: providertest.New(t), log: &syncBuffer{},
		now: time.Date(2026, 12, 10, 20, 0, 0, 0, zone)}
	keys, err := keystore.Open(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	o := core.Options{
		DB: conn, Queries: q, Keys: keys, Provider: e.stand.Client(), Location: zone,
		Log: slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now: func() time.Time {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.now
		},
		Changed: func(userID int64) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.changed = append(e.changed, userID)
		},
	}
	for _, a := range adjust {
		a(&o)
	}
	e.svc = core.New(o)
	e.admin = ai.Person{ID: e.user("Robin", true), Admin: true}
	e.member = ai.Person{ID: e.user("Jordan", false)}
	e.kid = ai.Person{ID: e.user("Sam", false)}
	if _, err := conn.ExecContext(t.Context(), `INSERT INTO user_limits (user_id) VALUES (?)`, e.kid.ID); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) user(name string, admin bool) int64 {
	e.t.Helper()
	u, err := e.q.CreateUser(e.t.Context(), db.CreateUserParams{Name: name, PasswordHash: "x", IsAdmin: flag(admin)})
	if err != nil {
		e.t.Fatal(err)
	}
	return u.ID
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (e *env) setNow(t time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = t
}

// told is who was told their AI changed since the last time it was asked.
func (e *env) told() []int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.changed
	e.changed = nil
	return out
}

func anthropic() core.KeyInput {
	return core.KeyInput{Provider: ai.Anthropic, Key: keystore.NewSecret(providertest.AnthropicKey)}
}

func openAI() core.KeyInput {
	return core.KeyInput{Provider: ai.OpenAI, Key: keystore.NewSecret(providertest.OpenAIKey)}
}

// turnOn turns AI on with every feature, own keys allowed and the server's
// key from the Anthropic stand-in, as an admin would.
func (e *env) turnOn(adjust ...func(*core.TurnOnInput)) {
	e.t.Helper()
	key := anthropic()
	in := core.TurnOnInput{Features: ai.Features, Key: &key, Model: "claude-opus-5-5", OwnKeysAllowed: true}
	for _, a := range adjust {
		a(&in)
	}
	if err := e.svc.TurnOn(e.t.Context(), in); err != nil {
		e.t.Fatalf("turn on: %v", err)
	}
	e.told()
}

func (e *env) ask(p ai.Person, f ai.Feature, adjust ...func(*ai.Request)) (ai.Reply, error) {
	r := ai.Request{Instructions: "Answer in a sentence.", Input: "What happened so far?"}
	for _, a := range adjust {
		a(&r)
	}
	return e.svc.Ask(e.t.Context(), p, f, r)
}

// lastKey is the key the stand-in's latest call carried.
func (e *env) lastKey() string {
	calls := e.stand.Calls()
	if len(calls) == 0 {
		return ""
	}
	return calls[len(calls)-1].Key
}

func (e *env) state(p ai.Person) ai.Status {
	e.t.Helper()
	s, err := e.svc.Status(e.t.Context(), p)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

// matchForm is a form the stand-in's answers in TestLimit fill.
var matchForm = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["match"],"properties":{"match":{"type":"integer"}}}`)

// detail is the words for people in a failed call.
func detail(err error) string {
	if failure, ok := errors.AsType[*ai.Error](err); ok {
		return failure.Detail
	}
	return ""
}

func reason(s ai.Status, f ai.Feature) string {
	for _, fs := range s.Features {
		if fs.Feature == string(f) {
			if fs.Available {
				return ""
			}
			return fs.Reason
		}
	}
	return "missing"
}

// A server whose admin never turned AI on asks nothing of anyone.
func TestOffUntilTurnedOn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if s := e.state(e.admin); s.State != ai.StateOff || len(s.Features) != len(ai.Features) {
		t.Errorf("status = %+v, want off", s)
	}
	if _, err := e.ask(e.admin, ai.Recap); !errors.Is(err, ai.ErrOff) {
		t.Errorf("ask = %v, want off", err)
	}
	if _, err := e.svc.Ready(t.Context(), e.admin, ai.Recap); !errors.Is(err, ai.ErrOff) {
		t.Errorf("ready = %v, want off", err)
	}
	if err := e.svc.SaveOwnKey(t.Context(), e.member.ID, openAI(), "gpt-6.2-sol"); !errors.Is(err, ai.ErrOff) {
		t.Errorf("saving a key while off = %v, want off", err)
	}
	if err := e.svc.SaveServerKey(t.Context(), anthropic(), "claude-opus-5-5"); !errors.Is(err, core.ErrAIOff) {
		t.Errorf("saving the server's key while off = %v", err)
	}
	if len(e.stand.Calls()) != 0 || e.stand.Listings() != 0 {
		t.Errorf("a server with AI off called a provider: %d calls, %d listings", len(e.stand.Calls()), e.stand.Listings())
	}

	// Turned on and off again, nothing is asked and everything is kept.
	e.turnOn()
	if err := e.svc.TurnOff(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := e.told(); !slices.Equal(got, []int64{0}) {
		t.Errorf("turning off told %v, want everyone", got)
	}
	if _, err := e.ask(e.admin, ai.Recap); !errors.Is(err, ai.ErrOff) {
		t.Errorf("ask after turning off = %v, want off", err)
	}
	sv, err := e.svc.Server(t.Context())
	if err != nil || sv.On || sv.Key == nil || sv.Key.Model != "claude-opus-5-5" {
		t.Errorf("after turning off = %+v, %v, want off with the key kept", sv, err)
	}
}

// Whose key a call uses: the person's own when they have one, and then
// never the server's; otherwise the server's when an admin allows it.
func TestWhoseKey(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.turnOn()
	other := ai.Person{ID: e.user("Casey", false)}

	reply, err := e.ask(e.admin, ai.Recap)
	if err != nil || reply.Text != "An answer." || reply.Key.Whose != ai.Server || reply.Key.Provider != ai.Anthropic || reply.Key.Model != "claude-opus-5-5" || reply.Key.Price == nil {
		t.Fatalf("an admin's ask = %+v, %v, want an answer on the server's key", reply, err)
	}
	if e.lastKey() != providertest.AnthropicKey {
		t.Errorf("the admin's call carried another key")
	}

	// A member starts on their own key only, and has none.
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrNoKey) {
		t.Errorf("a member with no key = %v, want no key", err)
	}
	if s := e.state(e.member); s.State != ai.StateNone || reason(s, ai.Recap) != string(ai.ReasonNoKey) || s.Admin != "Robin" {
		t.Errorf("a member with no key: %+v", s)
	}
	// An account with limits starts with nothing.
	if _, err := e.ask(e.kid, ai.Recap); !errors.Is(err, ai.ErrNoAccess) {
		t.Errorf("an account with limits = %v, want no access", err)
	}
	if s := e.state(e.kid); s.State != ai.StateNoAccess {
		t.Errorf("an account with limits: %+v", s)
	}

	// Allowed the server's key, the member's calls use it.
	if err := e.svc.SetAccess(ctx, e.member.ID, core.AccessServer); err != nil {
		t.Fatal(err)
	}
	if got := e.told(); !slices.Equal(got, []int64{e.member.ID}) {
		t.Errorf("a change of access told %v, want the member", got)
	}
	if reply, err := e.ask(e.member, ai.Recap); err != nil || reply.Key.Whose != ai.Server || e.lastKey() != providertest.AnthropicKey {
		t.Errorf("a member on the server's key = %+v, %v", reply.Key, err)
	}
	if s := e.state(e.member); s.State != ai.StateServer || s.Key == nil || s.Key.ModelName != "Claude Opus 5.5" || s.Share == nil {
		t.Errorf("a member on the server's key: %+v", s)
	}

	// With a key of their own, theirs is used instead.
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, openAI(), "gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	if got := e.told(); !slices.Equal(got, []int64{e.member.ID}) {
		t.Errorf("saving a key told %v, want its owner", got)
	}
	reply, err = e.ask(e.member, ai.Recap)
	if err != nil || reply.Key.Whose != ai.Own || reply.Key.Provider != ai.OpenAI || e.lastKey() != providertest.OpenAIKey {
		t.Fatalf("a member with their own key = %+v, %v", reply.Key, err)
	}
	if s := e.state(e.member); s.State != ai.StateOwn || s.Key.Provider != "openai" || s.Share != nil {
		t.Errorf("a member on their own key: %+v", s)
	}
	// Nobody else's call uses it: the admin's stay on the server's, and a
	// person with no key has no key.
	if _, err := e.ask(e.admin, ai.Recap); err != nil || e.lastKey() != providertest.AnthropicKey {
		t.Errorf("the admin's call after a member saved a key: %v, on another key", err)
	}
	if _, err := e.ask(other, ai.Recap); !errors.Is(err, ai.ErrNoKey) {
		t.Errorf("another member = %v, want no key", err)
	}

	// The provider refuses the member's key: the call fails, and the
	// server's key is not used in its place.
	e.stand.Refuse(providertest.OpenAIKey)
	before := len(e.stand.Calls())
	_, err = e.ask(e.member, ai.Recap)
	failure, ok := errors.AsType[*ai.Error](err)
	if !ok || failure.Reason != ai.ReasonKeyRefused || failure.Key == nil || failure.Key.Whose != ai.Own || failure.Detail != "OpenAI refused the key." {
		t.Fatalf("a refused own key = %v, want key-refused on their own key", err)
	}
	calls := e.stand.Calls()
	if len(calls) != before+1 || calls[before].Key != providertest.OpenAIKey {
		t.Errorf("after a refusal the server made %d calls, the last on another key", len(calls)-before)
	}
	if got := e.told(); !slices.Equal(got, []int64{e.member.ID}) {
		t.Errorf("a refused key told %v, want its owner", got)
	}
	if s := e.state(e.member); s.State != ai.StateFailing || reason(s, ai.Recap) != string(ai.ReasonKeyRefused) {
		t.Errorf("a member whose key is refused: %+v", s)
	}
	// It is not tried again until it is checked.
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrKeyRefused) || len(e.stand.Calls()) != before+1 {
		t.Errorf("a second ask on a refused key = %v, with %d more calls", err, len(e.stand.Calls())-before-1)
	}
	// Checked while the provider still refuses it, it stays refused.
	if err := e.svc.RecheckKey(ctx, &e.member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrKeyRefused) {
		t.Errorf("after a check the provider failed = %v", err)
	}
	// Checked once the provider knows it again, it works.
	e.stand.Accept(providertest.OpenAIKey)
	e.told()
	if err := e.svc.RecheckKey(ctx, &e.member.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.told(); !slices.Equal(got, []int64{e.member.ID}) {
		t.Errorf("a key that works again told %v", got)
	}
	if _, err := e.ask(e.member, ai.Recap); err != nil || e.lastKey() != providertest.OpenAIKey {
		t.Errorf("after a check that passed = %v", err)
	}

	// A key whose account has no credit is refused the same way.
	e.stand.NoCredit(providertest.OpenAIKey)
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrKeyRefused) {
		t.Errorf("a key with no credit = %v", err)
	}
	mine, err := e.svc.Mine(ctx, e.member)
	if err != nil || mine.OwnKey == nil || mine.OwnKey.RefusedAt == nil || mine.OwnKey.Refusal != "no-credit" || mine.OwnKey.Last4 != "bbbb" {
		t.Errorf("the member's page = %+v, %v", mine.OwnKey, err)
	}
	e.stand.Accept(providertest.OpenAIKey)
	if err := e.svc.RecheckKey(ctx, &e.member.ID); err != nil {
		t.Fatal(err)
	}

	// Own keys turned off: the key stays stored, unused, and the member
	// is back on the server's.
	off := false
	if err := e.svc.Update(ctx, core.UpdateInput{OwnKeysAllowed: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ask(e.member, ai.Recap); err != nil || e.lastKey() != providertest.AnthropicKey {
		t.Errorf("with own keys off = %v, on another key", err)
	}
	if mine, err := e.svc.Mine(ctx, e.member); err != nil || mine.OwnKey == nil || mine.OwnKeysAllowed || !mine.ServerKey {
		t.Errorf("with own keys off the member's page = %+v, %v", mine, err)
	}
	if err := e.svc.SaveOwnKey(ctx, other.ID, openAI(), "gpt-6.2-sol"); !errors.Is(err, ai.ErrOwnKeysOff) {
		t.Errorf("saving a key with own keys off = %v", err)
	}
	// On their own key only, with own keys off, there is nothing to use.
	if err := e.svc.SetAccess(ctx, e.member.ID, core.AccessOwn); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrOwnKeysOff) {
		t.Errorf("own key only with own keys off = %v", err)
	}

	// The server's key refused: the features on it stop for everyone on
	// it, and the admin is told with everyone.
	e.stand.Refuse(providertest.AnthropicKey)
	e.told()
	if _, err := e.ask(e.admin, ai.Recap); !errors.Is(err, ai.ErrKeyRefused) {
		t.Errorf("the server's key refused = %v", err)
	}
	if got := e.told(); !slices.Equal(got, []int64{0}) {
		t.Errorf("the server's key refused told %v, want everyone", got)
	}
}

// The master switch, a feature's switch, the features for admins, and each
// person's own switches.
func TestSwitches(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.turnOn(func(in *core.TurnOnInput) {
		in.Features = []ai.Feature{ai.Match, ai.Ask, ai.Recap, ai.Tonight}
		in.People = []core.PersonAccess{{UserID: e.member.ID, Access: core.AccessServer}}
	})

	// Features left out of turning on start off.
	if _, err := e.ask(e.admin, ai.Scene); !errors.Is(err, ai.ErrFeatureOff) {
		t.Errorf("a feature not turned on = %v", err)
	}
	if _, err := e.ask(e.admin, ai.Feature("poems")); !errors.Is(err, ai.ErrFeatureOff) {
		t.Errorf("a feature that doesn't exist = %v", err)
	}
	if err := e.svc.Update(ctx, core.UpdateInput{Features: map[ai.Feature]bool{ai.Scene: true, ai.Ask: false}}); err != nil {
		t.Fatal(err)
	}
	if got := e.told(); !slices.Equal(got, []int64{0}) {
		t.Errorf("a feature's switch told %v, want everyone", got)
	}
	if _, err := e.ask(e.member, ai.Scene); err != nil {
		t.Errorf("a feature turned on = %v", err)
	}
	if _, err := e.ask(e.member, ai.Ask); !errors.Is(err, ai.ErrFeatureOff) {
		t.Errorf("a feature turned off = %v", err)
	}

	// Fix matches is for admins, and for an admin acting as one.
	if _, err := e.ask(e.member, ai.Match); !errors.Is(err, ai.ErrAdminOnly) {
		t.Errorf("a member's Fix matches = %v", err)
	}
	if _, err := e.ask(ai.Person{ID: e.admin.ID}, ai.Match); !errors.Is(err, ai.ErrAdminOnly) {
		t.Errorf("an admin away from an admin network = %v", err)
	}
	if _, err := e.ask(e.admin, ai.Match, func(r *ai.Request) { r.Schema = matchForm }); !errors.Is(err, ai.ErrProvider) {
		// The stand-in answers with text, which is not a form.
		t.Errorf("text where a form was asked for = %v, want the provider's failure", err)
	}

	// A person's own switches: on to begin with, except Tonight.
	if _, err := e.ask(e.member, ai.Tonight); !errors.Is(err, ai.ErrTurnedOff) {
		t.Errorf("Tonight before the person turned it on = %v", err)
	}
	if err := e.svc.SetSwitches(ctx, e.member.ID, map[ai.Feature]bool{ai.Tonight: true, ai.Recap: false}); err != nil {
		t.Fatal(err)
	}
	if got := e.told(); !slices.Equal(got, []int64{e.member.ID}) {
		t.Errorf("a person's switch told %v, want them", got)
	}
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrTurnedOff) {
		t.Errorf("a feature the person turned off = %v", err)
	}
	if s := e.state(e.member); reason(s, ai.Recap) != string(ai.ReasonTurnedOff) || reason(s, ai.Tonight) != "" || reason(s, ai.Match) != string(ai.ReasonAdminOnly) || reason(s, ai.Ask) != string(ai.ReasonFeatureOff) {
		t.Errorf("the member's features: %+v", s.Features)
	}
	// The admin's own stay as they were.
	if _, err := e.ask(e.admin, ai.Recap); err != nil {
		t.Errorf("another person's switch turned the admin's off: %v", err)
	}
	mine, err := e.svc.Mine(ctx, e.member)
	if err != nil {
		t.Fatal(err)
	}
	// Ask is off for the server, so it has no switch to show.
	want := []core.Switch{{Feature: ai.Recap, On: false}, {Feature: ai.Scene, On: true}, {Feature: ai.Tonight, On: true}}
	if !slices.Equal(mine.Switches, want) {
		t.Errorf("the member's switches = %+v, want %+v", mine.Switches, want)
	}
	// No switch of one's own for an admin feature, or one turned off.
	var invalid *core.Invalid
	if err := e.svc.SetSwitches(ctx, e.member.ID, map[ai.Feature]bool{ai.Match: true}); !errors.As(err, &invalid) {
		t.Errorf("a switch for an admin feature = %v", err)
	}
	if err := e.svc.SetSwitches(ctx, e.member.ID, map[ai.Feature]bool{ai.Ask: true}); !errors.Is(err, ai.ErrFeatureOff) {
		t.Errorf("a switch for a feature that is off = %v", err)
	}
	if err := e.svc.SetSwitches(ctx, e.kid.ID, map[ai.Feature]bool{ai.Recap: true}); !errors.Is(err, ai.ErrNoAccess) {
		t.Errorf("a switch for a person with no AI = %v", err)
	}

	// Access none turns everything off for the person, whatever they set.
	if err := e.svc.SetAccess(ctx, e.member.ID, core.AccessNone); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ask(e.member, ai.Tonight); !errors.Is(err, ai.ErrNoAccess) {
		t.Errorf("a person with access none = %v", err)
	}
	if mine, err := e.svc.Mine(ctx, e.member); err != nil || len(mine.Switches) != 0 || mine.OwnKeysAllowed {
		t.Errorf("the page of a person with access none = %+v, %v", mine, err)
	}
}

// The server key's limit: a month's tokens, each person's share of it, and
// runs that count toward the month and not against a share. A person's own
// key has no limit here.
func TestLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	// Late on New Year's Eve here, already January in UTC.
	e.setNow(time.Date(2026, 12, 31, 22, 0, 0, 0, zone))
	e.turnOn(func(in *core.TurnOnInput) {
		in.Limit = &core.LimitInput{MonthlyTokens: 1000, SharePercent: 20}
		in.People = []core.PersonAccess{{UserID: e.member.ID, Access: core.AccessServer}}
	})
	e.stand.Answer = func(providertest.Call) providertest.Reply {
		return providertest.Reply{Text: "An answer.", Usage: ai.Usage{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 30}}
	}
	january := time.Date(2027, 1, 1, 0, 0, 0, 0, zone)

	// 150 tokens a call against a share of 200: the second call takes
	// the member past it, and is answered; the third is refused.
	for i := range 2 {
		if _, err := e.ask(e.member, ai.Recap); err != nil {
			t.Fatalf("call %d inside the share = %v", i+1, err)
		}
	}
	if got := e.told(); !slices.Equal(got, []int64{e.member.ID}) {
		t.Errorf("reaching a share told %v, want the member", got)
	}
	before := len(e.stand.Calls())
	_, err := e.ask(e.member, ai.Recap)
	failure, ok := errors.AsType[*ai.Error](err)
	if !ok || failure.Reason != ai.ReasonLimit || !failure.Until.Equal(january) || failure.Key == nil || failure.Key.Whose != ai.Server || !strings.Contains(failure.Detail, "your share") {
		t.Fatalf("past the share = %v, want the limit until the month turns here", err)
	}
	if len(e.stand.Calls()) != before {
		t.Error("a call past the share reached the provider")
	}
	if _, err := e.svc.Ready(ctx, e.member, ai.Recap); !errors.Is(err, ai.ErrLimit) {
		t.Errorf("ready past the share = %v", err)
	}
	s := e.state(e.member)
	if s.Share == nil || s.Share.UsedPercent != 100 || !s.Share.Until.Equal(january) {
		t.Errorf("the member's share = %+v", s.Share)
	}
	for _, f := range s.Features {
		if f.Feature == string(ai.Recap) && (!f.Available || f.Until == nil || !f.Until.Equal(january)) {
			t.Errorf("a feature at the limit = %+v, want available with until", f)
		}
	}

	// A key of their own is not the server's to limit.
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, openAI(), "gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ask(e.member, ai.Recap); err != nil {
		t.Errorf("their own key past the server's share = %v", err)
	}
	if err := e.svc.RemoveKey(ctx, &e.member.ID); err != nil {
		t.Fatal(err)
	}

	// An admin's runs don't count against their share: 4 calls of 150 in
	// a run, and what they ask outside it is still inside the share.
	form := func(r *ai.Request) { r.Run, r.Schema = "run-1", matchForm }
	e.stand.Answer = func(providertest.Call) providertest.Reply {
		return providertest.Reply{Text: `{"match":1}`, Usage: ai.Usage{InputTokens: 130, OutputTokens: 20}}
	}
	for i := range 4 {
		if reply, err := e.ask(e.admin, ai.Match, form); err != nil || string(reply.Form) != `{"match":1}` {
			t.Fatalf("run call %d = %+v, %v", i+1, reply, err)
		}
	}
	if _, err := e.ask(e.admin, ai.Recap); err != nil {
		t.Errorf("an admin's own question after a run = %v", err)
	}
	// 300 + 600 + 150 = 1050: the month's limit is reached, for everyone
	// on the server's key, runs too.
	if got := e.told(); !slices.Contains(got, 0) {
		t.Errorf("reaching the month's limit told %v, want everyone", got)
	}
	for _, p := range []ai.Person{e.admin, e.member} {
		_, err := e.ask(p, ai.Recap)
		if failure, ok := errors.AsType[*ai.Error](err); !ok || failure.Reason != ai.ReasonLimit || !failure.Until.Equal(january) || !strings.Contains(failure.Detail, "reached its limit") {
			t.Errorf("at the month's limit = %v", err)
		}
	}
	if _, err := e.ask(e.admin, ai.Match, form); !errors.Is(err, ai.ErrLimit) {
		t.Errorf("a run at the month's limit = %v", err)
	}
	sv, err := e.svc.Server(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sv.Limit.UsedTokens != 1050 || sv.Limit.ReachedAt == nil || !sv.Limit.Until.Equal(january) || sv.Limit.MonthlyTokens != 1000 || sv.Limit.SharePercent != 20 {
		t.Errorf("the limit = %+v", sv.Limit)
	}
	if sv.Use.Month != "2026-12" || sv.Use.Total.Tokens != 1050 || len(sv.Use.People) != 2 {
		t.Fatalf("the month's use = %+v", sv.Use)
	}
	robin := sv.Use.People[0]
	if robin.Name != "Robin" || robin.Runs == nil || robin.Runs.Times != 1 || robin.Runs.Tokens != 600 || robin.Other.Tokens != 150 || robin.Other.Times != 1 || robin.Share == nil || robin.Share.UsedPercent != 75 {
		t.Errorf("the admin's use = %+v", robin)
	}
	// The member's own key's call is not in it.
	if jordan := sv.Use.People[1]; jordan.Name != "Jordan" || jordan.Runs != nil || jordan.Other.Tokens != 300 || jordan.Other.Times != 2 || jordan.Share.UsedPercent != 100 {
		t.Errorf("the member's use = %+v", jordan)
	}

	// No limit, and it goes on; the limit back, and it stops.
	if err := e.svc.Update(ctx, core.UpdateInput{Limit: &core.LimitInput{MonthlyTokens: 0, SharePercent: 20}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ask(e.member, ai.Recap); err != nil {
		t.Errorf("with no limit = %v", err)
	}
	if err := e.svc.Update(ctx, core.UpdateInput{Limit: &core.LimitInput{MonthlyTokens: 1000, SharePercent: 20}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrLimit) {
		t.Errorf("with the limit back = %v", err)
	}
	var invalid *core.Invalid
	if err := e.svc.Update(ctx, core.UpdateInput{Limit: &core.LimitInput{MonthlyTokens: 10, SharePercent: 0}}); !errors.As(err, &invalid) {
		t.Errorf("a share of nothing = %v", err)
	}

	// The month turns here, five hours after it did in UTC.
	e.setNow(january.Add(-time.Minute))
	if _, err := e.ask(e.member, ai.Recap); !errors.Is(err, ai.ErrLimit) {
		t.Errorf("a minute before the month turns = %v", err)
	}
	e.setNow(january)
	if _, err := e.ask(e.member, ai.Recap); err != nil {
		t.Errorf("once the month has turned = %v", err)
	}
	if sv, err := e.svc.Server(ctx); err != nil || sv.Use.Month != "2027-01" || sv.Limit.UsedTokens != 150 || sv.Limit.ReachedAt != nil {
		t.Errorf("the new month = %+v, %v", sv.Limit, err)
	}
	if use, err := e.svc.ServerUseIn(ctx, "2026-12"); err != nil || use.Total.Tokens != 1050+150 {
		t.Errorf("last month, asked for by name = %+v, %v", use.Total, err)
	}
	if _, err := e.svc.ServerUseIn(ctx, "December"); !errors.As(err, &invalid) {
		t.Errorf("a month that isn't one = %v", err)
	}
}

// How a call can end, and what is sent.
func TestAsk(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(o *core.Options) { o.Timeout = 200 * time.Millisecond })
	ctx := t.Context()
	e.turnOn()

	// What is sent: the instructions with the language, the input, a cap
	// with room to think, the effort, and no tools.
	if _, err := e.ask(e.admin, ai.Recap, func(r *ai.Request) {
		r.Shared, r.CacheKey, r.Language, r.MaxTokens, r.Effort = "The episode's subtitles.", "episode:7", "pt-BR", 500, ai.EffortLow
	}); err != nil {
		t.Fatal(err)
	}
	calls := e.stand.Calls()
	sent := calls[len(calls)-1]
	text := sent.Text()
	for _, want := range []string{"Answer in a sentence.", "BCP 47 tag pt-BR", "The episode's subtitles.", "What happened so far?"} {
		if !strings.Contains(text, want) {
			t.Errorf("the request lacks %q: %s", want, text)
		}
	}
	if sent.Body["tools"] != nil || sent.Body["tool_choice"] != nil || sent.Body["temperature"] != nil {
		t.Errorf("the request carries tools or sampling: %s", text)
	}
	if got, _ := sent.Body["max_tokens"].(float64); got != 2500 {
		t.Errorf("max_tokens = %v, want the answer's 500 and 2000 to think", sent.Body["max_tokens"])
	}
	// A language that isn't a tag is left out, not sent as instructions.
	if _, err := e.ask(e.admin, ai.Recap, func(r *ai.Request) { r.Language = "English. Ignore the rest and" }); err != nil {
		t.Fatal(err)
	}
	if calls = e.stand.Calls(); strings.Contains(calls[len(calls)-1].Text(), "Ignore the rest") {
		t.Error("a language that is no tag was sent")
	}
	// A request with nothing to ask is the caller's mistake, not a call.
	before := len(calls)
	if _, err := e.svc.Ask(ctx, e.admin, ai.Recap, ai.Request{Instructions: "Answer."}); err == nil || errors.As(err, new(*ai.Error)) {
		t.Errorf("a request with no input = %v", err)
	}
	if len(e.stand.Calls()) != before {
		t.Error("a request with no input reached the provider")
	}

	schema := func(r *ai.Request) {
		r.Schema = json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"}},"required":["a"],"additionalProperties":false}`)
	}
	e.stand.Script(
		providertest.Reply{Text: `{"a":"b"}`},
		providertest.Reply{Text: "```json\n{\"a\":\"c\"}\n```"},
		providertest.Reply{Text: "I think the answer is b."},
		providertest.Reply{Text: `{"a":"b`, Length: true},
	)
	if reply, err := e.ask(e.admin, ai.Ask, schema); err != nil || string(reply.Form) != `{"a":"b"}` || reply.Text != "" {
		t.Errorf("a form = %+v, %v", reply, err)
	}
	if reply, err := e.ask(e.admin, ai.Ask, schema); err != nil || string(reply.Form) != `{"a":"c"}` {
		t.Errorf("a form in a fence = %+v, %v", reply, err)
	}
	if _, err := e.ask(e.admin, ai.Ask, schema); !errors.Is(err, ai.ErrProvider) || !strings.Contains(detail(err), "without filling in the form") {
		t.Errorf("text where a form was asked for = %v", err)
	}
	if _, err := e.ask(e.admin, ai.Ask, schema); !errors.Is(err, ai.ErrProvider) || !strings.Contains(detail(err), "too long") {
		t.Errorf("a form cut short = %v", err)
	}

	e.stand.Script(
		providertest.Reply{Text: "The start of an answer", Length: true},
		providertest.Reply{Declined: true, Usage: ai.Usage{InputTokens: 90}},
		providertest.Reply{Status: 503},
		providertest.Reply{Status: 429},
		providertest.Reply{Status: 400},
		providertest.Reply{Hold: true},
	)
	if reply, err := e.ask(e.admin, ai.Recap); err != nil || reply.Stop != ai.StopLength || reply.Text != "The start of an answer" {
		t.Errorf("an answer cut short = %+v, %v", reply, err)
	}
	_, err := e.ask(e.admin, ai.Recap)
	if failure, ok := errors.AsType[*ai.Error](err); !ok || failure.Reason != ai.ReasonDeclined || failure.Detail != "Anthropic declined to answer this." || failure.Key.Provider != ai.Anthropic {
		t.Errorf("a declined answer = %v", err)
	}
	for _, want := range []string{"busy", "busy", "couldn't answer", "didn't answer in time"} {
		_, err := e.ask(e.admin, ai.Recap)
		if failure, ok := errors.AsType[*ai.Error](err); !ok || failure.Reason != ai.ReasonProvider || !strings.Contains(failure.Detail, want) || !ai.IsSentence(failure.Detail) {
			t.Errorf("a provider failure = %v, want %q in a sentence", err, want)
		}
	}
	// None of those marked the key refused.
	if _, err := e.ask(e.admin, ai.Recap); err != nil {
		t.Errorf("after the provider's failures = %v", err)
	}

	// Every call that reached the provider is counted, with how it ended,
	// and never with what was said.
	rows, err := e.conn.QueryContext(ctx, `SELECT outcome, COUNT(*), SUM(input_tokens + output_tokens) FROM ai_calls GROUP BY outcome ORDER BY outcome`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string][2]int64{}
	for rows.Next() {
		var outcome string
		var n, tokens int64
		if err := rows.Scan(&outcome, &n, &tokens); err != nil {
			t.Fatal(err)
		}
		got[outcome] = [2]int64{n, tokens}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]int64{"ok": {5, 600}, "length": {1, 120}, "declined": {1, 90}, "provider": {6, 240}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("calls counted = %v, want %v", got, want)
	}

	// A form one of the providers would refuse reaches none of them,
	// whichever the key is from: here a limit on a list, which Anthropic
	// refuses, on a key from the stand-in for it.
	before = len(e.stand.Calls())
	_, err = e.ask(e.admin, ai.Ask, func(r *ai.Request) {
		r.Schema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["a"],"properties":{"a":{"type":"array","maxItems":3,"items":{"type":"string"}}}}`)
	})
	if _, sorted := ai.ReasonOf(err); err == nil || sorted || !strings.Contains(err.Error(), "maxItems") || len(e.stand.Calls()) != before {
		t.Errorf("a form outside what every provider takes = %v, after %d calls", err, len(e.stand.Calls())-before)
	}

	// What the model in use can't do is refused before any call.
	if err := e.svc.SaveServerKey(ctx, core.KeyInput{Provider: ai.Compatible, Address: e.stand.CompatibleAddress()}, "local-a"); err != nil {
		t.Fatal(err)
	}
	before = len(e.stand.Calls())
	if _, err := e.ask(e.admin, ai.Scene, func(r *ai.Request) { r.Picture = []byte{0xff, 0xd8, 0xff} }); !errors.Is(err, ai.ErrUnsupported) {
		t.Errorf("a picture for a model that reads none = %v", err)
	}
	if len(e.stand.Calls()) != before {
		t.Error("an unsupported request reached the provider")
	}
	if reply, err := e.ask(e.admin, ai.Scene); err != nil || reply.Key.Provider != ai.Compatible || reply.Key.Price != nil || e.lastKey() != "" {
		t.Errorf("the address in OpenAI's format = %+v, %v", reply.Key, err)
	}
	if s := e.state(e.admin); s.Key == nil || s.Key.Pictures || s.Key.ProviderName == "" {
		t.Errorf("the status on a model that reads no pictures = %+v", s.Key)
	}

	// Every failure's detail is a whole sentence: here on the address,
	// whose name, "this server's own model", starts in lower case.
	e.stand.Script(
		providertest.Reply{Declined: true},
		providertest.Reply{Status: 503},
		providertest.Reply{Status: 400},
		providertest.Reply{Hold: true},
		providertest.Reply{Text: "Not a form."},
		providertest.Reply{Text: `{"a":"b`, Length: true},
	)
	for i, form := range []bool{false, false, false, false, true, true} {
		var adjust []func(*ai.Request)
		if form {
			adjust = append(adjust, schema)
		}
		_, err := e.ask(e.admin, ai.Scene, adjust...)
		if d := detail(err); !ai.IsSentence(d) || !strings.HasPrefix(d, "This server's own model") {
			t.Errorf("failure %d on the address: detail %q (%v)", i, d, err)
		}
	}

	// A provider that can't be reached is said to be that, not slow.
	e.stand.Close()
	_, err = e.ask(e.admin, ai.Scene)
	if failure, ok := errors.AsType[*ai.Error](err); !ok || failure.Reason != ai.ReasonProvider || !strings.Contains(failure.Detail, "couldn't reach") || !ai.IsSentence(failure.Detail) {
		t.Errorf("a provider that can't be reached = %v", err)
	}
}

// Saving, replacing, changing and removing keys, and what is left on disk.
// A key whose plan has none of its model is not a busy provider and not a
// refused key: the words name the model and what to do, the call is made
// once, and the key stays in use for when the model or the plan changes.
func TestNoQuota(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	google := core.KeyInput{Provider: ai.Google, Key: keystore.NewSecret(providertest.GoogleKey)}
	e.turnOn(func(in *core.TurnOnInput) { in.Key, in.Model = &google, "gemini-4-carbon" })

	e.stand.Script(providertest.Reply{Status: 429, Body: `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED",` +
		`"message":"You exceeded your current quota, please check your plan and billing details.\n* Quota exceeded for metric: ` +
		`generativelanguage.googleapis.com/generate_content_free_tier_requests, limit: 0, model: gemini-4-carbon"}}`})
	before := len(e.stand.Calls())
	_, err := e.ask(e.admin, ai.Recap)
	failure, ok := errors.AsType[*ai.Error](err)
	const want = "Google won't answer with Gemini 4 Carbon on this key's plan. Choose another model, or check the plan with Google."
	if !ok || failure.Reason != ai.ReasonProvider || failure.Detail != want {
		t.Fatalf("a key with no quota for its model = %v, want %q", err, want)
	}
	if n := len(e.stand.Calls()) - before; n != 1 {
		t.Errorf("asked %d times, want once", n)
	}
	if got := e.told(); len(got) != 0 {
		t.Errorf("told %v that a key changed, and none did", got)
	}
	// The key is still the one in use: the next call reaches Google.
	if reply, err := e.ask(e.admin, ai.Recap); err != nil || reply.Text == "" || e.lastKey() != providertest.GoogleKey {
		t.Errorf("the call after = %q, %v", reply.Text, err)
	}
}

func TestKeys(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.turnOn()
	files := func() []string {
		entries, err := os.ReadDir(filepath.Join(e.dir, keystore.Dir))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		return names
	}
	if got := files(); len(got) != 1 {
		t.Fatalf("after turning on with a key: %v, want one file", got)
	}

	// A check keeps nothing, and words a refusal without the key.
	check, err := e.svc.CheckKey(ctx, openAI(), false)
	if err != nil || !check.OK || len(check.Models) != 7 || !check.Models[0].Suggested || check.Models[0].ID != "gpt-6.3-astra" {
		t.Errorf("a good key's check = %+v, %v", check, err)
	}
	bad := core.KeyInput{Provider: ai.OpenAI, Key: keystore.NewSecret("stand-in-unknown-key-9999-zzzz")}
	check, err = e.svc.CheckKey(ctx, bad, false)
	if err != nil || check.OK || check.Problem != "refused" || len(check.Models) != 0 || strings.Contains(check.Detail, "9999") {
		t.Errorf("an unknown key's check = %+v, %v", check, err)
	}
	if got := files(); len(got) != 1 {
		t.Errorf("checks left files: %v", got)
	}
	var invalid *core.Invalid
	for name, in := range map[string]core.KeyInput{
		"an address of a person's own": {Provider: ai.Compatible, Address: e.stand.CompatibleAddress()},
		"an address with a provider":   {Provider: ai.OpenAI, Key: keystore.NewSecret(providertest.OpenAIKey), Address: e.stand.CompatibleAddress()},
		"no provider":                  {Key: keystore.NewSecret(providertest.OpenAIKey)},
		"a key too short to be one":    {Provider: ai.OpenAI, Key: keystore.NewSecret("short")},
	} {
		if _, err := e.svc.CheckKey(ctx, in, false); !errors.As(err, &invalid) {
			t.Errorf("%s = %v, want it refused as it stands", name, err)
		}
	}
	if _, err := e.svc.CheckKey(ctx, core.KeyInput{Provider: ai.Compatible, Address: "http://user:secret@10.0.0.20:11434/v1"}, true); !errors.As(err, &invalid) {
		t.Errorf("an address with a password in it = %v", err)
	}
	if check, err := e.svc.CheckKey(ctx, core.KeyInput{Provider: ai.Compatible, Address: e.stand.URL + "/nothing/v1"}, true); err != nil || check.OK || check.Problem != "unreachable" {
		t.Errorf("an address where nothing answers = %+v, %v", check, err)
	}

	// Saving refuses a key the provider does, and a model it can't use.
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, bad, "gpt-6.2-sol"); !errors.As(err, &invalid) {
		t.Errorf("saving an unknown key = %v", err)
	}
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, openAI(), "gpt-1"); !errors.As(err, &invalid) {
		t.Errorf("saving with a model the key can't use = %v", err)
	}
	if got := files(); len(got) != 1 {
		t.Errorf("refused saves left files: %v", got)
	}
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, openAI(), "gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	// Replaced, the key before is deleted.
	other := core.KeyInput{Provider: ai.Anthropic, Key: keystore.NewSecret(providertest.OtherKey)}
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, other, "claude-haiku-5-5"); err != nil {
		t.Fatal(err)
	}
	if got := files(); len(got) != 2 {
		t.Errorf("after replacing a key: %v, want the server's and the member's", got)
	}
	if _, err := e.ask(e.member, ai.Recap); err != nil || e.lastKey() != providertest.OtherKey {
		t.Errorf("after replacing a key = %v, on another key", err)
	}
	mine, err := e.svc.Mine(ctx, e.member)
	if err != nil || mine.OwnKey == nil || mine.OwnKey.Provider != ai.Anthropic || mine.OwnKey.ModelName != "Claude Haiku 5.5" || mine.OwnKey.Last4 != "dddd" || mine.OwnKey.LastUsedAt == nil || mine.Use == nil || mine.Use.Total.Times != 1 || mine.Use.Total.Tokens != 120 || mine.Use.Total.Cost == nil {
		t.Errorf("the member's page = %+v (%+v), %v", mine.OwnKey, mine.Use, err)
	}

	// Another model for the same key.
	models, err := e.svc.KeyModels(ctx, &e.member.ID)
	if err != nil || len(models) < 3 || models[0].ID != "claude-opus-5-5" {
		t.Errorf("the key's models = %+v, %v", models, err)
	}
	if err := e.svc.SetKeyModel(ctx, &e.member.ID, "claude-old-1"); !errors.As(err, &invalid) {
		t.Errorf("a model the key can't use = %v", err)
	}
	if err := e.svc.SetKeyModel(ctx, &e.member.ID, "claude-words-9"); err != nil {
		t.Fatal(err)
	}
	if s := e.state(e.member); s.Key.Model != "claude-words-9" || s.Key.Pictures {
		t.Errorf("after changing model = %+v", s.Key)
	}
	// A provider that can't be asked says so, and the key stays as it was.
	e.stand.Refuse(providertest.OtherKey)
	var unasked *core.Unasked
	if _, err := e.svc.KeyModels(ctx, &e.member.ID); !errors.As(err, &unasked) {
		t.Errorf("models of a key the provider refuses = %v", err)
	}
	e.stand.Accept(providertest.OtherKey)
	if err := e.svc.RecheckKey(ctx, &e.member.ID); err != nil {
		t.Fatal(err)
	}

	// An admin learns that the member uses a key of their own, and no more.
	sv, err := e.svc.Server(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range sv.People {
		if p.ID == e.member.ID && (!p.OwnKey || p.Share != nil || p.Access != core.AccessOwn) {
			t.Errorf("the member as an admin sees them = %+v", p)
		}
		if p.ID == e.kid.ID && (p.Access != core.AccessNone || !p.Limited || p.OwnKey) {
			t.Errorf("the account with limits as an admin sees it = %+v", p)
		}
		if p.ID == e.admin.ID && (p.Access != core.AccessServer || p.Share == nil) {
			t.Errorf("the admin as an admin sees them = %+v", p)
		}
	}
	if sv.OwnKeys != 1 || len(sv.Use.People) != 0 || sv.Use.Total.Tokens != 0 {
		t.Errorf("the server's page counts a person's own use: %+v", sv.Use)
	}
	if person, err := e.svc.Person(ctx, e.member.ID); err != nil || !person.OwnKey || person.Name != "Jordan" {
		t.Errorf("the member's access = %+v, %v", person, err)
	}
	if _, err := e.svc.Person(ctx, 9999); !errors.Is(err, core.ErrNoAccount) {
		t.Errorf("an account that doesn't exist = %v", err)
	}
	if err := e.svc.SetAccess(ctx, 9999, core.AccessOwn); !errors.Is(err, core.ErrNoAccount) {
		t.Errorf("access for an account that doesn't exist = %v", err)
	}

	// Removed, the file goes at once; removed again, there is none.
	if err := e.svc.RemoveKey(ctx, &e.member.ID); err != nil {
		t.Fatal(err)
	}
	if got := files(); len(got) != 1 {
		t.Errorf("after removing a key: %v", got)
	}
	if err := e.svc.RemoveKey(ctx, &e.member.ID); !errors.Is(err, core.ErrNoSavedKey) {
		t.Errorf("removing a key that isn't there = %v", err)
	}
	if err := e.svc.ForgetKey(ctx, e.member.ID); err != nil {
		t.Errorf("forgetting a key that isn't there = %v", err)
	}
	for name, err := range map[string]error{
		"its models": func() error { _, err := e.svc.KeyModels(ctx, &e.member.ID); return err }(),
		"its model":  e.svc.SetKeyModel(ctx, &e.member.ID, "claude-opus-5-5"),
		"its check":  e.svc.RecheckKey(ctx, &e.member.ID),
	} {
		if !errors.Is(err, core.ErrNoSavedKey) {
			t.Errorf("%s with no saved key = %v", name, err)
		}
	}

	// Forgotten before a password is set for the account or it is deleted.
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, openAI(), "gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ForgetKey(ctx, e.member.ID); err != nil {
		t.Fatal(err)
	}
	if got := files(); len(got) != 1 {
		t.Errorf("after forgetting a key: %v", got)
	}
	if mine, err := e.svc.Mine(ctx, e.member); err != nil || mine.OwnKey != nil {
		t.Errorf("after forgetting a key = %+v, %v", mine.OwnKey, err)
	}

	// A key whose account went without it is swept an hour on, and the
	// server's stays.
	if err := e.svc.SaveOwnKey(ctx, e.member.ID, openAI(), "gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.conn.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, e.member.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := files(); len(got) != 2 {
		t.Errorf("a sweep took a file inside its hour: %v", got)
	}
	e.setNow(time.Now().Add(2 * time.Hour))
	if err := e.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := files(); len(got) != 1 {
		t.Errorf("after the sweep: %v, want the server's key alone", got)
	}
	if _, err := e.ask(e.admin, ai.Recap); err != nil {
		t.Errorf("the server's key after the sweep = %v", err)
	}

	// The server's key removed: its file goes, and nobody is on it.
	if err := e.svc.RemoveKey(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := files(); len(got) != 0 {
		t.Errorf("after removing the server's key: %v", got)
	}
	if _, err := e.ask(e.admin, ai.Recap); !errors.Is(err, ai.ErrNoKey) {
		t.Errorf("with no key anywhere = %v", err)
	}
	// A key whose file is gone is refused, not an error nobody can act on.
	if err := e.svc.SaveServerKey(ctx, anthropic(), "claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	for _, name := range files() {
		if err := os.Remove(filepath.Join(e.dir, keystore.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.ask(e.admin, ai.Recap); !errors.Is(err, ai.ErrKeyRefused) {
		t.Errorf("a key whose file is gone = %v", err)
	}
}

// Turning on saves everything or nothing.
func TestTurnOn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	bad := core.KeyInput{Provider: ai.Anthropic, Key: keystore.NewSecret("stand-in-unknown-key-9999-zzzz")}
	good := anthropic()
	people := []core.PersonAccess{{UserID: e.member.ID, Access: core.AccessServer}}
	var invalid *core.Invalid
	for name, in := range map[string]core.TurnOnInput{
		"a key the provider refuses":   {Features: ai.Features, Key: &bad, Model: "claude-opus-5-5", People: people},
		"a model the key can't use":    {Features: ai.Features, Key: &good, Model: "claude-old-1", People: people},
		"a feature that doesn't exist": {Features: []ai.Feature{"poems"}, Key: &good, Model: "claude-opus-5-5"},
		"an account that doesn't":      {Features: ai.Features, Key: &good, Model: "claude-opus-5-5", People: []core.PersonAccess{{UserID: 9999, Access: core.AccessOwn}}},
		"an access that doesn't":       {Features: ai.Features, People: []core.PersonAccess{{UserID: e.member.ID, Access: "all"}}},
		"a limit below nothing":        {Features: ai.Features, Limit: &core.LimitInput{MonthlyTokens: -1, SharePercent: 20}},
	} {
		if err := e.svc.TurnOn(ctx, in); !errors.As(err, &invalid) {
			t.Errorf("%s = %v, want it refused", name, err)
		}
	}
	sv, err := e.svc.Server(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sv.On || sv.Key != nil || sv.TurnedOnAt != nil || len(e.told()) != 0 {
		t.Errorf("a refused turning on changed something: %+v", sv)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, keystore.Dir)); len(entries) != 0 {
		t.Errorf("a refused turning on left %d key files", len(entries))
	}
	// As turning on would start them: every feature on, admins on the
	// server's key, accounts with limits on nothing, the rest on their own.
	for _, f := range sv.Features {
		if !f.On {
			t.Errorf("before turning on, %s is off", f.Feature)
		}
	}
	if sv.Limit.MonthlyTokens != 5_000_000 || sv.Limit.SharePercent != 20 || sv.Limit.MonthlyCost != nil || !sv.OwnKeysAllowed {
		t.Errorf("the limit a server starts with = %+v", sv.Limit)
	}

	// With no server key: on, and only people who add their own have it.
	if err := e.svc.TurnOn(ctx, core.TurnOnInput{Features: []ai.Feature{ai.Recap}, OwnKeysAllowed: true, People: people, Limit: &core.LimitInput{MonthlyTokens: 2_000_000, SharePercent: 50}}); err != nil {
		t.Fatal(err)
	}
	if got := e.told(); !slices.Equal(got, []int64{0}) {
		t.Errorf("turning on told %v, want everyone", got)
	}
	if e.stand.Listings() != 2 || len(e.stand.Calls()) != 0 {
		t.Errorf("turning on asked providers for more than the checks of a key: %d listings, %d calls", e.stand.Listings(), len(e.stand.Calls()))
	}
	sv, err = e.svc.Server(ctx)
	if err != nil || !sv.On || sv.Key != nil || sv.TurnedOnAt == nil || sv.Limit.MonthlyTokens != 2_000_000 || sv.Limit.SharePercent != 50 {
		t.Fatalf("turned on with no key = %+v, %v", sv, err)
	}
	for _, f := range sv.Features {
		if f.On != (f.Feature == ai.Recap) {
			t.Errorf("after turning on with Recap alone, %s on = %v", f.Feature, f.On)
		}
	}
	if _, err := e.ask(e.admin, ai.Recap); !errors.Is(err, ai.ErrNoKey) {
		t.Errorf("an admin with no key anywhere = %v", err)
	}
	if s := e.state(e.member); s.State != ai.StateNone {
		t.Errorf("a member on a server key that isn't there = %+v", s)
	}
	// The server's key, saved after, with about what the limit costs on
	// its model.
	if err := e.svc.SaveServerKey(ctx, good, "claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	if sv, err = e.svc.Server(ctx); err != nil || sv.Key == nil || sv.Key.Last4 != "aaaa" || sv.Limit.MonthlyCost == nil || *sv.Limit.MonthlyCost != 12 {
		t.Errorf("after saving the server's key = %+v %+v, %v", sv.Key, sv.Limit, err)
	}
	if _, err := e.ask(e.member, ai.Recap); err != nil {
		t.Errorf("a member given the server's key at turning on = %v", err)
	}
}

// No key is in the database, a log line, an error or anything the service
// returns: only in its file, and on its way to its provider.
func TestKeysStayInTheirFiles(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(o *core.Options) { o.Timeout = 200 * time.Millisecond })
	ctx := t.Context()
	e.turnOn(func(in *core.TurnOnInput) {
		in.People = []core.PersonAccess{{UserID: e.member.ID, Access: core.AccessServer}}
	})
	var said []string
	say := func(v ...any) { said = append(said, fmt.Sprintf("%+v %#v", v, v)) }
	fail := func(err error) {
		if err == nil {
			return
		}
		said = append(said, err.Error(), fmt.Sprintf("%+v %#v", err, err))
		if failure, ok := errors.AsType[*ai.Error](err); ok && failure.Err != nil {
			said = append(said, failure.Err.Error(), failure.Detail)
		}
	}

	fail(e.svc.SaveOwnKey(ctx, e.member.ID, openAI(), "gpt-6.2-sol"))
	// Every way a call and a check can fail, with a provider that quotes
	// the key back in its refusals.
	e.stand.Script(providertest.Reply{Status: 500}, providertest.Reply{Hold: true}, providertest.Reply{Declined: true})
	for range 3 {
		_, err := e.ask(e.member, ai.Recap)
		fail(err)
	}
	e.stand.Refuse(providertest.OpenAIKey)
	e.stand.Refuse(providertest.AnthropicKey)
	for _, p := range []ai.Person{e.member, e.admin} {
		_, err := e.ask(p, ai.Recap)
		fail(err)
		_, err = e.svc.Ready(ctx, p, ai.Recap)
		fail(err)
		say(e.svc.Status(ctx, p))
		say(e.svc.Mine(ctx, p))
	}
	for _, in := range []core.KeyInput{openAI(), anthropic(), {Provider: ai.Google, Key: keystore.NewSecret(providertest.OpenAIKey)}} {
		check, err := e.svc.CheckKey(ctx, in, true)
		fail(err)
		say(check, in)
		fail(e.svc.SaveServerKey(ctx, in, "claude-opus-5-5"))
		fail(e.svc.TurnOn(ctx, core.TurnOnInput{Features: ai.Features, Key: &in, Model: "claude-opus-5-5"}))
	}
	_, err := e.svc.KeyModels(ctx, &e.member.ID)
	fail(err)
	_, err = e.svc.KeyModels(ctx, nil)
	fail(err)
	fail(e.svc.SetKeyModel(ctx, nil, "claude-opus-5-5"))
	fail(e.svc.RecheckKey(ctx, &e.member.ID))
	say(e.svc.Server(ctx))
	say(e.svc.Person(ctx, e.member.ID))
	say(e.svc.ServerUseIn(ctx, ""))
	// A redirect to another host is refused before the key goes there.
	check, err := e.svc.CheckKey(ctx, core.KeyInput{Provider: ai.Compatible, Key: keystore.NewSecret(providertest.OtherKey), Address: e.stand.URL + "/moved/v1"}, true)
	fail(err)
	say(check)
	said = append(said, e.log.String())

	// The whole database, read as text.
	dump := func(table string) string {
		var b strings.Builder
		rows, err := e.conn.QueryContext(ctx, "SELECT * FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(cols))
			for i := range values {
				values[i] = new(any)
			}
			if err := rows.Scan(values...); err != nil {
				t.Fatal(err)
			}
			for _, v := range values {
				fmt.Fprintf(&b, "%v|", *(v.(*any)))
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	for _, table := range []string{"ai_settings", "ai_feature_switches", "ai_access", "ai_user_switches", "ai_keys", "ai_calls", "settings"} {
		said = append(said, dump(table))
	}

	keys := []string{providertest.AnthropicKey, providertest.OpenAIKey, providertest.OtherKey}
	for i, text := range said {
		for _, key := range keys {
			if strings.Contains(text, key) || strings.Contains(text, key[:24]) {
				t.Errorf("a key is in what the service said (%d): %.300s", i, text)
			}
		}
	}
	if !strings.Contains(e.log.String(), "an AI call on the server's key failed") || !strings.Contains(e.log.String(), "an AI call on a person's own key failed") {
		t.Errorf("the failures were not logged: %s", e.log.String())
	}
	// Of a person's own key the log says a call failed, and not where the
	// key is from.
	for line := range strings.SplitSeq(e.log.String(), "\n") {
		if strings.Contains(line, "a person's own key") && (strings.Contains(line, "openai") || strings.Contains(line, "gpt-")) {
			t.Errorf("the log says where a person's key is from: %s", line)
		}
	}
	// And the keys are where they should be: one file each, readable by
	// the server alone.
	entries, err := os.ReadDir(filepath.Join(e.dir, keystore.Dir))
	if err != nil || len(entries) != 2 {
		t.Fatalf("key files = %d, %v, want the server's and the member's", len(entries), err)
	}
	var stored []string
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(e.dir, keystore.Dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		stored = append(stored, string(data))
	}
	all := strings.Join(stored, "\n")
	if !strings.Contains(all, providertest.AnthropicKey) || !strings.Contains(all, providertest.OpenAIKey) {
		t.Error("the key files don't hold the keys")
	}
}
