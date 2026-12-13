package core

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/ai/provider"
	"watchmymedia/server/internal/db"
)

var (
	// ErrNoSavedKey: there is no saved key to read, change or remove.
	ErrNoSavedKey = errors.New("ai: no saved key")
	// ErrAIOff: the change needs AI features turned on for the server.
	ErrAIOff = errors.New("ai: AI features are off on this server")
	// ErrNoAccount: there is no such account.
	ErrNoAccount = errors.New("ai: no such account")
)

// Invalid is a change that can't be saved as asked: a key the provider
// refuses, a model the key can't use, a setting out of range. Message is
// for the person who asked.
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

// Unasked is a provider that couldn't be asked about a saved key.
type Unasked struct{ Message string }

func (e *Unasked) Error() string { return e.Message }

// KeyInput is a key as it was typed in.
type KeyInput struct {
	Provider ai.Provider
	Key      keystore.Secret
	// Address is for ai.Compatible, which only the server's key can be.
	Address string
}

// Check is what asking a provider about a key found.
type Check struct {
	Provider ai.Provider
	OK       bool
	// Problem is refused, no-credit, unreachable or other.
	Problem string
	// Detail is words for people. It never holds the key.
	Detail string
	Models []provider.Model
}

// KeyInfo is a saved key as its owner may see it: never the key.
type KeyInfo struct {
	Provider   ai.Provider
	Model      string
	ModelName  string
	Pictures   bool
	Forms      bool
	Last4      string
	Address    string
	AddedAt    time.Time
	LastUsedAt *time.Time
	RefusedAt  *time.Time
	Refusal    string
}

func keyInfo(k *db.AiKey) *KeyInfo {
	if k == nil {
		return nil
	}
	info := &KeyInfo{Provider: ai.Provider(k.Provider), Model: k.Model, ModelName: k.ModelName, Pictures: k.Pictures == 1, Forms: k.Forms == 1,
		Last4: k.Last4, Address: k.Address, AddedAt: db.ParseTime(k.AddedAt), Refusal: k.Refusal}
	if t := db.ParseTime(k.LastUsedAt); !t.IsZero() {
		info.LastUsedAt = &t
	}
	if t := db.ParseTime(k.RefusedAt); !t.IsZero() {
		info.RefusedAt = &t
	}
	return info
}

// credential checks a typed key's shape. A person's own key is from one of
// the three providers; only the server's can be another address, so no
// account can point the server at a machine on its network.
func credential(in KeyInput, server bool) (provider.Credential, error) {
	cred := provider.Credential{Provider: in.Provider, Key: in.Key}
	switch {
	case in.Provider == ai.Compatible && server:
		address, err := provider.ValidAddress(in.Address)
		if err != nil {
			return cred, &Invalid{Message: err.Error()}
		}
		cred.Address = address
		return cred, nil
	case in.Provider != ai.Anthropic && in.Provider != ai.OpenAI && in.Provider != ai.Google:
		return cred, &Invalid{Message: "Choose where the key is from: Anthropic, OpenAI or Google."}
	case in.Address != "":
		return cred, &Invalid{Message: "An address is only for a model you run yourself."}
	case len(in.Key.Reveal()) < 8:
		return cred, &Invalid{Message: "Enter the key, whole."}
	}
	return cred, nil
}

// CheckKey asks the provider which models a typed key can use, which costs
// nothing, and keeps nothing. A key the provider refuses is a Check that
// is not OK, not an error.
func (s *Service) CheckKey(ctx context.Context, in KeyInput, server bool) (Check, error) {
	cred, err := credential(in, server)
	if err != nil {
		return Check{}, err
	}
	return s.check(ctx, cred), nil
}

