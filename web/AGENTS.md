# web/AGENTS.md

The web app (`src/`) and the Google Cast receiver (`receiver/`). Read the root
[AGENTS.md](../AGENTS.md) first. The web app is embedded in the server binary;
the receiver is deployed on its own to cast.watchmy.media.

## Commands

From `web/`. Node 24 and pnpm 9, as CI uses.

| What | Command |
|---|---|
| Install | `pnpm install --frozen-lockfile` |
| Dev server on :5173 (proxies `/api` to the Go server on :27587) | `pnpm dev`, or `make web-dev` from the root; start the server with `make dev` or a `server-*` launch config |
| Receiver dev server on :5174 | `pnpm dev:receiver` (launch config `receiver`) |
| Lint, types, tests and builds of everything here | `pnpm lint && pnpm typecheck && pnpm test && pnpm build && pnpm build:receiver && pnpm build:tizen && pnpm build:webos` |
| As CI's `web` job does: the web app and the receiver, not the TV app | `pnpm lint:web && pnpm typecheck:web && pnpm test:web && pnpm build && pnpm build:receiver` |
| As CI's `samsung` job does: the TV app alone, and the check that its Samsung build loads on the TV | `pnpm lint:tv && pnpm test:tv && pnpm build:tizen && pnpm check:tizen` ([tv/AGENTS.md](tv/AGENTS.md)) |
| As CI's `lg` job does: the LG build, its check and its `.ipk` | `pnpm build:webos && pnpm check:webos && pnpm package:webos` (`package:webos` needs LG's `ares-package`) |
| One test file | `pnpm vitest run src/lib/quality.test.ts` |
| Clear Vitest's caches, the module cache included (see Rules) | `pnpm exec vitest --clearCache` |
| Two dev servers against two backends in one browser | Give the second its own host name (`vite --host 127.0.0.1 --port 5291`, opened as `http://live.localhost:5291`): cookies don't separate by port, so signing in on one `localhost` port signs the other out |
| Regenerate the API types | `make gen-api` from the root (never `pnpm gen:api` alone: it reads a copy of the document the server writes) |
| Embed in the server | `make web` from the root |

`pnpm deploy:receiver` deploys the receiver to production. Run it only when
the user asks in this conversation; see Authority in the root file.

## Layout

