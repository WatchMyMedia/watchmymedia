# Windows desktop app

The notification-area app supervises the same Go server used on other platforms.
It has been on <https://watchmy.media/download> since 1.0.0 (2026-11-06): every release
has a signed installer, and the app updates itself from **Check for updates…** in its
menu (Signed updates below). This file is for building and testing it.

Build on the development Mac or Mac Studio:

```sh
make windows-test
make windows-app VERSION=development
```

`build/windows-app/` contains `WatchMyMedia.exe`, `watchmymedia-server.exe`,
FFmpeg, FFprobe and its version/licence files. The desktop app requires **Windows 11
25H2 or later on a native x64 PC** (build 26200+, Intel/AMD). Windows 10, older Windows 11,
Windows Server and ARM64 emulation are outside the desktop policy. The portable server
keeps its separate platform support. Copy that folder to a supported PC and open
`WatchMyMedia.exe`. First launch asks what the PC does: run a media server, or
help a server elsewhere convert video (A worker, below). For a server, the tray
icon opens the browser with a left click; right click or keyboard activation opens
the native menu, and its first launch opens setup once. All library and
transcoding settings stay in the web app. A PC that already has a server stays one.

Data and logs live in `%LOCALAPPDATA%\WatchMyMedia`, with `Logs\server.log` and
one rotated `.1` file. When the server starts is a choice of three, in the
installer and in the menu: When I sign in (the default, this user's Run registry
key), Only when I open WatchMyMedia, or Before anyone signs in, which runs it as a
Windows service (below). Quit closes the server's stdin, waits up to five seconds and then
kills its job if necessary. A tray crash closes the job and also ends the server
and its descendants. The PC stays awake while the server reports playback.

One instance runs per Windows user. A second launch opens its browser. If another
user or program owns the port, choose **Use another port**; the app saves its new
port in `tray-port`. It does not attach to the other server. In a release build,
**Check for updates** opens WinSparkle, which installs a newer signed release when you
agree; a development build has no feed, so it opens the web Settings update check
instead (Signed updates below).

Developer/test arguments:

- `-data-dir <folder>` and `-port <number>` select isolated data and a port.
- `-no-browser` suppresses automatic setup opening and error dialogs.
- `-quit` asks the current user's running tray to stop, including for upgrades.
- `-check-platform` checks native OS/product/architecture and exits with 0 or
  1633 (unsupported), without a dialog or starting the server.
- `-platform-report <file>` also writes those checks as local JSON, with no user
  or library data. It exits after the check.

On hosted Windows, `windows/smoke.ps1` uses a fresh synthetic server with discovery
off. It checks first run, one instance, graceful quit and force-kill cleanup.
The supervisor tests also exercise crash/restart, a stuck child, port conflicts,
setup opening once, invalid local replies and log rotation.

Windows launched without a real PC to test on, so these are still to be checked on a
real Windows 11 PC: menu, keyboard, DPI, theme and sign-in behaviour, installing,
updating between two signed releases and uninstalling, different-account UAC, network
shares, and NVIDIA, Intel, AMD and hybrid GPUs. Until a GPU vendor passes, nothing
claims hardware acceleration on Windows.

## Before anyone signs in: the Windows service

Choosing **Before anyone signs in**, in the installer or in the menu's **When the
server starts**, runs the server as a Windows service, so it is up after a
restart or an update even when nobody signs in. Windows asks for an administrator
once. The service runs `watchmymedia-server.exe` as the virtual account
`NT SERVICE\WatchMyMedia`, never SYSTEM, starts a little after Windows (delayed
automatic start, so a NAS on the network is reachable by then), and Windows
restarts it twice after a crash, a minute apart, then gives up until a day has
passed; the menu then says when it failed. The PC's signed-in users may start and
stop it without a prompt.

