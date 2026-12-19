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

-- A key an admin makes for start-up files stands for an Ed25519 key pair,
-- which a worker draws from the key itself (HKDF-SHA-256) and joins by
-- signing with: the server keeps only its public key, and hash becomes the
-- public key's, so nothing kept here proves a join. shared_id is what a
-- worker names the key by in its hello, made one way from the key's
-- SHA-256 with a label of its own; it proves nothing either. A key made
-- before has only the SHA-256 of the key until it is bound to its public
-- key: by a worker of an older version, which sends the key itself, or by
-- one of this version proving it knows that SHA-256 over its hello and the
-- public key it binds. The first bind wins, and the SHA-256 is then
-- replaced. bind_by ends binding by proof 30 days after this migration, so
-- a key nobody joins with by then can't be bound by whoever has a copy of
-- the database; such a key binds only when an older worker sends it, or is
-- made again.
ALTER TABLE worker_keys ADD COLUMN shared_id TEXT;
ALTER TABLE worker_keys ADD COLUMN bind_by TEXT;
UPDATE worker_keys SET bind_by = strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '+30 days')
WHERE machine IS NULL AND public_key IS NULL;

-- How each worker was installed (macos-app, windows-app, windows-service,
-- deb, rpm, docker, archive; '' when it didn't say), what its machine runs
-- on (JSON: os, arch, model, gpu), as it last said, so the server words
-- updating and stopping it by them, and its machine's ID ('' for a worker
-- that joins with a shared key).
ALTER TABLE workers ADD COLUMN install TEXT NOT NULL DEFAULT '';
ALTER TABLE workers ADD COLUMN system TEXT NOT NULL DEFAULT '';
ALTER TABLE workers ADD COLUMN machine_id TEXT NOT NULL DEFAULT '';

-- Who approved a machine that asked to join, by the name the admin had
-- then, and when, whether the admin typed its code or the machine finished
-- the approval itself; '' for a worker that joined with a shared key.
ALTER TABLE workers ADD COLUMN approved_by TEXT NOT NULL DEFAULT '';
ALTER TABLE workers ADD COLUMN approved_at TEXT NOT NULL DEFAULT '';

-- Plays at once is 0 (automatic) to 16 on every app from this version, and
-- the server takes no more; an earlier one took up to 64. A limit kept
-- above 16 becomes 16, the most an app offers, so the number an admin and
-- the machine see is one they can choose. Going down leaves it at 16.
UPDATE workers SET max_plays = 16 WHERE max_plays > 16;

-- A sign-in made to approve a machine asking to join (forApproval on
-- sign-in) ends with the request: for_approval is the request's ID, ''
-- for every other sign-in. Its expiry never slides, and as requests are
-- kept in memory only, the server signs every such sign-in out as it
-- starts.
ALTER TABLE sessions ADD COLUMN for_approval TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sessions DROP COLUMN for_approval;
ALTER TABLE workers DROP COLUMN approved_at;
ALTER TABLE workers DROP COLUMN approved_by;
ALTER TABLE worker_keys DROP COLUMN bind_by;
ALTER TABLE worker_keys DROP COLUMN shared_id;
ALTER TABLE workers DROP COLUMN machine_id;
ALTER TABLE workers DROP COLUMN system;
ALTER TABLE workers DROP COLUMN install;
ALTER TABLE worker_keys DROP COLUMN machine_id;
ALTER TABLE worker_keys DROP COLUMN public_key;
ALTER TABLE worker_keys DROP COLUMN machine;
