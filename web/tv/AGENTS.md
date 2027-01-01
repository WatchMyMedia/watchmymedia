# TV app

Read the root and `web/AGENTS.md` first. This is the TV client for makes of
TV that run packaged web apps: one app, built once for each make, to match
the Android TV app's features, Live TV included. Samsung's is a packaged
Tizen web app for Chromium 85 (2022 TVs) that plays with Samsung's AVPlay; LG's is a
packaged webOS web app for the Chromium 108 of webOS 24 that plays through
its video element, with hls.js for HLS, and answers the Magic Remote's
pointer; Fire TV's, for Vega OS, is this page in the WebView of a small Vega
app (`vega/` at the root) and plays as LG's does. It is its own entry, not the browser app or the Cast receiver.
[README.md](README.md) is for people: running it, building it, packaging it,
and the TV steps still to do.

## Makes of TV

What one make gives the app is its platform: `platform/<make>/index.ts`
exports `platform`, a `TvPlatform` (`platform/platform.ts`): its ids and
words (the TV's name, the back key's name in hints), the names it keeps in
the TV's storage, its key codes, its own APIs (start, leaving, the
screensaver, the model), its player and its device profiles. Shared code
imports `platform` from `platform/current.ts` and never from a make's
folder; each build swaps that module for its make's (`tvPlatform` in
`../vite.tv.config.ts`), so a bundle carries no other make's code. Type
checks and tests see Samsung's.

- **A difference between TVs goes into the platform object**, not into an
  `if` in a screen. A new word, key or call that differs is a new field on
  `TvPlatform`, filled in by every make.
- **Samsung's ids and storage names never change**: `id` `tizen`, the store
  identity in `platform/samsung/public/config.xml`, and the storage names in
  `platform/samsung/index.ts`, which hold every Samsung TV's servers and
  sign-ins (`platform/samsung/samsung.test.ts` pins them).
- The player engine (`player/`) takes the make's player and profiles from
  the shell, through its context; it imports no platform.
- **LG's store identity** is `platform/lg/public/appinfo.json`'s `id`,
  `media.watchmy.client`, which never changes after the first upload. Raise
  its `version` with `TV_APP_VERSION` and Samsung's `config.xml`
  (`platform/lg/lg.test.ts` holds them together). Its `requiredACG` lists
  the Luna access groups the app's calls need, from LG's ACG guide:
  `systemconfig.query` for
  `luna://com.webos.service.tv.systemproperty/getSystemInfo` and
  `luna://com.webos.service.config/getConfigs` (whether the TV shows HDR),
  and `settings.query` for `luna://com.webos.settingsservice/getSystemSettings`
  (the captions). `getConfigs` isn't in the guide's table, but the guide
  gives `systemconfig.query` alone for webOSTV.js's `deviceInfo` up to
  1.2.5, which reads the same configs through `getConfigs` and nothing
  else. The guide names no group for
  `luna://com.webos.service.tvpower/power/registerScreenSaverRequest` or
  `responseScreenSaverRequest`, so none is declared for them: a TV that
  checks the list may refuse them, and the screensaver then comes as it
  would. LG's store takes no app without the field from webOS 27, and once
  an app has one a webOS 26 TV refuses any call whose group it leaves out,
  so a new Luna call adds its group: `platform/lg/lg.test.ts` holds the
  list to the calls the app makes, and `pnpm check:webos` fails on a build
  without one. The webOS 26 Simulator (1.5.0) can't try it: it doesn't
  check the list (one without `systemconfig.query` still had
  `getSystemInfo` answered) and has no `tvpower` service. Only a webOS 26
  TV in developer mode shows whether every call still answers; a refused
  call answers `Denied method call` with `returnValue` false.