Switching stops this user's server and moves its data (the database, pictures,
seek thumbnails, downloaded subtitles and the saved port) to
`%ProgramData%\WatchMyMedia`, readable only by the service's account, SYSTEM and
Administrators; `Logs` there is readable by the PC's users and is what Show logs
opens. Library files and recordings stay where they are. The switch copies, starts
the service on the copy and removes this user's copy only once the service has
answered; if any stage fails, everything goes back as it was and the server runs
from this user's account again. It refuses when the service's folder already holds
a server: two libraries are never merged. Choosing When I sign in or Only when I
open WatchMyMedia from the service switches back the same way, into the account
that switches back. Another Windows user of the PC who has a server of their own
keeps it; there is one service per PC.

Folders:

- **Local folders** need access for the service's account. Switching gives it read
  access to the libraries' folders on this PC, and read and write to recordings
  folders. A folder the service can't read, a library's or one an admin is adding
  in the web (for a quarter of an hour after its check), shows **Give access to
  the … folder…** at the top of the menu and one notification, which grant it
  after Windows asks; the web's folder check gives the same `icacls` command for an
  administrator.
- **Drive letters** mapped in someone's account aren't seen by a service. Switching
  replaces each mapped letter the libraries use with the `\\computer\share` path it
  stood for; a folder added later is typed by that path.
- **Shares on a NAS or another PC** need a sign-in the NAS knows, since it doesn't
  know the service's account. The web's Add a folder asks for one when the server
  isn't let in, once per computer, and **Settings › Libraries › Network sign-ins**
  lists and changes them. The server connects each share without a drive letter
  before it scans, and again when the NAS restarts. The password is kept encrypted
  for the service's account in `share-sign-ins`, never in the database, a backup, a
  reply or a log.

An update keeps the choice: it stops the service, replaces the files and starts it
again. Uninstalling removes the service and keeps its data in
`%ProgramData%\WatchMyMedia`, unless asked to delete it; a later install picks it
up. When another app has the service's port, the service keeps running and waits;
**Use another port** moves it to a free one, which it keeps.

The elevated steps, which the installer and the tray run and CI drives. A
step the tray starts takes no path from it: `-pipe` names a pipe the tray made
for that step, which only its account and administrators may open, and the
step reads what to do from it and reports over it, one JSON message a line
(`service.Message`). `switch-back` moves the data into the folder of the
account at the pipe's other end. `service-smoke.ps1`'s `Step` plays the tray.

```powershell
.\WatchMyMedia.exe -no-browser -service switch -from-desktop        # the installer's move
.\WatchMyMedia.exe -no-browser -service prep -pipe <pipe>           # as the user, then:
.\WatchMyMedia.exe -no-browser -service switch -pipe <pipe>
.\WatchMyMedia.exe -no-browser -service switch-back -pipe <pipe>
.\WatchMyMedia.exe -no-browser -service grant -path "D:\Movies|D:\TV" -write D:\Recordings
.\WatchMyMedia.exe -no-browser -service install|start|stop|status|other-port|remove [-remove-data]
```

`windows/service-smoke.ps1` runs all of it on hosted Windows CI: the installer's
`/SERVICE`, the move, a granted folder, a mapped letter, a share given to the
account, a share only a NAS user may read with a wrong and a right password, a
folder the service can't read, a crash, another app on its port, switching back and
again, an update and uninstalling.

Only real hardware can settle:

- Hardware encoders from the service. It runs in session 0 under its own account,
  where a graphics driver may not offer its encoder. When detection finds none
  where the last detection, from before the switch, had one, the server logs a
  warning and converts with the processor, and Settings › Transcoding says so. CI's
  runners have no GPU; NVIDIA, Intel and AMD PCs are still to check.
- A real NAS: its sign-in, a NAS that is off at startup or restarts, a NAS that
  already has a connection from this PC as another user (Windows error 1219, which
  the server answers by dropping its own connections to that NAS and trying once
  more), and SMB signing or guest settings. CI's shares are on the runner itself.
- A restart of a real PC with nobody signed in, Wi-Fi that connects only after
  sign-in, and a standard account switching, which Windows asks for an
  administrator's password.