func (s *Service) check(ctx context.Context, cred provider.Credential) Check {
	ctx, cancel := context.WithTimeout(ctx, s.checkTimeout)
	defer cancel()
	c := Check{Provider: cred.Provider}
	name := cred.Provider.Name()
	models, err := s.provider.Models(ctx, cred)
	switch kind := provider.KindOf(err); {
	case err == nil && len(models) == 0 && cred.Provider == ai.Compatible:
		c.Problem, c.Detail = "other", "The address answered, and lists no models."
	case err == nil && len(models) == 0:
		c.Problem, c.Detail = "other", name+" accepted the key, and it lists no model that can answer for this key. Check which models the key may use where you made it."
	case err == nil:
		c.OK, c.Models = true, models
	case kind == provider.KindRefused && cred.Provider == ai.Compatible:
		c.Problem, c.Detail = "refused", "The address refused the key."
	case kind == provider.KindRefused:
		c.Problem, c.Detail = "refused", name+" doesn't know this key. Check that it was copied whole and hasn't been deleted there."
	case kind == provider.KindNoCredit:
		c.Problem, c.Detail = "no-credit", name+" knows the key, and won't answer with it until its account has credit."
	case kind == provider.KindUnreachable && cred.Provider == ai.Compatible:
		c.Problem, c.Detail = "unreachable", "Nothing in OpenAI's format answered at that address."
	case kind == provider.KindUnreachable:
		c.Problem, c.Detail = "unreachable", "The server couldn't reach "+name+". Check its connection and try again."
	default:
		c.Problem, c.Detail = "other", name+" couldn't check the key just now. Try again in a moment."
	}
	// Some of those start with the provider's name, and "this server's
	// own model" is one.
	c.Detail = ai.Sentence(c.Detail)
	if err != nil {
		s.log.InfoContext(ctx, "an AI key was checked and not accepted", "problem", c.Problem)
	}
	return c
}

// MayAddKey says whether a person may add a key of their own: AI on for
// the server, own keys allowed, and AI not turned off for them.
func (s *Service) MayAddKey(ctx context.Context, userID int64) error {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return err
	}
	if set.Enabled == 0 {
		return ai.ErrOff
	}
	person, err := s.person(ctx, userID)
	if err != nil {
		return err
	}
	switch {
	case accessOf(person.IsAdmin == 1, person.Limited == 1, person.Access) == AccessNone:
		return ai.ErrNoAccess
	case set.OwnKeys == 0:
		return ai.ErrOwnKeysOff
	}
	return nil
}

func (s *Service) person(ctx context.Context, userID int64) (db.GetAIPersonRow, error) {
	p, err := s.q.GetAIPerson(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoAccount
	}
	return p, err
}

// SaveOwnKey checks a person's key once more and keeps it for their calls
// alone, in place of one they had.
func (s *Service) SaveOwnKey(ctx context.Context, userID int64, in KeyInput, model string) error {
	if err := s.MayAddKey(ctx, userID); err != nil {
		return err
	}
	cred, err := credential(in, false)
	if err != nil {
		return err
	}
	row, err := s.prepareKey(ctx, cred, model, &userID)
	if err != nil {
		return err
	}
	if err := s.storeKey(ctx, row, nil); err != nil {
		return err
	}
	s.changed(userID)
	return nil
}

// SaveServerKey checks the server's key and keeps it, in place of one it
// had. AI has to be on.
func (s *Service) SaveServerKey(ctx context.Context, in KeyInput, model string) error {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return err
	}
	if set.Enabled == 0 {
		return ErrAIOff
	}
	cred, err := credential(in, true)
	if err != nil {
		return err
	}
	row, err := s.prepareKey(ctx, cred, model, nil)
	if err != nil {
		return err
	}
	if err := s.storeKey(ctx, row, nil); err != nil {
		return err
	}
	s.changed(0)
	return nil
}

