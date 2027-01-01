# WatchMyMedia for TVs

The TV app, one app for each make of TV that runs web apps: what every make
shares is here, and what one make gives the app is its platform, under
`platform/` (`platform/samsung/` for Samsung, `platform/lg/` for LG,
`platform/vega/` for Fire TV). Each
make has its own build, package and store listing.

## Samsung

The Samsung TV app: a packaged Tizen web app for 2022 and later Samsung TVs,
playing with Samsung's AVPlay. It is built for Chromium 85, the engine of
2022 TVs (Tizen 6.5), which never get a newer one; 2023 TVs start at
Chromium 94 and 2024 TVs at 108, and those from 2023 on take OS upgrades. The
first test TV, a 2024 QN90D, has since been updated to Tizen 9.0 with Chrome
120. What Chromium 85 lacks is either left out (`pnpm check:tizen` says
what) or added by [`fills.ts`](fills.ts), which `main.tsx` imports first. It matches the Android TV app's features, Live TV
included.
It needs a server at API level 32 or newer (WatchMyMedia 1.8.0). It has
been signed with a Samsung certificate and run on that TV (below). Its first
version, 1.0.0, went to Samsung's review on 2026-11-20. This code is 3.7.0
(`platform/samsung/public/config.xml`): 2.0.0 added several servers, 2.1.0 added watchlists,
which need a server at API level 33 (WatchMyMedia 2.1.0), 2.2.0 redraws
the app for the couch, with people, Remove from Continue watching and one card
a title across servers, which need API level 34 (WatchMyMedia 2.2.0), 2.3.0 adds Boost
dialogue, Reduce loud sounds, subtitle timing and the person's subtitle size, which need API
level 35 (WatchMyMedia 2.3.0), 2.4.0 adds More to watch under Home's first card, on any
server, with another server's titles in rows this one has nothing in from WatchMyMedia 2.4.0,
2.5.0 offers each of an episode's versions under More, on any server, and 2.6.0 follows what
an admin lets a person watch: its quality lists stop at the person's highest quality, which
needs API level 38 (WatchMyMedia 2.6.0), and a title that leaves the server says so; 2.6.1
and 2.6.2 change only its version, 2.6.3 draws the web's pictures and the remote's keys,
on any server, 2.6.4 changes only its version, and 2.7.0 merges several servers' grids in the
order each server sorted them, from API level 39 (WatchMyMedia 2.7.0), and without the article
on older servers, 2.7.1 keeps a run of quick seeks from lowering the quality, on any server,
2.8.0 offers each show's next episode in Continue watching, from API level 40 (WatchMyMedia
2.8.0), and marks a season from its tab and draws larger subtitles, on any server, and 2.9.0
keeps a Live TV channel playing in the guide's corner, opens On now rather than stepping
through channels and keeps Last channel, on any server, draws each row of titles as posters or
wide cards, from API level 41, and keeps the old channel playing while the next one tunes, from
API level 42 (both WatchMyMedia 2.9.0), 2.9.1 changes only its version, and 2.10.0 draws
review scores under a movie's and a show's facts and leads Home's panel with one, from API
level 43 (WatchMyMedia 2.10.0), and 3.0.0 makes Home rows from its first screen, with no card
to resume and no More to watch, on any server, and counts a show's episodes left on its cards,
from API level 34 (WatchMyMedia 2.2.0), and 3.0.1 runs on 2022 and 2023 TVs as well, on any
server. 3.0.0 replaced 1.0.0 and 2.1.0 in Samsung's review on 2026-12-09, for 2024 to 2026
TVs, and 3.0.1 replaces it there for 2022 to 2026 TVs. 3.1.0 adds the AI features a server
at API level 44 (WatchMyMedia 3.1.0) offers once an admin turns them on, and is the same app
on older servers. 3.1.1 shows that a model is working while an answer is awaited, puts each
person's story first in an answer about who is in a scene, and waits as long as the server
does for a model's answer. 3.2.0 marks a file's chapters on the bar and stops a held seek at
each, from API level 45 (WatchMyMedia 3.2.0), and on any server answers Bixby on Samsung,
starts subtitles when the TV's own captions are on, follows LG's caption size, and folds the
player's questions into one icon. 3.2.2 lets every panel's words that run past it be read with
▲ and ▼, on any server. 3.4.0 reads a typed address as the other apps do, pasted page
addresses included, and says why one didn't answer. 3.5.0 takes a password at an https
address, where the server refused it before (a 3.5.0 server), and tells the server's log what
its player saw while an admin has detailed logging on, from API level 51 (WatchMyMedia 3.5.0).
3.5.1 spells its words in US English, takes a held Play/Pause as one press, declares the access
groups LG's store asks for, and is the first with a Fire TV make. 3.6.0 marks a show watched up to
an episode, from API level 52 (WatchMyMedia 3.6.0). 3.7.0 draws the player's controls without
boxes, with one ring for focus and Quality in a menu over its control, and moves its rows and lists
without laying the page out.