- The tray's dialogs, menus and notifications as Windows draws them: CI drives the
  elevated steps, not the menus.

## A worker for another server

A PC can convert video for a WatchMyMedia server elsewhere on its network, so the
server streams to more people at once. Setup asks three things: which server (the
ones on the network, found with Windows' own DNS-SD, or an address), an admin's
approval of the code it shows (on the server's Transcoding page, or with **Sign in
and approve**, which opens the approval page in the browser; once approved, the
page sends the browser to `watchmymedia-worker://approved`, which the installer
registers: setup comes forward and the PC finishes the approval with what the
page handed back), and then it says the
PC is ready, naming the graphics card it converts with, or that it converts on its
processor and how many plays at once. A network Windows treats as public hides the
server; setup then offers Windows' network settings. A server on a release older
than the first with a worker is listed as **Needs an update first** and can't be
chosen.

The tray runs `watchmymedia-server.exe worker` with
`WATCHMYMEDIA_WORKER_INSTALL=windows-app` and its folder in
`%LOCALAPPDATA%\WatchMyMedia\Worker` (logs in `Logs\worker.log`). The program
keeps the server it follows in `server.json` there, and the machine's id in
`machine-id`, which only joining as a new machine changes, and is told a new one through
its control address; the tray keeps the PC's key in the Credential Manager once the
program has joined with it, and hands it to the program on its standard input, never
in its environment. Its icon's left click opens Settings: Open server, Take new
plays, Plays at once, the server, the PC's name, when it starts, keeping the PC awake
while plugged in, Update automatically, Use as a server and Leave. Each applies as
soon as it changes. It stays awake while it converts, on battery too.
The right click opens the menu: what it is doing, Pause or Resume, Open the server,
Settings and Quit, which asks first while plays convert. When the server runs
another version, the PC updates to exactly that version, betas included and older
ones too, but never one older than 3.3.0, the first with a worker; a server
older than that needs an update first. With Update automatically on, the tray
asks the update task, which installs it as SYSTEM with no one there (below);
with it off, or after a try failed, the menu offers **Install WatchMyMedia
X…**, and Windows asks for an administrator only after that click. Either way
the version comes from `releases.json` on the download site. The installer's
size, SHA-256 and update signature must match the list, as WinSparkle checks,
its Authenticode signature must be the publisher's in `signing-identity.json`,
and none of its certificates revoked (when Windows can reach the authorities to
ask), and its version resource must say the version asked for; nothing that fails is
installed. Until the list has it, setup says so. The menu says when a try
failed, and when a folder someone else made is in the update's way, which to
delete. A server's menu has **Make this PC a worker…**; each way asks
first. Leave has the server forget the PC; when it can't be reached, the PC forgets
its key anyway and setup says to remove it on the server's page. Uninstalling has
the server forget the PC and forgets the key whatever the answer; when the server
wasn't told, the worker's log says to remove the PC on the server's page. Leave
keeps the machine's id, and so does an uninstall from an account with a library,
which keeps its data unless asked. An account with no library keeps nothing of the
worker's, and the worker service's folder goes whether or not the service is still
there (a switch back keeps its logs until then), when it is WatchMyMedia's.

When the server turns the PC away, setup says when it may ask again and never asks
by itself; when five machines are already waiting, it asks again by itself when the
server says it may; and through a proxy it asks for the server's own address. Each
offers another server. Once joined, the menu's first line and the top of Settings
say when the server removed the PC (Ask again), no longer knows its key (Ask
again, kept until then), or sees its approval on another machine as well (Join as
a new machine, with a new key and machine id).

**Before anyone signs in** runs the worker as the Windows service
`WatchMyMediaWorker`, under `NT SERVICE\WatchMyMediaWorker`, with its folder in
`%ProgramData%\WatchMyMedia Worker`. Its key is sealed for the PC with Windows'
data protection, in a folder below that only the service, SYSTEM and
Administrators may open; the PC's users may only list the folder and read the
status file the program gives them. The tray app hosts it (`-service worker-run`)
and keeps the PC awake for it; every account's tray shows it. Windows asks for an
administrator to switch either way, to choose another server, ask again or leave,
and to change its Keep awake, which is the PC's. The old mode stops before the new
one starts, as a server takes one worker a PC, and the key, the server and Keep
awake go across, with the machine's id.

A worker updates to its server's exact version with no one there, as the
installer needs an administrator. The installer registers the scheduled task
`\WatchMyMedia\Worker update` (`-service update-task`; the uninstaller's
`update-task-remove` deletes it), which runs `-service worker-update` as SYSTEM
when a worker writes that it needs a version (a Windows event from
`WatchMyMedia worker`: the service's host, or a signed-in tray with Update
automatically on) and once a day. It installs the version the program's
`update.json` names, never one older than 3.3.0 or one its publisher
withdrew. The service's it follows exactly, older or a beta too, once its
folder and the file are known to be only SYSTEM's, Administrators' and the
service's. A signed-in worker's is read as that person, who may write it, so
from it the task installs only a newer release of the kind installed (a beta
only over a beta); anything else waits for an administrator, who installs it
from the tray. It follows only the worker the PC runs: while the worker service
is installed, the service's alone, since each tray then watches it rather than
running its own, and a tray that starts watching it deletes its account's own
`update.json`; while it isn't, the signed-in workers'. Following both would
install one release and then the other whenever their servers were on
different releases. It checks the installer's two signatures
and that its version resource says that version, keeps a checked installer for
the next try, waits for the installer and records each try, its exit code and
why it failed in `HKLM\SOFTWARE\WatchMyMedia\Worker update`, where the tray
reads it. After a failure it waits an hour before it tries any version for the
same asker, then twice as long each time, a day at most. The service and the
workers of people signed in keep their waits apart, and a version it won't
install, because it isn't released or isn't newer, isn't a failure: it tries
the next one asked for. Someone can also install it from the tray's menu, which runs the same
step with `-update-to` after Windows asks for an administrator. It works in
`%ProgramData%\WatchMyMedia Worker Update`, which only SYSTEM and Administrators
may open, and logs to `update.log` there.

The installer quits the trays in every signed-in session when SYSTEM runs it,
checks that nothing else uses the files before it stops a service, renames the
programs it replaces to `.old`, and, if it stops, puts back the files and
starts again the services and trays it stopped, unless the folder was one the
PC's users could change (below). Each tray opens again with
its person's own session token, as Windows gives it: their standard user one
under UAC, and their elevated one only where their whole desktop already runs
elevated (UAC off, the built-in Administrator), as the tray they had did.
Windows doesn't let a standard user's program add a notification-area icon on
such a desktop. Before anything else it checks the folder it installs in
(`-secure-install-dir`), and SYSTEM refuses to run the app from a folder the
PC's users can change. It takes only a folder of its own: a new or empty one,
or WatchMyMedia's install holding only the files the installer puts there. A
drive, one of Windows' own folders (Windows, Program Files, ProgramData,
Users), a folder with anything else in it, and a folder under one the PC's
users could rename, up to the top of the drive, are refused, with every file
checked before anything changes. The top of a drive on the PC may let them
modify it, as Windows 11 does on every drive it formats: no one can rename or
delete a drive's top. The top of a drive made from a folder (`subst`), a mapped
drive or a share is that folder, and is held to the same rule as any other.
WatchMyMedia installed by an earlier version under a folder the PC's users
could rename is refused the same way, and told to install in Program Files or
a new folder at the top of a drive and then delete the old folder. An install
in another folder moves it: the installer stops what runs from the old folder,
moves the services, the update task, the firewall rule and each account's
start at sign-in to the new one, and leaves the old folder for its owner to
delete. Run by hand, the installer offers Program Files for such an install
(`-check-install-dir`); the update task's run stops there and logs why. A
folder only administrators could change already is closed again
in place: a file another program has open to write is refused, the files
checked stay open meanwhile so that no one can open them to write, rename or
delete them, and anything put in the folder meanwhile is refused. A folder the
PC's users could change, as one made at the top of a drive takes the drive's
permissions, is never closed in place: what someone opened in it before, a
file mapped to write or a handle that changes permissions, would outlast the
close. Once nothing runs from it the installer moves it aside whole, beside it
as `NAME (old)` (`-move-install-dir-aside`), writes every file new in a new
folder only administrators may change, and after the install removes what it
moved aside, but for what isn't WatchMyMedia's or is still in use
(`-remove-old-install-dir`), which it names: in a window, or, for the update
task, in its `update.log`. It moves only WatchMyMedia's install or an empty
folder. Before the move, the services that run from the folder start only when
asked, and each account's start at sign-in for it, signed in or not, is taken
out and kept (`-hold-starts`), so nothing in it starts by itself, not even at
the restart a stop may ask for; the install puts both back once it has
finished (`-release-starts`). A hold that fails partway puts back what it
held before the installer stops, and names what it couldn't. If Windows won't move the folder, because
something in it is in use, the installer stops and says to restart the PC and
run it again. An install that stops after finding such a folder puts nothing
back and starts nothing in it again, and says so, naming the folder aside once
there is one, and that the services and the start at sign-in stay off until an
install finishes. SYSTEM runs nothing from a folder holding anything the
installer didn't put there, or a file the PC's users could change. Until the
folder is checked the installer runs nothing from it: it quits the trays,
checks for other users and stops and starts the services from its own copy of
the app, so after a refusal nothing in the folder runs. Each other person's
tray quits itself, in their own account; the installing administrator's own is
asked to quit from the installer's copy, which would otherwise run the
folder's program elevated.