- What differs on LG, all from the platform: no number keys (`numberKeys`:
  Go to channel is a button in the live player, and its pad takes focus);
  the pointer (`pointer`, below); held keys acted on at most every 100 ms
  (`repeatMs`; webOS repeats 40 times a second); and Back with nothing left
  to go back to handed to webOS (`backAtHome()`, `webOS`'s `platformBack`),
  which asks and leaves, as LG's checklist asks, where Samsung's app asks
  "Leave WatchMyMedia?" itself.
- **Fire TV's store identity** is the shell's `vega/manifest.toml`'s `id`,
  `media.watchmy.client`, which never changes. Nothing in `vega/` has a
  version: its packaging reads `TV_APP_VERSION`, so raise that with the two
  files above and nothing else.
- What differs on Fire TV, all from the platform. `passwords` is false: its
  page asks with `Origin: null`, from which a server refuses a password, so
  the form and its button are left out. `server` asks for API level 50, and
  `refusesUnread` says that an older server can't be told from a wrong
  address by its answer; `AppSession.connect` then knocks (a `no-cors`
  request, whose answer isn't read) and the start screen says which it is
  (`UnreadServerError`). `kept()` is where servers and sign-ins go: IndexedDB
  with strict durability, read once at the start, since the WebView writes
  `localStorage` seconds late and a pulled plug would lose a sign-in
  (`platform/vega/kept.ts`). What isn't worth that (`wmm.tv.*`, the last
  channel) stays in `localStorage` on every make. `typing.focusOnPress` puts
  the focus in a text field as OK goes down, since Vega opens its keyboard
  only for an OK let go in a field that has it. `platform/vega/keyEvents.ts`
  sets a key event's `repeat`, which Vega leaves false on a held key, and
  its `timeStamp`, which Vega gives in nanoseconds, before the app hears it.
- **Fire TV's shell** (`vega/`) does only what a page can't: it hands the page
  the TV's facts and the keys Vega tells only it, and closes the app when
  asked. `platform/vega/shell.ts` and `vega/src/bridge.ts` are the two sides
  of that and change together; `platform/vega/vega.test.ts` tests both.

## Rules

- **Screens follow the maintainers' designs.** Where a Samsung design
  isn't drawn yet, follow the Android TV one it adapts. Take colours,
  sizes and shapes from the kit's tokens
  (`ui/tokens.css`), never new hex values in a screen.
- **The API** goes through the web's own client and query options
  (`../src/api/client.ts`, `../src/api/queries.ts`), which the session points
  at its server (Data, below). No hand-typed `fetch` replies; a query that is
  missing is added to `../src/api/` for both apps.
- **No server text on screen.** `ApiError.message` carries the server's
  `detail`, which can name paths or tokens. Words come from
  `ui/problemWords.ts` (by kind and status) or the screen's own copy. The
  one exception is an AI reply's `failure.detail`, which the server writes
  as whole sentences for a page to show and which never holds a key: it
  goes through the web's `failureCause` (AI features, below).
- **Never log or show** session tokens, pairing secrets, media tokens, full
  media URLs or certificates. Only a media token ever goes in an address, and
  only for the server's media routes on the signed-in server (`session/media.ts`).
- **Chromium 85 is the floor** for Samsung, the engine of 2022 TVs (LG's is
  webOS 24's Chromium 108): no `crypto.randomUUID` (use `getRandomValues`, as
  `session/device.ts` does, or `randomId` from `../src/lib/randomId.ts`;
  `pnpm lint` refuses `crypto.randomUUID`), `replaceChildren`,
  `structuredClone`, `Object.hasOwn`, `findLast`, `toSorted`,
  `Promise.withResolvers`, `AbortSignal.timeout` or other later APIs, unless
  `fills.ts` adds it (it adds `at`); no CSS `inset` holding a `var()`,
  `aspect-ratio` (give a height, or a `::before` with a padding-top), `:is`,
  `:where`, `:has`, `@layer`, the `translate`, `rotate` and `scale`
  properties, `color-mix`, `oklch` or nesting. Tailwind v4's CSS is beyond
  it, so this app is plain CSS. `pnpm check:tizen` catches some of this, not
  all, and reads only the built style sheet: `inlineStyles.test.ts` holds
  styles set from the script (`style={{ … }}`, a move's frames) to the same.
- **Only `transform`, `opacity` and `background` change over time**, in
  transitions and keyframes: anything that lays the page out again on every
  frame drops frames on a TV. A new slide, nudge or pulse also gets a
  `prefers-reduced-motion: reduce` rule in the same sheet, after its own, that
  turns it off; a focused card's growth and fades stay. `motion.test.ts` holds
  the sheets to both.
- **Logic outside React**, tested with Vitest: rules that decide something go
  in a `.ts` file with a test beside it, as the web's `../src/lib/` does.
  Reuse `../src/lib/` (clock, images, screenRows, browseOptions, liveTV, the
  play rules) rather than copying; split a browser-bound module's pure part
  out when the TV needs it.
- **Server security stays as it is** for the preview: the Vite proxy is a
  development convenience, not evidence of packaged TV networking. API level
  32 is what lets a `file://` page pair and send bearer requests. A
  password sign-in from the packaged page, sent as JSON with
  `Origin: file://` or none, passes the server's cross-origin check as its
  own kind; older servers refuse it at an https or loopback address, and
  `signInWords` then says the server doesn't take a password from this TV,
  by the refusal's type (`cross-origin-refused`) or, from a server before
  the type, its fixed words, never shown. This app
  needs level 32 (`REQUIRED_API_LEVEL` in `session/session.ts`) and keeps no
  branches for older servers. A feature from a later level turns on by the
  server's `apiLevel` and asks an older server nothing: watchlists, from 33
  (`useWatchlistsOn()` in `screens/watchlists/`), so the screens that use
  them call no watchlist query below it; and level 34's (`session/features.ts`,
  `useLevel34()`): a cast member's titles (the `person` route), Remove from
  Continue watching (a card's Hold OK), the libraries' counts, combined
  filters and Rated (`gridQuery` sends one filter and no rating below it),
  and recordings' New, watched and time left. These use the web's own
  calls (`personQuery` and `itemsQuery` in `../src/api/queries.ts`,
  `hideFromContinueWatching` in `../src/api/watch.ts`); another server's grid
  pages go through `fetchItems` with that server's client. Level 35's
  (`from35()`): Boost dialogue and Reduce loud sounds, the person's subtitle
  size and subtitle timing, in Settings › Audio & subtitles and the player's
  Audio and subtitles panel. Their rules are the web's (`../src/lib/sound.ts`,
  `../src/lib/subtitleSize.ts`, `../src/lib/play/subtitleTiming.ts`); the
  engine changes the sound (save, then reload where it is) and keeps the
  timing, which its cue lookup subtracts. Below 35 the TV keeps its own
  subtitle size (Playback › On this TV), and from 35 writes it up once to a
  person who has never chosen one, which the server says by leaving the size
  out (`session/subtitleSizeMove.ts`). Level 38's (`from38()`): an admin
  can limit what a person watches. The app gets no screen for it and never
  says limits exist: what is outside them is absent from every reply, and a
  title outside them answers 404, as a missing one does.
  `session/viewer.ts` asks `GET /api/auth/me` for the person's `maxQuality`
  (`meOn(source)`, the play's server's, since another server's account has
  its own), where the player's Quality and Settings' Default quality stop
  (`player/qualityCap.ts`), and
  refetches what the shared event table leaves alone when `library.changed`
  names no library (`libraryId` 0), which the server sends one person when
  their limits are saved (`invalidateEverythingTheySee`), with Live TV's
  capabilities and the request options, which a rating limit turns off. A movie or show
  page answered 404 says it isn't here any more, with Back only
  (`titleGoneWords`); the cache doesn't ask again after a 404 (`retryOnce`).
  Level 40's (`from40()`, `useNextUp()`): Home asks with `nextUp`
  (`tvHomeQuery(nextUp)` and `tvHomeAsk` in `../src/api/queries.ts`, each
  other server by its own level), and Continue watching offers the next
  episode of each show, played from the start. Every surface words a next
  card through the web's `../src/lib/nextUp.ts` ("Next · S02 E05 · 44 min",
  Play, no bar, no From the start), and the one-card merge never puts
  another copy's place on one (`mergeContinue`).
  Level 41's (`from41()`, `useRowFormats()`): a row of titles can be
  drawn as posters or wide cards. Settings › Home rows offers Show as wide
  cards or Show as posters in a shown row's panel when the layout entry's
  `styles` holds both, and names the format at the end of the row's line;
  a save sends `style` for that row alone (`savedPlacements` in
  `screens/settings/homeRows.ts`), so every other row keeps its saved
  format and a server below 41, which refuses fields it doesn't know, is
  sent none. Home's built-in titles lead with what the row holds ("Movies ·
  Recently added"): headings draw the parts as sent, and the places that
  name a row alone (Home's kicker over the focused card, See all's
  title) take the part after the dot, the part before it below 41
  (`rowCategory` in `screens/browse/homePages.ts`). A card's line and the
  kicker follow the row, not the card's shape: the release date only in
  Recently released (`posterLine`).
  Level 43's review scores need no gate: a server below it, or one with
  ratings off, sends none, and the screens draw TMDB's score as before. A
  movie's or a show's `ratings` go on a line of their own under the facts
  (`ScoresLine` in `screens/details/DetailParts.tsx`, with `pageScores` from
  `../src/lib/score.ts` saying, as on the web, whether TMDB's star stays at
  the end of the facts), which takes no focus and links nowhere; Home's panel
  ends a title's facts with its `leadRating` (`leadFact`, from the same file).
  Episodes keep TMDB's score. The scores arrive in the replies the screens
  already load.
  Level 52's (`from52()`): Mark watched up to here, a row of an episode's
  More (`screens/details/upToHere.ts`), and the only part of acting on
  several titles this app has: a TV selects nothing. The server says how
  many it marks (`throughQuery`, asked once More shows the row) and marks
  them (`bulkWatch` with `through`), both the web's own calls in
  `../src/api/bulk.ts`. The app asks once before marking, with focus on Mark
  watched, because a remote can't reach a note's Undo; so it offers none and
  drops the reply's undo token. The row isn't on a special or on the show's
  first episode, which have none before them, and it marks on the current
  server only, as the season's and the show's marks do.
- **Samsung's store identity** in `platform/samsung/public/config.xml` is permanent: the widget id,
  package id `cPFf0iV3Li` and application id `cPFf0iV3Li.WatchMyMedia` never
  change, and every update is signed with the same Samsung author certificate.
  Raise `version` there and `TV_APP_VERSION` together for each store update.

