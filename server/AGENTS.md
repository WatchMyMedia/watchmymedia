# server/AGENTS.md

The Go server. Read the root [AGENTS.md](../AGENTS.md) first: the API contract
rules, generated files and authority limits there apply here.

## Commands

From `server/` unless noted. Go 1.27 (`go.mod`), sqlc v1.31.1 and
golangci-lint v2.16.0, the versions CI pins.

| What | Command |
|---|---|
| Run with hot reload (data in `../data`) | `make dev` from the root (`air`) |
| Run on the fixture or a scratch data dir | launch configs `server-fixture`, `server-scratch` in `.claude/launch.json` |
| Tests | `go test ./...` |
| One package or test | `go test ./internal/playback -run TestVOD -count=1` |
| Vet as CI does | `go vet ./... && GOOS=linux GOARCH=amd64 go vet ./... && GOOS=windows GOARCH=amd64 go vet ./...` |
| Lint | `golangci-lint run ./...` (or `make lint` from the root, which also lints the web); `.golangci.yml` adds errorlint, nilerr, rowserrcheck, sqlclosecheck, bodyclose, noctx, modernize and gosec to the standard set, and `go fix ./...` applies the modernizers |
| Race detector, as CI's `server-race` job runs it | `go test -race -short -timeout 20m ./...` (`-short` skips the speed budgets; CI runs it on Linux, and the macOS-only code under the race detector in the `server-macos` job) |
| Regenerate queries | `sqlc generate` (or `make gen-sqlc`) |
| Regenerate the API documents and web types | `make gen-api` from the root |
| Speed budgets | `make bench` from the root |
| Update Go modules and the Go patch release | `make server-deps` from the root reports what is out of date; `UPDATE=patch` or `UPDATE=minor` updates and runs the checks (`server/scripts/update-deps.sh`) |

