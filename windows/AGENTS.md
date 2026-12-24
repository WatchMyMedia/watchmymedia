# Windows desktop app

Read the root [AGENTS.md](../AGENTS.md).
This is a separate, pure-Go module. The server remains in `server/`.

- `cmd/tray/`: Windows GUI entry point; `internal/winui/`: native message loop,
  menu, startup registry value and per-user launch/quit events, and the worker's
  setup and Settings windows; `internal/power/`: the keep-awake power request.
- `internal/server/`: supervisor, status polling, bounded logs and child/job lifecycle.
  Its process tests run on the Mac too; Windows runs the suspended/job path.
- `build.sh` and `resources.py`: package the tray, server and pinned FFmpeg under
  `build/windows-app/`. Generated resource objects are temporary, never committed.
- `smoke.ps1`: hosted-Windows test with a fresh data directory and its own port.
- `hardware-check.ps1`: opt-in local synthetic evidence collector for a complete app
  folder; helpers in `hardware-check-lib.ps1`, cross-platform PowerShell 7 tests in
  `hardware-check-test.ps1`. Collection success never means release acceptance.
- `internal/platform/`: the Windows 11 25H2+ native-x64 desktop gate shared by
  normal tray startup and the installer's headless preflight. The portable server
  does not import it. Quit/uninstall cleanup must stay available.
