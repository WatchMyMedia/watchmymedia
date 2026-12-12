package core

import (
	"cmp"
	"context"
	"slices"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/ai/provider"
	"watchmymedia/server/internal/db"
)

// UseRow is calls counted together: one feature's, or a total.
type UseRow struct {
	// Feature is empty on a total.
	Feature ai.Feature
	// Times is the calls made, or for calls in runs the runs.
	Times  int64
	Tokens int64
	// Cost is about what they cost in US dollars, from the model's listed
	// price; nil when the server knows no price for a model among them.
	Cost *float64
}

// Use is one key's use in a month.
type Use struct {
	// Month is YYYY-MM, in the server's time zone.
	Month    string
	Features []UseRow
	Total    UseRow
}

// useGroup is the calls of one feature on one model, in runs or not.
type useGroup struct {
	feature  ai.Feature
	provider ai.Provider
	model    string
	inRun    bool
	calls    int64
	runs     int64
	usage    ai.Usage
}

// tally adds groups up.
type tally struct {
	times, tokens int64
	cost          float64
	unpriced      bool
}

func (t *tally) add(g useGroup) {
	if g.inRun {
		t.times += g.runs
	} else {
		t.times += g.calls
	}
	t.tokens += g.usage.Tokens()
	if price := provider.PriceOf(g.provider, g.model); price != nil {
		t.cost += price.Cost(g.usage)
	} else if g.usage.Tokens() > 0 {
		t.unpriced = true
	}
}

func (t tally) row(f ai.Feature) UseRow {
	r := UseRow{Feature: f, Times: t.times, Tokens: t.tokens}
	if !t.unpriced {
		cost := t.cost
		r.Cost = &cost
	}
	return r
}

// summarise is use by feature, the most tokens first, and its total.
func summarise(groups []useGroup) ([]UseRow, UseRow) {
	var total tally
	by := map[ai.Feature]*tally{}
	for _, g := range groups {
		total.add(g)
		if by[g.feature] == nil {
			by[g.feature] = &tally{}
		}
		by[g.feature].add(g)
	}
	rows := make([]UseRow, 0, len(by))
	for f, t := range by {
		rows = append(rows, t.row(f))
	}
	slices.SortFunc(rows, func(a, b UseRow) int {
		return cmp.Or(cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(slices.Index(ai.Features, a.Feature), slices.Index(ai.Features, b.Feature)))
	})
	return rows, total.row("")
}

// FeatureSwitch is a feature's switch for the whole server.
type FeatureSwitch struct {
	Feature ai.Feature
	On      bool
}

// Person is one account's AI access, as an admin sees it.
type Person struct {
	ID      int64
	Name    string
	Admin   bool
	Limited bool
	Access  string
	// OwnKey is all an admin learns of a person's own key: that there is
	// one.
	OwnKey bool
	// Share is their use of their share of the server's key this month;
	// nil for a person who doesn't use it.
	Share *ai.Share
}

// Limit is the server key's monthly limit and where the month stands.
type Limit struct {
	MonthlyTokens int64
	SharePercent  int
	// MonthlyCost is about what the limit costs on the server key's model.
	MonthlyCost *float64
	UsedTokens  int64
	UsedCost    *float64
	ReachedAt   *time.Time
	Until       time.Time
}

// PersonUse is one person's use of the server's key in a month.
type PersonUse struct {
	ID   int64
	Name string
	// Runs are the runs they started, which don't count against a share.
	Runs     *UseRow
	Other    UseRow
	Share    *ai.Share
	Features []UseRow
}

// ServerUse is the server key's use in a month.
type ServerUse struct {
	Month  string
	People []PersonUse
	Total  UseRow
}

// Server is AI on this server, as an admin sees it.
type Server struct {
	On             bool
	TurnedOnAt     *time.Time
	Key            *KeyInfo
	OwnKeysAllowed bool
	Features       []FeatureSwitch
	People         []Person
	Limit          Limit
	Use            ServerUse
	// OwnKeys is how many people's own keys are stored.
	OwnKeys int64
}

