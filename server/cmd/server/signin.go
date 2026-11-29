package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"watchmymedia/server/internal/challenge"
	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/recaptcha"
	"watchmymedia/server/internal/turnstile"
)

// keysReadFor is how long start-up keeps trying to read sign-in
// protection's saved keys, and keysReadPause the pause between tries.
const (
	keysReadFor   = 30 * time.Second
	keysReadPause = time.Second
)

// signInProtection makes the gate for sign-in protection: Cloudflare
// Turnstile or Google reCAPTCHA, one at a time, with keys from config or
// the environment, which win, or else those saved in Settings.
//
// Saved keys that can't be read are tried again for keysReadFor; if they
// still can't be, the server doesn't start. Starting anyway would run with
// sign-in protection off until the next restart, saying so only in a line
// of the log, while the admin who turned it on believes it is on.
func signInProtection(ctx context.Context, cfg config.AuthConfig, store challenge.Store, googleChecks *challenge.Meter, log *slog.Logger) (*challenge.Gate, error) {
	bot := challenge.NewGate(turnstile.New(), recaptcha.New(googleChecks))
	bot.Disabled = cfg.ChallengeDisabled()
	if check, site, secret := cfg.Challenge(); check != "" {
		bot.Fixed = true
		p := bot.Provider(check)
		bot.Set(p, site, secret)
		warnConfigKeys(bot, p, site, secret, log)
		return bot, nil
	}
	ignored, err := loadKeys(ctx, bot, store)
	if err != nil {
		return nil, fmt.Errorf("read sign-in protection's keys from Settings: %w (the server doesn't start rather than run with sign-in protection off; if the database is busy, try again)", err)
	}
	using, _, _ := bot.Keys()
	for _, p := range ignored {
		log.Warn("keys for two sign-in checks are saved; using one and ignoring the other until a check is saved in Settings", "using", using.Name(), "ignored", p.Name())
	}
	return bot, nil
}

// loadKeys reads the saved keys into bot, trying again for keysReadFor.
func loadKeys(ctx context.Context, bot *challenge.Gate, store challenge.Store) ([]challenge.Provider, error) {
	deadline := time.Now().Add(keysReadFor)
	for {
		ignored, err := bot.Load(ctx, store)
		if err == nil || !time.Now().Before(deadline) {
			return ignored, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(keysReadPause):
		}
	}
}

// warnConfigKeys warns when keys set in config for p don't have the shape
// of p's keys, using the providers' own recognisers: a check whose keys are
// wrong refuses every sign-in, and config can't be fixed from Settings.
func warnConfigKeys(bot *challenge.Gate, p challenge.Provider, site, secret string, log *slog.Logger) {
	words := p.Words()
	for _, other := range bot.Providers() {
		if other != p && (other.Recognizes(site) || other.Recognizes(secret)) && !p.Recognizes(site) {
			log.Warn(fmt.Sprintf("auth.%s holds what look like %s keys: sign-in will fail until they are %s ones, from %s, or move to auth.%s", p.Name(), other.Words().Product, words.Product, words.KeysFrom, other.Name()))
			return
		}
	}
	if !p.ValidKey(site) || !p.ValidKey(secret) {
		log.Warn(fmt.Sprintf("auth.%s's keys don't look like %s keys: sign-in will fail if they are wrong; copy them from %s", p.Name(), words.Product, words.KeysFrom))
	}
}