| Path | What |
|---|---|
| `src/api/` | `client.ts` (the typed `openapi-fetch` client and `unwrap`), `queries.ts` (TanStack Query options per endpoint), per-area helpers; `schema.d.ts` and `openapi.json` are generated |
| `src/router.tsx` | Every route (TanStack Router, lazy page components) |
| `src/pages/` | One component per route; `settings/` and `activity/` hold their sub-pages |
| `src/components/` | Shared pieces, the player's controls and menus, settings sections |
| `src/lib/` | Logic without React, each file with a `*.test.ts` beside it where it has rules: formats, quality, pairing, episode routes, the play rules in `play/` |
| `src/cast/` | The Cast sender and `protocol.ts`, the messages both sides speak |
| `receiver/` | The receiver: CAF and Shaka, its own `tsconfig.json`, `vite.receiver.config.ts`, `wrangler.receiver.jsonc`, CSP in `receiver/public/_headers` |
| `tv/` | The TV app, built for each make of TV from one source: Samsung's (Tizen, Chromium 108, AVPlay; `tv/platform/samsung/`) and LG's (webOS 24, Chromium 108, its video element with hls.js, the Magic Remote's pointer; `tv/platform/lg/`); its own [guidance](tv/AGENTS.md), with its architecture, and [README](tv/README.md), with `pnpm dev:tizen` and `pnpm dev:webos` (`/?fakes` for its fictional server), `pnpm build:tizen` and `pnpm build:webos`; it reuses `src/api/` and `src/lib/`, so a change there runs its checks too; CI's `samsung` and `lg` jobs, not `web`, lint, test, build and package it; LG's TV tests and both stores are still to do |

## Rules

- **API calls** go through `api` from `src/api/client.ts` with the generated
  path types, and through query options in `src/api/queries.ts` so the cache
  keys stay in one place. Don't write `fetch` calls with hand-typed replies.
  The Samsung TV app uses the same options with its own bearer client
  (`setApiClient`; the web app never calls it), so they import nothing
  browser-only (no router, Tailwind, `EventSource` or `window` at load).
  What each server event refetches is one table both apps dispatch through,
  `src/api/eventInvalidation.ts`: a new event that changes cached data goes there.
  The web's stream (`useServerEvents` in `src/api/events.ts`) is opened for
  each sign-in and closed on signing out: an EventSource the server refuses
  with a 401 never tries again.
- **Pressing tests** (`*.press.test.tsx`) draw a page with `draw` from
  `src/testing/press.tsx` against a stand-in server (`fakeServer`). Its
  queries stay fresh as long as the app's (`src/api/queryDefaults.ts`),
  so a read that must reach the server, though the last is fresh, says
  `staleTime: 0`, and a test sees it when it doesn't.
  `draw` takes the app's own routes too, and draws them in its frame.
  A test that draws a player takes hls.js and the browser's video from
  `src/testing/standInVideo.ts` and says what they do.
  `draw` draws without the `StrictMode` that `src/main.tsx` wraps the app
  in, so an effect run twice, as React does in development, goes untested:
  a ref an effect's cleanup clears is set again by the same effect, and a
  test of such a page draws it inside `<StrictMode>`, as Away from home's
  address step's does.
- **What the frame asks on a timer** (`src/Layout.tsx`, Activity's head) is
  asked by every page left open, so the server keeps no line of it in the log
  the Log tab shows. `src/Layout.press.test.tsx` fails on a route that isn't
  marked `x-asked-often` in `src/api/openapi.json`; the mark is the server's.
- **Activity's pages** are made from the shared parts in
  `src/components/activity/`: one row for a viewing (`ViewingRow.tsx`), one
  table, one strip of figures, one closed panel and one filter chip
  (`Parts.tsx`), whose menu is `MoreMenu`; the chips for when, what,
  whom and which library are `WhenChip.tsx`, `FilterChips.tsx`,
  `PersonChip.tsx` and `LibraryChip.tsx`; the search box and the foot of a
  list read a page at a time are `ListParts.tsx`; how viewings were sent and
  why, a period's or one title's, is `HowPlayed.tsx`; the line that says how
  far back plays are kept is `KeptLine.tsx`; the devices, everyone's or one
  person's, are `DevicesTable.tsx`. A tab seen more than one way (History by
  its source, Stats as Watching, Playback or, for admins, Library and, on a
  server with Live TV, Live TV) starts
  with `TopLine.tsx`: a link to each view, with the view in the address, and
  what the one shown adds up to. A view keeps in the address what only
  another one uses, so going there and back changes nothing. A table the
  server sorts gives its columns a `sort` (`Parts.tsx`): the heading asks for
  an order, and the page never sorts, filters or adds up the lines itself;
  its tests draw stand-in lines in an order no column gives. While another
  choice is read the last answer stays drawn, faded: Stats' Library keeps
  what each was asked for with it (`asked`, `src/api/stats.ts`), and takes
  its words, figures and links to viewings from that, and only its chips and
  search box from the address.
  Stats' Library and a title's page in it (`Title.tsx`) are admins' alone,
  and only read and export: nothing on them changes a title or its files,
  and no wording suggests it. A title is out of the library when it has no
  `libraryId`; `gone` says only that none of its files is found, as while a
  drive is off. Its page is of all time, so its links to History carry no
  period; its address keeps the list's choices only for the trail back. A
  file's format is worded by File details' `versionTags`
  (`src/lib/titlePage.ts`), with the sound's own kind (DTS-HD MA) where the
  server names it. An
  IP address is always drawn by `Address` (`Address.tsx`), a button for who
  connected from it to an admin and words alone to anyone else. Where the
  server kept none, an admin reads `NoAddress` in its place (Not known, and
  for a play from away that it came through a proxy, with the guide; whose
  proxy isn't known there, so it never says the admin's), and
  Settings › Watch history names the proxy from the lookup's `hiddenBy`
  (`hiddenByWords`), saying what to check before the proxy is trusted and
  never to trust one that sends no `X-Forwarded-For`; a member reads no row
  at all. Its panel
  also says roughly where the address is and whose network it is on
  (`AddressPlace.tsx`), which the server looks up on its own disk once an
  admin turns that on, in Settings › Watch history or from the panel. The
  place is asked for only as the panel opens (`useAddressPlace` in
  `src/api/places.ts`), and again while the server fetches its databases. It
  is a town, or the part of a large city the database names, and nothing
  finer, said as "near" and as where the provider registers the
  address, never as where a person is. The one link out is a map's search for
  the town by its name (`placeOnMap`): no page shows, stores or links with
  coordinates, a postal code or the address outside the app. What comes of
  the lookup is told to a screen reader by a region that is on the page
  before its words are (a `role="status"` drawn empty, `sr-only` where the
  words are also drawn): most say nothing of one that comes with its words
  in it. A place is never
  shown without the credit its database's terms ask for, word for word
  (`PLACES_CREDIT`): the panel has it at its foot, and a page with a town on
  any of its rows gives those rows to `TownsCredit` (`PlacesCredit.tsx`),
  which draws it once under them. A row that has a network is worded from the
  whole row, `placeWords(row)`, `networkWords(row)` or `onNetwork(row)`, never
  from its `network` alone, so that it says the town (`near`) where the
  server sent one. A list
  whose rows go by themselves (Now playing) wraps them in `AddressesHeld`,
  so the panel outlives its row. The device a viewing was on, in the
  history, Stats or an address's panel, is drawn by `DeviceLink`
  (`links.tsx`), a link to its page for an admin. Now playing names a
  play's device in words: one playing for the first time has no page
  until that play is in the history. The pages' words are in
  `src/lib/activityWords.ts`, `viewings.ts` (rows), `oneViewing.ts`,
  `statsWords.ts`, `playbackWords.ts`, `titlesWords.ts` (Stats' Library and
  a title's page), `liveStatsWords.ts` (Stats' Live TV), `reasons.ts`, `peopleWords.ts`,
  `deviceWords.ts`, `addressWords.ts`, `logWords.ts` (with
  `logTail.ts`, the lines the Log keeps, and `logParts.ts`, the names a
  viewing's page and the URL need too) and `days.ts`: one module
  for each page or two, so no page loads another's. What the server decides
  they only say: which day a viewing falls on, that day's total, how many
  days a period is, and whether a viewing had trouble. A list told by day
  takes its day from `useToday`, which moves a page left open on past
  midnight; the Log's is its newest line's, where that is the later. A field that is absent is not known, and nothing is drawn for
  it: a device whose waits weren't kept says so, not that it had none. An
  address holds only what the server takes (`shared.ts`), so a page
  never checks it again. A number in Stats that opens History opens the
  viewings it counted, narrowed as Stats is (`inHistory`), and one that
  History can't be narrowed to opens nothing. Stats' Playback says where
  plays had trouble and leaves out what a wait was down to, though the server
  sends its guess (`cause`, and each day's `server` and `connection`);
  trouble is drawn in orange (`warn`). A button that goes with the press hands its focus
  on (`focus.ts`). A play that ends refetches everything of Activity but a
  list read past its first page, which waits until its reader is back at
  its top (`useReadAtTop`). Their tests draw
  the made-up household in `src/testing/household.ts`. A new tab is an entry
  in `TABS` in `src/pages/activity/ActivityLayout.tsx`, and
  `src/pages/activity/shared.ts`, which the router loads for every page,
  imports no component.
- **Logic in `src/lib`**, tested with Vitest; components render. A rule that
  decides something (which quality, which episode, whether a sign-in may
  continue) belongs in a tested function, not inline in JSX.
- **Panels that hold more than fits** (the player's side sheet, a drawer
  `Dialog`, About this programme, the guide's programme panel) keep their
  title and actions in view and scroll the part between them in a
  `ReadArea` (`src/components/ReadArea.tsx`): an edge fades while there is
  more past it, and once it runs past its room it is a keyboard stop named
  by its panel. Don't cut words in a panel to a few lines; `PlayerSheet`
  takes a `footer` for actions that stay. The rules are
  `src/lib/readArea.ts`, which the TV app's `ReadArea` shares.
- **Vitest's module cache** keeps each file it transforms in
  `node_modules/.vitest-cache` (`fsModuleCache`, on by default) and reuses
  it while that file's own text is unchanged. A test that reads other files
  through `import.meta.glob` is transformed with the list of files the glob
  found then: `src/lib/securitySettings.test.ts` reads the server's Go
  handlers that way, and locally it kept passing on the handlers as they
  were before a new guarded route, which CI, starting with no cache, failed
  on. After the files such a test reads change, and before the checks for a
  pull request, clear it with `pnpm exec vitest --clearCache`, or run once
  with `--no-fsModuleCache`. `--no-cache` doesn't touch it: that flag only
  stops the record of past results that orders test files.
- **Styling**: Tailwind v4 classes and the `@theme` tokens in
  `src/index.css`, no new hex values. Burgundy (`brand`) is only ever a fill,
  never text or a thin line (1.4:1 on the ground); gold (`accent`) marks
  progress, selection, focus and badges; orange (`warn`) is for warnings; red
  (`red-700` under white text, or a red dot) marks Recording and Live, those
  marks only, never a progress bar. The apps and the site use the same
  colours. Pages share the component classes
  in `src/index.css` (`btn`, `ib`, `chip`, `tab`, `seg`, `menu`, `meta`,
  `eyebrow`, `pill`, `tag`, `meter`, `panel`, the closed `tech` disclosure,
  `dl`, `rowh`, `tbl`, `wrap`); a time that moves on ("ends 8:41 PM") reads
  `useNow`. Inter is bundled (`@fontsource-variable/inter`): the server's
  content policy allows its own fonts only. Below `md` the sections are a bar
  at the foot of the window: check every page at phone width.
- **Pictures**: one for each idea, the same in the web app, the Samsung and
  LG TV app and the receiver, in `src/lib/icons.ts` (no React, so all three
  builds read it), drawn by `Icon` in `src/components/Icon.tsx`. Ask for the
  idea (`watched`, `restart`, `trailer`), never draw a new one beside a page,
  and give one picture one idea: the film is Movies, Trailer has its own.
  Only the pictures people know alone (play, pause, close, back, search,
  More, the settings gear and the like) stand without their word; every
  other one sits beside it. A button that is a picture alone is an
  `IconButton`, which won't compile without its name and shows it on hover
  and keyboard focus (`Tip`, for a link or a control whose words hide at
  phone width). A tooltip that isn't showing is `display: none`, never only
  see-through, which leaves it laid out and widens the page at phone width;
  one that shows is moved back inside the window. Recording, Live, New,
  Watched and a score are drawn once, in `src/components/Marks.tsx`. A typed
  character doing a picture's job
  (✕ ✓ ▶ ★ ↗, ‹ or › at a link's end, an arrow after a button's words, an
  emoji) fails `src/lib/typedIcons.test.ts`; › between two places and →
  between two values stay words. Cast and AirPlay are Google's and Apple's
  pictures, drawn where they are used.
- **Screens follow the maintainers' designs.** Don't restyle one in passing.
- **Plain `http://` LAN addresses** are how many people open the server,
  and they are not secure contexts: `crypto.randomUUID`, `crypto.subtle`,
  the clipboard, notifications and service workers are missing there. Make
  random IDs with `randomId` from `src/lib/randomId.ts` (`pnpm lint`
  refuses `crypto.randomUUID`), copy with `useCopy` from
  `src/components/useCopy.ts`, which selects and copies where the clipboard
  is missing and says what was copied or refused, and check `window.isSecureContext` before the rest.
- **`public/reminders-sw.js`** is the service worker that shows Live TV
  reminders and new episodes of followed shows (scope `/`). It handles no
  fetches, so nothing of the app is cached or served from it; keep it that
  way. Notifications, the worker and the Web Lock that lets one tab notify
  need a secure context: on plain `http://` LAN addresses reminders come as
  the in-app banner only, and new episodes not at all. New episodes'
  banner needs no permission, only a secure context; a hidden tab shows
  system notifications when they are allowed, and otherwise leaves the
  banner for when it is seen. A chosen
  notification opens only the paths `openablePath` in
  `src/lib/browserNotices.ts` lists. New episodes hold a lock of their own
  (a tab asking twice for one lock waits on itself); their check, cursor and
  words are `src/lib/newEpisodes.ts`, and when the holding tab checks is
  `src/lib/newEpisodeSchedule.ts`, outside React and with the last change in
  storage, so a redraw, a reload or another tab taking the lock still checks
  when the window ends. The layout draws
  the banners from one place in every page. A
  show's line is its one episode, the first to the last listed ("S3 E7 to
  E9"), or "From S3 E1" when more arrived than the feed lists, as on
  Android and Apple.
- **Web Push** (API level 45) brings new episodes to a browser with no tab
  open: Settings › You › Notifications' Even when WatchMyMedia is closed,
  off until turned on in each browser, and the list of the person's
  browsers with Remove. The server sends the push; `public/reminders-sw.js`
  shows it with the payload's `tag`, the one an open tab gives the same
  show's notice, so one replaces the other, and opens its `path`. A type
  the worker doesn't know is left alone. The words, the row's states and
  the steps that turn it on and off are `src/lib/webPush.ts`, with the
  browser and the server passed in so tests stand in for both; the hook is
  `src/components/useWebPush.ts`. A subscription made with another key
  (the server was restored from a backup) is ended before subscribing
  again, or the browser refuses, and one made for a refused request is
  ended again. Safari on an iPhone or iPad has push only in a web app on
  the Home Screen, so a tab there says how to add one. The built-in
  browser blocks notifications, so it can't subscribe: to check the
  states there, stand in for `Notification.permission`,
  `Notification.requestPermission` and `PushManager.prototype` on the page,
  then open Settings through the app's links. The server takes a stand-in
  subscription with real P-256 keys (`crypto.subtle`) at a push service's
  address on the internet; it refuses one in the home network (422) and
  one it can't resolve (503). A real push needs a real browser and its
  maker's push service.
- **Subtitles** are drawn by the player, not the browser: the active text
  track's WebVTT (an ASS track asks for `.vtt`) is read through
  `src/lib/play/cues.ts`, which the Cast receiver (`receiver/cues.ts`) and
  the TV app share, and drawn by `CueLayer` at the video's time less the
  track's subtitle timing, at the person's Subtitle size against the
  picture's height (`src/lib/subtitleSize.ts`). The browser's text tracks
  stay `hidden`, except in an iPhone's own full screen and picture in
  picture, which the page can't draw over. ASS keeps JASSUB, its timing set
  through JASSUB's `timeOffset`. The timing's rules (0.1 s steps, saved a
  second after the last press, Reset, Save for everyone) are
  `src/lib/play/subtitleTiming.ts`; the sound settings' words and patch are
  `src/lib/sound.ts`. All of them need API level 35.
- **A track's address says which version of it that is** (`?v=`, API level
  54), and an event playlist's says how far its times are moved
  (`shift=`), so build on it as given: change `.ass` before the query, add
  the token after it, and key cues by the whole of it (`trackKey`). A
  timing is saved with the version it was set on (`trackVersion`), and one
  set on another version is never put on these cues: the store starts over
  when the version changes, and the receiver keeps what senders set by
  track and version (`movedKey`).
- **Fix timing** and Use original timing, for an admin on a track with
  `canFixTiming`, are `src/components/useTimingFix.ts`: it has a timing
  still waiting saved first, asks, and hands the reply's track to the
  player's `showVersion`. That swaps the cues and their timing in while the
  video plays on; where they come with the stream (burned in, an event
  playlist, or the browser drawing the playlist's own in Safari's full
  screen, picture in picture or AirPlay) it asks for another decision from
  where the video is. The cast remote has neither: the TV doesn't say which
  version it plays.
- **Chapters** (API level 45) are the decision's `chapters`: the seek
  bar's notches, the chapter's name in the seek preview and in the
  slider's words, and the named ones in the media session's
  `chapterInfo`, all from `src/lib/play/chapters.ts`. The player leaves
  them off recordings, as it does the segments. The server reads them from the probe it stored when it last read
  the file, so to check them on a throwaway server, write chapters into a
  scratch file (`ffmpeg -i in.mp4 -i meta.txt -map 0 -map_chapters 1 -c
  copy`, with an `;FFMETADATA1` file of `[CHAPTER]` blocks) and scan its
  library again. The file's seek thumbnails are made again afterwards, in
  the background.
- **YouTube trailers** (`src/pages/Trailer.tsx`) are the
  app's one outside frame: a plain `<iframe>` of `www.youtube-nocookie.com`,
  never YouTube's IFrame API script, and nothing drawn over it. Keep its
  `referrerpolicy="strict-origin-when-cross-origin"`: the server's
  `Referrer-Policy: same-origin` sends no Referer, and YouTube then refuses to
  play (error 153). The player's `postMessage` events are undocumented.
- **Live TV keeps one player** across the guide (`/live-tv`) and the picture
  (`/live-tv/watch/$channelId`): both are children of one pathless layout
  route, `src/pages/LiveTVLayout.tsx`, which owns the `LiveTVController` and
  one frame drawn full, docked in the guide's side panel (measured from
  `PictureSlot`, never moved in the DOM), in a corner, or pinned at the top at
  phone width. Leaving both routes stops the channel; nothing else may unmount
  the layout. So a lazy page rendered under it is preloaded with `rendering`
  in `src/router.tsx`: one that suspends on its first render takes the root
  boundary and the player with it. Back and Forward show the channel playing
  and never tune (`arrive` in `src/lib/liveChange.ts`). From API level 42 a
  change is one request that names the session left (`replaces`), and the
  channel left plays until the new one's first frame. The TV app does the
  same, on its one video (`web/tv/AGENTS.md`).
- **The system's media controls** (a Mac's Now Playing, Windows' media
  overlay, Chrome's media hub, a phone's lock screen, media keys and
  headphone buttons) read the browser's media session, which both players
  feed through `useMediaSession` (`src/components/useMediaSession.ts`); the
  words, the pictures, when the position is told again and the calls are
  `src/lib/mediaSession.ts`. Every handler goes through the player's own
  control (`togglePlay`, `seekTo`, Previous and Next episode, `togglePip`),
  never the `<video>`, so still watching, seeks into a segment and progress
  reports hold for media keys too. Each call is tried on its own: a browser
  throws for an action it doesn't know. Live TV offers play, pause and
  picture in picture only: the picture can't be sought and a channel
  changes only when one is picked. Pictures are server routes on the
  page's own origin, as `/api/images` needs the session's cookie. Casting
  shows the remote and leaves the session empty; AirPlay keeps it, since
  the page's own video still plays there. The session is emptied when the
  play ends or the player goes, unless a newer player has written to it.
  A page can't read position state or handlers back: to check them, wrap
  `navigator.mediaSession.setPositionState` and `setActionHandler` in the
  page, then open the player through the app's links (a reload loses the
  wrapper) and call the recorded handlers as the system would. The Live TV
  fixture (`server/cmd/livetvfixture`) serves no `/api/images`, so posters need a
  throwaway server.
