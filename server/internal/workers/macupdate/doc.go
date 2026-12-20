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
//  2. finds that version's item in the Mac update feed (FeedURL), in its
//     own channel (beta for a pre-release, stable for the rest): its
//     download address, length and Ed25519 signature. Only https, only
//     Host, and no redirect off it;
//  3. downloads it into the private folder, created exclusively and cut off
//     at the stated length, and checks the signature with the feed's public
//     key, compiled in at build time. A download it checked is kept for the
//     next try, which checks it again and uses it only while the feed lists
//     it with the same length and signature; one installed, one whose app
//     fails its checks, another version's and any the record doesn't name
//     are removed;
//  4. mounts it read-only and out of sight at a private mount point, copies
//     the app out with ditto into a staging folder on the installed app's
//     disk, and detaches it whatever happens;
//  5. gives the copy the installed app's owner and group, then checks it:
//     codesign against a requirement naming the app's identifier and the
//     signing team (compiled in), and for its helper the helper's identifier
//     and that team; Gatekeeper's assessment; the bundle's own identifier
//     and version; and its service's plist, whose launch constraint must
//     be exactly that team and helper, so launchd runs no other helper as
//     root (DetailLaunchConstraint); and that no file of it has a name
//     outside it (a hard link). Nothing another account can write sits
//     between that check and the swap: every folder on the staging path is
//     root's or the installer's, and none lets anyone else write (Private);
//  6. has the worker stop taking plays and its plays finish or move off
//     (the program's drain), waiting up to Ceiling; past it the install is
//     put off, never forced;
//  7. checks the copy again, exchanges it and the installed app in one step
//     (RENAME_SWAP) through both folders, held since they were checked, and
//     undoes the swap unless the app's name then holds the checked copy and
//     the staging folder the app the install started from; checks the app
//     again where it now is, and puts the old one back if that fails;
//  8. keeps the old app (Record.Kept) until the new program's first start,
//     which checks the app again before anything runs from it
//     (Installer.Confirm): once it passes, the old app goes; when it fails,
//     the old app is put back, the version is recorded as failed, and the
//     program stops, for the old one to start.
//
// What the checks leave: in the app's way the staging folder is the
// person's, so another process of that account can open a file of the
// copy before its last check and write through it after the swap. Nothing
// before the swap sees that, and the check at the first start is what
// finds it; a program the person's own account changed runs as that
// account. A hard link made before the last check is refused by it, and
// one made after is found at the first start. Where the launch daemon runs
// the worker it alone installs (worker-update stands aside), from root's
// folder, which no other account can write.
//
// It keeps a record of its tries in the private folder (Record), backs a
// version off from an hour, doubling to a day, after it fails, and lets
// three installs succeed in an hour and six in a day.
//
// A build without the feed's key or the signing team (a local build) has no
// installer, and says so (ErrNoInstaller).
package macupdate
