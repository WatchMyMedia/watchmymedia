# The library and the web app

How the server builds its library, what the web app's pages are, and what Activity records.
The guide covers [naming your folders](https://watchmy.media/guide/name-your-files),
[fixing a wrong match](https://watchmy.media/guide/fix-matches) and
[arranging Home](https://watchmy.media/guide/rows).

## Metadata from TMDB

Metadata and artwork come from [TMDB](https://www.themoviedb.org/). Create a free account,
request an API key under Settings → API, then add it in WatchMyMedia’s Settings › General.
`WATCHMYMEDIA_TMDB_API_KEY` and `tmdb.api_key` in config.yaml also work; a key saved
in Settings wins over both. Without a key the server still scans and lists files
but cannot match them. Setup and Home explain how to add the key later.

Matching stores a title's cast with TMDB's ID for each person, so a cast member opens
their movies and shows in the library, and the movie's TMDB collection, so a collection
lists the films the library lacks. Titles matched by an earlier version are fetched from
TMDB again once, in the background, 200 at a time with a two-minute pause between
batches: about 40 minutes for a library of 4,000 titles. Pages never wait for it.
Until a title is done, its cast members don't link to their titles.

## Review scores

Movie and show pages can show review scores beside TMDB's: Rotten Tomatoes' critics (RT)
and audience (RT Audience), IMDb, Metacritic, and Metacritic's users, Letterboxd, Trakt,
TMDB, Roger Ebert and MyAnimeList. They come from [MDBList](https://mdblist.com/) with an
admin's MDBList API key, the same key MDBList lists use. They are off until an admin turns
them on in **Settings › Server › Ratings**, which needs the key stored first; clearing the
key turns them off.

Each score is a label and a number in the source's own scale, never a logo: RT 92%, IMDb
7.8, Metacritic 73, Roger Ebert 3.5/4, with how many reviews or votes it is from where the
source says. The server words every score, so every app shows a new source the same way.
Settings › Server › Ratings chooses which sources are shown and in what order (RT, RT
Audience, IMDb and Metacritic at first) and shows how many titles have each, whether a
fetch is under way, when scores were last fetched and for how many titles, when they will
next be fetched and for how many, how many titles MDBList has no entry for, MDBList's
requests left today out of the key's daily allowance, and when and why the last fetch
failed. A movie or show page shows the chosen scores the title has, in that order. Where
one score is shown (cards on Home and in the grids, a person's titles, lists and search),
it is the first chosen source the title has, in place of TMDB's.

**What MDBList is sent.** The TMDB IDs of the movies and shows in your libraries, up to 100
in a request, with the key, and about once a day the key alone, to read how many requests are
left. Nothing else: no titles, files, folders, accounts or what anyone watched. MDBList does learn which titles your libraries hold. Nothing is sent while
review scores are off.

**When scores are fetched.** Every title once, newest first, then again every 2 days in its
first 60 days, weekly in its first year and monthly after. A title MDBList doesn't have is
asked about again after 30 days. Opening the page of a title not yet fetched fetches it
within about a minute, and an admin can fetch a title's scores again from its page; while
MDBList's limit, the requests kept for lists or an error holds fetching back, the page says
so instead. A source that stops scoring a title loses its score there at the next fetch. Turning scores
off keeps the ones stored, so turning them on again fetches nothing the server already
has; scores of titles no library holds any more are deleted each week.

**MDBList's daily limit.** Lists and review scores share the key's requests. Each UTC day,
scores use at most half of the requests MDBList says are left when they first ask that day,
and stop while 200 or fewer are left, keeping those for lists. When MDBList says the day's
limit is used up, scores wait for the time it gives or midnight UTC; when it refuses the
key, they wait 6 hours or until a key is saved. When MDBList can't be reached or answers
with an error, scores wait 5 minutes, then twice as long after each failure in a row, up
to 6 hours, until a fetch works. A lookup MDBList answers with not found marks its titles
as ones MDBList doesn't have; one whose reply can't be read is tried again the next day,
and the lookups after it go on.

TMDB's own score is refreshed on the same schedule from TMDB, with the server's TMDB key,
whether or not review scores are on, with how many votes it is from, so a page can tell a
classic from a title three people rated.

## Libraries and their folders

A server is meant to have one Movies library and one TV Shows library, and each can read
more than one folder: one per drive, or a folder for 4K copies beside the main one. Movies
and TV Shows, in the web app and in every app, list what all of a library's folders hold
together. A movie or a show with files in two folders is one title: a movie's copies are
versions to pick from when it plays, and a show has the seasons and episodes of both.

Settings › Libraries shows every folder under its library, with how many files it has and
when it was last scanned.

- **Add a folder.** Choose Movies or TV Shows and the folder on the server. It joins the
  library that type already has and is scanned at once; the first folder of a type makes
  the library, and you name it. A folder inside, or around, a folder some library already
  reads is refused. A library's own page adds a folder to that library, and removes one
  while another is left. First-run setup takes more than one folder for each as well.
- **Put a type in one library.** A server set up with two movie libraries or two TV
  libraries keeps them until you combine them, and until then Movies and TV Shows open only
  the first of each. Settings › Libraries says so and offers to put that type's folders in
  one library; you choose which library they join. To move a single folder, use
  **Move to…** on its row, or drag it onto another library on a wide screen.
- **Nothing moves until you confirm.** Either way opens a page that says what will change,
  with counts from your own library, before anything does. Away from home it asks for your
  password.

Moving a folder into a library of the same kind keeps everyone's watched marks and resume
points. Where someone has one on both copies of a title, the one further along stays.
The files keep their downloads, subtitles and skip markers, and nothing on disk is moved
or renamed. The library left with no folder is removed, with its name, the rows people
arranged on its page and where requests for it were sent; the library the folders join
keeps its own. A library moves all its folders together or none: one folder can't leave
the others behind.

Moving a folder to the other kind (a folder added as TV that holds movies) is different.
Its files are read again as that kind and matched afresh, so the shows or movies made
from them leave, and watched marks on them go too: an episode's mark can't follow a movie.
The page says how many before you confirm. Nothing on disk changes here either.

Removing a folder from a library leaves its files on disk. The titles that were only in
that folder go, with the watched marks on them; a title with files in another folder
stays.

If one folder can't be reached, such as a drive that is unplugged, the others are scanned
as usual. The unreachable folder's files stay in the library as they were, and its row in
Settings › Libraries says it couldn't be reached and when that was last tried. They play
again once the drive is back.

## Scanning

Every folder is scanned at startup, when files change on disk (just the files that changed),
every 15 minutes for anything the watcher missed (Settings › Libraries), and on demand from
the UI.

Scans read these video files: `.mkv`, `.mk3d`, `.mp4`, `.m4v`, `.mov`, `.qt`, `.f4v`, `.3gp`,
`.3g2`, `.webm`, `.avi`, `.wmv`, `.asf`, `.flv`, `.ts`, `.m2ts`, `.mts`, `.m2t`, `.tp`, `.trp`,
`.mpg`, `.mpeg`, `.mpe`, `.vob`, `.vro`, `.ogv`, `.ogm`, `.divx`, `.wtv`, `.dvr-ms`,
`.mxf`, `.dv`, `.rm` and `.rmvb`. Most devices play few of them as they are, so the server converts the rest. Files of
the types added later count as added on the date the file was last changed, not when a scan
first finds them, so old files don't fill Recently added after an update.

A disc copied as folders (`BDMV`, `VIDEO_TS`) isn't read: its clips have no titles of their own
and would each be listed as a film. Disc images (`.iso`) aren't read either. Make one video file
of the film, an MKV for example, and the server lists that.

## The web app

`/` home (hero, recently added and aired rows), `/tv` and `/movies` (rows plus a filterable,
sortable grid, and for a movie library its collections), `/search`, `/shows/:id` with season
pages, `/movies/:id`, `/people/:personId` (a cast member's movies and shows in the library),
and `/play/:fileId` for the player. `/activity` is Now playing, with History, Stats, People,
Devices, Downloads and Log beside it, a page for every viewing (`/activity/history/:id`), one for each person
(`/activity/users/:id`), one for each device (`/activity/devices/:id`) and one for each movie and
show (`/activity/stats/titles/movie/:id`, `/activity/stats/titles/show/:id`); see Activity below. `/settings` is Settings, a tab per page: Playback and Account & devices for
everyone, then General, Libraries, Users, Watch history, Transcoding, Security and
Backups for admins (`/admin` redirects there), and
`/libraries/:id/files` is the diagnostics view with scan/match controls and the fix-match
dialog. `/setup` is the first-run wizard.

While a movie, an episode or a channel plays, the web app tells the browser what it is, so
the system's media controls (Now Playing on a Mac, the media overlay on Windows, Chrome's
media controls, a phone's lock screen) show its title and poster, or the program and its
channel. Media keys and headphone buttons play and pause; for a movie or an episode they
also seek back and forward and go to the previous or next episode, as the player's own
buttons do. Live TV takes play and pause only. In Chrome, leaving a tab where a video plays
can open it in picture in picture, where Chrome allows that. While casting, the page is the
TV's remote and gives the system's controls nothing.

The Unmatched view of TV Shows and Movies groups files by the one decision that fixes them.
When a show is right but TMDB numbers its seasons differently from your files (a later season
listed as a show of its own, a show split into parts, numbers that run past a season's end),
**Line up seasons** shows a row per season with where the server thinks it starts on TMDB and
why; an admin matches the whole card at once, or uses **Line up…** to choose the show, season
and episode the first file is and see what every file becomes first. The choice is remembered
for the folder, so later episodes of that season match on their own. Matching is done on the
web; the apps have no screen for it.

Each library also has **Changes**, every change to what a file is matched to, with who or what
made it and an undo, and **Check matches**, the server's own check of matched files against
their episode's title, air date and length (a movie's date alone). With AI on, **Find matches**
proposes matches for the Unmatched view, which an admin applies. All three are described in
[AI features](ai.md#changes-undo-and-check-matches); Changes and Check matches work without AI.

Until then, an episode whose show is found but whose season or episode TMDB doesn't list yet
still plays: it appears on the show's page in its place, named after its file, in every app,
with resume and watched marks like any other. It stays in the Unmatched view and is looked
up on TMDB again each day. Once TMDB lists the episode it takes TMDB's title and picture,
keeping everyone's progress; lining it up elsewhere carries the progress with it. Files named
by air date, specials and files with no numbers still need a person.

Search lists movies, shows and episodes that have a file to play, by title or original
title, each group with its best matches first: the whole title, then titles that start with
what you typed, then titles where it starts a word, then anywhere in a title. Capitals,
accents and punctuation don't matter ("amelie" finds *Amélie*, "spiderman" and "spider man"
find *Spider-Man*), the words can be in any order or left out ("lord rings"), and a year
after them finds the title from that year ("dune 2021"). The server does the matching, so
the apps search the same way.

Sorting by title leaves out a leading "The", "A" or "An", so *The Matrix* is listed under M
in the grid and its A–Z bar, in collections and in lists sorted by title. An admin can turn
that off in Settings › Libraries › Sorting (**Leave out The, A and An**): titles then sort as
they are written, *The Matrix* under T. It is one choice for every library and everyone, it
takes effect at once with no rescan, and every app follows it, since the server does the
sorting, and a grid the apps fill from several servers keeps each server's order. The titles
shown don't change.

An admin can also give one movie or show a sort title, from **Sort title…** in the ⋯ menu on
its page on the web: what it is listed as when titles sort by name, used exactly as typed,
article and all, whatever the switch says. Use it for the one title the rule gets wrong, or to
keep a series in story order. A refresh from TMDB keeps it; Fix match to another title starts
without one. Leave the field empty, or choose **Use the title**, to go back to the rule.

"Recently added" rows, the added sort and the NEW badge use each file's modified date
from when a scan first found it, so the first scan of an existing collection keeps the
order the files arrived in. A file that changes later keeps its place. Files copied
without keeping their dates (for example plain `cp`) take the copy
time; `rsync -a` and `cp -p` keep the originals.

## Activity

The server records every play itself: the player reports each state change and a heartbeat (every 10 seconds while playing, 30 while paused),
bytes are counted where they are sent, and ffmpeg reports its own speed. Admins see Activity
in the top bar from anywhere they sign in; stopping a play, deleting history and revoking a
download also work over HTTPS while remote admin is on, or from `network.admin_networks`:

- **Now playing**: a sentence first (how many are watching, and whether the server keeps up),
  then a row for each play and each Live TV channel: who, on which device, at home or away, how
  far in and when it ends, and in plain words how it plays and why. Stream details, closed
  until asked for, has the file beside what is sent, the rate, how it started and waited, the
  conversion's speed and lead, Automatic quality's changes (or, at a fixed quality, the step
  down it would have taken) and the server's reasons as it gave them. The menu at the end of a
  row opens the title or the person and, last, lets an admin stop the play with a message the
  viewer sees. Under the plays are the recordings running, what was watched earlier today, and
  what records next while nothing does. Beside them, admins see what the server has in use:
  conversions, sending away from home, the Live TV tuners and who holds them, and space for
  converted files, and with [transcoding workers](workers.md) each machine's share, or why it is
  taking no plays.
- **History**: every viewing by day, newest first, with each day's total, and each viewing
  saying whether it was finished or where it stopped, and a mark if it kept its viewer waiting.
  Filter has **Had trouble**, for those alone. A viewing is one watch of one title, in as many
  sittings as it took. Episodes of a
  show watched one after another fold into a line that opens in place; More has a switch for
  that, the CSV export and, last and for admins, deleting viewings. Search matches any part of a
  title, `S02E03`, people, devices and the start of an IP address, and answers in milliseconds
  even over a quarter of a million plays. Capitals and Latin letters' accents make no
  difference, nor does ß typed as ss. What was brought from Plex is History's other source,
  searched by title and narrowed by date: titles and when they were watched, as Plex says
  nothing of how long or how.
- **A viewing** has a page of its own: how it went in a sentence, the parts of the title that
  were watched with its jumps, waits and changes in order, each sitting, the stream's details, and
  the same person's other viewings of it. A viewing from before the server kept those says so.
  Admins also see the server's own lines for it. An old link to a play's log opens its viewing at
  those lines.
- **Stats**: for 7, 30 or 90 days, 12 months or all time, and for admins one person or one
  library, seen two ways, and by admins two more: Library and, on a server with Live TV,
  Live TV, which is of everyone and every channel ([live-tv.md](live-tv.md)). **Watching**, by time watched or by viewings, has the figures beside
  those of the period before, each day by movies and episodes, how things played and why some were
  converted, with the device or the person's setting a reason mostly came from, a weekday-by-hour
  heatmap, the devices used most, and the shows, movies and people watched most, the titles by
  time or by how many people watched them. **Playback** has how soon plays started, how many
  viewings had trouble and how long they waited beside the period before; the trouble each day, on
  what, from where and by how it was sent; how long plays take to start on each device; and for
  admins the most streams at once each day, what the server sent, how much of it away from home,
  and which machines converted. A reason, a day's trouble or a line of where it was opens those
  viewings in History. Each chart can be read as a table. Where history is kept for less long than
  the period, a line says from which day.
- **Stats › Library**, for admins: what is watched of everything the library has. It counts the
  titles watched in the period, those nobody has ever watched and those nobody has watched in a
  year, with the space their files take, and those converted every time of three viewings or more.
  Under that is a list of the titles: viewings, people, time watched, when each was watched last,
  how many viewings were finished, how it played and its size. The list can be searched, kept to
  movies or shows, to one library, and to the titles never watched, not watched in a year, started
  three times or more in the period and never finished by anyone, in it or before, or converted
  every time; it sorts by any column and exports as CSV. Never watched means that nobody has played
  any of it, here or in Plex, or marked it as watched; a film played before the server knew which
  film it was counts as watched. A mark doesn't say when, so a title with nothing but a mark is in
  the list for all time and in no shorter one. A title in two libraries has a line for each. A line
  under the list says from which day the server knows of every viewing.
- **A title**, for admins, opens from that list: everyone who has watched it and how far each got,
  for a show each episode with how many people watched it and which had trouble, how it played, why
  it was converted and how many of its viewings had trouble, and its files with their formats, and
  the device that can't play them where there is one. All of it is over all time, and its viewings,
  the reasons and the trouble open those viewings in History. Specials are not counted in how far
  someone is. A title the library no longer has keeps its page while History has viewings of it,
  and one whose files can't be found, as while a drive is disconnected, says so. Neither page
  changes or deletes anything: they are there to read, and what to do about a title is up to you.
- **People**: a table of who watched last, what, and how much, which titles and mostly on what in
  the last 30 days, with whoever hasn't watched, and whoever's history is off, folded into a line
  under it. A person's page has how much they watch, what they watched lately and watch most, their
  devices and what those hold as downloads.
- **Devices**, for admins: every device that played something History kept, whose it is, when and
  where it was used last, and how its last 30 days went: how much was watched, the share played as
  the file is, how soon a play starts, and how many viewings had trouble. A person's browsers of one
  kind share a line that opens to each of them, as a browser that forgets its storage comes back as
  a new one, and devices not used in the last 30 days are folded into a line under the table. A
  device's page adds why it converts, with a way to those viewings, what it played lately, and the
  addresses it played from.
- **An address**, wherever an admin sees one, opens a panel of who connected from it: whether it is
  on your home network, over your tailnet or away from home, when it was first and last seen, and
  each person and device with how many viewings, and a way to those in History. A viewing counts at
  every address a sitting of it came from, so one begun away and finished at home is at both. With
  [Where addresses are](#where-addresses-are) turned on it also says, for an address away from
  home, roughly where it is and whose network it's on, and Activity says "Away · near Leeds" where
  it otherwise says only that something was away from home.
- **Downloads**: what each phone and tablet holds to watch without a connection, whose it is,
  how much space it takes and what is on its way, for everyone or one person, with Revoke for
  one title or for everything on a device (see [Offline downloads](apps.md#offline-downloads)).
  Transfer details, under a device that is fetching, has how fast each file is being sent and
  made, by which encoder, and since when.
- **Log**, for admins where server settings open: the log the server keeps, newest first and read
  on while the page is in sight, for everything or one part of the server, with Pause. Turning
  detailed logging on for an hour adds every step, and lists what the server found going wrong,
  each with its own lines and a way to its viewing. One button copies the worst 20 of them with
  their lines, to paste to an assistant. Mark this moment puts your note among the lines. A key lets
  an assistant or a script [follow the log](server-log.md#follow-it-with-a-key) while you use the
  apps; it is shown once.

Each play keeps its own lines from the server's log, cleaned of addresses, paths and names, for
as long as Activity keeps the play; with AI on, an admin can ask why it played as it did
([A play's log](ai.md#activity-a-plays-log-and-why-a-play-stuttered)). Where it jumped and
where it waited for the server, how often and how long, and how long it took to start are kept
with it too. A viewing counts as having had trouble once it waited five seconds in all, or three
times; the start doesn't count, nor does waiting for other sound, subtitles or another quality you
picked, nor a wait of under five seconds straight after a jump. A stutter in the first ten seconds
after the picture came is part of the start, while such stutters come to under five seconds: it
adds to how long the play took to start, and is no wait. A wait after a change the app made by
itself does count. A play cut off by a crash or a power cut isn't known to have waited or not.
With each wait the server keeps what it could tell of the cause: this server, when it was still
making the stream and the player had caught up with it; the connection, when the player had just
measured its link as slower than the stream needs; or not known.

A period counts whole days in the server's time zone: the last 30 days are today and the 29
before it, and a play counts once it has ended. A resumed play is one viewing: History has it
under the day it was last picked up, and by viewings the heatmap has it at the hour it began.

What Stats' Library says of a title goes by more than History, which can be trimmed and starts when
the server did. A title counts as never watched only when nobody has a viewing of it, a watched mark
on it or a place in it further in than the shortest play kept, none of its files was played before
it was matched, and Plex's own history, where that was brought over, has none either. One not
watched in a year was watched, but every one of those is more than a year old: a mark made last
month keeps a title out, as it may stand for something watched on Plex. What was watched before the
day History goes back to, by someone who has since left or who has cleared their mark, can't be
known, so the page says which day that is. Started and left means three viewings or more in the
period and nobody who ever finished it, in the period or before; converted every time means three or
more, and none played as the file is. A show is one title, with all its episodes' viewings and
files. A film in two libraries is two titles, and one with two files, or files in two folders of one
library, is one. Files that are missing and trailers don't count, and a title with no file left is
in no list, though its page stays while History has a viewing of it. The server may give a deleted
title's number to one added later: from then on the old viewings stay in History by name, without a
page to open, and count for no title here. Someone whose history is off counts as having watched,
and isn't named.

The reasons plays were converted count the plays whose sound or picture was converted, not those
only repackaged, which play the file as it is. One converted only for Boost dialogue or Reduce
loud sounds counts under that setting.

The Activity API also reports complete server-prepared ranges and lead for HLS
plays, even when a short ffmpeg run ends before its first progress update.
These ranges describe media ready on the server, not the viewer's player buffer.
More numbers, under Now playing's server column, has the encoders by name, how much was sent
lately and how many downloads are being made smaller.

Everyone gets "My history" in the account menu; for people who aren't admins it opens their
own Now playing, History and Stats only.
Movie and show pages show who watched them. Settings › Watch history has the shortest play to
keep (two minutes, unless it reached the credits), whether carrying on later counts as one
viewing, how long to keep history, whether everyone may see what is playing now, and
[where addresses are](#where-addresses-are). Each user
has a "Record history" switch, in Settings › Users. History stays on the server.

### Where addresses are

Activity can say roughly where an address away from home is: the town, its region and country,
and the name of the provider whose network it's on. Only admins see it. It is off until an admin
turns it on, in Settings › Watch history or from an address's panel in Activity.

- **What it fetches.** Turning it on has the server fetch two free databases by
  [DB-IP](https://db-ip.com) from `downloads.watchmy.media`, with no account and no key: about
  65 MB to download and 135 MB on disk, in `<data_dir>/geoip`, outside backups. They are read a
  little at a time, so they take next to no memory. It asks for newer ones once a day, sending
  only its version, and they change once a month. When a fetch doesn't work it goes on using the
  ones it has. Settings shows the databases' date and size, and why a fetch didn't work. **Fetch
  again** asks now. Turning it off deletes them.
- **No address leaves the server.** It looks each address up in those files, on its own disk, as
  a page is opened, and doesn't keep the place with the history. "Open Leeds in a map", in an
  address's panel, searches OpenStreetMap for the town by its name, and gives it no address.
- **The place is the provider's.** It is where the provider registers the address, and whoever
  used it can be a town or more away. A phone on mobile data can be further. It is a town, or the
  part of a large city the database names, and nothing finer: the databases hold coordinates and
  postal codes as well, and the server doesn't read them. Some addresses are in neither database,
  and the panel says so.
- **An address at home or on your tailnet** isn't looked up, and nor is the server's own. Where
  people away from home show with the server's own address, a proxy in front of it isn't passing
  theirs on.
- **Behind a proxy** the server has a viewer's address only when the proxy knows it, passes it on
  in `X-Forwarded-For` and is trusted by the server. A proxy the server doesn't trust leaves what
  people watch through it with no address: there is none to open and nothing to look up, and
  Stream details say **Not known**. Settings › Watch history then names a proxy on this machine
  or a private network, under Where addresses are, with what to check before trusting it. A
  trusted proxy that doesn't know the addresses, or doesn't pass them on, shows everybody with
  one address, as at home, and nothing warns of it. See
  [Viewers' addresses behind a proxy](remote-access.md#viewers-addresses-behind-a-proxy).
- **A server told never to reach the internet** (`updates.enabled: false`) can't turn it on, and
  fetches none of these, MaxMind's included. `places.url` in the config file
  (`WATCHMYMEDIA_PLACES_URL`) is the folder DB-IP's databases are fetched from; with it empty the
  same holds.

**Use MaxMind's database**, under it, has the server fetch
[MaxMind](https://www.maxmind.com)'s two GeoLite databases in place of DB-IP's. They also say how
far off the town may be and the time there, and newer ones come out about twice a week. They need
a free MaxMind account:

1. At maxmind.com, [sign up for GeoLite](https://www.maxmind.com/en/geolite2/signup). Using it
   means agreeing to [its terms](https://www.maxmind.com/en/geolite/eula).
2. In the account, open **Manage License Keys** and choose **Generate new license key**.
3. In Settings › Watch history, under Use MaxMind's database, choose **Set up**, paste the
   Account ID and the license key, and save.

The server checks the key with MaxMind before it keeps it, and DB-IP's databases are used, and
kept new, until MaxMind's are in place. The key is never shown again, only that one is kept and for which Account
ID: it is in the server's database and its backups, and in no reply or log. MaxMind's terms give
30 days to delete a database once a newer one is out, so one that MaxMind hasn't confirmed as its
newest for 30 days is deleted. **Remove** deletes the key and MaxMind's databases from the server,
which goes back to DB-IP's.

The places are [IP Geolocation by DB-IP](https://db-ip.com), under the
[Creative Commons Attribution 4.0 license](https://creativecommons.org/licenses/by/4.0/). With a
MaxMind key: This product includes GeoLite Data created by MaxMind, available from
<https://www.maxmind.com>. A page of Activity that says a town has the credit of the database it's
from at its foot, and so does an address's panel.
