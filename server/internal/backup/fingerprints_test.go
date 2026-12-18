package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/db/dbtest"
)

// The intro and credits fingerprints are a cache the server makes again,
// and most of a large database: an archive leaves them out, and is that
// much smaller, while the intros and credits found stay.
func TestArchiveLeavesOutFingerprints(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "watchmymedia.db")
	conn := dbtest.OpenPath(t, path)
	q := db.New(conn)
	ctx := t.Context()
	lib, err := q.UpsertLibrary(ctx, db.UpsertLibraryParams{Type: "tv", Name: "TV", Path: "/tv"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := q.UpsertMediaFile(ctx, db.UpsertMediaFileParams{LibraryID: lib.ID, Path: "/tv/Fictional Show/S01E01.mkv", Size: 1, Mtime: "2026-12-01T00:00:00Z", Parsed: "{}", LastSeenAt: "2026-12-01T00:00:00Z", AddedAt: "2026-12-01T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	// Fingerprints are compressed, so as good as random; 4 MB of them.
	points := make([]byte, 4<<20)
	_, _ = rand.Read(points)
	if err := q.UpsertFingerprint(ctx, db.UpsertFingerprintParams{MediaFileID: f.ID, Region: "intro", AlgoVersion: 1, FileMtime: f.Mtime, FileSize: f.Size, LengthMs: 600000, Data: points, Silences: "[]"}); err != nil {
		t.Fatal(err)
	}
	if err := q.UpsertSegmentAnalysis(ctx, db.UpsertSegmentAnalysisParams{MediaFileID: f.ID, Source: "fingerprint", AlgoVersion: 1, FileMtime: f.Mtime, FileSize: f.Size}); err != nil {
		t.Fatal(err)
	}
	live, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := Save(ctx, conn, dir, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	a, err := os.Open(saved)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	gz, err := gzip.NewReader(a)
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
		if h.Name != "watchmymedia.db" {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, points[:64]) {
			t.Error("the archive's database holds the fingerprints")
		}
		if int64(len(data)) > live.Size()-3<<20 {
			t.Errorf("the archive's database is %d bytes, the live one %d", len(data), live.Size())
		}
		if err := os.WriteFile(restored, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rconn, err := db.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rconn.Close() }()
	var prints, analyses int
	if err := rconn.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM audio_fingerprints), (SELECT COUNT(*) FROM segment_analyses)").Scan(&prints, &analyses); err != nil {
		t.Fatal(err)
	}
	if prints != 0 || analyses != 1 {
		t.Errorf("restored %d fingerprints and %d analyses, want 0 and 1", prints, analyses)
	}
	// The live database keeps its cache.
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM audio_fingerprints").Scan(&prints); err != nil || prints != 1 {
		t.Errorf("live fingerprints %d, %v", prints, err)
	}
}
