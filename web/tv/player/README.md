# The TV player engine

Everything the TV app's players do, without screens: the `Player` each
TV's own player sits behind (`player.ts`), the file, recording and trailer
player, the Live TV player, subtitles and seek thumbnails. Each make's player
and device profile are its platform's (`../platform/<make>/`), and the
engine takes them from the shell. The screens render the stores'
snapshots and call their commands. Import from `player/index.ts` only.

The behaviour is the Android TV app's, built on the
web's shared rules in `src/lib/` rather than copies of them: skip, the next
episode card and heartbeats (`play/rules.ts`), resume and event timelines
(`play/stream.ts`), qualities (`quality.ts`), Still watching
(`stillWatching.ts`), seek thumbnails (`trickplay.ts`), automatic subtitles
(`automaticSubtitles.ts`), growing recordings (`liveRecordings.ts`), the
Live TV tuner lane (`liveTVController.ts`, `liveTV.ts`) and what the player
tells the server's log while it is asked (`play/playerEvents.ts`). A
platform's player says of an error it deals with itself that it tries again
(`retried`), each time, and that it got past it (`gotPast`) only when what
failed has come. One that can't know says neither: AVPlay reports only the
errors it stops on.

## What the shell gives it

One `Player` for the app, made once at start: the platform's `createPlayer()`
on the TV (`AVPlayPlayer` in `../platform/samsung/avplay.ts` on a Samsung TV), or in the development preview only `new BrowserPlayer(video)`
from `player/browser-player.ts`, imported dynamically so the TV bundle never
has it. Both
controllers share it; only one plays at a time, and stopping one stops the
player before anything else happens, so the next can open at once.

```ts
const files = new FilePlayback({
  api,                     // openapi-fetch Client<paths>, bearer auth, credentials omitted
  player,
  profiles,                // what the TV plays: the platform's DeviceProfiles
  mediaUrl: (path, token) => …, // the server's media URL for path with ?access_token=token; refuses other paths
  client: deviceInfo,      // components['schemas']['Client']
  settings: () => playbackSettings(preferences, { quality, subtitleSize, hdr10, qualityCap, captions }),
  stillWatching,           // one StillWatchingSession for the app
  saveQuality: (id) => …,  // a pick in the player becomes the TV's default
  onSubtitleChoice: (on) => …, // the person chose subtitles in the player: a track, or off
})
const live = new LivePlayback({ api, player, mediaUrl, clientName: 'Living room TV', profile: profiles.live, quality: () => saved, saveQuality })
```

