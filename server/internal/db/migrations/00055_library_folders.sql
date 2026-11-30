-- +goose Up
-- A library's folders. A library was one folder (libraries.path); it now
-- holds several, each read as its own root: a file's show or movie folder
-- is still the top-level folder under the folder it is in. A title with
-- files in two of a library's folders is one title, as it always was for
-- two files under one folder.
--
-- libraries.path stays and is the library's first folder (lowest position,
-- then id), which is what apps from before this read. The scan's time and
-- error are kept per folder here, so one drive that is not mounted fails
-- alone; the library's own say how the last scan of all of it went.
CREATE TABLE library_folders (
    id                 INTEGER PRIMARY KEY,
    library_id         INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    path               TEXT NOT NULL UNIQUE,
    position           INTEGER NOT NULL DEFAULT 0,
    last_scanned_at    TEXT,
    last_scan_error    TEXT,
    last_scan_error_at TEXT,
    created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX library_folders_library_idx ON library_folders (library_id, position, id);

INSERT INTO library_folders (library_id, path, last_scanned_at, last_scan_error, last_scan_error_at)
SELECT id, path, last_scanned_at, last_scan_error, last_scan_error_at FROM libraries;

-- Every library has its first folder from the moment it exists, however it
-- was made, and following its path when that is changed in place.
-- +goose StatementBegin
CREATE TRIGGER libraries_first_folder AFTER INSERT ON libraries BEGIN
    INSERT INTO library_folders (library_id, path) VALUES (NEW.id, NEW.path);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER libraries_path_moved AFTER UPDATE OF path ON libraries WHEN NEW.path <> OLD.path BEGIN
    UPDATE library_folders SET path = NEW.path, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
    WHERE library_id = NEW.id AND path = OLD.path;
END;
-- +goose StatementEnd

-- The movies and episodes that became part of another while folders moved
-- between libraries: which one each became. Tables that keep an item's id
-- without an index by it (reported problems, downloads, a Plex run's scope)
-- follow from here in one pass each, rather than being read whole for
-- every title. It is filled and emptied inside the move's transaction.
CREATE TABLE library_move_folds (
    item_type TEXT NOT NULL CHECK (item_type IN ('movie', 'episode')),
    from_id   INTEGER NOT NULL,
    to_id     INTEGER NOT NULL,
    PRIMARY KEY (item_type, from_id)
) WITHOUT ROWID;

-- +goose Down
-- A library goes back to its first folder. Files indexed from its other
-- folders are marked missing by the next scan.
DROP TRIGGER libraries_path_moved;
DROP TRIGGER libraries_first_folder;
DROP TABLE library_move_folds;
DROP TABLE library_folders;
