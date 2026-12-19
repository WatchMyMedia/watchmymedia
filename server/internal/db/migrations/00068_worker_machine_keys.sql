-- +goose Up
-- Machines of their own (a Mac, a PC, a Linux machine, a container) join
-- by asking and showing a code an admin approves, rather than with a key
-- pasted on them. Approving makes the machine a key of its own: machine is
-- the name of the worker it belongs to, NULL for the keys an admin makes
-- for start-up files. Such a key is listed on its worker's page, not among
-- the keys, follows the worker when it is renamed, and is revoked when the
-- worker is removed.
ALTER TABLE worker_keys ADD COLUMN machine TEXT;

-- How each worker was installed (macos-app, windows-app, windows-service,
-- deb, rpm, docker, archive; '' when it didn't say) and what its machine
-- runs on (JSON: os, arch, model, gpu), as it last said, so the server
-- words updating and stopping it by them.
ALTER TABLE workers ADD COLUMN install TEXT NOT NULL DEFAULT '';
ALTER TABLE workers ADD COLUMN system TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE workers DROP COLUMN system;
ALTER TABLE workers DROP COLUMN install;
ALTER TABLE worker_keys DROP COLUMN machine;