// prepareKey asks the provider about a key and, when it and the model are
// good, writes the key to the store. The record it returns is not saved
// yet: until it is, the file is an orphan the sweep removes.
func (s *Service) prepareKey(ctx context.Context, cred provider.Credential, model string, userID *int64) (db.InsertAIKeyParams, error) {
	check := s.check(ctx, cred)
	if !check.OK {
		return db.InsertAIKeyParams{}, &Invalid{Message: check.Detail}
	}
	m, ok := provider.Find(check.Models, model)
	if !ok {
		return db.InsertAIKeyParams{}, &Invalid{Message: "That model isn't one this key can use."}
	}
	row := db.InsertAIKeyParams{
		Whose: string(ai.Server), UserID: userID, Provider: string(cred.Provider), Model: m.ID, ModelName: m.Name,
		Pictures: flag(m.Pictures), Forms: flag(m.Forms), Last4: cred.Key.Last4(), Address: cred.Address, AddedAt: db.FormatTime(s.now()),
	}
	if userID != nil {
		row.Whose = string(ai.Own)
	}
	if !cred.Key.Empty() {
		ref, err := s.keys.Put(cred.Key)
		if err != nil {
			return db.InsertAIKeyParams{}, err
		}
		row.KeyRef = ref
	}
	return row, nil
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// storeKey saves a prepared key's record in place of the one before it,
// with whatever else has to be saved with it or not at all, then deletes
// the old key's file. When the save fails the new file is deleted instead.
func (s *Service) storeKey(ctx context.Context, row db.InsertAIKeyParams, also func(q *db.Queries) error) error {
	var old string
	err := s.inTx(ctx, func(q *db.Queries) error {
		var err error
		if old, err = replaceKey(ctx, q, row); err != nil {
			return err
		}
		if also != nil {
			return also(q)
		}
		return nil
	})
	if err != nil {
		_ = s.keys.Remove(row.KeyRef)
		return err
	}
	if err := s.keys.Remove(old); err != nil {
		s.log.WarnContext(ctx, "could not delete a replaced AI key's file; the sweep will", "err", err)
	}
	return nil
}

// replaceKey swaps a key's record for a new one and returns the old one's
// reference.
func replaceKey(ctx context.Context, q *db.Queries, row db.InsertAIKeyParams) (old string, err error) {
	var before *db.AiKey
	if row.UserID != nil {
		before, err = optional(q.GetAIUserKey(ctx, row.UserID))
	} else {
		before, err = optional(q.GetAIServerKey(ctx))
	}
	if err != nil {
		return "", err
	}
	if before != nil {
		old = before.KeyRef
		if row.UserID != nil {
			err = q.DeleteAIUserKey(ctx, row.UserID)
		} else {
			err = q.DeleteAIServerKey(ctx)
		}
		if err != nil {
			return "", err
		}
	}
	_, err = q.InsertAIKey(ctx, row)
	return old, err
}

func (s *Service) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// savedKey is a person's saved key, or the server's for a nil userID.
func (s *Service) savedKey(ctx context.Context, userID *int64) (*db.AiKey, error) {
	var k *db.AiKey
	var err error
	if userID != nil {
		k, err = optional(s.q.GetAIUserKey(ctx, userID))
	} else {
		k, err = optional(s.q.GetAIServerKey(ctx))
	}
	if err == nil && k == nil {
		err = ErrNoSavedKey
	}
	return k, err
}

// models asks the provider what a saved key can use, and marks the key
// when the provider refuses it.
func (s *Service) models(ctx context.Context, k *db.AiKey) ([]provider.Model, error) {
	secret, err := s.secret(k)
	if err != nil {
		s.refuse(ctx, k, provider.KindRefused)
		return nil, &provider.Error{Kind: provider.KindRefused, Detail: "the key's file is gone"}
	}
	ctx, cancel := context.WithTimeout(ctx, s.checkTimeout)
	defer cancel()
	models, err := s.provider.Models(ctx, provider.Credential{Provider: ai.Provider(k.Provider), Key: secret, Address: k.Address})
	if kind := provider.KindOf(err); err != nil && (kind == provider.KindRefused || kind == provider.KindNoCredit) {
		s.refuse(ctx, k, kind)
	}
	return models, err
}

// KeyModels are the models a saved key can use, for choosing another: a
// person's, or the server's for a nil userID.
func (s *Service) KeyModels(ctx context.Context, userID *int64) ([]provider.Model, error) {
	k, err := s.savedKey(ctx, userID)
	if err != nil {
		return nil, err
	}
	models, err := s.models(ctx, k)
	if err != nil {
		return nil, &Unasked{Message: ai.Provider(k.Provider).Name() + " couldn't be asked which models the key can use."}
	}
	return models, nil
}

// SetKeyModel chooses another model for a saved key, and keeps the key.
func (s *Service) SetKeyModel(ctx context.Context, userID *int64, model string) error {
	k, err := s.savedKey(ctx, userID)
	if err != nil {
		return err
	}
	models, err := s.models(ctx, k)
	if err != nil {
		return &Unasked{Message: ai.Provider(k.Provider).Name() + " couldn't be asked which models the key can use."}
	}
	m, ok := provider.Find(models, model)
	if !ok {
		return &Invalid{Message: "That model isn't one this key can use."}
	}
	if err := s.q.SetAIKeyModel(ctx, db.SetAIKeyModelParams{Model: m.ID, ModelName: m.Name, Pictures: flag(m.Pictures), Forms: flag(m.Forms), ID: k.ID}); err != nil {
		return err
	}
	s.keyChanged(k)
	return nil
}

// RecheckKey asks the provider about a saved key again. When it answers,
// a key it had refused works again; when it refuses, the key is marked so.
// A provider that can't be reached leaves the key as it was.
func (s *Service) RecheckKey(ctx context.Context, userID *int64) error {
	k, err := s.savedKey(ctx, userID)
	if err != nil {
		return err
	}
	if !s.answers(ctx, k) || k.RefusedAt == "" {
		return nil
	}
	if err := s.q.SetAIKeyRefused(ctx, db.SetAIKeyRefusedParams{ID: k.ID}); err != nil {
		return err
	}
	s.keyChanged(k)
	return nil
}

// answers says whether the provider answers for a saved key now. A
// refusal is marked on the key by models; the page then says how it went.
func (s *Service) answers(ctx context.Context, k *db.AiKey) bool {
	_, err := s.models(ctx, k)
	return err == nil
}

// RemoveKey deletes a saved key from the server at once: its file first,
// so a record never outlives a key that should be gone. The key at the
// provider is not touched.
func (s *Service) RemoveKey(ctx context.Context, userID *int64) error {
	k, err := s.savedKey(ctx, userID)
	if err != nil {
		return err
	}
	if err := s.keys.Remove(k.KeyRef); err != nil {
		return err
	}
	if userID != nil {
		err = s.q.DeleteAIUserKey(ctx, userID)
	} else {
		err = s.q.DeleteAIServerKey(ctx)
	}
	if err != nil {
		return err
	}
	s.keyChanged(k)
	return nil
}

// ForgetKey removes a person's own key when they have one, before an admin
// sets their password or their account is deleted, so that whoever holds
// the account next never holds the key.
func (s *Service) ForgetKey(ctx context.Context, userID int64) error {
	err := s.RemoveKey(ctx, &userID)
	if errors.Is(err, ErrNoSavedKey) {
		return nil
	}
	return err
}

// Sweep deletes key files no record refers to, an hour after they were
// written: a key whose save failed part way, or one whose account was
// deleted with it still stored. It also drops the count of calls older
// than thirteen months.
func (s *Service) Sweep(ctx context.Context) error {
	refs, err := s.q.ListAIKeyRefs(ctx)
	if err != nil {
		return err
	}
	live := make(map[string]bool, len(refs))
	for _, ref := range refs {
		live[ref] = true
	}
	now := s.now()
	removed, err := s.keys.Reconcile(live, time.Hour, now)
	if err != nil {
		return err
	}
	if removed > 0 {
		s.log.InfoContext(ctx, "deleted AI key files no record refers to", "files", removed)
	}
	return s.q.DeleteAICallsBefore(ctx, db.FormatTime(now.AddDate(0, -13, 0)))
}

// Run sweeps at the start and once a day until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "the AI keys' sweep failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Switch is a person's own switch for a feature.
type Switch struct {
	Feature ai.Feature
	On      bool
}

// Mine is what a person sees of AI in their own settings.
type Mine struct {
	Status         ai.Status
	OwnKeysAllowed bool
	// ServerKey: an admin lets them use the server's key, and it has one.
	ServerKey bool
	OwnKey    *KeyInfo
	Switches  []Switch
	// Use is this month's use of their own key; nil without one.
	Use *Use
}

// Mine reads a person's own AI page.
func (s *Service) Mine(ctx context.Context, p ai.Person) (Mine, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return Mine{}, err
	}
	v, err := s.load(ctx, set, p.ID)
	if err != nil {
		return Mine{}, err
	}
	m := Mine{Status: ai.OffStatus(), OwnKey: keyInfo(v.own), Switches: []Switch{}}
	on := set.Enabled == 1 && v.access() != AccessNone
	if set.Enabled == 1 {
		if m.Status, err = s.status(ctx, v, p); err != nil {
			return Mine{}, err
		}
	}
	m.OwnKeysAllowed = on && set.OwnKeys == 1
	m.ServerKey = on && v.access() == AccessServer && v.server != nil
	for _, f := range ai.Features {
		if on && !f.AdminOnly() && !v.off[f] {
			m.Switches = append(m.Switches, Switch{Feature: f, On: v.switchOn(f)})
		}
	}
	if v.own != nil {
		since, until := s.month(s.now())
		rows, err := s.q.ListAIOwnUse(ctx, db.ListAIOwnUseParams{UserID: &p.ID, Since: db.FormatTime(since), Until: db.FormatTime(until)})
		if err != nil {
			return Mine{}, err
		}
		groups := make([]useGroup, len(rows))
		for i, r := range rows {
			groups[i] = useGroup{feature: ai.Feature(r.Feature), provider: ai.Provider(r.Provider), model: r.Model, inRun: r.InRun == 1, calls: r.Calls, runs: r.Runs,
				usage: ai.Usage{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens}}
		}
		use := Use{Month: since.Format("2006-01")}
		use.Features, use.Total = summarise(groups)
		m.Use = &use
	}
	return m, nil
}

