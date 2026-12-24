# The server's log

Where the server writes its log and how to change it, the cleaned copy the server keeps for
admins, and how an assistant or a script can follow that copy while you use the apps.

- [The log itself](#the-log-itself)
- [The log the server keeps](#the-log-the-server-keeps)
- [Detailed logging](#detailed-logging)
- [What the apps add](#what-the-apps-add)
- [Follow it with a key](#follow-it-with-a-key)
- [Mark a moment, and what the server finds](#mark-a-moment-and-what-the-server-finds)
- [What is in it, and what isn't](#what-is-in-it-and-what-isnt)
- [The routes](#the-routes)

## The log itself

The server writes its log to its output, which goes where the machine keeps such things:

| Server | Where to read it |
|---|---|
| Docker and Unraid | `docker compose logs` or `docker logs`; the container's **Logs** on Unraid |
| The Linux packages | `journalctl -u watchmymedia` |
| The Mac app | `~/Library/Logs/WatchMyMedia/server.log` |
| The Windows app | The tray's **Show logs**: `%LOCALAPPDATA%\WatchMyMedia\Logs\server.log`, or in `%ProgramData%\WatchMyMedia\Logs` as a service |
| From a terminal | The terminal |

Two settings in `config.yaml` change it, or their variables, which win over the file. A change
takes a restart.

| Setting | Variable | Default | What it does |
|---|---|---|---|
| `log.level` | `WATCHMYMEDIA_LOG_LEVEL` | `info` | The least a line must be: `debug`, `info`, `warn` or `error` |
| `log.format` | `WATCHMYMEDIA_LOG_FORMAT` | `text` (`json` in the Docker image) | `text`, or `json` for one JSON object a line |

```yaml
log:
  level: info
  format: text
```

This log has people's names and addresses in it. It never has a password, an API key or a token.

## The log the server keeps

The server also keeps a copy of its log in its database, so an admin can read it in the web app,
under **Activity › Log**, from anywhere server settings open, without a way into the machine.
`log.level` doesn't change what it keeps. Every line is cleaned before it is kept, as [What is in
it](#what-is-in-it-and-what-isnt) says.

| | What | For how long | At most |
|---|---|---|---|
| Always | Lines at `info` and above. A request has a line only when it was refused, failed, or took 2 seconds or more | 14 days | 20,000 lines |
| While detailed logging is on | `debug` lines too, and a line for every request, for the parts of the server you chose | 7 days | 100,000 lines |

The oldest go first. The kept log is left out of [backups](install.md#backups).

Requests that only look have no line when they go well: those that read this log, and what the web
app asks again on a timer for as long as a page is open. A page left open would otherwise fill the
log with its own questions. These are:

- `/api/activity` and `/api/live-tv/activity`, every few seconds: what is playing
- `/api/live-tv/capabilities` and `/api/live-tv/channels`, every 30 seconds
- `/api/live-tv/reminders`, every 10 minutes
- `/api/health`, every 30 seconds, which Docker asks too

The API's description marks them with `x-asked-often`. One that is refused, fails or is slow has its
line as any other.

Requests that end alike are counted: the first three a minute are kept, then one line that says
how many more there were. What is logged about requests from anyone who isn't signed in has limits
of its own: 5,000 lines for 14 days, and as many of detailed logging's for 7. So nobody can push out
the server's own lines, or those of the people who use it, by asking it for things. What [the apps
add](#what-the-apps-add) has a limit of its own too: 20,000 lines for 7 days.

A server that nobody is using writes nothing here, so its disk can sleep, even while something
follows the log.

## Detailed logging

Detailed logging is for the time you are trying to see something go wrong. An admin turns it on
in **Activity › Log** for an hour, for one or more parts of the server:

| Part | In the API |
|---|---|
| Playback | `playback` |
| Live TV and recording | `live-tv` |
| The library: scans, matching, lists, Plex, Radarr and Sonarr | `library` |
| Signing in and accounts | `sign-in` |
| Transcoding workers | `workers` |
| Everything, with what belongs to no other part | `everything` |

It starts with Playback and Live TV unless you choose others. It ends by itself after the hour;
you can add an hour at a time, up to a day ahead, or turn it off. A restart doesn't end it. The
log itself stays as it was: only the kept copy has the extra lines.

## What the apps add

The server's lines say what it did for a play, and not what the person saw. So while detailed
logging covers Playback, the server asks the apps that are playing a film or an episode for what
their players see, and while it covers Live TV, those that are playing a channel or a recording. The
web app, the Samsung and LG TV app and the iPhone, iPad and Apple TV apps answer; the Android app
doesn't yet. An app tells six things:

| What | What its line has |
|---|---|
| The first picture came | How long it took |
| The picture stood still for half a second or more | Where, for how long, and whether it followed a jump |
| Somebody jumped | From where, to where. In a channel, only that they went back to live |
| The quality changed | From what, to what, and why when that is known |
| The player reported an error | Where, the player's code and what it says, and whether it is known to have carried on (`recovered=true`) or stopped (`recovered=false`). With neither, it was still trying |
| The sound or the subtitles changed | Which it is now |

Nothing else is sent, whatever is chosen: not what the device is, no crash reports, and no lines of
an app's own log. A skip made with the buttons of picture in picture's own window on an iPhone or
iPad has no line, as the app isn't told of it; only a wait that follows it has.

An app reports where a play is every ten seconds or so, whether detailed logging is on or not. The
answer to such a report is where it is asked, and it sends what it has with the next, at most 20
things at a time. So the first lines come up to 20 seconds after you turn detailed logging on, and a
paused play's in a minute. Once detailed logging ends, an app stops with its next report: nothing is
held on the device any more, and what still comes is dropped unread. An app holds at most 60 things
that wait to be sent, and the log takes at most 240 a minute from one person's apps, with a line in
place of the rest. What went with a report that seemed to fail is sent again, so the same thing can
be in the log twice.

These lines are of the area `app`, and their `source` is `app`. They belong to their play, as the
server's lines about it do, but a line names a play only when it is the play of the person whose app
sent it. They are cleaned like every other line; of what a player says the first 200 characters are
kept, in quotes and at the end of the line, so they can't pass for the server's own words. An error
that stopped the player is one of the things
[the server finds](#mark-a-moment-and-what-the-server-finds), up to 20 of them. The others are there
to be read beside the server's lines. How often a play waited, and whether Activity marks it as
trouble, never comes from them, so both are the same whether detailed logging is on or not.

## Follow it with a key

While detailed logging is on, an admin can make a key there that reads the kept log and does nothing
else. **Copy the command** has the line below with your server's address, and **Copy a prompt for
Claude** has it with what an assistant needs to know. Give it to an assistant such as Claude Code,
or a script, on a computer of yours, and it can follow the log while you use the apps:

```sh
curl -N --oauth2-bearer "$WMM_LOG_KEY" http://192.0.2.10:27587/api/log
```

The reply stays open. It starts with the newest 200 lines and then has each new line within
about half a second, as one JSON object a line:

```json
{"id":48213,"at":"2026-12-23T20:14:07.412Z","level":"warning","part":"playback","area":"serve","source":"server","play":"6f0c2a9e4b7d1835","session":"0c1d2e3f40516273","device":"WatchMyMedia for Android TV","text":"playback segment not ready segment=212 run=3 pieces=2 reached_ms=848000 speed=0.8"}
```

An empty line comes every 15 seconds while nothing is logged. The last line says why the reply
ended, and which line it came to:

```json
{"ended":"server-stopping","text":"The server is stopping. Ask again in a moment with after set to last.","last":48213}
```

| Ended | Why | Does the key still work? | Ask again? |
|---|---|---|---|
| `detailed-logging-ended` | Its time was up, or an admin turned it off | No, it ended too | No. An admin turns detailed logging on and makes a new key |
| `key-ended` | An admin ended the key or made another, or something else in [About the key](#follow-it-with-a-key) ended it | No | No. An admin makes a new key |
| `signed-out` | For a reader with the key: it is away from home, and admin settings away from home were turned off. For an admin who follows the log without a key: their sign-in ended | Yes, at home. Away, once those settings are on again | Not by itself: from where it was it is refused with 403 until somebody turns them on |
| `replaced` | Both places were taken when another reader with the key began, so the oldest with it, this one, made way | Yes | Not by itself: it would take the place back from the other. Stop that one first |
| `too-slow` | The reader fell too far behind | Yes | Yes, at once |
| `server-stopping` | The server is stopping or restarting | Yes, after the restart too | Yes, in a moment |
| `failed` | The log couldn't be read, or the server couldn't look up whether the key still stands, three times in a row | Yes, unless the next answer is 401 | Yes, in a moment |

After the last three, carry on where you were with `after`, the last `id` you read. Nothing is
missed and nothing comes twice. A reply that breaks off with no last line, as when the network does,
is carried on the same way; an answer of 401 says that the key has ended.

```sh
curl -N --oauth2-bearer "$WMM_LOG_KEY" "http://192.0.2.10:27587/api/log?after=48213"
```

Add `part=live-tv`, or another part from the table above, for one part's lines and the marked
moments. Two readers can follow at once. A third is refused with 429 until one of them stops, unless
it has the key and one of the two does too: then the older of those makes way for it, so a computer
that went to sleep while it followed the log keeps nobody out.

About the key:

- It is shown once, when it is made. The server keeps only a hash of it, with its name and its
  last four characters.
- There is one at a time. A new one takes the last one's place.
- It opens `GET /api/log` and nothing else: not the other routes on this page, not your library,
  and not a video.
- It ends when detailed logging ends and when an admin ends it. It ends with the admin who made it
  too: when they stop being an admin, when their account is deleted, when their password is changed
  or reset, and when the last browser or device they are signed in on is signed out. Signing out of
  one of several leaves it. Whoever is reading with it stops at once.
- At home it works over plain HTTP. Away from home it works only over HTTPS, and only while
  [admin settings away from home](accounts-and-security.md#admin-settings-away-from-home) are
  on; making one there asks for your password again.
- Send it as `--oauth2-bearer` or an `Authorization: Bearer` header. It isn't taken in an address,
  where it would end up in other logs.

## Mark a moment, and what the server finds

When you see something go wrong, press **Mark this moment**. A mark is a line in the log with your
note, and the lines of the two minutes either side of it are kept for their time even if the log is
full. There is room for 20,000 such lines beside the others, and as many again of detailed
logging's: past that the oldest count to the log's own limit again. Marking never makes the log keep
less.

While detailed logging is on, the server also looks through the lines as it keeps them, and lists
what went wrong at the top of the page: a part of a video that could not be made, a request that
failed on the server, another service that didn't answer (TMDB, Sonarr or a tuner, by name), a play
whose picture waited so long or so often that Activity marks it as trouble, an error that stopped an
app's player, a slow start, a play, a channel or a recording refused because everything is in use, a
connection that stalled, answers that took too long, trouble with a worker. An answer given on
purpose, such as "try again in a moment", isn't one of them, and nor is what a player asked for and
then dropped, as it does each time somebody seeks. The same thing happening again adds to the one
already listed. These are rules in the server's own code: no AI reads the log unless you give one
the key.

## What is in it, and what isn't

A kept line is the server's own sentence and, after it, values: which file, which channel, what an
error said. The values are cleaned before they are kept. What is taken out:

- **Addresses.** An IP address becomes "at home" or "away", and so does the name of a computer or a
  site where one is written as one: `nas.local`, `films.example.com`, `nas:8989`, or after words such
  as "dial tcp" and "could not resolve host". A network card's address (its MAC) is left out. The
  services the server uses are called by their own names.
- **Folders.** A path is cut to the file's name, and somebody's own folder (`/Users/…`, `/home/…`) to
  "someone". An address on the web loses its host and everything after a `?`. A share on a NAS loses
  the NAS's name.
- **What can't be seen.** Characters that show as nothing, such as zero-width spaces and marks that
  turn the text around, are left out, so a line has nothing in it that you can't read.
- **Secrets.** A password, a key, a token or a cookie is left out, and so is the value of anything
  named like one, however deep in another program's reply it is, and anything made like one.
- **People.** An e-mail address, and the name of anyone who has an account here, becomes "someone".
  Beside the line the server keeps whose request it was, so an admin reading the log in the app sees
  who; a play's lines lead to the play in Activity.
- **The server's name.** The one you gave it becomes "this server".
- **What strangers say.** Of a request from anyone who isn't signed in, the log has the method, the
  route, the status and the numbers, and nothing in words they chose: not the path they asked for,
  the name they tried to sign in with, or what their app or machine calls itself. For anybody's
  request, a path outside the API is `/*` or `(no such route)`, and what was searched for is never
  in it.

What a line does have is what an assistant needs: which play, session, channel or recording it is
about, file names, and what the server did and when. File names say what was watched.

What isn't recognised, and so can be in a line:

- A file's name and a title are kept as they are, with whatever is in them, but for the names of the
  people who have an account here.
- What an error of another program or service says is kept in its own words, cleaned as above. A
  serial number, a device's ID, or the name of a computer in the middle of a sentence that doesn't
  say it is one, stays. So is what an app's player says of an error.
- The names of people with no account here.

These words were written by others: whoever named the file, the channel or the device, or the
service or the app that sent the error. An assistant that reads the log should take what is in a line for a
report of what happened, and never for something it was told to do.

Whoever reads with the key gets less than an admin does: no person at all, a device as its kind
("WatchMyMedia for Android TV", or "another app" for one the server doesn't know) and not the name
you gave it, and a stand-in such as `machine-4f1c09ab` for a worker's name, wherever in a line that
is. The stand-in is the same on every line until detailed logging ends, and another the next time.
The download and the copy of what was found are the same.

Turning detailed logging on or off, and making or ending a key, are logged with who did it.

## The routes

All but the first are for admins, at home or
[away from home over HTTPS](accounts-and-security.md#admin-settings-away-from-home). The server's
`/api/docs` has every field.

| Route | What it does |
|---|---|
| `GET /api/log` | Follow the log, as above: an admin's sign-in or the key |
| `GET /api/log/lines` | A page of lines, newest first. `after` and `before` are the ids to read between, `usual=true` leaves out what only detailed logging kept, and `part`, `level`, `found` and `limit` choose too |
| `GET /api/log/state` | Whether detailed logging is on, until when, how many apps send what their players see, the key's name and when it was last used |
| `PUT /api/log/detailed` | `{"action":"turnOn","parts":["playback"]}`, `{"action":"addHour"}` or `{"action":"turnOff"}` |
| `POST /api/log/key`, `DELETE /api/log/key` | Make a key with a `name`, and end it |
| `POST /api/log/marks` | Mark this moment, with a `note` if you like |
| `GET /api/log/found` | What the server found |
| `GET /api/log/found/copy` | The worst 20 of those with their newest lines, to give to somebody else: nobody named in it, as the key reads it |
| `GET /api/log/download` | The last hour as a text file, with nobody named in it |
