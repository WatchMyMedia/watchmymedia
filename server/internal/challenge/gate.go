package challenge

import (
	"context"
	"sync/atomic"

	"watchmymedia/server/internal/settings"
)

// Store is where Settings keeps the keys and the monthly count:
// *settings.Store.
type Store interface {
	Get(ctx context.Context, key, def string) (string, error)
	Set(ctx context.Context, key, value string) error
	SetMany(ctx context.Context, values map[string]string) error
}

// Gate is sign-in protection's one switch: which provider is on, with which
// keys. Password sign-in and setup ask it before the password is tried
// (auth.Challenge). Fixed and Disabled are set once at startup, before it
// is used; the keys can change at any time, and reading them takes no lock.
type Gate struct {
	// Fixed means the keys come from config.yaml or the environment and
	// Settings cannot change them, or switch the check.
	Fixed bool
	// Disabled turns sign-in protection off whatever keys are set: the way
	// back in when a key problem stops everyone signing in.
	Disabled bool

	providers []Provider
	keys      atomic.Pointer[keys]
}

type keys struct {
	p            Provider
	site, secret string
}

// NewGate returns a gate for these providers, which is off. Their order
// decides which wins when a hand-edited database has keys for two.
func NewGate(providers ...Provider) *Gate {
	return &Gate{providers: providers}
}

// Providers are the checks an admin can choose, in order.
func (g *Gate) Providers() []Provider {
	if g == nil {
		return nil
	}
	return g.providers
}

// Provider is the provider with this name, or nil.
func (g *Gate) Provider(name string) Provider {
	for _, p := range g.Providers() {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

// Set replaces the keys, and with them the check: a nil provider or an
// empty key turns sign-in protection off.
func (g *Gate) Set(p Provider, site, secret string) {
	if p == nil || site == "" || secret == "" {
		g.keys.Store(nil)
		return
	}
	g.keys.Store(&keys{p: p, site: site, secret: secret})
}

// Keys returns the check and keys as set, even while Disabled; p is nil
// while none are.
func (g *Gate) Keys() (p Provider, site, secret string) {
	if g == nil {
		return nil, "", ""
	}
	if k := g.keys.Load(); k != nil {
		return k.p, k.site, k.secret
	}
	return nil, "", ""
}

// on is the keys while sign-ins need the check, else nil.
func (g *Gate) on() *keys {
	if g == nil || g.Disabled {
		return nil
	}
	return g.keys.Load()
}

// On is the check sign-ins need now and the site key its widget needs, or
// nil and "" while sign-in protection is off.
func (g *Gate) On() (Provider, string) {
	if k := g.on(); k != nil {
		return k.p, k.site
	}
	return nil, ""
}

// Required reports whether sign-ins need a token now.
func (g *Gate) Required() bool { return g.on() != nil }

// Scarce reports whether the check on now has a free monthly limit, which
// the tokens it rejects use up as well as those it passes, and this month's
// checks have used most of it (Meter.Scarce).
func (g *Gate) Scarce() bool {
	k := g.on()
	return k != nil && k.p.Meter().Scarce()
}

// Verify checks a token from the client at ip (which may be empty) with the
// check that is on. It returns nil while sign-in protection is off.
func (g *Gate) Verify(ctx context.Context, token, ip string) error {
	k := g.on()
	if k == nil {
		return nil
	}
	return k.p.VerifyWith(ctx, k.secret, token, ip)
}

// Load sets the keys saved in Settings: the first provider's, in NewGate's
// order, with both of its keys saved. It returns the providers whose keys
// it passed over. Saving keys clears every other pair, so only a database
// edited by hand has two.
func (g *Gate) Load(ctx context.Context, store Store) (ignored []Provider, err error) {
	var chosen Provider
	var site, secret string
	for _, p := range g.providers {
		siteKey, secretKey := settings.ChallengeKeys(p.Name())
		s, err := store.Get(ctx, siteKey, "")
		if err != nil {
			return nil, err
		}
		x, err := store.Get(ctx, secretKey, "")
		if err != nil {
			return nil, err
		}
		if s == "" || x == "" {
			continue
		}
		if chosen != nil {
			ignored = append(ignored, p)
			continue
		}
		chosen, site, secret = p, s, x
	}
	g.Set(chosen, site, secret)
	return ignored, nil
}

// Save keeps p's keys in Settings and forgets every other provider's, in
// one transaction, then puts them in force. A nil p forgets them all, which
// turns sign-in protection off. Until the write succeeds the check that was
// on stays on, so there is never a moment with no check, or with two.
func (g *Gate) Save(ctx context.Context, store Store, p Provider, site, secret string) error {
	values := map[string]string{}
	for _, q := range g.providers {
		siteKey, secretKey := settings.ChallengeKeys(q.Name())
		values[siteKey], values[secretKey] = "", ""
		if q == p {
			values[siteKey], values[secretKey] = site, secret
		}
	}
	if err := store.SetMany(ctx, values); err != nil {
		return err
	}
	g.Set(p, site, secret)
	return nil
}