### Where it stands

Built on 2026-11-19 and checked in the browser preview; the first TV session (below) checked sign-in, browsing and playback on a QN90D:

- The start: choosing a server (remembered servers, an address typed with
  the TV's keyboard, a page's address such as `https://tv.example.net/login`
  included, Not encrypted for plain http away from home),
  signing in with a six-character code and a QR code of the server's link
  page that renews as it runs out, or a name and password, and the problems
  (can't reach, not set up, too old for this TV, signed out from another
  device). The last sign-in comes back on launch once the server's ID is
  checked.
- The shell: the menu (Search, Home, TV Shows, Movies, Live TV when the
  server has it, Settings with the Inbox count, and who is signed in) on the
  top-level screens, sections on Home and pages on what opened them, each
  screen remembering its place, Return walking back and asking before
  leaving at Home, Hold OK as a shortcut, the remote's media, channel and
  number keys, and a dialog with Try again now when the server stops
  answering.
- Several servers, from 2.0.0: the rail's account button opens Servers (the servers
  this TV has, the current one marked, Add a server, Manage servers). OK on
  another one switches at once, with "Now on …" for a moment; one that
  doesn't answer leaves the app where it was, with Try again; one signed out
  here opens its sign-in. Settings › Account & devices › Servers has each
  server's page and Remove this server…. Search looks in every server this
  TV is signed in to, names the server under a title from another one, and
  switches to it when that title is opened. Up to 12 servers, kept on the
  TV only.
- The data layer: the web app's own queries and event table over a bearer
  client per session, a fresh cache per server and account, media tokens
  for pictures, and live updates over `GET /api/events`.
- The kit the screens are built from, in plain CSS for Chromium 85.
- The player engine in [`player/`](player/README.md): the AVPlay adapter
  with tracks, live streams and backgrounding; one conservative QN90D-class
  profile; the file, recording and trailer player (heartbeats, directives,
  Automatic, skip, the next episode, Still watching, held seeking with
  thumbnails, WebVTT cues, OpenSubtitles, recovery and token renewal); and
  the Live TV player on the shared tuner controller. It has unit tests with
  fake players and servers only.
- Bixby, through Samsung's Voice Interaction API
  (`platform/samsung/voice.ts`): the app tells the TV whether it shows Home,
  a list, the player, Search or Settings; in the file player, play, pause,
  fast forward, rewind, skip and go to a time, start over, the next and
  previous episode, and subtitles on and off do what the remote and the
  player's controls do; and a card on screen can be chosen by its title or
  its place in the focused row ("the second one"). What the app doesn't
  take, the TV does its own way. Checked in the preview against a stand-in
  for Samsung's API, not yet on a TV.
- The TV's own Caption setting, read through Samsung's TvInfo API
  (`platform/samsung/captions.ts`) and never changed: while it is on, a play
  starts with subtitles on for a person who hasn't chosen (below). Checked
  in the preview against a stand-in, not yet on a TV.

The screens:

- Home in rows from its first screen: your rows in your order, Continue
  watching first when anything is in progress, the focused card's picture
  and words above its row and the next row's name and the top of its cards
  under it, then the end with Edit rows and the totals; a show's card counts
  the episodes left. Movies and TV Shows with their rows, sort, filters,
  chips, the eight-poster grid and the A–Z strip; See all and list pages.
- The movie page (versions, tracks, cast, the collection and More like this,
  Report a problem) and the one show page (the episode on top and its
  versions, season tabs with each season's choices on Hold OK, Mark watched
  up to here from servers at API level 52, missing episodes with requests,
  Notify me, Delete episode for admins); YouTube trailers inside the app.
