package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"watchmymedia/server/internal/db"
)

// DriveMapFile is left in the data folder by the Windows app when it
// switches the server to a Windows service. A service can't see the drive
// letters someone mapped in their own account, so the app writes the
// \\computer\share path each letter the libraries use stood for, and the
// service puts those paths in place of the letters when it starts, before
// anything is scanned. Then the file goes.
const DriveMapFile = "drive-map.json"

// DriveMapping is one mapped letter and the share it stood for.
type DriveMapping struct {
	Drive  string `json:"drive"`  // "Z:"
	Remote string `json:"remote"` // `\\media-nas\Movies`
}

// ApplyDriveMap rewrites library folders, files and recordings on a mapped
// letter to the share it stood for, in one transaction, and removes the
// file. A file that can't be read is removed too, and nothing changes.
func ApplyDriveMap(ctx context.Context, q *db.Queries, dataDir string, log *slog.Logger) error {
	path := filepath.Join(dataDir, DriveMapFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var maps []DriveMapping
	if err := json.Unmarshal(data, &maps); err != nil {
		log.Warn("folder: drive letters left as they were", "file", path, "err", err)
		return os.Remove(path)
	}
	err = q.Transaction(ctx, func(q *db.Queries) error {
		for _, m := range maps {
			drive := strings.ToUpper(strings.TrimSpace(m.Drive))
			remote := strings.TrimRight(strings.TrimSpace(m.Remote), `\`)
			if len(drive) != 2 || drive[1] != ':' || drive[0] < 'A' || drive[0] > 'Z' || !strings.HasPrefix(remote, `\\`) || len(remote) < 3 {
				log.Warn("folder: drive letter left as it was", "drive", m.Drive, "remote", m.Remote)
				continue
			}
			n, o := remote, drive
			folders, err := q.ReplaceFolderPathPrefix(ctx, db.ReplaceFolderPathPrefixParams{NewPrefix: n, OldPrefix: o})
			if err != nil {
				return fmt.Errorf("folders on %s: %w", drive, err)
			}
			if _, err := q.ReplaceLibraryPathPrefix(ctx, db.ReplaceLibraryPathPrefixParams{NewPrefix: n, OldPrefix: o}); err != nil {
				return fmt.Errorf("libraries on %s: %w", drive, err)
			}
			files, err := q.ReplaceFilePathPrefix(ctx, db.ReplaceFilePathPrefixParams{NewPrefix: n, OldPrefix: o})
			if err != nil {
				return fmt.Errorf("files on %s: %w", drive, err)
			}
			recordings, err := q.ReplaceRecordingPathPrefix(ctx, db.ReplaceRecordingPathPrefixParams{NewPrefix: n, OldPrefix: o})
			if err != nil {
				return fmt.Errorf("recordings on %s: %w", drive, err)
			}
			log.Info("folder: drive letter replaced by its network path", "drive", drive, "remote", remote,
				"folders", folders, "files", files, "recordings", recordings)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.Remove(path)
}
