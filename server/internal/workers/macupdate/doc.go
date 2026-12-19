// Package macupdate moves a Mac transcoding worker to its server's exact
// version, up or down, never before the workers' floor (internal/workers/
// floor), the first release whose workers join by approval. The Mac app's
// own updater, Sparkle, only ever
// goes up, and only runs inside the app: a Mac whose worker starts before
// anyone logs in would never follow its server.
//
// One installer serves both ways a Mac runs its worker, and they differ only
// in who runs it, where its private folder is and what happens after the
// swap:
//
//   - Before anyone logs in, the launch daemon (internal/workers/claim) runs
//     it as root, when the worker it started asks over its pipe (Root,
//     given the version by claim.Service.Want, telling the worker how it
//     goes with claim.Service.Tell, draining it with Quiesce). Its
//     folder is update/ in the daemon's own, root's and 0700. After the swap
//     the daemon exits and launchd starts the new program.
//   - When someone logs in, the app starts `watchmymedia worker-update
//     <version>` as that person (App). Its folder is update/ in the worker's
//     own, theirs and 0700. After the swap it opens the app again.
//
// Given a version, the installer:
//
//  1. refuses unless it is a release's, at the floor or later, and not the
//     running one (Check);
//  2. finds that version's item in the Mac update feed (FeedURL), in any
//     channel: its download address, length and Ed25519 signature. Only
//     https, only Host, and no redirect off it;
//  3. downloads it into the private folder, created exclusively and cut off
//     at the stated length, and checks the signature with the feed's public
//     key, compiled in at build time. A download it checked is kept and used
//     again, never fetched twice;
//  4. mounts it read-only and out of sight at a private mount point, copies
//     the app out with ditto into a staging folder on the installed app's
//     disk, and detaches it whatever happens;
//  5. gives the copy the installed app's owner and group, then checks it:
//     codesign against a requirement naming the app's identifier and the
//     signing team (compiled in), and for its helper the helper's identifier
//     and that team; Gatekeeper's assessment; the bundle's own identifier
//     and version; and its service's plist, whose launch constraint must
//     be exactly that team and helper, so launchd runs no other helper as
//     root (DetailLaunchConstraint). Nothing another account can write sits
//     between that check and the swap: every folder on the staging path is
//     root's or the installer's, and none lets anyone else write (Private);
//  6. has the worker stop taking plays and its plays finish or move off
//     (the program's drain), waiting up to Ceiling; past it the install is
//     put off, never forced;
//  7. checks the copy again, exchanges it and the installed app in one step
//     (RENAME_SWAP), checks the app again where it now is, puts the old one
//     back if that fails, and removes the old one.
//
// It keeps a record of its tries in the private folder (Record), backs a
// version off from an hour, doubling to a day, after it fails, and lets
// three installs succeed in an hour and six in a day.
//
// A build without the feed's key or the signing team (a local build) has no
// installer, and says so (ErrNoInstaller).
package macupdate