- **Rows**: Home and each library's Overview draw the
  server's `rows` (`arranged=true`) by `style`, skipping styles they don't
  know and `live`; `src/lib/screenRows.ts`, `src/lib/rowLayout.ts` and `src/lib/mediaLists.ts`
  hold the rules. A row of titles is `poster` or `wide` as the person, else
  the household, chose: the editors' Posters | Wide cards switch shows on
  rows whose `styles` hold both, and their save sends `style`
  (`placements(rows, { styles: true })`; without the option no `style` goes,
  which a server below API level 41 needs, so the TV app checks the level
  first). `WideCard` draws every wide row and says what a poster in that
  row says (`wideCardWords`): only Recently released puts its date on the
  picture, and a title with no backdrop shows its whole poster at the left
  on a blurred copy, never the poster cut to 16:9. Home's built-in titles
  lead with what the row holds ("Movies · Recently added"): `Row` draws the
  first part bold and the rest beside it, in the heading a screen reader
  reads. Reordering is Move up and Move down plus our own pointer
  hook (`src/components/rows/useRowDrag.ts`), not a drag library. Edit rows and
  Add a row live in the address (`?edit`, `&add`) so Make a list
  (`/lists/new`) can come back to them; the unsaved order waits in
  `src/components/rows/rowDrafts.ts` for the visit. A movie's and a show's
  page end with their related rows:
  `src/components/rows/RelatedRows.tsx` draws them with `ScreenRows`, never
  with See all, once the details have loaded. Their query keys start with
  `related`, apart from the details', so refetching a page's details doesn't
  work the rows out again.