// Server reads the admin's AI page.
func (s *Service) Server(ctx context.Context) (Server, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return Server{}, err
	}
	out := Server{On: set.Enabled == 1, OwnKeysAllowed: set.OwnKeys == 1}
	if t := db.ParseTime(set.TurnedOnAt); !t.IsZero() {
		out.TurnedOnAt = &t
	}
	key, err := optional(s.q.GetAIServerKey(ctx))
	if err != nil {
		return Server{}, err
	}
	out.Key = keyInfo(key)
	switches, err := s.q.ListAIFeatureSwitches(ctx)
	if err != nil {
		return Server{}, err
	}
	for _, f := range ai.Features {
		on := !slices.ContainsFunc(switches, func(sw db.AiFeatureSwitch) bool { return sw.Feature == string(f) && sw.Enabled == 0 })
		out.Features = append(out.Features, FeatureSwitch{Feature: f, On: on})
	}
	if out.People, err = s.people(ctx, set, key); err != nil {
		return Server{}, err
	}
	since, until := s.month(s.now())
	if out.Use, err = s.serverUse(ctx, set, since, until); err != nil {
		return Server{}, err
	}
	out.Limit = Limit{MonthlyTokens: set.MonthlyTokens, SharePercent: int(set.SharePercent), UsedTokens: out.Use.Total.Tokens,
		UsedCost: out.Use.Total.Cost, Until: until.UTC()}
	if out.Use.Total.Tokens == 0 {
		out.Limit.UsedCost = nil
	}
	if key != nil && set.MonthlyTokens > 0 {
		if price := provider.PriceOf(ai.Provider(key.Provider), key.Model); price != nil {
			// What a month's tokens cost depends on how many are read and
			// how many written. The features read far more than they
			// write: seven parts to one is the estimate.
			cost := float64(set.MonthlyTokens) * (7*price.InputPerMillion + price.OutputPerMillion) / 8 / 1e6
			out.Limit.MonthlyCost = &cost
		}
	}
	if reached := db.ParseTime(set.LimitReachedAt); set.MonthlyTokens > 0 && out.Use.Total.Tokens >= set.MonthlyTokens && !reached.Before(since) && reached.Before(until) {
		out.Limit.ReachedAt = &reached
	}
	if out.OwnKeys, err = s.q.CountAIOwnKeys(ctx); err != nil {
		return Server{}, err
	}
	return out, nil
}

// people is every account with its access, and for those on the server's
// key how much of their share is used.
func (s *Service) people(ctx context.Context, set db.AiSetting, serverKey *db.AiKey) ([]Person, error) {
	rows, err := s.q.ListAIPeople(ctx)
	if err != nil {
		return nil, err
	}
	shares, until, err := s.shares(ctx, set, s.now())
	if err != nil {
		return nil, err
	}
	people := make([]Person, 0, len(rows))
	for _, r := range rows {
		people = append(people, personOf(db.GetAIPersonRow(r), set, serverKey, shares, until))
	}
	return people, nil
}

func personOf(r db.GetAIPersonRow, set db.AiSetting, serverKey *db.AiKey, shares map[int64]int64, until time.Time) Person {
	p := Person{ID: r.ID, Name: r.Name, Admin: r.IsAdmin == 1, Limited: r.Limited == 1, OwnKey: r.OwnKey == 1,
		Access: accessOf(r.IsAdmin == 1, r.Limited == 1, r.Access)}
	usesOwn := p.OwnKey && set.OwnKeys == 1
	if p.Access == AccessServer && !usesOwn && serverKey != nil && set.MonthlyTokens > 0 {
		b := budget{limit: set.MonthlyTokens, share: shareOf(set), mine: shares[r.ID]}
		p.Share = &ai.Share{UsedPercent: b.sharePercent(), Until: until.UTC()}
	}
	return p
}

// shares is what each person used of the server's key in t's month that
// counts against their share.
func (s *Service) shares(ctx context.Context, set db.AiSetting, t time.Time) (map[int64]int64, time.Time, error) {
	since, until := s.month(t)
	shares := map[int64]int64{}
	if set.MonthlyTokens <= 0 {
		return shares, until, nil
	}
	rows, err := s.q.ListAIShareTokens(ctx, db.ListAIShareTokensParams{Since: db.FormatTime(since), Until: db.FormatTime(until)})
	if err != nil {
		return nil, until, err
	}
	for _, r := range rows {
		if r.UserID != nil {
			shares[*r.UserID] = r.Tokens
		}
	}
	return shares, until, nil
}

// Person reads one account's access.
func (s *Service) Person(ctx context.Context, userID int64) (Person, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return Person{}, err
	}
	row, err := s.person(ctx, userID)
	if err != nil {
		return Person{}, err
	}
	key, err := optional(s.q.GetAIServerKey(ctx))
	if err != nil {
		return Person{}, err
	}
	shares, until, err := s.shares(ctx, set, s.now())
	if err != nil {
		return Person{}, err
	}
	return personOf(row, set, key, shares, until), nil
}