```powershell
.\WatchMyMedia.exe -no-browser -service worker-install -pipe <pipe>   # the key comes over the pipe
.\WatchMyMedia.exe -no-browser -service worker-remove -pipe <pipe>    # hands the key back; removes its folder once kept
.\WatchMyMedia.exe -no-browser -service worker-control -do server -server-address http://192.0.2.10:27587 -pipe <pipe>
.\WatchMyMedia.exe -no-browser -service worker-control -do ask-again|join-new|leave -pipe <pipe>
.\WatchMyMedia.exe -no-browser -service worker-keep-awake -do on|off -pipe <pipe>
.\WatchMyMedia.exe -no-browser -service worker-install|worker-start|worker-stop|worker-remove [-remove-data]
.\WatchMyMedia.exe -no-browser -service worker-update [-update-to 3.3.1]
```

`worker-remove` without `-pipe` has the server forget the PC first, as
uninstalling does.

Hosted Windows CI runs the update task as SYSTEM end to end (`update-smoke.ps1`,
below), with a failed install, a custom install folder, a standard user's tray
in service mode and a restart while converting. Still to check on a real Windows
11 PC, each as a step:

1. Setup, Settings and the menus as Windows draws them, at 100%, 150% and 200%
   scale and in dark mode, and with Narrator reading setup's server list.