- **More to watch**, the strip of one card from each row under the TV
  Home's lead, is gone from all three TV apps, whose Home is rows from its
  first screen. `src/lib/moreToWatch.ts` keeps only what the Samsung and
  LG app still reads from it: which rows a TV's Home draws, and an
  episode's spaced code.
- **Watchlists** are lists of kind `watchlist` (`isWatchlist` in
  `src/lib/mediaLists.ts`), with their own page actions. Every save and
  removal goes through `src/api/watchlists.ts`, which the Samsung TV app
  uses too: it shows the change at once in every cached reply, puts it
  back when refused, and holds a removal back while its message shows, so
  Undo keeps the title's place on the list. Their words are
  `src/lib/watchlists.ts`. The web has one button (`WatchlistButton`), one
  action for titles the library lacks (`WatchlistAction`) and one picker,
  in `src/components/watchlists/`.
- **Delete** is the last item of a ⋯ menu (`MoreMenu`), in plain text like
  the rest, and always asks first in a dialog that names what will go; only
  that dialog's own button is marked.
- **What opens over the page** is a `Dialog`, or has `AbovePage`
  (`src/components/AbovePage.tsx`) as its scrim, which draws it at the end of
  the page, or in the part that fills the screen. Drawn where it is opened it
  is stacked with that part: in a sticky panel, a pinned bar or a title's
  band it goes under the app's bars whatever its z-index, as Record did on
  the Live TV guide. `AbovePage.press.test.tsx` fails on one drawn in place.
  It also gives the focus back to what opened the dialog, so a dialog keeps
  none of that itself. An item of a menu focuses the menu's button before it
  opens one, as `MoreMenu` does: the item is gone when the dialog closes.
- **Messages with Undo** go through `showToast` (`src/lib/toast.ts`): one
  at a time, drawn once by the layout, ending on their own timer; one
  replaced or left behind by leaving the page is done, not undone.
- **Row cards**: a card is a `div` of parts that are
  links of their own, drawn from `src/lib/cardLinks.ts` by
  `src/components/CardParts.tsx`: the title opens the title; a Recently
  added show card's "S03" opens the show on that season and its "E07" the
  episode's address, which puts it on top of the show's page
  (an older link's `?at=` redirects there, as `?episode=`
  does); the
  picture is a pointer target for the most specific link, with `tabIndex={-1}`
  and `aria-hidden`, so a card has one tab stop per destination. Every link
  carries an `aria-label` naming the whole target. No quality on any card,
  hover card or list row: a movie's page says its picture and sound in one
  line (`qualityLine` in `src/lib/titlePage.ts`, which the Samsung TV app
  uses too), tags and codecs stay in File details, and the libraries'
  Picture filter finds 4K and HDR.
  `addedEpisode` stays for the apps.
- **Settings**: each tab opens on a hub, and each
  task with more than one step is a flow at its own address under the tab.
  `src/lib/settingsRoutes.ts` lists every address and whether it is a hub, an
  item page or a flow (flows take the whole window, without the app bar or the
  sidebar); a tab's component reads it with `useSettingsPage()` and keeps its
  screens in `src/pages/settings/<tab>/`. Build them from
  `src/components/settings/` (`HubPage`, `FlowFrame`, `ConfirmDialog`,
  `LeaveCheck`, …) and the step rules in `src/lib/flowSteps.ts`.
  Saving is drawn once, so it reads the same on every page. A switch or a
  choice saves at once and says so in its row, through `useInstantSave` (one
  row) or `useInstantSaves` (several, by key) and `SaveNote`, with the
  control showing the new value while it saves (`shown`). Where a save is
  refused because someone else saved first, read theirs before saying so (its
  `why` can say what the row shows `now`); where rows are saved as one block,
  send them one at a time (`useUpdateActivitySettings`). Typed fields, and
  choices that depend on each other, are a draft: the page calls `useDraft`
  (`src/components/settings/drafts.ts`) with the draft's name, whether it
  differs from what is saved, and how to save and discard it, and draws no
  bar, leave check or key handling of its own. `SaveBarHost`, mounted once in
  `SettingsLayout`, draws one bar at the foot of the window for every open
  draft: what is unsaved, Saving…, Saved and what that did, or Not saved, why
  and the fix; it asks before leaving and saves on Ctrl+S or ⌘S. A control
  that differs from what is saved carries `Changed`, the thing saved keeps
  `SavedLine`, and a one-line field saves on Enter with `saveOnEnter`. The
  bar says a refusal, once: a page that has more to add draws its `Message`
  with `quiet`, and draws none that only repeats it. A draft's controls are
  `readOnly` or `disabled` while it saves, so nothing changed under the save
  is dropped when it lands. What a save left to say goes with its page. A
  task's footer, a dialog, and a field with its own button beside it keep
  their buttons, and a task keeps `LeaveCheck`. What the bar says in each
  state is in `src/lib/saveBar.ts`. The bar's code stays out of the first
  download: `Layout.tsx` holds only an empty place for it.
  `src/components/settings/saving.test.ts` fails when a page draws a bar of
  its own. A button whose request asks for the password away
  from home is `guarded`, so it carries a lock there, and its call goes
  through `withConfirm`. Settings › Security lists those actions from
  `ASKS_PASSWORD_AWAY` in `src/lib/securitySettings.ts`, each line naming the
  server operations it covers; its test reads the server's
  `requireConfirmed` calls, so a guard added or dropped there needs its words
  here. Removes use `ConfirmDialog`, never `window.confirm`. A page's words
  that another section says too are written once: those of Where addresses
  are (`src/pages/settings/history/Places.tsx`) are in
  `src/lib/addressWords.ts`, with those of the panel it can be turned on from.
  The sidebar's tabs, in order and with the conditions they show under, are
  `SETTINGS_TABS` and `shownTabs` in `src/lib/settingsRoutes.ts`.