- `internal/service/` and the tray's `-service` flag: the server as a Windows
  service under its own virtual account (`NT SERVICE\WatchMyMedia`), with data in
  `%ProgramData%\WatchMyMedia`, offered by the installer and the menu's When the
  server starts. The server's side is `server/cmd/server/service*.go` (its
  account, the saved `service-port`, control 128 for another port, the drive map)
  and `server/internal/shares` (NAS sign-ins). Rules:
  - Never start a second server: with the service installed and no server data of
    this user's own, the tray is only the service's controller
    (`service.Watcher`); with data of its own, it runs that, as for another user
    of the PC.
  - What only the user's own account can see (its data folder, its libraries'
    folders, its mapped drive letters) is read as that user (`service.Prepare`)
    and handed to the elevated step over a pipe the tray makes for it
    (`service.Listen`, `-pipe`): an elevated process, or another
    administrator's, sees neither the same mapped drives nor the same
    `%LOCALAPPDATA%`. Never hand an elevated step a path the tray chose: the
    pipe takes only the asker's account and the step's own process, and a
    step derives where things go (switch-back's `To`) from the asker's token.
    The installer does the same through the desktop's token (`-from-desktop`).
  - A switch puts everything back when a stage fails (`rollback`) and reports
    its stages over the same pipe; keep both when adding a stage. A step that
    hands something back (the worker's key, on `worker-remove`) removes
    nothing until the tray says it kept it (`Message.Kept`).
  - The server keeps the Plex grants, AI keys and share sign-ins in folders only
    its own account may open, so the elevated steps enable the backup, restore
    and take-ownership privileges to copy and remove them (`forceRemoveAll`,
    which looks at each file through a handle that doesn't follow links and
    removes a link itself, never what it points to).
    The account needs full control of its data folder, not modify: the server
    sets those folders' permissions itself, and folders copied in by an
    administrator aren't the account's (`plex: Access is denied.` at every
    start, 2026-12-14).
  - `serviceSDDL` lets the PC's signed-in users start and stop the service and
    send it control 128, so the tray needs no prompt for those.
  - A listen that succeeds doesn't mean the port is the server's: Windows let
    the service bind `[::]:port` beside another program's listeners on that
    port, and IPv4 clients reached the other program (CI, 2026-12-14). So a
    service also reads Windows' listener table after it listens
    (`portHeldByOther` in `server/cmd/server/service_windows.go`) and waits
    for a port another process listens on, as for one its listen was refused;
    control 128 is heard only while it waits.
  - The task dialogs' `TASKDIALOGCONFIG` and `TASKDIALOG_BUTTON` are byte-packed
    in Windows' headers: `dialog_windows.go` writes them by offset.
  - `service-smoke.ps1` runs the whole feature on disposable hosted Windows
    only, and `update-smoke.ps1` a worker's update as SYSTEM (CI's
    `windows-update` job). What only real hardware can settle is in the
    README, as steps.
  - Both tell that a service was started again with `Service-Process`
    (`service-process-lib.ps1`, tested by `service-process-test.ps1` on any
    system): the process's id with its start. Never compare ids alone, since
    Windows gives a new process an id an earlier one had.
- `internal/worker/`: a PC that converts for a server elsewhere. The tray runs
  `watchmymedia-server.exe worker` (`worker.Controller`) and follows its control
  address (`control.json` in its folder, a Bearer token) with one long-poll
  goroutine; no timer. What the PC does is `role.json` in the per-user data
  folder, and `worker.Decide` picks the tray's mode from it and the installed
  services. Rules:
  - The worker's status is the server's `workers.ControlStatus`; the decode tests
    read both golden statuses in that package's testdata (every field, and only
    those every status has), fail without them, and refuse a field they don't
    know, so change both sides together.
  - The program keeps the server it follows and the server's pinned key
    (`server.json`), and the machine's id in `machine-id` beside it, which
    outlives Leave and other servers: only Join as a new machine replaces it,
    and only an uninstall from an account with no library removes it. The app never sets `WATCHMYMEDIA_WORKER_SERVER`
    or `WATCHMYMEDIA_WORKER_KEY_FILE`, and tells it a server with
    `POST /api/control/server` unless its status names that server's id. Servers
    are the same by id, never by address.
  - The key is the PC's own, and another server approves it too. A copy of it
    is dropped only once another has proved it: the program joined (joined,
    paused or needs update, not testing) the chosen server's id with it
    (`Status.Proves`). The app takes the file the program wrote then, and
    hands it back as the first line of the program's standard input
    (`WATCHMYMEDIA_WORKER_KEY_STDIN=1`), never in its environment, which
    other programs of the same account can read. It forgets the key only when the
    server revoked it (`removed` with no error), on Ask again after
    `server_changed`, on Join as a new machine after `duplicate`, and on Leave.
    A Leave the program doesn't answer, or answers with `left_offline`, still
    forgets it, stops the program before its files go, and setup says to remove
    the PC on that server's page.
  - The code is for this PC's window alone: never in a link, an address the
    app builds, the clipboard, a command line or a log line. Sign in and
    approve opens `<server>/settings/transcoding/approve?request=<id>&from=app`
    (`worker.ApproveURL`), from the status's `request`; a status without one
    gets no button, only the code to type. A link can be passed on, and a
    code read off one and typed at the page's fallback would let in
    whichever machine asked with it.
  - The approval page sends the browser to
    `watchmymedia-worker://approved?request=<id>&grant=<grant>` (an older
    page: no query; Not now: `closed`), which the installer registers as
    `WatchMyMedia.exe -link "%1"`. Any page can send a browser there, so the
    tray takes only those addresses, with a request id of 16 hex digits and
    a grant of 43 base64url characters (`worker.ParseLink`), passed with no
    other flag (`worker.LinkOnly`). The copy the browser starts hands it to
    this account's running tray in `WM_COPYDATA` (`HandLink`), which reads
    it again, brings setup forward and redeems the grant
    (`POST /api/control/redeem`, `Controller.Redeem`): with the account's
    own token, and for the service through `-service worker-control -do
    redeem`, which takes the grant over its pipe, when the limited token is
    refused. Since any page can send that address, `Redeem` takes a grant
    only while the status waits, for the status's request, and within ten
    minutes of Sign in and approve opening that request's page
    (`Controller.Approving`, `awaited`); anything else is sent nowhere and
    brings no UAC prompt. A grant the program says is for another request
    (`not_mine`) or one the server refused changes nothing and says
    nothing: the PC waits with its code. A
    server the program couldn't reach (502 `unreachable`) is asked again on
    the program's own route while the grant lasts, never through a second
    administrator's step, which would bring a second UAC prompt.
  - A refusal while joining is a page of setup; a fault after joining (removed,
    `server_changed`, `duplicate`) is `worker.Setup.Notice`: the menu's first
    line, and the top of Settings with its fix as buttons. A busy server is
    asked again by itself at its `retryAt` by whichever controller runs the
    program, never by a tray that only watches the service.
  - Updates install exactly the server's version, betas included, from
    `releases.json` beside the feed (`internal/release`), never the feed
    itself, which holds stable releases only. A download is taken only when its
    size, SHA-256 and Ed25519 signature (the feed's key, as WinSparkle checks)
    match the list's entry, and its Authenticode signature is the publisher's
    by the identity `signing-identity.json` names (`release.Authenticode`,
    WinVerifyTrust, in Go: `signing-lib.ps1` needs PowerShell 7), and its
    version resource says the version asked for. WinVerifyTrust checks
    revocation of every certificate but the root and refuses a revoked one;
    only when it can't reach an authority (offline, a proxy) does
    `release.Verify` check again without revocation and take it, on purpose,
    so a PC that can fetch the installer still updates. A timestamp counts
    only when WinVerifyTrust checked a counter-signer of it without fault. Never older than the floor,
    3.3.0, the first release with a worker. No one need be there: the
    program writes a Windows event, and the scheduled task
    `\WatchMyMedia\Worker update`, which the installer registers and only the
    uninstaller deletes, runs as SYSTEM on that event and daily
    (`-service worker-update`). It follows the service's `update.json` to
    any version only when `readOurs` finds the folder and the file only
    SYSTEM's, Administrators' and the service's (owner and every grant
    checked); a signed-in worker's is its person's to write, so from it
    `Decide` takes only a newer release of the kind installed (`ByWorker`)
    and leaves the rest to an administrator at the tray (`-update-to`).
    Keep that split: SYSTEM never installs an older release or a beta on a
    standard user's word. It reads only the asks of the worker the PC runs
    (`whoseAsks`): the service's while it is installed, the signed-in
    workers' while it isn't, none when Windows can't say. A tray that starts
    watching the service deletes its account's own `update.json`
    (`newWorkerUI`). Reading both installed the person's newer release and
    then the service's again whenever their servers were on different
    releases. It keeps its record in
    `HKLM\SOFTWARE\WatchMyMedia\Worker update` (`Last`): after a failure
    every version the same asker asks for waits an hour, then longer each
    time (`Retry`), so asking for versions in turn doesn't skip the wait.
    The service and the signed-in workers keep separate waits (`Waits`), so
    a standard user's failed asks never hold back the service's, and an ask
    refused before any install (not released, not newer, the wrong kind)
    counts toward neither: the step tries the next ask instead (`First`). With
    Update automatically off, or after a failure, the menu offers the install,
    and Windows asks for an administrator only after that click. The
    installer closes the trays in every session and reopens them, and on a
    failure puts every file back and starts the services again
    (`.onInstFailed`). WinSparkle can only take the newest release.
  - A release is stamped with its tag, `v3.3.0`, and a server, the feed or
    a record may write either form. The app shows and compares versions
    bare (`release.Bare`): the status is made bare as it comes in
    (`Status.bare`), and so are the network's announcements, the tray's own
    version (`newApp`), its version resources (`resources.py`) and the
    installer's (`installer.sh`). `release.Valid` stays strict: a version
    with anything around it names no file.
  - Signed in, the key lives in the Credential Manager (`WatchMyMedia/worker`).
    The worker's service (`WatchMyMediaWorker`, `NT SERVICE\WatchMyMediaWorker`)
    is hosted by the tray app (`-service worker-run`) and seals its key with
    DPAPI for the machine (`worker.Sealed`) in `%ProgramData%\WatchMyMedia
    Worker\Key`, which SYSTEM, Administrators and its account alone may open.
    Windows doesn't tell names apart by case, so nothing else in the worker's
    folder may be called `key`: the app names the program's own key file
    (`worker.KeyFileName`) rather than take the program's default, which was
    that folder. The PC's users may only list the folder, and the program refuses one they
    may write in. ProgramData lets every user make folders, and the owner of
    one can change its permissions whenever they like, so every folder a
    service keeps there (the server's data folder, the worker's, its `Key`
    and `Logs`, the update task's) is made by `secureDir`: owner and
    permissions in the `CreateDirectory` call, and permissions set on a
    handle that doesn't follow links. One already there must be a plain
    folder owned by SYSTEM, Administrators or the service's account (the
    worker's program makes its folder when it is missing); anything else is
    refused with a message naming the folder and the fix (`NotOursError`).
    Files are written whole through `files.Replace`, which makes its file
    new rather than writing into one left in the way. On Windows the program always
    writes two control files: `control.json`, whose token only reads the
    status, changes settings and tests again (anything else is 403), which the
    PC's users may read, and `control-admin.json`, with the token for
    everything, which only Administrators, SYSTEM and its own account read.
    A controller that runs the program reads `control-admin.json`
    (`ReadAdminControl`), in the person's folder too; a tray that watches the
    service reads `control.json`, and what needs more goes through an
    elevated `-service worker-control`. The stand-in program in the tests
    writes both, so a change sent with the wrong token fails there. Switching stops one mode before starting the
    other (a server takes one worker a PC) and carries the key, `server.json`,
    `machine-id` and Keep awake across; in the service's folder they take its
    permissions, as the key's folder has. The copy left behind goes once the other side proves
    the key: the Credential Manager's when the service joins; the service's key,
    handed back, waits in the app's key file until the app's program joins.
  - Setup and Settings are dialogs from templates built in memory
    (`window_windows.go`), each on a thread of its own; status changes are posted
    to them. Their words come from `worker.Setup.Screen`, `worker.SettingsWords`
    and friends, which the Mac tests word for word, so keep wording out of the
    Windows files. Setup's server list draws its own rows (`list_windows.go`);
    each row's string, which a screen reader says, has the row's every word.
    Setup lays its page out top to bottom from the `worker.Screen`
    (`lay`), measuring each heading and button in the window's own font
    (`layout_windows.go`), so long words wrap or widen rather than clip; a
    fault's buttons are its `Acts`, in order, and Enter presses only a button
    marked `Default`. Where Win32 has no control for what the design shows,
    the closest native one stands in, and the list of those goes with the
    change: the coloured dots and the green check are images drawn in Go
    (`marks.go`, tested on the Mac) shown as icons and menu bitmaps; the
    step's dots are an owner-drawn static whose text a screen reader says;
    switches are check boxes with On or Off before the box; Leave's red
    words are drawn at `NM_CUSTOMDRAW` over Windows' own button face.
  - Servers are found with Windows' DNS-SD (`DnsServiceBrowse`); a network
    Windows treats as public hides them, which setup asks the Network List
    Manager about.
Commands from the repository root: `make windows-app`, `make windows-installer`,
`make windows-test`.
On Windows: `cd windows && go vet ./... && go test ./...`; after fetching the
pinned FFmpeg, `bash windows/build.sh --smoke`. Smoke scripts require disposable
hosted Windows CI, with `-CIHost` for its separate Server validation builds.
The optional `--smoke` flag omits the web build for process-only development.
CI downloads the web artifact from the same run and builds the full app;
`make windows-app` always builds and embeds the web app.

Keep the message loop on one OS thread and move blocking process/HTTP operations
out of callbacks. Never inherit elevation for the normal tray/server: the
installer's and SYSTEM's rights never pass to it. A tray an install opens
again runs with its session's own token as Windows gives it (`asUser`),
elevated only where the person's whole desktop is (UAC off, the built-in
Administrator, CI's runner). Don't make a standard user's token from it there:
Windows refuses that program's notification-area icon, and a tray stopped on
that error has no quit event, so the next install stops for it. Every stop in `installer.nsi`'s install
goes through its `Stop` macro: the update task runs the installer silently
and learns why it stopped only from the `/REASON=` file Stop writes. The
installer, as SYSTEM or an administrator, empties that file: `.onInit` drops
any path that `-check-reason` (`CheckReasonFile`) doesn't find to be
`installer-said.txt` in the update folder, SYSTEM's and Administrators' alone,
and no `Stop` in `.onInit` may come before that check.
Suspend the
server before assigning its job; fail closed if job setup fails. Closing stdin
is graceful shutdown; after five seconds terminate the job. Never poll an occupied
port belonging to another user's server. Keep Windows CI GitHub-hosted.

Use fictional data in screenshots and fixture tests.

`installer.nsi` and `installer.sh` build the development NSIS installer under
`build/windows-installer/`. `installer-smoke.ps1` is for disposable hosted Windows.
Use the desktop user's token and environment for post-elevation launch/configuration;
never fall back to the installing administrator. Only explicit interactive opt-in
may delete the desktop user's data; silent uninstall keeps it. The worker's own
files are not that data: every uninstall forgets the worker's key, and, for an
account with no library, its folder and role (`worker.ClearWithoutLibrary`),
each step done whatever the others did (`worker.Uninstalled`).
`-secure-install-dir` runs first, from the installer's own copy
(`$PLUGINSDIR\platform-check.exe`), and so do the update's stops and the
restarts after a failure (`-install-dir` names the folder): nothing runs from
`$INSTDIR` before it is checked, and the installing administrator's tray is
asked to quit from that copy too. A folder only administrators could change
already it closes again in place: it holds the folder without delete sharing,
and each file it checked sharing only read, so a file open to write is refused
and none can be opened so meanwhile; it lists the folder again once it is
closed. Windows keeps to a handle's sharing only when the handle may read,
write, run or delete, so a hold asks for read (or list) access too
(`openHeld`); one with only permission rights holds nothing. A folder the PC's
users could change it never closes in place (exit 17, `ExitOpenInstallDir`,
which Go never uses itself, as it does 2 for a panic or a flag error): a
view mapped to write, or a handle that changes permissions, opened before
would outlast the close. The installer moves it aside through the handle it
checked once nothing runs from it (`-move-install-dir-aside`, only
WatchMyMedia's install or an empty folder), writes the files in a new folder,
removes what it moved aside after (`-remove-old-install-dir`), and after a
failure puts nothing back and starts nothing from it (`$OpenFolder`). Before
the move `-hold-starts` sets the services that run from the folder to start
on demand and takes each account's sign-in entry for it out, loading the
registry of accounts not signed in, into `HKLM\Software\WatchMyMedia\Held
sign-in`; `ensureService` and `-release-starts` put them back after a good
install. A hold that fails partway undoes itself (`holding.undo`), and its
error names what stays off; `holdFault` fails it at a step in tests. It and `installDirClosed` refuse a folder under one the PC's users
could rename, up to the drive (`aboveClosed`; DELETE is no such right only at
the top of a fixed or removable drive on the PC, `volumeTop`, never a `subst`
drive or a share), so tests and smokes install under a folder closed like
Program Files (`closedBase`), never the runner's temporary folder. An
existing install refused that way is told to move (`fixMove`): an install in
another folder than `InstallLocation` stops what runs from the old one
(`$RunsFrom`) and moves its services and sign-in entries
(`-release-starts -moved-from`). `installDirClosed` checks every file in the folder,
not just the one SYSTEM runs, and refuses any it doesn't install.
Folders an uninstall or a switch removes as SYSTEM or an administrator go only
when they are WatchMyMedia's (`removeOurs`), and `takeOver` never touches a hard
link, whose permissions are another file's too.

Signing ([README, Signing](README.md#signing)) runs only in jobs with the
`windows-signing` environment, from `v*` tags: release.yml's `windows` job and
CI's `windows-signing` job on a manual run that asks for it. Both sign as Eldwick
Software LLC, so a manual signing run needs the user's go-ahead like a release.
`setup-signing.ps1` pins SignTool and the Artifact Signing client by version and
SHA-256 (change both together); `sign.ps1` signs and checks; `installer.sh --sign`
signs the uninstaller through `!uninstfinalize` and then the installer;
`verify-installer.ps1` promotes. `signing-lib.ps1` holds the identity checks against
`signing-identity.json`: the leaf certificate changes daily, so never pin a
thumbprint, and keep the timestamp, EKU and root checks. Run
`pwsh -NoProfile -File windows/signing-test.ps1` after changing them;
`signing-smoke.ps1` is for disposable hosted Windows. Never sign CI-only builds as
WatchMyMedia. `update-smoke.ps1` signs its CI-only installers with a certificate
the run makes and throws away, which only CI-only builds accept
(`release.ciSigner`); `cmd/updatefeed` serves them from a release list on the
runner, and `cmd/workerstandin` stands in for the worker program there.

`deploy/windows/fetch-winsparkle.sh` pins the official updater DLL and licences.
It and `deploy/macos/fetch-ffmpeg.sh` unpack zip archives with `unzip` where
there is one and Windows' own `tar.exe` (bsdtar) where not: Git for Windows
2.56.1.windows.2, on GitHub's Windows images from 2026-12-07, has no `unzip`,
and its own `tar` can't read zip.
The update integration is dormant without a compiled HTTPS feed and Ed25519 public
key; release builds compile both. Keep the secure DLL lookup and signature
requirement. `deploy/release/publish.sh` writes the Windows update feed from
`releases.json` with stable releases only (WinSparkle has no beta channel), and
publishes Windows files and the feed only when the `PUBLISH_WINDOWS_APP`
repository variable is `true`: setting it is a production change for the user.
No public feed or installer promotion is authorised by compiling a build.

Normal artifacts reject Windows Server. `platform-smoke.ps1` proves app/installer
rejection before mutation; `--ci-server-host` builds separate development-only CI
outputs with a compile-time exception and CI-only marker/PE metadata. Preserve the
build and runtime hosted-CI checks, and reject those outputs from promotion even
when signed or their sidecar is removed. Do not use this exception to widen the
desktop support policy or restrict the portable server. CI still embeds the same
run's built web app, and the normal development installer stays the manual-test
artifact for supported Windows 11 PCs.
