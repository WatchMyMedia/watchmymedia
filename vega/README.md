# WatchMyMedia for Fire TV on Vega OS

Amazon's newer Fire TV sticks run Vega OS, which runs no Android apps. This
is the app for them: a small React Native for Vega app, the shell, that
holds one full-screen WebView with the TV app in it. The screens, the player
and everything else people see are [`web/tv/`](../web/tv/README.md), the same
app as on Samsung and LG TVs, with Fire TV's half in
`web/tv/platform/vega/`. Older Fire TVs run Fire OS, which is Android, and
take the Android TV app instead.

The shell does what a page can't:

| File | What |
|---|---|
| `src/App.tsx` | The WebView: the packaged page, the User-Agent a server knows the app by, the splash screen until the page has loaded |
| `src/bridge.ts` | What the shell and the page say to each other: the TV's facts before the page's first script, a key press handed on, and the page asking to close the app. The page's side is `web/tv/platform/vega/shell.ts`; change the two together |
| `src/device.ts` | The model, the Vega version, whether the display takes HDR, and whether the TV lists a decoder for HEVC |
| `src/keys.ts` | The keys Vega tells only the shell, handed on to the page: the digits, CH ▲▼, next and previous, Info |
| `manifest.toml` | The store identity, `media.watchmy.client`, which never changes; the category Amazon requires; plain http to any address, since most servers at home have no certificate |

The page works without the shell in a browser (`pnpm dev:vega` in `web/`,
[the TV app's README](../web/tv/README.md#run-the-browser-preview)). The
TV app's tests cover `bridge.ts` and `keys.ts`, which import no React
Native.

## Build it

It needs Amazon's Vega SDK (2.0.15159 and CLI 1.4.10 were used) and Node
22.14 or later. In each new terminal, `source ~/vega/env` puts `vega` on the
PATH.

```sh
(cd web && pnpm install --frozen-lockfile && pnpm build:vega && pnpm check:vega)
(cd vega && npm ci && npm run typecheck)
python3 -I deploy/vega/package.py --app web/dist-vega
```

`pnpm package:vega` in `web/` is the last line. `npm run typecheck` needs
nothing built first. The packages land in `build/vega/`:

- `media.watchmy.client_<version>_armv7.vpkg`, for Fire TV sticks, which are
  all 32-bit. This is the one to upload to Amazon's Developer Console.
- `media.watchmy.client_<version>_virtual_device_aarch64.vpkg` (`x86_64` on
  an Intel computer), the same for the Vega Virtual Device.

There is no key of ours to sign with: the SDK puts its own test signature on
each package.

`package.json`'s `overrides` do two things. They hold React and React Native
at the versions Vega's packages are built for. And they give Amazon's build
tools, `@amazon-devices/kepler-cli-platform` and the manifest builder it
brings, patched releases of `lodash`, `semver` and `toml`: the tools ask for
releases with security advisories against them (0.22.14 asks for exactly
`lodash` 4.17.21 and `semver` 7.7.1, and its manifest builder for `toml` 3),
and Amazon has published nothing newer. Each of these overrides names the
version it replaces, so it applies to nothing else in the tree (Babel keeps
its `semver` 6) and stops applying once a release of the tools asks for
another: take it out then. After changing one, `npm audit` should find
nothing, and the packages should build and run as below.

The version is the TV app's, `TV_APP_VERSION` in
`web/tv/session/device.ts`, which Samsung's and LG's packages carry too.
Neither `manifest.toml` nor `package.json` has one, so nothing here is raised
for a release. The build number comes from the version by the Android app's
rule for its version code (3.6.0 is 30600099), so a later version's is always
higher, as Amazon requires. To upload the same version again, give a higher
one with `--build-number`.

## Try it on the Virtual Device

```sh
vega virtual-device start
vega device install-app -p build/vega/media.watchmy.client_<version>_virtual_device_aarch64.vpkg -d VirtualDevice
vega device launch-app -a media.watchmy.client.main -d VirtualDevice
```

Your computer is `10.0.2.2` from the Virtual Device. A remote's key is
`vega device run-cmd -d VirtualDevice -c "inputd-cli button_press KEY_ENTER"`
(`KEY_UP`, `KEY_BACK`, `KEY_PLAYPAUSE` and so on). Install with
`install-app`, not `run-app`, which clears what the app has kept. Vega refuses
a package with a lower build number than the one installed ("Package version
decrease"): `vega device uninstall-app -a media.watchmy.client -d VirtualDevice`
first, which clears what the app has kept too.

For DevTools, package with `--debug`, install the `_debug` package, and
forward its port; then open `chrome://inspect` in Chrome, or
<http://127.0.0.1:9229/json>:

```sh
python3 -I deploy/vega/package.py --app web/dist-vega --debug
vega device start-port-forwarding -d VirtualDevice -p 9229 -f true
```

In a debug build the remote's Menu key opens React Native's developer menu,
a window of its own that takes the keys until it is closed. In a release
build Menu does nothing.

The Virtual Device plays H.264, VP9, AAC, FLAC and Opus, and refuses HEVC,
HDR and Dolby sound. Its picture stops after three frames on H.264 with
B-frames, in any page and from any source (SDK 2.0.15159 on a Mac), which is
most real video: try it with files that have none (`ffmpeg … -bf 0`), such as
the ones `deploy/samsung/fixture.py` makes. Those and Amazon's own test
before a submission need a real Fire TV.