- **Search settings**, at the top of the Settings sidebar, filters the tabs to
  those whose name, or a setting on whose page, holds what is typed. What it
  can find is `src/lib/settingsIndex.ts`: each setting's name, the heading it
  sits under, other words people use for it, and the condition its row is
  shown under, which must be the page's own. The row carries the entry's id as
  `data-setting` (the `setting` prop of `Section`, `ItemRow` and a
  `SetupGuide` item), and `/settings/<tab>#<id>` opens the page there,
  centred, with its control focused and a ring for two seconds
  (`useRevealSetting` in `src/components/settings/reveal.ts`).
  `src/lib/settingsIndex.test.ts` fails when an id isn't drawn on its tab's
  page or a page draws one the index lacks, so a new or renamed setting
  changes both. The matching rules are `src/lib/settingsSearch.ts`, held to
  `src/lib/settingsSearch.cases.json`, kept apart from the web's index so the
  apps' settings searches can be held to the same cases. What is typed
  lasts while Settings is open and goes when it is left; `/` stays the
  library search's key.
- **Setup & features** (`/settings/features`), the tab Settings opens on
  for an admin, says what the server can do and what is left to set up.
  Its catalog is `src/lib/features.ts`: the basics and the features an
  owner turns on, each with what people get, what it needs and sends, its
  tabs and tasks, the version it came in (`since`), and a rule that reads
  the reply its own Settings page already asks for and says what that page
  says, so the page judges nothing itself. A feature an owner turns on
  gets its entry in the same pull request: `src/lib/features.test.ts`
  fails on a Server tab, or a task that turns something on (`turn-on`,
  `add`, `connect`, `setup`), that no entry names and no list excuses with
  a reason, and on an entry whose `since` is neither a release in
  `CHANGELOG.md` nor newer, whose states a recorded reply doesn't each
  reach (`src/lib/features.replies.json`, a new server's, changed by each
  case), or whose task's address the router lacks. An entry is New while
  its `since` is newer than the version the admin last left the page on
  (`featuresSeen.page`), and on a build that isn't a release none is. Its
  mark sits on the entry's `tabs`, and on the tabs it names in `newOn`,
  where a task of its own is though the tab is another entry's (Workers, on
  Transcoding) or each person's; `features.test.ts` fails on one left out. A
  task opened from the page carries `?from=features`, and one opened from
  first-run setup `?from=setup`: `FlowFrame` reads it, so Exit and a
  finished task's last buttons go back there without the task passing
  anything. `src/lib/flowOrigin.ts` is the one place either address is
  written and the only names `from` can have; a task that itself says,
  goes back to or passes on where it was opened from uses
  `useTaskOrigin`, `useTaskEnd` and `useKeepOrigin`
  (`src/components/settings/useFlowOrigin.ts`).
- **The link that shows someone how to sign in** (API level 49,
  `outsideAddress`): `ShareSignIn` (`src/pages/settings/users/`) draws the
  message, the copy buttons and the QR code, in Add a person's last step and
  in a dialog on each person's page. It uses the address kept in Settings ›
  General, else the page's own origin, and asks for one that works from
  anywhere where that origin reaches only people at home (`isHomeOnly`). The
  link's page is `/connect` (`src/pages/Connect.tsx`), drawn outside the
  shell and before the sign-in card, signed in or not. Anyone can write such
  a link, so its name is text only, cut to an account name's length
  (`connectName`), and the address the page hands to the app is always the
  page's own origin, never one from the link. The links and the message are
  `src/lib/connectLink.ts`; reading a typed address is
  `src/lib/serverAddress.ts`, held to the same cases as the server's
  `settings.ParseAddress`
  (`server/internal/settings/testdata/addresses.json`), so a rule changes in
  both. `src/lib/qr.ts` and these pages stay out of the first bundle
  (`src/lib/staticImports.test.ts`).