The tests use ffmpeg and ffprobe from `PATH`. CI runs them with the build the
releases ship: `deploy/macos/fetch-ffmpeg.sh arm64` from the root puts it in
`build/ffmpeg/darwin-arm64` (`linux-amd64` for the race job's Linux runner);
put that first on `PATH` to match. Tests skip
what the local ffmpeg can't do (libx265, the overlay filter) rather than fail.

## Layout

`cmd/server` is the binary (`serve`, `worker`, `worker-key`, `worker-update`, `openapi`, `backup`, `version`, `probe-transcoder`).
Under `internal/`:

| Package | What |
|---|---|
| `api` | Every HTTP route: huma operations registered per area (`registerActivity`, …), their input and output types, and the OpenAPI document |
| `db` | Connection, embedded goose migrations, sqlc queries (`internal/db/queries/*.sql` → `*.sql.go`) |
| `library`, `scanner`, `parser`, `probe`, `metadata`, `tmdb`, `images` | Finding files, naming them, matching them on TMDB, artwork. A library's folders, a library as read from one of them, and moving and removing a folder (`internal/library/folders.go`, `move.go`). Season line-ups, for seasons TMDB numbers differently from the files, are in `internal/metadata/seasonmap.go`; episodes named after files, for a known show's episodes TMDB does not list, in `internal/metadata/filenamed.go` |
| `artwork` | The pictures admins chose in place of TMDB's posters: uploads and links copied once, re-encoded as JPEG and named `c-<hash>.jpg` under `<data_dir>/artwork`, the address check on links, and the sweep. `images` serves them scaled on the TMDB image route; the routes are `internal/api/posters.go`. `poster_path` stays the poster to show: change it only through `SetMoviePoster`, `SetShowPoster` and `SetSeasonPoster`, and keep the upserts' `poster_source` guard, or a refresh overwrites an admin's choice |
| `trailers` | Movies' YouTube trailers from TMDB: choosing the best three, `movies.trailers`, the background refresh (`Refresher`) and whether the Trailers from YouTube setting is on |
| `related` | Related titles at the end of movie and show pages: each title's tags from TMDB (`movie_tags`, `show_tags`: recommendations, keywords, genres, billed cast, director or creator, language) and a movie's collection, written when the matcher stores a title (`StoreMovie`, `StoreShow`, in its transaction); the scoring (`Similar`, weights in `score.go`); and the background job (`Refresher`) that fills in titles matched before and refetches a title whose page was opened with data older than 30 or 90 days. Pages never wait on TMDB. The routes are `internal/api/related.go` |
| `people` | The people behind a title: its billed 12 with TMDB's person IDs, in `credits` (the cast row) and in `movie_cast`/`show_cast` (which find a person's titles for `GET /api/people/{personId}`), and a few of its crew (`crew`). A person is told apart by TMDB's person ID, never by name. Stored with the title by the matcher (`StoreMovie`, `StoreShow`, in its transaction) and whenever the related refresher fetches the title's details; titles matched before person IDs were kept have `cast_checked_at` NULL, and the refresher's fill-in fetches them one title per transaction, so it can stop and start again without fetching a title twice. A title TMDB no longer has is marked checked with its cast as it was |
| `ratings` | Review scores from MDBList beside TMDB's: the switch and the sources' order (`settings` `ratings.enabled`, `ratings.sources`; on needs a stored MDBList key, and clearing the key turns it off), one wording table per source (`sources.go`: label, name, display, spoken, votes in words, links kept only on the source's own site) that every reply uses, and the background job (`Service.Run`, `job.go`) that fetches titles in lookups of 100 to MDBList's `POST /tmdb/{movie,show}/`, wanted titles first, then never fetched, then due by age, within half of the requests MDBList said were left at the first ask of each UTC day (`budget`, `spent`), never past a reserve kept for lists, backing off 5 minutes to 6 hours after errors other than limits, and refreshes TMDB's own score and vote count on the same schedule whether or not scores are on. Scores are kept by TMDB ID in `title_ratings`; each title's lead (the first chosen source it has) is kept in `title_ratings_fetches.lead_source`/`lead_value`, NULL while scores are off, so every card query reads it with one primary-key join and no setting; turning scores on or off or changing the order rewrites every lead in one statement (`RecomputeRatingLeads`, `ClearRatingLeads`), under `Service.mu` with the job's writes. A fetch that stores scores publishes `ratings.changed`, which clients and the lists' card cache read and the library's jobs don't; the switch and the order publish `library.changed`. Pages carry TMDB's own score worded by the same table (`ratings.TMDB`, `tmdbRating`). The routes are `internal/api/ratings.go` |
| `lists` | The lists rows are made from: a `Source` per kind (TMDB's trending, charts, discover, lists and collections; MDBList with the admin's key; a saved library filter; an import of an IMDb or Letterboxd export or pasted lines), what they fetched in `media_lists` and `media_list_entries`, and the refresh job (`Service.Run`). MDBList's client is `internal/mdblist`, which review scores share: one key, one pace and one reading of the day's quota (`Client.Quota`), with its fake in `internal/mdblist/mdblisttest`; `lists` words its refusals for a list's page (`mdbErr`). Each person's watchlists are lists of kind `watchlist`, never fetched, whose rules (limits apart from the lists', names, a new title's rank below the lowest, what is kept for a title the library lacks, leaving once finished) are all in `internal/lists/watchlist.go`. A person's Tonight row is a list of kind `tonight` (`internal/lists/tonight.go`), never fetched, which `internal/api/ai_tonight.go` writes once a day and no list route changes or counts. Each person's row layouts (`user_preferences` `rows.*`, the household's in `settings` `rows.default.*`), their merge, the arranged screens and matching entries to the library are in `api` (`screen_layout.go`, `media_list_rows.go`) |
| `playback` | Direct play, remux and transcode decisions, bounded event and VOD HLS sessions, owned temporary-storage accounting, hardware encoders, Automatic quality's policy (`auto.go`) |
| `streamtest` | Test-only aggregate/per-viewer HTTP media shaper for `cmd/livetvfixture`; never wire it into the production server. `make streaming-check` runs the isolated F0/F1 harness. |
| `upload` | Production remote media upload accounting, start reservations, bounded response pacing and download priority. The API middleware covers old/anonymous media routes too; `streamtest` remains fixture-only. |
| `stallreset` | Resets the connection of a response whose bytes stop reaching the client, read from the kernel's counters (`TCP_INFO` and `SIOCOUTQ` on Linux, `TCP_CONNECTION_INFO` on macOS; nothing on Windows). `internal/api`'s `resetStalledMedia` uses it for file playback's and Live TV's playlists and segments |
| `tcptable` | Windows' table of TCP sockets with the process that owns each (`GetExtendedTcpTable`), which any account may read: which process holds a port the service wants (`portHeldByOther` in `cmd/server`), and which is at the other end of a connection to a worker's control address (`connSessions`). The one reader of it |
| `ffexec` | Runs every ffmpeg and ffprobe: its own process group, killed with the server, the end of stderr kept |
| `replace` | Replaces a file whole by renaming a finished one over it where a reader may hold it open (`replace.File`): what a worker's run sends into a session's folder, and the files a worker writes for its app. Windows refuses such a rename while the file is open or being renamed away, so a refusal is tried again with a growing wait, about a third of a second in all; readers read the whole file and close at once, or claim it by renaming it away first (`openPlaylist`) |
| `workers` | Other machines on the local network converting this server's plays. The keys they join with (`Keyring`): the configuration's (`WATCHMYMEDIA_WORKERS_KEY`, which `watchmymedia worker-key` makes) and those an admin makes, each standing for an Ed25519 key pair drawn from it (`sharedPair`, HKDF-SHA-256), kept as its public key in `worker_keys` and in memory, so no request reads them and nothing kept proves a join. A key made before keys stood for key pairs is kept as its SHA-256 until it is bound (`Keyring.Bind`, one statement, the first bind wins, the SHA-256 then replaced by the public key's): by a worker of an older version, which sends the key itself, whenever it comes, or by a worker's proof that it knows the SHA-256 over its hello and the public key it binds (`bindProof`), until the `bind_by` that 00068 gave it, 30 days on. Logs name a key by its name and ID, never its hash. The server's side (`Server`), which does nothing until a worker joins: the routes under `/api/worker/`, answered in front of the API's router (`Front`) while there is a key and only from the local network, the workers that joined, and a `playback.Placer` with a `playback.Machine` for each worker. The worker's side (`Client`, run by `watchmymedia worker`): it joins, builds each run's arguments itself (`playback.UnmarshalJob`, `Job.Args` with its own capabilities and paths), reads the library file itself where it has it (`direct.go`) or through a loopback `source` that holds the run's token, draws a text track burned in from the file from a copy of the track alone (`Subtitles.BurnIn`), and sends what ffmpeg makes back with `playback.RunSender`. `internal/workers/startup` writes what starts a worker (a Kubernetes DaemonSet through the vendor's device plugin or mounting `/dev/dri`, `docker run`'s env file and command, Compose, the Linux package's `worker.env`) from templates embedded once: the admin API writes it with a new key filled in, and `make worker-examples` writes the examples in `deploy/workers` (`TestExamplesAreCurrent`), keyless for `docker run` and the Linux package, whose machine asks to join. `internal/workers/claim` is a Mac worker's launch daemon, which runs it before anyone logs in as the account that claimed the machine (`WATCHMYMEDIA_WORKER_RUN_AS=owner`; `claim.sock`, whose peer's uid it reads, four connections an account at most of its 16 (`TestSocketSharedBetweenAccounts`), and `owner` in the daemon's folder under `/Library/Application Support`). It runs only when that folder and `owner` are root's alone, neither a link nor written by others (`TestFolderIsRoots`), and starts the owner it names only while it is an administrator, never root (`TestKeptOwnerIsAnAdministrator`). Root opens nothing in the owner's `data/`: it makes the folder new, gives the opened folder to the owner, and the worker it starts (`WATCHMYMEDIA_WORKER_DAEMON_CHILD=1`) writes and rotates its own `worker.log` (`claim.OpenLog`); a link planted there is never followed as root (`TestRootOpensNothingInData`). The daemon keeps its own log, which launchd opens (`claim.DaemonLog`), to 5 MB and one older file (`claim.KeptLog`), only while its standard error is that one file (`TestKeptLog`). The worker it starts says which version it needs on a socket it inherits (`claim.PipeEnv`, descriptor 3), never in `data/`: root checks it again (`internal/workers/floor`, whose release versions have no number with a leading zero, as `deploy/release/floor.sh` holds a tag) before handing it to `Service.Want`, and `Service.Tell` sends back how installing goes, which the status's `update` shows as `state`, `error`, `detail` (a short code saying more of the error, as `too_old` with `not_out`) and `retryAt` (`TestDaemonPipe`, `TestPipeStateLines`); an updater an app starts reports the same with `POST /api/control/update`. `internal/workers/macupdate` is that installer, for both: the daemon runs it as root (`Root`, given the version by `Service.Want`, draining the worker with `Service.Quiesce`, which never cuts a play off: past `Ceiling` the update waits; the daemon stops for launchd only once the installer is done, `wireDaemon`), and the app starts `watchmymedia worker-update <version>` as the person logged in, never as root (`App`), which installs only what `update.json` names (`workers.UpdateTo`, read again just before the swap), waits until nothing runs from the bundle (each process's program as the kernel gives it), swaps and opens the app again. It finds the version in the Mac feed (`FeedURL`, `Host` alone, no redirect off it; no variable or flag changes them, tests give their own), which keeps the newest ten releases of each channel, so an older one is `not_out` with `too_old`. It checks the download against the Ed25519 key and the copy staged from the image against the team and identifier compiled in (`macos/updater-flags.sh`; a build without them has no installer and says `no_installer`), requires the app's service plist (`ServicePlist`) to carry exactly the launch constraint of that team and the helper's identifier (`<identifier>.watchmymedia`, which the helper's requirement names too), so launchd runs no other helper as root (`not_signed` with `launch_constraint`; `internal/workers/macupdate/testdata/service-constraint.json` holds the release's, which the Mac app's own test reads, `TestTheReleasesLaunchConstraintIsTheAppsOwn`), checks the copy again after the wait for plays, holds the staging folder and the app's folder by their handles and swaps it in with `RENAME_SWAP`, undoes a swap whose names don't then hold the copy and the app it started from (`TestAnotherFolderAtTheAppsNameIsLeftAlone`), then checks the app in place and swaps the old one back if it fails (`TestATamperedCopyIsNotInstalled`). It refuses a copy with a file also named outside it. Just before the swap the staging folder becomes `kept` and the record names the swap (`Kept`, `Swapping`), on the disk with its folder; only the swap changes `kept`, so what it holds says whether the swap happened (`TestAnInstallerStoppedAfterTheSwapLeavesTheCheckToTheNextStart`). The new program's first start (`Installer.Confirm`, from the daemon and from an app's worker; the daemon's worker also settles what the app's way left in its account's folder) settles the kept app by what the app's name holds: the copy is checked again, and the old app goes once it passes or is put back when it fails; with nothing there the old app stays kept; anything else is an app put there since, which stays (`TestTheNextStartPutsBackAnAppWrittenAfterItsChecks`, `TestAFolderPutAtTheAppsNameDuringTheFirstStartsCheckIsLeftAlone`). A put back swaps out only that copy and swaps again what else it took out (`TestThePutBackAppMustBeTheKeptOne`); one that fails holds the start, with no check between tries, a minute doubling to an hour (`HeldError`, `TestAnOldAppThatCantBePutBackStaysKept`), and the held worker answers only its control address, whose update says `not_signed` with `put_back` and the next try whatever `update.json` names (`Client.Hold`, `TestAHeldStartSaysSoOnItsControlAddress`; a held daemon starts its worker so, `heldEnv`). That check runs inside the program it checks, and in the app's way another process of the person's account can write a file of the copy it opened before the last check: so the Mac app checks the worker program's signature before it runs it and, by its pid, once it has started, and on a refusal runs the kept app's `worker-update --put-back <version>` (`Installer.PutBack`, recorded as `not_signed` with `helper`). Where the daemon runs the worker, `worker-update` stands aside. Images are attached with `diskutil` from macOS 26, `hdiutil` before; one whose disk something still has open when it is ejected loses its volume and stays attached, so it is ejected again by its disk, until the system lists no image of the updater's and that disk is gone, whatever the tool said (`eject`, `TestAnImageWhoseDiskIsOpenIsEjectedOnceItIsnt`, `TestAToolsWordIsNotTaken`), and one an earlier run left is let go of first (`TestAnImageLeftUnmountedIsFreed`); and `ditto --noqtn` keeps a quarantine on macOS 27.3, so the copy has it taken off. Its record backs off per version (an hour, doubling to a day, the count kept across an install until that version is seen running) and limits installs that succeed to three an hour and six a day (`limit`); an installed app whose program starts as another version is that version's failure, `wrong_version`, found once and tried again after the back-off; its decisions (feed, versions, signature, record and back-off) are plain Go tested everywhere, and the system's tools are behind `System` (`Mac`), whose real tests mount throwaway ad hoc images (`TestWholePathUpAndDown`, `stage_darwin_test.go`). `startup.CheckServer` refuses an address for the server that isn't on the local network |
| `activity` | Plays now, history and statistics, with hand-written SQL tuned by `make bench` |
| `auth`, `challenge`, `turnstile`, `recaptcha`, `netguard` | Accounts, device sessions and pairing; sign-in protection, the bot check before a password is tried: `challenge` holds the `Provider` interface, the shared errors, the siteverify client both providers embed (`Verifier`: what is sent, how a reply decides a token, no redirects), and `Gate`, the one place that knows which check is on (at most one: saving one's keys clears the other's in one write), with Google's monthly count (`Meter`); `turnstile` (Cloudflare) and `recaptcha` (Google's v2 checkbox, whose "Over free quota" reply is refused though it says the token passed) configure it with their endpoint, words and codes; the real client address behind trusted proxies (`netguard.ClientIP`), and where admin and setup work; and whether an address the server connects out to is on the internet (`netguard.Public`, `DialPublic`), which artwork links and Web Push use |
| `passkey`, `internal/passkey/passkeytest` | Passkeys: the only package that imports go-webauthn (the site a ceremony belongs to, read from the browser's Origin; the options; the checks on a reply), and a software authenticator for tests. The ceremonies, the "has passkeys" answer per site and the passkey routes are in `auth` (`passkeys.go`) and `api` (`passkeys.go`) |
| `restorekey`, `internal/restorekey/restorekeytest` | Restore keys, the Android app's key that signs it in again on a new phone: the checks on a key's reply with the standard library alone (`Assertion.Verify`: the challenge, the label, the app's origin, the signature), since go-webauthn refuses a label that is not a domain name and the server's ID is the label; and a key for tests that answers as Android's does. The ceremonies, the keys' records and lifetime are in `auth` (`restorekeys.go`), the routes in `api` (`restore_keys.go`) |
| `segments`, `subtitles`, `opensubtitles` | Intro and credits detection; subtitles from files and OpenSubtitles |
| `subsync` | How one subtitle's times differ from another's: the comparison alone, from two lists of when lines start. A run of close starts counts as one (`Firsts`): a sign drawn frame by frame, or a line that comes word by word, would otherwise prove any shift. Past `mostLines` and `mostParts` it says nothing, since its work grows with their square. It reads no file and knows nothing of the server |
| `subcheck`, `internal/subcheck/subchecktest` | The timing of subtitles from outside the video put right, off until an admin turns on Fix subtitle timing: what each is compared with (`references.go`), when (as a file is played, after a download, or when an admin asks; never on a schedule or for a library), what was found, which version of a track a play gets, and the one correction it makes (`judge`: one speed and one shift). `subchecktest` has made-up films and an ffmpeg that writes their tracks |
| `shares` | The server as a Windows service (`cmd/server/service*.go`, which sets the account it runs as): one sign-in per NAS or computer, its password sealed for the service's account with DPAPI in `<data_dir>/share-sign-ins` and never in the database, a backup, a reply or a log (a `shares.Secret`, which never prints); a deviceless connection to each share before the watcher and the scans (`Reach`, `ReachAll`), again after the NAS restarts, and after Windows error 1219; and the words for a share that refuses, doesn't answer or needs a sign-in. Off Windows, and on Windows outside a service, it keeps nothing. Local folders the service can't read, its libraries' and for a quarter of an hour those a folder check found closed while an admin adds them (`NoteClosed`), are listed for the tray (`Manager.Unreadable`, in `/api/playback/local`). A service also rewrites the drive letters the Windows app left in `drive-map.json` (`library.ApplyDriveMap`) before anything is scanned |
| `sidecars` | The subtitle files beside each video, folder by folder, as the scanner and the folder watcher last saw them; a play start reads them here (`playback.SidecarsFor`) instead of listing the folder |
| `trickplay` | Seek thumbnails: the background job that makes the JPEG sheets under `<data_dir>/trickplay`, their versions and the sweep, and the I-frame track VOD master playlists offer Apple TV, made from the sheets on first request |
| `settings`, `config` | Settings kept in the database; `config.yaml` and `WATCHMYMEDIA_*` variables. `settings.ParseAddress` reads the address for people away from home as they type it, by the rules the web app's `web/src/lib/serverAddress.ts` has its own copy of: `internal/settings/testdata/addresses.json` holds the cases for both |
| `sorting` | How titles sort by name: the Leave out The, A and An switch (`Articles`, `Deps.Articles`), what a title sorts as (`Title`), how two are compared (`Key`) and the A–Z bar's letter (`Letter`). The sort titles admins set on movies and shows (`sort_title`, never written by the upserts, so refreshes keep it; folded by library moves) win over the rule: `internal/api/sorting.go`'s `titleOrder`, loaded per request with `loadTitleOrder`, is what every sort by name calls, so a library's grid, its A–Z offsets, collections, lists and the limits' title lists agree; a library's items carry the result as `sortTitle` |
| `webpush`, `internal/webpush/webpushtest` | Web Push with the standard library alone: the server's VAPID keys (`Keys`, which never print their private half), the payload encryption (RFC 8291, `Encrypt`), the VAPID token (RFC 8292) and sending (`Client.Send`, through `NewHTTPClient`, whose every connection is checked by the address guard), with what each push service answer means (`Outcome`). `webpushtest` is a browser that decrypts and a push service over TLS that checks each push. Subscriptions, the sender's loop and what a push says are in `internal/api/web_push.go` |
| `geoip`, `internal/geoip/geoiptest` | Roughly where an address is, and whose network it is on, while an admin has it on (`places.*` in `settings`). The reader of the MaxMind DB format (`mmdb.go`), over the open file: never the whole file in memory, every offset checked, a fixed number of values for one address (`FuzzDatabase`). The files in `<data_dir>/geoip`, each named with its checksum, and `settle`, the one place that decides which stay, which are open and which answer (`store.go`). The daily check and the downloads, DB-IP's from `places.url` and MaxMind's from MaxMind with the admin's sign-in, which a redirect to another host never gets, each failure worded once for Settings with its cause for the log (`fetch.go`); until a whole set of MaxMind's is in place, DB-IP's answer and are kept new. `geoiptest` writes small databases with made-up towns at documentation addresses and stands in for both sources: never put a real file, or a record of one, in the repository |
| `discovery`, `events`, `backup`, `updates`, `webui` | mDNS, the in-process event bus behind `/api/events`, backups, update checks and this release's notes (`updates.CurrentNotes`, embedded from `internal/updates/notes/`, which `deploy/release/embed-notes.sh` fills before every build and which is empty in a checkout, so a development build has none), the embedded web app |
| `ai`, `internal/ai/aitest` | The one place a feature asks a model through. `ai.Gateway` takes the person, the feature and the request (text in; text, or a form filled to a JSON Schema, out; a picture optionally in) and decides whose key the call uses: the person's own when they have one, and then never the server's; otherwise the server's when an admin allows it. It honours the server's switch, the feature's, the person's and the monthly limit, counts the use, and fails with an `*ai.Error` whose `Reason` says why (`ai.ErrOff`, `ErrNoKey`, `ErrKeyRefused`, `ErrLimit`, `ErrProvider` and the rest). `ai.Off` is a server with AI off, which is what the API gets when no Gateway is given. `aitest.Gateway` is the stand-in features are tested with: scripted replies and errors, and a record of every call. The package imports nothing of the server's, so anything may import it |
| `internal/ai/core`, `internal/ai/keystore`, `internal/ai/provider`, `internal/ai/provider/providertest` | The real Gateway and what stands behind it. `core.Service` decides each call (`resolve`, in the order `ai.Gateway` documents), counts it in `ai_calls`, holds the server key's limit (a calendar month in the server's time zone, each person's share of it, runs counted toward the month and not against a share) and is what Settings reads and changes: the switches, each person's access, the keys' records, use. `keystore` keeps each key as a file under `<data_dir>/ai-keys`, named by an opaque reference that `ai_keys.key_ref` holds; a key in memory is a `keystore.Secret`, which never prints. `provider` is the only code that talks to a provider: Anthropic and OpenAI through their official Go SDKs, Google over its REST API, and another address in OpenAI's format (the server's key only); `catalog.go` holds the models offered, their notes and listed prices. `providertest` is one local server that answers as all four do, with made-up keys; tests of the core and of the API's key routes (`newAIServer` in `internal/api/ai_keys_test.go`) run against it |
| `matching` | The record of every change to what files are matched to, and its undo; the server's own checks of matched files (title, date, length); the evidence a match is judged on; and Find matches, whose model only proposes among the server's own candidates, with the server's checks on each, and changes nothing until an admin applies a proposal. Routes in `internal/api/ai_matching.go` |
| `logline`, `internal/logline/linetest` | What the server's logger is wrapped in: every record goes on to the log as it is, and a cleaned line of it to the two sinks, `playlog` and `serverlog`. The parts and areas a line can be of, the cleaning (`clean.go`, the only one), and `In`, which names a logger's part. `linetest` is a logger that keeps its lines for a test |
| `playlog` | Each play's own log lines, kept from the server's log for as long as Activity keeps the play, and Explain this play. Routes in `internal/api/ai_playlog.go` |
| `serverlog` | The server's own log, kept cleaned for admins: its writer, its limits, detailed logging and its hour (`mode.go`), what the rules found (`found.go`), what the apps' players tell (`apps.go`) and the readers that follow it (`read.go`). The key that reads it is in `auth` (`logkey.go`), the routes in `internal/api/server_log.go`, the request line in `internal/api/request_log.go`, the apps' events in `player_events.go` |
| `watchstate` | Every change to watch state, with the guards that keep local choices safe from imports, and offline progress applied by when it happened (`ReportAt`, `MarkAt`) |
| `offline` | Offline downloads outside the database: who may download (`offline.access`) and the transfers running now; the records, routes and sync are in `api` (`offline.go`, `offline_media.go`) |
| `livetv` | Live TV: HDHomeRun tuners, channels and live HLS sessions; listings in `internal/livetv/guide`: SiliconDust's XMLTV feed (`internal/livetv/guide/xmltv`), its pictures (`internal/livetv/guide/art`), the refresh schedule and TMDB pictures and descriptions matched to listings (`internal/livetv/guide/enrich`), and each person's favourites, reminders and listings search (`internal/livetv/guide/personal.go`), with fakes in `internal/livetv/guide/guidetest` and `internal/livetv/hdhomerun/hdhrtest`. The tuner's `DeviceAuth` is a `hdhomerun.Secret`, which never prints. `internal/livetv/dvr` owns schedules, capture, shared tuners, finalization, deletion and progress handoff; `internal/growing` follows owned recording files, and `internal/bgwork` gates optional background analysis |
| `plex` | The Plex adapter; `cmd/plexprobe` is its probe, which reads and, with `-mark`, marks chosen items played and unplayed again on a server whose owner agreed, `internal/plex/plextest` a fictional plex.tv and server for tests. Its one write, `Client.MarkWatched`, is for `plexsync`'s sending of marks made here (`sender.go`, off until an admin turns it on per person), which finds Plex's items in `plex_item_index`, the import's matcher run backwards (`index.go`), and marks each with the person's own credential. `cmd/plexsyncfixture` runs a disposable loopback provider/server for browser and client acceptance ([usage](cmd/plexsyncfixture/README.md)) |
| `plexsync` | Plex sign-in, private grants, mappings, previews, durable opt-in watched imports, guarded undo and separate history. Watch mutations and checkpoints commit through `watchstate.ImportChecked`; worker and preview shutdown are awaited. A scheduled sync (`planScheduled`) writes only items an import would mark or whose source identity is not recorded yet, and adds the rest to the run's counts in one fenced update; a manual import writes every item. One item whose identity changed in Plex is skipped as unavailable (`sourceChanges`); only most of them changing stops the run as `source_identity_changed`. `TestScheduledSyncNoChangeCost` measures a 10,000-item no-change run. Episodes match by the show's TMDB ID and their numbers only when Plex numbers the show in TMDB's aired order, or in TheTVDB's with the same air date as here (`match.go`). Plex says how in the show's `showOrdering`, and when the show leaves it to the library, in the library's `showOrdering` setting (`/library/sections/{id}/prefs`); a show's metadata never says the library's. |
| `httpx`, `memo`, `internal/integrations/apiclient`, `internal/tmdb/tmdbtest`, `internal/mdblist/mdblisttest` | What the clients for outside services share: URL redaction, size-limited reads and `Retry-After` (`httpx`); bounded TTL caches and shared calls detached from the first caller (`memo`); the Radarr, Sonarr and Seerr request and error code (`apiclient`); one fake TMDB for tests (`tmdbtest`) and one MDBList (`internal/mdblist/mdblisttest`) |

## Rules

**API.** Routes are `huma.Register` calls with an `OperationID`, a summary and
`doc:` tags on fields; the generated clients use the operation IDs and field
names, so treat them as public. New reply fields take `required:"false"`. Bump
`APILevel` in `internal/api/system.go` for changes the apps must know about. Then
`make gen-api` and the Swift client steps in the root file. A refusal that
clients act on differently from its neighbours carries a problem type from
`internal/api/problems.go` (`problem`), with its status and words unchanged;
clients read the type, never the words, and `TestRefusalsCarryTheirProblemType`
makes each refusal.

**Admin routes.** Wrap an admin-only operation in `adminOp` (`internal/api/auth.go`)
rather than checking inside the handler: it refuses members and admins
without access on this request before the body is read, and it marks the
operation so `TestAdminOperationsRefuseMembers` checks it. The exceptions
are Activity's reads that only an admin gets (its devices, an address, and
the library's titles): they check in the handler with `activityAdmin`,
because an admin reads Activity from anywhere they are signed in, while
`adminOp` is for what changes the server or shows its settings. Library
maintenance (matching, rematching, hiding files, scans, and the TMDB
searches behind them) is admin work, GETs included. What members' lists
fetch from MDBList, on the admin's key, is limited in
`internal/api/media_list_limits.go`. Media tokens (`?access_token=`) open
GET and HEAD media routes only.

**AI features.** Off until an admin turns them on, and with them off no
reply a released app reads changes: `user.ai` on `getMe` and the auth
status is left out, and `getAI` says off. Three areas are built and changed
apart, and each keeps to its own files, queries (`internal/db/queries`) and
packages:

- keys and the core: `internal/api/ai_keys.go` and `ai_server.go` (a
  person's own key and switches; the server's key, switches, people, limit
  and use), `cmd/server/ai_core.go`, and the Gateway behind `internal/ai`;
- matching and a play's log: `internal/api/ai_matching.go` and
  `ai_playlog.go`, `cmd/server/ai_matching.go`;
- what viewers see: `internal/api/ai_recap.go`, `ai_ask.go`,
  `library_filters.go`, `ai_tonight.go`, `ai_scene.go` and `ai_viewing.go`,
  `cmd/server/ai_viewing.go`.

What they share is `internal/api/ai.go` (`AIDeps`, `registerAI`, the
helpers below), `internal/ai/ai.go` and `cmd/server/ai.go` (`aiInputs`,
`startAI`): add to those, don't change what is there, since the other
areas and every app are written against them. Each area's services go in
its own struct (`AIKeysDeps`, `AIMatchingDeps`, `AIViewingDeps`), built by
its own `startAI...` function, so adding one touches no shared file. Where
one area needs another's work it calls a function the other owns, declared
from the start: `forgetAIKey` (a password reset and a deleted account call
it first, so whoever sets a password never gains the person's key),
`setAISwitch` (Tonight's own route turns the person's switch through it),
`recapsKept`, `filterItemsMore` (the library grid's filters by length, cast,
several genres, years and finished titles).

- A feature asks a model only through `deps.AI.Gateway`. Nothing outside
  the core's own package talks to a provider or reads a key, and no reply,
  log line or error carries one.
- Sort a Gateway error with `aiOutcome`: a feature the person can't use at
  all is a 403 of problem type `ai-unavailable`, after which an app reads
  `getAI` again and leaves the entry point out; a call that failed (the
  limit, a refused key, the provider failing or declining) is an
  `AIFailure` in a 200 reply, because pages show those in place.
- Every declared operation is built; sign-in and admin guards are checked
  for all of them by `TestAIOperationsNeedSignIn`. Each area's own tests
  (`ai_keys_test.go`, `ai_matching_test.go`, `ai_viewing_test.go` and the
  files beside them) run on the stand-in Gateway, or for the keys on the
  real one; what the areas do together is in `ai_joined_test.go`, on the
  real Gateway with the stand-in providers behind it.
- What a feature sends is built as the person who asks, from what they can
  see; what comes back is a form the server checks against what it sent, or
  text shown as plain text.
- The areas' migrations are separate files, but sqlc writes every table
  into the one `internal/db/models.go`: when two areas' branches meet,
  regenerate it (`make gen-sqlc`) rather than merge it by hand.
- A key is never in the database, a backup, a reply, a log line or an
  error. It comes in once as a request's `key`, becomes a
  `keystore.Secret` in the handler (`aiKeyInput`), and is read again only
  by `core`, for a call its owner caused. Backups leave `ai-keys` out and
  delete `ai_keys` from their copy of the database (`internal/backup`), so
  a restored server has each key added again. huma quotes a value that
  fails the document's checks back in its 422, a field it doesn't know
  included, so the refusal of a request that carries a key has those
  values taken out (`withoutKeyValues`): add an operation that takes a key
  to `aiKeyOperations`. `TestKeysStayInTheirFiles`
  (`internal/ai/core`), `TestAIKeysAndSettings` (`internal/api`) and
  `TestArchiveHoldsNoAIKey` (`internal/backup`) look for keys in
  everything said, logged, stored and archived; a new place a key could
  show goes into them.
- Of a person's own key an admin learns only that there is one
  (`AIPerson.ownKey`). Its provider, model, last four characters and use
  are in replies to its owner alone, and the log says of a failed call on
  it only that it failed.
- No test calls a real provider or holds a real key: `providertest` stands
  in, and its keys are made up. The providers' SDKs read keys, addresses
  and extra headers from the environment unless told not to: Anthropic's
  client is built with `option.WithoutEnvironmentDefaults()`, and OpenAI's
  has no such option, so its services are built from explicit options
  (`openai.NewChatService`, `NewModelService`) and never with
  `openai.NewClient` (`TestEnvironmentIsNotRead`). Anthropic's SDK sends a
  key as `Authorization: Bearer`, not `X-Api-Key`. An SDK's error holds
  the request it failed on, key and all: `provider` turns each into its
  own `*provider.Error` with the key taken out of the words, and never
  wraps one.
- A provider's request and reply shapes, model names and prices come from
  its current documentation, never from memory; `catalog.go` says where
  each list is from and when it was read.
- A form's schema has to be one every provider fills, and each takes a
  different part of JSON Schema and refuses the rest: OpenAI wants every
  property in `required` and `additionalProperties: false` on every
  object, and Anthropic refuses a limit on a list, a number or a string's
  length (`maxItems`, `minimum`, `maxLength`). `ai.CheckSchema` holds the
  part all of them take, and both the real Gateway and `aitest.Gateway`
  refuse a request outside it before any call, so a feature's own tests
  find it. A part the model may leave out is an empty string, a 0 or an
  empty list, said in its `description`; a limit is said there too, and
  held to by the feature when the answer is read. Every feature's calls
  fill a form, so on a model that fills none every feature is
  unavailable (`needsForm`).
- A failure's `detail` is whole sentences, a capital first and a full
  stop last, though it often starts with the provider's name and "this
  server's own model" is one: make it with `ai.Sentence`, which `aiOutcome`,
  `matching.FailureOf` and the replies that read a kept failure apply
  again (`TestAIFailureDetailsAreSentences`). What a feature sends and
  never sends (`sends`, `notSent`) are phrases a page puts in its own
  sentences, with no full stop. The server's words use the straight
  apostrophe.
- Tonight has one switch with two routes to it: `setTonight` (the row and
  its offer) and the `tonight` switch in `updateMyAI`. Both end in
  `turnTonight`, so the row, its picks and the offer's answer follow the
  switch whichever was used (`TestTonightSwitch`).
- The model gets no tools, and nothing a play waits on calls the Gateway:
  a call can take two minutes (`core.Options.Timeout`).

**Restore keys.** A restore key signs a person in with no password and no
sign-in protection, so it lives no longer than the device sign-ins that held
it: `restore_key_sessions` links a key to the one that enrolled it and to
each it signed in, and deleting any of those links deletes the key (a
trigger in `00065_restore_keys.sql`), so signing out, revoking, a password
reset, expiry and a deleted account all end it; a sign-in only looks up a
key with a live sign-in behind it (`GetLiveRestoreKey`). It is no passkey:
keep it out of passkey lists, counts and ceremonies, and out of backups
(`internal/backup`). The label it signs for is the server's ID
(`settings.ServerID`), recorded at enrolment with the app's origin; a
sign-in must match both. Its two routes that need no sign-in are in
`exemptPath` and skip the bot check; they count failures per address
(`Service.failed`) and per key (`keyLimit`).

**Cross-origin requests.** `sameOrigin` (`internal/api/api.go`) refuses
writes a browser makes for another site, which the session cookie would
sign in. Four kinds pass: from the Cast receiver origins while casting is
on; any request with an `Authorization: Bearer` token, as the Samsung TV
app sends from its `file://` page; starting and claiming a pairing,
which carry no credentials (a start from another site's page counts apart
from the address's own, `fromOtherSitesPage`, so a page can't use up its
visitors' starts); and a password sign-in from a packaged TV app's page
(`packagedPasswordSignIn`), a JSON body with `Origin: file://` or no
`Origin` at all. The LG app's page in LG's simulator sends no `Origin`,
with `Sec-Fetch-Site: cross-site`, and its pairing starts count as the
address's own for the same reason (`packagedPageWrite`). That rests on
two things browsers do. They put `Origin` on every write a page makes to
another origin, `null` if nothing else. Where something takes it away (a
proxy, an extension, a browser's setting), a page still can't send a
`Content-Type` that says JSON to another origin without a preflight,
which `apiCORS` answers only for the packaged apps' and receivers'
origins. A page's fetch with mode `no-cors` says no content type, which
huma reads as JSON, so check the type, never assume it. `null` stays
refused there, whatever its `User-Agent`. The refusal is a 403 with the
problem type `cross-origin-refused` and the words it always had, which the
TV apps read to say a server doesn't take their password.
Browsers send `Sec-Fetch-*` only to https and loopback addresses, so to a
plain http address such a page sends neither header and passes as an app
does: try a TV's requests against an https or loopback address, where the
check applies. The bearer exemption is safe only because such
a request is signed in by its token alone (`auth.TokenFrom`): a bad bearer
is a 401, never the cookie's user. Keep it so, and keep other schemes
(a proxy's Basic sign-in, which browsers repeat on their own) under the
check. A route that needs no sign-in (`exemptPath`) takes any bearer, so
there a bearer exempts nothing. `apiCORS` answers CORS for the receiver
origins and for media while casting is on, and for `file://` either way
(the API and media); never for another site, and never with credentials.

`Origin: null` is the TV app's too, inside a WebView that loads it from the
app's package (Fire TV's Vega), but any site's sandboxed frame sends the
same, from the browser of someone at home. The app's shell tells them apart
by naming itself in `User-Agent` (`tvAppAgent`, `WatchMyMediaTV/` and its
version), which a page can't do for a browser: a script-set `User-Agent`
needs a preflight to allow that header, so never add it to a CORS policy's
headers. `apiCORS` answers `null` with that mark as `file://`, but only
where a request must bring its own sign-in (`packagedApp`) and on the three
routes a TV asks before it has one (`beforeCodeSignIn`: which server this
is, starting a pairing, claiming it), so the mark is not all that keeps a
site's frame from the rest; without the mark `null` is another site. A new
route that needs no sign-in is closed to it unless added there, and one that
hands out anything on a guess (a password, a setup) never is:
`TestCrossOriginCORS` lists them. Such a route is never media to `apiCORS`
either, whatever its path, so casting being on opens none of them to every
site.

**SQL.** Queries go in `internal/db/queries/*.sql` and run through sqlc;
`internal/activity` keeps its own SQL. The server never runs `ANALYZE`, so
SQLite plans joins without statistics, and a plan that looks fine after
`ANALYZE` can be the slow one on a real library.

- When adding or changing a query over `media_files`, `episodes`, `shows` or
  plays, check `EXPLAIN QUERY PLAN` on a seeded database without running
  `ANALYZE`. Pin the order with `CROSS JOIN` or `INDEXED BY` where the
  planner's choice matters, as `internal/db/queries/browse.sql` and
  `internal/db/queries/metadata.sql` do.
- Adding `ANALYZE` or `PRAGMA optimize` would change many plans at once; it is
  a change of its own, not part of another.
- A partial index changes plans it was not written for. An index of plays
  `WHERE stopped_at IS NOT NULL` looked like the cheapest way to read every
  ended play, and History's searches of every play took it and then opened
  each row: 45 ms became 200 ms at 250,000 plays. After adding any index to
  `plays`, run the strict speed test (`make bench`) and read every line of
  it, not only the new ones.
- An `EXISTS` is planned like a join. "Has a present file" written as
  `EXISTS (SELECT 1 FROM episode_files ef JOIN media_files f ...)` started
  from every present file in the library, once for each row outside it: one
  search of the large seeded library took 69 s. Inside it too, put the
  row's own table first with `CROSS JOIN` (`internal/db/queries/search.sql`).
- Trailer files are `media_files` rows too: `extra_kind = 'trailer'`.
  A query that reads
  `media_files` other than through `movie_id` or `episode_files` leaves them
  out with `extra_kind IS NULL`. `media_files_library_status_idx`,
  `media_files_match_idx` and `media_files_trickplay_idx` hold `extra_kind`
  after their equality columns, so put the term where one of them can seek
  on it: the column comes after the probe JSON in a row, and reading it from
  the table reads every probe.
- Keep query files to ASCII, comments included. sqlc swaps `sqlc.arg` and
  `sqlc.slice` for `?N` by byte offset, so a `§` or an em dash earlier in
  the file shifts every later swap, and sqlc reports parse errors in
  unrelated queries ("extraneous input 'SELECTid'").
- sqlc parses the migrations too, with a grammar narrower than SQLite's.
  `UPDATE ... FROM` fails there ("extraneous input '<EOF>'" at 1:1 of the
  migration): use correlated subqueries, as `00051_recording_facts.sql`
  does. In a query, `path LIKE sqlc.narg('x') ESCAPE '\'` fails ("no
  viable alternative at input 'LIKE'"): write
  `LIKE CAST(sqlc.narg(x) AS TEXT)`, without `ESCAPE`.
- sqlc leaves a `sqlc.arg` in a subquery's `ORDER BY` as written, so the
  query fails when it runs (`near "(": syntax error`), and refuses a `WITH`
  before `UPDATE` ("relation does not exist"). Compare against a `MIN(...)`
  subquery in `WHERE` instead, as `RecomputeRatingLeads` does.
- A query's parameters are all `?` or all `sqlc.arg(name)`. Mixed, sqlc
  generates without complaint and the query fails when it runs ("missing
  argument with index 19"); `?` with a numbered `?13` is refused at
  generation ("can not mix $1 format with ? format"). So a long `?` insert
  cannot use one value twice: `UpsertMovie` sets `poster_tmdb` only on its
  conflict side for that reason.
- Put a `sqlc.slice` after every other parameter in its query. sqlc numbers
  the parameters that follow a slice (`?2`, `?3`) as if the slice were one
  value, so once the slice holds several, those numbers point into it and
  the query quietly matches nothing or the wrong rows. The Live TV guide's
  window query returned no programmes for more than one channel until its
  slice moved last (`ListProgrammesWindow` in
  `internal/db/queries/live_tv_guide.sql`). Test such a query with at least
  two values in the slice.
- sqlc reads an FTS5 table's columns from its `CREATE VIRTUAL TABLE`, but
  not the column named after the table, so `WHERE t MATCH ?` fails to
  generate ("column does not exist"). Ask as a table function,
  `FROM t(CAST(sqlc.arg(words) AS TEXT))`, and cast a computed column that
  would otherwise come out as `interface{}`.
- The modernc driver gains almost nothing from parallel queries: ten heavy
  queries at once take ten times one. Measure pages under the number of
  requests a client actually fires together, and prefer per-item queries to
  whole-library aggregates filtered in Go.
- `db.Open` begins transactions IMMEDIATE (`_txlock=immediate`), so one that
  reads and then writes holds the write lock from `BEGIN` and waits out
  `busy_timeout` instead of failing with "database is locked (517)"; pass
  `sql.TxOptions{ReadOnly: true}` for a transaction that only reads, and query
  through the transaction, not the pool, inside one. The pool keeps
  `db.IdleConns` (8) connections warm and does not cap open ones: code that
  holds rows or a transaction while running another query would deadlock a
  capped pool under a burst of requests.
- A write that still finds the database locked after `busy_timeout` (5 s,
  `db.BusyTimeout`) fails with "database is locked" (`db.IsBusy`). That is
  about another writer, not about what was being written: don't store it
  as the outcome of the work. A request someone is waiting for returns the
  error. Work nobody waits for tries again with `db.RetryBusy`, as the
  matcher's writes do; what it runs has to be safe to run twice, so a
  transaction that counts or collects as it goes resets that at its start.
  Its wait counts from the first refusal, so a refused write is always
  tried once more, however long the first try took.
  To test it, open a second connection with `db.OpenBusy` and a wait of
  milliseconds, hold the lock on the first with `BeginTx`, and let go from
  a hook rather than after a sleep (`internal/metadata/busy_test.go`).
  Don't assert how many tries fit in a wait, or that a try is shorter than
  one: a 10 ms busy timeout took 61 ms on CI's Windows runner, longer than
  the 40 ms a test was retrying for (`TestRetryBusy` now has that case on
  every machine, with a connection that waits three times the retry).
- `TestHomeSpeed` (`internal/api/home_speed_test.go`) seeds a library the size
  of the largest real one (about 2,850 movies, 1,100 shows, 18,700 files),
  with ten 250-entry lists, three library lists and five 500-title
  watchlists on Home, and review scores from four sources for nine titles
  in ten, checks the watchlists' and the scores' query plans, times turning
  scores on and changing their order, and times each
  page alone and the web Home's requests as one burst, arranged and not;
  `TestRelatedSpeed` (`internal/api/related_speed_test.go`) gives it TMDB-like tags and times a movie's and a show's related rows, alone and ten at once, and checks their plans; `TestPersonSpeed` (`internal/api/people_speed_test.go`) gives every title a billed cast of 12 and times a person's page for the busiest person and a typical one, alone and ten at once, and checks its plans; `TestNewEpisodesSpeed` (`internal/api/follows_speed_test.go`) adds 500
  follows and a week of arrivals to it and times the new-episodes feed, the
  follows list and Home's followed row, alone and ten at once, and fails
  when their plans read a whole table; `TestSearchSpeed`
  (`internal/api/search_speed_test.go`) gives it titles of made-up words,
  and descriptions as long as TMDB's, and times a search of one letter, two
  letters, a common word, a full title and words that match nothing, alone
  and ten at once, checks the title queries' plans, and times
  `GET /api/server` while ten searches run;
  `TestMoveSpeed` (`internal/library/move_speed_test.go`) combines two movie libraries and two TV libraries with every title in both, and times asking what the move would do and the move, both of which hold the write lock; `internal/activity`'s speed test seeds plays; `internal/livetv/dvr` measures list and guide-mark bursts over 10,000 recordings without statistics. `make bench` fails over budget;
  plain `go test` runs smaller versions with looser budgets. Name such a
  test `Test...Speed`: CI's `server` and `windows-server` jobs skip `Speed$` in the
  main test step and run those tests in a step of their own, one package at
  a time. Beside the other packages on a three-core runner,
  `TestHistorySpeed` went over its budget (PR #16, 2026-11-12) though alone
  it has six times the room. A budget named otherwise runs in the main step:
  `TestHomeSpeedDuringPlexImport` did, and went over on a busy Windows
  runner (2026-12-11); it is `TestPlexImportHomeSpeed` now.

**A library's folders.** A library reads one or more folders
(`library_folders`); `libraries.path` is its first, kept in step by
triggers and by `nameFirstFolder`, and is what released apps read. Never
measure a file against `lib.Path` of a library as it comes from the
database: its file may be in another folder, and its path relative to the
first begins with `..`. Take `library.Roots` and `library.RootOf`, or the
library as read from the file's folder (`library.At`; `libraryAt` in the
API, `Matcher.rooted` in the matcher, `Service.libraryAt` for recordings),
which is what the matcher, the title and file pages, playback's check that
a file is inside its library, and the Radarr and Sonarr lookups do. A
show's or movie's folder is the top-level folder under the folder the file
is in, so `match_overrides` and `season_maps` are by that name and shared
by a show on two drives. A scan reads each folder as its own root
(`scanFolder`), and one that can't be reached fails alone. Folders move
between libraries only through `library.Move`
(`internal/library/move.go`), which folds a title two libraries both have
into one; a table that holds a library's, movie's, show's, season's or
episode's id has to be carried there, and
`TestMoveKnowsEveryColumnThatNamesATitle` fails until a new one is listed.
An id kept inside JSON (a recording's library, a library list's) is not
seen by that test: carry it in the same file.

**Matching and a busy database.** The matcher's writes of a result
(`record`, `storeMovie`, `storeShow`, `storeSeason`, `linkFileNamed`) go
through `Matcher.write` (`internal/metadata/matcher.go`), which tries again
for a minute (`Options.BusyWait`) while another writer holds the database.
When it stays locked for longer, `leftBusy` leaves the file as it was, so
one waiting for its first match is matched by the next run (after a scan
that finds a change, at startup, and once a day), with `BusyNote` as its
match error if the database takes that; the run counts it as failed.
Before, such a file was recorded as `failed` with "database is locked" as
what TMDB said, which only the daily retry picks up, or left pending with
nothing to say why. Keep a new write of the matcher's on `Matcher.write`,
and its function safe to run again.

**Episode links and arrivals.** Link files to episodes only through
`Matcher.record` (`internal/metadata/matcher.go`): in the same transaction it
records each episode's arrival in `episode_arrivals`, which people
following the show are told about.
An arrival belongs
to the TMDB episode (show TMDB id, season, number), not the episode row, so
it is made once across libraries, the first time any file is linked to
it, and outlives a library removed. It is announced only when that file's
`added_at` is within the New badge's 7 days (`metadata.NewWindow`, which
`newWindow` in `internal/api` is), and is quiet otherwise. So better
copies, renames, a 4K library's copy and a library added again are silent,
old files matched late or moved onto another episode are quiet, and a new
file fixed onto the right episode is announced. Inserting `episode_files`
anywhere else skips that. An episode named after a file (`file_named`) has
no arrival: it is no TMDB episode, and would take the number's arrival from
the one TMDB lists there later.

**The record of match changes.** Every change to what a file is matched
to reaches `Matcher.record`, which reads the file's match before it writes
and hands both to the change log (`metadata.ChangeLog`, kept by
`internal/matching`, given with `Matcher.SetChanges`) in the same
transaction. A first match isn't recorded, so a library's first scan
doesn't fill the record; a change of identity (the movie, or the set of
TMDB episodes) is, and a change of status or lock alone isn't. A path that
changes several files as one decision starts a batch (`m.batch(ctx)`), as
`Apply`, `ApplyGroup`, `ApplySeasons` and the rematches do, so they come
together as one change with one undo. Who made it is `matching.With`'s
when set, else scan or rule from the matcher's own run, else the signed-in
person by hand. Undo puts files back through `Matcher.Put`. A person's
watched mark made from a file (`watch_state.media_file_id`) follows the
file to its new item through `watchstate.FollowFile`, in the same
transaction and with the person's guard; where they already have their
own choice on the new item, it stays. Like `Move`, it queues nothing for
Plex and leaves watchlists alone.

**The kept log and a play's log.** `serve` wraps the server's logger in
`logline.Wrap`, once. Besides going to the log, a record at Info or above
is kept for admins (`serverlog`), and one with a `session` (a playback
session's ID) or `play` (a play's public ID) also for the play
(`playlog`), at most 300 lines a play, deleted with the play. Both keep
the same cleaned line: addresses and computers' names become at home or
away, paths file names, and query strings, tokens and attributes named like
a secret, an address or a person are left out. `serverlog` also takes the
names the server knows out of the values, never out of the message, the keys
or the server's own words: people's and the server's own for good, and a
worker's by marking it, so the log's key can be told a stand-in
(`logline.Names`). Debug records, and the lines of ordinary requests, are kept
only while detailed logging covers their part. Register a route that the web
app asks on a timer from any page with `oftenAsked`
(`internal/api/request_log.go`), so a page left open doesn't fill the log, and
list it in `docs/server-log.md`. When you log:

- Name the part. A package gets its logger from `serve` or from the route
  registration already named (`logline.In(log, logline.Scope{Part: ...})`).
  Don't take `slog.Default()`: a line with no part is only in Everything.
- Name what the line is about, with the attributes the kept log knows:
  `play`, `session`, `channel`, `recording`, `worker`, and `user_id` for a
  person. A line about a play without one of the first two can't be found
  from the play.
- Write the message as fixed words and put what varies in attributes: no
  name is looked for in the message. The
  rules that find what went wrong (`rules` in `internal/serverlog/found.go`)
  read a line's code and never its words: one that says something failed
  carries `logline.CodeKey` with one of `internal/logline/codes.go`.
- The cleaning covers every kept line, so never clean at the call. A value
  that needs its own words in the kept line goes in as
  `logline.As`, as the request's path does. When you log a value that can
  hold an address, a computer, a path, a name or a secret in a form no line
  has yet, put a real one in `TestCleanWhatIsLogged`
  (`internal/logline/logged_test.go`).
- Log with the request's context where there is one (`WarnContext`), so a
  line somebody who never signed in caused is counted as theirs. Where there
  is none, as on the workers' routes, use a logger with `Outside` set
  (`logline.Scope`): what a stranger can have logged again and again must
  not push the rest out. Such a line keeps numbers, addresses worded as
  every line's, and an error by its kind: an assistant reads the log, and
  nobody may write to it there. A value in the server's own words goes in as
  `logline.Own` to be kept, and what somebody unknown calls themselves as
  `logline.Stranger` where the line itself is an admin's doing. A new way to
  put words on a line without signing in goes in
  `TestStrangersSayNothing` (`internal/api/server_log_test.go`).
- An answer of 502 or 503 says what it is: `otherService`, `noRoom` or
  `serverFailed` (`internal/api/noted_errors.go`). A 503 with none of them
  is one the server gives on purpose, and no failure.
- What another program says at length, as a player does of its error, goes
  in as `logline.Brief`: 200 characters are kept, cut after the cleaning and
  written in quotes. Put it last in the line, so nothing in it can pass for a
  value of the server's.
- Build nothing for a Debug line that isn't wanted: guard arguments that
  cost something with `log.Enabled`. It answers yes for Debug only while
  detailed logging covers the logger's part, or when `log.level` is debug.

The handler never waits and never reads the database: the playback manager
logs while holding its own lock, so a session is told apart from its play
in the sinks' goroutines. `playlog` writes its lines 25 a transaction
(`linesPerTx`) and leaves the write lock free after each for as long as it
held it, and 16 ms at least (`minPause`): a play's own writes wait
`db.BusyTimeout` for it and then fail. The least is there for Windows, whose
clock, as Go reads it, moves in steps of up to 15.6 ms: work shorter than a
step can measure as 0, so neither code nor a test may count on a measured
time being more than nothing.
Written 200 at a time, they made a play's writes wait up to 3.6 s under the
race detector on a busy Mac, and 94 ms as they are (2026-12-29): the likely
cause of a play's start that failed with "database is locked" in CI's race
job, which was never made to happen on the Mac. What the kept log writes
besides lines goes with them (`Options.With`), and its limits are held by
counts in memory: an idle server must not wake its disk for its log
(`TestIdleLogLeavesTheDiskAlone`).
A setting that ends by itself, as detailed
logging and a worker's hold do, is a `settings.Lasting`.

**What an app's player tells.** While detailed logging covers a report's part,
the answer has `events` in `wants`, and the app's next reports bring them
(`PlayerEvent` in `internal/api/player_events.go`, the one definition of the
six, which every client's type is generated from). `takeEvents` is the only
reader: each event becomes a line of the kept log through
`serverlog.FromApp`, in the server's words with the player's as values, and
goes nowhere else. Such a line has no code, so of the rules only
`player-error` reads it, and a play's waits, jumps and trouble stay what
`follow` makes of the reports (`TestEventsAreNotCountedTwice`): never count
one from an event. An error is a warning, and only one that stopped the
player (`recovered` is false) is an error the rule finds. The events are
another program's word, so they get no more room than that is worth: 240 a
minute for a person, however many times they are signed in, a limit of their
own among the kept lines (`AppsLines`), and 20 of what was found. A line
names the play an app says only when it is that person's own and running, and
since it is dated when the thing happened, up to ten minutes back, nothing
may take its time for when it came (`see`, `FirstLogLineSince`). A route that
takes reports registers with `registerReport`, which documents `events` and takes anything as them: an
event the server can't read must not lose the report. A server below level
51 refuses a report that has them, so an app sends none unasked. From 51 on
a kind the server doesn't know is dropped, that one alone, and a field it
doesn't know is ignored, so an app may send either.

**Trouble, conversions and their reasons.** Each has one definition, which
the history's rows, its filters, its export and the statistics all read:
`troubled` (`internal/activity/play_events.go`) for a viewing that had
trouble, `converted` and `conversionKinds` (`converted.go`) for a play the
server converted and why. A reason's kind comes from its words
(`playback.ReasonKindsOf`), so SQL asks Go for it through the function
`play_has_reason`, which `converted.go` registers with the driver for every
connection. Only the server's own connections have it: keep it out of
indexes, views and triggers, or `sqlite3` can't open the database's tables.
A play's jumps, waits and changes of stream come from `follow` and
`changed`, once: they go to `play_events` with the play's next write (the
last when the server stops; a crash loses up to 30 seconds of them) and, on
the event bus, to its log. The wait for a change is excused only when the
viewer made it, which `Choice.chosenOver` (`activity.go`) says. Players make
changes by themselves too: subtitles they draw, a quality kept for each
network, audio switched inside the file. So a new thing a person can pick
goes into `Choice` with what tells their pick from the player's, and when in
doubt it is no pick. How often a play waited is written once, with its end
(`updateLast`): `NULL` says nobody knows, never that it played well.

**What a wait is down to, and when a play has started.** A wait's cause has
one definition too, `conditions.cause` (`internal/activity/cause.go`): this
server when the stream was still being made and the player had asked for all
of it, the connection when the player's own fresh estimate of its link is
under what the stream needs, and otherwise not known, which is an answer and
not a gap to fill with a guess. What the server sent is no measure of the
link (a slow disk, or a player that asked for nothing, sends as little), and
nor is an estimate made under the server's own upload limit. `mostly` (and `mostlySQL`, for a viewing's sittings together) says
which a sitting's or a viewing's waiting mostly was. The cause is kept with
each wait and each play, and the history can be kept to one; it is not in
the words of a play's log. A wait that begins within `settling` of the first
picture, near where the picture came, is the start's (`along.settles`) while
the start has stuttered for under `settledMost` in all: it adds to how long
the play took to start, counts as no wait and is no warning in the log. From
`settledMost` on it is a wait like any other. A play taken up from a report
after the server lost it (`Start.Midway`) has no such start. Which machine made a stream (`plays.machine`) is told to
admins only.

**Devices.** The list of devices and a device's page (`devices.go`) are an
admin's, and show only devices with a viewing still in the history, a
person's browsers of one name and kind on one line. A device's row goes when
no play points at it and it has not been seen for 90 days (`tidyDevices`,
run with the history's trim); nothing else deletes one.

**Addresses.** Who played from an address (`Address`, an admin's) and
History narrowed to one (`Filter.IP`) go by the same rule: a viewing is at
every address a sitting of it came from, so one begun somewhere else and
finished at home is found at both. They read `plays_ip_idx`, which holds
every play. `q` finds addresses by how they start, among each viewing's
newest sitting only.

**Where an address is.** `GET /api/activity/addresses/{address}/place` and
the `near` beside an admin's networks are the API's (`places.go`), from
`geoip`'s databases on this disk. No address goes into a request. A place is
a town, or the part of a large city the database names, and nothing finer:
the reader steps over the coordinates and postal codes, `Place` has no field
for them, and a town's name loses the district or road DB-IP puts after one
in five ("Stuttgart (Untertürkheim)", `townOnly`). A part of a city that
DB-IP names as the town itself ("Mong Kok") can't be told from one, so never
say that a place is a town at the finest. It is looked up as it is read;
don't store one with a play or log one. `near` is filled in on a copy where
the tracker keeps the list (`nearer.devices`), costs nothing while the
lookup is off, and has a second for a whole reply. A new reply that shows an
admin an address and its network gets its `near` from the same `nearer`, and
a page that shows one owes the database its credit, which `GET
/api/activity/places` says whose it is.

**A play with no address.** What comes through a proxy the server can't name
the client of (`netguard`: an untrusted one, or a trusted one whose
`X-Forwarded-For` names nobody) is kept with no address and as `remote`, so
there is nothing in Activity to open or look up; a download's transfer goes
by the same rule (`transferInfo`). `Guard.Hiding` remembers those proxies
since the start, and the lookup's settings carry them as `hiddenBy`
(`places.go`) for the web to say so. It is told to admins only, in the
settings: keep a proxy's address out of replies members read.

- Only a peer on this machine, a private network or the tailnet is listed
  (`Info.Relay`), and no more than eight, the first to come. One at a public
  address is in the log alone. What is listed need not be the admin's proxy:
  where something in front gives every client one private address (Docker
  Desktop's published ports), a stranger who sends a forwarding header is
  listed under it.
- `why` tells apart an untrusted proxy that has sent no client in
  `X-Forwarded-For` (`no-forwarded-for`). Listed as trusted as it is,
  `clientIP` would count everyone it forwards as the proxy's own machine, at
  home and trusted, and nothing would warn of it. The same holds for a
  trusted proxy that knows one address for everyone. So whatever tells an
  admin to add a proxy to `trusted_proxies` says first what to check: that
  it knows a different address for each viewer, and sends it in that header.

**The library's titles.** `Titles` (`titles.go`) lists every movie and show
that has a present file, with what was watched of each, and `Title`
(`title.go`) is one title's page. Both are an admin's, and only read. A
show is one title: its episodes' viewings, and their files, each once
though it holds two episodes. A film in two libraries is two titles, one in
two folders of a library is one. An unmatched file is none.

- Whether a title was watched is `known`'s to say, and nothing else's. The
  history is trimmed, can be deleted from, and misses what was watched from
  a download, so people's watch states and Plex's own history count too. A
  file played before it was matched has its plays under the file, so a play
  of one of a title's files counts as well, whatever the file was then; it
  gives the title no date and no person. Never watched means none of them
  says anything. Not watched in a year means every one of them that does is
  older than that, a mark's time included, which may be of something watched
  on Plex. That can leave a title out; it must never list one somebody
  watched, as people clear out what it lists. A new place that keeps what
  someone watched belongs in `known`.
- `lastAt` is the newest viewing's start and, without a viewing, when a play
  last left someone's place. A mark alone gives none: it doesn't say when.
- Started and left goes by the period for what was begun, and by all there
  is for whether anybody finished it: someone who did, and began it again,
  has a place that says they have not.
- The history keeps what is deleted, by name and by id, and SQLite gives the
  id of the newest title, once deleted, to the next one added. Triggers on
  `movies`, `shows` and `episodes` (00075) have the history let go of an id
  then: `movie_id` and `show_id` become NULL and `item_id` the row's own id
  below zero, so its viewings stay in History by name, open nothing, and are
  no title's; a show's are in no list of top shows. Until then a deleted
  title keeps its page. Nothing may insert a title with an id of its own
  choosing to bring one back: the triggers would take its history away.
- `knownFrom` is the first day all of whose viewings are in the history:
  when the server began, or as far back as plays are kept.
- Someone whose history isn't recorded makes a title watched, and is neither
  named nor dated. People whose accounts are gone are told apart by the name
  their plays kept; deleting an account now takes its plays and marks along.
- What comes from plays is kept until the history changes, like the other
  statistics (`cached`): one pass over `plays_stats_idx` for a period, which
  is why that index holds `completed`, and one look for each item of the
  history (a movie or an episode) for its newest viewing, and for each media
  file for its newest play. The pass reads the looks itself (`titlePlays`),
  so that what is kept of the two is always of one history. What comes from
  the library, the watch states and Plex is read for every request, since
  nothing tells the statistics when it changes. Moving folders between
  libraries changes which title a play is of, so it calls `TitlesMoved`.
  Lines are sorted in memory; there are as many as titles.
- `titleViewings` goes from titles to their own viewings, for a page and for
  the reasons of the lines that were converted every time. Reasons are
  counted by `reasonCount` and named by `sources`, as the cards' are.

**What is watched live** (`internal/livetv/watched.go`,
`internal/activity/live_tv.go`) is kept as one total for each channel and
day, `live_tv_daily`: no name, no sign-in, no program and no hour is kept
with it, and History lists none of it.
- Every way a channel is watched (a session of its own, an Automatic one, a
  viewer of a shared output) tells the time heard from its player through
  `heardLocked`. What feeds them (an Automatic session's outputs, a shared
  output's producer) is nobody watching: `counts` says which is.
- A viewing is one sign-in on one channel. It is counted once it is as long
  as the shortest play History keeps, its time held until then, and a new
  session of the two within two minutes goes on with it. Two sessions of it
  at once, as in a change of quality, share one clock and are watched once.
  A report adds 20 s at most, twice what players report at. Who it was is in
  memory, for as long as that takes.
- `Owner.Unrecorded` leaves out someone whose history isn't recorded, from
  the viewings and from the times no tuner was free, and their id from the
  log's line for that.
- A session that never played because every tuner was in use is counted as
  it ends (`overLocked`), one that never began by the route that starts it.
- The tracker holds the counts and saves them once a minute, never on a
  heartbeat, and as the server stops in `Close`, which comes after `Run` and
  after Live TV has ended its sessions (`runTracker`, `cmd/server`).

**Searching names and titles.** Fold both sides with `db.Fold`, in SQL the
function `fold` (`internal/db/fold.go`): SQLite's `lower()` and `LIKE` know
no capitals but the English alphabet's. The same goes for it as for
`play_has_reason`. It folds as the trigram index's tokenizer does, so History
finds the same by the index as without, and so does the history imported from
Plex, which has none. The tokenizer keeps ß, ı and İ apart from ss and i:
titles with one are in an index of their own (`FoldedApart`), read beside it.

**Days in history and statistics.** `local_day`, set when the play starts,
is the day a play belongs to. A number of days (`days`) is today and the
ones before it on the server's calendar, everywhere: `firstDay` is the
first of them and `since` the moment it started (`stats.go`). Both
histories take their dates and `days` through `DayRange`. Don't count back
in hours, or a period's total stops being the sum of its days; only a
person's "Last 24 hours" does. A play still running is in no total
(`finished`): the daily ones take it in when it ends. Statistics can
outlive trimmed plays, so past the retention the series has days that the
cards, which read plays, no longer count.

**Episodes named after files.** A numbered file whose show is known but
whose season or episode TMDB does not list is linked to an episode of that
show at its numbers, titled with the file's name (`episodes.file_named`,
and `seasons.file_named` for a season TMDB lacks;
`internal/metadata/filenamed.go`). The file stays unmatched, in the
Unmatched view and the daily retry. `linkEpisodes` never treats such a
row as TMDB's; `UpsertEpisode` and `UpsertSeason` turn it into TMDB's in
place when TMDB lists it, so links and watch state stay. `Matcher.record`
keeps a file's file-named links when it records the file unmatched with
no episodes (TMDB failing or still lacking it), and when it gives the file
others, moves their watch state there and removes them. Counts of what TMDB
lists (requests' season availability) leave them out; the show and season
pages count them.

**Search.** `GET /api/search` (`internal/api/search.go`) reads a trigram
index of the titles, `movies_search`, `shows_search` and `episodes_search`
(FTS5, migration `00045_search_index.sql`), which triggers on the three
tables keep: nothing that writes a title has to know about it, and writing
rows with `sqlite3` keeps it right too. It holds titles only. Whether a
title has a present file is asked at search time, so a file that goes
missing or a rematch needs no index write. Don't put file state in it.

- The index gives candidates; `internal/api/search_match.go` decides what
  matches and in what order (`searchQuery.rank`), on text folded in Go.
  Anything the old search matched (what was typed, anywhere in a title, by
  `LIKE`) is always kept: each title query returns that as `legacy`, and
  `TestSearchKeepsWhatItFound` runs the old queries beside the new search.
  Keep that test passing when the matching changes.
- The index looks up three characters or more, and finds nothing at all for
  fewer. A word goes to it only with three letters or digits
  (`searchLetters`; an accent typed apart from its letter does not count,
  since the index drops it). Shorter words ask for the titles where they
  start a word (`searchQuery.startsMatch`): the index's `words` column has
  two unit separators at the start of a title and after every space, so
  one letter there is three characters; two letters are also asked for
  after each mark a word can follow (`searchBreaks`), which is three
  characters with the mark and needs nothing kept. Only when those don't
  fill the list is every title read (`searchQuery.hits`). So with one
  letter typed and a full list, a title whose word follows a hyphen or a
  bracket is not in it until the second letter.
- The triggers are compiled into every statement that writes a title, each
  time it is prepared, whether or not they fire, and the queries here are
  prepared on every call. Keep them to one statement and a few function
  calls. A first version worked the words out in a helper table's trigger
  with some fifty `replace()` calls: a title write, changed or not, went
  from 42 to 245 microseconds, and under the race detector from 1.1 to
  8.8 ms, where the matcher's two writers then waited for each other up to
  1.65 s on a Mac and past the 5 s busy timeout on CI
  (`TestMatchByOtherNames` left a file pending). As they are, a new title
  costs 101 microseconds and one written again unchanged 64 (2.9 and
  2.1 ms under the detector); measure a change to them the same way,
  with and without `-race`.
- The marks the index leaves out of a title's second form (`searchJoiners`)
  and its two separators are written out in the migration nine times (the
  first fill, the insert trigger and the update trigger of each table),
  since SQLite has no function for them and a shared helper costs every
  write. A change to them is a new migration that replaces the triggers
  and rebuilds the three indexes, with the Go constants changed to match;
  `TestSearchIndexWords` and `TestMigrationSearchIndex` compare every copy.
- The triggers belong to `movies`, `shows` and `episodes`. A migration that
  rebuilds one of those tables (a new table, the rows copied, the old one
  dropped) drops its triggers with it and has to make them again;
  `TestSearchIndexFollowsTheLibrary` fails on the latest schema if one is
  gone.
- An app gives up on a search at the next keystroke. The handler's queries
  run on the request's context, which ends when the connection closes
  (`TestSearchStopsWhenDropped`): keep new work in it on that context.
- `GET /api/server`, which an app asks before it switches servers, reads
  the database three times and is not kept in memory, because it does not
  wait for the requests beside it: with ten Home requests running on the
  large seeded library it took a median 0.27 ms against 0.08 ms alone, and
  `GET /api/health`, which reads nothing, 0.13 ms (2026-11-20).
  `TestSearchSpeed` holds it to a budget beside ten searches.

**Watch state.** Change `watch_state` only through `internal/watchstate`, never
with its queries directly: each change must also take a revision and leave a
local guard in the same transaction, or an import can later overwrite the
user's choice. Deleting a movie or episode deletes its state and guards by
trigger. `episodes` holds every episode TMDB lists, aired or not (and the
ones named after files, which have a file instead of an air date), so a bulk
mark must not mark what can't have been watched: Mark season and Mark show
watched mark (and guard) only episodes that have aired by today (UTC) or
have a file present, so a new episode isn't already watched when it comes.
A change that can finish a movie or an episode calls `leaveWatchlists`
(`internal/watchstate/watchlists.go`) once, after its transaction commits,
with the items it changed: it takes what is now finished off the person's
watchlists that remove watched titles, by the watch's own time. A new kind
of finishing change needs that call too; `Move` makes none. The same local
changes queue a mark for the person's Plex server, in their own transaction
(`internal/watchstate/plexsend.go`): a new kind of local change that turns an
item watched queues one, an unwatch drops what waits, and imports, their undo
and `Move` never queue. `plexsync`'s send worker checks each row again before
it goes, and holds no transaction while it talks to Plex.

**Migrations.** New numbered files in `internal/db/migrations/` (`000NN_name.sql`)
with `-- +goose Up` and `-- +goose Down` and a comment saying why. Never edit
one that has shipped. The schema has to be readable by the `sqlite3` tool
people have, not only by the server's own SQLite: the fixture scripts
(`deploy/fixture/golden-replies.sh`) and checks on a scratch database write
rows with it. A trigger it cannot read fails every statement on the
database. A draft of the search index had fifty `replace()` calls inside
one another in a trigger, which the server read and sqlite3 3.45 refused
("parser stack overflow"); keep an expression to a dozen.
`TestSQLiteToolWritesTitles` (`internal/db`) writes titles with the
`sqlite3` on the `PATH`, when it is 3.45 or later. A trigger also costs
every write to its table, fired or not (see Search): time a write to the
table before and after adding one. Test data-moving migrations in `migrations_test.go` by
migrating up to the version before, inserting rows, then migrating on.
Use raw SQL until the database is at the latest version: the generated
queries list every column of today's schema, so one run at an older version
fails once a later migration adds a column to its table (`TestMigrationCustomPosters`
broke that way when `00043` added columns to `movies`).
Migrations land on `main` in increasing number order: the goose provider
refuses to start a server whose database has a migration newer than one it
has not applied, so renumber a branch's migration above `main`'s latest
before merging. A number reserved for a branch stops holding once a higher
one merges (`00027` was reserved for offline downloads, which then took
`00029`); goose takes the gap.

**Platforms.** The server ships for macOS, Linux and Windows. Put OS-specific
code in `_windows.go` / `_other.go` (or `_darwin.go`) files, and vet for all
three as above. On macOS the library watcher is its own kqueue on folders
only: watching every file filled the system-wide open-file table and starved
ffmpeg. Keep file handles bounded. Go timers count monotonic time, which stops
while the computer sleeps: code that must act at a wall-clock time (the
recorder in `internal/livetv/dvr`) waits at most a minute and rereads the
clock. Libraries are often on NFS, SMB or FUSE mounts, which refuse the
no-replace rename (`renameat2` `RENAME_NOREPLACE`, macOS `RENAME_EXCL`) and
sometimes hard links; `internal/livetv/dvr/publish_unix.go` falls back in
that order.

**Converted audio**: `audioTarget`
(`internal/playback/audio_target.go`) picks FLAC, E-AC-3, AC-3 or AAC.
ffmpeg's E-AC-3 and AC-3 encoders stop at 5.1 (from 7.1 it downmixes to 5.1
without asking) and AC-3 at 640 kbps (asked for 768k, it writes 640k). PCM in
fMP4 is written as `ipcm`, which the players don't read, and ExoPlayer reads
no `in24` or `fl32` PCM in MOV (what ffmpeg writes for 24-bit), so PCM is
copied only in direct play of Matroska. TrueHD is copied only in direct play:
ffmpeg refuses it in fMP4 without `-strict -2`, and ExoPlayer doesn't group its
frames there as it does from Matroska, so its clock would run away. FLAC keeps a 24-bit source's depth
with no `-sample_fmt`, downmixed or not. ffmpeg's experimental TrueHD encoder
writes 5.1 at most, so 7.1 test sources are PCM or FLAC. `-ac 3` on a 3.0 AC-3
source gives AAC 2.1; 4, 5 and 6 channels map cleanly. Declared bandwidth for
a single rendition counts the audio (`PeakBandwidthWithAudio`); adaptive
families keep the stereo AAC allowance.

**ffmpeg.** Run ffmpeg and ffprobe through `internal/ffexec`, never with
the standard library directly: it starts them in a process group that dies
with the server (Pdeathsig on Linux, a job object on Windows, pid files in
`<data_dir>/processes` that the next start reads on macOS), kills the group
when the context ends, keeps only the end of stderr, and holds ffmpeg's
usual options (`ffexec.FFmpegArgs`). Background work (sessions, keyframe
scans, subtitle extraction) runs under a context that shutdown ends, and
shutdown waits for it. A background job that reads a whole video
(seek thumbnails, ad-break scans, embedded subtitle extraction, downloads)
sets `LowPriority`: at full speed on a spinning disk it starved the stream of
the same file, which buffered until Automatic quality gave up (2026-11-09).
On macOS `LowPriority` is `taskpolicy -b`, the background policy: the process
keeps to the efficiency cores and gets almost no CPU while every core is busy
at normal priority (a transcode that takes 0.2 s took 74 s on a 10-core M5
with 14 busy loops; `nice` alone made no difference). That is for jobs nobody
waits for. A download, which someone does wait for, also sets `Awaited`: on
macOS `taskpolicy -c utility -d throttle`, the utility clamp with disk reads
in the throttled tier (the same 0.2 s transcode took 3.9 s). Beside a libx264
play running flat out the play was 3.7% slower than alone, against 2.4% beside
a background process, and no slower to start; set `Awaited` only where
someone waits. A background job's ffmpeg that runs out of time may have
been starved of the CPU rather than slow, which says nothing about the file:
ask `ffexec.Starved` before recording a failure, and when it was, record
nothing, stop the run and wait (intro detection's `segments.ErrBusy`, seek
thumbnails' `errBusy`). Seek thumbnails recorded it as the file's failure
until 2026-12-23, and never tried the file again. A process waiting for a
slow share uses as little CPU, so also limit the tries of one file and put
off that file rather than the job (`trickplay`'s `starvedTries`, `putOff`).
A test that waits for a low-priority process slows or fails
with the machine's load, and the suite's own parallel
transcodes are that load. `TestDownloadSession` (`internal/playback`) is the
one test that runs a download's ffmpeg at low priority, before its package's
parallel tests; tests of what a download serves call
`Manager.DownloadsAtNormalPriority` first, as `TestOfflineHLSDownloads` does.
Tests that wait for a subtitle extraction start it at normal priority
(`Subtitles.start` with `low` false, or `Subtitles.ReadsAtNormalPriority`
where something else starts it) unless priority is what they test, as
`TestVideoReadsRunAtLowPriority`'s is: under the background policy,
`TestSubtitlesCloseStopsExtractions`'s stand-in ffmpeg hadn't started after
30 s on GitHub's macOS runner, with the other packages' tests beside it
(2026-12-19). The ad-break detector's tests run its passes at normal
priority too (`detectAdBreaks` with `low` false, `AdDetector.normal`), and
`TestAdPassesRunAtLowPriority` checks the real ones with a stand-in: 45
seconds of broadcast that took 3.8 s at low priority took 40 s beside
twelve busy loops on a ten-core Mac, and past the tests' two minutes in a
full run (2026-12-29).
Seek thumbnails are the same: `TestRealSheets` and
`TestRealDolbyVision5Sheets` (`internal/trickplay`) set `Generator.normal`,
since sheets that took 1 to 5 s at low priority took over 70 s beside forty
busy loops, and `TestSheetsRunAtLowPriority` checks the real ones. Asking
for a track someone waits for doesn't help when a cut started the read
first: `EmbeddedWindow` starts it with nobody waiting, so not `Awaited`, and
a request that joins it waits on a background process.
`TestMP4TracksPlaceNoLine` was stopped so, having read nothing for a minute
on GitHub's macOS runner (2026-12-31).
Test the timing of such a process on a fake clock (`TestStallWatch`), not by
waiting on one.

**Where a VOD run's ffmpeg runs.** Every run of a VOD session goes to the
session's `Machine` (`internal/playback/machine.go`): this server, unless a
`Placer` (`Manager.SetPlacer`) put a play that converts its video on another
machine, whose capabilities the play is then decided with
(`Placement.Capabilities`). With no placer that is one nil check, and runs
start as they always did. ffmpeg's arguments come from `ffmpegArgs`, a
function of the capabilities, the encoder, the spec and every path ffmpeg
opens (`Files`); `Manager.args` is it with this server's. A new file ffmpeg
opens goes in `Files`, so that another machine can put its own path there.
`TestArgsUnchanged` holds every kind of session's arguments to
`internal/playback/testdata/ffmpeg_args.txt`: a change meant to alter them
rewrites that with `WMM_UPDATE_GOLDEN=1`, and the diff is read. Another
machine leaves a run's files in the session's folder as ffmpeg here does:
the init segment before the playlist first appears, each piece before the
playlist that lists it, the playlist written whole, and nothing more once
`Wait` has returned (`remoteMachine` in `machine_test.go` does). A run on
another machine than the one that made the session's init segment must
make the same bytes, or the session ends. A machine that stops taking a
play's runs (`Leaving`: a worker gone, cut off, stopping or paused) has the
play's next run placed elsewhere by the same `Placer` (`vodState.moveLocked`,
called as a run starts): a machine of the kind that made the init segment
first, whose pieces follow on; a run that failed because its machine went
away part way (`ErrMachineGone`) starts again from the first piece missing.
With nowhere to go, a play that must leave ends (the app starts it again
under its play ID) and one that needn't stays. A run started part way
carries on from the pieces before it (same init, no gap), but its pieces
are not the bytes one run going through makes, on this server as on a
worker: it numbers its fragments from 1 and encodes the sound from where it
started; tests of a moved play check continuity, not bytes. A placed session counts against
its machine's places, not this server's conversion limit or process slots
(`Session.elsewhere`). A run goes to another machine as data, never as an
argument list: `MarshalJob` sends what `ffmpegArgs` reads of the spec, with
no path, and the machine builds the arguments with its own capabilities
(`MarshalCapabilities`) and files. A new `Spec` field that `ffmpegArgs`
reads goes in that form too; `TestJobWire` fails until it does.

**When a conversion fails part way** (`internal/playback/recovery.go`). A failed
run of a play that converts its video goes through `vodState.recoverLocked`,
called where a request finds the run failed (`tryChainLocked`): it answers
nil for the request to go on waiting for another run, `ErrStopped` when the
session ended for the play to start again, or the error. Two tries each: as
decided, with the frames off the GPU (`Capabilities.framesOff`), on the
processor (`Capabilities.onProcessor`). Going to the processor always ends the
session, as its codec, size or range may differ from what the master
promised; moving the frames ends it only if the init segment then differs
(`vodState.stepped`). What failed is kept by play ID and person
(`Manager.recovery`, in memory, bounded), so decide a play with
`Manager.CapabilitiesFor`, never `Capabilities`, or the play is given back
the encoder that failed it. An event play always ends to start again
(`eventState.recovered`), at its first failure too. A session that ended
answers 410, not 404 (`sessionGone`): Apple's player asks for a 404 piece
again for half a minute. A hang (`causeHang`) leaves the GPU at once, since
finding out takes most of what a request waits. The GPU rests once it has
failed a play down to the processor (or at a play's start) with one of
`deviceMessages`, or two files' plays so within a minute for no known cause:
add ffmpeg's words there only when they name the device, its session or its
frames, since a wrong entry takes a working GPU from every new play.
`runFailure` carries the cause with the error (`faultOf`). Plays the GPU
failed have the processor's own limit (`processorFullLocked`), as one
measured on the GPU says nothing of it. Another machine's failures count
apart (`failedOn`), and its GPU rests by the same `Rest` (`Resting`). The
tests' stand-in (`newFailingGPU`) takes Quick Sync's arguments, converts with
libx264, and fails on cue by the way a run converts; no real GPU's failure
has been through this. Live TV has its own way (`Sessions.hardwareFailed`): the
Automatic session's next outputs encode on the processor, and `tickAutomatic`
replaces the one that failed, once.

**Workers.** A worker joins with a key (`internal/workers/keys.go`) and a
name; what an admin sets for it (paused, a limit, allowed to convert on its
processor) is kept by that name in `workers`, so a machine that takes its
place under the name keeps it. A worker of another version than the
server's, one testing what it converts with again, one whose tests found no
GPU until an admin allows it, a paused one and one stopping are listed but
take no plays (`worker.state`). Ten wrong keys from one address in five
minutes have its joins refused with 429 until they have passed (in memory,
bounded). A worker not seen for a week leaves the list when a worker joins
or the list is read: nothing runs in the background for workers, and a
server whose workers never joined starts no goroutine or timer
(`TestNewServerStartsNothing`). What it does off a request's path (a
left worker's record, a request's sign-ins told how it ended) runs through
`Server.bg`, which `Close` waits for and then starts nothing more, so
nothing touches the database once `Close` has returned
(`TestCloseWaitsForWhatTouchesTheDatabase`, `TestNothingStartsAfterClose`;
Windows refused to remove a test's database while a left worker's record
was still being written), and `serve` closes the database last, after it
(`lastToClose` in `cmd/server/shutdown.go`,
`TestDatabaseClosesAfterTheWorkersServer`). `BenchmarkFront` and `BenchmarkPlace`
measure what workers cost a request and a play's start, with no key and
with workers. Revoking a key forgets at once the workers
joined with it. A worker's first SIGTERM drains it (`Client.Drain`): it
tells the server, finishes its runs and leaves; a second stops it at once,
and with `WATCHMYMEDIA_EXIT_ON_STDIN_EOF=1` closing its standard input
drains it as the first does.

A machine with no key asks to join (`internal/workers/requests.go` on the
server, `joining.go` and `identity.go` on the worker; there is one
implementation of asking, in the worker program, which every install
runs). It finds the server (`WATCHMYMEDIA_WORKER_SERVER`, given as
`<id>,<address>,<key>`, `<id>,<address>` or an address, where the key is
the server's public key, which it pins before it first asks; the one in
`server.json` in its folder, by
address then by ID through `discovery.Watch`, or the only one announced;
it follows none of two that announce one ID, and keeps a new address for
its server only once a hello there proves it is that server
(`TestNewAddressKeptOnceProved`); the Mac and Windows apps
choose for theirs), makes a key pair of its own (`wmo_` and the Ed25519
seed, in its key file) and a machine ID (`machine-id`), asks with `POST
/api/worker/ask` and the public half, logs three lines, which its terminal
and Docker's log show (the server it found and its address, the name it
asks as with its four-character code, and where an admin approves it;
`askingLines`, `TestAskingLines`), and holds `GET /api/worker/ask/{id}`;
`DELETE` withdraws it. Both take the request's secret, and only from the
address it was made from, which a waiting request follows when its
machine asks again from another in its /64 (`TestAskAgainFromANewAddress`,
`TestWithdrawOnlyFromItsAddress`); a worker whose answer is refused at a
new address asks again (`TestWorkerAsksAgainOnceItsAddressMoves`).
What a machine states about itself (name, model, GPU, system) keeps only
what prints (`statedText`), so no control or direction character turns
it around on a page; a name of dots alone, which a page's URL would lose,
is refused on a rename and made the fallback (`Worker`, numbered) on
asking. No code is in what a waiting machine states: a code is drawn
again while one is, and a machine asking with a waiting code in what it
states goes by the fallback without its model and GPU
(`TestCodesStayOutOfStatedText`). An ask is signed with the key it
names (`askMessage`), so no one else takes the place of a machine's
request with its public key, and over the hello the machine said with
that key just before, which the server answered as unknown: it names
the hello (`askRequest.Hello`), which is taken once, from the address
that said it, within 30 s, so no one who saw an ask sends it again
(`TestAnAskSentAgainIsRefused`). Those hellos are kept apart from
joins', five an address group at most (`hellos.perGroup`). Tests outside
the package ask with `internal/workers/workerstest`, written apart
from the worker program; nothing the server ships signs an ask.
Requests live in memory for ten minutes,
five at most, from the local network only. An address asks five times a
minute (`asksPerAddress`), then is told `busy` until the minute has
passed. The machine asking again from where it asked keeps its request
and code, and nothing is published; with its key from elsewhere, or with
its machine ID and a new key from where it asked, it replaces it, and a
machine ID from elsewhere asks beside it (`pending.replaces`). Machines
asking from one address (an app beside its service, containers on the
host's network) never take each other's places; once all five are held,
an ask takes the oldest place of the address with two more than its own
(`roomFor`), so one address can't keep the others out
(`TestAsksFromOneAddress`, `TestAsksShareThePlaces`). An IPv6 address
counts, and is turned away, by its /64 (`addrGroup`), as wrong keys are.
Codes are compared in
constant time. Approving records the public half against the machine's
worker by name (`worker_keys.machine`, `public_key`, `machine_id`); the
secret never leaves the machine. Every join starts with `POST
/api/worker/hello` (`hello.go`, routed with or without a key): the server
signs a transcript with its own key (`workers.server_key` in settings,
which backups keep), which the worker pins in `server.json` and checks on
every join after, and the worker signs it back with its own key pair, or
the one its shared key stands for (`proof.go`). A worker with a shared key
and no key given for the server pins the first server it joins: the server
holds nothing of a bound key to prove it knows it. It keeps that pin, as a
worker with its own key does: another key at the address is
`server_changed`, never pinned in its place, and `watchmymedia worker
leave` forgets it (`TestSharedKeyKeepsItsServer`). A hello is used once, from the
address that asked, within 30 s, and an address group holds 16 joins' hellos
at most, dropping its own oldest, so no address pushes out another's
(`joinHellosPerAddress`, `TestJoinHellosKeptPerAddress`); past 64, joins'
or asks', the oldest of the group holding the most goes, so addresses
together push out a machine's only once none holds more than its group,
which takes 64 groups (`TestHellosFromManyAddresses`). The server's half signs the outcome,
its ID and its version over the worker's nonce (`serverSays`), and its
refusals that the machine is removed or unknown are signed the same way
(`refuseSigned`): a worker forgets its key, asks again or writes
`update.json` (the version an app or updater installs, as root or SYSTEM)
only on the word of the server it pinned, and takes anything else at the
address as a server it can't reach (`TestImpostorAtTheServersAddress`).
The version it updates to, in `update.json` and the status's `update`
alike, is its server's exact one, older or newer, as a verified hello
signed it, or in setup, with no key yet, as the server the person chose
on the control address answered; never a version before `UpdateFloor`
(3.3.0, the first whose workers join by approval, kept equal to
`internal/workers/testdata/worker-floor.txt`, which the apps' tests and
`deploy/release/floor.sh` read), for which the status says `version`
instead (`TestUpdateFloor`, `TestUpdateOnlyFromTheServersWord`). A
release build is stamped with its tag (`v3.3.0`), a development build
not: versions are compared on both sides, and written for updaters and
apps, in their bare form (`floor.Bare`, `floor.Same`). With
`autoUpdate` off (`no-auto-update` in its folder) it writes no
`update.json` and takes back one it wrote, and still names the version.
Told to ask again after its server changed, it keeps the old pin until
another server approves it (`candidate`). The machine's name and whether
its key is live are read again as it joins, under the lock renaming
takes, so a rename or removal between hello and join is heeded. The plain key is taken only from a
worker of another version, which is then listed to update and takes no
plays, and binds a key made before (`TestOlderWorkerBindsItsKey`). Removing the worker revokes its key, and a join with it then gets
410, which the worker shows as removed; one key polled from two addresses
is refused as `duplicate` and the server names where the other copy is,
once the joined copy has asked for orders again since: until then, for a
poll's length (`contestFor`), the join is asked to wait (`wait`), since a
machine whose address changed has its last request from the old one
held for up to 25 s.
`/api/worker/` refuses any request with an `Origin` (a page's), one a
proxy on this machine forwarded (`proxied`) and one from beyond the local
network (`not_local`). A worker leaves its server with `watchmymedia
worker leave`, which tells the server with its token, or with a hello's
proof when it has none, and prints `left` or `left_offline`. The machine
ID is made only when the machine first asks, and outlasts leaving; a key
the app hands over with no `server.json` is tried on the server the app
names, and the machine asks only when that server doesn't know it. No
address tells a page it runs on the machine that asks, so an approval
made on the machine's own page finishes there: the page, which the app's
approval link names by the request's ID, is given a grant
(`grantWorkerRequest`, which takes `{}` sent as JSON and no code, since
redeeming with the request's own key proves more than a code, and
approves nothing; `cancelWorkerGrant` takes it back when the page is
left), hands it
to the app (`watchmymedia-worker://approved?request=<id>&grant=<grant>`),
and the app's `POST /api/control/redeem` signs it with the request's key
and sends it to `POST /api/worker/ask/{id}/redeem`, which approves as a
typed code does; a request that isn't the machine's own is `not_mine`,
with nothing sent. A grant lasts two minutes at most, never past its
request, is used once, is replaced by the next and ended by five wrong
tries, and only its SHA-256 is kept, so it is in the reply that gives it
and in no event, listing, error or log line; every refusal to redeem is
one answer (`TestGrants`, `TestRedeemOnTheMachine`). A browser that opens an
approval link signed out signs in for that approval alone (`forApproval`
on `login` and `finishPasskeySignIn`): only with an admin's account
(`approval-needs-admin`), and never for a request that isn't waiting
(`approval-ended`). Its cookie has no Max-Age, and its expiry is the
request's, ten minutes at most, which use never slides
(`sessions.for_approval`). The request ending in any way (approved,
turned away, its grant cancelled, withdrawn, asked again, run out) signs
it out through `Server.ForApproval`, and the server's start signs out
every one (`startAuth`; `TestApprovalSignIns`, `TestSignInsEndWithTheirRequest`,
`TestApprovalSignIn`, `TestStartEndsApprovals`). A cancelled grant leaves it
tied to the request, and is told before what comes after, so an approval
right after reaches its browser (`TestSignInsToldInOrder`,
`TestApprovalToldAfterACancelledGrant`). The auth status names
such a sign-in's request (`forApproval`). Once it ends, its cookie, and
no other, gets a 401 `approval-ended` from the routes that need a sign-in,
with how the request ended (`outcome`: approved, with the worker made and
its key; turned away; gone; or waiting, when only the sign-in ended),
kept in memory by the token's SHA-256 until the request's ten minutes
and `workers.EndedKept` have passed (`approvalSignIns`,
`TestApprovalEndedToItsBrowserAlone`); for as long, a worker approved
from a request names it to admins (`request`). Who approved and when
is kept with the worker (`approvedBy`, `approvedAt`). The admin's routes
are `getWorkerRequests`, `approveWorkerRequest` and `grantWorkerRequest`
(password away from home), `cancelWorkerGrant`, `turnAwayWorkerRequest`
and `liftWorkerHold`, which undoes turning away: the hub lists each hold
(`turnedAway`, kept in memory with the ID of the request it was made on, and in the settings, `workers.holds`, which the server reads once as it starts, so a day's hold outlasts a restart: `TestHoldsOutlastARestart`)
until it passes, and a machine lifted before it heard is told it may ask
at once (`TestHolds`). A change to the requests, the holds or the list
publishes `workers.changed` to admins. A page finds a request by its ID in
the list, as an approval link names it; no route takes a code in its
address, and the server's log and events never name one: a code goes to
the machine that asks and comes back in the admin's approve call alone
(`TestCodesStayWithTheMachine`), and an ID alone changes nothing
(`TestARequestIDAloneApprovesNothing`). Settings change on either side: `POST
/api/worker/settings` from the machine, the admin's page from the server,
and every orders reply carries them; the server's value wins when both
change before the machine hears (`worker.told`). The worker program
answers its app on a loopback control address it writes to `control.json`
with a token (`ServeControl`): the status, held until its `rev` changes
(while it waits, with the request's `code`, `expiresAt` and `request`,
its ID, which an approval link names and redeem takes, and none of them
otherwise), and settings, ask-again (`newMachine` makes a new key and machine ID),
server, leave, redeem, retest and update (how installing an update goes, from
what installs it, with the full token). On Windows `control.json` holds a token
everyone signed in may read, which only reads the status, changes settings
and retests, and `control-admin.json` the full one, for administrators and
the account, set as each file is made (`createFile`). Any account can
connect to a loopback port, so of its 32 connections, those that haven't
shown the full token hold 16 at most, and one that showed it is never
closed to make room; past the 16 the oldest that sent nothing is closed to
take the next (`controlListener`, `TestControlKeepsAPlaceForTheApp`), and
one that showed the users' token only when all 16 have
(`TestControlKeepsTheUsersHeldStatus`): on Windows, the oldest of the
session holding the most, so another session's connections close the
tray's held status only once no session holds more than the tray's, which
takes 16 sessions (`TestControlClosesFromTheBusiestSession`). The session
is that of the process at the other end, from the TCP table and the list
of processes (`connSessions`), read only once the 16 are full, and only
for connections not read before. The worker service's own account
(`NT SERVICE\...`) may not open another account's process or its token,
which `ProcessIdToSessionId` does, but needs neither: a service made as
such an account on hosted Windows CI reads the runner's session that way
(`TestServiceAccountReadsSessions`). Linux would say whose a connection
is (sock_diag, `/proc/net/tcp`) and macOS through no public call; the
apps are on Macs and PCs, and a Mac's worker runs as the account that
uses it.
A request refused for its token (401, or 403 for the users' token on a
route only the full token may use) closes its connection
(`TestControlRefusalClosesItsConnection`). A new connection has shown
nothing yet, so a flood of thousands of connections a second can close
one before its request is read (2 of 3000 requests, with 32 threads
opening 23,000 a second); the apps read the status again. The worker's
folder is made as those files are (`MakeFolder`), with an access list its
contents inherit, since one made in ProgramData lets every user add
files; a folder that is there already is refused when it lets users
write, is a link or junction, or is owned by anyone but SYSTEM,
Administrators or the worker's account (`folderIsOwn`).
Keeping the machine awake while it converts is
the app's, or a Mac daemon's worker's (`caffeinate`, and `keepAwake` while
idle on power).
`internal/workers/testdata/control-status.json` fills every field of the
status, and the Mac and Windows apps' tests decode it too: change it with
the type.
`internal/workers/testdata/plays-choices.json` lists the choices of Plays
at once every app offers (Automatic, with the number the machine measured,
then 1 to `MaxPlaysSetting`, 16), which the apps' tests compare their own
lists with (`TestPlaysChoices`): change it with `MaxPlaysSetting`, and copy
its bytes to them.

Which machine takes a play is the admin's `workers.Placement` (workers
first, this server first, workers only), read from settings once at start
and kept in memory; `workers.placement` in the configuration
(`WATCHMYMEDIA_WORKERS_PLACEMENT`) wins over it, and the admin's change is
then refused (`ErrPlacementConfigured`). What an admin reads of the
workers that are joined (`Machines`, `Reads`, each worker's address and
automatic limit) comes from memory, and a server that never had a key
(`Keyring.Ever`) lists its workers and keys without reading the database
(`TestNoKeyEverReadsNothing`). The admin's routes are in
`internal/api/workers.go`, under `/api/settings/workers`,
`/api/settings/worker-placement`, `/api/settings/worker-keys` and
`/api/settings/worker-files`: `getWorkers` gives the whole Transcoding page
in one reply, from memory alone on a server that never had a key (it then
leaves out even this server's name, a settings read); making a key
(`makeWorkerKey`, which also writes the file that starts a worker with it),
revoking one and removing a worker, which revokes its own key, ask for the
password again away from home (`requireConfirmed`), as the server's other
removes do, and the address given for the server is checked
before any key is made. The key is in that one reply and the file, never in
a URL, a log or the database. For admins, `getActivity` names the worker
converting each play and how it reads the file, from the session
(`Session.Machine`) and the worker's memory of each session's folder
(`worker.folders`, at most 256), and each worker's share
(`TranscoderLoad.workers`); it adds no query. Among the workers that may take a play, the API ranks
each kind of worker once (`playback.Capabilities.Kind`, `Play.Rank`,
`playback.Fidelity`): one that gives the device more of what it asked for
comes first, then the one with the most of its limit free. With workers
only and none free, the play is refused with 503 and `Retry-After`, as a
full server refuses one. A worker reads a run's library file itself where
it has it, at the server's path or under `WATCHMYMEDIA_WORKER_PATHS`
(`internal/workers/direct.go`), and only a file in the folder the offer
names, in a folder it maps or proved it has since it joined; every
refusal has its own reason (`why...`), which the server lists. Before the
first such read from a library
folder it proves it has the same file (the SHA-256 of a nonce and three
random 4 KB ranges, checked against this server's file), the verdict holds
for the folder while the worker stays joined, and a copy of another size
has the folder checked again; otherwise it reads through the server. The
offer is made as the orders are sent, never under a session's lock, and
the libraries' folders it names are read at most once a minute. A text
track burned in from inside the file is drawn on a worker from the track
alone, extracted here with the file's fonts (`Subtitles.BurnIn`, a
Matroska file served on the run's `subtitles` route, `Files.TextSubtitlesAlone`):
ffmpeg's `subtitles` filter reads all of its input before the first frame,
so drawn from the file the worker read it through the server twice
(`TestBurnedInTrackReadOnce`). A run on a worker logs as one here: its
ffmpeg's stderr reaches the server as it grows (at most every 2 s; with
`-loglevel error` it is usually empty) and is the run's `Tail` while it
runs, and the few lines the worker logs for a run (`Client.note`) are logged
by the server with the session's ID, at most 20 a run, so `playlog` keeps
them with the play's.

**Embedded subtitles.** A player waits for a VOD subtitle segment before it
loads more video (Media3 loads no further than one segment past the
subtitles), so a segment never waits for the whole-file extraction. Until the
track is cached, `Subtitles.EmbeddedWindow` cuts a minute of cues from the
file at normal priority: an input `-ss` 15 s early, the cues to a file, and
the video and audio copied to `framecrc` on stdout, which says how far the
read has got, so the cut stops just past the window. An output `-t` alone
stops a subtitle output only at its next cue, minutes of video later after a
quiet stretch; an input `-t` doesn't stop it at all; and `-progress` follows
the subtitle output's time, which stands still in a quiet stretch. The cut
keeps file time (`-copyts -start_at_zero`, and `-to` for its end, since
`-t` then counts from zero): without it the output's time starts at its
first cue, and a cue between the keyframe ffmpeg seeks to and `-ss` moved
every later cue by that much. The
whole-file extraction is stopped only when its `framecrc` goes quiet for a
minute, not after a set time: under the background policy on a busy Mac a
1 GB episode took over the 90 s it once had, was killed, and started again
from the beginning for each request (2026-12-02).

**Where a cue is drawn.** A subtitle's author moves a line to the top of
the picture (`{\an8}`) when the bottom already holds words, such as the
film's own subtitles for a scene in another language. ffmpeg's WebVTT writer
drops that and its SubRip writer keeps it, so a WebVTT track is written by
ffmpeg as SubRip (`output.muxer`) and made WebVTT here (`cuesFromSRT` in
`internal/playback/webvtt.go`): a cue placed along the top gets the setting
`line:0`, which the cached track, a window cut and the VOD segments all
carry, and which the apps that draw cues read. Before, every such line was
drawn at the bottom, over the words it was moved clear of (2026-12-30).
`TestTopCuesKeepTheirPlace` holds the words to ffmpeg's own WebVTT and fails
if that starts to say where cues go. An MP4 or MOV track has one alignment
for all its lines, which some muxers leave at zero and ffmpeg then marks as
the top on every line, so no line of theirs is placed (`placesLines`,
`TestMP4TracksPlaceNoLine`). A stand-in ffmpeg in a test writes
SubRip for a WebVTT output. A cached track is kept for as long as its source
is unchanged, so a change to what a WebVTT track's file holds raises
`webVTTVersion`: the cache's WebVTT tracks are then removed once, before it
is first read (`Subtitles.upToDate`), and converted again as they are asked
for.

**Subtitles from outside the video.** A file beside the video or a download
is read only through `Subtitles.Outside` and `Subtitles.OutsideFile`
(`internal/playback/subtitles.go`), which take how its times are changed
(`playback.Retime`), and nothing hands ffmpeg or an app the file itself
another way: the server may have found the subtitle off for this video
(`internal/subcheck`), and a place that skipped it would show the film at
another timing than the rest. A copy to burn in at other times is ASS,
whatever the subtitle is: WebVTT would drop a sign from the top of the picture
onto the dialogue, and its color. (WebVTT is used only when there is no turn to
make the ASS copy, while films are read.) The change comes from the track's version
(`SubtitleTrack.Fix`, set by `withSubtitleVersions`). Six places read one:
the subtitle route, the HLS renditions (`vodOptions`), burn-in
(`withBurnInTiming`), questions about a scene (`sceneTracks`), and an offline
download's route and session (`TestCorrectedSubtitlesEverywhere`). There is
one place that moves cues, `RetimeSubtitle`.

**A play keeps its version of a subtitle.** Version 0 is the subtitle as it
came and each correction has the next number. The server often finds a
correction during a new subtitle's first play, while the person is moving it
by hand, and an app adds their timing to whatever it fetches: corrected under
them, it would be out of step again by as much as they moved it. So a
decision's URL names the version (`?v=`), the subtitle route serves that one,
a session's renditions and an offline download keep theirs, a new decision
with the same `playId` gives the same ones, and a saved timing belongs to one
version (`subtitle_timing.base`): the one its request names, else the one that
sign-in was last handed for the file, else the person (`handedSubtitles`, in
memory, bounded), since released apps name none and someone can watch on two
devices at once. A download that goes, deleted or replaced, goes from that
memory too (`subtitles.Service.OnForget`): the next can have its ID. A URL
with no `v` gets the version served now and isn't cached.
`TestAPlayKeepsItsVersion` holds all of it. The number is in the query, beside
the token and `shift`, because released apps check the path: the Samsung and
LG app adds its token only to `/subtitles/<track>.vtt` or `.ass`. Corrections
are never deleted while their subtitle is there, since a play or a download
can still name one. A change to the checking that can change an answer raises
`method` in `subcheck.go`. An admin's choice of the original is kept through a
check that was running when they made it (`SaveSubtitleCheck`); only their own
request to check the track takes it back.

**Automatic downloads on a guess.** With no exact match, and only while Fix
subtitle timing is on, automatic download may take the best of the other
results (`guessedSubtitle` in `internal/api/subtitle_automatic.go`), and shows
it only once the check says it fits. A wrong guess spends a download, so
`subtitles.Guess` counts each in `subtitle_guesses` before it is made: two for
a file and language, ever, and never the same result twice, whether or not the
download is still there. One for which the provider gave no link spent nothing
and is given back (`opensubtitles.SpentError` marks the others); the attempt
ends there all the same, so a provider that is down is asked once a play. None
is made without something to check it with, or when it would leave people
fewer than five of the day's. A guess that wasn't found to fit never starts a
play by itself (`subcheck.Unproven`, read by `decideTracks`); a person can
still pick it.

**Event sessions of copied video.** ffmpeg starts copied video at the
keyframe at or before an input `-ss`, while converted audio starts on the
dot, and `-t` stops copied video at the first packet decoded at or after the
limit. So an event session of copied video starts on the keyframe that
`KeyframeFinder` (`internal/playback/keyframes_near.go`) finds, reports it as
the decision's `startMs`, and ends each run with `-t` one millisecond before
the next keyframe's decode time, where the next run starts: playlist time
then stays file time from window to window. Before, a play asked for 25 s on
a file with a keyframe every 10 s showed 20 s while the apps counted 25 s,
and each window skipped or repeated a few seconds. The
served playlist carries `EXT-X-START` at the asked-for frame: without it
players treat an event playlist as live, and one loaded without a start of
its own (Safari's native player) begins near the end of what was prepared.
Media3 keeps an explicit start, 0 included, over the tag. Trimming never passes the viewer's reported
position (`Manager.NoteViewer`). A resume with no start begins 5 s before
the saved position (`resumePoint` in `internal/api/watch.go`); the saved
position itself stays exact.

**Masters for the Apple apps.** Apple's player offers English subtitles
it transcribes from the speech only for a multivariant playlist, never a
bare media playlist, and transcribes audio as English unless the master's
AUDIO rendition names another language. It also invents a "CC" option for
a master that doesn't say `CLOSED-CAPTIONS`. So the iPhone,
iPad and Apple TV apps get masters that say both
(`internal/playback/master.go`): VOD masters through
`VODOptions.DeclaredAudio` and `NoClosedCaptions`, and a `OneVariant`
around an event session's playlist (`Spec.EventMaster`, served as
`master.m3u8`) and a Live TV session's (`livetv.MasterName`). Every other
client gets byte for byte the playlists it had: `TestApplePlaylists` plays
as each and compares. A file or recording play knows the apps by the
profile's name (`ios`, `tvos`; `appleProfile`), a Live TV start by the user
agent the apps send on every API call (`withAppleApp`), since a live
profile has no name and a cast runs on its sender's sign-in. Only a
master changes, never the segments, so these fields stay out of the
rendition contract. A Live TV master names the language the broadcast gives
the sound (`playback.AudioLanguage`, `und` when it gives none) and, when the
channel's inspection found captions that reach the player, a
`CLOSED-CAPTIONS` rendition with `INSTREAM-ID="CC1"`; `NONE` when it found
none or the encoder drops them, and nothing when it couldn't tell. An
adaptive family serves the Apple apps a master of its own beside the one
other players read (`liveFamily.masterText`). On macOS 27.2 the player
offers a channel's CC1 as "Spanish CC" from such a master and shows its
lines; from a master that says nothing it offers "CC" with no language
beside the transcribed option. On macOS 27.2 the player offers the transcribed option for these
masters and for French audio offers none; for an event master it gave
one cue at the start and no more while the picture went on (8 in 30 s
from the VOD master of the same file, 2026-12-14). It isn't the
session stopping for a player that reports no position: the session
prepares more whenever the player fetches near the end of what is made, and
`TestEventPlayGoesOnForAPlayerThatOnlyFetches` plays to the end that way.
Nor is it the discontinuity that begins the playlist (ffmpeg's appending
runs write one) alone: a VOD playlist with one added kept transcribing.
Check it on a device, with the app reporting its position.

**Live TV captions.** ATSC 1.0 channels carry their CEA-608/708 captions
as A/53 user data in the picture, which a copied picture keeps and a
converted one keeps only through some encoders: libx264 and NVENC write
them back as SEI (`a53cc`, on by default), AMF has no A/53 and drops them
without a word, and on macOS 27.2 VideoToolbox's own SEI at each keyframe
makes ffmpeg fail the whole encode ("Error copying packet data") once
captions are passed in. So `liveKeepsCaptions` removes them before any other
encoder (`dropCaptions`) and the master says `NONE`. bwdif and yadif re-time
the captions to the rate they say they put out, which for a progressive
29.97 source run at the broadcast's field rate (59.94) put each line about
4 s late and lost some, so a progressive channel with captions is
deinterlaced frame for frame (`frameDeinterlace`, which
`LivePlan.frameDeinterlace` asks for). An interlaced 29.97 source at 59.94
keeps them in step; a 25 or 50 Hz source isn't in the filters' table and is passed
through, which hasn't been checked. ffprobe says `closed_captions` only
after decoding frames (`-analyze_frames`, FFmpeg 8.0 and later), and an
older ffprobe refuses the option: `InspectSample` asks again without it and
leaves the captions unknown. `hdhrtest.CaptionedBroadcast` writes an
MPEG-2 broadcast with captions and a language for tests, and
`hdhrtest.ReadCaptions` reads back what a player would show
(`TestLiveBroadcastCaptions`). FFmpeg's decoder there ignores "erase
non-displayed memory" outside real-time mode, so the broadcast also erases
what is shown before each caption; without that, a fragment read from the
middle of a caption (where a live window starts) came back on another row
two captions later.

**Seeking in MPEG streams.** ffmpeg can't seek to a keyframe in a transport
or program stream (`.ts`, `.m2ts`, `.mpg`, `.vob`) or in a `.wtv` recording
(`seeksByBytes`): it lands on a packet before the time and the first picture
is the next keyframe's, after it. A VOD play that started in the middle of
such a file failed with "playback run went past a segment without making it",
whether its video was copied or converted. A run now reads from earlier
(`preRollMs`, `preRollLocked`) and drops the picture and sound before its
start: a second for copied video, which is dropped until the run's own
keyframe (`fromKeyframe`), and 3 s for converted video, or 12 s once a file's
keyframes turn out further apart (`readEarlierLocked`). Don't aim the read
between two keyframes instead: ffmpeg backs off 130 ms for video with
B-frames, so close to another keyframe the run started at the wrong one.
Inputs are moved by the file's own start (`VODOptions.StartUs`), with
`-itsoffset`, and not by `-start_at_zero`, which takes the earliest start of
the tracks used: a later sound track, or a second input for picture
subtitles, was then out of step with the keyframes. Only files probed before
the start was stored still get `-start_at_zero`. AAC copied from one of these
files needs `aac_adtstoasc`, or ffmpeg's HLS muxer stops. The `TestMPEGStreams`
tests cover all of it; give a new type a sample with keyframes seconds
apart.

**Formats the picture's layout decides.** `videoKey` gives high-color video
keys of its own (`h264high422`, `h264high444`, `hevcrext`, `vp9high`,
`av1high`), since a device that plays a codec's everyday form often can't
play 4:2:2, 4:4:4 or 12-bit. Only a profile that lists the key is sent the
file as it is; the web asks the browser (`HIGH_COLOR` in
`web/src/lib/capabilities.ts`), and the apps claim none. A file with no
sound has `AudioPlan.None`: no sound is mapped or declared. ffmpeg's GPU
decoding doesn't turn a picture a phone stored on its side, so a conversion
of one stays off the GPU's frames (`VideoPlan.Turned`); probes stored before
the turn was kept are read again at the first such conversion
(`keepRotation`). A type added to the scan's list goes in
`laterVideoExts` (`internal/parser`), which dates its files by the file.

**Where VOD runs meet.** A seekable session's ffmpeg run pauses once it is
far enough ahead of the player and a new run goes on from there, about
every minute and a half of a play. A seeked run's first piece doesn't
continue the piece before it, whatever is copied or converted, because
ffmpeg starts each stream where its seek left it:

- copied video with converted audio: the seek sits up to half a second past
  the keyframe (`seekTarget`), so the first piece has no sound for that
  long;
- converted video with copied audio: the video is cut on the seek, and the
  audio comes from the keyframe ffmpeg seeked the file to, which in a
  Matroska file with B-frames is the keyframe before, 2 s early in a film
  with a keyframe every 2 s;
- both converted: the audio starts 50 to 85 ms into the piece;
- both copied: the frames stored after the keyframe and shown before it
  come with times moved onto the keyframe's, and are not shown.

So a run that starts where the pieces already made end, as when a paused
run goes on, starts a segment earlier (`runFromLocked`), in every mode, and
its copies of the pieces before that point are dropped: the pieces then
meet where two of the run's own would. That only works because every run
puts the same frames in the same pieces. Copied streams are the file's own
frames. Converted audio is cut to start on a frame boundary counted in
samples from the start of the file (`AudioPlan.frameGrid`, an `atrim` at
the end of `-af`, with FLAC's frame size pinned), so every run cuts the
same frames; without it each run cut its own, and the pieces met up to a
frame out, 5 to 19 ms. The cut needs the track's sample rate
(`AudioPlan.sourceRate`, from the probe): a test's plan has to set it to
run what the server runs. A track with frames longer than `vodAudioLead`,
or one that starts after zero and off a boundary in a run from the start of
the file, is still up to a frame out where that run's pieces meet
another's.

Copied sound has the file's frames, but not always cut alike. From a
container that stores whole milliseconds, as Matroska does, ffmpeg times
copied sound by counting samples on from the run's first frame, kept
within half a millisecond of each frame's stored time (`av_rescale_delta`),
so runs that started at different frames time it up to a third of a
millisecond apart. A frame stored on a keyframe's millisecond then lands
before the keyframe in one run and after it in another, and where those
runs met a player was sent 21 ms of AAC twice, or not at all (2026-12-15).
So where a piece of the session's run follows another run's, the server
joins their sound (`vod_join.go`): it leaves out the frames the piece
before already ends with, or sends first, from memory, the frames neither
has, kept from the run's own copy of that piece (`pieceJoin`, `runTail`).
Another run's piece after one of the run's own that doesn't go on from it
is deleted, for the run to make again. `TestVODRunJunctionsOnASoundFrame`
meets runs on such a frame; `TestVODRunJunctions` did only now and then,
where its first run happened to stop.

Before, a Google TV Streamer skipped 0.56 s of audio, and dropped a frame,
at about half the points where a run of copied video and converted audio
went on (2026-12-07), and repeated 2 s of dialogue at every one, about
every 86 s, with converted video and copied E-AC-3 (2026-12-10).
`TestVODRunFrom` checks where runs start, and `TestVODRunJunctions` what a
player is sent across a point where a paused run goes on and where a play
is taken back a segment, for every mix of copied and converted video and
audio: it reads the audio in the order it is sent (`checkAudioFollows`),
because sorting it first, as `checkCovered` does, hides sound sent twice.
Those tests set the pause up (`pauseOnBoundary`) rather than waiting for
the session to pause: where a run pauses, and whether it pauses at all
before it reaches the end, depends on how fast ffmpeg goes between the
session's looks at it, and a first version that waited timed out on CI's
busy runners.

The last segment ends where the video does, which can be before the file's
duration: copied video ends with its last frame, a little before the
sound. A run that goes to the end of the file without being stopped says
where (`vodState.videoEnd`), and the last segment is whole once its pieces
reach there, whichever run made them. It used to need the session's run
to have made its last piece, so a play taken back a segment near the end,
whose run from there dropped its copies of the first run's pieces, was
told the last segment could not be made (2026-12-15).
`TestVODLastSegmentFromAnEarlierRun` checks it.

A seeked run's first piece is partial (`vodPiece.partial`): it doesn't count
as already made when the next run picks where to start, another run's
whole copy of it takes its place, and a run that starts before it drops it
to make it again (`dropPartialAheadLocked`). Two things about ffmpeg decide
where a copy run can start. It backs a seek off by 3/23 s (130 ms) when the video
has B-frames and the container isn't seeked by presentation time, as
Matroska isn't, so a target closer than that to a keyframe lands one
keyframe early. And it can't write an AC-3 or E-AC-3 track into the init
segment until the first piece has some of that audio: when the first piece
has none, the init it writes stops part way, with no `mvex` and no start for
the audio. Players refuse that init, and as a later run's it put the run's
audio at the start of the file, so a Google TV Streamer froze with the
picture buffered and no sound (2026-12-10). Both happen when a short gap
follows the segment's keyframe, as at a scene cut a few frames on, so
`seekTarget` starts the run at the latest keyframe before it with a long
enough gap (`runGap`), and `refreshLocked` fails a run whose init has no
`mvex` rather than serve it. `TestVODShortGapAfterKeyframe` covers both with
E-AC-3 and B-frames, and `TestVODWholePieceReplacesPartial` the partial
piece. To see an init ffmpeg didn't finish, the log says "unusable init
segment: ffmpeg did not finish it"; before, it was only "init segment
differs from the first run's".

A time is matched to a keyframe with `nearestKeyframe`, which takes the
nearest within a tolerance, not the first: two keyframes can be a frame
apart, as where a scene cut comes just before one. A run's pieces count
from where its init's edit list starts the video, snapped that way
(`anchor`), and the packager's segments start at the sync sample matched
that way to each segment's start (`matchBounds`). The keyframe `seekTarget`
moves a run back to can have another a frame before it, and the snap used
to take that one: the run's pieces were indexed a frame early, no segment
it passed could be found, and every request for one failed with "playback
run went past a segment without making it", however often it was retried
or the play started afresh there. A UHD film on a Google TV Streamer
stopped twice in an evening (2026-12-15). The packager's 25 ms tolerance
is under a frame at 24 fps but not at 50 or 60, where a segment started a
frame early. `TestVODRunStartsBesideAKeyframe` covers a seek and a run
that goes on, through ffmpeg's runs and the packager, and
`TestNearestKeyframe` the matching.

A file's index doesn't list every keyframe ffmpeg cuts a piece at. An MKV
made from a streaming service's episode listed one every 2 s in its Cues and
had others at scene cuts, which ffmpeg finds in the video itself; a run's
pieces that end off the listed times show them. `seekTarget` can't see a
short gap after a keyframe like that, so a run whose init comes out
unfinished starts again from the keyframe before (`startEarlierLocked`, at
most `vodStartTries` times in a row), and the session remembers where it
failed (`noStart`) for its later runs. The run fails with "unusable init
segment" only when no keyframe within `vodRunBack` is left to start at.
Before, a play resumed at such a keyframe failed every time it was tried,
and so did each run that went on at one, about one in seventeen in that
episode (2026-12-10); the log now says "playback run's first piece had no
audio; started again from the keyframe before".
`TestVODUnlistedKeyframeAfterStart` covers a seek and a run that goes on,
with a sample whose Cues have a keyframe taken out (`unlistKeyframes`).

**Playback files.** Sessions write under
`<transcode.dir>/watchmymedia-sessions`, the only part of `transcode.dir`
the server clears at startup; the folder may be shared (`/tmp`,
`/dev/shm`). Encoder detection runs in the background after startup and is
kept in `<data_dir>/transcoder.json`; `Manager.Capabilities` waits for it.
On Windows, mutable event and VOD run playlists are renamed to private snapshots
before opening; share-delete alone does not allow FFmpeg to replace an open
destination. Event sessions retain the last immutable bytes for repeated HTTP
reads. Immutable init/media pieces continue to use `OpenShared`.
An event run that goes on from the last one appends to the playlist at its
name, which its ffmpeg reads back as it starts; one that finds none starts
again from `seg00000`, over the first segments, and the session took the
short playlist for the file's end. So until that run's ffmpeg has written its
own playlist, reads serve the session's copy and leave the file in place
(`eventState.appendUnread`); a busy Windows runner, where ffmpeg was slow to
start, ended a play there (2026-12-14).

**Segments are sent from disk.** A VOD segment is laid out over the
pieces that hold it (`segLayout`, `layoutPieces` in `layout.go`): the
server reads and rewrites only their moofs, a few kilobytes, and the
samples are spans of the piece files, which the connection sends with
sendfile (`Body.WriteTo` hands it an `io.LimitedReader` over an
`*os.File`, and `countingWriter` passes `ReadFrom` on). Fragments over
`fragmentMaxBytes` are cut as layouts too, and a Cast play's picture and
sound are layouts of one track. The pieces stay pinned until the body is
closed and while the session keeps the layout (`joined`); dropping a piece
lets go of the layouts that hold it. Event-play and Live TV segments with a
large fragment (`OpenSegment`) are served the same way over their file.
At a 4K film's bit rate a segment is 50 to 70 MB every six seconds, and Go
lets the heap reach about twice what is in use: read into memory, joined,
cut and sent, one play took a server from 200 MB to 800 (2026-12-15).
Write a new pass over a segment as a change to its layout, not to its
bytes; `inMemory` runs one on bytes for the paths that still hold them
(the shared cache and the ladder). `TestASegmentIsSentFromItsPieces` fails
when a segment is not sent from its files or the server allocates more
than a fiftieth of it, and `TestOpenSegmentReadsOnlyTheMoofs` when
`OpenSegment` reads the segment whole.

**The packager.** A VOD play whose picture (H.264, HEVC) is copied, and
whose sound is copied (AAC, AC-3, E-AC-3) or converted, from an MP4, MOV,
M4V or Matroska file the server can read, is served by the packager
(`package.go`, `package_mp4.go`, `package_mkv.go`, `package_sound.go`):
ffmpeg writes the init segment once (`Spec.initOnly`), and each segment is
laid out from the file's sample tables, or from its clusters' block
headers, which the Cues lead to, with the samples, times and fragments
ffmpeg's runs give, and sent from the file. The init run stops after the
first frame, or after a few seconds when a sound starts later: `initWhole`
refuses an init whose sound has no configuration box, which ffmpeg writes
for AC-3 and E-AC-3 from their first packet. A Matroska file's decode delay
comes from that init's edit list, ffmpeg's own (`mkvReader.useDelay`), not
from its opening frames, which can reorder less than the rest. A file the
packager finds wrong part way (a reader error, a segment whose frames don't
decode in order, `checkVideo`, or a file changed since the play started)
goes on through ffmpeg's runs from that segment, from the same init
(`errUnpackable`, `vodState.dropPackager`). Downloads always go through
ffmpeg's runs, which count them. Converted sound comes from
sound runs (`Spec.soundOnly`), which convert the sound alone into pieces of
a second, start 2 s before the segment asked for, pause ahead of the player
and go on as runs do, and cut the same frames (`AudioPlan.frameGrid`); the
packager puts each fragment's sound beside its video by decode time, as
ffmpeg's muxer does. A run's edit list places it to the millisecond, so its
times are snapped onto that grid (`soundIndex.gridSnap`). A request takes
its sound from a run that has it before the one still making it, and the
sound goes on from a stopped run only when no other run has or makes it
(`TestSoundGoesOnOnce`). A run just started has no timescale until its
init segment is read, so ask how far its sound goes with `soundIndex.past`,
not `soundUs`: a second request at the moment a run went on divided by that
0 (2026-12-22, `TestSoundWhileTheNextRunStarts`), and as the lock wasn't let
go of in a panic, which the API recovers from, the play took no more
requests. Look for the sound under a lock a deferred call lets go of
(`trySound`, `TestSoundLockIsLetGoOnAPanic`). A sound run's ffmpeg exits before the session
reads what it made last (`watchSound` waits for the lock that a seek holds
while it waits for the run), so a request that finds the session's run
ended and unread reads it first (`readLast`, `TestSoundFromARunJustEnded`):
it once started a second run there. `TestPackagedSoundGoesOnAfterPausesAndSeeks` holds a
play through pauses, seeks and deleted sound to the times of a play
straight through. A Matroska file's
decode times and sound grid are worked out as ffmpeg's are, from each
frame's neighbours, so any segment can be asked for first; ffmpeg turns its
whole milliseconds into times up to one apart from the packager's at a
fragment's start, which the test allows. Such a play with copied sound starts no run, writes no pieces and
has no junctions. Anything else goes to ffmpeg's runs, and the log says why
("ffmpeg copies the play"). `TestPackagedPlaysMatchFFmpeg` plays each kind
of file both ways and fails where a sample, segment or fragment differs,
but for the composition offset of a fragment's first sample: ffmpeg's
muxer writes the track's first offset there, which puts a keyframe after
its leading frames onto one of their times. The packager keeps the file's,
and the test holds every frame to the file's presentation time.
`TestMatroskaBlocksAreReadWhereverTheyAre` covers laced blocks, block groups
and clusters of unknown size, which ffmpeg's muxer doesn't write. A test of
ffmpeg's runs on a copied play sets `Manager.noPackager`.
After a successful FFmpeg exit, publish any complete leftover `.tmp` playlist
before closing the writer's done channel, excluding snapshot readers during
that final rename. FFmpeg can exit zero after its final Windows rename fails;
do not add an end marker to cached, possibly older playlist bytes.
Live HLS output paths use `filepath.ToSlash`: FFmpeg finds the fMP4 init
directory using `/` even on Windows. Keep its working directory unchanged.
Delete file and live
session output through `Manager.RemoveOutputDir`, which excludes storage scans;
opening a directory during deletion can otherwise reject unrelated playback.
The cache key includes the explicit adapter and probe revision; invalidate old
measurements when probe semantics change. The real-input 4K HDR-to-SDR pipeline
must report all 48 frames before admission. Time its frames, not ffmpeg's start-up
(`pipelineFPS`), and run it at normal priority: on macOS `LowPriority` keeps a
process to the efficiency cores, and a busy Mac then measured a tenth of a
session's rate. The listings and one-frame checks run at normal priority too
(they take milliseconds; below it, on a busy Mac, they ran past their timeouts
and detection fell back to software). Only building the 4K and 1080p inputs
starts below normal priority, and each is built again at normal priority when
that times out.
With `transcode.max_sessions` 0 the measured speed sets the conversion limit
(`measuredConversions`): the 4K test's on a hardware encoder; on a hardware
encoder without a 4K result, a 1080p test through its own pipeline during
detection (`speed1080` with its caps, 240 frames or 10 s;
`ConversionsForHardwareSpeed`, one for every 32 fps, 1 to 8); on Rockchip
the 4K test is skipped without GPU tone mapping or where MPP refuses a 2160p
frame (`fourKWorthTesting`, stage `encode-2160p`). Without a hardware
encoder, the processor's own test (`speed1080`: libx264 as a play runs it, on a second
of grainy 1080p H.264, 240 frames or 5 s, timed over what it converted when
the time runs out, and counted as 1 fps, a limit of one, when too little
came out to time). That test runs after detection has published, so plays
never wait for it, behind a `bgwork.Gate` on `Manager.Running` and
`hardwareProbeSlot`: it never starts while anything plays and starts again
when a play interrupts it, or again when a play started before it ended.
Its speed is kept in `transcoder.json` beside the capabilities, not in the
API; admins see it in its diagnostic. A kept speed for the same `capsKey`
is used without running the test again; the key names the processors
(`runtime.NumCPU`) and, on Linux, the cgroup's CPU limit
(`processorShare`), so a changed machine or container is measured again,
as is a new ffmpeg. A detection
that measured nothing puts the limit back to 8 (`followSpeed`), so a limit
measured on a GPU that has gone doesn't stay.
Keep probe diagnostics admin-only;
`probe-transcoder` emits a local report without reading library data or starting
network services. `internal/hwdevice` holds adapter validation shared with config
and the Windows CUDA/DXGI inventory. The normal `gpu-adapters` CLI and background
scanner isolate driver calls in managed child processes with deadlines and bounded
output/workers. Keep native ordinals, exclude DXGI software adapters without
renumbering, and keep inventory admin-only and out of the encoder cache. Never
infer encoding support from a name. Refresh/cancel inventory with detection and
reject results from obsolete generations. The `--native` CLI mode is internal.
On Linux a device index is a DRM render node (`renderNode`: N is
`/dev/dri/renderD128+N`) for QSV and VAAPI, named through `-init_hw_device`
for decoder, filters and encoder alike; VAAPI always names one, since its
encoder takes only uploaded frames. The probe records a `device` diagnostic
when no node is visible and explains ffmpeg's "Permission denied" on one;
tests stand in for another platform
with `detectHardwareOn` and `pipelineOnOS`.
Detection's tone mapping check only asks that ffmpeg ends without an error,
not what the picture looks like. `cmd/tonemapcheck` looks: it puts a chart of
gray patches of known brightness (`tonemap_chart.go`) through every way a
machine can map HDR (`tonemap_check.go`), taking a play's own from
`ffmpegArgs`, and prints how many dark patches survive and the speeds. Read
such frames at the depth the filters leave them: ffmpeg's 10-bit to 8-bit
conversion made VideoToolbox's read up to 2 code values too dark.
Rockchip's MPP (`rkmpp`: jellyfin-ffmpeg's arm64 build, on boards such as
the RK3588) comes last in Linux's auto order and takes no index. MPP
decodes to DRM PRIME frames, `vpp_rkrga` scales them (at most 8 times
smaller in one pass, so the tone mapping check scales 4K to 360p, the
smallest rung) and `tonemap_opencl` maps HDR on the board's Mali GPU.
`hevc_rkmpp` has no Main 10, so these boards convert to H.264. Every GPU
chain is also checked with a 10-bit SDR HEVC input (`gpuTenBit`, stage
`decode-scale-10bit`), since not every RGA takes 10-bit frames; where it
fails, `tenBitOnCPU` keeps such sources off the GPU chain. When MPP
can't start, the probe's diagnostic names the devices it needs
(`/dev/mpp_service`, `/dev/rga`, `/dev/dma_heap`, `/dev/dri`, and
`/dev/mali0` for tone mapping) and Docker's `--security-opt
systempaths=unconfined` and `apparmor=unconfined`, which these boards
need; `deploy/entrypoint.sh` gives the server's user the
groups of those nodes as it does for `/dev/dri`. Admins can choose it too:
the web's Choose an encoder lists Rockchip on Linux where ffmpeg has an
`_rkmpp` encoder (only the arm64 build does), or when it is the saved choice.
Add an encoder to the table in `internal/playback/encoders.go`. A new
family also goes in `hwdevice.Backends`, the one list of preferences that
`transcode.hwaccel`, `probe-transcoder` and `hwdevice.Validate` take, and in
the `hwaccel` enums of `Settings` and `UpdateSettingsInput` in
`internal/api/settings.go` and of `Capabilities` in `internal/playback/hw.go`
(`TestHardwareBackendEnums` fails when one is left out), then the web's
lists in `web/src/lib/transcodingSettings.ts`. Store and
read probes with `probe.Encode` and `probe.Parse`: chapters, the start
time, each video stream's codec tag and Dolby Vision base layer and level,
and each audio stream's commentary and audio-description flags
are kept there for playback but
are `json:"-"`, so the API does not show them.

**Text.** Folder and file names on real servers are often NFD (decomposed
accents). Normalise before comparing names or sending them to TMDB, as
`parser` and `metadata` do.

**Outside services.** Errors from clients that put keys in URLs go through
`httpx.Redact`, replies are read with `httpx.ReadLimited` (which fails rather
than cuts), lookups many callers repeat go through `memo`, and clients that
send API keys refuse redirects to another host (`apiclient.SameHost`).

**Web Push.** A browser's subscription (`push_subscriptions`) belongs to
its person and to the sign-in that made it, and goes with it. Its address
and keys let whoever holds the server's key send to that browser: never
log, return or store elsewhere the address, only its host
(`pushHost`), and keep it and the key out of backups (`internal/backup`).
The sender (`WebPush.Run`) reads each person's new-episodes feed as that
person, their limits applied (`access.WithViewer`), so a push names nothing
the feed in the apps wouldn't; it sends off the request path, one push a
browser a check, and leaves a push service that asked for less or failed
alone, with every browser behind it, rather than trying again at once.
huma leaves out of the OpenAPI document a schema no route uses, so what a
push says is described in `getWebPushKey`'s description.

**Config.** New options go in `internal/config` with a `WATCHMYMEDIA_*`
variable, and in `deploy/config.example.yaml` with a comment. API keys
(TMDB, OpenSubtitles) come from the environment or release `ldflags`, never
the source.

**Install kinds.** `WATCHMYMEDIA_INSTALL` says how the server was installed
(`internal/updates`: `macos-app`, `windows-app`, `docker`, `deb`, `rpm`, else
`binary`). It decides what Check for updates offers, and the web words updates,
restores, folder permissions and GPU setup by it (`UpdateStatus.install` for
admins, `ServerInfo.install` before sign-in). A kind whose file is published
apart from the others (`windows-app`, `deb`, `rpm`) is told about a release
only when the release list has that file for its architecture
(`requiredKey`). `UpdateStatus.install` is an enum, which no app decodes;
`ServerInfo.install` is a plain string because the apps do decode that reply.
The packages keep `config.yaml` outside the data folder
(`WATCHMYMEDIA_CONFIG`): `config.Config.File` is the file `Load` read, and
backups save that one.

**Tests.** Standard `testing` only (no assertion libraries), `t.TempDir()`
and `t.Setenv` for isolation, tests beside the code. Tests that call outside
services are opt-in behind an environment variable, like
`WATCHMYMEDIA_TEST_TURNSTILE` and `WATCHMYMEDIA_TEST_RECAPTCHA`. In `internal/api`, `newTestServer` and
`newTestServerWith` return a `testEnv` of the test's own (server, queries,
an admin-signed-in `client`, bus), so tests call `t.Parallel()`; make
requests with `doJSON`, and keep package globals out of tests. A test that
waits on timers runs in a synctest bubble on an in-memory server
(`startTestEnv` with `httptest.NewTestServer`).

- A cleanup that holds a test's server goes through `sync.OnceFunc`
  (`t.Cleanup(sync.OnceFunc(env.Close))`), which lets go of it once it has
  run. Go keeps every parallel test that has ended, with its cleanups, until
  the package's last test ends, and a server is about 7 MB: the API package
  held 4.6 GB by its end and 15 GB under the race detector, and the race
  job's 16 GB runner was shut down part way with nothing in its log.
  `TestServersOfEndedTestsAreLetGo` checks the two shared helpers. To see
  what a package still holds when its tests end, run it with `-memprofile`
  and read `go tool pprof -sample_index=inuse_space -top -cum`.
- Open a test database with `dbtest.Open(t)` (`internal/db/dbtest`), or
  `dbtest.OpenPath` where the test needs the file's path. Each is a copy of
  one database the test binary migrated as the server does: migrating takes
  about 0.9 s under the race detector against 30 ms without, and calling
  `db.Migrate` per test made `internal/api` three times slower there. `internal/db`'s own tests, which cannot import it,
  use `openTest` and `migrateTo`.
- Read fixtures and golden files through `//go:embed`, not `os.ReadFile`.
  Go's test cache checks the files a test opens by size and modification
  time, and a fresh checkout gives every file a new one, so `internal/api`,
  `internal/plex` and `internal/livetv/guide/xmltv` re-ran on every CI run
  until 2026-11-16 (about 50 s on Windows for `internal/api`). Embedded files
  are checked by content. A test that rewrites its golden files
  (`WMM_UPDATE_GOLDEN=1`) still writes them to `testdata/` for the next
  build to embed; files in `t.TempDir()` are outside the module and don't
  count.
- A test that hands code a descriptor the code closes, as `ReadKeyFD`
  closes the one it inherits, hands it a copy (`dupFD` in
  `internal/config`) and never closes it too. Closed twice, the second
  close finds the number reused: on Windows a runtime thread's event
  was closed, and `internal/config`'s test binary crashed in the
  scheduler (`fatal error: unexpected signal during runtime execution`
  at `runtime.wirep(0x0)`, 2026-12-20). Check the test's own closes.
- Write a script that stands in for ffmpeg or ffprobe with
  `ffexectest.WriteScript` (`internal/ffexec/ffexectest`), not `os.WriteFile`.
  Linux refuses to run a file a process still has open for writing, and a
  process a parallel test starts holds the descriptor for a moment, so a
  script written the plain way failed now and then with "text file busy".
- Don't sleep to wait for goroutines or timers. Use the standard library's
  synctest package for code driven by timers (the watcher's debouncer,
  coalesced scans), or wait on an event or channel; give code that compares
  real file dates an injectable clock (the scanner's `now` and `after`).
- A synctest bubble's clock stands still while a goroutine in it waits for a
  `sync.Mutex`, so whoever holds the lock must not be waiting for time to
  pass. Closing an HTTP response's body while another goroutine reads it does
  that: net/http waits up to 50 ms to drain it, for a lock the read holds.
  `TestRunTimerFinishesRecordingWithoutPollingOrAnotherMutation` hung so for
  19 minutes on CI, now and then (2026-12-30 and 31). End a read from outside
  by canceling its request, as `tunerReader` (`internal/livetv/tuners.go`)
  does, and close the body between reads.
- A synctest bubble's clock moves only while its test runs: a goroutine
  still sleeping when the test returns fails it with "blocked goroutines
  remain". `Manager.Stop` doesn't wait for a stopped playback session's
  folder (a play's start stops its earlier session, and would wait for a
  worker to stop its run), and Windows can refuse the first removal, which
  is tried again 2 s later, so a bubble test in `internal/playback` that
  stops sessions calls `waitRemoved` or `StopAll` before it returns.
  `StopAll` (and `Run` as it returns) waits for every session's runs,
  those stopped before included (`vodState.going`), and then for the
  folders. A test that stops a session whose ffmpeg may still be
  converting, here or on a stand-in machine, registers `t.Cleanup(m.StopAll)`
  after the `t.TempDir`s the runs write into: removing a folder while a run
  still writes into it fails with "directory not empty" (the junction test
  on Linux, 2026-12-11; `TestPlacedPlaysTakeNoSlotsHere` on Windows,
  2026-12-19). And a
  bubble runs its goroutines for real: work the test means to catch still
  running can finish between two of the test's own steps on a busy runner,
  so hold it on a channel, as the scanner's fake prober does with `gate`.
- A test that waits for a background job to end waits as long as the job
  takes, and gives up only a little before go test's `-timeout`
  (`finishes` in `internal/plexsync`): how long it takes depends on the
  runner's load. A preview of 10,000 items takes about a second alone,
  and on CI's Linux runner beside the playback tests' ffmpeg it missed
  the fixed ten seconds it once had (2026-12-20).
- A test that changes something "while" a goroutine it started waits has
  that goroutine say it waits, through a stand-in for what it waits on,
  and never counts on `go` having run it: `startWaiting` in
  `internal/workers/macupdate` stands in for the wait between two looks at
  a lock (`Installer.after`). `TestAStartWaitsForTheLock` saved its change
  right after `go`, and on CI's Linux runner the goroutine first ran after
  it (2026-12-24). To see such a failure on a Mac, build the test binary
  (`go test -c`) and run 200 copies at once with `GOMAXPROCS=1`: that one
  failed 30 runs of 2,000 so, and none of 3,280 with more threads.
- `eventually` in `internal/playback` waits up to `eventuallyLimit` (30 s).
  What it waits for is mostly ffmpeg converting or starting, which took over
  5 s on Windows runners busy with the package's other tests; wait with it,
  not with a loop of your own with a shorter deadline.
- The server offers an adaptive family (`Manager.StartVODLadder`) only when
  this machine's encoder was fast enough: the first segment in a fifth of its
  length with four slots (`ladderPreparationReady`), inside the ladder's
  startup and segment deadlines. On a busy runner under the race detector it
  is not, the server falls back to a single rendition as it should, and a
  test that demanded a family fails
  (`TestAdaptiveVODConcurrentColdSeekAndIndependentStop` on CI, 2026-11-11
  and 2026-11-12). A test that needs a family, or needs one refused, calls
  `Manager.LadderPreparationTook` with the time each rung counts as having
  taken, as `adaptiveManager` in `internal/api/adaptive_test.go` does; the
  rule still decides, on that time and the configured slots
  (`TestAdaptiveVODFamilyNeedsFastPreparation`). The tests that measure the
  real encoder are in `internal/playback`: they skip when refused
  (`startLadderOrSkip`) or slow ffmpeg down on purpose (`slowLadderFFmpeg`).
  A refused family reaches the client as an ordinary reply with no error;
  the reason is the manager's debug line "VOD ladder refused", which the
  adaptive tests print when they fail.
- `internal/auth`'s `TestMain` lowers the Argon2 cost of new hashes; only
  `TestPasswordHashing` uses the real parameters.

**Stalled media.** A playlist or segment whose bytes sit unacknowledged
for 10 s has its connection reset (`resetStalledMedia`,
`internal/stallreset`), so the player asks again at once instead of
waiting out its read timeout (45 s on Android) while its buffer runs down
and Automatic quality steps down. A Google TV Streamer on wired Ethernet
did that on 2026-12-07 with a segment that was already made. The watch
reads the kernel's counters, because a body smaller than the send buffer
leaves the handler at once and stalls after; the response then waits,
after its handler, until the client has acknowledged all of it. It needs
the connection in the request's context (`ConnContext:
stallreset.WithConn` in `cmd/server`; tests set it on their
`httptest` server), and watches nothing without it. Watch only responses
that clients read to the end as fast as they arrive: players stop
reading a direct stream on purpose when their buffer is full, and a
system may pause an offline download in the background, so `/stream` and
`/offline/` are not watched. Tests of a stall dial with a small receive
buffer and read nothing (`stalledClient`); macOS takes about 300 KiB
whatever the buffer is set to, so size the body from the server's send
buffer as the tests do.

**Events.** Clients' event streams subscribe with `Bus.Stream`, filtered to
the user, which closes the channel when the stream falls behind so the
client reconnects and refetches; the server's own loops use `Bus.Subscribe`.

**Checks that end something.** A request's context ends when the client
drops the request, which players do all the time (hls.js aborts loads, a
page is left), and every read on it then fails. A check whose answer stops
or revokes something tells an answer from a read that failed, and decides
nothing on the second: Live TV's access check
(`internal/livetv/sessions.go`, `authorized`) returns false only for an
answer, and an error wrapping `livetv.ErrAccessCheck` otherwise, which
leaves the session playing (503 to the player). Before 2026-12-06 it read
any error as revoked, and a playlist request aborted mid-check ended a
healthy session as "access changed". A read cut short can also come back
as no row, so a "no" found after the context ended counts as a failed read.

## Debugging playback

- Read the log before theorising: `playback session started … mode=` lines
  say what each client got (direct, remux, audio, transcode); match them by
  client address and time. The menu bar app writes
  `~/Library/Logs/WatchMyMedia/server.log` on the machine it runs on.
- A handler that panics logs `request panicked` as an error, with the
  request and the stack (`logPanics`), and net/http's own complaints, such
  as a panic in a workers' route, are errors too (`http.Server.ErrorLog`).
  Up to 3.4.0 both had no level or said INFO: in an older log, look for lines
  that don't start with `time=` (or `{`).
- A play that was slow to start logs `slow playback start` with
  `steps_ms.<step>` for each step: the file lookup and path check, the
  subtitle files beside the video (`sidecars`: from the scanner's index,
  `internal/sidecars`, or a listing of a folder it hasn't seen), encoders,
  preferences, the decision, upload, watch state,
  VOD options, then for a session the storage check, the session, the
  process slot, ffmpeg and the first segment. A Live TV tune logs the
  process slot, tuner, encoders, ffmpeg and first segment. File plays warn
  from 3 s (`playback.SlowStart`); a tune warns from 3 s past the 6 s of
  media it waits for. Quicker starts log the same at debug level. Each step
  runs from the previous mark (`playback.MarkStart`), so a step that waited
  on a busy drive or a lock shows as the long one.
- `reset a stalled media connection` (warning) names a playlist or
  segment whose bytes stopped reaching the player for 10 s, with what the
  kernel said: on Linux the retransmission timeout, zero-window probes and
  the client's receive window (`client_window` 0 is a client that stopped
  taking data), on macOS the same window, the round trip and the bytes
  sent again. The player asks again on a new connection.
- Behind a reverse proxy on the same machine, every client arrives from
  127.0.0.1 unless `network.trusted_proxies` is set, so addresses in the log
  can't tell clients apart there. A trusted proxy must send
  `X-Forwarded-For`: a request from its address without one counts as that
  machine's own (the menu bar app's do), and one whose header doesn't end in
  an address as an unknown, remote client (`netguard`).
- Cast and HLS problems: test with HEVC and E-AC-3 sources, not just the
  fixture's H.264. The `CODECS` written on the master playlist and what the
  TV's Media Source Extensions accept decide whether a cast plays.
- Dolby Vision: ffmpeg writes
  the `dvcC`/`dvvC` record into MP4 and HLS only with `-strict unofficial`,
  so a copy without it loses the Dolby Vision. `probetest.DolbyVisionClip`
  makes a clip with a record (no RPU) for tests; check what a session
  wrote with `ffprobe -show_entries stream=codec_tag_string:stream_side_data`
  on its `init.mp4`.