The player engine is `player/` ([README](player/README.md)): screens import
`player/index.ts` and nothing else from it. It reuses the web's rules in
`../src/lib/`, takes its API client, media URLs, clock and Player as a
context, and imports nothing from the shell's folders.

## Architecture

| Folder | What |
|---|---|
| `app/` | The shell: `main.tsx` starts the platform and makes the session, the input and the one Player, then `app/App.tsx` shows the start screens or the signed-in `app/Shell.tsx`. Routes, the screens stack, focus and keys |
| `platform/` | Each make's platform (above): `samsung/` has Tizen's calls (`tizen.ts`), its key codes, the AVPlay adapter, its device profile and `platform/samsung/public/config.xml`; `hls/` is the player LG's and Fire TV's makes share, hls.js on a video element |
| `session/` | Everything about servers and accounts: typed addresses, remembered servers, pairing and password sign-in, the signed-in session (client, cache, media token, events), switching between servers, and asking a server other than the current one (`peers.ts`) |
| `ui/` | The kit: components, `tokens.css` and `kit.css`, and their pure helpers (`problemWords`, `qr`, `railBadge`, `tones`) |
| `screens/` | One folder per feature: `start/` (server, sign-in, problems), `servers/` (the Servers panel, Settings' Servers pages, the note after a switch), `browse/` (Home, libraries, See all, lists), `details/` (movie and show pages, YouTube trailers), `player/`, `live/`, `search/`, `requests/`, `settings/` and `watchlists/` (the title pages' button, Save to watchlist, a card's actions, the Watchlists screen and a watchlist's page) |
| `player/` | The player engine (above) |
| `fakes/` | The fictional server for the browser preview and tests |

### Routes and screens

`app/routes.ts` is the one place routes live: the `Route` union (a name and
its parameters), the `PlayRequest` the player route takes, and `ROUTES`, which
maps each name to its screen component, its rail section (for the sections)
and `chrome: 'full'` for screens without the rail. A feature adds a variant to
`Route`, an entry to `ROUTES` and its screen in its own `screens/` folder.
Screens are `({ route }: ScreenProps<'movie'>) => …` and take everything else
from hooks.

The stack (`app/nav.ts`): Home is at the bottom, sections sit on Home (the
rail makes it [Home, section], going back to a section still open), pages
stack on what opened them, and the section in gold is the nearest below.
Only the top screen is drawn; coming back draws it again from the cache and
puts focus back where it was. From a screen, `useNav()` gives `push`,
`replace`, `openSection`, `back` and `play(request)` (the player route).