2. **Before anyone signs in** from the tray: the UAC prompt names WatchMyMedia,
   and saying no changes nothing and leaves the menu item there to try again.
3. Finding a server on the home network, on a network Windows calls private and
   on one it calls public.
4. The graphics card from the service, in session 0: join with the service, play
   something that converts, and check the server's Transcoding page names the
   card (NVIDIA, Intel and AMD where there are PCs with them).
5. Sleep: with the lid closed on mains power and Keep awake on, the PC stays
   awake; on battery it sleeps unless converting; on a Modern Standby laptop,
   that a play converting holds it awake and that it joins again after waking.
6. An update between two signed releases while converting, by the task (Update
   automatically on) and from the menu, with a tray open in two signed-in
   sessions: both trays close and come back, and the play moves to another
   machine and back.
7. WinVerifyTrust finding the timestamp on a real signed release
   (`update-smoke.ps1` signs without one, which only CI-only builds accept).

## Collect hardware test evidence

With PowerShell 7 (`pwsh`) on Windows, point the collector at a complete normal app
folder from a build or installation. Run when other transcodes have stopped; test
concurrent playback separately. Use a new report directory for each run:

```powershell
pwsh -NoProfile -File windows/hardware-check.ps1 -AppDir build/windows-app -ReportDir build/hardware-local
# One explicit CUDA index, including zero:
pwsh -NoProfile -File windows/hardware-check.ps1 -AppDir build/windows-app -ReportDir build/hardware-cuda-0 -Backend nvenc -Device 0
```

