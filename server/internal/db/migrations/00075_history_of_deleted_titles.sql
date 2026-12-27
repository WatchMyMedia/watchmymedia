-- +goose Up
-- The history outlives what it is of. A play's movie or episode, and an
-- episode's show, are kept by name and by id, with no foreign key. SQLite
-- gives a new row the highest id there is plus one, so what is added after
-- the newest title was deleted takes that title's id. The history then had
-- the new one's page show the old one's viewings and watchers, and the new
-- one's first play gave the old viewings its name.
--
-- So when a movie, a show or an episode is added, whatever the history has
-- under its id is of an earlier one, and lets the id go. It keeps the name
-- it was played under, and is of no title any more: movie_id and show_id are
-- NULL. item_id can't be, and has to differ, as it is what the next play
-- finds its row by: it becomes the row's own id below zero, which is no
-- movie's or episode's. Until its id is taken, a deleted title keeps it.
--
-- Titles are only ever added with an id of SQLite's own, and an upsert that
-- finds the title there updates it, which none of these fire on.
--
-- Each finds what to change by an index that was there (item_type and
-- item_id, or show_id), and for nearly every title added that is nothing.

-- +goose StatementBegin
CREATE TRIGGER movies_leave_old_history AFTER INSERT ON movies BEGIN
    UPDATE history_items SET movie_id = NULL, item_id = -id WHERE item_type = 'movie' AND item_id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER episodes_leave_old_history AFTER INSERT ON episodes BEGIN
    UPDATE history_items SET item_id = -id WHERE item_type = 'episode' AND item_id = NEW.id;
END;
-- +goose StatementEnd

-- Its episodes went with the show, so their ids go too. Plays have the
-- show's id as well, and no index by it: they are found by the viewings of
-- its episodes, and one still running among the few that are.
-- +goose StatementBegin
CREATE TRIGGER shows_leave_old_history AFTER INSERT ON shows
WHEN EXISTS (SELECT 1 FROM history_items WHERE show_id = NEW.id) BEGIN
    UPDATE plays SET show_id = NULL WHERE group_id IN (
        SELECT v.group_id FROM history_items h
        CROSS JOIN plays v ON v.history_item_id = h.id AND v.group_latest = 1
        WHERE h.show_id = NEW.id);
    UPDATE plays SET show_id = NULL WHERE stopped_at IS NULL AND show_id = NEW.id;
    UPDATE history_items SET show_id = NULL, item_id = -id WHERE show_id = NEW.id;
END;
-- +goose StatementEnd

-- +goose Down
-- What has let its id go stays that way: whose it was isn't kept.
DROP TRIGGER shows_leave_old_history;
DROP TRIGGER episodes_leave_old_history;
DROP TRIGGER movies_leave_old_history;