- The player for files, recordings and trailer files: the controls, held
  seeking with thumbnails, Skip, the Next episode card, Still watching, the
  Audio and subtitles panel, Quality's menu with Stream details, Episodes, the
  administrator's stop.
  A file's chapters (from servers at API level 45) are marks on the bar, with
  the chapter's name over the seek thumbnail, and a held seek stops for half a
  second at each chapter's start, where letting go plays from it.
- Live TV: home, the guide with favorites, reminders and recording, the Live
  TV player with On now (Last channel first), Go to channel and the guide
  over the picture, which keeps playing in the guide's corner, Recordings,
  Reminders and the reminder banner.
- Search with the on-screen keyboard and the TV's own, On Live TV and requests;
  Your requests and the Inbox; Settings in groups, About listing the last
  playback errors.

The development preview labels nothing as AVPlay: its HTML video and Hls.js
adapter and its fictional server are left out of the TV build. All app assets
are bundled locally. `platform/samsung/public/config.xml` carries the store identity, chosen
on 2026-11-20 and never to change: package id `cPFf0iV3Li`, application id
`cPFf0iV3Li.WatchMyMedia`, signed with the maintainers' Samsung author
certificate.

## LG

The LG TV app: a packaged webOS web app for 2024 and later LG TVs (webOS 24,
whose web engine is Chromium 108), the same app as Samsung's with LG's
half. It needs the same servers. Its store identity is `appinfo.json`'s id,
`media.watchmy.client` (`platform/lg/public/appinfo.json`), at 3.7.0 with
the Samsung app.

### Where it stands

Built on 2026-11-24 and checked in the browser preview; **not yet run on an
LG TV**, so everything below that a TV decides is a claim to check there.

- **Playing**: the TV's one video element. HLS goes through hls.js on Media
  Source Extensions rather than webOS's own HLS, which LG documents without
  the tags the server's playlists use; a resume starts loading where it
  resumes; the buffer is bounded at 60 MB. Files go to the video directly.
  Audio track changes are the server's, as a new stream. The profile claims
  MP4 and MKV, H.264 and HEVC (8 and 10 bits) to 4K, AAC, AC-3 and E-AC-3 to
  5.1, HDR10 only where the TV says it shows it, and no DTS, Dolby Vision or
  HDR10+ (`platform/lg/profile.ts`).
- **The remote**: Back is key 461 (`disableBackHistoryAPI`), the arrows, OK
  and the media keys of LG's conventional remotes; held keys are acted on
  every 100 ms. With nothing left to go back to, Back hands over to webOS
  (`platformBack`), which asks and goes to the TV's Home. LG gives apps no
  channel or number keys: Up and Down open On now on the channel before or
  after in the live player, Left on the Last channel, and Go to channel is a
  button there and in the guide, its pad taking focus.
- **The Magic Remote's pointer**: pointing focuses, a click presses, the
  wheel steps through a row or down a page (on Home, a row up or down), and
  while the pointer shows, rows have arrows at their ends, a focused card has
  a More button (its Hold OK actions), Home's focused row has buttons beside
  its name that move a row up or down and a click on the next row brings it
  up, and the player and the guide over the live picture have a Back button.
  The player's controls have more to point at than they draw, 96px high with
  no gaps, and a click outside Quality's menu closes it.
  Over the player's bar, the pointer shows the picture, the time and the
  chapter under it, and a click plays from there.
- **The TV's own calls** (`platform/lg/webos.ts`), made through the system
  objects webOSTV.js wraps rather than a copy of LG's library: the model and
  webOS version for Settings › About and the devices list, whether it shows
  HDR10, coming forward when opened again (`handlesRelaunch`), and asking
  the TV not to start its screensaver while something plays, which LG
  doesn't document for web apps: where the TV refuses, full-screen video
  keeps it away by itself and a paused screen may dim. And its Closed
  Captions setting, read from the settings service (`captionEnable`) and
  followed as it changes, never written: while it is on, a play starts with
  subtitles on as on Samsung's. Its caption size (`captionSize`), read and
  followed the same way, is the app's Normal subtitle size: "small" and
  "large" move Normal one of the app's steps, and the person's Smaller,
  Larger or Largest scale from it. Settings says so beside Normal.
- Words: "LG TV" and "Back" wherever Samsung's say "Samsung TV" and
  "Return". Storage is its own (`watchmymedia.webos.*`).

