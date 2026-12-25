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
//  7. checks the copy again; gives the staging folder the kept folder's
//     name and saves a record naming the swap (Record.Kept, Swapping), on
//     the disk with its folder, before it exchanges the copy and the
//     installed app in one step (RENAME_SWAP) through both folders, held
//     since they were checked. Only the swap changes the kept folder, so
//     what that holds after says whether the swap happened, whatever the
//     swap said. The swap is undone unless the app's name then holds the
//     checked copy and the kept folder the app the install started from;
//     the app is checked again where it now is, and the old one put back
//     if that fails. A put back swaps out only that copy (or a link or
//     file in its place), and swaps again what else it took out;
//  8. keeps the old app until the new program's first start
//     (Installer.Confirm, from the daemon and from an app's worker, which
//     the daemon's worker also runs for what the app's way left in its
//     account's folder), which settles it by what the app's name holds:
//     the copy the install put there is checked again, and once it passes
//     the old app goes; when it fails, the old app is put back, the
//     version is recorded as failed, and the program stops, for the old
//     one to start, as does any other start of that program which comes
//     to its check within a minute after (the record names the put back).
//     Nothing at the name leaves the old app kept, the only
//     one left; anything else is an app put there since, which stays, and
//     the old app goes. An installer stopped after the record named its
//     swap leaves the same to that start. A put back that fails holds the
//     start (HeldError): nothing runs from the app in place, and the put
//     back is tried again after a minute, doubling to an hour, with no
//     check in between. The held worker neither joins nor converts, and
//     answers only its control address, whose status's update says
//     not_signed with DetailPutBack and the next try; a held daemon
//     starts its worker that way.
//
// What the checks leave: in the app's way the staging folder is the
// person's, so a process of the same account that opened a file of the
// copy while it was staged can change it after the checks, and nothing
// before the swap sees that. The first start's check runs inside the
// program it checks, so it can't vouch for that program. The kernel
// refuses changed pages of signed code, and the Mac app refuses a worker
// program that isn't signed as the release is, before it runs it and once
// it has started; it then runs the kept app's own program as
// `worker-update --put-back <version>` (Installer.PutBack), which puts the
// old app back and records the version as failed, not_signed with
// DetailHelper. What such a process can still do is what it could already
// do as that account. A hard link made before the last check is refused by
// it, and one made after is found at the first start. Where the launch
// daemon runs the worker it alone installs (worker-update stands aside),
// from root's folder, which no other account can write, and launchd runs
// the daemon's helper only if it meets the service's launch constraint.
//
// It keeps a record of its tries in the private folder (Record), backs a
// version off from an hour, doubling to a day, after it fails, keeping the
// count across an install until that version is seen running, and lets
// three installs succeed in an hour and six in a day.
//
// A build without the feed's key or the signing team (a local build) has no
// installer, and says so (ErrNoInstaller).
package macupdate
