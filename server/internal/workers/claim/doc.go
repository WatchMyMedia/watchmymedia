// Package claim runs a Mac's worker before anyone logs in, as a launch
// daemon: root, in a folder of its own (WATCHMYMEDIA_WORKER_DIR) that stays
// root's, 0755. The app of an administrator claims it over a socket there,
// and the worker then runs as that administrator, with everything it keeps
// in data/, 0700 and theirs: the key, server.json, machine-id,
// control.json and worker.log. Nothing else is root's to do, so the worker
// never runs as root.
//
// The socket, claim.sock (0666), takes one line and answers one:
//
//   - claim: claimed (the caller's uid, from the socket's peer
//     credentials, is written to owner, root's and 0644, and the worker
//     starts as them in data/), not_admin (root, or not in the admin
//     group), or taken (owner names someone else).
//   - release: only from the owner, who is leaving: the worker drains and
//     stops, owner and data/ go, and it answers released; anyone else gets
//     not_owner.
package claim
