package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"watchmymedia/server/internal/config"
)

// keyStore is Settings in memory, whose reads fail the first failures
// times, or every time when failures is negative.
type keyStore struct {
	mu       sync.Mutex
	values   map[string]string
	failures int
	reads    int
}

func (s *keyStore) Get(_ context.Context, key, def string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if s.failures != 0 {
		s.failures--
		return "", errors.New("database is locked")
	}
	if v, ok := s.values[key]; ok {
		return v, nil
	}
	return def, nil
}

func (s *keyStore) Set(context.Context, string, string) error { return nil }

func (s *keyStore) SetMany(context.Context, map[string]string) error { return nil }

var savedRecaptcha = map[string]string{
	"auth.recaptcha.site_key":   "6LsiteAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	"auth.recaptcha.secret_key": "6LsecretAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
}

// A read error at start-up left sign-in protection off for the whole run,
// said once in the log (the review of 2026-11-29). It is tried again, and
// the server doesn't start when the keys still can't be read.
func TestSignInProtectionReadsItsKeysOrDoesNotStart(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	synctest.Test(t, func(t *testing.T) {
		s := &keyStore{values: savedRecaptcha, failures: 3}
		bot, err := signInProtection(t.Context(), config.AuthConfig{}, s, nil, log)
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := bot.On(); p == nil || p.Name() != "recaptcha" {
			t.Errorf("after a few failed reads, on = %v", p)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		s := &keyStore{values: savedRecaptcha, failures: -1}
		if _, err := signInProtection(t.Context(), config.AuthConfig{}, s, nil, log); err == nil || !strings.Contains(err.Error(), "doesn't start") {
			t.Errorf("keys that can't be read -> %v", err)
		}
		if took := time.Since(start); took < keysReadFor {
			t.Errorf("gave up after %v", took)
		}
	})
}

// Keys in config with the wrong shape are named at start-up: a wrong key
// refuses every sign-in, and Settings can't change config's.
func TestSignInProtectionWarnsOfConfigKeys(t *testing.T) {
	for _, c := range []struct {
		name string
		auth config.AuthConfig
		want string // "" for no warning
	}{
		{"Google's keys", config.AuthConfig{Recaptcha: config.ChallengeConfig{SiteKey: savedRecaptcha["auth.recaptcha.site_key"], SecretKey: savedRecaptcha["auth.recaptcha.secret_key"]}}, ""},
		{"Cloudflare's test keys", config.AuthConfig{Turnstile: config.ChallengeConfig{SiteKey: "1x00000000000000000000AA", SecretKey: "1x0000000000000000000000000000000AA"}}, ""},
		{"Google's keys as Turnstile's", config.AuthConfig{Turnstile: config.ChallengeConfig{SiteKey: savedRecaptcha["auth.recaptcha.site_key"], SecretKey: savedRecaptcha["auth.recaptcha.secret_key"]}}, "auth.turnstile holds what look like reCAPTCHA keys"},
		{"Cloudflare's keys as Google's", config.AuthConfig{Recaptcha: config.ChallengeConfig{SiteKey: "1x00000000000000000000AA", SecretKey: "1x0000000000000000000000000000000AA"}}, "auth.recaptcha holds what look like Turnstile keys"},
		{"not keys at all", config.AuthConfig{Recaptcha: config.ChallengeConfig{SiteKey: "my site key", SecretKey: "my secret"}}, "auth.recaptcha's keys don't look like reCAPTCHA keys"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			bot, err := signInProtection(t.Context(), c.auth, &keyStore{}, nil, slog.New(slog.NewTextHandler(&out, nil)))
			if err != nil || !bot.Fixed || !bot.Required() {
				t.Fatalf("gate %+v, %v", bot, err)
			}
			if got := out.String(); c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("log %q, want %q", got, c.want)
			}
		})
	}
}
