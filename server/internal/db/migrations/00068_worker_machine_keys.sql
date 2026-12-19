-- +goose Up
-- Machines of their own (a Mac, a PC, a Linux machine, a container) join
-- by asking and showing a code an admin types to approve them, rather than
-- with a key pasted on them. Each makes an Ed25519 key pair and keeps the
-- private half: approving stores its public key here, so no secret crosses
-- the network. machine is the name of the worker the key belongs to (NULL
-- for the keys an admin makes for start-up files, whose hash is of the key
-- itself; for a machine's, of its public key), machine_id the random ID the
-- machine made once and keeps in its folder. Such a key is listed on its
-- worker's page, not among the keys, follows the worker when it is
-- renamed, and is revoked when the worker is removed.
ALTER TABLE worker_keys ADD COLUMN machine TEXT;
ALTER TABLE worker_keys ADD COLUMN public_key BLOB;
ALTER TABLE worker_keys ADD COLUMN machine_id TEXT;

-- How each worker was installed (macos-app, windows-app, windows-service,
-- deb, rpm, docker, archive; '' when it didn't say), what its machine runs
-- on (JSON: os, arch, model, gpu), as it last said, so the server words
-- updating and stopping it by them, and its machine's ID ('' for a worker
-- that joins with a shared key).
ALTER TABLE workers ADD COLUMN install TEXT NOT NULL DEFAULT '';
ALTER TABLE workers ADD COLUMN system TEXT NOT NULL DEFAULT '';
ALTER TABLE workers ADD COLUMN machine_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE workers DROP COLUMN machine_id;
ALTER TABLE workers DROP COLUMN system;
ALTER TABLE workers DROP COLUMN install;
ALTER TABLE worker_keys DROP COLUMN machine_id;
ALTER TABLE worker_keys DROP COLUMN public_key;
ALTER TABLE worker_keys DROP COLUMN machine;