// SetAccess sets what an admin allows one person, and tells their devices.
func (s *Service) SetAccess(ctx context.Context, userID int64, access string) error {
	if access != AccessNone && access != AccessOwn && access != AccessServer {
		return &Invalid{Message: "Access is none, own or server."}
	}
	if _, err := s.person(ctx, userID); err != nil {
		return err
	}
	if err := s.q.SetAIAccess(ctx, db.SetAIAccessParams{UserID: userID, Access: access}); err != nil {
		return err
	}
	s.changed(userID)
	return nil
}

// ServerUseIn is the server key's use in a month given as YYYY-MM, or this
// month for an empty one.
func (s *Service) ServerUseIn(ctx context.Context, month string) (ServerUse, error) {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return ServerUse{}, err
	}
	since, until := s.month(s.now())
	if month != "" {
		t, err := time.ParseInLocation("2006-01", month, s.loc)
		if err != nil {
			return ServerUse{}, &Invalid{Message: "Give the month as YYYY-MM, such as 2026-12."}
		}
		since, until = s.month(t)
	}
	return s.serverUse(ctx, set, since, until)
}

func (s *Service) serverUse(ctx context.Context, set db.AiSetting, since, until time.Time) (ServerUse, error) {
	rows, err := s.q.ListAIServerUse(ctx, db.ListAIServerUseParams{Since: db.FormatTime(since), Until: db.FormatTime(until)})
	if err != nil {
		return ServerUse{}, err
	}
	names := map[int64]string{}
	if len(rows) > 0 {
		people, err := s.q.ListAIPeople(ctx)
		if err != nil {
			return ServerUse{}, err
		}
		for _, p := range people {
			names[p.ID] = p.Name
		}
	}
	var all []useGroup
	by := map[int64][]useGroup{}
	for _, r := range rows {
		g := useGroup{feature: ai.Feature(r.Feature), provider: ai.Provider(r.Provider), model: r.Model, inRun: r.InRun == 1, calls: r.Calls, runs: r.Runs,
			usage: ai.Usage{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens}}
		// An account since deleted is counted under no one.
		var id int64
		if r.UserID != nil {
			id = *r.UserID
		}
		by[id] = append(by[id], g)
		all = append(all, g)
	}
	use := ServerUse{Month: since.Format("2006-01"), People: make([]PersonUse, 0, len(by))}
	_, use.Total = summarise(all)
	for id, groups := range by {
		p := PersonUse{ID: id, Name: names[id]}
		if id == 0 {
			p.Name = "An account since deleted"
		}
		var runs, other []useGroup
		for _, g := range groups {
			if g.inRun {
				runs = append(runs, g)
			} else {
				other = append(other, g)
			}
		}
		p.Features, _ = summarise(groups)
		if len(runs) > 0 {
			_, row := summarise(runs)
			p.Runs = &row
		}
		_, p.Other = summarise(other)
		if set.MonthlyTokens > 0 && id != 0 {
			b := budget{limit: set.MonthlyTokens, share: shareOf(set), mine: p.Other.Tokens}
			p.Share = &ai.Share{UsedPercent: b.sharePercent(), Until: until.UTC()}
		}
		use.People = append(use.People, p)
	}
	tokens := func(p PersonUse) int64 {
		if p.Runs != nil {
			return p.Other.Tokens + p.Runs.Tokens
		}
		return p.Other.Tokens
	}
	slices.SortFunc(use.People, func(a, b PersonUse) int {
		return cmp.Or(cmp.Compare(tokens(b), tokens(a)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return use, nil
}

// PersonAccess is the access to give one person.
type PersonAccess struct {
	UserID int64
	Access string
}

// LimitInput is the server key's limit as an admin sets it.
type LimitInput struct {
	MonthlyTokens int64
	SharePercent  int
}

func (l *LimitInput) check() error {
	if l != nil && (l.MonthlyTokens < 0 || l.SharePercent < 1 || l.SharePercent > 100) {
		return &Invalid{Message: "The limit is 0 or more tokens a month, and a share of 1 to 100 percent."}
	}
	return nil
}

// TurnOnInput is everything turning AI on saves.
type TurnOnInput struct {
	// Features are the ones to turn on; the others start off.
	Features []ai.Feature
	// Key is the server's key and Model the model to answer with; nil
	// keeps the key the server has, or none.
	Key            *KeyInput
	Model          string
	OwnKeysAllowed bool
	People         []PersonAccess
	// Limit nil keeps the limit as it is.
	Limit *LimitInput
}

// TurnOn turns AI on with everything chosen on the way: saved together or
// not at all. A key the provider refuses stops it before anything changes.
func (s *Service) TurnOn(ctx context.Context, in TurnOnInput) error {
	for _, f := range in.Features {
		if !f.Valid() {
			return &Invalid{Message: "There is no feature " + string(f) + "."}
		}
	}
	if err := in.Limit.check(); err != nil {
		return err
	}
	accounts, err := s.q.ListAIPeople(ctx)
	if err != nil {
		return err
	}
	for _, p := range in.People {
		switch {
		case p.Access != AccessNone && p.Access != AccessOwn && p.Access != AccessServer:
			return &Invalid{Message: "Access is none, own or server."}
		case !slices.ContainsFunc(accounts, func(a db.ListAIPeopleRow) bool { return a.ID == p.UserID }):
			return &Invalid{Message: "One of the accounts no longer exists."}
		}
	}
	save := func(q *db.Queries) error {
		if err := q.TurnAIOn(ctx, db.FormatTime(s.now())); err != nil {
			return err
		}
		if err := q.SetAIOwnKeys(ctx, flag(in.OwnKeysAllowed)); err != nil {
			return err
		}
		for _, f := range ai.Features {
			if err := q.SetAIFeatureSwitch(ctx, db.SetAIFeatureSwitchParams{Feature: string(f), Enabled: flag(slices.Contains(in.Features, f))}); err != nil {
				return err
			}
		}
		for _, p := range in.People {
			if err := q.SetAIAccess(ctx, db.SetAIAccessParams{UserID: p.UserID, Access: p.Access}); err != nil {
				return err
			}
		}
		if in.Limit != nil {
			return q.SetAILimit(ctx, db.SetAILimitParams{MonthlyTokens: in.Limit.MonthlyTokens, SharePercent: int64(in.Limit.SharePercent)})
		}
		return nil
	}
	if in.Key == nil {
		err = s.inTx(ctx, save)
	} else {
		var cred provider.Credential
		if cred, err = credential(*in.Key, true); err != nil {
			return err
		}
		var row db.InsertAIKeyParams
		if row, err = s.prepareKey(ctx, cred, in.Model, nil); err != nil {
			return err
		}
		err = s.storeKey(ctx, row, save)
	}
	if err != nil {
		return err
	}
	s.changed(0)
	return nil
}

// TurnOff turns AI off for the server. Nothing is deleted: keys, switches,
// access and counts stay as they are, unused.
func (s *Service) TurnOff(ctx context.Context) error {
	if err := s.q.TurnAIOff(ctx); err != nil {
		return err
	}
	s.changed(0)
	return nil
}

// UpdateInput is the switches an admin changes while AI is on. What is nil
// or left out stays as it is.
type UpdateInput struct {
	Features       map[ai.Feature]bool
	OwnKeysAllowed *bool
	Limit          *LimitInput
}

// Update saves an admin's changes to the switches and the limit.
func (s *Service) Update(ctx context.Context, in UpdateInput) error {
	set, err := s.q.GetAISettings(ctx)
	if err != nil {
		return err
	}
	if set.Enabled == 0 {
		return ErrAIOff
	}
	for f := range in.Features {
		if !f.Valid() {
			return &Invalid{Message: "There is no feature " + string(f) + "."}
		}
	}
	if err := in.Limit.check(); err != nil {
		return err
	}
	err = s.inTx(ctx, func(q *db.Queries) error {
		for _, f := range ai.Features {
			on, set := in.Features[f]
			if !set {
				continue
			}
			if err := q.SetAIFeatureSwitch(ctx, db.SetAIFeatureSwitchParams{Feature: string(f), Enabled: flag(on)}); err != nil {
				return err
			}
		}
		if in.OwnKeysAllowed != nil {
			if err := q.SetAIOwnKeys(ctx, flag(*in.OwnKeysAllowed)); err != nil {
				return err
			}
		}
		if in.Limit != nil {
			return q.SetAILimit(ctx, db.SetAILimitParams{MonthlyTokens: in.Limit.MonthlyTokens, SharePercent: int64(in.Limit.SharePercent)})
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.changed(0)
	return nil
}