Return goes, in order: an open modal (Dialog, SidePanel) closes; an overlay
(a Banner's dismiss, the open rail) takes it; the screen's own `useBack`
handler (newest first); then the stack pops; at Home, the first row's first
card, and from there "Leave WatchMyMedia?" (Stay focused). The start screens cancel what is under way, then ask before
leaving.

### Focus and keys

Focus is the remote's, kept by `app/focus.ts` from markup:

- `data-focus="<id>"` on everything focusable (a `button`, or a field): an
  id stable across redraws, unique on the screen. Cards in a row or grid use
  `<group>/<item key>`; the kit does this.
- `data-scope` splits the page: `rail`, `content` and `modal` (focus stays
  inside the newest modal). Only ◀ with nothing left of it in the content
  opens the rail; ▶ from the rail goes back where focus was.
- `data-group="<id>"` remembers its last focused child: focus coming in from
  outside goes back to it (rows remember their card). `useGroupMemory(id)`
  reads it, for drawing around it on the way back.
- `data-row` makes ◀ ▶ go card by card in order; a quick run of ◀ stops at
  the first card (the row gives, the rail pulses), a single ◀ there opens the
  rail. `data-clip` on a row's viewport keeps cards scrolled out of view from
  being targets.
- `data-autofocus` marks where a screen starts without a memory.
- `aria-disabled="true"` dims an item and keeps it focusable, as Samsung
  asks, so a press can say why (`Button`'s `why` shows a note that takes no
  focus). `data-skip` is for the few things the arrows pass over (an A–Z
  letter with no titles); `disabled` takes an item out entirely.
- A focused card in a row or grid (a `data-index` cell) that leaves the
  page, as when its title goes from a reply the server sent again, hands
  focus to the card now in its place, else the one before it
  (`cardInPlaceOf`); when its whole row went, to what is nearest on screen,
  once the screen has had 150 ms to put focus somewhere itself (Home does).
  A `ProblemScreen` drawn in place of a page that had focus focuses its
  first action.
- While a screen has nothing focusable yet (it is loading), focus parks on
  the rail's current section with the rail closed (`data-parked`), and moves
  to the screen once it draws something; ▶ goes to the screen, any other
  arrow opens the rail, Return goes on as if the rail weren't there.
- The input marks the focused element `tv-pressed` while OK is held: the
  pressed state.

Each stack entry keeps a `FocusMemory` (the last item, and each group's
child); the shell restores it when the screen is drawn again.

A remote that points (`platform.pointer`, LG's Magic Remote) is
`app/pointer.ts`'s `PointerInput`. Focus stays the remote's: moving the
pointer over a `data-focus` element focuses it (`FocusEngine.pointAt`, only
in the newest modal while there is one), a click presses it as a browser's
click does, a click on nothing leaves focus where it was, and the wheel
steps as the arrows would (a card along a row, a row elsewhere; inside
`data-wheel-rows`, as on Home, always a row). Only a
pointer that moved counts, so a row sliding under a still pointer focuses
nothing. While it shows, `<html>` has `tv-pointer`: rows and grids hold
still while the focused card is in view (`rowWindow`'s and `gridWindow`'s
`keep`), and what only a pointer needs draws (`.tv-pointer-only`): a row's
arrows, a card's More (its Hold OK), Home's buttons that move a row up or
down, the player's Back and the Back of the guide over the live picture. None of them takes focus, and nothing needs the pointer.
`usePointerMove` lets a player bring up its controls when it moves. A control
over the video has more to point at than it draws, 96px high and with no gap
to the next, in a row, a prompt's answers and Up next alike; a menu's
choices are 76px high and touch, and a click outside the menu closes it
(`screens/player/controlsCss.test.ts` holds the sizes).

Keys are named actions from one table (`app/keys.ts`): `up`, `down`,
`left`, `right`, `ok`, `hold`, `back`, `playPause`, `play`, `pause`,
`stop`, `rewind`, `fastForward`, `previous`, `next`, `channelUp`,
`channelDown`, `previousChannel`, `digit` (with `digit`), `minus`, `info`,
`guide`. The codes the remote sends are the platform's (`keyCodes`), and
its `start()` asks the TV for the keys it must (Tizen: the media, channel
and number keys). Hints name the back key with `BACK`, never a word of
their own. The preview maps Escape and Backspace to Return, PageUp and PageDown
to CH ▲▼, and the digit keys. OK counts on keyup; Hold OK fires once after
500 ms (Tizen repeats keydown) and never also clicks.

A screen takes keys with `useKeys(handler)` (return true to keep the key)
or `useBack(handler)`; inside a Dialog or SidePanel they are the modal's.
What nobody takes moves focus (arrows), clicks the focused element (OK) or
sends it Hold OK, which kit parts take as `onHold` (`useHold(ref, fn)` for
your own). A field typed with the TV's keyboard is `ui/TextField.tsx`: OK
opens the keyboard, and the field keeps its own keys while typing.

### Data

On sign-in, `session/active.ts` makes an `ActiveSession` and attaches it:
the web's `api` becomes its bearer client (`setApiClient`, `credentials:
'omit'`), the auth scope moves on, and it brings a fresh `QueryClient`, so no
cache crosses servers or accounts. Screens then use TanStack Query with the
web's options: `useQuery(homeQuery)`, `useQuery(movieQuery(id))`, mutations
from `../src/api/*.ts`. `useSession()` gives the session (`server`,
`account`, `isAdmin`, `api`, `client`, `queryClient`, `onServerEvent`).

Server events (`GET /api/events`) arrive through `session/events.ts`, a
fetch reader with the bearer header that reconnects with backoff, and
invalidate queries through the table the web shares
(`../src/api/eventInvalidation.ts`); a new event that changes cached data is
added there, for both apps. `session.onServerEvent(name, fn)` is for
anything else (a reminder banner). A 401 anywhere ends the session: the app
shows "This TV was signed out" and forgets the token.

Sign-in, servers and the start problems are `session/session.ts`
(`AppSession`), drawn by `screens/start/`. `useApp()` gives its commands to
the signed-in app too: `switchTo(id)`, `addServer()`, `remove(id)` and
`signOut()`; `useAppState()` redraws a screen as they change things.

### Several servers

This TV keeps up to 12 servers by server ID (`session/servers.ts`), each
with its own sign-in, and the app is on one of them. Nothing ties them
together but this list, which stays on the TV.

- **One session takes over from another.** `switchTo` asks the other
  server which one it is (5 s at most), checks its kept sign-in, readies a
  new `ActiveSession` (`ready()`), and only then attaches it and detaches
  the old one. Until that moment nothing has changed, so a server that
  doesn't answer, or isn't the one remembered at its address, leaves the
  app where it was: `switching` in the signed-in state says why, and
  Servers draws it with Try again. Keep that order in anything new: attach
  the new session before the old one is detached, never the reverse
  (`detach()` leaves the queries' client alone once another session has it).
- **Flows that start from the signed-in app keep its session alive**
  underneath: Add a server, and the sign-in of a server signed out here.
  Return walks back to the app (`cancel()`), on the screen it was on: the
  shell keeps each session's stack. A server being added is remembered only
  once it is signed in to, and the address of a server this TV already has
  is refused there (`AlreadyAddedError`): it is switched to from Servers.
- **A typed address** is read by `session/address.ts` as the Android and
  Apple apps read it, with the same table of cases in each one's tests:
  change all three. Its failure words go by the address (`addressFailed`):
  a name that didn't answer, or one that only works on the server's own
  network. Fixing it clears the failure and keeps the TV's keyboard open.
- **`arrival`** in the signed-in state is how the app came to a session:
  `switched` shows "Now on …" for 4 s (a note that takes no focus), `added`
  the last step of Add a server, and `open` builds the stack a search
  result asked for (Home, Search with the same words, the title). A session
  says it once.
- **A sign-in only ever goes to its own server.** Every call to another
  signed-in server goes through its `PeerServer` (`session/peers.ts`): a
  bearer client of its own for that server's address, never the session's
  `api`, whose every request first waits for the server to say, without a
  token, that it is the one remembered (`bearerClient`'s `beforeSignIn`).
  Its pictures use its own media token. The session keeps one `PeerServer`
  a server (`session/peerRegistry.ts`, `usePeers()`), so each is asked once
  however many screens use it. Anything new that reaches another server
  goes through a `PeerServer` too.
- **One card across servers** (API level 34 on the current server; a
  server below it takes no part): a title several servers have is one
  card, matched by TMDB id (an episode by its show's, season and number),
  and the server is chosen when it plays. Search merges its rows
  (`mergeResults`); Home's Continue watching and the rows each server
  builds the same way come from every server, one card a title, rows on
  screen never moving (`screens/browse/oneCardHome.ts`); Movies and TV
  Shows merge each server's grid a page at a time
  (`screens/browse/mergedGrid.ts`, `useMergedGrid.ts`); a title's page asks
  the other servers for its copies (`screens/details/useCopies.ts`) and the
  button after Play opens them grouped by server (`copies.ts`,
  `showCopies.ts`, `CopiesPanel.tsx`), the choice kept per title on the TV
  (`session/chosenCopies.ts`), Resume from the latest place on any server.
  A title only another server has opens in place: routes and plays carry
  `server`, the page reads through `useSource()` and the `SourceContext`
  (`useMediaUrls`, `routeOn`, `playOn`) and `session/sourceQueries.ts`, and
  a play uses that server's client so its progress stays there. Every
  server gets 4 s and one that doesn't answer is left out, said only where
  the boards draw it. Requests, reports, follows, watchlists and the
  season and show marks stay the current server's.
- **Search across servers** is `screens/search/crossSearch.ts`:
  `CrossSearch` asks the others (4 s each, 30 s before one that failed is
  asked again, a keystroke cancels the calls out) and `mergeResults` orders
  what is drawn: the current server's titles, then each other server's in
  Servers' order, added only when every server before it has answered or
  failed, so a card on screen never moves. With other servers to list, the
  current one gets the same 4 s (its late answer is dropped). `searchLines`
  gives the lines under the results: a server that didn't answer has Try
  again; one this TV is signed out of, or one too old for this app, says so
  and isn't asked (`serversLeftOut`); when none answers it is the plain
  "Search didn't work". Only library titles cross servers; suggestions,
  Live TV and requests stay the current server's. A result from another
  server opens in place, without switching the app.
- **Words and rows** for all of it are `screens/servers/serverRows.ts` and
  `screens/search/searchResults.ts`, tested beside them. A server is called
  by its name, never "the server". The Android and Apple apps say the same
  things in the same words: change one, change all three.
- **Focus.** The rail's account button opens Servers and gets focus back
  when Return closes it (`Modal`'s `returnFocus`). The focus geometry
  prefers an aligned card to a wide line nearer by, so a full-width line
  among cards (Search's Try again) needs its own ▲ ▼ rule; don't rely on
  geometry to reach one.

### Home

Home (`screens/browse/HomeScreen.tsx`, its rules in `homePages.ts`) is the
person's rows from the first screen, in their order, then the end (Back to
the top, Edit rows and the totals). It opens on the first row drawn:
Continue watching when anything is in progress, unless the person moved
it; a row with nothing in it isn't drawn, and the server's pick (`hero`)
never is. The focused card's picture and words (`cardPanel.ts`) fill the
top and follow focus along the row; on Continue watching and On now, where
OK plays at once, a keys line says what OK and Hold OK do (`keysLine`),
hidden while the pointer shows. The focused row's name is at 548 px (a row
of posters at 407, so both end at 908) and the next row's name and the top
of its cards are always at 940 (`trackTops`, `trackShift`). ▲ ▼ move a row,
focus first and the rows sliding after, a held key's repeats swallowed;
only the focused row and those beside it are drawn, and only the focused
one takes focus. Return goes to the first row's first card, then on to the
shell. A row that empties while it has focus gives its place to the row
after it (`itemAt`). With the pointer, the round buttons beside the row's
name and the wheel move a row, and a click on the next row's slice brings
it up. On now's Hold OK offers Record and See the guide (`CardActions`).

Every movie and show card takes its marks from `titleMarks`
(`screens/browse/titleMarks.ts`): a movie's bar while part watched and its
tick once watched; a show's count of episodes left from two up, a bar for
the share of its episodes watched while it is started and not finished,
and the tick once every one is. No movie or show card says New, and no
card on Home does; episode cards elsewhere keep theirs. A server below API
level 34 sends no counts, so its shows get neither count nor bar.

### The kit

`ui/` components, all keyed by `id` (their `data-focus`):

- `Rail` (the shell draws it on the top-level screens: icons inside the safe
  area, the current section marked by a gold bar; with focus a drawer with
  labels and the account row, which opens Servers), `Button` (76px pills:
  `primary` burgundy, `ghost` grey, `glass` grey over a picture, `danger`;
  `icon`, `busy`, `onHold`, `disabled` with `why`; an icon-only one shows
  its `label` under focus), `KeyHints`, `Brand` (the reel), `Icon`, `Tip`,
  `Clock` (top right).
- Pictures: `Icon` draws the set the web app and the Cast receiver share
  (`../src/lib/icons.ts`), asked for by idea (`restart`, `trailer`,
  `watched`); a screen never draws its own. A picture alone carries its
  name for screen readers and shows it in a `Tip` under focus, or under
  LG's pointer for a pointer-only button. Remote keys are `Key` and `Hint`
  (`ui/Keys.tsx`): a cap with the key's picture or the word OK, then what
  it does; the Back key's picture is the platform object's `backKey`. A
  score is `Score` (`ui/Marks.tsx`), the gold star and the number; a review
  site's is `ReviewScore` beside it, the server's label muted and its number
  bright ("RT 92%"), read as its spoken form, never a logo. A typed
  character doing a picture's job (▲ ▼ in a hint, ⌫ on a key, ★ before a
  score) fails `typedIcons.test.ts`, held to the web's cases.
- `Card` in `poster`, `wide`, `episode`, `continue` and `live`, with
  `progress`, `count` (a show's episodes left, a round gold count at the top
  right that moves left of the pointer's More), `badges` (words on the
  picture), `done` (the white watched tick),
  `selected` (a gold bar above it), `image` (with `fit` poster, a poster
  on a wide card for a title with no backdrop: at the left, over a
  darkened, blurred copy of itself, never cropped), `onPress`, `onHold`, and
  `server` for a title on another server (a line under the title). The
  `.tv-person` styles draw a cast member's round card.
- `Row` (title, `place` for a screen reader ("Row 2 of 7"), `end` at the
  heading's right, `items`, `itemKey`, `variant`, `renderItem(item,
  focusId)`, `dimPast`; `ROW_START_EVENT` takes it back to its first card): moved with a transform, the card before the focused
  one in view, only the cards near the view drawn; four 16:9 cards or six
  posters fit beside the rail, the next peeking. `Grid`: rows of 6 posters
  or 4 wide cards, only the rows near the focus drawn, `onLoadMore` near the
  end. `VScroll`: a vertical list moved with a transform (`align="start"`
  for one row a screen). `Chips`: chosen is a gold underline.
- `Dialog` (centred, 960px, `narrow` 820, never taller than the safe area;
  focus on the `safe` action, which Return also takes, or on the one marked
  `start`; a `foot` line under the actions), `SidePanel` (760px from the right, `wide` 960, `side`
  `left` for Servers; a `sub` line, an `above` part that stays over the
  body, and a `foot` that stays under it, where a panel's actions go;
  `bodyKey` takes the body back to its top) with `Option` rows (a radio
  for a choice, `next` for a chevron, `end` for words at the end) and
  `PanelLine`. Both bodies are a `ReadArea`, as is the Live programme
  panel's description, so nothing in a panel is cut to a few lines: words
  that run past it fade at the edge with more, become a focus stop drawn
  with the focus ring, show ▲ Read more while focus is outside, and move
  60% of the view a press (▲ from the actions goes in, ▼ at the end goes
  back to the action it came from). A body holding focusable rows is never
  a stop; it follows the focus. The arithmetic is `../src/lib/readArea.ts`,
  shared with the web app, and the keys `ui/readKeys.ts`; LG's wheel
  arrives as ▲ ▼ through the pointer, so the area has no wheel handler of
  its own. `Banner` (takes no focus: Return dismisses, Hold OK acts),
  `Skeleton`, `SkeletonText`, `SkeletonRow`, `ProblemScreen` (a title, why,
  the first action focused, a `foot` line), `TextField`, `QrCode`.
- `showNote(text)` (`ui/notes.ts`): a short note top right that takes no
  focus, drawn once by the app (`Notes`). A title page's notice (`useNotice`)
  is drawn in the same place: its `say` takes a note down, and a screen that
  shows a note takes its notice down first (`clear`).
- `leftWords`, `endsAtWords` (`ui/timeWords.ts`): "29 min left", "Ends at
  8:41 PM", the same on Home, the title pages and the player.
- `problemWords(error)` and `signInWords(error)` for failures.

The rules every screen follows, in `ui/tokens.css`: text and controls stay
inside the safe area (96px at the sides, 54px top and bottom; pictures run
to the edges); six type sizes (`--t-display` 68 to `--t-small` 22) and
nothing under 22px; one focus treatment, a 5px gold ring 5px off the item
with growth (`--grow-card` 1.08, `--grow-button` 1.05, `--grow-row` 1.025;
guide cells don't grow) and a shadow; selected is never a ring. Over the
video the players draw the ring themselves (Over the video, below). Burgundy
fills the main button and the avatar, gold is focus, progress, selection
and badges, orange a warning; the Recording and Live marks stay red. A title's page
and the players use the full width without the rail (`chrome: 'full'`).

What every app does the same way: a movie's first screen says its picture
and sound in one line in words (`titleQuality`, from the web's `qualityLine`),
never as tags, and no card or row panel names 4K or HDR; Delete is last in
More, in plain text, and only its dialog's own button is marked; the guide
opens on Favourites when there are some, otherwise All channels
(`openingFilter` in `screens/live/guideModel.ts`).

Sizes are rem at 16px for a 1920px-wide screen (`1rem = 100vw / 120`), so a
board's pixels divide by 16. Keep pictures cheap: `Card` decodes
asynchronously and lazily at fixed sizes; draw only what is near the view.

### Images and media

`useMediaUrls()` gives `imageUrl(tmdbPath, size)` (sizes from
`../src/lib/images.ts`: w342 for posters, w780 for wide cards) and
`mediaUrl(path)` for the server's own media paths (Live TV art, trickplay
sheets). Both add the session's media token, kept fresh by
`session/media.ts`, and only for the media routes of the signed-in server;
an address is reused until shortly before its token runs out, so a new token
doesn't fetch every picture again. The player engine signs its own streams
with the decision's token through `session.playerMediaUrl`. A picture from
another server (a search result's) comes from that server's `PeerServer`,
whose `media` holds its own media token.

### The player

`usePlayer()` is the app's one `Player` (the platform's on the TV, AVPlay on
a Samsung TV; the browser's video only in the preview; none in a desktop
browser). The player screens
make the engine's `FilePlayback` and `LivePlayback` for the session (one
each, released when the session ends) with `session.api`,
`session.playerMediaUrl`, `session.client` and the platform's `profiles`,
and draw their snapshots; `platform.holdScreenSaver()` keeps the
screensaver away while something plays. A live channel is kept while the
player or the Live TV guide shows it: each holds it with `useKeepLive`
(`screens/live/liveKeeper.ts`), and it stops a moment after the last lets
go, so the guide opened from the player, or Back to it, never stops it.
The guide moves the picture into its corner with `LivePlayback.place`
(AVPlay's display rectangle, the video element's box), and `place()` puts
it back. From API level 42 a change is one request (`replaces`), and the
channel left keeps playing on the player until the new session is ready;
then its last frame is held (`hold`) while the new stream opens. Below 42,
or when the server couldn't keep it, the old picture is held from the
pick. Neither TV plays two streams at once: AVPlay has one, and webOS
doesn't support two video elements playing together, so the new stream
can't load behind the old one as on the web.
The Last channel is kept on the TV per server and person
(`screens/live/lastChannel.ts`), and only a channel that played counts. The player route takes a `PlayRequest`; `nav.play(...)`
opens it.

A file's chapters (API level 45, the decision's `chapters`) are read once
per decision by `chaptersOf` in `player/chapters.ts`: a file with fewer
than two has none, and Live TV and recordings still being written never
have any, so those bars are as they were. The bar marks each chapter's
start after the first (`chapterStops`). A press of a seek key always moves
10 s and never jumps to a chapter. A held key's step stops at the first
start it would pass (`Scrub.press` in `player/seek.ts`), waits there
`CHAPTER_STOP_MS` (half a second) with the key still held, and then goes on
at the pace the hold has reached, the wait counting toward it. The scrub
state's `chapterStart` says it is at a stop: the step tag reads "Chapter
start", and letting go, or OK, plays from there as from any target. While
seeking, the chapter at the target is lit on the bar and its name sits over
the thumbnail, in a column kept inside the bar (`chapterColumn` in
`screens/player/scrubber.ts`). On LG, the pointer over the bar shows the
same at the time under it (`FilePlayback.hoverAt`, the state's `hover`),
and a click plays from there with no stops; any key clears it. The bar
takes only the pointer's own click (a click with `detail` 0, as OK makes
on a focused control, would seek to the start).

### Over the video

Both players draw their controls from one set, in `screens/player/`, styled
by `controls.css`; a new control, menu or prompt uses these and adds no look
of its own.

- `Control` (`Control.tsx`): a picture, a name and what it is set to,
  straight on the shade with no box, so the shade behind it (`Shade`) is part
  of what makes it readable: check a new place for controls over a white
  picture. Quiet words on the picture (the line under a title, Ends at, a
  key hint) are `--over-video`, never `--muted`, which is for the app's dark
  grounds; `controlsCss.test.ts` holds each at 4.5:1 there, so add a new one
  to its list. `main` is burgundy at rest: Pause, Skip, and the first answer of
  Up next and of a prompt. `open` tints it while its menu or panel is open,
  and one that can't be used is dimmed, takes focus and says why.
- The ring (`ring.ts`, turned on by `useRing()` in the player): one gold ring
  that goes round the focused control or menu choice wherever a `RingSpot`
  stands last among its siblings. It isn't an outline, which Chromium 85
  draws with square corners. It is three pieces moved and stretched, so
  nothing is laid out as it glides. It follows focus in the next frame, and a
  key pressed on the way starts from where it is.
- `ControlMenu`: a short list opened from its own control and drawn over it
  (Quality). The controls stay under it, stepped back. A file's Quality stays
  open on a choice and has Stream details last, which opens in a panel at the
  side; Return there goes back to that row. Live TV's closes on a choice, as
  a fixed quality tunes again at live. Audio and subtitles, Episodes and
  Stream details are panels at the side (`PlayerPanel`).
- `Prompt`: a question or a problem over the dimmed picture and its answers.
- Coming and going (`motion.ts`, `Slide`, `useSlide`): a piece names how it
  moves in the one table there, 150 to 250 ms, `transform` and `opacity`
  only. No key waits for it. What comes in is focusable from its first frame.
  What leaves is out of React's hands at once, and its own element stays as a
  picture with no focus ids, no roles and no pointer until it is out; opened
  again halfway, it carries on from there. It isn't copied: the browser would
  style and lay out the copy in the press that closed it. Nothing moves until
  the first play has begun, nor slides where the TV asks for less motion.
  `controlsCss.test.ts` fails on `will-change` in the players' stylesheets: a
  layer kept for later is memory a TV hasn't got.
- What a press costs (`drawn.ts`): asking where something is (`offsetWidth`,
  `getBoundingClientRect`, `scrollTop`, `getComputedStyle`) after changing the
  page has the browser style and lay it out before it answers, and giving
  something focus does too, which on a slow TV is most of what a press takes.
  So a press changes the page and gives focus once; whatever else needs to
  know where things are asks in `onceDrawn`, which asks for everyone in the
  next frame and only then changes anything, before it is painted. Don't read
  the layout in a layout effect or a `focusin` listener.
  `pressCost.test.tsx` counts the layouts for each press, in both players. A
  rule whose left side is any element (`* + *`) restyles everything beside
  what comes or goes, anywhere in the app: use `gap`.
- Focus never rests on nothing (`useKeepFocus`, in both players): when a
  control goes by itself while it has focus, focus goes to the one before it
  in its row, else to Pause. A panel or a dialog that closes says where focus
  goes; in a panel whose rows change under focus, the panel does.

`testing/remote.tsx` draws a screen for a test as the shell does, on the
fictional server, and presses the remote's keys; `holdMoves` stops every
move where the test wants it (`screens/player/controlsFlow.test.tsx`).

### Voice commands

Samsung's Bixby reaches the app through the platform's `listenForVoice`
(`platform/samsung/voice.ts`, Samsung's Voice Interaction API under the
`voicecontrol` privilege); LG's and the preview's do nothing. The app's
side is `app/voice.ts`: the state it reports comes from the screen on top
(`voiceStateOf`), the file player registers its commands while it shows
(`registerPlayerVoice`, answered by `screens/player/voice.ts` through the
same actions as its keys and controls), and a card is chosen from the cards
showing where keys go (`FocusEngine.cardsShown`), by its place in the
focused row or by its title, then pressed as OK presses it. Every command
the app can't take now answers false, so the TV does its own (for play,
pause and the seek keys it sends the remote's key). Subtitles turned on by
voice are picked as Start subtitles' On picks them
(`player/subtitlePick.ts`), and count as the person's own choice.

### The TV's captions

`platform.captionsOn()` is the TV's own caption setting: Samsung's Caption
through TvInfo (`platform/samsung/captions.ts`, read again when its change
listener fires), LG's Closed Captions through the settings service
(`Captions` in `platform/lg/webos.ts`, `captionEnable`, subscribed);
undefined in the preview and wherever the TV refuses. The app only reads
it: never TvInfo's `setMenuValue` or the settings service's
`setSystemSettings`. While it is on, a play starts with subtitles on, for a
person whose Start subtitles is the server's default (Forced only, with or
without foreign audio) and who hasn't chosen on this TV
(`session/captions.ts`): the server can't tell a chosen Forced only from
its default, so turning subtitles off in the player, by remote or voice, or
any choice of Start subtitles in Settings is remembered on the TV per person
and server (`subtitlesChosen` in `app/localSettings.ts`), and from then on
the person's settings decide. Picking another track keeps subtitles on, so
it doesn't count. The engine takes it as the settings' `captions` (the
languages to pick in): at a play's first decision it turns a track on where
the server left none or only a forced one (`captionSubtitle`), asks for it
again on every reload while the person hasn't picked, and burns an image
track in as it would the server's. The server's own rules are untouched: a
person's Start subtitles On or Off, a track handed over with the play, and
a pick in the player all come first. A show's tracks chosen on another
device aren't visible to the TV: a decision with no subtitle doesn't say
why, so the TV's captions can turn one on where that show was turned off
elsewhere, until the person turns it off here.

`platform.captionScale()` is the TV's own caption size against the app's
Normal, and `onCaptionScaleChange` says when it moves. LG's is the settings
service's `captionSize` ("small", "standard" or "large"), subscribed apart
from `captionEnable` so a TV that lacks one key still gives the other; its
"standard" is the app's Normal, and "small" and "large" are the app's own
steps either side (`captionScale` in `platform/lg/webos.ts`). Samsung's
TvInfo gives only on and off, so its scale is always 1. Subtitles are drawn
at `subtitlePx(size, scale)` (`player/subtitles.ts`): the person's size
still picks the step, scaled from the TV's Normal, in the player and in
both Settings previews (`useCaptionScale` in `app/captionScale.ts`). An
unknown or missing size is 1, the app's own 48 px. Where Normal follows the
TV (`platform.followsCaptionSize`, LG's), Subtitle size's row, its Normal
choice and its note say so (`subtitleSizeWords` in
`screens/settings/settingsWords.ts`); Samsung's words are unchanged. LG's
webOS 26 Simulator answers `captionEnable` alone whatever keys are asked,
so each subscription reads only its own key, and the size is untested
until a real LG TV.

### AI features

From API level 44 (`from44` in `session/features.ts`), while an admin has
turned AI on. `useAIStatus()` (`screens/ai/useAI.ts`) reads `user.ai` from
the auth/me the shell already loads, and is undefined below 44 or while AI
is off; an entry point shows only for a feature the server says is the
person's (`useFeature`), never greyed. Tonight's offer is the one
exception: the feature reads turned off until the person turns it on, so the
offer row the server sends is its own gate. With AI off nothing on any
screen changes. `ai.changed` reads auth/me again (`session/viewer.ts`); the shared
event table refetches the replies. A 403 `ai-unavailable` reads it again too
(`useAIRefused`), so the entry point goes. The calls, query options and
words are the web's (`../src/api/ai.ts`, `../src/lib/ai/`); `screens/ai/`
holds the TV's own words (`aiWords.ts`) and pieces.

- **An answer costs a call.** Ask and a question in the player are asked
  once: their queries are static, and the TV adds `retry: false` and
  `retryOnMount: false`, so a redraw, a reconnect, coming back or a refusal
  drawn again never asks again. Ask's answer, and what it became as filters
  came off (which asks the library, never the AI), are kept with the Search
  (`screens/search/askState.ts`). The player asks through `sceneAskCount`
  in `../src/api/ai.ts`, as the web does: an answer is kept for half an hour by
  its file, its three-second moment and its question, so Return and the same
  question again show it; Ask again, or a try that failed, is a new call.
- **No key is ever typed on a TV.** Settings › AI says whose key is used and
  where to add one (Settings › You › AI on the web or a phone).
- **Current server only**: Recap and questions in the player are offered
  for the signed-in server's titles, not a title playing from another
  server, whose AI status this TV doesn't read.
- **Failures are drawn in place**: the limit, a refused key, the provider
  failing or declining, unsure answers, each in the panel or row it belongs
  to, with Ask again or Try again where another call could help. A refused
  key takes the feature away, and the status saying so arrives before the
  answer is drawn: Search keeps a failed answer for the words asked
  (`askShown`) so it can say why, without Ask again.
- The answer's frame is a media route (`/api/files/{id}/frames/{ms}.jpg`,
  in `session/media.ts`'s list), so it is loaded with the media token.
- **A wait on a model looks the same everywhere**: a question in the
  player, Ask in Search and a recap being made draw `Waiting` (or its
  parts, `WaitLines` and `WaitingLine`, in `screens/ai/AIParts.tsx`):
  lines where the answer will be with a light passing along them, then
  what is being read with the spark breathing, which after
  `SLOW_AFTER_MS` adds `STILL_WORKING` (`../src/lib/ai/waiting.ts`, the
  web's too). Under reduced motion nothing moves. The light is a
  background moved along a few small lines and the spark's opacity and
  transform, which old TVs draw cheaply.
- **Calls that wait on a model get 130 s** (`MODEL_TIMEOUT_MS` and
  `MODEL_CALLS` in `session/client.ts`: a question in the player, Ask,
  and making a recap), longer than the server gives a model, so its own
  answer or failure arrives first; every other request keeps its 20 s.
- **Who is in a scene leads with the story**: the scene's words beside the
  frame, then each person's name, their story, and last, smaller and
  grey, what picks them out and how the answer knows (`personWords`). The
  panel is 900px wide for it.

Where focus goes:

- **Settings**: the AI group sits after Notifications. Its pane is the four
  switches in the TV's order (questions in the player, Recap, Ask, Tonight),
  each saved at once; the key in use and where to add one take no focus.
- **Search**: Ask's offer is the first group of the results column: Ask,
  then Search titles for these words (which turns the offer down for those
  words and focuses the first result); ◀ from either goes back to the
  keyboard. Once answered, the column is the filters (OK takes one off; ◀
  to the keyboard), the titles, the ways to widen, Ask again and the plain
  matches, and focus lands on the first of the titles, a way to widen, Ask
  again, the plain matches, then the filters. A keystroke brings the plain
  results back; the same words again show the kept answer.
- **A show's page**: Recap comes after Play and the copies in the top
  buttons, ringed gold after 14 days. OK opens the story at the side with
  Resume focused (Try again first when it failed); Return or Close goes back
  to Recap.
- **Home**: Tonight's picks are a row like any other, each card's words its
  reason, and the focused pick's words say AI picked it. Its offer takes the
  row's place: Turn on Tonight focused, then Not now; ▲ ▼ move between rows
  as ever.
- **The player**: the three questions are folded into one icon at the top
  left, named "Ask about this moment" as the hint under the buttons is. The
  icon is never a stop for the arrows: with the controls showing, ▲ from the
  buttons, the bar or Skip brings the questions out and lands on the one
  asked last, else the first (`openQuestions` in `FilePlayer.tsx`), so each
  costs the presses the row of three did, as `keys.test.ts` counts. ◀ ▶ move
  along them in order and stop at either end (`questionBeside`), and ▼ or
  Return folds them and goes back to the control ▲ left. Focus that moves
  anywhere else folds them too, and an answer closed by Resume leaves them
  folded. While they are out the shade behind them is deeper: their words
  have no box, and a bright sky may be under them. LG's pointer brings them
  out by resting on the icon and folds them a second after it leaves the
  group (`POINTER_FOLD_MS`); an arrow pressed on the icon goes to the first
  question, ▼ folds them. OK pauses and opens the answer at the right with
  Resume focused and the next question beside it. When the answer is longer
  than the panel, its words are a stop above Resume: ▲ reaches them, ▲ ▼
  move them, and ▼ at their end goes back to Resume. Resume, or the remote's
  Play, plays on and hides the controls; Return closes the answer and leaves
  the picture paused, with the questions out and focus on the one asked.
  While the answer is awaited, Resume keeps focus and Return stops waiting
  and plays on, as a hint beside Resume says; the answer is kept for that
  moment if it comes. LG's pointer clicks the questions and the panel's
  buttons, and its wheel moves the answer's words.

### Fakes

`pnpm dev:tizen`, then open `/?fakes`: `fakes/index.ts` puts a fictional
server (`lakeside.local`) in front of `fetch`, and refuses every other
address, so the preview reaches nothing on the network. It pairs by itself
after 8 s, signs in Sam with the password `watching`, and serves every
screen. `?fakes=away` adds a remembered server away from home over http;
`?fakes=servers` is a TV with four servers (`fakes/others.ts`): Lakeside,
signed in and current; Cabin, signed in, with a Home and titles of its own;
Den, signed in, which never answers; and Attic, signed out here.
`?fakes=onecard` (`fakes/onecard.ts`) is one card across servers: Lakeside,
Cabin away from home sharing some of Lakeside's titles (Dead Reckoning Bay
further along there, Harbor Lights with two episodes only it has), and Den,
which takes each request and never answers. `old`,
`setup` and `expire` give the start problems; the README lists the other
modes. The first registration of a route answers, so the order in
`createFakeServer` matters where two areas serve the same route. The TV build leaves the fakes out (`main.tsx` imports
them behind `import.meta.env.DEV`). A feature adds its routes in its own
`fakes/<area>.ts` (`server.route('GET', '/api/movies/:id', handler)`) with
its data, and registers it in `createFakeServer`. Every title and name in
them is made up, and there are no pictures. Saltmarsh's episodes have
named chapters and Harbor Lights' unnamed ones, at any API level.
`?tvapis` (with or without `?fakes`, `fakes/tvApis.ts`) puts a stand-in for
Samsung's voice API in front of the app, set up before the platform starts:
`window.__wmmTv.voice(name, ...args)` calls a callback the app set, as
Bixby would, and returns the app's answer. The TV build leaves it out.

## Commands

From `web/`: `pnpm dev:tizen` and `pnpm dev:webos` preview the Samsung and LG apps on port 5186, proxying only API
requests to the isolated fixture on port 27686 (open `/?fakes` instead for the
fictional server). `pnpm build:tizen` builds unsigned app contents for Chromium
108, as one classic deferred script without `crossorigin`: the package loads
from `file://`, where module scripts can be refused. Keep it that way, and keep
code free of `import.meta` beyond `import.meta.env`, which the build replaces.
Two real servers in the preview (one card across servers) need a Vite proxy
each: the server answers CORS only for the packaged app's own origin, so a
`localhost` page can't reach a second server directly. A scratch config that
imports `../vite.tv.config.ts` (with `mode: 'samsung'`) and overrides `server.port` and
`server.proxy` puts one in front of each throwaway server, and the second is
added by its proxy's address. This is how the preview reaches them, not how a
TV does. `pnpm build:tizen-core` bundles the core separately. `pnpm typecheck`,
`pnpm lint` and `pnpm test` include this entry. Run both existing web and
receiver builds when shared code changes.

CI checks this entry in its own `samsung`, `lg` and `vega` jobs, and the `web` job leaves it out
(`pnpm lint:web`, `typecheck:web`, `test:web`). The job runs `pnpm lint:tv`,
`pnpm test:tv`, `pnpm build:tizen` (types first) and `pnpm check:tizen`, and
keeps the unsigned build as the `samsung-tv-unsigned` artifact for a week. It
runs for this folder, `../vite.tv.config.ts`, `../vite.tizen-core.config.ts`,
`deploy/samsung/`, the `../src/lib/` and `../src/api/` code this entry may
import, the web's dependencies and configs, and the packed icon (`samsung` in
`deploy/ci/changes.py`). A new file outside this folder that only this entry
reads goes in `TV` there, or the web job starts for it and this one doesn't.

The `lg` job runs `pnpm build:webos` (types first), `pnpm check:webos` and
`pnpm package:webos` with LG's CLI (`@webos-tools/cli`, a fixed version
installed in the job), and keeps the `.ipk` as the `lg-tv-ipk` artifact for
a week. It runs for the same paths with `deploy/lg/` and the webOS icons
(`lg` in `deploy/ci/changes.py`).

The `vega` job runs `pnpm build:vega` (types first) and `pnpm check:vega`
for the same paths with `deploy/vega/`, the shell's manifest and the icon.
It makes no package: no runner has Amazon's Vega CLI.

`pnpm check:webos` (`deploy/lg/bundle.py`) runs Samsung's checks on
`../dist-webos/`, then LG's: `appinfo.json` with its id, a three-number
version, `disableBackHistoryAPI`, `handlesRelaunch` and a `requiredACG`
list, and an 80 px `icon.png` and 130 px `largeIcon.png`. `pnpm package:webos`
(`deploy/lg/package.py`) has `ares-package` check the app, package it into
`../../build/lg/<id>_<version>_all.ipk` and read it back.

`pnpm check:vega` (`deploy/vega/bundle.py`) runs Samsung's checks on
`../dist-vega/` at Chromium 130, the version in the User-Agent Amazon
documents for a Fire TV's WebView (the Virtual Device's is 144), then checks
the shell's `manifest.toml` (the id, the category, plain http to any address,
no privileges, no version) and the 512 px icon.

`pnpm check:tizen` (`deploy/samsung/bundle.py`) reads `../dist-tizen/`: one
classic script and one stylesheet, `config.xml` and `icon.png`, no module script
or `crossorigin`, and no JS or CSS newer than Chrome 85 that the build leaves
as written (`replaceChildren`, `structuredClone`, `Object.hasOwn`, `findLast`,
`toSorted` and the other copying array methods, `Object.groupBy`,
`Promise.withResolvers`, `Array.fromAsync`, the new `Set` methods, `inset`,
`aspect-ratio`, `:is()`, `:has()`, `@layer`, the single transform properties,
`color-mix()`, `oklch()`, `light-dark()`, nested rules). `pnpm check:webos`
runs the same checks at LG's Chromium 108. The build lowers syntax, never the
browser's methods, so a library update can break this too. Add an API to the
lists when one newer than Chrome 85 turns up, or to `fills.ts` when the app
needs it.

Signing, installing on a TV (Samsung's Developer Mode or LG's), and anything
in either store are separate steps the user takes or approves (README);
don't attempt them as part of browser checks.