The default run probes software, the unnamed NVENC/Quick Sync/AMF defaults, then every
matching named native adapter. `-Backend software`, `nvenc`, `qsv` or `amf` narrows it;
`-Device` requires an explicit hardware backend. Defaults are not assigned a guessed
GPU identity, and CUDA and DirectX indices are never translated. The run has a
15-minute total budget (`-MaxMinutes 1` through `60`), with at most 150 seconds per
probe. Timeouts stop that command and its descendants, retaining partial results.

`report.json` records binary hashes checked before/after the run, the native desktop
policy report, driver versions, the native inventory, and each probe's diagnostics and
capabilities. [Local CIM display-driver metadata](https://learn.microsoft.com/en-us/windows/win32/cimwin32prov/win32-videocontroller)
has no CUDA/DXGI index mapping and is recorded separately. An unavailable metadata query
is reported explicitly. Per-probe JSON/stderr files remain beside the aggregate report.
These are private diagnostic files, including executable paths; the collector uploads
nothing and does not read libraries/configuration, start the server or change Settings.

Exit 0 means collection completed, including any `software-fallback` outcomes. Hardware
success requires the requested backend, encoder, explicit device (when given) and a
successful encode diagnostic. Software rows describe the CLI's selected encoder and
availability; the CLI does not run a libx264 encode check, so actual software playback
is still a separate acceptance check. Missing/invalid results, changed binaries/inventory and
timeouts make collection incomplete and return 1. `acceptanceComplete` always stays
false: real desktop operation, vendor/hybrid coverage, HDR/subtitle picture checks,
concurrent sessions, network shares/UAC and signed updates still require acceptance.
Windows Server can collect portable-server evidence but stays outside desktop acceptance.

Run the dependency-free helper checks with
`pwsh -NoProfile -File windows/hardware-check-test.ps1` on the Mac or Windows.
Hosted Windows CI also runs the actual packaged collector in software mode and retains
its private `windows-hardware-check` artifact for seven days.

## Development installer

Install NSIS 3 (`brew install makensis` on the Mac), then run
`make windows-installer VERSION=development`. It writes
`build/windows-installer/WatchMyMedia-development-x64-setup-unsigned.exe`, without deleting
kept files in `dist/`. Local installers are unsigned; signing runs only in CI
(see Signing below).

The installer invokes the packaged app's native platform check before changing
the installation, firewall, registry or user data. An unsupported system receives
the Windows 11 25H2+ x64 requirement; silent installation returns 1633 without
showing a dialog. Uninstall and quit helpers remain available for cleanup.

The installer runs elevated to write Program Files, shortcuts and the server's
private/domain network firewall rule. Its `-desktop-action` helper obtains the
interactive Explorer user's token and environment before launching the normal app
or changing that user's sign-in setting. It refuses to launch an elevated server
through an elevated desktop shell when it starts the app itself, after an
install; trays the update task closed open again as they ran (above). No interactive shell or failed identity
transition produces an error and leaves launch to the Start menu; it does not
fall back to running the server as the installing administrator.

Upgrades ask the running app to quit and wait for its instance handle to disappear
before replacing files. Quit the app in other signed-in sessions too; a locked
executable stops installation rather than deleting another user's processes.
The silent installer accepts `/S` and an optional `/START`; a silent update keeps
the previous sign-in choice. Interactive installation asks nothing about how
WatchMyMedia starts: a new install starts at sign-in, an update keeps the choice
made in Settings, and first launch asks what the PC does. It offers an Open
WatchMyMedia finish checkbox. Uninstall retains data by default;
interactive uninstall can explicitly delete the desktop user's default data.
Data belonging to other Windows users is never removed.

`windows/installer-smoke.ps1` is for disposable hosted Windows only. It checks
installation, firewall scope, an installed server, upgrade while running and
uninstall with retained synthetic data. Different-account UAC credentials and
multiple signed-in users still need real Windows acceptance testing.

## Signed updates

The build bundles WinSparkle 0.9.4 from its official archive, pinned by SHA-256.
It loads the DLL by its full installed path with dependency lookup restricted to
that directory and System32. The integration is inactive unless a release build
sets both `WINDOWS_UPDATE_FEED_URL` (HTTPS) and `SPARKLE_PUBLIC_KEY` (base64 Ed25519
public key). These are build inputs, not runtime environment overrides.

A worker matches its server's version instead, which may be a beta or older, so
it reads `releases.json` beside the feed for that version's installer and checks
the same key, and the installer's Authenticode signature as well (A worker for
another server, above). The feed's address and the key are compiled into
`internal/release`, which both use.

