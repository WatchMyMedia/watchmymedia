# AGENTS.md

How to work on WatchMyMedia as a coding agent. It covers the whole repository.
The folders with code of their own each have an `AGENTS.md` with more:
[server](server/AGENTS.md), [web](web/AGENTS.md) (the web app and the Cast
receiver), [android](android/AGENTS.md), [apple](apple/AGENTS.md),
[deploy](deploy/AGENTS.md) (packaging, CI support, the fixture) and
[windows](windows/AGENTS.md).
Read the one for the folder you are changing as well as this file. The user's
instructions in the conversation come first; then the nearest `AGENTS.md`; then
this one. Each `CLAUDE.md` imports its folder's `AGENTS.md` for Claude Code;
the root one adds notes on Claude Code's own tools.

The READMEs and `docs/` are for people. The root README says what WatchMyMedia
is, what it runs on and how to install it; `docs/` holds the full install,
admin, build and release instructions ([docs/README.md](docs/README.md) lists
them), and each folder with code has a README of its own. This file does not
repeat them; it says where they are and what an agent must not get wrong.

Where an `AGENTS.private.md` sits beside an `AGENTS.md`, read it too. It holds
the maintainers' rules for releases, the site and the plans, which are kept
outside the public repository, and it comes first where the two differ.

Everything in this repository is public, and the maintainers' plans, design
mockups and design boards are not in it
([CONTRIBUTING.md](CONTRIBUTING.md#what-is-not-here)). Don't name or link
them in a comment or a document, by file name, section or address: say the
reason in the comment itself, in words that stand without the plan.
`make agents-check` fails on a file that names one. Keep out the address of
the maintainers' own servers too, and anything else they keep to themselves.

## What this is

A self-hosted media server and its clients. One Go server (with the React web
app embedded in the binary) scans Movies and TV folders, matches them on TMDB
and streams to:

- the web app, and the Cast receiver built from the same folder (`web/`);
- one Android APK for phones, tablets and Android TV / Google TV (`android/`);
- the iPhone, iPad and Apple TV apps on a shared Swift package (`apple/`);
- the macOS menu bar app (`macos/`), which runs the server or makes the Mac
  a transcoding worker for one.

Releases ship the server for macOS, Linux, Windows and Docker, its Debian,
Ubuntu and Fedora packages, the Mac app, the APK and bundle (Play), and the
iOS app (TestFlight). The people who run
WatchMyMedia are the audience for `CHANGELOG.md`, the README and `docs/`,
except `docs/development.md` and `docs/releasing.md`, which are for the people
who work on the code.

## Layout

| Path | What |
|---|---|
| `server/` | Go module: chi + huma API, SQLite (modernc) through sqlc and goose, ffmpeg orchestration, embedded web UI |
| `web/` | React + Vite web app (`src/`), Cast receiver (`receiver/`) and the TV app (`tv/`, built for Samsung TVs, signed and run on a QN90D, for LG webOS TVs, packaged but not yet run on one, and for Fire TVs on Vega OS, run on Amazon's Virtual Device only) |
| `vega/` | The Vega app that holds the TV app's page in a WebView on a Fire TV; what it does, building it and running it are in [vega/README.md](vega/README.md) |
| `api/` | The OpenAPI documents the native apps generate their clients from. Generated |
| `android/` | Android app; modules and conventions in [android/README.md](android/README.md) |
| `apple/` | iPhone, iPad and Apple TV apps and the `Kit` package; layout and conventions in [apple/README.md](apple/README.md) |
| `windows/` | Native Go/Win32 tray app; built by `make windows-app` (development installer; signing pending) |
| `macos/` | The menu bar app (SwiftPM, Sparkle): a server, or a transcoding worker that joins one; built by `macos/build-app.sh` |
| `deploy/` | Dockerfile and compose files, the Unraid template, the Debian, Ubuntu and Fedora packages (`deploy/linux/`), the fixture library, CI support |
| `brand/export/` | The icons and logos the Mac, Windows, Samsung, LG and Fire TV builds read. Generated; don't edit |
| `docs/` | The reference for people: install, the library, the apps, playback, Live TV, integrations, remote access, accounts and security, development and releasing. Step-by-step setup is on watchmy.media's guide, which the root README and these pages link to. `docs/screenshots/` holds the root README's pictures of the web app, the same four as watchmy.media's home page |
| `Makefile` | `make help` lists every target |

Not source, never commit: `data/` (databases, the fixture library), `bin/`,
`build/`, `dist/` (kept release DMGs and signed Android bundles),
`server/internal/webui/dist/*`, `server/internal/updates/notes/*.md`, `web/dist/`, `web/dist-receiver/`,
`web/dist-tizen/`, `web/dist-webos/`, `web/dist-vega/`, `vega/assets/`,
`vega/build/`, `android/secrets/`,
`android/local.properties`, `.claude/worktrees/`, `server.log`.

## Sources of truth and generated files

Change the source, run the generator, commit both. A hook in
`.claude/settings.json` refuses direct edits to the generated paths.

| Generated | Source | Regenerate | Checked by CI |
|---|---|---|---|
| `server/internal/db/*.sql.go`, `models.go`, `db.go` | `server/internal/db/queries/*.sql`, `server/internal/db/migrations/*.sql` | `make gen-sqlc` (sqlc v1.31.1) | `server` job |
| `api/openapi.json`, `api/openapi-3.0.json`, `web/src/api/openapi.json`, `web/src/api/schema.d.ts` | huma types in `server/internal/api` | `make gen-api` | `contract` job |
| `apple/Kit/Sources/WMMAPI/Generated/` | `api/openapi.json` | `make apple-api` (after `make gen-api`) | `apple` job |
| `android/core/api/src/main/kotlin/media/watchmy/client/core/api/{apis,models,infrastructure}/` | `api/openapi-3.0.json` | `cd android && ./gradlew :core:api:regenerateApi` | **no**: regenerate when Android uses the change |
| `android/gradle/verification-metadata.xml` | the libraries and plugins the Android build downloads | `make android-verify-metadata` | `android` job: a library missing from it fails the build |
| `apple/WatchMyMedia.xcodeproj`, `apple/App/Info.plist`, `apple/TV/Info.plist` (not committed) | `apple/project.yml` | `make apple-gen` | built by the `apple` jobs |
| `server/internal/webui/dist/` (not committed) | `web/` | `make web` | — |
| `web/src/lib/confusables.ts` | Unicode's confusables data, at the version `web/scripts/confusables.mjs` names | `cd web && pnpm gen:confusables` | `web` job: `web/src/lib/lookAlike.test.ts` checks that the version and the source's SHA-256 are the ones the script names, and works out the table's own SHA-256 again |

Two hand-kept mirrors must change together:

- `web/src/cast/protocol.ts`, `android/core/cast` (`CastProtocol`) and
  `apple/Kit/Sources/WMMCast/CastProtocol.swift`: the Cast messages. Changes
  are additive; each side ignores what it does not know.
- Shared wording: the Apple apps word dates, durations, sizes and track labels
  as the Android app does (`WMMModel` helpers in Swift, the same strings in
  Kotlin), so the apps read alike.

## The server and app contract

Apps in people's hands talk to older and newer servers. Every API change has
to keep both working.

- **New reply fields are optional.** Tag them `required:"false"` (see `Casting`
  in `server/internal/api/system.go`). A plain `json:"x"` makes the field
  required in `api/openapi.json`, and the regenerated Swift client then rejects
  every reply from a server older than the field.
- **Changes are additive.** Don't rename or remove fields, enum values or
  routes that a released app reads.
- **`APILevel`** in `server/internal/api/system.go` goes up by one for any
  change the native apps must know about; add the level's meaning to the
  comment above it. Apps gate a new feature on `apiLevel >= N` and keep their
  minimum level where it is, unless the user decides otherwise.
- **After any API change**, run `make gen-api`, then `make apple-api` and
  `make apple-test`, before pushing. CI's apple job only runs when `api/`
  changes, so a broken Swift client otherwise shows up late. Regenerate
  Android's client when the Android app uses the change.
- **Migrations** are new numbered goose files in
  `server/internal/db/migrations/` with an Up and a Down. Never edit a
  migration that has shipped. When a migration moves data, test it in
  `server/internal/db/migrations_test.go`. Pull requests open at the same
  time can take the same number in files of different names, which git
  merges without a conflict; the server then won't start. goose also won't
  apply a lower number after a higher one has run, so the one that merges
  second takes the next number and ships in the same release as the other
  or after it (00059 and 00060 on 2026-12-07).

## How work goes

1. **Read first**: this file and the folder's `AGENTS.md` and README.
2. **One PR per change and platform**, on a branch named `taimoorq/<kebab-name>`.
   A batch of fixes, such as a review's findings, is one change: put it in
   one PR with a commit per fix, not one PR each, since every PR runs the CI
   jobs for what it touches (the Apple jobs take 10–30 minutes each and the
   Windows jobs 5–10, plus any wait for a macOS runner). Split only when a
   fix needs a different reviewer, could hold the rest back, or is on
   another platform. Small direct commits to `main` have also been normal;
   ask when unsure whether the user wants a PR. Bring a branch up to date by
   merging `origin/main` into it, and only when it needs to be
   ([Pushing to a pull request](#pushing-to-a-pull-request)).
3. **Validate by what changed** (next section), and say plainly what was not
   checked, such as real devices or a Chromecast.
4. **Update the docs in the same change**: the page in `docs/` or the folder
   README when a command or behaviour changes (the root README only when what
   WatchMyMedia supports or how it installs changes), this
   file or a folder `AGENTS.md` when a rule, path or command it names changes
   (`make agents-check` finds paths and targets that no longer exist).
   `CHANGELOG.md` is written for a release in its own PR
   (`taimoorq/changelog-X.Y.Z`).

### Parallel sessions and the shared checkout

Several agent sessions use this repository at once.

- Do multi-step work in a git worktree under `.claude/worktrees/<name>`. A new
  worktree needs `android/local.properties` copied from the main checkout to
  build Android.
- The main checkout's branch can be switched by another session mid-task. Run
  `git branch --show-current` before every commit, and commit to your branch
  early.
- Stage only your own files, by path. `git status` shows other sessions' work
  (for example a modified `android/gradle.properties`): leave it alone.
- Ports 27587 and 27588 and the default emulators and simulators are usually
  in use. Give throwaway servers, emulators and simulators their own port or
  name, and delete them afterwards (see Test environments).

### Pushing to a pull request

Every push to an open pull request runs every CI job the pull request touches
from the start, and cancels the run before it. From 1 to 24 December 2026 the
first runs of all pull requests took about 9,400 job-minutes and the runs for
later pushes about 17,300; 3,150 of the minutes were in jobs a newer push cut
short, which gave no result, 1,360 of them on GitHub's Macs, of which every
pull request and release share five. In those days 137 jobs waited a quarter
of an hour for a Mac and got none. So:

- **Open a pull request as a draft, and mark it ready when it is done.**
  `gh pr create --draft`, then `gh pr ready <n>` once the work and its
  review's fixes are in. While it is a draft the jobs on GitHub's Macs and
  Windows machines and Android's wait, and the Linux jobs run at each push.
  Marking it ready starts one run with everything the change needs, and a
  pull request merges only after that run has passed: GitHub refuses to
  merge a draft. To try a draft on one platform meanwhile, start a manual
  run that names it:
  `gh workflow run ci.yml --ref <branch> -f only=windows` (the names are
  `deploy/ci/changes.py`'s areas: `windows`, `apple`, `apple-tv`, `android`,
  `macos-app` and the rest; several with spaces between). A pull request
  that needs no long job, such as a change to guidance alone, can be opened
  ready.
- **Push a batch at once, not commit by commit.** Commit as you go, run the
  checks for what changed on this machine first (Validation), and push when
  the batch is done: all of a review's fixes together, and a reworded comment
  or message with the next real change, not by itself.
- **Look at what the push will run**: `python3 -I deploy/ci/changes.py`. A
  job it says runs "once the pull request is ready" waits while it is a
  draft. A job it says "runs its short check" leaves out its longest steps
  (Validation says which, and for what). One more file can undo that: a
  regenerated Swift client (`apple/Kit/Sources/WMMAPI/`) with any other
  Apple file runs both apps' builds and the Apple TV remote tests, about 80
  minutes of Macs for each push; `server/cmd/server/` or
  `server/internal/config/` with a file of `deploy/linux/` runs the Linux
  packages' thirteen jobs, not three; any change under `server/` runs two
  Windows jobs, and four when it touches what the Windows app installs and
  starts.
- **Merge `origin/main` into the branch only when it is needed**: a conflict,
  the same code changed on `main` (the Apple rule under Validation), or the
  branch below it in a chain. Not to keep a branch current: 36 such pushes
  cost 2,050 job-minutes.
- **Use CI as the test bench only for what this machine can't run.** From a
  Mac that is the Windows jobs; the Go tests, the web's, Android's, the Apple
  apps' and the Mac app's run here first. A branch that has to try Windows
  many times keeps to Windows files, so each try runs the Windows jobs and
  nothing else.
- **Read a failure, then re-run only the failed jobs**
  (`gh run rerun <run> --failed`). A test that passes the second time on the
  same code fails now and then: say so in the pull request, so it gets fixed.

`python3 -I deploy/ci/usage.py <first day> <last day>` prints where CI's time
went between two days, the figures above among them: job-minutes by job and
by what started the run, the runs for later pushes and what each push was,
the work in cancelled runs, why the long jobs ran, `main`, the re-runs with
the jobs that failed and then passed on the same code, the jobs GitHub found
no machine for, and each release. Run it for the same number of days before
and after a change to the workflows or to these rules, to see what the
change did. It only reads, through `gh api` (some 2,500 requests for a
month); `--save` keeps what it fetched and `--read` prints from that file.

### Commits and pull requests

- Subject: imperative, sentence case, no prefix or trailing period, and named
  for what changes for people: "Jump to any letter in the A–Z bar, not just
  this page's", "Keep the new reply fields optional and regenerate the Swift
  client".
- Body: what was wrong and how it was found (numbers, dates, the device or
  log), then what changes and why, in plain prose or short bullets.
- PR body: `## What changes` and `## Testing`. The
  Testing section lists what ran (test counts, emulator or simulator, server
  build, network cap) and ends with what was not checked.
- No `Co-Authored-By` trailer or other attribution in commits or PR bodies,
  even though some old commits have one.
- `main` requires no checks, so `gh pr merge --auto` merges at once rather
  than waiting for CI. Merge only after the PR's checks have finished.
- A stacked PR (one whose base is another PR's branch) merges into that
  branch, not `main`, even after the base PR has merged. Its work then never
  reaches `main`. Before merging a stacked PR,
  check that its base PR is still open, or retarget it with
  `gh pr edit <n> --base main`. Push nothing to a PR's branch after asking
  for it to be merged.
- PRs against `main` that build on each other's branches stay one line in
  merge order: bring each one up to date by merging the branch below it, not
  `origin/main` on its own. When each merged `main` separately, the next PR up
  had two merge bases (`git merge-base --all`) once the one below merged, and
  GitHub reported conflicts that git resolved cleanly. Before asking for a chain to be merged, run a `git merge-tree
  --write-tree` simulation of the merge order and check for one merge base at
  each step.

## Validation

Run the checks for the surfaces you touched before handing work back. CI
(`.github/workflows/ci.yml`) runs the same ones on GitHub-hosted runners,
and only those: the repository is public, so anyone's pull request runs
here, and no workflow may name a self-hosted runner or pick one at run time
(`deploy/ci/security_test.py` checks).
Each job runs only when what it builds or tests changed.
`deploy/ci/changes.py` holds the rules, and the `changes` job runs it: the
server jobs for `server/` (the Windows app's for part of it, below), the web's for `web/` except the TV app,
the `samsung`, `lg` and `vega` jobs' for that app (`web/tv/`, its Vite configs,
`deploy/samsung/`, `deploy/lg/` and `deploy/vega/`) and what it shares with the web app (`web/src/lib/`,
`web/src/api/`, the dependencies and configs), Android's for `android/` and
`api/`, each Apple app's for its own folders and the Kit, the Linux package
jobs for `deploy/linux/` and the server's start-up and configuration, the
`macos-app` job for `macos/` and the server's worker files its tests
read (`server/internal/workers/testdata/` and
`server/internal/workers/macupdate/testdata/`). Seven rules keep long jobs from running for nothing (45% of the job time in the
60 runs of 17 to 19 November 2026 went to them):

- A change to a job in `ci.yml` runs that job, not the others, and a comment
  runs none. Only a change to what every job shares (the triggers, the
  permissions, the concurrency group) or a manual run that names no area
  runs everything.
- `AGENTS.md`, `CLAUDE.md` and `README.md` start no build, wherever they are.
- The Apple apps compile the Swift client committed in the Kit, not `api/`:
  an API change runs the check that the client is current (a step of the
  `apple` job), and the apps build only when the client or their own code
  changed. The scripts only a release or a person runs (`version.sh`,
  `generate.sh`, `live-tv-fixture.py`) don't start them either.
- On `main`, pull requests' merges do not build the Apple apps again:
  each pull request's run just did, and the repeat was a fifth of all job
  time. They build there only when their Swift package pins
  (`apple/project.yml`, the Kit's `Package.swift` and `Package.resolved`)
  or their own job changed, which is when `main` has a cache to save. So
  a merge that breaks an Apple app only when combined with another shows
  on the next Apple pull request, not on `main`: when two open pull
  requests touch the same Apple code, update the second from `main` before
  merging it. The script knows a pull request's merge by GitHub's merge
  commit; a squash merge, a commit pushed straight to `main` and a merge
  made by hand all build the apps, since no run has, and so does any of
  them among the merges a run on `main` covers.
- The Mac updater's tests (`server/internal/workers/macupdate`) are a step
  of the `server-macos` job that runs only when that folder or
  `server/internal/workers/floor/`, the one package of the server its code
  imports, changed. They attach real disk images, which takes minutes of a
  Mac and which macOS's own services can hold up, and almost any server
  change used to run them again. The job still vets them, and the package's
  tests that need no Mac run in the `server` job. So after changing
  something else the updater relies on (the Go version, Go's x/sys module),
  run `go test ./internal/workers/macupdate` on a Mac or start CI by hand,
  which runs everything. `changes_test.py` fails when the updater's code
  imports a package of the server the rule doesn't name.
- On a pull request, three jobs run a short check when everything that
  started them is on the job's short list (`SHORT` in `changes.py`). The
  script prints "runs its short check", and `main`, a manual run and a
  change to the job itself always run in full:
  - **The generated Swift client alone** (`apple/Kit/Sources/WMMAPI/`, as
    an API change regenerates it): `apple` leaves out its Release build,
    and `apple-tv` runs one job, not two, which builds the app and its
    tests and runs the Kit's tests on tvOS with no remote UI tests and no
    Release build. A new client can break the Kit and the apps compiling
    and the Kit's tests; the remote tests run the app on its fakes. Any
    other Apple file with it runs everything. Before, each push of a server
    pull request that added one field spent 83 minutes of Macs.
  - **How the server starts alone** (`server/cmd/server/`,
    `server/internal/config/`, with nothing of `deploy/linux/` or what it
    packs): the packages are built in full and installed on `debian:13`
    and `fedora:45` on amd64, one `.deb` and one `.rpm`, not on six
    releases for two processors.
  - **`api/` alone, for Android**: the unit tests and the debug build,
    which compile the client generated from the new API, without lint, the
    coverage report and the release build.

  What this gives up shows on `main` after the merge for the Linux
  installs and Android, and on the next Apple pull request for a remote
  test or a Release build that only the new client breaks. When a change
  on a short list is risky in the way the left-out steps check (a config
  default the service needs on one release, a generated type the TV app's
  screens read), start CI by hand for the branch, which runs everything.
- On a pull request the Windows app's jobs (`windows-app`,
  `windows-update`) run for the Windows files and the parts of the server
  they install and start, not for any server change: what it is built with
  (`go.mod`, `go.sum`), how it starts and runs as a service
  (`server/cmd/server/`, `config`, `tcptable`), the worker and how it and
  the server are updated and replaced (`workers`, `updates`, `replace`),
  what the hardware check and the service's tests ask it (`hwdevice`,
  `shares`, `winpath`), and every `_windows.go` file. `windows-server` and
  `windows-live-tv` still run for any server change and test its code on
  Windows. On `main` the app's jobs run for any server change, so an
  install that code outside the list breaks shows after the merge. The
  `web` job, which they install, no longer runs for a server change that
  starts neither. `changes_test.py` holds the list to every file Go builds
  for Windows alone and to what the service's start-up code imports; when
  the app's scripts come to rely on another part of the server, name it in
  the `windows-app` area.

While a pull request is a draft, the jobs on a Mac or on Windows and
Android's do not start: every job of `apple`, `apple-tv`, `macos-app`,
`server-macos`, the four Windows jobs and `android`. `changes.py` answers
"waits for the pull request to be ready" for their areas (`HELD`), and
`server-macos`, whose area the Linux `server` job shares, reads the draft
answer itself. The other Linux jobs run as ever, short checks included.
Marking the pull request ready (`ready_for_review` is one of the workflow's
triggers) starts a run with everything; turning it back into a draft starts
none. A run is told what the pull request was when its event happened, so
one told "draft" asks GitHub what it is now before it holds anything back:
a push and `gh pr ready` seconds apart start two runs, and the push's can be
the one that stays. A new job on a Mac or on Windows has its area added to `HELD`, which
`changes_test.py` holds to the machine each job runs on.

A manual run takes the areas to run in its `only` input and runs those
alone, with what they need (`windows` brings the Windows app's jobs and the
web build they install); with none it runs everything, as before. A name
that is no area fails the `changes` job and says which names there are.

A run on `main` is never cancelled. A newer push to a pull request cancels
its older run, but a run on `main` is the only one that saves the caches and
that checks a merge beside the others, and from 1 to 24 December 2026 the
next merge cancelled 68 of 216 of them, 58 with jobs cut short that no later
run ran again. So a second merge waits for the run that is going, and a
third replaces the one waiting. The `changes` job makes up for the merges
whose runs never started: on `main` it measures from the commit of the last
run that finished, not from the commit before the push, and prints which.
Merging three pull requests in a row therefore costs two runs, the second
covering the last two, and the second starts when the first ends. A manual
run is in a group of its own.

The `scripts` job is the exception: it takes seconds, its tests read files
across the repository, and it runs for every change. When a new job or input
is added, name what it is built from in `changes.py`;
`deploy/ci/changes_test.py` checks that every job waits for an area, that
every name there is a file or folder that exists, and that every script
under `apple/scripts/` either starts a job or is listed as one CI doesn't
run. `python3 -I deploy/ci/changes.py` prints what a pull request from the
current branch would run, and why; each run's summary page shows the same.
The `server` job runs every Go test, the lint and the
generated-code check on Linux; `server-macos` tests only the packages with
macOS code of their own (`deploy/ci/security_test.py` checks that every
package with a `_darwin.go` file is among them, the Mac updater's in its own
step), since GitHub's macOS runners are the scarce ones. The Go jobs restore Go's build and test caches from the newest
push to `main`, so a PR reruns only the Go packages it changes and those that
depend on them. Only `main` saves those caches, and `main` and manual runs run
every test again (`go clean -testcache`). Pass `-count` to a `go test` that
pull requests run only when repeating is the point: any `-count` turns the
cache off. The Windows qualifications had `-count=1` and re-ran for about six
minutes on pull requests that changed nothing they test; they now run without
it (`security_test.py` checks). Tests read their `testdata/` through
`//go:embed` for the same reason ([server/AGENTS.md](server/AGENTS.md)). A change to the pinned ffmpeg starts
from an empty cache, since Go can't see the ffmpeg its tests run. The
`android` job's Gradle caches, kept by Gradle's setup-gradle action, work the
same way: restored everywhere, saved only by `main`. Its configuration cache
is encrypted with `GRADLE_ENCRYPTION_KEY`, the only secret `ci.yml` may read
(`security_test.py` checks); without it, as on fork PRs, that cache is skipped.

GitHub keeps 10 GB of caches for the repository and, past that, removes
whatever was read longest ago. On 2026-12-24 one set of `main`'s caches
filled it, so each merge pushed out caches that nothing saves again until
their pins change: the Swift packages were missing in 16 of 24 Apple jobs.
Five rules keep the total near one set (`security_test.py` checks each):

- A Go job's cache holds its build cache alone. The modules are one cache
  for every Go job on a system, saved by the job that needs the most of
  them (`server`, `server-macos`, `windows-server`) when `go.sum` or
  `ci.yml` changed.
- A job on `main` removes the cache its new one replaces
  (`deploy/ci/drop-replaced-caches.sh`). That needs `actions: write`, which
  only those jobs ask for and only that step uses; a fork's pull request
  gets a read-only token whatever a job asks.
- `contract` reads the `server` job's cache and saves none.
- Docker's layers are saved by `main` only, like every other cache.
- The `gradle-caches` job, after `android`, removes Gradle's caches that
  `main`'s newest set no longer uses
  (`deploy/ci/drop-replaced-gradle-caches.sh`). setup-gradle saves a new
  cache for each part of Gradle's home that changed (the dependencies, the
  transforms, the build cache and so on) and leaves the one it replaces:
  three Android runs on `main` left 5 GB where one set is 1.7 GB. The job
  restores the newest home entry alone (10 MB), which names the caches in
  use, by the three paths setup-gradle saves it with. On a pull request it
  only says what it would remove. If an update of setup-gradle changes
  those paths or how it names its caches, the job warns and removes
  nothing: read its log on that update's pull request before merging.

A new cache follows them: saved by `main` only, small, and removed when it
is replaced. `gh cache list` shows each cache and its size. The `server`
job's build cache is the largest, about 1.7 GB when measured on 2026-12-24:
about 0.6 GB is one commit built for three systems, and the rest is what Go
keeps of earlier commits for five days.

| Changed | Run |
|---|---|
| Go code | `cd server && go vet ./... && go test ./...`; `make lint` for golangci-lint |
| SQL queries or migrations | `make gen-sqlc`, the tests, and the query plan without statistics ([server/AGENTS.md](server/AGENTS.md)) |
| History, statistics, home, browse, search or recording-list queries | `make bench` |
| API types | `make gen-api`, `make apple-api`, `make apple-test`, `cd web && pnpm typecheck`; Android's client if used |
| Web app | `cd web && pnpm lint && pnpm typecheck && pnpm test && pnpm build` (these cover the Samsung TV app too; CI's `web` job runs the `:web` scripts, which leave it out) |
| TV app (`web/tv/`, `deploy/samsung/`, `deploy/lg/`, `deploy/vega/`), or the `web/src/lib/` and `web/src/api/` code it imports | `cd web && pnpm lint:tv && pnpm test:tv && pnpm build:tizen && pnpm check:tizen && pnpm build:webos && pnpm check:webos && pnpm build:vega && pnpm check:vega` (each build checks the types first), `pnpm package:webos` with LG's `ares-package` installed, and `python3 -I -m unittest discover -s deploy/samsung -p '*_test.py'` and the same for `deploy/lg` and `deploy/vega` |
| The Fire TV app's shell (`vega/`), on a machine with Amazon's Vega SDK | `cd vega && npm ci && npm run typecheck`, then `pnpm package:vega` in `web/`, and the app on the Virtual Device ([vega/README.md](vega/README.md)). CI has no Vega CLI: it checks the page, the manifest and the icon only |
| Cast receiver | the web checks plus `cd web && pnpm build:receiver` |
| Android | `cd android && ./gradlew testDebugUnitTest lintDebug` (CI adds `coverageReport`, `assembleDebug` and an unsigned `:app:assembleRelease` without `lintVitalRelease`) |
| Apple Kit | `make apple-test` |
| iPhone or iPad app, or UIKit | `make apple-test-sim` |
| Apple TV app | `make apple-tv-test-sim` |
| Mac menu bar app (`macos/`) | `cd macos && swift build && swift test --disable-keychain`, then `macos/build-app.sh` for the app bundle (needs `make build` and the pinned ffmpeg) |
| Release scripts or `release.yml` | `python3 -I -m unittest discover -s deploy/release -p '*_test.py'` and `python3 -I -m unittest discover -s deploy/ci -p '*_test.py'` |
| `AGENTS.md`, `CLAUDE.md`, or paths and targets they name | `make agents-check` |
| Dockerfile | `make docker` |
| Linux packages (`deploy/linux/`), `deploy/config.example.yaml`, or how the server starts and finds its folders, config and ffmpeg | `python3 -I -m unittest discover -s deploy/linux -p '*_test.py'`, then `make linux-smoke-packages` and `make linux-packages-smoke` ([deploy/AGENTS.md](deploy/AGENTS.md)) |
| What a release attaches for Linux (`deploy/linux/release.sh`, `deploy/linux/repository.sh`, the `packages` job) | the same unittest on Linux with `rpm`, `apt-utils` and `createrepo-c` installed, where it does not skip the release tests ([deploy/AGENTS.md](deploy/AGENTS.md)) |
| A screen or flow | run it: the web app in a browser, the apps on an emulator or simulator, on the fakes and against a fixture server |

Gaps the usual checks miss:

- The fixture library is all H.264 with made-up, unmatched titles, and has no
  artwork; the fakes have no posters and only a few fictional backdrops
  (`-Pfakes=true` builds). Test playback and Cast changes with an HEVC or
  E-AC-3 file too, and layout with real images where it matters.
- Emulators and simulators are not devices. Say which device checks (Cast,
  AirPlay, PiP, HDR, a real TV remote) are still to do.

## Test environments

- **Fixture server**: `make fixture` once, then `make fixture-serve` (port
  27588; accounts at the top of `deploy/fixture/fixture.sh`). From an Android
  emulator it is `10.0.2.2:27588`, from an iOS simulator `localhost:27588`.
- **Throwaway servers**: copy `data/fixture/watchmymedia.db` with
  `sqlite3 … ".backup …"` into a scratch folder, give the copy its own
  `server.id` and `server.name` in `settings` (copies of one database count as
  one server to the apps), and run on your own port with
  `WATCHMYMEDIA_DATA_DIR`, `WATCHMYMEDIA_PORT`, `WATCHMYMEDIA_HOST=127.0.0.1`
  and `WATCHMYMEDIA_DISCOVERY=false`. An empty data folder gives a server
  that still needs setup.
- **Titles written into a scratch database**: the fixture's titles are
  unmatched, so a check that needs matched ones (search, a movie's page) can
  insert `libraries`, `movies`, `shows`, `episodes` and `media_files` rows
  with `sqlite3`. Rows with no files behind them are marked missing by the
  next scan: at startup, on the schedule, or within a minute when the folder
  watcher finds a library folder it doesn't watch yet (as for a drive just
  mounted). Point those libraries at a folder that doesn't exist: a scan of
  an unreachable library folder is skipped and leaves its files alone.
- **Fakes**: every client runs without a server on its fakes (`-Pfakes=true`
  on Android, `-fakes` on Apple), with a fictional library.
- **Slow links**: `dnctl` needs sudo and `adb emu network speed` does not
  throttle current emulators. Put a small rate-limited TCP proxy in front of a
  throwaway server and point the client at the proxy.
- **Dev servers**: `make dev` (Go with hot reload, :27587) and `make web-dev`
  (Vite, :5173). The launch configurations in `.claude/launch.json` start the
  web app, the receiver and fixture or scratch servers.

## Authority

Being able to run something is not permission to. These need the user's
explicit go-ahead in the current conversation, every time:

- **Releases**: `make release-tag`, `deploy/release/tag.sh`, pushing any `v*`
  tag (it starts `release.yml`, which builds, signs and uploads the server
  and every app that changed since the release before), starting
  `release.yml` by hand (`gh workflow run release.yml`, which builds and
  uploads the apps it names for a tag), creating or editing a GitHub
  release, `make apple-upload`.
- **Signing as the company**: running CI with "Also sign and verify a Windows
  installer" (it signs as Eldwick Software LLC), and changing the Azure
  Artifact Signing account, profile, its Entra app or the `windows-signing`
  environment. The same goes for the key that signs the Linux packages:
  the `LINUX_PACKAGE_SIGNING_KEY` secret, the subkey id `release.yml` names,
  and `deploy/linux/repository-key.asc`, which every install trusts.
- **Production deploys**: `pnpm deploy:receiver` (the Cast receiver on
  cast.watchmy.media, which every cast loads) and any other `wrangler deploy`.
- **Shared branches and settings**: pushing to `main`, merging pull requests,
  force-pushing, changing repository secrets or variables (`gh secret set`).
- **Real devices and servers on the user's network**: casting to or launching
  anything on the TVs and speakers in the house, and signing in to the user's
  own servers (the hosted instance, or the server on the LAN that discovery
  finds) from tests, emulators or simulators. Use fixture and throwaway
  servers instead, and don't pick the real server or a real TV in a chooser.
- **Store consoles**: Play Console and App Store Connect. Declarations, legal
  agreements, pricing, privacy answers and API keys are the user's to do.
- **Destructive local commands**: `make clean` and `make release` delete
  `dist/`, which keeps the release DMGs and the signed Android bundles. Don't
  delete other sessions' worktrees, emulators, simulators or servers.

Never, even when asked in passing:

- read, print or copy the contents of `android/secrets/`, `.env` files,
  `*.p8`, `*.p12`, `*.cer` or keystores into the conversation, a commit or a
  log (build commands may source them, as the signed-build recipe in
  [docs/releasing.md](docs/releasing.md) does);
- commit signing files, keys, databases, logs or anything under `data/`;
- put real people's names, library contents or server addresses in fixtures,
  tests or screenshots meant for the repo (the fixture and the fakes are
  fictional on purpose). The README's screenshots are the one kind of
  library picture allowed: they show only titles in the US public domain,
  named in the credits under them, with the server's address and name and
  the user's name replaced before capture.

## Known unknowns

- The `ios` release job needs an App Store Connect API key with an Admin role
  in the repository secrets; until the user sets one it builds for the
  simulator only. Android release builds from CI are unsigned until the
  `release` environment has the `ANDROID_KEYSTORE_*` secrets, and the release
  then gets no APK; signed bundles are built locally ([android/AGENTS.md](android/AGENTS.md)).