To check on the TV: which headers its requests send (Samsung's sent no
`Origin`), HLS through hls.js at 4K and with 5.1 sound, HDR10, seeking,
Home and back mid-play, the pointer and a held arrow's pace, Back at Home,
the screensaver call, the Closed Captions setting and caption size, a YouTube trailer (YouTube refused another LG app's
framed trailers for three months in 2025), launch time and memory, and that
every Luna call still answers with its `requiredACG` (the Luna access groups
its calls need, which LG's store requires from webOS 27, and which a webOS 26
TV holds an app to once it has the list). It declares `systemconfig.query`
and `settings.query`: LG's table gives them for the system properties and
the caption settings, and what it says of webOSTV.js's `deviceInfo` puts
the HDR check's `getConfigs` under `systemconfig.query`. It names no group
for the screensaver's `tvpower` calls, and the webOS 26 Simulator neither
checks the list nor has `tvpower`.

In LG's webOS TV 26 Simulator (2026-12-22) the packaged page's requests
carry no `Origin`, and `Sec-Fetch-Site: cross-site` only to a server at an
https or loopback address; to a plain http address they carry neither, as
the QN90D's did. Its writes with a body (the password sign-in, starting
and claiming a pairing) say `Content-Type: application/json`. The server
takes a password sign-in from such a page because it is JSON, and counts
its pairing starts as the address's own. Older servers refuse it at an
https or loopback address with a 403, and the password form then says that
server doesn't take a password from this TV. Keep the sign-in's body JSON
from the API client: without that content type the server refuses it.

## Fire TV

The app for Fire TVs on Vega OS, Amazon's own system on its newer sticks,
which runs no Android apps: this app in the WebView of a small Vega app
([vega/](../../vega/README.md)). It is numbered with the Samsung and LG apps
(`TV_APP_VERSION` in `session/device.ts`). It needs a server at API level 50
or newer (WatchMyMedia 3.5.0).

Run on Amazon's Vega Virtual Device on 2026-12-25; **not yet on a Fire TV**.

- **Signing in** is by code only: the page's requests say `Origin: null`, as
  any web page's can, and a server refuses a password from there. A server
  below API level 50 answers nothing the page may read, which looks the same
  to a page as a wrong address. So the app asks once more in a way that only
  tells whether anything is there, and then says the server needs
  WatchMyMedia 3.5.0 or newer.
- **Servers and sign-ins** are kept in IndexedDB, whose writes go to the disk at
  once (`platform/vega/kept.ts`). The WebView writes
  `localStorage` about five seconds late, so pulling the plug just after
  signing in would have lost the sign-in.
- **Playing**: the page's one video element, with hls.js for HLS and files
  directly, as LG's app does, with a smaller buffer for sticks with 1 GB of
  memory. The profile claims what the WebView says it plays, and nothing
  else (`platform/vega/profile.ts`).
- **The remote**: Back, the arrows, OK, play/pause, rewind and fast forward
  reach the page; digits, CH ▲▼, next, previous and Info, on remotes that
  have them, reach it through the shell. The remote that comes with a stick
  has no digits, so Go to channel is a button, as on LG. A held key's repeats
  are marked as such and its presses timed by the page's clock, neither of
  which Vega does (`platform/vega/keyEvents.ts`).
- **Typing**: Vega opens its keyboard for an OK let go in a field that
  already has the focus, so a field takes it as OK goes down
  (`typing.focusOnPress`).
- **The screensaver**: Vega gives apps no way to hold it off. It keeps the
  screen on itself while the page's video plays.

To check on a Fire TV: HEVC, HDR10 and 5.1 sound, which the Virtual Device
can't play; long plays at 4K and memory; HDMI switched away and back; Home
and back mid-play; the screensaver after a pause; Alexa's play, pause and
seek; and a YouTube trailer.

## Run the browser preview

On the fictional server, from `web/`:

```sh
pnpm install --frozen-lockfile
pnpm dev:tizen
```

