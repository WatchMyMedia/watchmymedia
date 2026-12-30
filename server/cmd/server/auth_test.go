package main

import (
	"log/slog"
	"testing"
	"time"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

// The server's start signs out every sign-in made to approve a machine
// asking to join, whose request the server before it kept in memory, and
// leaves every other sign-in as it was.
func TestStartEndsApprovals(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, q := dbtest.Open(t)
	before := auth.New(q, time.Hour, false)
	if _, err := before.CreateUser(ctx, "Robin", "fictional-password", true); err != nil {
		t.Fatal(err)
	}
	robin := auth.Credentials{Name: "Robin", Password: "fictional-password"}
	_, plain, err := before.Login(ctx, robin, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	_, approving, err := before.Login(ctx, robin, auth.Client{ForApproval: "4be0a3c19d2f7e65", Until: time.Now().Add(10 * time.Minute)})
	if err != nil || approving.ForApproval == "" {
		t.Fatalf("signing in for an approval: %+v %v", approving, err)
	}

	s := startAuth(ctx, q, config.AuthConfig{SessionTTL: time.Hour}, "v3.6.0", slog.New(slog.DiscardHandler))
	if _, err := s.ValidateSession(ctx, approving.Token); err == nil {
		t.Error("a sign-in made to approve a machine outlasted the server's start")
	}
	if _, err := s.ValidateSession(ctx, plain.Token); err != nil {
		t.Errorf("a plain sign-in ended with the server's start: %v", err)
	}
}

// The service the server starts knows the server's version, which an
// account made from then on has seen the features of.
func TestStartKnowsTheVersion(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, q := dbtest.Open(t)
	s := startAuth(ctx, q, config.AuthConfig{SessionTTL: time.Hour}, "v3.6.0", slog.New(slog.DiscardHandler))
	if got := s.Version(); got != "v3.6.0" {
		t.Fatalf("the service runs as %q", got)
	}
	u, err := s.CreateUser(ctx, "Robin", "fictional-password", true)
	if err != nil {
		t.Fatal(err)
	}
	seen, err := q.GetFeaturesSeen(ctx, u.ID)
	if err != nil || seen != (db.GetFeaturesSeenRow{FeaturesSeenPage: "v3.6.0", FeaturesSeenStrip: "v3.6.0"}) {
		t.Errorf("a new admin has seen %+v (%v), want the version for the page and the strip and nothing of setup's steps", seen, err)
	}
}