- **What each person can watch** (API level 38, `canLimit`): the admin's
  screens are under Settings › Users (`src/pages/settings/users/Watch.tsx`
  on the person's page, `WatchFlow.tsx` for the guided setup at
  `:id/watch/setup/<step>` and one part at `:id/watch/<part>`, the step in
  Add a person). Every count and list comes from the server's dry run
  (`limitsCheckQuery` in `src/api/limits.ts`), asked again as each choice
  changes; the words, the draft and its request body are
  `src/lib/limits.ts`. Which folders are new comes from the saved limits,
  never the dry run of a draft; a save sends them back as read
  (`undecidedFolderIds`), except the Folders screen's, which decides them. A title rule's request sends exactly
  `{type, tmdbId, rule}`: the server refuses fields it doesn't know. See as
  (`?as=:id`) is `src/lib/seeAs.ts` and `src/components/seeAs.ts`: the tab
  keeps it in sessionStorage, the layout hands it to the API client
  (`setViewAs`), reads carry `X-View-As`, writes are refused in the client,
  and Settings and Activity end it. A `library.changed` that names no
  library (an admin saved this person's limits) refetches every query and
  the auth status, whose `user.maxQuality` caps the player's quality menu
  (`qualitiesWithin` in `src/lib/quality.ts`).
- **Transcoding workers** (API level 47, admins only): the Transcoding hub's
  sections (`src/pages/settings/transcoding/Workers.tsx`), Add a worker at
  `transcoding/workers/add/<step>` (`AddWorker.tsx`), a worker's page at
  `transcoding/workers/<name>` (`Worker.tsx`) and the approval page at
  `transcoding/approve?request=<id>` (`Approve.tsx`), the last three loaded only
  when opened; their words and rules are `src/lib/workers.ts`, and each
  machine's share and "Converted on" in Activity › Now playing come from
  what `/api/activity` already sends. From API level 48 a machine of its own (a Mac, a PC, Linux, Docker)
  joins by asking: it shows a four-character code, the hub lists the
  requests with Approve… and Turn away, and approving makes it a key of its
  own (`ownKey`), so Remove revokes it, only such a worker can be renamed,
  and it stays listed, not seen since a day, until removed. The admin types
  the code the machine shows, and the server checks it (problem type
  `wrong-code`, said under the field): requests carry no code, so a hurried
  click can't approve a machine nobody started. No link carries a code:
  an approval link names the request by its ID (`?request=<id>`), the page
  finds it in `workersHubQuery`, and anything else in the address (a `code`
  an older link carries, any other parameter, a fragment) is taken out as
  the page opens and never drawn, filled in or sent (`approveSearch` and
  `approvalSearch` in `src/lib/joinCode.ts`). The address is read as typed
  from the router's history and written back there, since the router's
  parsing turns an ID of digits into a number and loses digits. The Mac
  and Windows apps add `from=app`: the page says
  approving there lets in that machine alone, and Approve asks the server
  for a grant (`grantJoinRequest`, an empty body), which approves nothing
  by itself, and hands it to the app on the asking machine
  (`watchmymedia-worker://approved?request=…&grant=…`, `grantReturn`),
  which redeems it. While the grant lasts the page looks every few seconds,
  reads the list again at `APP_ANSWER_MS` before saying anything, then
  offers the code the machine shows, typed into an empty field; the worker
  the request became is the one `approvedFor` finds: the one whose
  `request` names it, never one found by name, address or system, since
  the server numbers a name already taken. Each of the page's own endings
  while the app holds a grant (Not now, Close, Exit, the breadcrumb, Open
  Transcoding) takes it back first (`cancelWorkerGrant`), and says the
  machine wasn't approved only once it is; when that fails it says the
  machine may still be approved and keeps watching, and the sign-in made
  there and the hand-back wait until the watch ends: on approved, on the
  request gone, or on a read once the grant has run out that finds it
  still asking; an ending once it has run out that finds the request
  still asking says so and goes on. What Not now or Close then owes the
  app is kept by `src/lib/appLink.ts` (`oweClosed`), not the page, since
  the sign-in card takes the page's place when the server ends that
  sign-in first, and it is never dropped unsaid. The request approved
  settles it, with nothing handed back. Otherwise `closed` goes back once:
  at once when a refusal says the request was turned away or is gone, or
  when the person ends the page another way (Exit, a breadcrumb); else
  once the grant has run out, whether the page is up or not, and whether
  its read then answers or not (it gets ten seconds). A refusal saying it
  still waits (which also comes when only the sign-in ended), one that
  says nothing, or a plain 401 leaves it to the grant's end. A new grant
  handed to the app takes its place. The page going any
  other way (Back, a link, the app closing its window on the hand-back)
  leaves a grant already handed back to the app, whose redeem it could
  otherwise beat; one that arrives as the page goes is taken back,
  sent to outlast it. Any other link only finds the request and the code is typed. No
  page says "this Mac" or "this PC", since a `from=app` link can be opened
  on another machine: the machine is named, and an app's page calls it the
  Mac or the PC. Turn away is
  on Transcoding only. A hand-back goes through `handBack`, after the page
  says what happened, since a browser without the app does nothing with
  the address; Firefox's frame belongs to `appLink`, not the page, and
  stays as the page goes or the sign-in card replaces it, until the
  approval is confirmed or for as long as a grant lasts (`GRANT_MS`), and
  the server's content policy frames the scheme
  (`server/internal/api/testdata/csp-default.txt`, which
  `src/lib/workers.test.ts` reads). A signed-out person reaches the page
  through the sign-in in place, which names the request to the server
  (`forApproval`, by password or passkey). The server ends that sign-in
  when the request ends, ten minutes at most, and refuses it for a request
  no longer waiting (`approval-ended`) or an account that isn't an admin's
  (`approval-needs-admin`), signing nobody in. The auth status names the
  request while the session is one made for it (`AuthState.forApproval`),
  and that alone says the page's sign-in is one to end: every ending
  (approved, Not now, Close, Exit, the breadcrumb, Open Transcoding,
  through `FlowFrame`'s `leaving`) signs it out before handing back,
  counting the 401 for a sign-in the server ended first as signed out, and
  says a failure with Try signing out again. A browser that arrived signed
  in, or signed in again since, stays so. Once that sign-in has ended,
  every call it makes is refused with a 401 `approval-ended` that says how
  the request ended (`outcome`: approved, as the worker the server names;
  turned away; gone; or waiting, when only the sign-in ended), which
  `signedOutWatch` passes on with its sign-out and `approvalEndedBy` reads
  from an error. The sign-in card then says how the page answered, or else
  what the server said (`approvalEndedWords` in `src/lib/approvalWords.ts`,
  kept out of `src/lib/workers.ts` since the card is in the first bundle), and
  for a request still waiting offers to sign in again for it. The tab keeps
  a record of the sign-in, how it ended and the machine the page showed in
  sessionStorage (`src/lib/appLink.ts`), so a reload says the same, until
  anyone signs in or out. Each change of state is said
  in a polite live region, and the new card's heading takes focus unless
  focus is on something still on the page (`FlowFrame`'s `arrived`). A cluster and Docker Compose
  still join with a key in their file (Kubernetes and Docker Compose in Add
  a worker). The hub reads `workersHubQuery` with no
  interval, and the `workers.changed` event reads it again when a machine
  asks, is answered or lapses, or a worker joins or leaves, which is how Add
  a worker's Start it step moves on by itself. Only the check step for a
  key in a file (Kubernetes, Docker Compose) asks on a timer (`workersHubLookingQuery`, while it is on screen), the
  approval page while a grant it handed out lasts, and a worker's page and Add a worker's Ready only while its test runs or its
  last plays finish (`workerPagePoll`); when the events have been out of
  reach for a few seconds (`useEventsDown`), Start it and Ready look every
  few seconds too, say so, and offer Look again. A new key is shown once: Add a
  worker holds it in component state, so Back shows it again and leaving
  the flow drops it; where it runs and what it saw are kept for the tab
  (`keptJoin`), so a reload stays on its step, and dropped on Done and
  Exit; Ready for a worker removed or renamed since goes back to Start it
  and says so. A request named like a worker
  (the same name set up again, or one made to pass for it) says so; names
  are compared as they look, by `src/lib/lookAlike.ts`, from Unicode's
  confusables data, which `pnpm gen:confusables` writes to
  `src/lib/confusables.ts` at the version `scripts/confusables.mjs` names.
  At 74 kB it loads only once a machine is listed asking (`useNameLike`),
  never with the Transcoding page. `src/lib/staticImports.test.ts` follows
  each page's static imports as the build does, and fails when one brings
  it back to the Transcoding page, or `src/lib/workers.ts` into the first
  bundle.
  A machine answered, turned
  away or gone keeps a line where its row was, the newest five, with older
  ones folded into one (`foldStopped`); focus moves to a line only from the
  row that held it, without scrolling; a hold lifted elsewhere or lapsed
  says the address can ask again; a typed code is kept by request id; and
  what is below the section stays still as it grows (`useKeepBelowStill`,
  all in `asking.ts`). Making and revoking a key, approving a machine
  and removing a worker are `guarded` and go through `withConfirm`. The Linux, Docker and update
  lines are the server's (`commands`, with each GPU's and `update`), shown
  as given: the page builds none. What the machine prints while it asks
  (`joinPrintout`) is the worker's three log lines, which the server's
  `TestAskingLines` pins: change both together. Plays at once offers what
  `limitChoices` gives, held to the server's
  `server/internal/workers/testdata/plays-choices.json`, which every app's
  tests read: a new rule changes that file, not one app.
- **Libraries and their folders**: a library reads several folders, and every
  movie folder is meant for one Movies library and every TV folder for one TV
  Shows library, so Settings never makes a second library of a type: Add a
  folder adds to the library the type has (`joinsLibrary` in
  `src/lib/librariesSettings.ts`). What the hub, a move's review, a folder's
  removal and their refusals say is `src/lib/libraryFolders.ts`, built from
  the server's counts; the pages draw it. Folders move through one review,
  `/settings/libraries/:id/move?folders=…` (`:id` is the library they move
  into), opened by Move to… or by dragging a folder's handle; dragging is
  native drag and drop, off below `md`, and never the only way. Only the
  Settings pages that list folders ask for their file counts
  (`libraryFoldersQuery` in `src/api/libraryAdmin.ts`): everything else keeps
  `librariesQuery`. A link to Movies or TV Shows for a title's or a file's own
  library names it (`search={{ library }}`), since the page alone opens the
  first library of its type. A file's `relativePath` is from the folder it is
  in, not from the library.
- **Passkeys** work only on a secure page at a name: https, or
  http on `localhost` (127.0.0.1 is a secure page, but no passkey can belong
  to a number). The rules (where they work and why not, base64url, which
  failure an error is, the suggestion card) are `src/lib/passkeys.ts`;
  what Account & devices and Users say, and Add a passkey's steps, are with
  those pages' rules in `youSettings.ts` and `usersSettings.ts`. Checking
  it's you, in the password dialog and Add a passkey's first step, is one
  piece: its rules and the dialog's one open confirmation are
  `src/lib/confirmItsYou.ts`, its hook `useCheckItsYou`, and the waiting
  message `BrowserWaiting` in `src/components/PasskeyParts.tsx`. The
  browser's side of every ceremony (sign-in, Add a passkey, the password
  dialog, Change password) is `runCeremony` in `src/lib/passkeyCeremony.ts`,
  loaded with `loadCeremony()` from `src/components/passkeys.ts`, never
  statically, so it stays out of the first bundle, and with it the words
  for each failure (`src/lib/passkeyMessages.ts`, which pages get through
  `passkeyWords()`; only the words for code that didn't load,
  `unreachableMessage`, are in the first bundle); so is the sign-in card's
  `src/lib/passkeySignIn.ts`, which fetches options once, keeps them in the
  name field's list and reuses them for the button, so a visit starts one
  ceremony (the server allows 60 starts an address in ten minutes). It
  fetches new ones only when the page is shown again after being hidden, or
  after the server refused stale ones, never on a timer: a timer would close
  the browser's window under the person, and once a passkey is chosen its
  reply is left to answer. The
  server's calls are `src/api/passkeys.ts`. Settings offers passkeys (the
  Passkeys section, Add a passkey, the suggestion card) only while
  `AuthStatus.passkeysOn` is true, which older servers and config's switch
  leave out. Remove tells the browser (`signalUnknownCredential`, with the
  list's `credentialId`) about a passkey made at this address; a browser
  without that call (Firefox) gets words to delete it in the password
  manager. Sign-in tells it only when the server's refusal is the
  `passkey-unknown` problem type: a known passkey whose reply didn't sign
  in still works, and older servers send no type. Add a passkey tells it
  about the one it just made whenever the server refused the reply for
  certain, and never for one already on an account, too many tries, a
  server error or a lost answer (`forgetAfterAdd`). Refusals are read by
  their problem type first (`src/api/problems.ts`), then by status and
  words for servers without one. Say "passkey", lower case; never WebAuthn,
  FIDO or biometric.
- **The link page** (`/link?code=…`, which goes on to Link a TV's Check
  it's yours): a TV's QR code and the apps open it, and an app's link for
  its own sign-in adds `from=app`, which goes along. The page remembers,
  in memory only, whether it signed in on that visit for that code; the
  rule is `signsOutAfterApproval` in `src/lib/appLink.ts`. Approving never
  signs this page out itself: the server refuses an app's claim of its code
  once the session that approved it has ended, and the app claims it a
  moment after approval, so the server is the one to end that session once
  the app has claimed the code.
- **Sign-in protection's checks** (Cloudflare Turnstile, Google
  reCAPTCHA): their names and widget sizes are `src/lib/checkProviders.ts`;
  the code that loads the companies' scripts and draws a widget is
  `src/lib/signInCheck.ts`, which `SignInCheck` loads only when it draws
  one, so neither script loader is in the first bundle. A token goes only
  with the check that gave it (`src/lib/checkToken.ts`), and a failed
  sign-in asks for the status again, so a page left open while the check is
  switched or given new keys keeps working.
- **Wording by install**: how the server was installed
  changes what Settings says. `UpdateStatus.install` (admins) picks the
  update steps (`src/lib/updates.ts`) and the restore steps
  (`src/lib/backupSettings.ts`); `ServerInfo.install` and `.host` pick the
  folder check's permissions advice and the transcoder's software note
  (`src/lib/packageInstall.ts`, `src/lib/transcoder.ts`). A server running as
  a Windows service says so in its replies instead (the folder check's
  `account`, `mappedDrive` and `share`, a library folder's `share`, the
  network sign-ins' `service`, the capabilities' `hardwareUnreachable`), and
  its words are `src/lib/windowsService.ts`: drive letters, share sign-ins,
  the account's `icacls` command and the unreachable encoder. A new kind, or
  new advice that names Docker, a container or a service, goes through those,
  not inline in a page. Commands people type or copy by hand are drawn with
  `CommandLine`; one that has a secret in it is shown with the secret masked,
  and only its button copies it whole (`src/pages/activity/log/Assistant.tsx`).
- **Get the app** (`src/components/GetApp.tsx`, rules in
  `src/lib/getApp.ts`): computers get a button in the bar whose panel holds
  the App Store badge above Google Play's. Phones and tablets get no button:
  Android browsers, and Chrome, Firefox or Edge on an iPhone or iPad, get
  that device's own app above the bar until it is dismissed, and Safari on
  an iPhone or iPad shows Apple's banner from `index.html`'s
  `apple-itunes-app` tag. That also keeps both out of the app's in-app
  Safari. Neither shows on the players, a Settings task or sign-in, and the
  Samsung TV app has neither. The badges in `src/assets/badges/` are the
  stores' own artwork: never redrawn, recoloured or cropped, the same
  height, a quarter of it clear around each, with the stores' trademark
  lines under them; an app gets a badge only once its store lists it.
- **The AI features** (API level 44): each entry point shows only while
  the auth status's `user.ai` says that feature is available to this person
  (`hasFeature` in `src/lib/ai/words.ts`), so with AI off, as it is by
  default, no page changes. Numbers the server gives (how many titles
  Tonight sends) are read from its reply, and a server that gives none gets
  words without a number. A model at an address holds only the server's
  key, so every page calls it "this server's own model", whatever the
  server's words call it (`ownModelWords`).
  The calls and query options are `src/api/ai.ts` (the TV app can read
  them), the words `src/lib/ai/`, the pieces `src/components/ai/`. Every
  key starts with `ai`. A wait on a model is `Waiting`
  (`src/components/ai/Waiting.tsx`); what it says, and when it says the
  model is still working, are `src/lib/ai/waiting.ts`, which the TV app
  shares. An answer that costs a call (Ask, a question in the
  player) is `staleTime: 'static'`, which no invalidation refetches: an
  event, a reconnect or a second visit never asks again. A question in the
  player is kept per moment (`SCENE_MOMENT_MS`, three seconds) for half an
  hour after its sheet closes (`SCENE_KEPT_MS`); `sceneAskCount` asks anew
  only on Ask again or after a try that failed. The player's questions
  fold into one icon, the first of its round buttons at the top right
  (`SceneIcon`): the pointer resting on it, or focus arriving with Tab,
  opens it, and focus handed back to it (after an answer) never does.
  Its panel holds the questions and the field, which are stops of its
  own (`tabIndex={-1}`, Down and Up), so Tab from the icon goes on to
  Cast; a finger pressed on it can slide to a question and lift to ask.
  Those rules and the press counts are `src/lib/ai/askPanel.ts`. The
  built-in browser's clicks are mouse events even at phone size: check
  the slide on a phone, or by sending `pointerType: 'touch'` pointer
  events to the icon, which holds a finger's pointer. To count keys from
  a fresh page there, click the picture first: `blur()` leaves Tab
  starting from the control that had focus. `ai.changed` also
  reads the auth status again; `match.run.changed`, `recap.changed` and
  `tonight.changed` are in the event table, and a watch change
  (`watch.changed`, or a mark made here) reads the recaps again, since a
  recap covers what has been watched.
- **Server features by level**: the web app is served by the same server it
  talks to, so it can rely on the current API. The receiver can't: it is
  deployed separately and loads against any server version, so it reads the
  server's `apiLevel` and keeps working with older servers.

## The Cast receiver

- `src/cast/protocol.ts` is mirrored by `android/core/cast` (`CastProtocol`).
  Change both together, additively; each side ignores what it doesn't know.
- It runs on TVs whose Media Source Extensions differ from desktop Chrome.
  Codec checks use `MediaSource.isTypeSupported` in the form the stream really
  has (muxed video and audio, or audio alone with separate audio). Test with
  HEVC and E-AC-3, not only the fixture's H.264.
- It can be driven without a TV: serve it on 127.0.0.1:5174, run a scratch
  server with `WATCHMYMEDIA_CAST_RECEIVER_ORIGINS=http://127.0.0.1:5174`, get a
  cast token from a signed-in web tab (`POST /api/auth/cast-token`), and call
  the receiver's `PlayerManager.load` with that `customData`. Under Shaka a
  rebuffer fires only CAF's `BUFFERING` event; desktop CAF doesn't paint video
  into screenshots, so read the player state instead.
- For a Live TV cast, `go run ./cmd/livetvfixture -receiver-origin
  http://127.0.0.1:5174` (from `server/`) is a fake tuner and guide with
  casting on; the LOAD's `customData` carries `live: { channelId, quality }`
  instead of `fileId`. The receiver's own pictures load with
  `crossorigin="anonymous"`: plain `<img>` requests to the server's art routes
  were refused by Chromium's opaque-response blocking.
- The sender's remote views can be checked without a TV in `pnpm dev`:
  `window.__wmmCast.set(...)` and `.get()` drive the sender store (status,
  `receiver` state messages), and a stand-in `window.cast` session lets
  `castChannel`/`castFile` send a real LOAD to record. Import the sender in
  the page from the URL the app loaded it at (Vite adds `?t=` after an
  edit), or you get a second store.
- The receiver draws the chosen text track's cues itself (`receiver/cues.ts`)
  and keeps CAF's text tracks off, so a sender's `subtitleTiming` moves
  them at once and LOAD's `subtitleSize` sizes them; a `sound` command
  decides again at the position, as a quality change does.
- Cast's own controls (Google Home, a Nest Hub, the Cast SDK's, voice) reach
  the receiver as CAF messages, not ours. `EDIT_TRACKS_INFO` and
  `EDIT_AUDIO_TRACKS` are read into the same choices as a sender's
  `subtitle` and `audio` commands (`receiver/tracks.ts`) and never reach
  CAF's handling, and media status reports the drawn subtitle as the active
  track. Cast's queue holds the next episode as a list to show, with no
  token or `customData`: the LOAD and PRELOAD interceptors refuse Cast's own
  load of it, and Next (`QUEUE_UPDATE` with a jump, which Google's documents
  say `QUEUE_NEXT` arrives as) goes to `advance`, so the countdown, Autoplay
  next episode and Still watching decide.
