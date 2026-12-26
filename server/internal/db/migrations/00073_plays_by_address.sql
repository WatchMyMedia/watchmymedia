-- +goose Up
-- Every play by the address it came from, for who connected from an address
-- and for History narrowed to one. The index there was
-- (plays_latest_ip_idx) holds only each viewing's newest play, so a viewing
-- begun at one address and resumed at another was found only at the second.
-- It holds what both read, so neither opens a play's row: the order History
-- lists in, the viewing, person and device the count goes by, and whether
-- the play has ended.
--
-- It covers every play, running ones too, on purpose. An index of ended
-- plays alone looks, to a planner with no statistics, like the cheapest way
-- to read all of them, and History's searches of every play took it and
-- then opened each row: five times slower at 250,000 plays.
CREATE INDEX plays_ip_idx ON plays (ip, started_at, id, group_id, user_id, device_id, user_name, stopped_at);

-- +goose Down
DROP INDEX plays_ip_idx;