`pnpm dev:webos` previews the LG build the same way, where the mouse stands
in for the Magic Remote's pointer, and `pnpm dev:vega` the Fire TV one, without its shell; its
fictional server is at API level 50, and takes no password. Open <http://127.0.0.1:5186/?fakes>. Its server, Lakeside, is at the
prefilled address; its code signs in by itself after a few seconds, and the
password form takes Sam and `watching`. `?fakes=away` adds a remembered
server away from home over http; `?fakes=servers` opens signed in to
Lakeside on a TV that has three more servers (Cabin, with titles of its
own; Den, which never answers; Attic, signed out here), for Servers, a
switch and Search across servers; `?fakes=onecard` opens on Lakeside with
Cabin, away from home and sharing some of its titles, and Den, which never
answers, for one card across servers (search, Home, Movies and TV Shows, a
title's versions on each server); `?fakes=old`, `?fakes=setup` and
`?fakes=expire` show the start problems. `?fakes=member` signs in a member
instead of an admin; `?fakes=empty`, `scanning` and `unreadable` give Home's
empty states; `?fakes=pick` has nothing in progress, so Home opens on the
row after Continue watching, and `?fakes=latecontinue` is `onecard` with
nothing in progress on Lakeside, so Cabin's Continue watching arrives 2.5 s
late above where Home opened; `?fakes=onerow` has one row alone; `?fakes=longtitle` starts Continue watching
with a title too long for one line, and
`?fakes=homeloading` never answers for Home; `?fakes=player` makes the player step down in Automatic, stop
one play for the administrator, end one's conversion part way (it starts
again at its place), fail another and ask Still watching early;
`?fakes=nolistings` and `?fakes=notv` give Live TV without listings and
without access, and `?fakes=notuner` one whose channels can't play; `?fakes=savefail` refuses every change to the account's
settings, `?fakes=nosettings` doesn't answer for them, and `?fakes=seerr`
carries requests out through Seerr. Sam has three watchlists (Watchlist,
Halloween and With the kids); `?fakes=nowatchlists` is a server too old to
keep them, where the app offers none. The fake server answers API level 35
(level 34's cast members' titles, Remove from Continue watching, the
libraries' counts and combined filters, recordings' New and watched; and
level 35's Boost dialogue, Reduce loud sounds, the person's subtitle size
and subtitle timing, with 0.8 s later set for everyone on every file's SDH
track); `?fakes=level34` is a server without level 35's, and
`?fakes=level33` one from before level 34, where those screens behave as
they did. `?fakes=nextup` is a server at level 40, whose Continue watching
leads with the next episode of a show and has a New one further along, and
`?fakes=formats` one at level 41, whose Home titles lead with Movies or TV
Shows and whose rows of titles take the format chosen in Settings › Home
rows. `?fakes=ratings` is a server at level 43 with review scores on:
movie and show pages carry RT, RT Audience, IMDb, Metacritic and, for some
films, Letterboxd, with titles that have only IMDb's and none (Glass
Orchard and Lantern Street, Copperline and Northfield Precinct), and
Home's titles lead with their first score. `?fakes=ai` is a server at level 44 with the AI
features on: a question in the player, Ask in Search and a show's Recap answer after 12 s, so
each wait shows, and past eight seconds says the model is still working; `?fakes=ailong` is the
same server with every answer and story so far longer than its panel. `?fakes=uptohere` is a server at level 52,
whose episodes offer Mark watched up to here under More. `?fakes=soundfail` refuses a sound setting's change and
`?fakes=timingfail` a subtitle timing's. `?tvapis`, with or without `?fakes`, puts a
stand-in for Samsung's voice API and Caption setting, and for LG's settings service, in front of the app:
`window.__wmmTv.voice('onskipforward', 30)` calls a callback as Bixby would and returns the app's answer,
`window.__wmmTv.captions(true)` turns the TV's captions on for the next play, and
`window.__wmmTv.captionSize('large')` changes LG's caption size (`small`, `standard` or `large`). Nothing on the network is asked: every
other address fails as an unreachable server would. There is no media to play,
so the player shows its screens over a simulated stream.

Against the synthetic fixture server, from the repository or worktree root,
with ffmpeg, Go, Node 24 and pnpm 9 available:

```sh
python3 deploy/samsung/fixture.py
make build
WATCHMYMEDIA_DATA_DIR="$PWD/data/samsung-prototype" \
  WATCHMYMEDIA_HOST=127.0.0.1 WATCHMYMEDIA_PORT=27686 \
  WATCHMYMEDIA_DISCOVERY=false WATCHMYMEDIA_TMDB_API_KEY='' \
  bin/watchmymedia serve
```

This is a dedicated fixture on port 27686. Check that the port is free first.
In another terminal at the same root, after the scan finds the three samples:

```sh
deploy/fixture/fixture.sh accounts http://127.0.0.1:27686
python3 deploy/samsung/fixture.py --seed
cd web
pnpm install --frozen-lockfile
pnpm dev:tizen
```