`mediaUrl` must allow the decision's stream and playlist URLs, subtitle
files (`/api/files/{id}/subtitles/…`, with `?shift=`), seek thumbnail sheets
(the decision's `trickplay.url`) and Live TV playlists. The engine holds the
media token (the decision's, renewed before it runs out) and passes it in.
`clock`, `fetchText` (cue files) and `loadImage` (thumbnail sheets) are there
for tests, and `FakePlayer` stands in for AVPlay in the screens' tests.
The settings' `captions`, the languages to pick in, is there while the
TV's own captions start subtitles: a play's first decision then turns a
track on where the server left none or only a forced one, and asks for it
on every reload until the person picks. One controller belongs to one server and sign-in: make new ones
when either changes, after `release()`.

## Files, recordings and trailers

```ts
files.play({ kind: 'file', fileId, title })                // resumes where the server says
files.play({ kind: 'file', fileId, startMs: 0 })           // from the start
files.play({ kind: 'file', fileId, audioIndex, subtitleId }) // a play handed over; subtitleId null is Off
files.play({ kind: 'recording', recordingId, title })      // through the recording routes, growing or not
files.play({ kind: 'trailer', fileId, title })             // from 0, and leaves at its end
```

`snapshot()` (with `subscribe`, for `useSyncExternalStore`) is a
`FilePlaybackState`:

| Field | What |
|---|---|
| `phase` | `idle`, `loading` (before the first frame), `buffering`, `playing`, `paused`, `ended`, `error` |
| `positionMs`, `durationMs`, `timelineMs`, `bufferedMs` | File time. `timelineMs` is a growing recording's planned length, else the duration |
| `stream`, `mode` | The pill's words ("Direct play · 4K HDR · EAC3 5.1", "Auto · 720p") and the server's mode |
| `audio` | `options` (label, detail, index) and `selected` |
| `subtitles` | `options` (an image one has `burnIn`), `selected`, `automatic` (the account's settings apply), `online` (OpenSubtitles results, quota, `downloading`), `cues` showing now and `size` (`subtitlePx(size, platform.captionScale())` gives pixels, scaled from the TV's own caption size where it gives one) |
| `quality` | `id`, the `options`, and `autoStep` at Automatic; none above the settings' `qualityCap` |
| `note` | A passing line: a quality change, a slow connection, a subtitle that failed |
| `skip` | The Skip button: `label`, and `progress` (0–1) while auto-delay fills |
| `next` | The Next episode card: `episode`, `heading`, `seconds` left (none when autoplay is off: Play now) |
| `askStillWatching` | Ask before the next episode |
| `scrub` | While seeking with the remote: `targetMs`, `step` ("+30 s"), `holding`, `chapterStart` (a held seek stopped at a chapter's start), `thumbnail` (a box `width` × `height` with CSS `background` fields, and `loaded`) |
| `hover` | The pointer over the bar (LG's): `targetMs` and its `thumbnail` |
| `recording` | `now` (still recording), `goToNow`, `starting` (the server isn't ready yet) |
| `segments`, `upNext` | The decision's segments (the scrubber's bands) and, for a file, its next episode whenever there is one |
| `chapters` | The file's chapters (API level 45, `chapters.ts`), earliest first; empty for a file with fewer than two |
| `adminStop` | The server stopped it: an admin's `message`, or `GONE_MESSAGE` for a title that isn't there any more |
| `error`, `failure`, `exited` | Words for a failure, and its `kind` and HTTP `status` (for the TV's list of playback errors); `exited` when the play ended by itself and the player should close |

Commands: `pause`, `resume`, `togglePause`, `seekTo`, `seekBy`,
`beginScrub(±1)` on a seek key's first press, `scrubStep(±1)` on its repeats,
`commitScrub` when it comes up (the seek goes once the remote has been quiet
400 ms, so a run of quick presses, or of the ±10 s buttons, is one seek),
`cancelScrub` on Back (a held seek stops half a second at each chapter's start; a press never does);
`hoverAt(ms)` while the pointer is over the bar, `hoverAt(undefined)` when it leaves; `skip`, `playNext`,
`watchCredits`, `keepWatching` (No is `stop`), `goToNow`; `selectAudio(index)`,
`selectSubtitle(id | undefined)`, `downloadSubtitle(resultId)`,
`setQuality(id)`; `noteInput()` for any other key; `suspend` and `restore`
when the app is hidden and shown; `stop` (resolves once the last report and
the session's end have gone) and `release`.

The person's highest quality (API level 38, `auth/me`'s `maxQuality`) is
the settings' `qualityCap`, a step from `qualityCap()` in `qualityCap.ts`:
Quality offers nothing above it, and a saved step above it plays at the cap
(`withinCap`); a cap that changes during a play changes the menu, and the
server caps the stream itself. A play the server stops mid-way (an admin, or
limits that hide its title now) usually says so in a heartbeat's `stop`
directive. When the stream or the play is refused first (a 403 or 404 on
asking again), one report asks why, and the stop shows in the server's
words; a 404 there, a heartbeat answered 404, or a first play of a title
that isn't there stops with `GONE_MESSAGE` ("This title isn't available any
more.", the server's own words for both), never as a playback error.

A play left waiting with no error is got going again (`stuck.ts`): standing
still 10 s with 10 s in hand, or 30 s when the player can't say what it holds
(AVPlay never does), it seeks where it is, then loads the stream again
there, then stops with a message that Play retries; a minute of playing
starts the steps again. A seek AVPlay refuses or never answers loads the
stream again at its target, as a dropped stream does, and a seek still
waiting its turn when a newer one comes is dropped.

## Live TV

`live.open(channelId)` reads the capabilities and the channel list once, and
tunes; the channel already on is left playing as it is. `LivePlaybackState`
has the `phase` (`idle`, `loading`, `tuning`, `playing`, `ended`, `error`), the
`channel` and `channels` (the server's order), `session`, `paused`, `behind`,
`pauseLeftSeconds`, the pending `number` (digits, `match`, `hint`), `holding`
(the picture of the channel being left, on screen while the next one tunes
and under the message when it fails), `changedFrom` (the channel that
change left, which had played: Stay and Back to go there; gone once the new
one plays), `quality` and `qualities`,
`autoStep`, `askStillWatching`, `failure` (title and detail in the shared
words; `recordingId` when a recording took the tuner, to play it from the
start as a recording), `note` and `takeover`.

A channel changes only when one is asked for: the engine never steps to the
next one. The screens decide which channel a key asks for (On now, Last
channel), and keep the device's Last channel themselves.

From API level 42 (the context's `apiLevel`) a change is one request that
names the session left (`replaces`). While the server plays that channel on
(the reply's `replacing`), its stream stays on the player, moving and with
its sound, and picking it again (Stay, Back to) is at once. When the new
session is ready, the old one's last frame is held while the new stream
opens, and the new one's first frame lets the old session go
(`settleChange`). A new stream that fails ends only the new session
(`abandon`), so Back to is still at once. Below 42, or when the reply has no
`replacing`, the old picture is held from the pick, as with two requests.

Commands: `place(area?)` (draws the picture in the guide's corner, as
fractions of the screen, or across it with none), `typeDigit('0'…'9' or
'.')`, `deleteDigit`, `commitNumber` (OK; a partial number never tunes),
`clearNumber`, `pause`, `resume`, `togglePause`, `goLive`, `setQuality`,
`keepWatching`, `noteInput`, `retry`, `dismissTakeover`, `suspend` and `restore`
(the tuner is given back while hidden), `stop` (gives the tuner back) and
`release`.

## Only a TV can say

The tests drive the controllers with fake players, timers and servers. None
of it proves AVPlay: decoding each claim in `../platform/samsung/profile.ts`, HLS fMP4 and event
playlists, seeking near the end, `getTotalTrackInfo` and `setSelectTrack`,
`setSilentSubtitle`, `GET_LIVE_DURATION`, `suspend` and `restore`, the HTTP
status event, 4K mode and HDR10 all wait for the QN90D session,
as does how often AVPlay reports the time, which the cue
timing rides on, and how a stuck AVPlay looks (buffering or playing, still).
So does Live TV's guide: `setDisplayRect` moving a playing stream into the
corner and back, and the held frame of a channel being left, which shows
only while the next stream opens: AVPlay has one stream at a time and closes
the old one first, so the TV likely shows black while the new one prepares.