- `main.ts` runs at module load. `receiver/main.test.ts` loads it fresh for
  each test against `receiver/fakeCast.ts`, a stand-in for CAF written from
  Google's documents, with a stand-in server behind `fetch`: send messages
  through its interceptors, fire its events, end the media and read the
  queue. Extend the fake for a new interceptor rather than restructuring
  `main.ts`; what the fake does is not proof of what a device does.
- CAF keeps one Shaka player across loads, so Shaka settings carry over:
  the playback-info handler sets `abr` and `restrictions` on every load (a
  family's caps left behind made the next single output fail with Shaka
  4032). CAF zeroes `getCurrentTimeSec()` before `MEDIA_FINISHED(ERROR)`; use
  the play's remembered position. A `SEEK` interceptor must return the
  request rather than call `PlayerManager.seek`, which re-enters it and hangs
  the receiver. `getStats().height` names the variant being fetched, ahead of
  the picture; report the video element's `videoHeight`.
- A transcode's encoder restart leaves a ~30 ms hole in the buffer. The
  browser fires `waiting` there with plenty buffered past it: measure and
  count stalls with `bufferedAhead` and `waitingAtJoint` (`src/lib/play/rules.ts`),
  or Automatic sees stalls and a short buffer that block its recovery.
- **What a player tells the server's log** is `src/lib/play/playerEvents.ts`,
  for all four players: `Player.tsx`, the web's Live TV, and the TV app's
  files and Live TV, the last two through `liveTVController.ts`. A play holds a
  `PlayerEvents` only while the server's answers to its reports ask
  (`heard`), so every call is `events?.waiting()` and the like, put where
  the player already handles the thing: never add a listener, a timer or an
  object that is there when nobody asks. Take events as the report is sent,
  not as it is queued; a report that got no answer puts them back, and the
  next goes without. They are detail for the log: waits that count are
  `StallMeter`'s. It imports only a type from hls.js and stays in the
  players' own chunks, out of the first bundle. The Cast receiver leaves the
  controller's `heard` out and tells none.