Configured releases use the tray's **Check for updates** action to open WinSparkle;
automatic background checks are disabled. WinSparkle verifies the installer's
EdDSA signature. Version comparisons use the same numeric release order as the
Mac/Android builds, including prereleases. The shutdown callback asks the tray to
close its server before the installer runs. Development builds keep opening the
web Settings update check instead. The tray starts its server with
`WATCHMYMEDIA_INSTALL=windows-app`, so that check (Settings › General) links to the
installer, never the portable archive, and offers only releases that have one.

Release builds set both: the feed is `https://downloads.watchmy.media/windows/appcast.xml`
and the key is the Mac app's Sparkle key. `deploy/release/publish.sh` writes that feed
from `releases.json` (`manifest.py windows-appcast`): every stable, unyanked release
whose installer has an EdDSA signature, which `publish.sh` makes with Sparkle's
`sign_update` and the `SPARKLE_PRIVATE_KEY` secret. Each item carries the build number
as `sparkle:version`, `sparkle:os="windows-x64"` and Windows 11 25H2
(`10.0.26200`) as the minimum. WinSparkle has no beta channel, so pre-release
installers can be downloaded but are never offered as updates. Yanking a release in
the Downloads workflow writes the feed again without it.

The feed and the Windows downloads go out only when the `PUBLISH_WINDOWS_APP`
repository variable is `true` (Releasing below), as it has been since 2026-11-06.
1.0.0 was the first release published with the feed; update acceptance between two
signed versions on a real PC follows the launch. Never put an unsigned installer in
the feed: only the release job's verified installer reaches the publisher.

## Signing