Open <http://127.0.0.1:5186>. Keep its prefilled address: Vite proxies `/api` to
this dedicated fixture. The sign-in screen names this page's own address, which
serves no link page: open the server's at <http://127.0.0.1:27686/link> in
another tab instead, sign in as the fictional viewer from
`deploy/fixture/fixture.sh`, and approve the code shown.

For Live TV with a real stream, run the fictional tuner and listings in
place of that fixture, on the same port (`cd server && go run
./cmd/livetvfixture -dvr -port 27686`), and sign in with a password as
Fixture Admin or Fixture Viewer (`fixture-password`). Open the preview at
a host name of its own, such as <http://tv.localhost:5186>: a browser
sends `localhost` and `127.0.0.1` cookies from any port, and the server
reads a stale session cookie before the media token in a stream's
address, so every playlist and picture is refused (401). The TV's page
has no cookies.

Use the arrows and Enter, or a mouse. Escape or Backspace is the remote's
Return, PageUp and PageDown are CH ▲▼, and the digits are the number keys.
Enter on a field types in it; Enter, Escape or ▲▼ finish. Sign out from
Settings to revoke the TV's session. Stop both temporary servers with Ctrl+C
afterward. Never point automated tests at a personal server.

The local proxy is a development convenience. It cannot establish packaged-app
CORS, Fetch Metadata, HTTP/HTTPS or native media-request behavior.

## Build and validation

From `web/`:

```sh
pnpm typecheck
pnpm lint
pnpm test
pnpm build:tizen
pnpm check:tizen
pnpm build:tizen-core
pnpm build
pnpm build:receiver
WMM_TIZEN_TEST_SERVER=http://127.0.0.1:27686 pnpm vitest run tv/live.test.ts
```

`build:tizen` writes the unsigned app (`index.html`, assets, icon and manifest)
to ignored `web/dist-tizen/`, as one classic deferred script with no
`crossorigin` attributes. The package loads from `file://`, where module scripts
can be refused: in desktop Chrome the earlier module build ran nothing from
`file://`, while this one starts. `pnpm dev:tizen` still serves modules. `pnpm check:tizen`
then fails a build that Chromium 85 can't load: a missing file, a module script,
or JS or CSS newer than Chrome 85 that the build leaves as written
([deploy/samsung/bundle.py](../../deploy/samsung/bundle.py)). CI's `samsung` job lints,
tests, builds and checks the app, and keeps the unsigned build as an artifact; the
core build and the live test stay local. The optional core build writes to ignored
`build/samsung/core/`; it cannot be installed as an app. The live test requires
loopback port 27686 and the dedicated server name before any sign-in or writes.
It revokes its test device and approver sessions afterward.

From the root:

```sh
make agents-check
python3 -I -m unittest discover -s deploy/samsung -p '*_test.py'
```

Verification, 2026-11-19: the TV app's 141 unit tests (the shell,
session, kit and player engine), types, lint, `build:tizen`, `check:tizen`,
the core build, the web and receiver builds and `make agents-check` pass. In
the browser preview on the fakes, at 1280×720: a typed address, the code
signing in by itself, the password form with a wrong and a right password,
Home's rows (card by card, the run of ◀ stopping at the first card, a single
◀ opening the rail), each section from the rail and Return to Home with
focus where it was, the player route, the leave dialog, Sign out, and the
too old, unreachable (with Not encrypted) and signed-out problems. The
fixture server and the live test were not run for this checkpoint. A real
remote, the TV's keyboard, screensaver, suspend and wake, AVPlay and the
packaged app's networking remain unverified on a TV.

