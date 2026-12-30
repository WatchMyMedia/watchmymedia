# Releasing

How a version is tagged, and what the release workflow builds, signs and uploads for each
platform. Only repository admins can push a release tag. Building and testing from source is
in [development.md](development.md).

## Cutting a release

The server and every app take their version from one git tag, `vMAJOR.MINOR.PATCH`, with
`-alpha.N`, `-beta.N` or `-rc.N` for a pre-release.
Add the release's section to [CHANGELOG.md](../CHANGELOG.md) on `main`, then run
`make release-tag VERSION=v1.2.3`. It tags `origin/main`, not this checkout, once it has
checked that the version is valid and newer than every tag so far and that the changelog
has its notes, and it shows which apps the release will build and asks before pushing.
Only repository admins can push a `v*` tag.
The tag starts `.github/workflows/release.yml`, which creates the
GitHub release with those notes (as a pre-release for a suffixed tag); each job then adds
its files: the server archives, the Linux packages, the DMG, the APK (when signed), the
Samsung and LG TV apps and the Windows installer. It also pushes
the Docker image and uploads the iPhone app to TestFlight. The Mac app's build number,
which Sparkle compares, is the number the iPhone and
Android builds use (`apple/scripts/version.sh`: 1.2.3 is 10200399).

The server carries the same notes, for Settings to show what is new in the version it runs
(`getUpdateStatus`' `currentNotes`). Every way the server is built (the Makefile's builds and
`make release`, the Docker image, the Linux packages and the server inside the Mac and Windows
apps) runs `deploy/release/embed-notes.sh` with its version before `go build`, which writes the
section to `server/internal/updates/notes/` for the binary to embed. A build whose version is
no release's carries none, and so does a release whose section is missing, which the build
says. A section that is there but can't be read (an empty one, or `notes.sh` failing) stops
the build. `.gitattributes` checks the scripts and `CHANGELOG.md` out with Unix line endings
everywhere, and CI's `windows-app` job checks that a Windows checkout writes the newest
release's notes.

### Which apps a release builds

Every tag builds the server and what holds it: the archives, the Linux packages, the Mac
and Windows apps and the Docker image. The `ios`, `android` and `tv` jobs run only when
their app changed since the release before, so a release of the server alone uploads
nothing to TestFlight, makes no bundle for Google Play and leaves the TV apps and their
number alone. `deploy/release/apps.py` decides, in the workflow's `check` job, and its
answer is in that job's summary:

- An app changed when a file of its own did: `apple/`, `android/`, or the TV app's
  (`web/tv/` and its two build configs). Its tests, its guidance and the client generated
  from `api/` do not count, and neither does what the TV app shares with the web app
  (`web/src/`, the web's dependencies): number and build the TV app when its own files
  change.
- A release is measured from the last release, not from a beta or a release candidate
  between them, since an app last built for a beta still needs a build under the
  release's number. A beta or a release candidate is measured from the last tag of any
  kind.
- With no earlier tag to measure from, every app builds.

To see the answer before tagging, `make release-tag` shows it, and so does
`python3 -I deploy/release/apps.py v1.2.3 origin/main`.

To build an app the tag's run left out, start the workflow by hand on the tag and name
the app (`ios`, `android`, `tv`; several with spaces between):

```sh
gh workflow run release.yml --ref v1.2.3 -f apps=ios
```

That run builds the apps it names and nothing else: not the server's files again, and it
leaves the GitHub release's notes as they are. It works for tags made after this was
added, since GitHub reads the workflow from the tag. To build every app with a release,
run it with `-f apps="ios android tv"` once the tag's own run has started.

The workflow runs on GitHub's runners and restores nothing from a cache. Its signing keys
and API keys are secrets of the `release` environment (`windows-signing` for the Windows
job), which admit only `v*` tags; a build without them still runs, unsigned, and says so.
The Linux packages are the exception: without their key the job fails and the release has
none.

A GitHub release on its own is not what people are offered. The website, the servers' Check
for updates and the Mac and Windows apps' updaters read <https://downloads.watchmy.media>,
which also serves the apt and dnf repositories; the maintainers publish to it from the
release's files once it is built.

## Releasing the Mac app

The `macos` job in `.github/workflows/release.yml` builds a universal DMG on every `v*`
tag. It signs, notarizes and staples the app and the DMG when these `release` environment
secrets exist, and otherwise uploads an ad-hoc-signed DMG:

- `MACOS_CERTIFICATE_P12` and `MACOS_CERTIFICATE_PASSWORD`: a **Developer ID Application**
  certificate (developer.apple.com → Certificates; not Apple Distribution, which is for
  the App Store) exported from Keychain Access as a `.p12`, then `base64 -i cert.p12`.
- `NOTARY_KEY_ID`, `NOTARY_ISSUER_ID`, `NOTARY_KEY_P8`: an App Store Connect API key
  (Users and Access → Integrations → Team Keys, Developer role); the `.p8` file as
  base64. `xcrun notarytool` uses it; no Apple ID password is involved.
- The repository variables `SPARKLE_PUBLIC_KEY` and `SPARKLE_FEED_URL`
  (`https://downloads.watchmy.media/mac/appcast.xml`): the public half of the key from
  Sparkle's `generate_keys`, and where the app looks for updates. With them the app checks
  for updates itself; without them it has no update item. The private half signs the feed
  and is not kept in this repository. `make build-universal` also builds the key into the
  program, with the Developer ID's team and the app's bundle identifier
  ([macos/updater-flags.sh](../macos/updater-flags.sh)), for the installer that moves a
  Mac's transcoding worker to its server's version. A build without the key or a Developer
  ID has no such installer, and its worker says so (`no_installer`).

Locally, `make macos-dmg` does the same: it signs with the first Developer ID in your
keychain (or `CODESIGN_IDENTITY`), and notarizes when `NOTARY_KEY_ID`, `NOTARY_ISSUER_ID`
and `NOTARY_KEY_PATH` are set, or `NOTARY_KEYCHAIN_PROFILE` names a profile saved with
`xcrun notarytool store-credentials`.

## Releasing the Linux packages

The `packages` job in `.github/workflows/release.yml` builds the `.deb` and the `.rpm`, for
amd64 and arm64, of the server (`watchmymedia`) and of the transcoding worker on its own
(`watchmymedia-worker`), on every `v*` tag. It runs
[deploy/linux/release.sh](../deploy/linux/release.sh), which packs the server and the FFmpeg
from the release's own Linux archives, so a package holds the same files as the archive
beside it.

- **Signing.** The `.rpm` files are signed with the `release` environment secret
  `LINUX_PACKAGE_SIGNING_KEY`: the packages' signing subkey of the key whose public half is
  [deploy/linux/repository-key.asc](../deploy/linux/repository-key.asc), exported alone and
  armored, with no passphrase. The workflow names that subkey by its id, since the key has a
  second signing subkey for the repositories. The job checks each signature with rpm's own
  `rpmkeys` against the committed public key, and reads from the package which subkey made
  it, before it attaches anything. It fails without the secret: Fedora 45's `rpm -i` refuses
  an unsigned package. A `.deb` is not signed; apt trusts the repository's signed list.
- **The repositories' lists.** A release also gets
  `watchmymedia-linux-repositories-<version>.tar.gz`: the apt and dnf lists for that
  release's packages, written by `apt-ftparchive` and `createrepo_c`
  ([deploy/linux/repository.sh](../deploy/linux/repository.sh)) and laid out as
  downloads.watchmy.media serves them (`apt/dists/stable/…`, `rpm/<arch>/repodata/…`). They
  are not signed. The maintainers sign `Release` and `repomd.xml` when they publish, with
  the key's other subkey, which is never in this repository. Each list names both packages.
  Beside `apt/` and `rpm/` is `watchmymedia.sources`, the apt entry the release's packages
  carry, byte for byte, which downloads.watchmy.media hosts for the newest release it holds.
  An entry that differs from a package's makes dpkg ask what to do with the file, and an
  install with no one to answer fails, so it is taken from the packages, never kept apart.
- **The worker's install script.** A release also gets `install-worker.sh`
  ([deploy/linux/install-worker.sh](../deploy/linux/install-worker.sh)), which
  downloads.watchmy.media serves at `/worker`: piped into `sudo sh`, it adds the repository,
  installs `watchmymedia-worker` and shows the code the worker asks to join with. It holds
  no key and nothing of the release but its own text. It fetches only the repository's key
  (`apt/watchmymedia-archive-keyring.gpg` or `rpm/RPM-GPG-KEY-watchmymedia`), which it
  checks against the fingerprint it names, and writes the repository's entry itself; a new
  repository key means a new script.
- **Pre-releases.** A `-rc.N` tag gets the eight packages and no lists or script, and they
  stay on the GitHub release. Their version is `1.2.3~rc.1`, which sorts before `1.2.3`; the files are
  named `watchmymedia_1.2.3.rc.1_<arch>.deb` and `watchmymedia-1.2.3.rc.1-1.<arch>.rpm`,
  because GitHub replaces `~` in a file's name.

`deploy/linux/release.sh` runs on Linux only (it needs `rpmkeys`, `apt-ftparchive` and
`createrepo_c`); its test, [deploy/linux/release_test.py](../deploy/linux/release_test.py),
drives it from stand-in archives with a throwaway key, and CI runs it.

## Releasing the Android app

The `android` job in `.github/workflows/release.yml` builds the bundle and the APK on every
`v*` tag whose release changed the app ([Which apps a release builds](#which-apps-a-release-builds))
and keeps both as the run's `android-bundle` artifact. Without the signing secrets
both are unsigned (the job summary says so) and the release gets no APK, since Android
refuses to install an unsigned one. With them they are signed and the APK goes on the
GitHub release for people who install it themselves ([apps.md](apps.md#installing-the-apk-yourself)),
and with `PLAY_SERVICE_ACCOUNT_JSON` as well the bundle goes to Play's internal testing
track. Secrets of the `release` environment:

- `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`,
  `ANDROID_KEY_PASSWORD`: the upload key. Play App Signing keeps the key that signs what
  Play delivers, so this one only proves uploads are yours, and Play Console can reset it if
  it is lost. Make it once, keep the file and password in a password manager, never commit
  it:

  ```bash
  keytool -genkeypair -keystore watchmymedia-upload.jks -storetype PKCS12 \
    -alias upload -keyalg RSA -keysize 4096 -validity 10000
  base64 -i watchmymedia-upload.jks | gh secret set --env release ANDROID_KEYSTORE_BASE64
  gh secret set --env release ANDROID_KEYSTORE_PASSWORD   # prompts
  gh secret set --env release ANDROID_KEY_ALIAS --body upload
  ```

  `ANDROID_KEY_PASSWORD` can stay unset: a PKCS12 keystore uses the store password for the
  key. Locally, the same variables with `ANDROID_KEYSTORE_FILE` (the `.jks` path) sign
  `./gradlew bundleRelease`. The upload key made for 0.1.0 lives in `android/secrets/`
  (gitignored): `watchmymedia-upload.jks` and `upload.env`, which holds its password and
  alias. A signed build from it:

  ```bash
  cd android
  set -a; . secrets/upload.env; set +a
  ANDROID_KEYSTORE_FILE="$PWD/secrets/watchmymedia-upload.jks" ./gradlew bundleRelease assembleRelease -PappVersion=v0.1.0
  ```

  The same key as the `release` environment's secrets, without printing the password:

  ```bash
  cd android
  base64 -i secrets/watchmymedia-upload.jks | gh secret set --env release ANDROID_KEYSTORE_BASE64
  (set -a; . secrets/upload.env; set +a
   printf %s "$ANDROID_KEYSTORE_PASSWORD" | gh secret set --env release ANDROID_KEYSTORE_PASSWORD
   printf %s "$ANDROID_KEY_ALIAS" | gh secret set --env release ANDROID_KEY_ALIAS)
  ```

  Release builds are minified by R8 (shrunk, optimized and obfuscated), with the app's keep
  rules in `android/app/proguard-rules.pro`. The bundle carries the R8 mapping file, and Play
  uses it to deobfuscate crash reports, so nothing else needs uploading.
- `PLAY_SERVICE_ACCOUNT_JSON`: in Google Cloud, enable the Google Play Android Developer
  API in a project, create a service account there and download a JSON key for it
  (`gh secret set --env release PLAY_SERVICE_ACCOUNT_JSON < key.json`). In Play Console → Users and
  permissions, invite the service account's email and give it "Release to testing tracks"
  for WatchMyMedia.

Play's API cannot create an app or make its first upload: create the app in Play Console
(Play App Signing is on by default) and upload the first bundle by hand from the
`android-bundle` artifact. Until Play has published the app, it only accepts draft
releases from the API; set the repository variable `PLAY_RELEASE_STATUS` to `draft` until
then and roll each release out in Play Console.

### Google Play's Android TV track

Play keeps Android TV releases on a track of their own, apart from phones and tablets, and
that track takes only a bundle that requires leanback. So each tag also builds
`WatchMyMedia-<version>-android-tv.aab` with `-PtvOnly=true`: the same app with leanback
required, which no phone can install, and a version code 1,000,000,000 above the phone
bundle's (`tvVersionCodeOf` in `android/build-logic`), since Play wants a code of its own for
every bundle. It can't be lower: Android TVs have 2.9.1's TV bundle, 1020900199, and a TV
never updates to a lower code, so Play refuses a TV release whose code is below it. The job
checks that it requires leanback and keeps it as the
`android-tv-bundle` artifact; nothing uploads it. In Play Console, choose Android TV only on
the Production page, create a release and upload it there.

Play reviews one submission per app at a time, whatever tracks it holds. A TV release goes
through Play's Android TV review as well as the usual one, which has taken more than a week,
and anything sent while it is in review starts the review again: send the phone and TV
releases together, or the TV one alone, and nothing more until it is approved. A phone
release on its own skips the TV review.

### Amazon's Appstore, for Fire TV

A Fire TV that runs Fire OS runs the same app, so Amazon gets the signed
`WatchMyMedia-<version>.apk` that is on the GitHub release: no build is made for it. Amazon
takes an APK or a bundle, removes our signature and signs it with a key of its own, so
somebody who installed the APK themselves has to remove it before the Appstore's can be
installed. Upload it by hand in Amazon's Developer Console and choose the Fire TV devices
there: the APK also installs on Fire tablets, which the app hasn't been tried on. A Fire TV
on Vega OS runs no Android apps and takes the TV app's package instead, on the same listing
([Releasing the TV apps](#releasing-the-tv-apps)).

Don't send the Android TV track's build. It requires leanback, and Amazon leaves out devices
that lack a feature an app requires without saying whether its own have that one.

## Releasing the TV apps

The `tv` job in `.github/workflows/release.yml` builds the Samsung and LG TV apps
([web/tv](../web/tv/README.md)) on every `v*` tag whose release changed them
([Which apps a release builds](#which-apps-a-release-builds)), as CI's `samsung` and `lg`
jobs do, and attaches them for people who install them themselves
([apps.md](apps.md#installing-on-an-lg-tv)). It holds no secret:

- `WatchMyMedia-<version>-lg-tv.ipk`: the `.ipk` from LG's `ares-package`, unsigned. A TV in
  Developer Mode installs it as it is, and LG signs what its store accepts.
- `WatchMyMedia-<version>-samsung-tv-unsigned.zip`: the built app in one folder. A Samsung TV
  installs only a package signed with a certificate that names that TV, so whoever installs
  it signs it with their own. The package for Samsung's store is signed by the maintainers,
  outside the workflow, with the author certificate every store update must keep.

The job first checks that `web/tv/platform/samsung/public/config.xml` and
`web/tv/platform/lg/public/appinfo.json` carry the tag's version (without a pre-release
suffix), and stops before building if not: number them in the changelog's pull request.

The Fire TV app for Vega OS is the same app with the same number, and no workflow builds it:
its package needs Amazon's Vega SDK. Build it from the tag on a Mac that has it
([vega/README.md](../vega/README.md#build-it)) and upload the `armv7` package to Amazon's
Developer Console, on the listing that has the Android app's APK for Fire TVs on Fire OS
([Amazon's Appstore, for Fire TV](#amazons-appstore-for-fire-tv)). It takes its version from `TV_APP_VERSION` in
`web/tv/session/device.ts`, which the TV app's tests hold to the two files above, and its
build number from the version, so numbering those numbers it too.

## Releasing the iPhone app

The `ios` job in `.github/workflows/release.yml` archives the app on every `v*`
tag whose release changed the iPhone, iPad or Apple TV app
([Which apps a release builds](#which-apps-a-release-builds)) and uploads it to TestFlight. `apple/scripts/version.sh` turns the tag into
the version, and the build number follows the Android version code, so
pre-releases sort before their release (`v1.2.3-rc.1` is build 10200361, `v1.2.3`
is build 10200399). From `v2.0.0` the iPhone, iPad and Apple TV apps say the
tag's own version, as the server, the Mac app and Android always have. Before
that they ran ahead of it: the App Store's first release was 1.0, and App Store
Connect takes only a higher version than the last approved one, so
`CFBundleShortVersionString` stayed on 1.x (`v0.5.2` was 1.5.2, `v1.0.0` was
1.6.0, `v1.3.0` was 1.7.0 and `v1.8.0`, the last, was 1.11.0).

The job builds with the Xcode `apple/scripts/select-xcode.sh` names (27.2), on
GitHub's `xcode-27` image, the same Xcode CI's `apple` and `apple-tv` jobs test
with. From April 2027 App Store Connect takes iPhone and iPad builds only from
the iOS 27 SDK or later, and GitHub's `macos-26` image stops at Xcode 26.6.
To move to a newer Xcode, change the version in that script.

Once, by hand, in the Eldwick Software account (team `6R8GZD78G3`):

1. Register the bundle ID `media.watchmy.client` (Certificates, Identifiers &
   Profiles), and create the app in App Store Connect with it. The Apple TV
   app joins the same record (universal purchase). Its one capability is the
   App Group `group.media.watchmy.client`, which the Apple TV app shares with
   its Top Shelf extension, `media.watchmy.client.topshelf`.
2. Make an App Store Connect API key (Users and Access → Integrations → Team
   Keys) whose role may manage certificates and profiles (Admin, or App Manager
   with access to Certificates, Identifiers & Profiles), so `xcodebuild
   -allowProvisioningUpdates` can sign in the cloud. Set the `release` environment's secrets
   `APP_STORE_CONNECT_KEY_ID`, `APP_STORE_CONNECT_ISSUER_ID` and
   `APP_STORE_CONNECT_KEY_P8` (the `.p8` file as base64). The notarization key
   from the Mac release works if its role allows this.

Without the secrets the job builds the app for the simulator and warns. Locally,
`make apple-upload VERSION=v1.2.3` does the same with the Xcode accounts signed in
on this Mac, or with `ASC_KEY_ID`, `ASC_ISSUER_ID` and `ASC_KEY_PATH` set. To archive
in Xcode instead, run `make apple-gen VERSION=v1.2.3` first: otherwise the archive is
the project's placeholder version, 1.0 (1). The Apple TV app uploads with
`make apple-tv-upload VERSION=v1.2.3`, since Xcode's own Archive needs an Apple TV
registered to the team.

Both apps are archived without a certificate and signed only when exported, for
the App Store. Signing the archive needs an Apple Development certificate in the
keychain, and a GitHub-hosted runner starts with none, so Xcode made a new one
through the API key ("Apple Development: Created via API") on every release
until v1.7.0's job failed at the team's limit ("Choose a certificate to
revoke"). The export makes none: with the key it signs in the cloud. An unsigned
archive carries no entitlements, though, and the export signs each app and
extension only with the entitlements in its archived signature, so
`make apple-tv-archive` signs the Apple TV app and its Top Shelf extension ad hoc
with their entitlements files, and `make apple-archive` the iPhone app and its
widget extension (and, first, the frameworks inside, since codesign won't sign
a bundle with unsigned code in it). Without that, Apple TV 1.8.7 to 1.10.0
shipped without the App Group the two share. A new capability on either app
means a change to its entitlements file, which the same step then carries. The
certificates earlier releases made are no use to anyone: their private keys
went with the runners.