// SwitchOn says whether a person's own switch for a feature is on, as it
// stands: on for every feature but Tonight until they change it.
func (s *Service) SwitchOn(ctx context.Context, userID int64, f ai.Feature) (bool, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return false, err
	}
	v, err := s.load(ctx, set, userID)
	if err != nil {
		return false, err
	}
	return v.switchOn(f), nil
}

// SetSwitches turns a person's own switches on or off, for the features
// people have switches for, and tells their devices.
func (s *Service) SetSwitches(ctx context.Context, userID int64, switches map[ai.Feature]bool) error {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return err
	}
	if set.Enabled == 0 {
		return ai.ErrOff
	}
	v, err := s.load(ctx, set, userID)
	if err != nil {
		return err
	}
	if v.access() == AccessNone {
		return ai.ErrNoAccess
	}
	features := make([]ai.Feature, 0, len(switches))
	for f := range switches {
		switch {
		case !f.Valid() || f.AdminOnly():
			return &Invalid{Message: "There is no switch of your own for " + string(f) + "."}
		case v.off[f]:
			return ai.ErrFeatureOff
		}
		features = append(features, f)
	}
	slices.Sort(features)
	err = s.inTx(ctx, func(q *db.Queries) error {
		for _, f := range features {
			if err := q.SetAIUserSwitch(ctx, db.SetAIUserSwitchParams{UserID: userID, Feature: string(f), Enabled: flag(switches[f])}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(features) > 0 {
		s.changed(userID)
	}
	return nil
}