- **An error a player reports isn't one it got past.** hls.js calls an error
  not fatal when it will try again, and a picture can stand still through all
  of its tries. Tell one as `retried` (the player tries again), `reloaded`
  (the app loads the stream again, so the picture waits) or `stopped`: it is
  told once however often it is tried, and as `recovered` only when what
  failed came (`hlsRetried`, `gotPast`) or a picture that stood still moves.
  An app that gives up calls `gaveUp()`, or the wait runs on under its
  message. Read a video element's `error` before changing its source, which
  clears it: the stand-in in `src/testing/standInVideo.ts` does the same.
- **A stream can end at the server part way through a film** (its conversion
  moved to a machine whose video can't follow on): everything of it answers
  410 (`sessionGone`; older servers say 404), and the player asks for the same play again at its place, twice at
  most, and twice more once it plays a minute or longer after the last
  (`src/lib/play/restarts.ts`, for the web, the TV app and the receiver). Don't wait for the player's error to
  notice. hls.js asks for a refused piece six more times over half a minute,
  and Safari's own player for good, with no `error` event and, in a seek, no
  `waiting` either. So the web asks the server for the stream's playlist when
  a piece is refused or the picture waits; one refused piece alone can be a
  slow conversion. CAF gives up within seconds, and the receiver asks then.
- **Telling the log never holds a tuner.** Live TV's last heartbeat, with
  what a failed channel's player told, gets a second (`LAST_BEAT_MS`) before
  the session is stopped, and a stop with no failure waits for nothing. The
  ask passes only to the channel that directly follows, as one refused
  heartbeat ends a channel.
- `deploy/fixture/adaptive_caf.py` is a visible local page for A2 adaptive
  checks on the development receiver ([deploy/fixture/streaming.md](../deploy/fixture/streaming.md)).
- None of that proves a real Chromecast or TV behaves the same. Say so when a
  change wasn't checked on one, and never cast to a TV in the house without the
  user's go-ahead.