Several servers, 2026-11-20: 368 unit tests pass. In the browser preview
at 1280×720, on `?fakes=servers` and against two throwaway servers with
different libraries (the second reached through a small local proxy that
drops `Origin`, `Sec-Fetch-*` and cookies, as the TV's requests arrive):
Servers from the account button and Return back to it, a switch both ways,
a server that doesn't answer and Try again, a sign-in on a server signed
out here and Cancel, Add a server to its last step, Remove, Sign out moving
to another server, an address already added being refused, and Search
finding a word on both servers, opening the other server's title, playing
it (in that server's Activity only), searching again with one server
stopped, the lines for a server signed out here and for the current server
answering late, and Try again. Not on a TV: a real remote, the
packaged app reaching two servers, and AVPlay after a switch.

## Packaging and testing on an LG TV

From `web/`, with LG's CLI (`npm install -g @webos-tools/cli`, 3.2.6 or
later, Node 20 or later):

```sh
pnpm build:webos
pnpm check:webos
pnpm package:webos
```

`build:webos` writes the app (`index.html`, the one classic script and
stylesheet, `appinfo.json`, `icon.png` at 80 px and `largeIcon.png` at
130 px) to ignored `web/dist-webos/`. `check:webos`
([deploy/lg/bundle.py](../../deploy/lg/bundle.py)) runs Samsung's Chromium
108 checks on it and then LG's own. `package:webos`
([deploy/lg/package.py](../../deploy/lg/package.py)) has `ares-package`
check the app, writes `build/lg/media.watchmy.client_<version>_all.ipk` and
reads it back. The `.ipk` is unsigned: Developer Mode installs it as it is,
and LG signs what its store accepts. CI's `lg` job does the same and keeps
the `.ipk` as an artifact, and each release attaches it as
`WatchMyMedia-<version>-lg-tv.ipk`, with the unsigned Samsung app beside it
([docs/releasing.md](../../docs/releasing.md#releasing-the-tv-apps)).

On a TV, each step with the maintainers' go-ahead: install LG's Developer
Mode app from the TV's store and sign in with the LG developer account; in
it, switch Developer Mode on and the key server on, and note the TV's
address and passphrase. Then `ares-setup-device` adds the TV (port 9922,
user `prisoner`), `ares-novacom --device <name> --getkey` fetches its key
with the passphrase, `ares-install --device <name> build/lg/<the .ipk>`
installs it, `ares-launch --device <name> media.watchmy.client` opens it and
`ares-inspect --device <name> --app media.watchmy.client --open` opens
Chrome's inspector on it. A Developer Mode session lasts up to 1000 hours;
when it runs out, apps installed in it are removed.

## Packaging for Fire TV

From `web/`:

```sh
pnpm build:vega
pnpm check:vega
pnpm package:vega
```

`build:vega` writes the page (`index.html`, one classic script and one
stylesheet) to ignored `web/dist-vega/`. `check:vega`
([deploy/vega/bundle.py](../../deploy/vega/bundle.py)) runs Samsung's checks
at Chromium 130, then checks the shell's `manifest.toml` and the icon.
`package:vega` ([deploy/vega/package.py](../../deploy/vega/package.py)) needs
Amazon's Vega SDK and puts the page in the shell and makes the packages.
[vega/README.md](../../vega/README.md) has that, the version and build
number, and the Virtual Device. CI's `vega` job builds and checks the page.

## Signing and testing on a Samsung TV

Done on 2026-11-20 with a 2024 QN90D. In order:

1. **Developer Mode on the TV.** On 2024 and later TVs the code goes in the
   Apps screen's own settings (its gear), not the Apps screen itself, where
   older TVs take it: open Apps, then its settings, and enter 1 2 3 4 5 with the remote's 123 number
   pad, or SmartThings' remote with its number pad on. Switch Developer mode
   on, enter this computer's address as the Host PC IP, and restart the TV
   fully (hold the power button until the logo shows). Port 26101 opens about
   a minute after the TV starts.
2. **A Samsung certificate profile.** Only Tizen Studio's Certificate Manager
   with Samsung's certificate extension makes one: install the IDE
   (`web-ide_Tizen_Studio_*_macos-64.dmg` from download.tizen.org; the
   command-line-only SDK has no Certificate Manager, and VS Code's Tizen TV
   extension makes only Tizen certificates, which retail TVs refuse), add
   **Samsung Certificate Extension** from its Package Manager, then in
   Certificate Manager: **+**, Samsung, TV, a profile name, a new author
   certificate (the maintainers sign in with their Samsung account and keep
   the password), and a new distributor certificate with the Public privilege
   and the TV's DUID (`sdb shell 0 getduid`, or the TV's Support menu). The
   files land in `~/SamsungCertificate/<profile>/`; back them up, since every
   store update must be signed with the same author certificate. They expire
   after a year.
3. **Sign** the built app, naming that SDK's `tizen`:

   ```sh
   python3 deploy/samsung/package.py --profile PROFILE --app web/dist-tizen --tizen ~/path/to/tizen-sdk/tools/ide/bin/tizen
   ```

   It refuses incomplete apps, symlinks and signing material, and writes
   `build/samsung/watchmymedia-samsung-tv-<version>.wgt`.
4. **Install and launch** with that SDK's tools: `sdb connect <TV address>`,
   `tizen install -n <the .wgt> -s <TV address>:26101`, then
   `sdb -s <TV address>:26101 shell 0 debug cPFf0iV3Li.WatchMyMedia`, which
   prints a port for Chrome's inspector (`sdb forward tcp:<local> tcp:<port>`,
   then `http://127.0.0.1:<local>/json`). If `sdb connect` keeps failing while
   port 26101 answers, `sdb kill-server` and connect again.
5. **A server at API level 32**, 1.8.0 or newer: a release, or one built from
   `main` running the synthetic fixture above with `WATCHMYMEDIA_HOST=0.0.0.0`,
   on the home network only for the test, discovery off, and stopped afterward.

What the first session on the QN90D found:

- The signed package installs and starts in about 2.3 s to first content, with
  about 10 MB of JavaScript memory.
- The app's requests carry **no `Origin` and no `Sec-Fetch-*` headers** and no
  cookies, only the bearer token. Pairing, sign-in, browsing, playback and
  progress all returned 200. (API level 32's exemptions are not what let this
  TV through; they cover a runtime that does send those headers.)
- AVPlay played MKV with HEVC and E-AC-3, and MP4 and MKV with H.264 and AAC,
  directly from the file, picture and sound confirmed on the TV; and a 480p
  conversion, as HLS with HEVC video, picking up where the direct play left
  off. Seeking (applied on key-up), WebVTT subtitles in time, resume, Continue
  watching and watched marks, and the remote's keys all worked.
- A second session found that Tizen loads YouTube's player in an iframe only
  where `<tizen:allow-navigation>` names YouTube; without it the frame stayed
  on `about:blank` and the trailer screen said it couldn't reach YouTube.
- The second session also tried Home and back. Samsung's `restore()` brought a
  direct play back unprepared at 0:00, so a play sent to the background is
  let go and opened again where it was, paused, as an HLS play always was.
  AVPlay lands a seek in a file on the keyframe *after* the frame asked for
  (9 s late in a test clip with 10.4 s between keyframes, and ⏪ from just
  past a keyframe landed on it again), so the engine seeks once more, one
  usual keyframe gap back, whenever it lands past. Home
  and back then came back paused 3 s before where it left, and a resume
  landed before the saved position with one seek, playing 3 s after the
  server's answer. Each seek before the first frame took about 3 s there.
- Not yet tried there: image subtitles.

A third session, after the TV had updated to Tizen 9, chased a report that a
run of ⏪ and ⏩ presses froze the app, lowered the quality and then closed it:

- Each `seekTo` holds the app's JavaScript until AVPlay has landed, 1.3 to
  2.5 s on this TV (3.5 s once), and the second seek after landing past the
  frame doubles it; presses made meanwhile wait their turn. AVPlay says
  buffering and buffering complete before the seek's success callback, and
  now and then buffering again 50 ms after it, for about half a second. The
  engine counts all of that as the seek's, and so does the stall count for a
  second after a seek lands; counted as stalls, they had Automatic leave the
  original for a conversion after a few quick seeks.
- `prepareAsync` on an HLS master playlist listing 21 or more subtitle
  renditions holds the app's JavaScript inside AVPlay until the TV closes
  the app, about 20 s later; 20 played, however long the playlists. Files
  with 40 or more subtitle tracks are common, so the server lists at most 16
  in this app's playlists. The app draws subtitles itself from the decision's
  tracks and never shows a rendition, so its Subtitles menu still lists
  every track.

Do not broadly trust `Origin: null` on the server. HDR, certification and
more model groups are still to do.

Samsung references: [certificate setup](https://developer.samsung.com/smarttv/develop/getting-started/setting-up-sdk/creating-certificates.html),
[TV testing](https://developer.samsung.com/smarttv/develop/getting-started/using-sdk/tv-device.html),
[remote keys](https://developer.samsung.com/smarttv/develop/guides/user-interaction/remote-control.html),
[screensaver](https://developer.samsung.com/smarttv/develop/guides/fundamentals/setting-screensaver.html),
[AVPlay](https://developer.samsung.com/smarttv/develop/api-references/samsung-product-api-references/avplay-api.html).
