# The server's log

Where the server writes its log and how to change it, the cleaned copy the server keeps for
admins, and how an assistant or a script can follow that copy while you use the apps.

- [The log itself](#the-log-itself)
- [The log the server keeps](#the-log-the-server-keeps)
- [Detailed logging](#detailed-logging)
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

The server also keeps a copy of its log in its database, so an admin can read it from anywhere
the server can be reached, without a way into the machine. `log.level` doesn't change what it
keeps. Every line is cleaned before it is kept, as
[What is in it](#what-is-in-it-and-what-isnt) says.

| | What | For how long | At most |
|---|---|---|---|
| Always | Lines at `info` and above. A request has a line only when it was refused, failed, or took 2 seconds or more | 14 days | 20,000 lines |
| While detailed logging is on | `debug` lines too, and a line for every request, for the parts of the server you chose | 7 days | 100,000 lines |

The oldest go first. The kept log is left out of [backups](install.md#backups).

## Detailed logging

Detailed logging is for the time you are trying to see something go wrong. An admin turns it on
for an hour, for one or more parts of the server:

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

## Follow it with a key

While detailed logging is on, an admin can make a key that reads the kept log and does nothing
else. Give it to an assistant such as Claude Code, or a script, on a computer of yours, and it
can follow the log while you use the apps:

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

| Ended | Why |
|---|---|
| `detailed-logging-ended` | Its time was up, or an admin turned it off. The key ended with it |
| `key-ended` | An admin ended the key or made another, or the admin who made it is no longer one |
| `signed-out` | The sign-in that was reading ended (an admin can follow the log without a key), or admin settings away from home were turned off for a reader that is away |
| `too-slow` | The reader fell too far behind |
| `server-stopping` | The server is stopping or restarting |
| `failed` | The log couldn't be read |

After the last three, carry on where you were with `after`, the last `id` you read. Nothing is
missed and nothing comes twice:

```sh
curl -N --oauth2-bearer "$WMM_LOG_KEY" "http://192.0.2.10:27587/api/log?after=48213"
```

Add `part=live-tv`, or another part from the table above, for one part's lines and the marked
moments. Two readers can follow at once; a third is refused with 429 until one of them stops.

About the key:

- It is shown once, when it is made. The server keeps only a hash of it, with its name and its
  last four characters.
- There is one at a time. A new one takes the last one's place.
- It opens `GET /api/log` and nothing else: not the other routes on this page, not your library,
  and not a video.
- It ends when detailed logging ends, when an admin ends it, and when the admin who made it stops
  being one.
- At home it works over plain HTTP. Away from home it works only over HTTPS, and only while
  [admin settings away from home](accounts-and-security.md#admin-settings-away-from-home) are
  on; making one there asks for your password again.
- Send it as `--oauth2-bearer` or an `Authorization: Bearer` header. It isn't taken in an address,
  where it would end up in other logs.

## Mark a moment, and what the server finds

When you see something go wrong, mark it. A mark is a line in the log with your note, and the
lines of the two minutes either side of it are kept for their seven days even if the log is full.

While detailed logging is on, the server also looks through the lines as it keeps them, and lists
what went wrong: a part of a video that could not be made, a request that failed on the server, a
wait in the middle of a play, a slow start, every tuner busy, a play refused, a connection that
stalled, answers that took too long, trouble with a worker. The same thing happening again adds to
the one already listed. These are rules in the server's own code: no AI reads the log unless you
give one the key.

## What is in it, and what isn't

Every line the server keeps is cleaned first:

- An address becomes "at home" or "away".
- A folder path is cut to the file's name, and an address on the web loses its host and
  everything after a `?`.
- A password, a key, a token or a cookie is never kept. Neither is anything named like one, or made
  like one.
- A person's name is replaced with "someone". Beside the line the server keeps whose request it
  was, so an admin reading the log in the app sees who; a play's lines lead to the play in
  Activity.

What a line does have is what an assistant needs: which play, session, channel or recording it is
about, file names, and what the server did and when. File names say what was watched.

Whoever reads with the key gets less than an admin does: no person at all, a device as its kind
("WatchMyMedia for Android TV") and not the name you gave it, and a stand-in such as `machine-4f1c`
for a worker's name. The download is the same.

Turning detailed logging on or off, and making or ending a key, are logged with who did it.

## The routes

All but the first are for admins, at home or
[away from home over HTTPS](accounts-and-security.md#admin-settings-away-from-home). The server's
`/api/docs` has every field.

| Route | What it does |
|---|---|
| `GET /api/log` | Follow the log, as above: an admin's sign-in or the key |
| `GET /api/log/lines` | A page of lines, newest first: `before`, `part`, `level`, `found`, `limit` |
| `GET /api/log/state` | Whether detailed logging is on, until when, the key's name and when it was last used |
| `PUT /api/log/detailed` | `{"action":"turnOn","parts":["playback"]}`, `{"action":"addHour"}` or `{"action":"turnOff"}` |
| `POST /api/log/key`, `DELETE /api/log/key` | Make a key with a `name`, and end it |
| `POST /api/log/marks` | Mark this moment, with a `note` if you like |
| `GET /api/log/found` | What the server found |
| `GET /api/log/download` | The last hour as a text file, with nobody named in it |