Builds are signed with Azure Artifact Signing as Eldwick Software LLC, only in
jobs that use the `windows-signing` environment, which admits only `v*` tags (the
Azure and GitHub setup is in the maintainers' own notes, outside this repository):

- release.yml's `windows` job signs every release (Releasing below);
- CI's `windows-signing` job signs a development build on request: run the CI
  workflow by hand on a `v*` tag with **Also sign and verify a Windows installer**
  (`gh workflow run ci.yml --ref vX.Y.Z -f sign_windows=true`). v0.5.9 and older
  tags predate the job.

Both sign inside out:

1. `setup-signing.ps1` fetches the pinned SignTool and Artifact Signing client
   (NuGet packages checked by SHA-256) and writes their metadata.
2. `sign.ps1` signs the tray app, server, FFmpeg, FFprobe and WinSparkle DLL,
   with a timestamp, and checks each signature. It refuses a file that already
   has a signature.
3. `installer.sh --sign` has NSIS sign the uninstaller before embedding it
   (`!uninstfinalize` in `installer.nsi`), keeps that signed copy as
   `build/windows-installer/uninstall.exe`, then signs the installer.
4. `verify-installer.ps1` checks all seven signatures and only then renames the
   `-unsigned.exe` staging file to the public `-setup.exe` name. The staging
   name keeps an unchecked installer out of the release manifest even when it
   is signed; filename recognition by the manifest is not signature validation.
5. In CI only, `signing-smoke.ps1` checks that the gate refuses the installer
   with one byte changed, and a look-alike signature with the same name and EKU
   under another root.

Artifact Signing issues a new three-day certificate every day, so
`verify-installer.ps1` pins no thumbprint. `signing-lib.ps1` accepts a signature
only when Windows reports it valid, the signer's CN and O are the publisher in
`signing-identity.json`, the certificate carries code signing and that file's
identity-validation EKU, its chain ends at the pinned Microsoft Identity
Verification Root Certificate Authority 2020, and it is timestamped (without a
timestamp it would stop verifying when the certificate expires).
`signing-test.ps1` tests the identity rules on the Mac or Windows.

The CI job uploads its promoted installer as the private `windows-signed-installer`
artifact for seven days, for testing on a real Windows 11 PC. It is not a release
or a download.

## Releasing

Each `v*` tag's `windows` job in `release.yml` builds the app with the release
version, the feed URL and the update key, signs and verifies it as above, and attaches
`WatchMyMedia-X.Y.Z-x64-setup.exe` to the GitHub release. The maintainers then publish
the release to downloads.watchmy.media, outside this repository: the installer goes
under `windows/`, into `releases.json`'s `windows-app-amd64` asset, the update feed and
`/windows/latest`, as it has for every release since the Windows launch on 2026-11-06.
Before a release has a Windows installer, `/windows/latest` redirects to the download
page and the feed is 404. Publishing a version again replaces its files and its entry.

Successful Windows CI keeps the unsigned installer as the
`windows-development-installer` artifact for seven days, for manual Windows testing.
It includes the embedded web app from the same CI run. The installer smoke checks
its actual `/setup` page, not just the local status endpoint. It is not a GitHub
release or a public R2 download.

## Hosted Windows Server validation

The normal desktop build rejects Windows Server, including GitHub's hosted runner.
CI proves this with `platform-smoke.ps1` before running lifecycle tests. It then
uses `windows/build.sh --ci-server-host` and `windows/installer.sh --ci-server-host`
to make separate development-only outputs under `build/windows-ci-app/` and
`build/windows-ci-installer/`. These flags require disposable hosted Windows CI.
The exception also checks that environment at runtime, and admits only native
x64 Windows Server; it never relaxes the older-client or ARM64 checks.

These CI outputs carry a marker and distinct app/installer PE metadata. `verify-installer.ps1`
rejects them before signature validation, including when the marker is removed.
It also rejects a CI installer supplied alongside a normal app directory.
They are not the normal manual-testing installer. The usual private
`windows-development-installer` artifact retains the Windows 11 requirement.
`platform-smoke.ps1 -CIHost` verifies exception boundaries and promotion rejection;
`smoke.ps1 -CIHost` and `installer-smoke.ps1 -CIHost` exercise the separate CI build.

CI's `windows-update` job builds CI-only 3.3.0 and 3.3.1 installers for
`update-smoke.ps1`, the one place a CI-only build carries a version
(`WINDOWS_UPDATE_TEST`). `update-smoke.ps1 -Prepare` makes, for that runner
only, a release list's key and TLS certificate (`cmd/updatefeed`) and a code
signing certificate, which those builds take as their signer
(`WINDOWS_CI_SIGNER`, `release.ciSigner`) in place of WatchMyMedia's; it signs
nothing else and is never WatchMyMedia's. `cmd/workerstandin` stands in for the
worker program converting a play, where no server sends one.
Platform reports are private CI artifacts retained for seven days. This is software
coverage on Windows Server; real Windows 11 desktop acceptance is still required.
