package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"watchmymedia/server/internal/ai/keystore"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

// An archive holds no AI key, the server's or a person's, and its copy of
// the database keeps no record of one: not its reference, where it is from
// or its last four characters. The switches and the counts stay, and the
// live database keeps its keys.
func TestArchiveHoldsNoAIKey(t *testing.T) {
	dir := t.TempDir()
	conn, q := dbtest.Open(t)
	ctx := t.Context()
	user, err := q.CreateUser(ctx, db.CreateUserParams{Name: "Jordan", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := keystore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Keys no provider issued.
	secrets := []string{"stand-in-server-key-0001-wxyz", "stand-in-person-key-0002-ijkl"}
	var refs []string
	for i, secret := range secrets {
		ref, err := keys.Put(keystore.NewSecret(secret))
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref)
		row := db.InsertAIKeyParams{Whose: "server", KeyRef: ref, Provider: "anthropic", Model: "claude-opus-5-5", ModelName: "Claude Opus 5.5",
			Last4: secret[len(secret)-4:], AddedAt: "2026-12-01T00:00:00.000Z"}
		if i == 1 {
			row.Whose, row.UserID, row.Provider, row.Model = "own", &user.ID, "openai", "gpt-6.2-sol"
		}
		if _, err := q.InsertAIKey(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.TurnAIOn(ctx, "2026-12-01T00:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
	if err := q.InsertAICall(ctx, db.InsertAICallParams{At: "2026-12-02T00:00:00.000Z", UserID: &user.ID, Whose: "own", Feature: "recap", Provider: "openai", Model: "gpt-6.2-sol", InputTokens: 100, Outcome: "ok"}); err != nil {
		t.Fatal(err)
	}

	path, err := Save(ctx, conn, dir, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	restored := filepath.Join(t.TempDir(), "restore.db")
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(h.Name, keystore.Dir) {
			t.Errorf("archive member %s is from the key store", h.Name)
		}
		for _, held := range append(append([]string{"wxyz", "ijkl"}, secrets...), refs...) {
			if bytes.Contains(data, []byte(held)) {
				t.Errorf("archive member %s holds a key, its reference or its end (%s)", h.Name, held)
			}
		}
		if h.Name == "watchmymedia.db" {
			if err := os.WriteFile(restored, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	rconn, err := db.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rconn.Close() }()
	rq := db.New(rconn)
	if left, err := rq.ListAIKeyRefs(ctx); err != nil || len(left) != 0 {
		t.Errorf("the restored database keeps %d key records, %v", len(left), err)
	}
	set, err := rq.GetAISettings(ctx)
	if err != nil || set.Enabled != 1 {
		t.Errorf("the restored settings = %+v, %v, want AI still on", set, err)
	}
	var calls int
	if err := rconn.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_calls`).Scan(&calls); err != nil || calls != 1 {
		t.Errorf("the restored counts = %d, %v", calls, err)
	}
	if live, err := q.ListAIKeyRefs(ctx); err != nil || len(live) != 2 {
		t.Errorf("the live database lost its key records: %d, %v", len(live), err)
	}
	for _, ref := range refs {
		if _, err := keys.Get(ref); err != nil {
			t.Errorf("the live key store lost a key: %v", err)
		}
	}
}
