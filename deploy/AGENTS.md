# deploy/AGENTS.md

Packaging, CI support and the test library. Read the root
[AGENTS.md](../AGENTS.md) first; [docs/install.md](../docs/install.md) is the
human instructions. Where `AGENTS.private.md` sits beside this file, read it too:
it covers releases, the downloads Worker and the CI runners.

## Layout

| Path | What |
|---|---|
| `Dockerfile`, `entrypoint.sh`, `docker-compose*.yml`, `Caddyfile`, `swag/` | The image (built from source; see `../.dockerignore`) and example setups behind proxies. The image's ffmpeg is jellyfin-ffmpeg from Jellyfin's apt repository, which carries the Intel, AMD and Vulkan user-mode drivers; the entrypoint runs the server as `PUID`/`PGID` in the groups that own `/dev/dri`, and on a Rockchip board `/dev/mpp_service`, `/dev/rga`, `/dev/dma_heap/*` and `/dev/mali0`. A command that is one of the program's own (`worker`, `version` and the rest in `server/cmd/server/main.go`) runs as `watchmymedia <command>`, as a Kubernetes manifest's `args: ["worker"]` gives it, and any other runs as it is: add a new command to the entrypoint's list too (`ci/entrypoint_test.py`). `ci/docker-smoke.sh` starts a worker from the image beside a server and waits for its health check, which the worker answers on the same loopback port once it has joined |
| `unraid/` | The Unraid Docker template (`watchmymedia.xml`), the templates repository's profile and README (`templates-README.md`, which the listing on Community Applications shows), their test, and `mirror.sh`, which assembles the public `WatchMyMedia/unraid-templates` repository Community Applications reads; [its README](unraid/README.md) has the hand install, the test list for an Unraid server and the submission checklist |
| `ci/changes.py` | Which CI jobs a change runs: what each job is built from, and the rules (a change to a job in `ci.yml` runs that job alone; guidance files start no build; on `main`, a pull request's merge does not build the Apple apps again). CI's `changes` job runs it; `python3 -I deploy/ci/changes.py` prints what the current branch would run (`changes_test.py` tests it) |
| `ci/baseline_profile.py` | Fails when the Android app's committed baseline and startup profiles have many rules for app classes that are gone (CI's `android` job runs it; `baseline_profile_test.py` tests it) |
| `ci/docker-smoke.sh` | Checks a built image without a GPU: ffmpeg's hardware encoders and filters, the entrypoint's device groups, `--group-add` and `UMASK`, and that the server comes up healthy (`make docker-smoke`; CI's `docker` job runs it) |
| `config.example.yaml` | Every server option, commented; update it with any new option |
| `workers/` | Examples of what starts a transcoding worker (Kubernetes with a device plugin or `/dev/dri`, `docker run`'s settings, Compose, the Linux package's `worker.env`), with `192.0.2.10` and the version `X.Y.Z`, and a placeholder key in those that start workers sharing one (Kubernetes, Compose); `docker run`'s and the Linux package's have none, since that machine asks to join. Generated from the server's templates (`server/internal/workers/startup`), which also write the file the admin's Add a worker gives: change the templates, then `make worker-examples`; `TestExamplesAreCurrent` fails while they differ. No CI job is started by this folder alone |
| `release/` | `tag.sh` (`make release-tag`), `notes.sh` (a version's CHANGELOG section), `embed-notes.sh` (puts that section where the server embeds it, `server/internal/updates/notes/`, for `getUpdateStatus`' `currentNotes`: every build of the server runs it first, the Makefile's, `deploy/Dockerfile`, `linux/packages.mk` and `windows/build.sh`, so a new way to build the server runs it too; a missing section is a warning, a section it can't read stops the build; `embed_notes_test.py`, and `windows-app` in CI runs it in a Windows checkout) and `floor.sh`, which fails a tag before the oldest version transcoding workers move to (`server/internal/workers/testdata/worker-floor.txt`; `tag.sh` and `release.yml`'s `check` job run it), with `version_test.py` for `apple/scripts/version.sh` |
| `fixture/fixture.sh` | The synthetic test library and its test accounts |
| `fixture/golden-replies.sh` | Captures a server's replies on a copy of the fixture for the Android contract tests (`android/core/data/src/test/resources/golden/`) |
| `fixture/streaming.py`, `fixture/streaming.md` | Owned fictional file/Live TV concurrency and bandwidth-change harness (`make streaming-check`); model timings and decoded sample frames are separate from native-device evidence |
| `fixture/adaptive_caf.py` | Visible local CAF qualification page for A2: drives the development receiver through CAF's public player API against a verified loopback fixture, shapes the aggregate rate, corrupts only an offered VOD family's encoded samples and writes token-free evidence ([fixture/streaming.md](fixture/streaming.md)) |
| `fixture/capacity.py` | How many people a machine can serve, with 1080p and 4K HDR media and a web-like player model: `owned` builds and runs a loopback server of its own and deletes it after; `server` drives a server named with `--confirm-host`, signs in by pairing code, keeps other plays anonymous and stops when one of them stalls ([fixture/streaming.md](fixture/streaming.md#capacity-with-real-weight-media)) |
| `fixture/link_proxy.py` | Loopback-only rate-limited TCP proxy for native client link-change checks against a verified disposable fixture; accepts rate changes on stdin |
| `fixture/ladder_ios.py`, `fixture/live_ladder_ios.py`, `fixture/ladder_ios_player.swift`, `fixture/ladder_ios_info.plist` | Optional visible iOS simulator A0 VOD/A1 Live TV ladder checks; builds an ad hoc app, creates and deletes its own simulator and fictional fixture, and writes token-free bitrate/progress evidence |
| `samsung/` | Isolated synthetic QN90D fixture and prepared package helper; current status and commands in [the TV app's README](../web/tv/README.md). `bundle.py` fails a built TV app that the Chromium 85 of 2022 TVs can't load (`pnpm check:tizen`; CI's `samsung` job runs it, `bundle_test.py` tests it) |
| `lg/` | The LG TV app's bundle check (`bundle.py`, `pnpm check:webos`: Samsung's checks at webOS 24's Chromium 108, then `appinfo.json` and the icon sizes) and packaging (`package.py`, `pnpm package:webos`: LG's `ares-package --check`, the unsigned `.ipk` in `build/lg/`, read back with `--info`); CI's `lg` job and the release's `tv` job run both, the `scripts` job their tests |
| `vega/` | The Fire TV app's bundle check for Vega OS (`bundle.py`, `pnpm check:vega`: Samsung's checks at Chromium 130, then the shell's `manifest.toml` and the icon) and packaging (`package.py`, `pnpm package:vega`: puts the page in `../vega/`, builds it with Amazon's Vega CLI and writes the `.vpkg` files in `build/vega/`, [vega/README.md](../vega/README.md)); CI's `vega` job runs the check, the `scripts` job the tests of both. No runner has the Vega CLI, so packaging is a step on a maintainer's Mac |
| `arr/compose.yaml` | A throwaway Radarr and Sonarr, pinned, for testing the integrations |
| `arr/seerr.compose.yaml`, `arr/seerr-setup.sh` | A throwaway Seerr and the Jellyfin it needs, pinned, and the script that finishes their setup and prints Seerr's API key; `go test ./internal/integrations/seerr -run Live` runs against it |
| `windows/fetch-winsparkle.sh` | The pinned official Windows updater DLL and licence files |
| `macos/fetch-ffmpeg.sh` | The pinned jellyfin-ffmpeg builds the releases and CI use, with checksums |
| `linux/nfpm.yaml`, `linux/build.py`, `linux/fetch-nfpm.sh`, `linux/packages.mk` | The Debian, Ubuntu and Fedora packages (`make linux-packages`): the server's (`watchmymedia`) and the transcoding worker's on its own (`watchmymedia-worker`), from one nfpm file for both packages, the `.deb` and the `.rpm`, amd64 and arm64; `build.py` writes what differs per package (its name for `@PACKAGE@`, the blocks marked for the other package left out, the `/usr/bin` wrapper's `deb` or `rpm`, the commented-out `config.yaml`, the repository's key; `--package` builds one) and runs the nfpm that `fetch-nfpm.sh` pins by version and checksum; `packages.mk` holds the make targets, which the root `Makefile` includes |
| `linux/repository-key.asc` | The public half of the OpenPGP key that signs the `.rpm` files and the apt and dnf repositories. Every package carries it. Its secret parts are the user's and are never in the repository |
| `linux/watchmymedia.service`, `linux/watchmymedia-worker.service`, `linux/worker.env`, `linux/watchmymedia.sh`, `linux/sysusers.conf`, `linux/scripts/`, `linux/firewalld.xml`, `linux/ufw.profile`, `linux/watchmymedia.sources`, `linux/watchmymedia.repo` | What the packages install: the systemd service, the transcoding worker's service and its settings file (`/etc/<package>/worker.env`, every line commented out), the wrapper that sets the folders, the package's user, the install, update and remove scripts (one set for dpkg and rpm, and for both packages), the firewall definitions, and the apt and dnf repository entries. The worker's service, `sysusers.conf`, the scripts and the apt entry (whose `Signed-By` names the key's fingerprints) are templates `build.py` fills in for each package |
| `linux/watchmymedia-worker-update.path`, `linux/watchmymedia-worker-update.service`, `linux/update-worker.sh`, `linux/update_worker_test.py`, `linux/watchmymedia-worker.pref`, `linux/watchmymedia-worker-override.repo`, `linux/leave-worker.sh` | The worker's package only: keeps it on its server's version, and only that unit moves it. The repositories hold several releases, so a system upgrade would take the worker past its server: the `.deb` carries `/etc/apt/preferences.d/watchmymedia-worker.pref`, which pins its own version at 1001 and every other version of the worker at 100 (`build.py` writes it, as dpkg has the version; a version named on the command line still overrides it). apt matches a package's own records before those for all packages, so an admin's pin on a whole repository, at any priority up to apt's highest, 32767, never reaches the worker, where a higher priority of ours alone would tie at 32767 and lose to the newer version; an admin's pin for `watchmymedia-worker` by name, in a file read before ours, still wins (apt 2.6 and Ubuntu 26.04's apt, checked by hand), and the `.rpm` `/etc/dnf/repos.override.d/50-watchmymedia-worker.repo`, which hides every repository's versions of the worker from dnf5 (a repository override, in dnf5 since Fedora 41, for `[*]`: dnf5 5.4 adds its `excludepkgs` to each repository's own, keeping them, where a `/etc/dnf/libdnf5.conf.d` drop-in would add to the main config's, which `update-worker` could then only clear whole; numbered before dnf config-manager's `99-config_manager.repo`, so a person's own `excludepkgs=` for a repository lifts it there), and `update-worker` reads WatchMyMedia's repository alone (`--repo=watchmymedia`, so another that is down doesn't stop it; `--repo` turns on even a repository turned off, so it first asks `dnf repo list --enabled`, which sees one turned off in dnf config-manager's own file too; a version that needs something that repository lacks, which dnf says as "nothing provides" (read in English: that command runs with `LC_ALL=C`), is tried once more reading every repository, and `package_test.py` pins the worker `.rpm`'s requirements so that a new one is a choice) and clears that for its own command (`--setopt=watchmymedia.excludepkgs=`). Neither is a config file: each version brings its own, and the removal takes it. Nothing touches apt's or dnf's own configuration. The worker writes `update.json` (`{"version": …}`) in its folder when its server runs another version; the path unit runs `update-worker` (`/usr/lib/watchmymedia/update-worker`) as root, which installs exactly that version, reading WatchMyMedia's list alone: with apt (`install --allow-downgrades --no-remove`, after `dpkg --configure -a` where dpkg was interrupted), or with dnf, `downgrade` going down and `install` going up, since dnf4 and dnf5 both report success for a downgrade toward a newer version and change nothing. The direction is sh's arithmetic on the versions' numbers, never `rpm --eval` or anything else that runs text from the file; the test checks it against `rpm.vercmp` where rpm is installed. It then checks the version installed (dpkg's `${Status}` too, so one left unpacked isn't done), so a command that does nothing fails the unit, and sets up one later try (`systemd-run --collect --on-active=…`, a transient `watchmymedia-worker-update-retry.timer` that unloads once fired; the removal stops it): after 5 minutes, then twice as long each time up to 6 hours, since the worker writes `update.json` only when its server's version changes, and a release can be out before its packages are published. Not `Restart=` on the service: a start asked for while a service waits to restart waits with it, so a new `update.json` would wait. A path unit doesn't see a write while its service runs, so `update-worker` reads the file again when it is done. The repositories hold the last ten releases and no pre-releases: a pre-release installs nothing and says it isn't out for Linux, without failing or trying again. The worker's account writes the file, and so could anything it runs, so root takes nothing from it but a release's version, opening the file once with `dd iflag=nofollow,nonblock` (no link followed, no pipe waited on; a check before the open proves nothing, since the account can swap the file between the two, and `install-worker.sh` reads `server.json` and `control.json` the same way; macOS's `dd` lacks those flags, so the tests stand in a Python `dd` there), and keeps limits of its own in `/var/lib/watchmymedia-worker-update` (the update service's `StateDirectory`, 0700): never a version before `floor=` in `update-worker.sh` (the worker program's own floor, or later: a release that must not be gone back from raises it; `update_worker_test.py` holds it to the program's) or before the highest floor any version had there, and two moves at least 15 minutes apart. The service stops after 30 minutes. Stopped before it is done, by that or by `systemctl stop`, `update-worker` traps the signal (sh runs the trap once the package manager systemd stopped with it has exited), counts a failed try and sets up the later one; the removal stops that timer once more after the update unit. While `no-auto-update` is in the worker's folder, the program writes no `update.json` and removes its own, which leaves the units nothing to do (`docs/workers.md` gives the commands). The service has no start limit (`StartLimitIntervalSec=0`): a path unit stops watching for good once the unit it starts hits one, which five quick runs did in the smoke test. `leave-worker` (`/usr/lib/watchmymedia/leave-worker`) has the worker leave its server, as the worker's account by `systemd-run`, at most 30 s, and prints the program's sentence without control characters: the removal and `install-worker.sh` both run it, so the command is written once |
| `linux/install-worker.sh`, `linux/install_worker_test.py` | The one command that makes a Linux machine a worker, which downloads.watchmy.media serves at `/worker` and the server's Add a worker gives (`curl --proto '=https' -fsSL https://downloads.watchmy.media/worker \| sudo sh -s -- --server ID,ADDRESS,KEY`, where `KEY`, the server's public key in base64url, is optional). POSIX sh, all in functions run by its last line, `{ main "$@"; exit; }`, since it is read from a pipe: a download cut anywhere short of the closing brace is a syntax error and runs nothing, where a cut after `main` would run it with no arguments. It fetches the key over the downloads site's own scheme alone (`curl --proto`). It runs as root only, and to anyone else says in one line to run it with `sudo`. Where they are missing, it fetches the repository's key from the downloads site, refuses it unless its fingerprint is the one the script names, and installs that key alone (for apt the packets up to the next primary key, `key_starts` reading their headers; for dnf the first armored block, refused if it holds another key, since rpm imports every key in the file), and writes the repository's entry itself, the same text the packages carry; then it installs the package with apt or dnf, writes `--server` into `worker.env` as given (found by `grep -xF`, since an IPv6 address's brackets are a pattern to `grep -x`; written to `worker.env.new` and moved into place), the address aside (it gets `http://` and loses a trailing slash), checking each field's characters and length (without it the worker uses discovery), starts the worker and shows the server's name and address, the worker's name and its code, waiting at most ten minutes. It reads them from the worker's status on its control address (`control.json` in the worker's folder names a `127.0.0.1` port and a token, sent from a file so no other user sees it), never from the worker's log, which holds whatever answers at the server's address. `flatten`, an awk program, reads the JSON and drops control characters, C1's too, from what a server said. While the worker's status names a version to move to, or the update service runs, it waits, and shows only the code of the worker that stays; an update the unit couldn't make, it reports. Named another server than the one the worker follows (`server.json` in its folder, else the line in `worker.env`; the same one by ID, or by address, as the worker counts it), with a key of its own, it stops the worker and runs `leave-worker` before writing the new line. It refuses a machine with the server's package, and holds no key. The test runs it piped into `sh` and `dash` against stand-ins, which serve the status; the smoke test runs it for real, and checks the code and the join only with a worker that has a control address |
| `linux/package_test.py` | Builds packages from stand-in files and reads them without dpkg or rpm: paths, modes, config files, scripts, the repository entry, versions. With `WMM_LINUX_SMOKE` set it also reads the packages `make linux-smoke-packages` built |
| `linux/smoke.sh`, `linux/smoke-check.sh`, `linux/throwaway-key.sh`, `linux/smoke-other.yaml` | `make linux-packages-smoke`: installs, updates, removes and purges the packages in a container of one release that runs systemd, then checks the two packages refuse each other, runs `install-worker.sh` against a stand-in signed repository and a throwaway server, and has the update unit take the worker down a version and back, with a system upgrade between that leaves the worker and moves `wmm-smoke-other`, a stand-in for the machine's other packages (`smoke-other.yaml`, built in two versions by `make linux-smoke-packages` into `build/linux-smoke/other/`, which CI's artifacts carry); the key script makes the throwaway key the test packages are signed with |
| `linux/release.sh`, `linux/signer.py`, `linux/repository.sh`, `linux/release_test.py` | What a release attaches (`release.yml`'s `packages` job): `release.sh` builds the eight packages from the release's Linux archives, checks each `.rpm`'s signature against `repository-key.asc` and reads which subkey made it (`signer.py`), and for a release that is not a pre-release runs `repository.sh`, which writes the apt and dnf repositories' lists for those packages, unsigned, and the apt entry they carry, and attaches `install-worker.sh`; the test drives them from stand-in archives with a throwaway key. Linux only |

## Checks

```bash
python3 -I -m unittest discover -s deploy/release -p '*_test.py'
python3 -I -m unittest discover -s deploy/ci -p '*_test.py'
python3 -I -m unittest discover -s deploy/fixture -p '*_test.py'
python3 -I -m unittest discover -s deploy/unraid -p '*_test.py'   # the Unraid template
python3 -I -m unittest discover -s deploy/linux -p '*_test.py'    # the Linux packages, from stand-in files
make docker      # when the Dockerfile, entrypoint or .dockerignore change
make docker-smoke  # then this, against the image make docker built
make linux-smoke-packages  # when deploy/linux, config.example.yaml or how the server starts change (needs gpg)
make linux-packages-smoke IMAGE=debian:13  # then this for each release: also debian:12, ubuntu:24.04, ubuntu:26.04, fedora:44, fedora:45
```

The release script's tests (`linux/release_test.py`) need Linux with
`rpm`, `apt-utils`, `createrepo-c` and `gnupg`, and the test that runs
`shellcheck` on every script the packages hold needs it; elsewhere they are
skipped. CI's `linux-packages` job installs those and sets
`WMM_LINUX_RELEASE`, which turns a missing tool into a failure. On a Mac,
run them in a container, of the Ubuntu release GitHub's `ubuntu-latest` is
(26.04 on 2026-11-18; the tools' versions differ between releases, and
24.04 passes too):

```bash
docker run --rm -v "$PWD:/src" -w /src -e WMM_LINUX_RELEASE=1 ubuntu:26.04 sh -c \
  'apt-get update -q && apt-get install -yq --no-install-recommends rpm apt-utils createrepo-c gnupg python3 curl ca-certificates zstd make shellcheck \
   && python3 -I -m unittest discover -s deploy/linux -p "*_test.py"'
```

The Linux package test reads a `.deb`'s files with Python 3.14 or the `zstd`
command; with neither it skips those checks and says so. The smoke test
needs Docker and runs this machine's architecture; CI's
`linux-packages-install` job runs it on amd64 and arm64.

## How a release goes

1. A `## X.Y.Z` section in `CHANGELOG.md`, merged to `main` in its own PR,
   written for the people who run WatchMyMedia. A pre-release (`vX.Y.Z-rc.N`)
   uses the section of the release it leads to. Use a paragraph and top-level
   `- ` items only: `release/notes.sh` joins every indented line onto the
   line before it, because the site, Settings and Sparkle read each `- `
   line as one item, so a nested list comes out as a single item. Run
   `deploy/release/notes.sh vX.Y.Z` to see the section as they will.
2. `make release-tag VERSION=vX.Y.Z` tags `origin/main` (not this checkout)
   after checking the version shape (`apple/scripts/version.sh`), that it is
   newer than every tag, that it is not before the workers' floor
   (`release/floor.sh`), and that the notes exist. **Only on the user's
   explicit go-ahead.**
3. `release.yml`: `check` creates the GitHub release; `binaries`,
   `packages` (the `.deb` and `.rpm`, and the repositories' lists), `macos`
   (signed, notarised DMG), `image` (GHCR, two architectures), `ios`
   (TestFlight), `android` (APK and bundle) and `windows` (the installer,
   signed with Artifact Signing) add to it. It runs on GitHub's runners with
   no caches; the jobs that read a secret run in the `release` or
   `windows-signing` environment, which admit only `v*` tags. Keep it that
   way: `ci/security_test.py` checks it.
4. The release is not offered to anyone until the maintainers publish its
   files to downloads.watchmy.media, which happens outside this repository.

Changes to `release.yml` are only fully exercised by a tag. Say what could
not be checked, and leave tagging an rc to the user.

Version numbers come from the tag everywhere: `apple/scripts/version.sh` for
Apple and the Mac app, `versionCodeOf` in `android/build-logic` (`VersionCode.kt`) for
Android, using the same build number so pre-releases sort before their
release. Both refuse a tag past major 99, minor 99, patch 499 or pre-release
29, so `make release-tag` refuses it too. Android's TV bundle adds 1,000,000,000 to
the build number, above every phone code; never lower it, since Android TVs
have 2.9.1's TV bundle, 1020900199, and don't update to a lower code. From `v2.0.0` the iPhone, iPad and Apple TV apps' version is the
tag's own (`v2.0.0` is 2.0.0). Through v1 it stayed on 1.x: `v0.M.P`
is 1.M.P, `v1.0.0` is 1.6.0, `v1.3.0` to `v1.5.0` are 1.(M + 4).P, `v1.6.P`
is 1.9.(P + 1), and from `v1.7.0` `v1.M.P` is 1.(M + 3).P (`v1.8.0` is 1.11.0).

## Rules

- **ffmpeg pin.** Bump `VERSION` and every checksum in `fetch-ffmpeg.sh`
  together, from downloads you checked, and `JELLYFIN_FFMPEG_VERSION` in the
  `Dockerfile` to the same release (the apt repository's version is the
  release plus `-trixie`; check it exists for amd64 and arm64 at
  `https://repo.jellyfin.org/debian/dists/trixie/main/`). The server tests,
  the Windows job, every release and the image use it. The Dockerfile also
  pins the fingerprint of Jellyfin's signing key; a changed key fails the
  build on purpose.
- **Fixture.** Synthetic media only, rendered by ffmpeg, with made-up titles:
  no real files and nothing under copyright. Its accounts are for fixture
  servers only.
- **Linux packages.** Built and tested in CI, and built, signed and attached
  to the GitHub release by `release.yml`'s `packages` job. No release has
  been tagged since that job was added, and nothing is published: the apt
  and dnf repositories are the maintainers' to sign and publish. What to
  keep:
  - One `linux/nfpm.yaml` for both formats, both architectures and both
    packages. A file for one format takes `packager: deb` or `rpm`; one for
    one package goes between `# server: begin` and `# server: end`, or the
    worker's, which `build.py` leaves out of the other package. A shared
    file's package name is `@PACKAGE@`, which `build.py` fills in: nfpm
    2.49 expands `${...}` in names and paths but not in `scripts:` or a
    file's `group`. nfpm 2.49 leaves a `type: license` file out of a
    `.deb`, so the licences are plain files.
  - **The worker's package**, `watchmymedia-worker`, is the same program
    and ffmpeg in `/usr/lib/watchmymedia` with the worker's service and
    `worker.env`, and no server: no wrapper, server service, `config.yaml`
    or firewall files. It has an account of its own, `watchmymedia-worker`,
    and conflicts with `watchmymedia`, which conflicts with it, since both
    install those files. Its install enables and starts the worker, which
    asks its server to join, and its update path unit; the server's
    package never turns the worker on. `dnf swap` and `--allowerasing`
    install the new package before removing the old one, so the server's
    removal leaves the worker's service alone where `update-worker` (the
    worker's package's file) is there. One set of scripts serves both
    packages, branching on `package=`. A removal of one keeps what the
    other, installed in its place, uses: the worker's folder while a
    worker's service is installed, and the apt entry it set aside, which
    the next install of either takes back (a purge keeps it while the
    other's settings are there; an older package's entry as it came, which
    named the key by its path alone, is dropped for the new one's). dpkg
    never puts back a config file it installed once and finds gone, so
    each `.deb` also carries the entry at
    `/usr/share/watchmymedia/watchmymedia.sources`, which an install
    copies into place when it is missing. Not an update: an entry a person
    deleted stays deleted (Debian's policy for a config file). Nor where
    another apt source names the repository, since apt refuses two entries
    for one repository whose `Signed-By` differ, and then reads no list;
    there the entry dpkg itself unpacks on a first install, or updates, the
    package's own unchanged, is set aside as `.dpkg-remove` too (the smoke
    test runs `apt-get --print-uris update` after each). A `.sources`
    stanza that says `Enabled: no` names nothing, in the packages' scripts
    and `install-worker.sh` alike. `update-worker` says when
    the entry is missing or turned off. Otherwise any removal, dpkg's or
    rpm's, takes the worker's folder (its key, `server.json`, its plays'
    files), and the worker's package its update unit's folder too: rpm has
    no purge, so the two families behave alike.
  - Each package's settings are in its own folder, `/etc/watchmymedia` or
    `/etc/watchmymedia-worker`, so the two share no config file and dnf's
    `.rpmsave` of one never becomes the other's. The repository's entry
    and key are the one exception: the same text in both, on purpose.
  - The worker's removal stops its update path unit first, and an update
    under way (one waiting for the removal's lock would otherwise install
    the worker again after it), then the worker, then runs `leave-worker`
    where the worker has a key of its own, so the server forgets the
    machine. A worker its server removed
    waits rather than exiting, so the service keeps `Restart=on-failure`
    and does not loop.
  - The four scripts run under dpkg and rpm, which pass different words:
    `install`, `upgrade`, `configure`, `remove` and `purge` from dpkg, and a
    count from rpm (1 install, 2 update; 0 removal, 1 update). A new branch
    needs both.
  - dpkg runs the scripts with dash, which stops a script at a failed
    redirection on a builtin whatever follows it: `: > file || true` ends
    the install where the file cannot be written. Use a command
    (`touch file 2>/dev/null || true`); the package test refuses the other.
    macOS's `sh` does not behave this way, so only Linux shows it.
  - Nothing starts where systemd is not running, the scripts never open a
    firewall or change SELinux, and the package owns neither
    `/var/lib/watchmymedia` nor `/var/cache/watchmymedia`, so removing it
    keeps the library. `linux/package_test.py` and the smoke test check
    these.
  - The accounts are written twice, in `linux/sysusers.conf` and in
    `linux/scripts/preinstall.sh`, which runs before the package unpacks.
    Change both. The server's package makes `watchmymedia` (in `render`
    and `video`), in a `# server:` block, and both packages make
    `watchmymedia-worker` (in `render` alone), the same in each: the
    worker's service runs as it in the server's package too, since as the
    server's account it could read the server's database, keys and
    settings through `/proc/<the server's pid>/root` and `/fd`, which
    `InaccessiblePaths` doesn't reach. The smoke test tries those.
  - The service closes `/var/lib/watchmymedia` and
    `/var/cache/watchmymedia` to other local users (mode 750): the database
    holds password hashes and the cache what people are watching. It sets
    no `UMask`, on purpose: what the server writes into library folders
    (recordings, subtitles, trailers) has to stay readable by whoever
    shares those folders. systemd applies the mode each time the service
    starts, so an update closes folders an earlier package left open; the
    smoke test opens them before the update to see that.
  - The transcoding worker's service (`watchmymedia-worker.service`) is,
    in the server's package, off until someone turns it on: no script
    there enables or starts it. An update restarts it only if it was
    running (`try-restart`), since a worker takes plays only on its
    server's exact version, and a removal stops and disables it with the
    server. It runs what a server on the network sends it, so it is
    sandboxed beyond the server's service: `ProtectSystem=strict` (its
    folder alone writable), `ProtectHome=yes`, no capabilities,
    `RestrictAddressFamilies` (netlink lists interfaces for discovery),
    `SystemCallFilter=@system-service`, `UMask=0077`, and
    `DevicePolicy=closed` with the GPU's devices allowed by their kind in
    `/proc/devices` (`char-drm`, `char-nvidia*`, a pattern systemd
    matches, which the smoke test checks against `/dev/null`'s kind). It
    runs as `watchmymedia-worker` in both packages, in `render` alone (the
    server's account stays in `video`). The smoke test runs `systemd-analyze verify`
    and `security` on the worker's units and runs ffmpeg in a copy of the
    worker's unit. No GPU has been through it: `docs/workers.md` has the
    check for one and the drop-in that loosens it (a Rockchip board's
    devices aren't allowed). The update service runs as root and can't
    take most of it (it installs a package, and `NoNewPrivileges` stops
    rpm's scriptlets changing SELinux domains). The worker's service reads its server and any key from `worker.env`
    (a config file, 0640 root and the package's account, kept on update;
    systemd reads it, not the worker),
    answers no health checks (systemd watches it, and a server on the same
    machine keeps its port), and is stopped with `KillMode=mixed` so its
    SIGTERM drains it without killing its ffmpeg first. Its folder is
    `/var/lib/watchmymedia-worker` (`StateDirectory`, mode 700), which holds
    the machine's own key (`key`, the program's default there), the server
    it follows, `update.json` and each play's files: the key would be lost
    from `/var/cache`. The service sets no `WATCHMYMEDIA_WORKER_KEY_FILE`:
    the default is the same file, and a program that refuses a key file
    beside a key in `worker.env` then still starts.
  - Both packages recommend `acl`, because the web's folder message gives
    a `setfacl` command and `setfacl` is not on every install. The smoke
    test runs that command.
  - The supported releases are named in `ci.yml`'s matrix,
    `linux/smoke.sh`, the `Makefile` and `supported=` in
    `linux/install-worker.sh`, which refuses any other release by
    os-release's `ID` and `VERSION_ID` before it changes anything; add or
    drop one in all four (`ci/security_test.py` checks).
  - The nfpm pin: bump `VERSION` and every checksum in
    `linux/fetch-nfpm.sh` together, from the digests GitHub lists for the release's files.
  - CI's two Linux package jobs are thirteen jobs, so the path list that
    starts them (`linux-packages` in `ci/changes.py`) is
    deliberate, and `ci/security_test.py` holds it to exactly this:
    `deploy/linux/`, the files packed from elsewhere
    (`macos/fetch-ffmpeg.sh`, `macos/FFMPEG-LICENSE.md`,
    `config.example.yaml`, the root `LICENSE`), `server/cmd/server/` and
    `server/internal/config/` (how the server starts and where it looks
    for its folders, config and ffmpeg, which the wrapper and the service
    rely on). A change to either job in `ci.yml` starts them too; a change
    to another job there does not. Don't add the root `Makefile` or the rest of
    `server/` or `web/`: the `server`, `web` and `docker` jobs cover what
    the packages hold of those. The Linux make targets are in
    `linux/packages.mk` for this reason; keep new ones there.
  - `linux/repository-key.asc` is the repositories' real public key, and
    the default `LINUX_REPOSITORY_KEY`, so every package carries it and its
    repository entry (`LINUX_REPOSITORY_KEY=` builds without either).
    `linux/package_test.py` holds the file to the key's fingerprints: a
    change to it changes what every install trusts, and is the user's to
    make. Only the public half is ever committed.
  - The key has a primary key that only certifies and two signing subkeys:
    one for the `.rpm` files, one for the repositories' lists. A signing
    key is always given with its subkey's id (`LINUX_SIGNING_KEY_ID`):
    without one nfpm signs with the last signing subkey, which is the
    lists'. The `.rpm` subkey's id is `BD64FACE28C2EF71`. CI and the smoke
    test sign with a throwaway key of the same shape
    (`linux/throwaway-key.sh`), whose secret part is never uploaded; the
    real one is only ever in a release.
  - The key file holds one key today and may hold more, one armored block
    after another: dnf never refreshes a key it already holds for a
    repository, so replacing the lists' signer one day means adding a
    brand-new key beside this one, never a new subkey. `build.py` writes
    every key in the file into both packages; `linux/package_test.py` still
    holds the committed file to the one key there is.
  - **What a release attaches.** `linux/release.sh` builds from the Linux
    archives the `binaries` job packed, so a package and the archive hold
    the same server and ffmpeg. It checks every `.rpm` with `rpmkeys`
    against `repository-key.asc`, and reads the signing subkey's id from
    the package (`linux/signer.py`), before it puts anything in the folder
    the job attaches; keep that order. Don't read the subkey from what
    `rpmkeys` prints: rpm 4.18 (Ubuntu 24.04) prints the subkey's id and
    rpm 6.0 (Ubuntu 26.04, GitHub's `ubuntu-latest` on 2026-11-18) the
    key's own fingerprint, whichever subkey signed. The
    job fails without `LINUX_PACKAGE_SIGNING_KEY`: an unsigned `.rpm` is
    never attached. The key is written to `RUNNER_TEMP` and removed in an
    `if: always()` step; `ci/security_test.py` checks all of it.
  - **The lists** (`linux/repository.sh`) are for one release, unsigned, in
    `watchmymedia-linux-repositories-<version>.tar.gz`. The name is
    deliberate: the maintainers' publisher takes
    `watchmymedia-v<version>-<os>-<arch>` archives as server downloads, and
    this must not look like one. At its top, beside `apt/` and `rpm/`, is
    `watchmymedia.sources`, one regular file: the apt entry read out of the
    release's `.deb` files, which must all carry the same one, naming
    downloads.watchmy.media and the key by its fingerprints, or nothing is
    written. downloads.watchmy.media hosts the newest release's, and it has
    to be the packages' byte for byte: dpkg asks about a config file that
    differs, and an install with no terminal fails. Never keep a copy of it
    apart from the packages. Only SHA-256 is written, because apt asks
    for `by-hash/<its strongest hash>/` and there is one such folder.
    `createrepo_c` is told gzip, so the hashed names end `.xml.gz` whatever
    its default becomes. Nothing here signs a list, and the lists' key
    (`LINUX_REPO_SIGNING_KEY`) is never named in a workflow of this
    repository.
  - **Pre-releases** get packages, and no lists or `install-worker.sh`,
    which installs from the repositories. nfpm writes `1.7.0~rc.1`
    and GitHub replaces `~` in a file's name with `.`, so `release.sh`
    names them that way itself; the version inside is unchanged.
