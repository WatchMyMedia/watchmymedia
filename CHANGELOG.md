# Changelog

What each release changes, newest first, written for the people who run WatchMyMedia.
`make release-tag VERSION=vX.Y.Z` only tags a version that has a section here, and the release
workflow puts the section on the GitHub release. A pre-release such as
`v0.4.0-rc.1` uses the section of the release it leads to.

## 3.7.0

Films keep playing when a graphics card fails part way through, the TV apps have new player
controls, and the server can put a subtitle's timing right. When the GPU stops converting, the
server tries again, then moves the play to the processor, and rests the GPU before trusting it
again. On Android TV, Fire TV, Samsung and LG, the player's controls are drawn without boxes,
with one gold ring that moves between them; Apple TV's questions and prompts over the picture
match. Fix subtitle timing, off until an admin turns it on, corrects subtitles that run early,
late or at another speed. In the web's Settings, one bar at the bottom of the window says what
isn't saved. This release changes the server, with the web app it serves, the Mac and Windows
apps, and the Android TV, Fire TV, Samsung and LG, Apple TV, and iPhone and iPad apps. Phones
and tablets with Android get nothing new. No beta of it ran, and no real GPU failure has been
through it; "What was tested", at the end, says what has run where.

- This release changes the server's database. Back up before updating: Settings › Backups › Back
  up now, or `watchmymedia backup`. Going back to 3.6.0 afterward needs that backup.
- The server is at API level 54, which adds fixing a subtitle's timing. What older apps ask for
  is as it was, so 3.7.0 apps work with older servers and older apps with a 3.7.0 server.
- Text subtitles the server had already converted are converted again, once, the first time each
  is played. For a track inside a large file on a slow drive that can take a few minutes, when
  the file is played as it is.
- Workers follow their server as before: change the tag to 3.7.0 in a worker's `docker run`,
  Compose or Kubernetes file when you update the server.

**When a GPU fails during a film**

- Before, a failure part way through ended most plays with an error, and every new play tried
  the same GPU again. Now the server starts the conversion again while the player goes on with
  what it holds, so a single failure is seldom seen.
- If it fails again, the server decodes and scales on the processor and keeps the encoding on
  the GPU. If that fails twice too, the app starts the play again at its place, on the
  processor, at up to 1080p in SDR.
- A conversion that makes nothing for 20 seconds is stopped, and the play moves to the processor
  at once.
- A GPU that failed a play rests for 30 seconds, and for longer each time it fails again, up to
  15 minutes. New plays convert on the processor meanwhile, as many as it keeps up with.
- A file that can't be read, or a full disk, isn't counted against the GPU. The server's log
  says what failed and why.
- A play on a transcoding worker moves to another machine, or to the server where your setting
  lets it convert.
- A Live TV channel on Automatic moves to the processor and keeps its tuner. One at a fixed
  quality still ends.
- The web player starts again by itself, at the same place and quality, when its stream ends at
  the server. The phone and TV apps already did.

**The player's controls on TVs**

- On Android TV, Fire TV, Samsung and LG, a control is a picture, its name and what it is set to,
  with no box: the quality, the season, the audio and subtitles, the next episode. Skip intro,
  Play now and a prompt's main answer keep their burgundy, and on Samsung and LG so does Pause.
- One gold ring shows where focus is, and glides to the next control. A key pressed on the way
  turns it there and then.
- Quality opens a short menu over its own control. Audio and subtitles, and Episodes, stay in the
  panel at the side.
- Controls, panels and prompts slide in from where they belong and leave the same way. No key
  waits for them, and nothing slides when the TV is set to show less motion.
- On Apple TV, the questions, Up next and the prompts over the picture lose their gray boxes until
  they have focus. The system's own player controls are as they were.
- Live TV's controls are drawn the same way.
- Words over the picture can be read on a white picture.

**Fix subtitle timing**

- An admin turns it on under Settings › Audio & subtitles on the web. It is for subtitles that
  come from outside the video: a file beside it, or a download that isn't an exact match.
- The server compares the subtitle with one that is known to fit: a text track inside the video,
  an exact-match download, or the times of the video's picture subtitles. When one speed and one
  shift explain the difference, everyone gets a corrected copy from the next play on. The
  subtitle file isn't changed.
- A subtitle made for another cut of the film, and any the server isn't sure of, is served as it
  came. A video with nothing to compare with can't be checked, and the sound isn't listened to.
- Subtitles are checked in the background, one at a time, the first time their video is played.
- In the web player, admins have Fix timing and Use original timing, which change the subtitle
  while the video plays on.
- While it is on, the automatic download can take a subtitle that isn't an exact match, once the
  server has checked that it fits. It leaves five of the day's downloads for people to pick.
- A search for subtitles online lists the ones made for the video's frame rate after the exact
  matches, and says so. This doesn't need the setting.

**Saving in Settings, on the web**

- One bar at the bottom of the window shows while something isn't saved, and stays in view on
  long pages. It names what changed, then says Saving…, Saved, or Not saved and why, with Try
  again. Ctrl+S or ⌘S saves.
- A setting that differs from what is saved is marked Changed.
- Leaving a page with changes offers Keep editing, Leave without saving, and Save and leave.
- Every switch and choice that saves at once says so in its own row.

**Fixes**

- Films with TrueHD sound failed to start on an Android device whose receiver takes TrueHD, when
  the film couldn't be played as the file is. The sound is now converted for those plays, without
  Atmos height. TrueHD is still sent untouched when the file is played as it is.
- A subtitle line its author placed at the top, clear of words already in the picture, was drawn
  at the bottom over them. It stays at the top now, on every app; iPhone, iPad and Apple TV need
  this version of the app. Text tracks inside MP4 and MOV files keep every line at the bottom.
- Subtitles burned into the picture at another timing lost their colors and their place.
- A timing set by hand was forgotten when another subtitle was picked and then the first one
  again in the same play, on the web and on Samsung and LG.
- On Apple TV, a stream that ended during a skip came back paused. On Apple TV, iPhone and iPad it
  could also come back at the place before the skip.
- Two requests far apart in one play, which a proxy can leave waiting after a skip, made the
  server start the conversion over and over until both failed.
- Android TV: Go live on a recording still being made couldn't be reached with the remote. Rows
  also measured all their cards again each time focus came or went, and OK on an episode moved
  focus to Play only after the page had scrolled.
- Apple TV: "Are you still watching?" over a playing channel had nothing focused. With Reduce
  Motion on, panels, rows and scrolling text now hold still.
- Samsung and LG: On now's list ran off the bottom of the screen, and focus was lost after Don't
  record it and after a subtitle download. Rows and lists move with less work for the TV, and
  hold still when less motion is asked for.
- Two of Watch history's settings changed quickly undid each other. When another admin has
  changed what a person can watch, that person's page shows the new limits, where it refused
  every change until a reload.
- Remote upload limit takes a number such as 1.001 Mbps.
- A tuner is let go a moment sooner when a recording ends.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.7.0. Earlier Mac and Windows apps offer the update under Check for updates.
- The Android app (phone, tablet, Android TV and Fire TV on Fire OS), the iPhone and iPad app,
  the Apple TV app, the Samsung and LG TV app and the Fire TV app for Vega OS are 3.7.0. On
  Android phones and tablets it does what 3.6.0 does.
- The Cast receiver also learns to start a play again when its stream ends at the server. It
  isn't part of these downloads: it reaches every Cast device by itself once it is put online.
- What was tested. No beta of this release ran. The server's tests cover a conversion that is
  refused, stops part way or hangs, with a stand-in for ffmpeg, for films, workers and Live TV.
  In a browser on a Mac, against a server whose GPU conversions were made to fail, a refused one
  had the picture back at its place in 0.3 seconds and a hung one in 21. Subtitle timing was
  measured on 195 real files with subtitles moved on purpose: 94% were put right, 98% of those
  already in step were recognized, and another title's subtitle was never accepted. It was also
  tried on a running server with a made-up film. The TV controls were looked at on a Google TV
  Streamer and a Samsung QN90D over a library film. On the QN90D a press takes as long as it did
  with the old controls, and panels still drop a few more frames as they open and close. The
  Apple TV app was tried in a simulator, its skip against a stream made to end. The save bar was
  tried in a browser, at a desktop's and a phone's width, against a throwaway server. Each app's
  test suite passed. Not tried yet: a real GPU failure, and Intel, NVIDIA or AMD graphics; a real
  OpenSubtitles account with Fix subtitle timing; how long its checks take on a small NAS; a
  TrueHD film on a real receiver; a film with words in the picture under a line placed at the
  top; the new controls on a real LG, Fire TV or Apple TV, and over Live TV on any real TV; a
  real iPhone or iPad; a Cast device; Safari and Firefox; and a screen reader.

## 3.6.0

People can now act on several titles at once, and a server says what it can do and what is left
to set up. On the web, Android phones and tablets, iPhone and iPad, Select picks movies, shows or
episodes to mark watched, add to a watchlist or take off Continue watching, and admins can delete
them through Radarr and Sonarr from one dialog that says what goes and what stays before anything
does. Every app, the TVs included, can mark a show watched up to an episode. For admins, a new
server is set up in up to five steps, and Settings opens on Setup & features, which lists what
needs attention and what the server could do next. A household gets languages of its own, and
Away from home, review scores and Where addresses are each turn on in steps. This release changes
the server, with the web app it serves, the Mac and Windows apps, and the Android, iPhone and
iPad, Apple TV and Samsung and LG apps; the Cast receiver has no changes. Nothing in it has run
on a real server, phone, tablet or TV yet, and deleting several titles has met only stand-ins for
Radarr, Sonarr and Seerr; "What was tested", at the end, says what has run where.

- This release changes the server's database. Back up before updating: Settings › Backups › Back
  up now, or `watchmymedia backup`. Going back to 3.5.2 afterward needs that backup.
- The server is at API level 53. Level 52 takes an action on several titles in one call, and
  level 53 keeps the household's languages and what Setup & features shows. The apps offer what
  is new only to a server that has it, and what older apps ask for is as it was, so 3.6.0 apps
  work with older servers and older apps with a 3.6.0 server.
- Workers follow their server as before: change the tag to 3.6.0 in a worker's `docker run`,
  Compose or Kubernetes file when you update the server.

**Selecting several titles**

- **On the web**, Movies and TV Shows, in the grid and the list, a show's episodes, lists,
  watchlists, collections and search results have a Select button, and a circle shows at a card's
  top left under the pointer. While selecting, a click selects a title or lets it go, Shift-click
  takes the range, and Select all takes what is listed and then offers the rest. ⌘A or Ctrl-A
  selects all, and Esc or Cancel leaves. A show's episodes stay selected across its season tabs.
  Home's rows have no selection.
- **On Android phones and tablets**, Select is in a card's long-press menu and in a new ⋮ beside
  Search on Movies and TV Shows. A season's menu starts with Select episodes…, which lists the
  show's episodes with a tab for each season. A tablet with a keyboard takes Ctrl-A, and a
  Shift-click for a range.
- **On iPhone and iPad**, Movies and TV Shows have a ⋯ with Select, and a card's menu has it too.
  A season's ⋯ has Select episodes…. An iPad with a pointer and a keyboard takes Shift-click,
  Command-click and Command-A.
- A bar then offers what applies to the selection: Mark watched or Mark unwatched, Add to
  watchlist…, Remove from Continue watching, Download on the phone and tablet apps, and Delete…
  for admins. Afterward it says how many titles it changed ("2 of 3 titles marked watched").
- A mark offers Undo in the message that follows it, and so does a watchlist change on the web
  and Android. Undo puts back what was there, a half-watched place included, and keeps a title
  someone changed in the meantime, saying so. The server takes an Undo for one minute.
- On the web, a watchlist's own page offers Remove from the watchlist, with Undo, and lists and
  watchlists can select titles the library doesn't have, to add them to a watchlist or take them
  off one.
- Where Android shows several servers' titles together, a mark goes to every server that has the
  title. Downloads, Remove from Continue watching and deletes act on the server in use, and the
  message counts what was left out.
- A selection holds 500 titles at most.
- All of it needs a 3.6.0 server: with an older one the apps look as they did. The TV apps have
  no selection.

**Mark watched up to here**

- An episode's menu has Mark watched up to here on every app, with a line saying how many
  episodes that is ("This episode and the 6 before it"). It marks the episode and every aired one
  before it in the numbered seasons, earlier seasons included. Specials are left out, and a
  special marks only itself.
- The count is the server's, so it includes aired episodes the library doesn't have and ones
  already watched.
- On the web, Android phones and tablets, iPhone and iPad it marks at once and offers Undo.
- On Android TV, Fire TV, Apple TV, and Samsung and LG TVs it is in an episode's More, and asks
  first ("Mark 16 episodes watched?", with what that covers), since a remote can't reach an Undo.
- It needs a 3.6.0 server.

**Deleting several titles**

- Admins can delete what they selected on the web, Android phones and tablets, iPhone and iPad,
  whatever Who can delete says. It deletes through Radarr and Sonarr, as deleting one title does,
  so a title neither of them manages stays. Away from home it asks for the password again.
- One dialog says what will happen before anything does. Each Radarr and Sonarr has a block of
  its own: what it deletes, how much, and whether the files go to its recycling bin or for good.
  Under them is what goes along, such as an episode that shares a file with a selected one, and
  what stays because no app manages it. The button counts only what goes. Radarr's and Sonarr's
  choices are asked once, with "Don't add them again from import lists" unchecked.
- A delete takes only what the dialog showed. When Radarr or Sonarr doesn't answer while the
  dialog checks, its titles are left out and stay, and a title whose own check failed is left out
  alone. Each gets a line saying which app, why, and that it stays ("Radarr can't delete its 2
  movies now: it didn't answer. They're left out, so they stay."). With nothing left to delete,
  the dialog says so and offers only OK.
- The server holds a delete to the check its dialog was shown. It refuses one that sends no
  check, or a check that is over ten minutes old, already used, another admin's or made for
  another selection, and the dialog then checks again before Delete can be pressed.
- The delete runs on the server, one movie or show at a time, so it goes on when the page or the
  app is closed. A line counts as it goes ("Deleting 6 of 14…") with Stop, which ends the run
  after the title being deleted, and then says what went and how much ("Deleted 14 episodes, 31.4
  GB."). One run goes at a time.
- Each Radarr or Sonarr is asked once for a movie or a show, where deleting a season's episodes
  one by one asked once for each. Seerr is told once for a movie or a show, and each folder is
  scanned once.
- Where an app has a recycling bin, a run waits for it longer than the 2 minutes one delete
  waits: the time to copy the files at 20 MB/s as well, up to 2 hours. A bin on another disk
  makes the move a copy.
- Why an app failed is said in plain words ("it didn't answer", "it refused the API key"). The
  detail is in the server's log.
- On the web, admins can delete several finished recordings from Recordings the same way, with
  "Allow these to be recorded again" unchecked.
- Settings › Security lists the two new actions that ask for the password away from home:
  deleting several titles, and changing who can watch several titles.

**More for admins while selecting, on the web**

- **Who can watch…**, for several movies and shows, lists each person with how many of the titles
  they can watch and why, and sets Follow limits, Always allow or Always hide for all of the
  titles at once. Each choice saves as it is made.
- **Fetch scores again**, on a server with review scores on, for up to 100 titles at a time.
- **Search now**, and **Monitor** or **Unmonitor**, for the selected episodes of a show Sonarr
  has. Missing episodes can be selected for these two.
- **Activity › History** selects viewings the same way, from More › Delete viewings…, with Shift
  ranges and Select all.

**Setting up a new server**

- A new server's setup, on the web, is up to five steps: What to watch; Posters, details and
  trailers; Languages and subtitles; Away from home; and Video conversion. Each has an address of
  its own, so the browser's Back and a reload keep the place.
- **What to watch** adds folders and a tuner, and waits until there is one or the other.
- **Posters, details and trailers** takes the TMDB key and, once it is saved, offers trailers
  from YouTube.
- **Languages and subtitles** sets the household's languages, with the browser's own in one
  press, and signs in to OpenSubtitles.
- **Away from home** asks whether people watch only at home for now, or away from home too. The
  second says what that takes, and offers to set it up now or keep it for later.
- **Video conversion** names the encoder the server found, how many plays it takes at once, and
  what happens when a GPU doesn't answer.
- A server with a tuner and no folders has three steps, and ends on Open Live TV.
- The last screen lists what is set up, what is still to do with what skipping it costs, and up
  to three things to do next.
- Leaving a step with something typed and not saved asks first. What a step saved stays saved.

**Setup & features**

- Settings › Server › Setup & features is new, and is where Settings opens for an admin. It lists
  what needs attention, what is new in this version, the setup steps still to do, and the
  features an admin can add, in groups: what people get from each, what it needs and what it
  sends. Backups and the version are at its foot.
- Each card reads what its own Settings page reads, so the two agree. A card that can't check
  says so, with Try again, and leaves the rest.
- A feature is marked New until the admin has been to the page since the version that brought it.
  That is kept with the account, so it is the same in every browser, and the tabs a new feature
  is set up on carry the mark too. An admin who has just set a server up sees nothing marked New.
- **What's new** shows the notes of the version the server runs, which are these. The server
  carries its own release's notes, whether or not it checks for updates.
- Home shows an admin one strip at a time: the one about TMDB, then the setup steps left, then
  what a new version added. A strip that is dismissed stays dismissed in every browser.
- A server AI key the provider refuses now needs attention, on Settings › Server › AI and on
  Setup & features: what the provider said, who is left without AI features, Replace the key and
  Check it again. A key whose account is out of credit says that instead.
- A task opened from the page goes back to it, and its last screen goes on to the next setup step
  that isn't done.
- Not now, on Live TV's setup steps, is kept for the server, where it was kept in one browser.
- Search settings finds the page and each of its cards.

**Languages for the household**

- An admin can set the household's languages, in order: in setup, or under Settings › Audio &
  subtitles › Languages for the household on the web. The page says how many people play with
  them.
- Someone with no audio languages of their own plays with the household's, and the same goes for
  subtitle languages: in the player, Live TV, downloads and the subtitles the server fetches.
  Emptying their own list goes back to the household's.
- While someone's audio languages are the household's and they haven't chosen how subtitles
  start, they get subtitles for audio they don't follow.
- A search for subtitles online, for someone with no subtitle languages of their own, asks for
  the languages set for the server's subtitle service, and for the household's only while none
  are set there.
- The web's Audio & subtitles shows the household's languages under Yours, with Choose my own.
  The Android, iPhone, iPad and TV apps show them as the person's own for now, and saving them
  there makes them so.

**Away from home, review scores and Where addresses are, in steps**

- **Away from home**, under Settings › Security on the web, takes the address people use from
  outside, sign-in protection and admin settings from anywhere, in order, and opens on the first
  still to do. Each can be skipped, and each is still on its own tab.
- The server checks that a typed address reaches it before it is saved. It asks the address which
  server answers there, follows no redirect and says where one leads, and keeps nothing of the
  answer. When nothing answers, Save it without the check keeps the address, and the task says it
  wasn't checked. Away from home the check asks for the password first.
- Admin settings from anywhere can be turned on only from home.
- **Turn on review scores** takes the place of the key's dialog and a switch that stayed off
  until a key was saved: get a key, enter it, which MDBList checks before the server keeps it,
  then choose the scores and their order.
- **Turn on Where addresses are** says what is fetched and from where, that no address leaves the
  server, and who sees the place, before anything is fetched. The switch it replaces started a 65
  MB download at once. A server told never to reach the internet says why it can't.

**Fixes**

- On the web, some pages scrolled sideways on a phone: a show with a long episode title, Home
  while editing rows, a list with titles the library doesn't have. The hidden name of a
  picture-only button still took room and widened the page. A name now takes room only while it
  shows, and stays inside the window.
- On the web, a collection's page and search results kept movies that had been deleted until a
  reload. Both now follow the library, and a collection left with fewer than two movies says so,
  where it showed an error.
- The server's play log wrote up to 200 lines at a time and could hold the database for 0.4 s,
  which kept a play's own writes waiting. It writes 25 at a time and leaves the database free
  between them.
- Samsung and LG: a title page's notice and the app's own notes are drawn in the same place, and
  one now takes the other's place, where it lay over it.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.6.0. Earlier Mac and Windows apps offer the update under Check for updates.
- The Android app (phone, tablet, Android TV and Fire TV on Fire OS), the iPhone and iPad app,
  the Apple TV app, the Samsung and LG TV app and the Fire TV app for Vega OS are 3.6.0. The Cast
  receiver has no changes.
- What was tested. No beta of this release ran, and no real server has run it. The server's tests
  cover a mixed selection marked in one change, Undo putting back a half-watched place and
  keeping a title changed since, marking up to an episode across seasons and specials, a limited
  person's hidden titles, and a delete of several against stand-ins for Radarr, Sonarr and Seerr:
  one call for each title, a shared episode file, a title no app manages, an app that doesn't
  answer during the check or after it, a check that is missing, old, used or another admin's,
  Stop, and a second run refused. The web app was walked in Chromium, at a desktop's and a
  phone's width, against throwaway servers on a Mac with made-up libraries and stand-ins for
  Radarr, Sonarr, TMDB and MDBList: selecting on every page that has it, a selection at the 500
  limit, each action, a delete of several through running, stopping, a failure and titles left
  out, Who can watch… through a proxy that made the browser look away from home, a new server's
  setup from its first step to its last, Setup & features as a new admin, as one from 3.5.1 and
  as a member, and the three tasks, with addresses that don't answer and that redirect. The
  Android app was looked at against its own made-up server on phone, tablet and Android TV
  emulators, and the iPhone, iPad and Apple TV apps against theirs in simulators, the delete's
  dialog with an app that doesn't answer included. The Samsung and LG app was driven with a
  remote's keys in a desktop browser against its preview's made-up server, and its Samsung, LG
  and Vega builds passed their checks. Each app's test suite and the server's passed. Not tried
  yet: a real library, and the update's database change on one; a real Radarr, Sonarr, Seerr or
  Plex, so a delete of several has deleted no real file, and a delete into a recycling bin on
  another disk was not timed; two Radarrs or two Sonarrs at once in a browser; a delete's
  password step away from home, beyond the tests and the apps' made-up servers; Away from home
  through a real outside address over HTTPS, with admin settings from outside and a passkey at
  the end; setup with a real TMDB key, a real OpenSubtitles account or a real tuner; MDBList
  refusing a real key; the download that Turn on Where addresses are starts, from the task; how
  long Who can watch… takes for hundreds of titles on a small server; Safari and Firefox; a
  Shift-click on a real tablet or iPad; the selection bar on an iPad with iOS 18; a real phone,
  tablet, TV or Apple TV; the Windows app on Windows; and a screen reader.

## 3.5.2

Activity now says how well plays went, on which devices, and what of the library is watched, and
an admin can have it say roughly where an address away from home is. Stats has three more views
beside Watching: Playback, with how soon plays start and where the trouble was; Library, with
the titles nobody has watched and who watched each one; and Live TV, with totals by channel and
day. Devices is a new tab, with a page for each device. An address opens a panel of who
connected from it and, with Where addresses are turned on, the town and the provider, looked up
in databases on the server's own disk, so no address is sent anywhere. All of it is in the web
app. This release changes only the server, with the web app it serves, so only the server was
built: the apps stay at 3.5.1, and the Cast receiver has no changes. A beta of it ran for a day
on one household's server; "What was tested", at the end, says what that showed and what has
not been tried.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 3.5.1 afterwards needs that backup. The
  first start builds new indexes over the history: a few seconds for 2 million plays on an SSD,
  and not timed on a slow disk.
- The server stays at API level 51. What is new is read by the web app alone, so the apps work
  the same with a 3.5.1 and a 3.5.2 server.
- Workers follow their server as before: change the tag to 3.5.2 in a worker's `docker run`,
  Compose or Kubernetes file when you update the server.

**Where addresses are**

- Activity can say roughly where an address away from home is: the town, its region and
  country, and the provider whose network it's on. Only admins see it. It is off until an admin
  turns it on, in Settings › Watch history or from an address's panel in Activity.
- Turning it on has the server fetch two free databases by [DB-IP](https://db-ip.com) from
  `downloads.watchmy.media`, with no account and no key: about 65 MB to download and 135 MB on
  disk, kept outside backups. It asks for newer ones once a day, sending only its version, and
  they change once a month. When a fetch doesn't work it goes on using the ones it has.
  Settings shows the databases' date and size, and why a fetch didn't work, with Fetch again.
  Turning it off deletes them.
- No address leaves the server. It looks each address up in those files, on its own disk, as a
  page is opened, and doesn't keep the place with the history. "Open Leeds in a map", in an
  address's panel, searches OpenStreetMap for the town by its name and gives it no address.
- The place is where the provider registers the address, so whoever used it can be a town or
  more away, and a phone on mobile data further. It is a town, or the part of a large city the
  database names, and nothing finer. Some addresses are in neither database, and the panel says
  so.
- An address at home or on your tailnet isn't looked up, and nor is the server's own.
- With it on, Now playing, History, a viewing, Devices, a device's page and a person's page say
  "Away · near Leeds" where they said only that something was away from home. A page that names
  a town has the credit of the database it's from at its foot.
- **Use MaxMind's database**, under the switch, has the server fetch MaxMind's GeoLite
  databases in place of DB-IP's, with the Account ID and license key of a free MaxMind account.
  They also say how far off the town may be and the time there. The server checks the key with
  MaxMind before it keeps it and never shows it again, deletes a database MaxMind hasn't
  confirmed as its newest for 30 days, as MaxMind's terms ask, and goes back to DB-IP's when
  you choose Remove.
- A server told never to reach the internet (`updates.enabled: false`) can't turn this on.
  `places.url` in the config file (`WATCHMYMEDIA_PLACES_URL`) is the folder DB-IP's databases
  come from, and an empty one turns off this alone.
- **Behind a reverse proxy** the server learns a viewer's address only from the proxy: the
  proxy has to know it, send it in `X-Forwarded-For` and be in the server's trusted proxies.
  What comes through a proxy the server doesn't trust is kept with no address, so there is none
  to open or look up. Settings › Watch history now says when that is happening, names the proxy
  and says what to check before trusting it, and Activity says Not known where an admin would
  read the address. Before, only the server's log said so.
- A proxy that has one address for everyone, as one in Docker Desktop does, or that sends no
  `X-Forwarded-For`, must not be added to the trusted proxies: the server would count everyone
  it forwards as at home. The guide's Remote access page has a new section, Viewers' addresses
  behind a proxy, with what to check and what shows when something is missing.

**Addresses and devices**

- An address is a button for an admin wherever Activity shows one: on a play, a viewing, a
  person and a device. It opens a panel that says whether the address is on your home network,
  over your tailnet or away from home, when it was first and last seen, and each person and
  device that connected from it, with a way to those viewings in History. A viewing counts at
  every address a sitting of it came from, so one begun away and finished at home is at both.
- **Devices** is a new tab for admins: every device that played something History kept, whose
  it is, when and where it was used last, and how its last 30 days went: how much was watched,
  the share played as the file is, how soon a play starts and how many viewings had trouble. A
  person's browsers of one kind share a line that opens to each of them, and devices not used
  in the last 30 days fold into a line under the table.
- A device has a page, opened from its name anywhere in Activity: its figures, why it converts,
  with a way to those viewings, what it played lately and the addresses it played from. A
  device no play points at, not seen for 90 days, is removed from the list.

**Stats**

- Stats is seen two ways by everyone, Watching and Playback, and two more by admins: Library
  and, on a server with Live TV, Live TV. The period, the person and the library carry from one
  view to the next, and admins can keep Stats to one library.
- **Playback** has how soon plays started, how many viewings had trouble and how long they
  waited, beside the period before; the trouble each day, on which devices, from where and by
  how the play was sent; and how long plays take to start on each device. Admins also get the
  most streams at once each day, what the server sent, how much of it away from home, and which
  machines converted. A day's trouble or a line of where it was opens those viewings in
  History. Someone who isn't an admin has their own plays, without the server's part.
- **Watching**, the page as it was, says under each reason plays were converted what it mostly
  comes from, a device or a person's setting, which opens that device or person. Most watched
  goes by time or by how many people watched. Where history is kept for less long than the
  period, a line says from which day the lists are.
- **Library**, for admins, counts the titles watched in the period, those nobody has ever
  watched and those nobody has watched in a year, with the space their files take, and those
  converted every time of three viewings or more. Under that is a list of every title: its
  viewings, people, time watched, when it was watched last, how many viewings were finished,
  how it played and its size. The list can be searched, kept to movies or shows, to one library
  or to one of those counts, sorted by any column and exported as CSV.
- Never watched means that nobody has played any of it, here or in Plex, or marked it as
  watched. The list is there to help decide what to clear out, so it errs toward saying
  watched, and a line under it says from which day the server knows of every viewing. The page
  changes and deletes nothing.
- **A title** has a page for admins, opened from that list: everyone who has watched it and how
  far each got, for a show each episode with how many people watched it and which had trouble,
  how it played, why it was converted and on which devices, and its files with their formats.
- **Live TV**, for admins, has totals for each channel and day: how many times it was watched,
  for how long, how often every tuner was in use when someone chose a channel, and how the
  recordings came out. The server keeps no names and no programs with them, counts nothing for
  people whose history isn't recorded, and still lists nothing watched live in History. A
  viewing counts once it has lasted as long as a play must to be kept in History, so flipping
  past a channel leaves nothing. The totals start with this release.

**What counts as trouble**

- A stutter in the first ten seconds after the picture came is part of the start, while such
  stutters come to under five seconds: it adds to how long the play took to start, and no
  longer marks the viewing as having had trouble. A longer stall there is still a wait. This
  holds from this release on, and changes no viewing already kept.
- A play's log has a line for the first picture, "first picture after 1.8 s, at 0:00", which is
  no longer a warning.
- With each wait the server keeps what it could tell of the cause: this server, when it was
  still making the stream and the player had caught up with it; the connection, when the player
  had just measured its link as slower than the stream needs; or not known. No page says the
  cause yet: it is to be compared with real plays first.
- The machine that converted a play, the server or one of its workers, is kept with the play
  for admins.

**Fixes**

- **A deleted title's viewings showing under another title.** A new movie, show or episode
  could take the number of one deleted before it, as after the newest title was deleted or a
  library removed and added again, and history went on naming that number: the new title then
  showed the old one's viewings and named its watchers. Now, when a number is taken again, the
  old viewings stay in History by name and count for no title. Viewings that had passed to
  another title before this release stay as they are: nothing says whose they were.
- **The heatmap by time watched** counts time in the hours it was watched in. It put a whole
  sitting on the hour it began.
- **Live TV with shared sources** (`live_tv.share_sources`, off unless you turned it on):
  someone who chose a channel while every tuner was in use waited 20 seconds and was told the
  picture stalled. They are now told at once that every tuner is in use, and choosing a channel
  asks the tuner again, so one freed since is used.
- A search that is a number, such as 1917, is no longer dropped from a link to History or to
  the Plex history.
- **SWAG in Docker Desktop: check the address it shows.** The guide said Docker Desktop shows
  every client of a proxy as `192.168.65.1`, the address the SWAG compose file keeps out of the
  admin networks. On some machines it is another one, such as the gateway of SWAG's Docker
  network (`172.19.0.1`), and then everyone who comes through SWAG counts as on your home
  network, with first-run setup and admin as open as they are at home. The guide now says how
  to read the address in SWAG's log and how to exclude it. The compose file's own setting is
  as it was, so a server set up that way needs the check.
- A download fetched through a proxy the server doesn't trust was listed in Activity ›
  Downloads with the proxy's own address, as at home. It is now listed as away, with no
  address.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.5.2. Earlier Mac and Windows apps offer the update under Check for updates.
- The Android app (phone, tablet, Android TV and Fire TV on Fire OS), the iPhone and iPad app,
  the Apple TV app, the Samsung and LG TV app and the Fire TV app for Vega OS stay at 3.5.1.
  The Cast receiver has no changes.
- What was tested. A beta of this release ran for a day on one household's server, a Mac with
  a reverse proxy in front. The update's database changes were applied to its history; DB-IP's
  databases and then MaxMind's were fetched, MaxMind's with a real account; an address away
  from home was opened and looked up; History, Devices, a device's and a person's page and
  Stats' Watching were opened; and the server's log has no error from that day. That server's
  proxy ran in Docker Desktop and left it with no addresses at all, which is where the notice
  in Settings and the guide's correction come from. The proxy now runs on the Mac itself, and
  addresses arrive. Every figure was read against made-up plays: the server's tests count them
  by hand, and the pages were looked at in a browser, at a desktop's and a phone's width, as an
  admin and as a member, against throwaway servers with a made-up household's history. The
  server's reader of the address databases agrees with MaxMind's own reader on a month's real
  DB-IP files for 47,599 addresses, and the lookup was turned on, used, turned off and
  restarted on a throwaway server, with the files served from a local folder and then from
  `downloads.watchmy.media`. Fetching was tried against stand-ins for both sources: a wrong
  checksum, downloads cut short or too large, low disk space, a refused sign-in and a redirect
  to another host. The notice about a proxy was looked at in a browser against a throwaway
  server with a small proxy in front, and the address Docker Desktop shows was read on two
  Macs, which differ. Live TV's totals were counted from real sessions on a stand-in tuner.
  Each new query is inside its time at 250,000 plays on a Mac, and the server's and the web
  app's test suites passed. Not tried yet: whether the trouble figures read true, and how often
  a wait's cause is known, which nobody has compared with a household's plays; Stats' Playback,
  Library and Live TV on a real server; a real library with years of history; MaxMind's answer
  to a bad key, which was a stand-in; the notice on a real server, and Caddy, SWAG, nginx and
  Tailscale Serve in front of one beyond that Mac; a real tuner; a play converted by a real
  worker; the update's new indexes on a small NAS or a slow disk; a tablet's width, Safari,
  Firefox and a screen reader; and Windows and Linux beyond their tests.

## 3.5.1

WatchMyMedia now has apps for Amazon's Fire TVs, and every app's words are in US English. A Fire
TV on Fire OS runs the Android app, which now knows one: it goes by the TV's name, finds servers
on Fire OS 16, and names the remote's Menu key in its hints. Amazon's newer sticks on Vega OS,
which run no Android apps, have an app of their own, made from the Samsung and LG TV app.
Neither is in Amazon's Appstore yet; this release is what goes to Amazon. The words people read
and hear now say program, favorite, canceled, license and color: on every app, in the messages
the server sends and in the docs. This release changes the server, with the web app it serves,
the Mac and Windows apps, and the Android, iPhone and iPad, Apple TV and Samsung and LG apps;
the Cast receiver has no changes. Nothing in it has run on a real Fire TV, and the Fire TV app
for Vega OS has not played ordinary video yet; "What was tested", at the end, says what has run
where.

- This release doesn't change the server's database, so going back to 3.5.0 needs no backup.
- The server stays at API level 51, and the names the apps and the server exchange are as they
  were, so 3.5.0 apps work with a 3.5.1 server and 3.5.1 apps with a 3.5.0 one.
- The Fire TV app for Vega OS needs a server at 3.5.0 or newer.
- Workers follow their server as before: change the tag to 3.5.1 in a worker's `docker run`,
  Compose or Kubernetes file when you update the server.

**Fire TV**

Amazon's Fire TVs run one of two systems, and each has its own WatchMyMedia app.

- **Fire OS** is Android underneath, so it runs the Android app: the same file every Android
  TV runs, `WatchMyMedia-3.5.1.apk` on this release. `docs/apps.md` says how to install it
  yourself.
- **Vega OS**, on Amazon's newer sticks such as the Fire TV Stick 4K Select, runs no Android
  apps. Its app is new in this release. A stick gets its apps from Amazon's Appstore alone, so
  there is no file of it here.
- Neither is in Amazon's Appstore yet. Both go to Amazon from this release, as one listing.

**Fire TV on Fire OS**

- The TV goes by the name its settings give it, or by "Fire TV", where it would have shown a
  model's code such as AFTKRT. A name you set in the app still wins. It signs in as WatchMyMedia
  for Fire TV.
- Fire OS 16 asks before an app may find devices on your network. The app asks only when you
  choose Look on this network, after a line that says the Fire TV is about to ask, and uses the
  answer only to look for your server. An address you type is tried either way.
- Its hints draw the remote's Menu key where that key does what holding OK does.
- Search and the player have no microphone key on a Fire TV, and the app doesn't ask to use the
  microphone there. Every other TV keeps voice search.
- Nothing is put on the Fire TV's home screen, which shows no rows from apps.
- Its words name the Fire TV, and the Fire TV app on a phone, where other TVs name Android and
  the Google TV app.

**Every Android TV**

- The remote's Menu key (☰), where a remote has one, does at once what holding OK does: it
  opens a card's menu, or the title's page where an older server gives the card no menu. It does
  nothing where holding OK plays or changes something.
- Told no to the system's question about your network, which Android 17 asks as Fire OS 16
  does, Look on this network came back with no word about it. It now says WatchMyMedia can't
  look on your Wi-Fi and what is left: enter the address, which takes the focus, or choose
  Continue to be asked again.
- Use the TV's keyboard hands a field to the TV's own keyboard. The key that finishes there
  closed it and did nothing more. It now does what the last key of the app's keyboard does: it
  connects, signs in, saves a name or asks, and in Search it goes to the results. Opening that
  keyboard takes one press of OK, where it could take two.
- Open in YouTube, offered when YouTube won't play a trailer inside the app, shows only where
  the TV has a YouTube app, and opens it directly. It showed wherever anything took a YouTube
  link, as a browser does, and then listed those apps to choose from.

**Android phones and tablets**

- Told no to Android 17's question about your network, the Look on this network sheet came
  back with the words it had before, as if nothing had been answered. It now says WatchMyMedia
  can't look on your Wi-Fi, with Continue, which asks again, and Enter an address both still
  there.
- While a play is cast to a TV, Skip Intro covered the end of the seek bar and the time left
  on a tablet. Skip Intro, Skip Recap and Skip Credits, the next-episode card and the notes
  under the top bar now keep clear of the system's bars there, as the player's controls do. A
  play on the phone or tablet itself looks as it did.

**Fire TV on Vega OS**

- The app is the Samsung and LG TV app in Amazon's shell, with the same screens: Home, Movies,
  TV, Live TV with the guide and recordings, Search, requests, watchlists, the player and
  Settings.
- Signing in is by code only: approve the code the TV shows on a phone or a computer. It has no
  password form.
- It needs a server at 3.5.0 or newer. At an older one it says "This app needs WatchMyMedia
  3.5.0 or newer" and doesn't treat the address as wrong.
- It plays H.264 itself, and HEVC, 4K and HDR where the stick says it decodes them. What it
  can't play the server converts, as for every app.
- It writes a sign-in to the stick's storage at once, since a stick loses power when its TV
  does.
- It has no voice search of its own.

**US English**

- The words are spelled the US way wherever a person reads or hears them: on every app's
  screens and in what screen readers say, in the messages the server sends to be shown, in the
  API's descriptions, and in the README and `docs/`. Program, favorite, canceled, license,
  color, center, gray and organization are the common ones, and a box is checked where it was
  ticked.
- Names didn't change: routes, events, fields and values such as `/favourite` and `programmes`
  are as they were, so released apps and scripts read what they did.
- Settings search on Android still finds Open-source licenses by "licences".
- The apps' store listings and their screenshots still spell the old way until they are redone.

**Samsung and LG**

- LG: the app declares the access groups for the TV services it calls, which LG's store asks
  of every app from webOS 27. Earlier webOS doesn't check them. From webOS 26 the TV holds the
  app to the list: reading the model, the captions setting and whether the TV shows HDR10 are
  covered. LG documents no group for keeping the screensaver away while a play is
  paused, so such a TV may refuse that, and a paused play then gets the screensaver.
- A held Play/Pause is one press, not a run of plays and pauses.
- Big titles no longer lose the bottom of letters such as g and y.

**Fixes**

- A Mac worker could go on running from an update that had failed its check and been taken
  back out. A second copy of the worker started while the first was putting the old app back,
  as the app's worker and the service's can be, ran from files that were gone, beside the
  program put back. It now stops, and the app put back runs alone.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.5.1. Earlier Mac and Windows apps offer the update under Check for updates.
- The Android app (phone, tablet, Android TV and Fire TV on Fire OS), the iPhone and iPad app,
  the Apple TV app and the Samsung and LG TV app are 3.5.1. The Fire TV app for Vega OS is
  3.5.1 too, its first version. The Cast receiver has no changes.
- What was tested. The Android app's Fire TV changes were run on an Android TV emulator set to
  act as a Fire TV, and once on Fire OS, in debug builds, before the changes to the network
  question, the TV's keyboard, the hints and Open in YouTube, which have run on the emulator
  only. The Fire TV app for Vega OS was run on Amazon's Vega Virtual Device against a server on
  a Mac with made-up media: a first start, an address typed on the TV's keyboard, signing in by
  code, Home, a file played as it is, one remuxed and one converted, Play/Pause, Back, and still
  signed in after the app was stopped. That device stops the picture of H.264 video with
  B-frames, which most files have, so every play there used video without them. The phone's
  sheet after a refusal was run on a phone emulator with Android 17, at a phone's and a tablet's
  size. Skip Intro while casting was run on a tablet and a phone emulator, with a made-up TV to
  cast to; the next-episode card and the notes were not brought on screen there. The US English
  words were held by each app's tests and not read on a screen. The LG
  app's package was built and checked with LG's tools. Each app's test suite and the server's
  passed. Not tried yet: a real Fire TV on either system; a server found by looking on a Fire
  TV's network; ordinary video, HEVC, HDR, Dolby and 5.1 sound, Live TV and YouTube trailers in
  the Fire TV app for Vega OS; a trailer opened in a Fire TV's YouTube app; a play cast to a
  real TV; Amazon's review of
  either app; the LG app on a webOS 26 TV; a real phone, tablet, TV or Apple TV; the Windows app
  on Windows; and a screen reader.

## 3.5.0

Activity now says who watched what and how it went, and the server keeps a log an admin can read
in the web app. Each viewing says whether it kept its viewer waiting, and has a page with its
jumps, waits and changes. Activity's new Log tab shows a cleaned copy of the server's log, with
detailed logging for an hour at a time, what the server found going wrong, and a key that lets
an assistant or a script follow the log while you use the apps. While detailed logging is on,
every app tells the log what its player saw. A play whose sound is converted no longer locks up,
seek thumbnails a busy machine gave up on are tried again, and the Samsung and LG apps take a
password at an https address. This release changes the server, with the web app it serves, the
Mac and Windows apps, and the Android, iPhone and iPad, Apple TV and Samsung and LG apps; the
Cast receiver has no changes. Nothing in it has run on a real server, phone, tablet or TV yet;
"What was tested", at the end, says what has run where.

- This release changes the server's database. Back up before updating: Settings › Backups › Back
  up now, or `watchmymedia backup`. Going back to 3.4.0 afterwards needs that backup.
- The server is at API level 51. Level 50 answers the TV app in a web view that names no origin,
  and level 51 asks apps for what their player saw. An app sends that only when the server asks,
  so 3.5.0 apps work with older servers and older apps with a 3.5.0 server.
- Workers follow their server as before: change the tag to 3.5.0 in a worker's `docker run`,
  Compose or Kubernetes file when you update the server.

**Activity**

- Now playing starts with a sentence: how many are watching and whether the server keeps up.
  Each play and channel is a row in plain words, with Stream details closed until asked for.
  Under them are recordings, what was watched earlier today, and what records next. Admins see
  what the server has in use beside them, the Live TV tuners among it.
- History goes by day, newest first, with each day's total. A viewing says whether it was
  finished or where it stopped, and whether it kept its viewer waiting; the Had trouble filter
  lists those alone. Episodes of a show watched one after another fold into a line. What was
  brought from Plex is History's second source, with search and dates of its own.
- Trouble is five seconds of waiting in all, or three waits. The start, a wait for sound,
  subtitles or a quality the viewer picked, and a short wait straight after a jump don't count.
  Plays from before 3.5.0 have no such figures and are never marked.
- Every viewing has a page: the parts of the title that were watched with its jumps, waits and
  changes, each sitting, the stream's details, and, for admins, the server's lines and Ask where
  AI allows it. A play's old log address opens its viewing.
- Stats shows its figures beside the period before, and a reason opens the viewings it counts. A
  number of days is whole days in the server's time zone everywhere, so a period's total is the
  sum of its bars, and the hours people watch count each viewing once. Plays converted only for
  Boost dialogue or Reduce loud sounds have a reason of their own.
- People is a table from one request, where it asked once a person. A person's page has what
  they watched lately and most, their devices and what those hold.
- Downloads goes by device, with what is still waiting apart from what is there, and no longer
  scrolls sideways on a narrow screen.
- Days are the server's: a browser in another time zone lists the same days.
- Who may see and do what hasn't changed.

**The server's log**

- Activity has a Log tab, for admins where server settings open. It shows the log as it comes,
  for everything or one part of the server, with Pause and older lines a page at a time.
- What it shows is a cleaned copy the server keeps in its database: addresses and computers'
  names become at home or away, folders are cut, and secrets, e-mail addresses and people's
  names are left out. What somebody who hasn't signed in sent is kept as what kind of thing it
  was and never in their words. Lines stay 14 days, 20,000 at most. The log the server writes
  to its output or its file is unchanged, and the kept copy is left out of backups.
- Detailed logging is turned on for an hour at a time, for the parts of the server you choose,
  with Add an hour and Turn off. It also keeps Debug lines and a line for every request, for 7
  days and 100,000 lines at most, ends by itself and carries on after a restart inside the hour.
- While it is on, the server lists what it found going wrong, each in a plain sentence with who
  was watching what, when and how often, its own lines and a way to its viewing. Mark this
  moment puts a note among the lines, and one button copies what was found with its lines, to
  give to an assistant.
- Let an assistant follow it makes a key that reads the log and nothing else, shown once, with a
  command and a prompt to copy. There is one key at a time and it is good only while detailed
  logging is on. What it reads names nobody. Away from home it works over HTTPS alone, and
  making one asks for the password again.
- The log gains lines that were missing or named no play: a conversion that failed, a Live TV
  session that ended with an error, a channel or recording refused because every tuner was in
  use, a change of quality by Automatic, a hardware conversion going on in software, and a
  stalled connection that was reset. A request whose client left before its answer is logged as
  499 on every route.
- An idle server's disk can still sleep: nothing is read or written for the log while nothing is
  logged.
- The guides have a page on the server's log, which also has `log.level` and `log.format`.

**What the apps' players saw**

- While detailed logging covers playback or Live TV, the server asks apps that are playing for
  six things: the first picture and how long it took, a wait, a jump, an error and whether
  playback got past it, a change of quality, and a change of sound or subtitles. The web app,
  the Samsung and LG app, the Android app on phones, tablets and Android TV, and the iPhone,
  iPad and Apple TV apps answer, for films, episodes, recordings and Live TV.
- Nothing is built or sent until the server asks, and an older server never asks. A line carries
  no title, track name or media token, and an app's words are cleaned as every line is.
- An error that playback stopped on is listed in what was found. Activity's waits and jumps
  still come from the plays' own reports, so nothing is counted twice.
- On iPhone, iPad and Apple TV a skip made with the buttons of picture in picture's own window
  has no line.

**Fixes**

- A play whose sound is converted, as with Boost dialogue, could lock up: a request that came
  just as one run of sound took over from another failed with the play's lock held, every later
  request of that play waited for good, and its files stayed until the server restarted. It
  happened once in about 400 such moments, and has been there since 3.2.1.
- Seek thumbnails are tried again when the machine was too busy to make them. A sheet that ran
  out of its 30 minutes was recorded as the file's failure for good; now it waits and tries
  again, and gives up only after six times in a row. Files recorded as out of time before are
  tried once more. Settings › Transcoding says Waiting while files are left and no run is going.
- A request that fails inside the server is logged as an error, with which request it was. It
  was a bare stack with no time or level, which a search for errors missed.
- Samsung and LG: Use a password instead was refused whenever the server's address was https,
  as behind a reverse proxy, and the TV said the server wanted a browser check. A 3.5.0 server
  takes the password, and where a server doesn't, the app says to use a code instead.
- A stopping server now waits, twelve seconds at most, for what Activity writes last about the
  plays that were running.
- Workers: Take new plays, turned back on by an admin, could be turned off again by a change the
  worker's machine sent twice. A worker told to leave could go back to saying its server was
  unreachable. The limit on conversions is set before plays waiting for the encoder's detection
  go on.
- A Mac worker's update could fail with its copy good, because macOS would not let go of the
  update's disk image, and leave the image attached. It waits for the disk and tries again, and
  lets go of an image an earlier update left.
- History: a search matching more than 2,000 plays failed when another filter was set too. A
  title, person or device with capitals outside the English alphabet, such as Élite, is found
  however it is typed.
- Web: Copy playback info in the player was missing at a plain http address, and Add a worker
  couldn't copy its command there. Choosing something from a ⋯ menu no longer drops keyboard
  focus to the top of the page.
- iPhone, iPad and Apple TV: after a failure in the middle of a play, the reloaded film, or one
  after Try again, sat paused. It plays on, and the remote's Play button tries again.

**Security and updates**

- Any site open in a browser on the server's own machine could read the menu bar app's status,
  which says who is playing what, while casting was on. It is closed to other sites now, and a
  write from another site to a route that needs no sign-in is refused whatever it carries.
- A request body that named a key twice, or spelled it in another case, could have one value
  checked and the other saved. Such a body is refused now.
- The Mac app's updater moves to Sparkle 2.11.1, which has two security releases since 2.10.0.
- The Android app's libraries are updated, a library the player brings among them for a known
  vulnerability, and its player moves to Media3 1.12.0-rc02. The Apple apps' packages, the
  server's modules and the web app's packages move to their newest releases.
- The Mac and Windows apps and the Linux packages carry jellyfin-ffmpeg 8.1.3-2, as the Docker
  image already did.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.5.0. Earlier Mac and Windows apps offer the update under Check
  for updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app are 3.5.0. The Cast receiver has no changes.
- What was tested. The Activity pages and the Log tab were run in a browser at computer and
  phone width, as an admin and as a member, against servers built from this code with made-up
  people and plays; a `curl` with the key was sent lines as they came, and what it read and what
  was copied named nobody. The web's player was run in Chrome against a throwaway server with
  segments failing for a while and for good. The Android app, shrunk as a release is, played a
  film on a phone emulator, and the log showed its first picture, a jump and the wait after it.
  The iPhone and Apple TV apps were run in simulators with their lines read back from the log.
  The Samsung and LG app's password sign-in was run in LG's webOS Simulator. A server stopped
  during a play kept its jumps, waits and figures. The fault in converted sound was reproduced
  in a test before it was fixed. Each app's test suite and the server's passed. Not tried yet: a
  real server's database, a real phone, tablet, TV or Apple TV, a real tuner, a worker on
  another machine, a small NAS's speed, a full hour of detailed logging on a real server, a
  proxy in front of the server while the log is followed, the Samsung TV at an https address,
  AirPlay, Android TV and Cast with the new events, Safari and Firefox, and a screen reader.

## 3.4.0

Someone you gave an account to can now reach your server without knowing anything about
networks. The Android, iPhone, iPad, Apple TV and Android TV apps open by asking for the server's
address, and look for servers on the local network only when asked: before, they opened on a
search of the network, which finds nothing for someone in another home and, on iPhone, iPad and
Android 17, began with a permission question. And the last step of Add a person now has a message
to send, with a link that opens the app on your server with the person's name filled in. This
release changes the server, with the web app it serves, and the Android, iPhone and iPad, Apple
TV and Samsung and LG apps; the Cast receiver has no changes. Nothing in it has run on a real
phone, tablet or TV yet; "What was tested", at the end, says what has run where.

- This release doesn't change the server's database, so going back to 3.3.0 needs no backup.
- The server is at API level 49, which adds the address for people away from home to the
  settings. The link needs a 3.4.0 server and, to open the app connected, a 3.4.0 app; the apps'
  new first screen works with any server.
- Workers follow their server as before: change the tag to 3.4.0 in a worker's `docker run`,
  Compose or Kubernetes file when you update the server.

**The address first**

- The Android and the iPhone and iPad apps open on Connect to your server: one field for the
  address and Connect. Nothing is looked for and no permission is asked as the app opens. Look on
  this network instead, under Connect, opens a list of the servers found on the Wi-Fi; the
  permission question, where the system has one, comes there, after a line that says why. Finding
  nothing says that this is normal when the server is in someone else's home.
- Apple TV and Android TV open on two rows, Enter its address and Look on this network, so the
  keyboard opens only when asked for. Apple TV no longer turns to "No server found" after ten
  seconds. Android TV's address keyboard has keys for `https://`, `.com`, `.net` and `.local`.
- Where looking needs no permission (Android 16 and older, or once it is allowed), and on an
  iPhone, iPad or Apple TV that has looked before, servers found on the network show under the
  address by themselves, without taking the cursor.
- The field takes what people paste. Spaces around it, a dot at the end and a page's path are
  dropped, so `https://tv.example.net/login` connects. Every app now reads a typed address the
  same way: a name with no `https://` is tried over https only, and a number, a `.local` name or
  a single word at port 27587 over http.
- A failure fits the address. A name that didn't answer says to check the spelling with the
  person who runs the server. An address that only works at the server's home, such as
  `192.168.1.20`, says so, and to ask for the one that works from anywhere. Tailscale's addresses
  are not treated as home-only.
- Sign in names the server ("Sign in to Harbour House") and says to use the username and
  password you were given. The address shows at the foot with Change. Tablets no longer show the
  list of servers beside the sign-in form.
- The Samsung and LG app, whose first screen already asked for an address, reads addresses by the
  same rules and uses the same words when one fails.
- An Android phone or tablet already signed in to a server at a home address is still asked for
  local network access as it opens on Android 17, since nothing would load without it. Casting to
  a TV asks only once the TV has failed to reach the server.
- On iPhone and iPad a remembered server is now forgotten with a long press; it was a swipe.

**A link that shows someone how to sign in**

- Add a person ends on Send … how to sign in: a message ready to paste, Copy message, Copy link
  and a QR code of the link for someone in the room. Share how to sign in, on each person's page
  under Settings › Users, shows the same later. The link carries the server's address and the
  person's name and nothing else: it never signs anyone in, and the password is in neither the
  link nor the message.
- The link opens a page on your server, signed in or not. On a phone or tablet it offers Open in
  WatchMyMedia, the App Store and Google Play, and watching in the browser; on a computer, the
  browser, whose sign-in has the name filled in, and a QR code for a phone. The name is after the
  `#`, which browsers don't send, so it is in no log. It is only ever shown as text, cut to a
  name's length, and the address the page hands the app is always the page's own.
- Settings › General has Address for people away from home: the address that reaches your server
  from anywhere. Every link uses it, also one made at home. With none kept, a link made at a home
  address says it only works on your home Wi-Fi and takes the address there. Away from home,
  changing it asks for your password again. Backups keep it.
- The Android and the iPhone and iPad apps ask before they act on the link: "Connect to
  tv.example.net?" with Connect and Not now, and nothing is sent to the address before Connect.
  Anyone can write such a link, so the question names the address and takes only the address and
  the name from it. Then sign-in opens with the name filled in and the cursor in the password.
- Signed in to another server, the question is "Add tv.example.net?": the app stays signed in
  where it is and adds the server to Servers. A film that is playing goes on behind the question.
  A link to a new server with 12 already kept is refused, with how to make room.
- Android TV and Apple TV ignore the link: a TV signs in with a code, as before. Apps older than
  3.4.0 open without connecting, and the page shows the address to type for that case.

**Fixes**

- Android: with the phone held sideways, the first screen rose twice for the keyboard. A server
  chosen on the first screen could close that screen the next time it opened, so Change on Sign
  in could take two presses.
- iPhone and iPad: the sign-in form was forgotten at every change of server. Add a server
  refuses a thirteenth server itself; before, only its Add buttons did.
- Apple TV: the shadow under a focused row was cast by the row's words as well as the row.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.4.0. Earlier Mac and Windows apps offer the update under Check
  for updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app are 3.4.0. The Cast receiver has no changes.
- What was tested. The address rules run the same table of addresses in each app's unit tests and
  in the server's. The Android app's first screen, the list of found servers, both failures and
  the question a link opens were run on Android 15 and Android 17 emulators against throwaway
  servers, whose logs show no request before Connect; Android TV's rows were run on a phone
  image, not a TV's. The iPhone and iPad apps were run in iPhone, iPad and folding-iPhone
  simulators: no search of the network before Look on this network was pressed, real links with
  the app closed and running, signed out and signed in, the question over the player and over
  another sheet, rotation, resizing and the largest text size. Apple TV's first screen ran in its
  interface tests. The share step, the setting and the link's page were run in a browser at
  computer and phone width, with a name written as markup shown as plain text, and the QR codes
  were read back. The Samsung and LG app ran in a browser. Each app's test suite and the server's
  passed. Not tried yet: a real phone, tablet, TV or Apple TV; the system's own local network
  question on iPhone, iPad and Apple TV, which simulators don't show; opening the link from a
  real message or scanning its QR code with a camera; a cast from Android to a TV that has no
  local network access; a server at a public https address in a browser; Safari and Firefox; and
  VoiceOver and TalkBack. On iPhone, iOS once offered a strong password in place of the keyboard
  after a link, in 22 tries.

## 3.3.0

A Mac, a Windows PC or a Linux machine can now convert plays for your server without running a
server of its own. On a Mac or a PC, the WatchMyMedia app asks on first launch what the computer
is for: choose Help my server convert video. On Debian, Ubuntu or Fedora, one command installs the
new `watchmymedia-worker` package, and the Docker image starts a worker the same way. The worker
finds the server on your network, asks to join and shows a four-character code. An admin types
that code in Settings › Transcoding, once, or signs in from the Mac or PC's own app and approves
it there; no key is copied from one machine to another. From then on a Mac, PC or Linux worker
follows its server's version by itself. This release changes the server, with the web app it
serves, the Mac app, the Windows app and the Linux packages; the phone, tablet and TV apps stay at
3.2.2, and the Cast receiver has no changes. The Mac and Windows apps' workers have not run on a
real Mac or PC outside their tests, and no worker has converted on a GPU yet; "What was tested",
at the end, says what has run where.

- This release changes the server's database. Back up before updating: Settings › Backups › Back
  up now, or `watchmymedia backup`. Going back to 3.2.3 afterwards needs that backup.
- The server is at API level 48, which adds the admin's routes for machines that ask to join,
  and a sign-in made only to approve one. The phone, tablet and TV apps don't use them, so they
  work the same with any 3.2 or 3.3 server.
- **Workers keys made by 3.2.3.** A workers key now stands for a key pair, and the server keeps
  only its public half. A key made in Settings › Transcoding before this release is tied to its
  pair the first time a worker joins with it. A worker of 3.3.0 can do that only in the first 30
  days after the server is updated: after that it is refused a key no worker has used, as if the
  key were revoked, so make a new one. A key set as `WATCHMYMEDIA_WORKERS_KEY` isn't affected.
- As before, a worker takes plays only on its server's exact version: when you update the
  server, change the tag to 3.3.0 in a worker's `docker run`, Compose or Kubernetes file. A
  worker's Plays at once now goes from Automatic to 16, as every app offers it; one set higher
  becomes 16.

**Machines that ask to join**

- A worker started with no key looks for the server on the local network, or uses the one it's
  given, asks to join and shows a four-character code: in the Mac or Windows app, in what the
  Linux command prints, or in `docker logs`. Settings › Transcoding lists the machines asking,
  with each one's name, system and address. Approve… takes the code the machine shows; Turn away
  keeps it and its address from asking again for a day, which Undo or Let it ask again takes
  back. A request waits ten minutes and five can wait at once, and only machines on the local
  network can ask. Machines asking from one address never take each other's places, and one
  address can't keep a machine from elsewhere out.
- Each machine makes a key pair of its own and keeps the private half: approving records the
  public half, so no secret crosses the network. The server signs what it tells a worker with a
  key pair of its own, which the worker learns from the command Add a worker gives or when it
  first joins, so another machine answering at the server's address can't make it forget its
  approval, ask again or change version.
- **Approving on the machine itself.** In the Mac or Windows app, Sign In and Approve… (Sign in
  and approve on Windows) opens the server's approval page in the browser. The page names the
  machine, and no link or page carries its code. An admin who isn't signed in there signs in for
  that approval alone: the sign-in ends when the request does, ten minutes at most, and
  restarting the server ends it too. Approve hands the app a one-time approval, which only the
  machine that asked can use. On any other device, type the code on Transcoding.
- Every page's content security policy now lets it open the Mac and Windows apps'
  `watchmymedia-worker:` links in a frame, which the approval page hands the app its approval
  through. A proxy in front of the server that sets a policy of its own needs to allow it too.
- **Add a worker** starts with where it runs: A Mac, A Windows PC, Linux, Docker, Docker Compose
  or Kubernetes. A Mac or a PC gets the app's download for this server's version, and Linux and
  Docker one command that names this server; Compose and Kubernetes still get a file with a
  workers key, as in 3.2.3. The flow moves on by itself as the machine asks and joins.
- **A worker's page** says how it was installed, what machine and GPU it runs on, and who
  approved it and when, and can rename it. Removing a worker revokes its machine's own key, and
  asks for the password away from home, as revoking a key does. Each worker's row on Transcoding
  names its GPU.
- **Following the server's version.** A Mac, Windows or Linux-package worker installs its
  server's exact version by itself, newer or older, unless its automatic updates are off; a
  Windows worker run while someone is signed in moves only up by itself. None goes to a version
  before 3.3.0, the first whose workers join this way: with an older server a worker says the
  server needs updating first. Workers started with Docker, Compose or Kubernetes still follow
  their image's tag.
- The server's announcement on the network now says what machine it is ("Mac Studio"), which the
  Mac and Windows apps show beside each server's address.

**The Mac app**

- On first launch it asks what this Mac does: Be my media server, or Help my server convert
  video. A Mac that already runs a server stays one. As a worker it lists the servers it finds,
  or takes an address, then waits for an admin to approve it.
- Settings (⌘,) has Take new plays, its name, Plays at once, Keep awake and Update
  automatically. Starts says when it converts: when WatchMyMedia opens, when you log in (the
  default), or Before anyone logs in, which runs it as a system service once an administrator
  allows it in System Settings › General › Login Items & Extensions. That service converts after
  a restart with nobody logged in and after the app quits, and macOS runs it only as
  WatchMyMedia's own signed helper.
- It keeps the Mac awake while it's plugged in, and while it converts on battery; the display
  still sleeps. Make This Mac a Worker… and Use as a Server… switch between the two, keeping the
  library.
- It moves to its server's version with an installer of its own: it downloads that release from
  downloads.watchmy.media, checks the download's signature and the app's, waits up to half an
  hour for its plays to finish or move to another machine, replaces the app and opens it again,
  and puts the old app back if the new one fails its checks. A version that fails is tried again
  an hour later, then less often, down to once a day, and it installs at most three times an
  hour and six times a day. The app must be one the account can replace. Sparkle updates the app
  only while it's a server.

**The Windows app**

- On first launch it asks what the PC does: run a media server, or help a server convert video.
  A PC that already has a server stays one. The installer no longer asks how WatchMyMedia
  starts: a new install starts at sign-in, an update keeps what Settings says, and `/SERVICE`
  still installs the server's service for an unattended install.
- Setup takes three steps: which server (found on the network, or typed in), the code, with Sign
  in and approve, then Ready, which names the graphics card the PC converts with or says it
  converts on its processor. When nothing answers on a network Windows treats as public, setup
  says so and offers Open network settings.
- Settings (a left click on the icon) has Take new plays, Plays at once, the server, the name,
  when it starts, Keep awake on mains power, Update automatically, Show logs, Use as a server…
  and Leave. Before anyone signs in runs the worker as the `WatchMyMediaWorker` service;
  otherwise it runs while you're signed in, with the PC's key in Windows' Credential Manager. A
  server's menu has Make this PC a worker….
- A scheduled task installs the server's version as SYSTEM, whether or not anyone is signed in.
  For a worker run as the service it installs exactly that version, older or a beta too. For a
  worker run while someone is signed in, whose request any program of theirs could write, it
  installs only a newer release of the kind installed (a beta only over a beta), and anything
  else waits for an administrator to install it from the menu. It never installs a version
  before 3.3.0 or one that was withdrawn, and takes only an installer whose size, checksum and
  signature match the release list and that is signed as WatchMyMedia's installers are. A failed
  install puts every file back and starts the services again. With Update automatically off, or
  after a failure, the menu offers to install the server's version, asking for an administrator
  then.
- **Installs outside Program Files.** An install in a folder the PC's users could change, such
  as `C:\WatchMyMedia` (earlier installers left a folder's permissions as they found them), is
  moved aside once, as `C:\WatchMyMedia (old)`, the first time you run this release's installer.
  It writes every file new in a folder only administrators may change, then removes the old
  one, naming anything left in it that isn't WatchMyMedia's or is still in use. If something in
  the folder is in use when it would move, the installer stops and says to restart the PC and
  run it again; until then the server and worker services and WatchMyMedia's start at sign-in
  stay off, so nothing in the old folder runs. An install inside a folder the PC's users could
  rename, such as `C:\Tools\WatchMyMedia` or `D:\Apps\WatchMyMedia`, isn't updated there: the
  installer offers Program Files instead and moves WatchMyMedia there, with its services, update
  task, firewall rule and everyone's start at sign-in, and says to delete the old folder. The
  installer now takes only a folder of its own: it refuses a whole drive, Windows' own folders,
  a folder with anything else in it and one inside a folder the PC's users could rename, and
  says to use Program Files or a new folder at the top of a drive, then to delete the old
  folder. Installs in Program Files see nothing new.
- Uninstalling has the server forget the PC. On a PC that never ran a server, it says nothing of
  a library.

**Linux**

- The new `watchmymedia-worker` package, a `.deb` and an `.rpm` for amd64 and arm64, is a worker
  with no server. Add a worker gives the command that installs it on Debian 12 and 13, Ubuntu
  24.04 and 26.04, and Fedora 44 and 45, from `https://downloads.watchmy.media/worker`. It adds
  WatchMyMedia's apt or dnf repository after checking its key, installs the package, starts the
  worker and shows the code. Run again, it shows the code again, or that the worker has joined;
  with another server, the worker first leaves the one it joined.
- It runs as its own `watchmymedia-worker` user in the `render` group, in a sandbox: it writes
  only its own folder, holds no privileges and opens no device but the GPU's. `/home` is hidden
  from it, so a library there is sent by the server. The
  [workers guide](https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/workers.md#the-linux-packages-sandbox)
  says how to check the sandbox on a machine with a GPU, and how to loosen it.
- It installs its server's version with apt or dnf, older or newer, no more than once in 15
  minutes, and `apt upgrade` and `dnf upgrade` leave it alone. WatchMyMedia's repositories keep
  the last ten releases and no pre-releases, so it can't follow a server on a beta. An empty
  `no-auto-update` file in `/var/lib/watchmymedia-worker`, and a restart, turn that off.
- Removing it has the worker leave its server and takes its folder, on Debian, Ubuntu and Fedora
  alike. It can't be installed beside the server's package.
- The server's package keeps its own worker service, off until you turn it on, now in the same
  sandbox and on the worker's own `watchmymedia-worker` account rather than the server's. It
  can't see the server's folders or `/home`, it is no longer in the `video` group, and its
  folder is `/var/lib/watchmymedia-worker`.

**Fixes**

- **Live changes after signing in again.** After signing out and back in on the same page, the
  web app heard none of the server's changes until the page was reloaded: its stream of events,
  refused once the first sign-in ended, never tried again. Each sign-in now opens its own.
- **A time a moment ahead** of the browser's clock read "tomorrow" in the web app. It reads
  "just now".
- **Ending a play** waited for the conversion it was running but not for those it had already
  replaced before removing its folder, so on Windows the folder could be left behind. It now
  waits for each of them, and stopping the server waits for every play's folder to go.
- **A second conversion for a play's sound.** In a play sent as it is with only its sound
  converted, a request that came just as the sound's conversion finished could find neither the
  conversion running nor its last pieces read, and start the sound's conversion again. It now
  reads what the finished conversion made first.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages (`watchmymedia`, and now
  `watchmymedia-worker`), the Mac app and the Windows app are 3.3.0. The Mac and Windows apps of
  3.2.3 offer the update under Check for updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app stay at 3.2.2. The Cast receiver has no changes.
- What was tested. The server's tests ran on a Mac and on GitHub's Linux, macOS and Windows
  machines, among them one over real HTTP in which the worker program asks, is approved, joins
  with its key, changes its settings from both sides, is renamed and leaves. The web's pages ran
  in tests that press their buttons against a stand-in server, and before their last changes in
  a browser, at desktop and phone width, against a throwaway server with real workers asking.
  The Mac app's tests ran on a Mac, and its bundle was built and its signature checked, but the
  built app has never been opened; its installer moved throwaway apps, signed ad hoc, up and
  down a version with macOS's own disk image, copy and signing tools on macOS 27.3. The Windows
  app ran only on GitHub's Windows machines: its installer, its two services, a standard user's
  tray, an install moved aside from a folder the PC's users could change and one moved out from
  under a folder they could rename, and an update from 3.3.0 to 3.3.1 as Windows' task runs it,
  with installers signed by a certificate made for the run and a stand-in for the worker
  program. The Linux packages were installed, run in their sandbox, updated and removed in arm64
  containers of all six releases, with this release's server: the command showed the code the
  worker asked with, a worker given a key joined, the update unit moved it down a version and
  back, and it left its server when removed. amd64 ran only in GitHub's containers. Not tried
  yet: a real Windows PC, a Mac's service registered with launchd, a Developer ID build updating
  over another, the approval page handing back to a real Mac or PC app, finding servers on a
  real network, a GPU on any system, SELinux enforcing, a 3.2.3 worker tying its key to its
  pair, and a screen reader on the new pages and windows; no beta of this release ran.

## 3.2.3

Other machines on your network can now convert plays for the server. A mini PC with Intel
graphics, a box with an NVIDIA card or a Mac runs the same program as `watchmymedia worker`,
joins the server with a key, and converts the video of the library plays the server would
otherwise convert itself. Settings › Transcoding adds workers and looks after them, and Activity
says which machine converts each play. Plex sync no longer skips an item forever once Plex
refreshes its details, background jobs on a busy server no longer record an episode as having no
intro or credits, and backups leave out the intro and credits fingerprint cache that made up most
of their size. This release changes only the server, with the web app it serves, so only the
server was built: the apps stay at 3.2.2, and the Cast receiver has no changes. Nothing in it has
run on a worker's GPU or a Kubernetes cluster yet; "What was tested", at the end, says what has
run where.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 3.2.2 afterwards needs that backup.
- The server is at API level 47, which adds the admin's routes for workers. The apps don't use
  them, so they work the same with any 3.2 server.

**Transcoding workers**

- A worker needs no library, no database and no open port: it connects to the server, and
  nothing connects to it. When it starts it tests what its FFmpeg can convert with and how fast,
  as the server does, and the server sends it plays to convert. It sends each piece back as it
  finishes, and people and apps still connect only to the server.
- **Adding one.** Settings › Transcoding › Add a worker asks how it will be started (Kubernetes
  with the GPU vendor's device plugin, Kubernetes with `/dev/dri`, Docker, Docker Compose or the
  Linux package), its GPU, and the address workers use to reach the server. The server makes a
  key, shows it once, and writes the file or command that starts the worker with the key in it;
  the flow then lists each worker as it joins, with its checks. Making or revoking a key asks for
  the password again away from home. To keep the setup in configuration instead,
  `watchmymedia worker-key` prints a key to give the server as `WATCHMYMEDIA_WORKERS_KEY` and the
  workers as theirs.
- **Which machine takes a play.** Workers first (once a worker is ready), This server first, or
  Workers only, which turns a play away as busy when no worker can take it. Among workers, one
  that can give the device what it asked for comes first. A worker takes plays only while it
  runs the server's exact version, and one with no GPU it can use takes none until you allow it
  to convert on its processor. Workers join from the local network only.
- **Reading the files.** A worker reads each file through the server, with nothing to mount, or
  by itself where it has the same library folders (`WATCHMYMEDIA_WORKER_PATHS` maps folders that
  sit elsewhere). Before reading a folder itself, it proves to the server that its files match.
  Burning in subtitles stored inside a file sends the worker only that subtitle track.
- **Looking after them.** Each worker has a page: what it is converting, Take new plays, how many
  plays it converts at once, how it reads each folder, and Remove for one that has stopped. A
  worker told to stop, or with Take new plays off, finishes what it converts; its page says when
  it is safe to stop. When a worker stops or is lost, each of its plays carries on on another
  machine of the same kind; with none, the play ends and starts again where it was. Revoking a
  key cuts off every worker that joined with it at once.
- **What stays on the server.** Plays sent as they are or repackaged, plays where only the sound
  is converted, Live TV, recordings still being written, downloads, adaptive HLS, seek thumbnails
  and intro and credits detection.
- The Docker image starts a worker when given the command `worker`, and the Debian, Ubuntu and
  Fedora packages include a `watchmymedia-worker` service, off until you turn it on, with its own
  settings in `/etc/watchmymedia/worker.env`. Start-up files for each kind are in the
  repository's `deploy/workers/`, and the
  [workers guide](https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/workers.md) covers
  setup, troubleshooting and every setting.
- A server without a workers key starts nothing for workers and answers none of their requests.

**Fixes**

- **Plex sync skipping items forever.** A scheduled sync compared each watched item with details
  Plex refreshes from time to time: its TMDB, TVDB and IMDb IDs, and how an episode's show is
  numbered. Once Plex refreshed any of them, the item was skipped as "changed in Plex" on every
  run, with a warning each time; on one server the count grew from 52 to 109 in two weeks. The
  server now also records the item's own Plex ID and takes an item whose ID is the same. Items
  recorded before are taken once with their ID now, and the warning comes only when the number of
  skipped items changes.
- **Intros and credits on a busy server.** Where another program converts at normal priority,
  such as Tdarr re-encoding downloads, the background jobs' FFmpeg gets almost no processor time.
  An intro and credits check stopped at its five-minute limit was recorded as finding nothing, so
  the episode kept no markers until its file changed. Now a check that barely ran records nothing
  and tries again 30 minutes later, and a file that can't be opened just then puts its season off
  to a later run.
- **Seek thumbnails for files that moved.** A file deleted or replaced while it waited its turn
  was recorded as failed with a warning. It is now skipped, and the scan that notices the change
  brings it back if it still needs thumbnails.
- **Requests the app cut short** are logged at debug level, not as errors.
- **Backups** leave out the intro and credits fingerprint cache: on one server 2.1 GB of a 2.2 GB
  database, so the seven backups kept took 13 GB. The copy is compacted, and the live database is
  untouched. A restored server keeps every intro and credits found, and makes a season's
  fingerprints again only when it next needs them, as when an episode is added.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.2.3. The Mac and Windows apps of 3.2.2 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app stay at 3.2.2. The Cast receiver has no changes.
- What was tested. Workers ran on this release's tests in the same process as a server, with real
  FFmpeg converting on the processor: plays converted end to end, sought, paused and stopped on
  a worker; a worker killed mid-play with its play carrying on on a second; a play moved to a
  machine of another kind ending cleanly and starting again; revoking a key, stopping, pausing,
  the version and GPU rules, and reading folders directly and falling back. The Docker image ran
  a server and a worker container that joined it, and the Linux packages' worker service was
  installed, turned on, updated and removed on Debian 13 and Fedora 44, with the packages
  installed on Debian 12 and 13, Ubuntu 24.04 and 26.04 and Fedora 44 and 45. The web's pages
  ran in a browser, at desktop and phone width, against a server with real workers on a Mac. A
  server without a workers key was measured to do nothing new: 7 nanoseconds more a request.
  The fixes ran against stand-ins: a fake Plex, an FFmpeg that sleeps in place of a starved one,
  and test databases. Not tried yet: a worker converting on a GPU, a Kubernetes cluster, two
  separate machines on a real network, network mounts, a real Plex server, and a real busy
  server's intro and credits checks; no beta of this release ran.

## 3.2.2

Long text in a panel can now be read to its end in every app. An answer to a question about a
scene, a show's story so far, a file's details or a programme's description that ran longer
than its panel was cut off, and on the TVs nothing could move it. Now a panel's title and
buttons stay where they are, the words between them scroll, and an edge fades while there is
more past it. On a TV, ▲ from the buttons moves into the words, ▲ and ▼ move them, and ▼ at
their end goes back to the button you came from. This release changes the web app the server
serves and the Android, iPhone and iPad, Apple TV and Samsung and LG apps; the Cast receiver has
no changes. Nothing in it has run on a real TV, phone or tablet yet; "What was tested", at the
end, says what has run where.

- This release doesn't change the server's database, so going back to 3.2.1 needs no backup.
- The server stays at API level 46. Every change is in the apps, so they work the same with any
  server.

**Long text in panels**

- In every app, the part of a panel between its title and its buttons now scrolls on its own,
  so a long answer never pushes Resume, Close or Done off the screen. While there is more below
  or above, that edge fades. Text inside these panels is no longer cut after a few lines.
- On the TVs, words that run past their panel become a stop of their own. "▲ Read more" (on
  Apple TV, "Swipe up to read more") shows above the buttons while there is more. ▲ moves into
  the words, drawn as focused; ▲ and ▼ then move them about two thirds of a screen at a time,
  so a few lines stay in sight; ▼ at the end goes back to the button you came from. Words that
  fit take no focus and show no hint.
- The web app: the player's side panel keeps its title at the top and Resume, the other
  questions and the question field at the foot while the answer scrolls; the still from the
  scene at the top of an answer no longer shrinks to make room. At phone width the "Made by AI" line ends the answer
  rather than sitting in the foot, so about six lines of the answer show, not three. A panel
  whose words run past it can be scrolled with the keyboard. The Live TV guide's programme
  panel shows the whole description (it stopped at five lines), and About this programme keeps
  its title while the rest scrolls.
- The Samsung and LG app: every side panel and dialog scrolls this way, among them the answer,
  the story so far (which could not be moved at all), File details (which ran off the screen
  with several versions), Stream details, Settings' information panels, the start screen's
  problem details and Manage servers. The Live TV programme panel shows the whole description
  (it stopped at two lines). On LG, one notch of the Magic Remote's wheel moves the words once;
  in an answer it moved them twice.
- Android TV: ▲ from Resume reached an answer's words only when they ran a little long, and the
  story so far could not be moved at all; both now read to the end. Playback info, File details
  (whose facts after the last version could not be reached), the Live TV programme panel (its
  description stopped at three lines), a recording clash, Diagnostics, Privacy policy, Licences
  and Change password read the same way.
- Android phones and tablets: the answer, and the programme, request, recording, download and
  Diagnostics sheets, fade at an edge with more past it; before, nothing showed there was more.
  The open-source licences now scroll. On a tablet held upright, the answer opens in the room
  under the picture rather than inside the picture's height.
- Apple TV: an answer's words were one focus stop, so the rest of a long one, and how it was
  made, could not be reached; a long story so far ran off the top and bottom of the screen with
  its buttons. Both now read to the end. A typed question sits at the top of the words it
  scrolls with, so a long one is no longer cut. File details shows each value whole and keeps
  Done on the screen, the Live TV programme sheet shows the whole description (it stopped at two
  lines), and a failed play's details scroll.
- iPhone and iPad: the answer and the Live TV programme, reminder, player options and request
  sheets fade at an edge with more past them. The request sheet shows the whole overview (it
  stopped at three lines). A swipe down inside a long answer scrolls it rather than closing it.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.2.2, for the web app they serve. The Mac and Windows apps of 3.2.0 and 3.2.1
  offer the update under Check for updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app are 3.2.2. The Cast receiver has no changes.
- Android TV's bundle for Google Play is numbered above 2.9.1's again: 3.2.2's is 1030200299.
  TVs that installed 2.9.1 (1020900199) never update to a lower number, so 3.2.0's TV bundle,
  numbered 30250099, was refused.
- What was tested. Each app's panels were tested with long stand-in answers and stories: the
  arithmetic shared by each app's panels (when words run past their room, which edges fade,
  where ▲ and ▼ take them, when focus leaves) by unit tests; on the TVs, tests that press ▲ and
  ▼ through a long answer and a long story so far and back to the buttons, and check that words
  that fit take no focus; on a phone and on an upright Android tablet, and on an iPhone, tests
  that swipe to the end of a long answer with Resume still on the screen. A long answer was
  looked at on an Android TV emulator, in the Apple TV and iPhone simulators, in the Samsung
  app in a browser, and in the web app at desktop and phone width, with the Live TV guide
  panel. The web, Samsung and LG and Android test suites passed in full, and the Apple apps'
  unit tests and their AI and related interface tests. Not tried yet: a real TV, Apple TV, phone or tablet;
  swipes on the Siri Remote's touch surface, which the Apple TV tests can't make (they click);
  LG's wheel and pointer outside unit tests; iPad; VoiceOver and TalkBack on the new stops; and
  some panels with long text on a TV (Android TV's programme, Diagnostics, Privacy, Licences and
  Change password; Samsung and LG's Stream details, Settings panels and problem details; Apple
  TV's programme sheet, File details and failed-play details), which were tested short, through
  the same shared piece.

## 3.2.1

Plays whose picture the server sends as it is take far less of its memory: for H.264 and HEVC
in MP4, MOV, M4V and MKV files, the server now reads each segment from the file itself, where
FFmpeg copied the film into pieces on disk that the server then joined in memory. A server with
no hardware encoder now sets how many plays it converts at once from a short test of its
processor, and Rockchip boards such as the RK3588 can convert on their video engine. A film
that stopped part way with "segment could not be made", and could not be started again there,
now plays through, and so does a rarer case of the same error; a sound frame is no longer sent
twice where two conversions meet.
This release changes only the server, with the web app it serves, so only the server was built:
the apps stay at 3.2.0, and the Cast receiver has no changes. A beta ran on a Mac Studio;
"What was tested", at the end, says what has run where.

- This release doesn't change the server's database, so going back to 3.2.0 needs no backup.
- The server stays at API level 46.

**Copied plays from the file**

- When the server sends a file's picture as it is, it used to have FFmpeg copy the film into
  pieces on disk, a minute or so ahead of the player, and join those pieces into each segment
  in its memory. One play of a 68 Mbps 4K film took a server that idles near 200 MB to about
  800 MB. Now, for H.264 and HEVC in MP4, MOV, M4V and MKV files, the server finds each frame
  through the file's own index and sends each segment straight from the file. FFmpeg still
  writes the short header that describes the streams, once, so players get the same streams as
  before, frame for frame.
- With the sound sent as it is too, FFmpeg doesn't run during the play and nothing is written to
  disk. On a test server, a 62 Mbps film took the server to 117 MB at most, where 3.2.0 took it
  to 496 MB.
- With the sound converted, as for DTS on a TV that can't play it or with Boost dialogue on,
  FFmpeg converts only the sound, a little ahead of the player, and the server puts it beside
  the picture from the file: 162 MB at most on the same test, where 3.2.0 took 479 MB. A Cast
  play, whose picture and sound are asked for apart, took 129 MB where it took 472 MB.
- On a Mac Studio running the beta, 19 plays at once, ten of them read from the file and five of
  those the 68 Mbps 4K film, took the server to 158 MB at most. Under 3.2.0, one play of that
  film took it to between 774 and 902 MB.
- Plays FFmpeg still copies or converts send each segment from the files that hold its pieces,
  rather than building it whole in memory first.
- A file the server can't read this way, or one that changes during the play, goes to FFmpeg as
  before, and the server's log says why ("ffmpeg copies the play"). Downloads still go through
  FFmpeg, which runs them below plays.

**Conversions sized to the machine**

- A server with no hardware encoder allowed 8 conversions at once whatever its processor, so a
  small NAS started eight plays that all fell behind. While nothing is playing, the server now
  times its processor converting a second of 1080p, and allows one conversion for each 40
  frames a second it managed, from 1 to 8. A play that starts during the test stops it, and it
  runs again later. The result is kept until FFmpeg, the number of processors or the
  container's CPU limit changes. Copies, plays whose sound alone is converted, and Live TV
  channels sent as they are don't count toward the limit.
- Rockchip boards such as the RK3588 convert on their video engine, with WatchMyMedia's own
  FFmpeg on arm64 Linux. They convert to H.264, because their HEVC encoder has no 10-bit. Automatic
  tries Rockchip last on Linux. Settings › Server › Transcoding › Choose an encoder offers
  **Rockchip** on a Linux arm64 server whose FFmpeg has it, and `transcode.hwaccel: rkmpp` in
  the config file chooses it too. In Docker, pass the server `/dev/mpp_service`, `/dev/rga`,
  `/dev/dma_heap` and `/dev/mali0`. If it can't start, the server falls back to converting on
  the processor, as with every other encoder. No real Rockchip board has run it yet.

**Fixes**

- A film that stopped with "segment could not be made". When the server converts part of a film,
  it starts from a point the picture can start at (a keyframe), and some scene cuts put another
  keyframe one frame before that one. The server took that earlier keyframe for its start,
  filed every piece it made a frame early, and then couldn't find the segment the player asked
  for. Every retry did the same, and so did starting the play again there. A 4K film on a
  Google TV Streamer, its picture sent as it is and its DTS converted, stopped twice in an
  evening this way. The server now takes the keyframe nearest where the conversion started.
  With 3.2.1 that film's picture is read from the file, as above; files FFmpeg still copies,
  such as broadcast recordings, go the old way and get the fix.
- The last segment after going back. With the picture sent as it is, a play started near the
  end of a file and taken back a segment was refused the file's last segment, with "segment
  could not be made". The last segment is now complete once its pieces reach the end of the
  picture, whichever conversion made them.
- A sound frame sent twice. In an MKV file whose AAC sound is sent as it is, where two
  conversions met on a sound frame stored exactly at a keyframe, a player could be sent that
  21 ms of sound twice, or not at all. The server now joins the sound where they meet.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.2.1. The Mac and Windows apps of 3.2.0 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app stay at 3.2.0. The Cast receiver has no changes. All of them get
  these changes from a 3.2.1 server.
- What was tested. Every kind of copied play, 25 of them (MP4, MOV, M4V and MKV; frames stored
  out of order; AAC, Dolby Digital, Dolby Digital Plus and FLAC, sent as they are and
  converted; Cast's separate sound), was played on test servers both from the file and through
  FFmpeg, and every frame's time, length, flags and bytes compared. Converted sound was played
  through pauses, seeks and an idle play waking. The 117, 162 and 129 MB figures come from a
  throwaway server playing a generated film at a TV's pace. The web app in Chrome played and
  sought both kinds. The processor test and Rockchip's choice ran against stand-ins for FFmpeg,
  and the Docker image's device setup in a container with stand-in devices. The stopped film was
  traced in the server's log and keyframe index: a test film with the same keyframes failed the
  same way without the fix and plays through with it, through FFmpeg as well as read from the
  file. The last segment and the sound frame were made to fail every time by tests, and pass
  with their fixes. A beta then ran on the Mac Studio where the film had stopped, which has a
  hardware encoder. A test client on a laptop, asking for segments the way the Android TV,
  Samsung, Apple TV, Cast, web and Android phone apps do and at a player's pace, played 19 files
  at once for ten minutes: ten with their picture read from the file, five of them the 4K film
  with its sound converted, four played as they are, and five converted. None stalled, none of
  the ten fell back to FFmpeg, and the server logged no errors. The 4K film started in 0.9 to
  1.6 seconds. The server's memory peaked at 158 MB while they played and was at 134 MB just
  after they ended. Under 3.2.0, on the same machine, one such play of that film peaked at 774
  to 902 MB, and the server stayed near 550 MB once several plays had run together. Not tried
  yet: a real TV, Apple TV, phone or Cast device playing segments read from the file, the
  stopped film at the places it stopped, a real NAS or Rockchip board, and the processor test on
  a machine without a hardware encoder.

## 3.2.0

The apps use more of what each phone, tablet, TV and browser offers. A file's chapters are
marked on the seek bar in every app, and on a TV a held seek stops at each one. A browser can be
told of a new episode with no WatchMyMedia tab open. Continue watching can be a widget on
Android, iPhone and iPad, and on iPhone and iPad the titles you have seen turn up in the
device's search. Each profile on an Apple TV can use its own account, and a new Android phone
signs back in to your servers without a password. On iOS and tvOS 27 the Apple apps offer
English subtitles written from the speech, and their Live TV players now have subtitles. Samsung
TVs answer Bixby, and Samsung and LG TVs start subtitles when the TV's own captions are on. In
every player the questions about a scene fold away until you want them. On Windows the server
can run as a service, up before anyone signs in. This release changes the server, the web app,
the Cast receiver and every app. Two betas ran on a Mac with a Google TV Streamer and a
Samsung TV and found two problems, both fixed below; the rest was tried on test machines.
"What was tested", at the end, says what has run where.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 3.1.1 afterwards needs that backup.
- The server is at API level 46: 45 adds chapters and new episodes in a browser, 46 signing in
  again on a new Android phone.

**Chapters**

- The server now tells the players where a file's chapters start, and names a chapter where the
  file gives it a real name: "Chapter 3" or a bare time is left unnamed. A file with fewer than
  two chapters has none, nor do Live TV and recordings still being made, nor files the server
  read before it kept chapters, until they are read again.
- The web app draws a dark notch on the seek bar where each chapter after the first starts.
  While the pointer hovers over or drags the bar, the chapter's name sits between the seek
  thumbnail and the time, and a screen reader hears it with the time. Chrome lists the named
  chapters in its own media controls.
- The Samsung and LG TV app marks each chapter's start on the bar, and while seeking names the
  chapter over the seek thumbnail. Holding ◀ or ▶ stops for half a second at each chapter's
  start, with "Chapter start", and letting go there, or OK, plays from it; holding ◀ stops first
  at the start of the chapter playing. A single press still moves 10 seconds. On LG, the Magic
  Remote's pointer over the bar shows the picture, the time and the chapter under it, and a
  click plays from there.
- The Android app shows the same marks on phones, tablets and Android TV, with the chapter's
  name over the seek thumbnail while a finger drags the bar or the remote seeks; TalkBack hears
  it. On Android TV a held ◀ or ▶ stops at each chapter as the Samsung and LG app does. A
  download keeps its chapters, so they show offline too; one made before this release gains them
  when its details are next read.
- The iPhone and iPad app marks them while the seek bar's thumb is dragged, with the chapter's
  name between the seek thumbnail and the time, or over the time for a download, which has no
  thumbnails. VoiceOver hears the name with the time.
- The Apple TV app lists them in a Chapters tab, the first of the player's tabs. A chapter
  without a name is listed by the time it starts, and choosing one goes there. A file without
  chapters has no Chapters tab.

**New episodes in a browser**

- Followed shows' new episodes can now reach a browser with no WatchMyMedia tab open. In the web
  app, Settings › You › Notifications › **Even when WatchMyMedia is closed**, under New
  episodes, turns it on for that browser once you let the browser show notifications. It is off
  until each person turns it on, in each browser, and one person can have it on in up to 10.
  There is no server setting. The same page lists the browsers it is on in, with when each was
  turned on and last sent a notification, and **Remove** turns it off in any of them.
- Your server sends each notification itself, through the push service of the browser's maker:
  Google's for Chrome, Mozilla's for Firefox, Apple's for Safari and Microsoft's for Edge, with
  no service of ours between. The message is encrypted for the browser before it leaves your
  server. The push service sees only its size, when it was sent and your server's internet
  address, and keeps it for up to a day while the browser is offline.
- A notification holds the show's name, the episode (or how many arrived) and the page to open,
  and only for shows the person may see under their limits. Episodes that arrive together come
  as one notification, at most one a minute for each browser.
- Browsers offer it only to a page opened over HTTPS, or on `localhost`. On iPhone and iPad it
  works only in a web app added to the Home Screen, and the page says how to add one.
- Signing out of that browser, or deleting the account, stops them. Backups leave out the
  server's push key and the browsers that have it on, so after a restore people turn it on again
  in each browser.

**Signing in again on a new Android phone**

- When you move to a new Android phone or tablet, the WatchMyMedia app now signs you back in to
  your servers without your password. It uses a restore key: a key Android keeps for the app in
  the phone's backup, which comes back on the new phone when you copy your old phone to it or
  restore it from your Google backup. The new phone signs in as a device of its own, and the old
  one stays signed in.
- The app enrols its key with each server in the background, when you sign in and at its next
  start with a server you were already signed in to. For the new phone to know whom to ask, the
  app's backup keeps the list of servers that hold the key: each one's name and address, your
  user name there and the key's public half, never a password or a sign-in. TVs make no key.
- The server takes the key only from the app it was enrolled from, as an answer to a challenge
  it gave in the last five minutes, which works once. The new phone doesn't ask for your
  fingerprint, face or PIN, because Android doesn't for a restore key: the key is as safe as the
  phone's backup. Turnstile and reCAPTCHA can't be shown there; failed tries count against the
  address and the key, and wait as wrong passwords do.
- A key belongs to every device that held it. Signing any of them out, removing one from your
  list of devices, a password reset that signs everyone out, an unused device's sign-in running
  out after a year, and deleting the account all delete the key.
- It is on by default. An admin turns it off with the `restoreKeys` setting (`PUT /api/settings`
  with `{"restoreKeys": false}`); no page has a switch for it yet. Keys already enrolled stay,
  and work again when it is turned back on. Backups leave restore keys out, as they leave out
  sign-ins, and the server sends nothing anywhere for them.

**The server as a Windows service**

- On Windows the server can now start before anyone signs in. **When the server starts**, in the
  installer and in the tray's menu, offers When I sign in (the default), Only when I open
  WatchMyMedia, and **Before anyone signs in**. The last runs the server as a Windows service
  under an account of its own, `NT SERVICE\WatchMyMedia`, so it is up after a restart or an
  update with nobody signed in. Windows asks for an administrator once. A silent install chooses
  it with `/S /SERVICE`.
- Switching moves the server's data to `%ProgramData%\WatchMyMedia`, and back again if you
  switch back: the same server, with its libraries and accounts. If anything fails on the way,
  everything goes back as it was. It refuses when the service's folder already holds a server,
  so two libraries are never merged.
- A service reads only the folders it is given. Switching gives it your libraries' folders on
  this PC, and for one added later the tray offers **Give access to the … folder…**. A service
  doesn't see drive letters you mapped, so switching turns the ones your libraries use into the
  `\\computer\share` paths they stand for.
- A NAS doesn't know the service's account. Make a user on the NAS that can read the media
  shares (and write to a recordings share), and enter it once when Add a folder says the NAS
  didn't let the server in; it is used for every share on that NAS. It is kept encrypted for the
  service's account, never in the database, a backup, a reply or the log, and listed under
  Settings › Libraries › Network sign-ins.
- With the service in place, the tray shows whether it is running, stopped, failed or waiting
  for its port, and offers Stop server, Start server, and **Use another port** when another app
  holds its port. **Close icon · server keeps running** replaces Quit. Windows restarts the
  service after a crash. Its logs are in `%ProgramData%\WatchMyMedia\Logs`, which Show logs
  opens.
- An update stops the service, replaces it and starts it again on its port. Uninstalling removes
  the service and keeps its data, unless you ask for that to be deleted.
- Hardware encoding from a service depends on the graphics driver. If the encoder used before
  can't be reached, the server converts with the processor and Settings › Transcoding says so;
  choose When I sign in to go back.

**The web app**

- The system's media controls (Now Playing on a Mac, the media overlay on Windows, Chrome's
  media controls, a phone's lock screen) show the title and poster of what plays, or the
  programme and its channel. Media keys and headphone buttons play and pause, and for a movie or
  an episode also seek and go to the previous or next episode, as the player's own buttons do.
  Live TV takes play and pause only. In Chrome, leaving a tab where a video plays can open it in
  picture in picture, where Chrome allows that.
- Settings › Account & devices has **Remove restore key…** beside **Sign out…** on a device that
  holds a restore key, for your own devices and, for admins, under Everyone's. Like Sign out it
  asks first. It deletes the key, so that phone's key no longer signs a new phone in; the device
  stays signed in, and its app sets up a new key the next time it signs in to that server. Older
  servers show no button.

**The Samsung and LG TV app**

- Bixby's commands now reach the app on a Samsung TV, where before Bixby could only press the
  remote's keys. In the player it can play, pause, fast forward, rewind, skip forward or back,
  go to a time, start over, go to the next or previous episode, and turn subtitles on and off.
  On a screen of titles, a title can be chosen by its name or by its place in the row. To
  answer, the TV asks the app which screen it shows and the titles of the cards on screen and
  where they are.
- A play starts with subtitles on when the TV's own captions are on, in its accessibility
  settings, as long as your Start subtitles is the server's default, Forced only, and you
  haven't chosen on this TV. The track is picked as Start subtitles' On picks it. Turning
  subtitles off in the player, or choosing Start subtitles in Settings, is remembered for you
  and that server on this TV, and from then on your own settings decide.
- On LG, the Normal subtitle size follows the TV's caption size, small, standard or large, and
  Settings says "This TV's caption size" beside Normal. Smaller, Larger and Largest go from
  there. Samsung's TVs give only whether captions are on, so the sizes there are as they were.

**The Android app**

- Continue watching can now be a widget on the home screen. At 2 × 2 it shows the first title,
  with how far in you are; from about 4 × 2 the next two sit beside it. A tap plays the title
  from where you stopped. It shows every server you are signed in to, as Home does. Signed out,
  it offers Sign in, and with nothing in progress, Browse. When your server doesn't answer, the
  titles stay, dimmed under "Can't reach" and the server's name. It holds no sign-in and no
  server address, and refreshes every 15 minutes while it is on the home screen and has a
  network, and whenever the app goes to the background.
- On Android 16 and later, a download you have just started, resumed or retried is a Live
  Update: its percentage shows in the status bar, and the notification shows on the lock screen,
  under a notification category of its own, *Download in progress*, which makes no sound or
  vibration. A lock screen that hides sensitive content shows *Downloading* and the percentage
  without the title. Everything else stays under *Downloads*, which doesn't show on the lock
  screen. If you changed the *Downloads* category's settings before, *Download in progress*
  starts with its defaults.
- On phones and tablets, holding the seek bar shows the picture at each point as you drag, for a
  file played as it is and for a download. A play streamed from the server still moves when you
  let go, as before.
- On a foldable stood half open on a table, the player puts the picture on the upper half and
  the controls on the lower, where they stay shown; Live TV puts the channel and On now or the
  guide there. Nothing turns the screen while it is half open, and folding or opening it keeps
  the play going.
- Google TV remotes with a pointer, and a mouse, now work in the TV app. The pointer rings what
  it is over and a click is OK, and the wheel moves Home a row at a time. The next key press
  gives the ring back to the remote's focus.

**The iPhone and iPad app**

- The movies and shows the app has shown you can be found in the device's search: Continue
  watching, Recently added, the pages you opened, your watchlists and downloads, at most 300. A
  result opens the title's page. Only what your account can see is listed, with no server
  address or sign-in, and signing out, signing in as someone else or removing a server takes
  that account's titles out. The app's Search setting, in the device's Settings under Apps,
  turns it off.
- Continue watching is a widget, small or medium with three titles, on the Home Screen, in
  StandBy and on the Lock Screen, and Resume is a control for Control Center, the Lock Screen
  and the Action button. A tap plays the title from where you stopped. They show what the app
  last saw for your account, every server's as on Home. If your server wasn't answering, the
  list stays, dimmed, and anything downloaded still plays. The widgets hold no sign-in and no
  server address, and signing out clears them.
- A recording you set from the iPhone shows on the Lock Screen and in the Dynamic Island, with
  the time left counting down; one set for later appears when it starts, on iOS 26 and later.
  Past the programme's end it says it should have finished, and the next time you open the app
  it says whether it recorded, what is missing if only part of it did, and, if none did, why. A
  tap opens Recordings. Nothing is pushed to the phone: it is all from when you set it.
- The Live TV player has a Subtitles button beside Guide. It offers Off, Captions from the
  broadcast where the server lists the channel's captions, and on iOS 27 English (Generated)
  where the channel speaks English or doesn't say. Subtitles start on when Starting subtitles is
  On or the device's Closed Captions + SDH is, and stay on across changes of channel until you
  leave Live TV: each channel shows the best it has, captions first, and the banner after a
  change says when that is another kind or nothing. They are drawn at your Subtitle size.

**The Apple TV app**

- Each profile on the Apple TV can now use its own account. A profile without one lists the
  accounts signed in on this Apple TV. An account with limits is chosen at once; an admin's, or
  one the app knows of no limit for, is first approved with a code from that person's phone.
  "Watching as …" shows for four seconds when the app opens on another profile, and Settings ›
  Account & devices has Account on this profile. Signing an account out of the Apple TV makes
  every profile that used it choose again.
- Live TV's player has a Subtitles tab, beside Channels and Quality. It offers Off, Captions
  from the broadcast where the server lists the channel's captions, and on tvOS 27 English
  (Generated), with your Subtitle size under them, kept for you as in Settings. It opens on the
  row ticked, or on the one after Off when they are off, so one click turns them on. As on
  iPhone and iPad, they stay on across changes of channel until you leave Live TV, and the
  banner after a change says when they show another kind or nothing.

**English subtitles from the speech, on iOS and tvOS 27**

- The iPhone, iPad and Apple TV apps list English (Generated), "Written from the speech", right
  after Off in the Subtitles list, where the device offers it and the sound is English or
  doesn't say its language. Choosing it asks the server for nothing; the device writes the
  subtitles as it plays. A new play starts with it off.
- With a 3.2.0 server it is offered in more plays, recordings and Live TV among them, because
  the server now gives the Apple apps playlists the device can make it from. Those playlists
  also name the sound's language, so French sound isn't offered an English transcript, and no
  longer make the player list an empty CC track. Every other app gets the playlists it always
  had.

**Questions about a scene, in one icon**

- In the web app the questions fold into a gold sparkle, the first of the round buttons at the
  top right of the player, named "Ask about this moment". Resting the pointer on it, or reaching
  it with Tab, opens them, with a field for a question of your own; Down goes into them and
  Enter asks. Who is in this scene now takes four keys from the keyboard, where it took six. On
  a phone, press the sparkle, slide to a question and let go, or tap it and then the question.
- On iPhone and iPad the sparkle sits under Close, and in the Android app on a phone or tablet
  under Back. The tap that brings up the controls also brings the questions out beside it, so
  one more tap asks, as before. They fold away after three seconds untouched, or at a touch on
  another control. Folded, the sparkle opens the same questions as a menu. On iPad, resting the
  pointer on it brings them out, and with VoiceOver on they stay out. Ask something else…
  replaces Ask… for a question of your own.
- On Android TV, Up from the controls opens them with the first question chosen, and Down or
  Back folds them. On Apple TV, Up opens one row: Who, What just happened, What have I missed,
  and Ask something else…, which opens the keyboard so you can ask your own question there too.
  It opens on the question asked last, or on Who. Down or Menu folds it.
- In the Samsung and LG TV app they fold into one icon under the title. ▲ opens them at the
  question asked last, or the first, so each takes as many presses as before; ◀ and ▶ move along
  them, and ▼ or Return folds them. On LG, resting the pointer on the icon opens them.
- A movie's trailer file, played from the library, no longer offers the questions on Android,
  iPhone and iPad, as on the web. Apple TV still offers them.

**The Cast receiver**

- Google Home, a Nest Hub, Cast's own controls and a voice request can now turn subtitles on and
  off, choose a subtitle or sound language, and skip to the next episode during a cast. Google
  Home's caption switch agrees with the TV. Next goes through the receiver's own next episode,
  so Autoplay next episode and Still watching hold. During Live TV, Cast handles captions as it
  did.

**Fixes**

- A 10-bit H.264 file, as most fansub anime is encoded, was sent as it is to devices that can't
  decode it, among them Cast devices, Apple TVs, iPhones and TVs, and failed to play. The server
  now converts it to 8-bit for every device that doesn't say it plays 10-bit H.264. The web app
  says it does where the browser can, as Chrome can, in software. Playback info and Activity
  call it 10-bit H.264.
- Live TV channels the server converts lost the broadcast's closed captions. The software
  encoder and NVIDIA's now keep them in the picture, and the Apple apps are told the channel's
  captions and the language of its sound, so a Spanish channel's sound isn't transcribed as
  English. Apple's VideoToolbox, on a Mac, and AMD's encoder can't keep them, and a channel they
  convert has none. The web app, the TV apps, the Cast receiver and the Android app show no
  captions from the picture unless asked, and play as before.
- Sending watched marks to Plex paced only the marks and the reads just before them. Signing in
  to plex.tv, listing the server and its people, and reading each linked library again, page by
  page, every hour, went as fast as they could: far more than five requests a second on a large
  library. Every request it sends now waits its turn, five a second at most, counted from when
  the last one went. The import and the send check, which an admin starts, still read at full
  speed.
- On a Windows server, a play could end early, as if the file had finished, when the player
  asked for the playlist just as the server started converting again. A slow start on a busy
  machine was enough.
- A film with lossless 5.1 sound (DTS-HD MA or TrueHD) stopped part way on Android TV and Google
  TV, and on Android phones, with Boost dialogue off. The server sent its sound as FLAC in frames
  of up to 82 KB in loud scenes; Android's FLAC decoder takes 32 KB, and the player gave up
  after skipping them. The server now writes FLAC in frames that fit, converts a FLAC or ALAC
  file of more than two channels the same way instead of copying it, and the Android app asks
  its FLAC decoder for room for the largest frame. Should a sound decoder still fail, the
  Android app asks again without that format, as it did for Dolby.
- With Boost dialogue on, a play on a Samsung TV could take half a minute to start, and
  Automatic then chose 480p for the next plays. The server sent the picture as it is in pieces
  of up to 30 MB, which a Samsung TV's player loads and never starts. Every segment the server
  sends, of a file, a converted play or Live TV, now comes in fragments of at most 4 MB or one
  frame. Automatic no longer counts what was sent before the picture appears, and the Samsung
  and LG app tries a converted stream 4 seconds after the TV's player has loaded without
  starting, not 25.
- The Samsung and LG TV app now tells the server the highest bitrate the TV's maker lists: 80
  Mb/s on Samsung TVs, the least Samsung gives for any of its TVs from 2022 on, and 60 Mb/s on
  LG TVs, so a remux above that is converted rather than sent as it is and stalling. The Cast receiver no longer asks for FLAC,
  which Cast hardware buffers too little of, and gets E-AC-3 or AAC instead.

**Known**

- English (Generated) on a play the server converts: in a test of Apple's player on a Mac, it
  gave one line and no more while the picture went on. The cause isn't known.
- The web app, the Android app and the Samsung and LG TV app don't show Live TV's broadcast
  captions yet.
- On Apple TV, whether Top Shelf keeps each profile's titles apart is still to be seen on a real
  Apple TV. A member whose only limit is ratings is asked for a code, as an admin is.
- The iPhone and iPad seek bar shows no chapters while casting.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.2.0. The Mac and Windows apps of 3.1.1 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app are 3.2.0. The Cast receiver's changes have been live on
  cast.watchmy.media since 15 December, so a Cast device has them at its next cast. Apps at 3.1.1 work with a 3.2.0 server as they did. Chapters need a 3.2.0 server
  and, outside the web app, a 3.2.0 app; signing in again on a new Android phone needs both at
  3.2.0. A 3.2.0 app works with older servers, without those.
- What was tested. Each part's own tests, and each change seen running against test servers with
  made-up titles: the web app in the desktop app's built-in Chromium, at desktop and phone
  width, with stand-ins for the browser's notification permission and push service; the Samsung
  and LG app in a browser, with stand-ins for Samsung's voice and TV settings and LG's settings
  service, and LG's caption calls in the webOS 26 Simulator, which gives no caption size; the
  Android app on emulators of a phone, a tablet, a Pixel 9 Pro Fold, a flip phone and a 1080p TV
  driven with a virtual mouse, with signing in again tried by deleting the app's sign-ins on an
  Android 15 emulator; and the iPhone, iPad and Apple TV apps on iOS and tvOS 27.2 simulators.
  The Windows service was installed, switched to and back, updated, crashed and uninstalled on
  GitHub's hosted Windows machines, with a local folder, a mapped drive and a share only a NAS
  user may read. The server's notifications went to a push service on the test machine, and Live
  TV's kept captions were compared line by line with the source's. The Apple playlists were
  played in Apple's player on a Mac, the only place English (Generated) has shown: no simulator
  offers it. Two betas then ran on a Mac Studio, whose server played to a Google TV Streamer
  and a Samsung QN90D. The first found a Samsung TV taking about half a minute to start with
  Boost dialogue on, and lossless 5.1 stopping part way on the Streamer. With the second, the
  same film started on the Samsung TV in about six seconds, in 4K with Boost dialogue and
  Automatic, and an episode played from its file in about a second. The Streamer's fix hasn't
  been played on it. Not tried: a real phone, tablet or foldable, an Apple TV, a Cast device,
  Google Home or a Nest Hub; on the two TVs, anything new beyond starting plays; a real browser
  push service, or how a browser shows the notification; Bixby on a
  Samsung TV; any LG TV; a pointer remote; a real move to a new Android phone; profiles, which
  simulators don't have; a real tuner's captions, a Spanish channel or NVIDIA's encoder; a real
  Plex server with the new pacing; the Windows service on a real PC, with a real NAS, a graphics
  card's encoder or a restart with nobody signed in, and the tray's menus and Windows' prompts
  as a person sees them; and the Windows play fix on Windows, which was reproduced and fixed on
  a Mac standing in for it. Nor VoiceOver, TalkBack or a screen reader on any of the new
  controls.

## 3.1.1

The AI features are given more to go on, and show that they are working. "Who is in this
scene?" now gets the title's description, its cast and the earlier lines that name a character,
so that small and cheap models can name the people in it too, and its answer says why they are
in the scene before what they look like. Recap, Tonight, Ask the library, Find matches and
Explain this play are each asked in steps written for a small model to follow. A key is offered
every model its provider lists for it, so a new model needs no new server. Every app shows a
model working and waits as long as the server does, where a slow answer used to be cut off. A
key from Google whose plan doesn't include the chosen model now says so, where it said "Google
is busy". Every app changes in this release; the Cast receiver has no changes. None of the
reworked requests has been tried with a real model yet: "What was tested", at the end, says
what was.

- Several features send more than they did in 3.1.0, to the provider whose key is in use. "What
  each feature sends" below lists it, and so does Settings.
- This release doesn't change the server's database, so going back to 3.1.0 needs no backup.

**What each feature sends**

- A question while you watch. A question about a scene now also sends the title's genres,
  tagline and description, its original title where that differs, who directed the film or
  created the show, the collection a film is part of, when an episode first aired, and how far
  through you are. It sends who plays each character, where 3.1.0 sent the characters' names
  alone. And once the server has read the whole subtitle track, which it does in the background
  from a file's first play, it sends the earlier lines that name a character, each with the
  line either side, up to about 3,000 characters. It still sends nothing after the moment you
  are at: no later subtitle, and not this episode's own summary. It still sends nothing about
  you. The line under the feature in Settings › Server › AI and Settings › You › AI says the
  same.
- Recap. A recap is made from the show's own description, who made it and its main cast, what
  the pages of the seasons you finished say, the summaries of the episodes up to your place,
  and the subtitles of the last episode you finished, once the server has read them. 3.1.0 sent
  the episode summaries alone. It still sends nothing of a later episode and nothing about you.
- Tonight. It now also sends how long ago you watched each of the last 30 titles and, for a
  show you are still watching, how many episodes you have left; whether each title you could
  watch is new in the library or on your watchlist, and a show's number of seasons; and which
  of the last picks you didn't start. It still sends about 150 titles you could watch, never
  your name and never the rest of the library.
- Find matches. Each request also carries the other titles TMDB's search found, by name and
  year, and each candidate's country, so a model can ask for one of those when none of the
  candidates sent in full is right.
- Explain this play. It now also sends, for each subtitle track in the file, its format and
  language and whether it is pictures or forced; the video's Dolby Vision profile; the furthest
  point the play reached; and each log line's level. It still sends the play's record, the
  file's format, the kind of device and the play's log lines.
- Ask the library sends what it did: your question, and the server's genres and ratings. It
  never sends your titles or what you watched, and that holds for the new kind of answer below.

**Questions while you watch**

- The story first. Someone who asks who is in a scene can see what the people look like. What
  they have usually lost is the thread. So an answer now opens with where the story has got to,
  then says who each person is to the others and why they are in this scene, and gives what
  picks each one out in the picture, and how it knows, last and smaller.
- Why it named nobody. People are named when they come into a story and seldom after. 27
  minutes into one film, the four minutes of subtitles 3.1.0 sent named nobody, because the
  film names its two leads at 11 minutes. Nothing told the model what the film is about, and
  it was told to name only someone the dialogue named. A small model answered with what two
  people were wearing and that it could not tell which characters they were.
- Instructions a small model can follow. The model is taken through it in order: the picture,
  the lines just before, the earlier lines and the description, the cast and what it knows
  of the title, then the character who fits. Where the story points to one character without
  naming them, it gives that name and says "probably". The form it fills in follows the same
  order, so it has looked before it answers. An answer that only describes people is ruled
  out.
- Faces. 3.1.0 told the model not to go by a face, and threw away an actor's name when a
  model gave one. Both are gone: a model that says who plays someone now gets that actor's
  character from the cast list. Some models won't say who a real person is from a picture,
  whatever they are asked. Those answer from the story and the cast list.

**Recap, Tonight, Ask the library, Find matches and Explain this play**

- Recap can say how the last episode ended. Episode summaries are written to advertise an
  episode, so they seldom say how it ended; the subtitles of the last episode you finished do.
  The model is told that the one mistake that matters is giving away what comes later, and to
  leave out whatever it isn't sure had happened by your place. A file that holds two episodes
  is left out, and so are subtitles that are pictures.
- Tonight has a spread to pick from. Two thirds of the shortlist is what is most like what you
  finished in the last 90 days, and one third is the best of every other kind, your watchlist
  and what is new first. The model is asked for half the row to fit your taste and half to be a
  change, no more than five of one genre, and a reason tied to something particular. At most
  three of the picks you didn't start come back.
- Ask the library answers what a filter can't say. For "something like Arrival", "films about
  chess" or a director's work, the model names up to 25 titles it knows that fit, and the
  server shows the ones your library has, up to ten, held to whatever the question also said
  about length, years or having seen it. The model never learns which of them you have. When
  requests are on, up to four it named that you lack are offered to request.
- Find matches weighs the evidence before it answers. It is taken through it in order: what the
  folder is, which candidate it is and how to test one, and how to place files whose numbers
  come from another database (a title in the name decides, a date rules episodes out, the
  length has to fit, numbers count last). It is told which of the server's suggestions come
  from an admin's earlier choices and which are guesses.
- Explain this play is told how the server plays a file: what each way of serving a play costs,
  how a conversion runs ahead of the player, what a wait is, and what each reason for a change
  of quality points at. It is asked to tell five causes apart (the server converting too
  slowly, the connection, the file or the disk, the device or the app, and nothing wrong), to
  name a setting as its page does, and to say so when the lines don't show a cause.
- Working first, answer last. Every form a model fills in now asks for its working before its
  answer, and reaches Anthropic and OpenAI in the order it was written, where its fields used
  to arrive sorted. A model that doesn't think before it writes has then looked before it
  answers. The server keeps none of the working.

**Keys and models**

- The models offered are the ones the provider lists for the key, asked each time, so a model a
  provider adds is offered the day it is. The server has a name, a note and a price for the
  models it knows and offers those first. One it doesn't know comes after them under the
  provider's own name, marked as newer than the server, with no price shown. From OpenAI's list
  it offers the GPT models from GPT-5 on, and from Google's the Gemini models from Gemini 3 on.
- A key its provider accepted, refused by the server. 3.1.0 offered only models it knew by
  name, so a key whose list held none of them was refused with "it can't use any model this
  server knows". One OpenAI key was. It is now offered what OpenAI lists for it.

**While a model works**

- Every app shows it. Where the answer will be there are lines with a light passing along them,
  and under them what is being read. After eight seconds it adds "Still working. Some models
  take up to a minute." Nothing moves when reduced motion is on. This is the same for a
  question while you watch, Ask the library, a recap being made and, on the web, Explain this
  play.
- Resume stays in reach while you wait. In the player on a TV it keeps focus, and Back, or Menu
  on Apple TV, stops waiting and plays on.
- The apps wait as long as the server. The server gives a model two minutes. The Samsung and LG
  TV app gave up after 20 seconds and the Android and Apple apps after 30, so a slow model's
  answer was thrown away: on one real server two answers ended at 29.6 seconds. Those calls now
  wait 130 seconds.
- The server's log tells the two apart. A call the app stopped waiting for is logged as "the
  app stopped waiting before the answer came", where it read like a provider that never
  answered.

**Fixes**

- A Google key on a plan without the chosen model. On Google's free plan some models have no
  quota at all, among them the one the server suggests, and Google refuses each request with
  a quota error. The server took that for too many requests, tried again and said "Google is
  busy. Try again in a moment.", which waiting never fixed. It now asks once and says that
  Google won't answer with that model on this key's plan, and to choose another model or
  check the plan with Google. Too many requests in a minute still says busy and is tried
  again. The guide lists which models the free plan had when this was written.
- A save that asked for the password and then did nothing. An admin away from home replaced the
  server's key, the password was accepted, and the save was never sent; reloading the page got
  it through. That run could not be made to happen again, so its cause isn't known. Three ways
  the password step could end in silence are closed: the browser closing the dialog while a
  password is being checked left Save at "Saving…" for ever, and a page that signed in again or
  took the dialog down dropped the save as if it had been cancelled. Each now either goes on
  with the save or says that nothing was changed and to try again.
- Search in the Android app said "Reading your words…" while it waited. It says "Reading your
  question…", as the other apps do.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.1.1. The Mac and Windows apps of 3.1.0 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app and
  the Samsung and LG TV app are 3.1.1. The Cast receiver has no changes. An app at 3.1.0 gets a
  3.1.1 server's answers; the waiting state, the answer's new order and the longer wait need
  the app's own 3.1.1.
- What was tested. Against stand-ins for the model, in each part's own tests: what a recap,
  Tonight, Ask the library, Find matches and Explain this play now send and ask for; the three
  providers' model lists; and on the web and in each app the waiting state, the order of an
  answer and the longer wait. Seen running, against stand-in answers held for 12 to 20 seconds:
  the Samsung build in a browser at 1080p; Android TV, a phone and a tablet size on emulators;
  and iPhone, iPad, the iPhone Duo's outer screen and Apple TV on simulators. The web's waiting
  state and answer were seen as a page built from its own stylesheet, not in the running app.
  Not tried: any of the new requests with a real model, so whether a small model answers better
  is not known; two betas were built, and neither one's server was run with a key. Nor a real
  phone, tablet or TV, the LG build in a browser, the Duo's inner screen, reduced motion by eye
  or a screen reader on the wait in any app, or the save that did nothing on the server where
  it happened.

## 3.1.0

WatchMyMedia can ask an AI model for help, on a key you bring. An admin turns it on in
Settings › Server › AI with a key from Anthropic, OpenAI or Google, or the address of a model
you run yourself, and each person can use a key of their own. With it on, the server proposes
matches for the files it couldn't match and explains why a play stalled, search reads a question
in words, a show's page recaps the story up to where you are, Home picks something for tonight,
and the player answers questions about the scene you are watching. All of it is off until an
admin turns it on: with it off, nothing is sent anywhere and every page and app looks as it did.
Once it is on, admins also get three things that ask no model and need no key: a record of
every change to what a file is matched to, with an undo, the server's own check of its matches,
and each play's lines from the log in Activity.
This release changes the server, the web app and every app. The Cast receiver has nothing new.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 3.0.4 afterwards needs that backup.
- The guide is `docs/ai.md`: turning AI on, keys, limits and what each feature sends.

**Turning AI on, and keys**

- An admin turns AI on in **Settings › Server › AI** on the web: a key from Anthropic, OpenAI
  or Google, or the address of a model you run that answers in OpenAI's format, as Ollama,
  LM Studio and vLLM can. **Check key** asks the provider which models the key can use and
  costs nothing. The admin then chooses the features, who may use the server's key, whether
  people may add keys of their own, and a monthly limit.
- A person can add a key of their own: in **Settings › You › AI** on the web and on iPhone and
  iPad, and in Settings › AI in the Android app. A person with a key of their own always uses
  it, and never the server's. No key is typed on a TV: the TV apps show what is on and whose
  key is used, and say where a key is added.
- A key is checked with its provider before it is saved, kept in a file in the data folder
  that only the server's account can read, and never shown again. It isn't in the database,
  the log or any reply, and it isn't in backups: after a restore, add each key again.
- Of a person who uses their own key, an admin sees only that they have one. When an admin
  sets a person's password, or an account is deleted, that person's key is deleted first.
- The monthly limit is on the server's key: to begin with, 5 million tokens a month and a
  fifth of that for each person. Over it, AI on the server's key pauses until the month turns.
  The dollar figures beside the counts are estimates, and the provider's bill is the real one.
- Each feature sends only what it needs, from what the person asking can see, and never a
  title outside their limits. Settings says what each sends beside its switch, and each person
  can turn a feature off for themselves. Away from home, turning AI on and saving or removing
  the server's key ask for the admin's password again.

**Matches, for admins on the web**

- **Find matches**, on a library's Unmatched page, proposes a match for each file the server
  couldn't match, with its reason, a folder's season at a time. Before it starts it says how
  many files it will send and about what that costs. The model chooses only among the
  candidates the server found on TMDB, the server checks each proposal, and nothing in the
  library changes until you apply one, singly or with **Apply ready**.
- **Changes** lists every change to what a file is matched to: when, who or what made it, and
  before and after. One change can be undone, and so can a whole Find matches run. Watched
  marks made from a file follow it to its new episode or movie. It asks no model and needs no
  key, and shows once AI is on.
- **Check matches** is the server's own check of matched files: a file whose name carries
  another episode's title, a file older than its episode's air date, or a length far from
  TMDB's. **Accept** keeps a match and takes it off the list. It asks no model and needs no
  key either, and shows once AI is on.

**Activity, for admins on the web**

- Each play keeps its own lines from the server's log, 300 at most, with its start, jumps,
  waits and stop. Addresses become "at home" or "away", paths become file names, and anything
  named like a secret or a person is left out. They show on the play once AI is on, with or
  without a key.
- With AI on, **Why did it stall?** explains a play in plain words from its record and those
  lines, and marks the lines it is based on. It is made once and kept with the play.

**Ask the library**

- In search, a question in words ("short comedies from the 90s I haven't seen") becomes
  filters the server runs: lengths, genres, years, ratings, people and whether you have seen
  it. The model reads only the question, with the library's genres and ratings and never its
  titles. The filters show on the results and come off without asking again. It is on the web
  and in every app.

**Recap**

- On a show's page, **Recap** tells the story so far from the episode summaries up to the
  episode you reached, and nothing after it. It is made once for a show and an episode and
  shared by everyone at the same place. It is on the web and in every app.

**Tonight**

- Tonight is a row on Home with a few picks from your library and a reason for each, made at
  most once a day. Each person turns it on for themselves, because it sends up to 150 titles
  they could watch and the last 30 they finished, without their name. The web, the phone and
  tablet apps and the Samsung and LG TV app offer it on Home; Android TV and Apple TV turn it
  on in Settings › AI. Where requests are on, the web and the phone and tablet apps also show
  titles worth asking for.

**Questions while you watch**

- At the top of the player: who is in this scene, what just happened, what you missed, or a
  question of your own. The picture pauses while the answer comes. On the TV apps, Up shows
  the questions.
- The answer is made from one frame of the picture, when the model reads pictures, the
  subtitles up to that moment, the cast by character and, for an episode, earlier episodes'
  summaries. Actors' names are never sent, and nobody is named from a face: the server adds
  the actor from the cast list.
- It isn't offered for Live TV or a file played offline, and the apps leave it out while
  casting and for recordings.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.1.0. The Mac and Windows apps of 3.0.4 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app, the Apple TV app
  and the Samsung and LG TV app are 3.1.0. They show these features on a server at 3.1.0 with
  AI turned on, and work with older servers as before.
- What was tested. Every feature through the server's own routes, the web at desktop and
  phone width, the Samsung and LG app in a browser, and the Android and Apple apps on
  emulators and simulators, all against a test server and a stand-in for the model. A beta of
  this release then ran on one real server with a key from Anthropic and Claude Opus 5.5: Find
  matches went through a library's unmatched files once, and one question was asked during a
  play, without a check that its answer used a frame of the picture. Not tried with a real
  model: Check matches, Ask the library, Recap, Tonight and why a play stalled, a key from
  OpenAI or Google, and a model you run yourself. No app is known to have shown these features
  on a real phone, tablet or TV.

## 3.0.4

Films no longer repeat a line of dialogue every minute or two when the server converts the
picture and sends the sound as it is. Wherever the server starts converting again part way
through, the sound now carries on exactly, with nothing skipped or sent twice, whichever of the
picture and the sound it converts. An episode that stalled or would not resume at some points,
with "unusable init segment", now plays through. This release changes only the server, so only
the server was built: the Android, iPhone, iPad and Apple TV apps stay at 3.0.3, the Samsung
and LG TV app at 3.0.1, and the Cast receiver has no changes.

- This release doesn't change the server's database, so going back to 3.0.3 needs no backup.

**Fixes**

- Repeated dialogue where the server starts converting again. Once a play is far enough ahead,
  the server pauses converting and later goes on from where it stopped. In most MKV films the
  converter begins reading at the scene cut before that point. It trimmed a converted picture
  back to the right place, but sound sent as it is in the file stayed where the reading began,
  so the first piece after each restart opened with sound the viewer had just heard. On a
  Google TV Streamer, a Dolby Vision film with Dolby Digital Plus sound repeated two seconds of
  dialogue about every 86 seconds. The server now goes on from one piece earlier and leaves that
  first piece out, so what it sends carries on from exactly where the last piece ended.
- Small skips and repeats in the other mixes. The same restart was a little out in every other
  mix of copied and converted picture and sound, with Boost dialogue on or off: up to a tenth
  of a second of converted sound skipped or sent twice, about half a second skipped where a
  seek back played into pieces made earlier, and with both copied, three frames of picture
  missing. Every mix now goes on from one piece earlier, and converted sound is cut on the same
  frame boundaries each time the server starts, so pieces from different starts fit together.
- Plays that stalled or would not resume at some points. A file's index lists the points its
  picture can start from, and some MKV files have more of them at scene cuts, which the index
  leaves out. With the picture sent as it is and the sound converted to Dolby Digital or Dolby
  Digital Plus, as Boost dialogue does for a TV that takes surround, a scene cut within half a
  second after the point the server began converting from left the first piece with no sound,
  and since 3.0.3 the server stops such a conversion rather than send its sound misplaced. A
  resume there failed every time with "unusable init segment", because every try began at the
  same point, and a play that reached such a point as the server went on converting stalled
  there. The server now starts again from the point in the index before, so the sound is under
  way by the time it reaches the scene cut, and keeps away from that point for the rest of the
  play.
- Pieces converted twice. When the server finished converting part of a film, it took a moment
  to note the last pieces it had made. A player asking for one of them in that moment had the
  server convert it again and wait for that, though it was already on disk. The server now
  notes them first.
- The server is built with Go 1.27.5, which fixes security issues in Go's HTTP, form and JSON
  libraries.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.0.4. The Mac and Windows apps of 3.0.3 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app and the Apple TV app
  stay at 3.0.3, and the Samsung and LG TV app at 3.0.1. The Cast receiver has no changes. All
  of them get these fixes from a 3.0.4 server.
- What was tested. The repeat was traced on a Google TV Streamer: its log had the sound jump
  back two seconds 19 times, each where the server's log shows it starting to convert again,
  and each piece the server made there opened with two seconds of sound from before its
  picture. It was then made to happen on test servers with the FFmpeg the releases ship, on
  test films with and without frames stored out of order, in every mix of copied and converted
  picture and sound (AAC, Dolby Digital Plus and FLAC), read in the order a player gets it,
  both where a paused conversion goes on and where a seek back plays into earlier pieces. 32 of
  36 cases had sound or picture skipped or sent twice before the fix and none after. The
  converted cases were also run by hand with a Mac's hardware converter, and on a 10-bit film
  with 5.1 sound. The failed resume was made to happen with a test film that has one scene cut
  taken out of its index and its sound converted to Dolby Digital Plus, at a seek and where a
  conversion goes on, and it plays through with the fix. The pieces converted twice were caught
  on a busy test runner and made to happen every time in a test that holds the server back
  while a conversion ends. The fixes were run together as well. Not tried: the two films
  themselves, MP4 files and broadcast recordings, or a TV playing from a 3.0.4 server.

## 3.0.3

Plays that copy the picture and convert the sound no longer freeze, or skip half a second of
sound, where the server starts converting again part way through a film. It happened most in
films encoded the way Blu-rays are, with Boost dialogue on or on a TV that can't play the
file's sound as it is: the picture stopped once the sound ran out, and only leaving the player
and going back got it going. The Android, iPhone, iPad and Apple TV apps also now get a stuck
play going again by themselves, which the Android TV app that froze didn't manage. This release
changes the server, the Android app and the Apple apps, so only those were built: the Samsung
and LG TV app stays at 3.0.1, and the Cast receiver has no changes. There is no 3.0.2; that
number went to a test build of the Android app.

- This release doesn't change the server's database, so going back to 3.0.0 needs no backup.

**Fixes**

- Converted sound where the server starts again. Once a play is far enough ahead, the server
  pauses converting and later starts again from a little before where the viewer is. Where a
  scene cut came a few frames after that point, the converter started one step early and put no
  sound in its first piece. With the sound converted to Dolby Digital or Dolby Digital Plus, it
  then couldn't finish describing the stream, and the server placed the sound that followed at
  the very start of the film. A Google TV Streamer froze at each such point, about once a
  minute. The server now starts from an earlier point where the converter lands cleanly, and
  stops a conversion whose description wasn't finished rather than send it.
- Half a second of sound after a seek. The first piece the server makes after a seek has sound
  only from half a second in. When the play went on into that piece from the one before, it
  could still be the copy sent, and the sound skipped. The server now makes the piece whole
  again and sends that copy.
- Stuck plays on Android, iPhone, iPad and Apple TV. The apps watch for a play that should be
  moving and isn't, with 10 seconds or more loaded, and after 10 seconds seek where it is, then
  load the stream again, then say so and offer to try again. A player that kept switching
  between waiting and playing without moving, as the Streamer's did, started that count over
  each time, so nothing happened. The count now runs through those switches.
- 4K streams on Android. A 4K stream at about 70 Mbit/s filled the Android player's usual
  allowance with 17 seconds of picture, and when its sound ran out first, the player waited for
  sound it had stopped loading. A stream that does that now goes on loading, up to half the
  memory the app is given, until the play ends.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.0.3. The Mac and Windows apps of 3.0.0 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the iPhone and iPad app and the Apple TV app
  are 3.0.3, and work with older servers as 3.0.0 did. Besides the fix for stuck plays, the
  iPhone and iPad app has nothing new since 2.10.0.
- The Samsung and LG TV app stays at 3.0.1 and the Cast receiver has no changes; both get the
  sound fixes from a 3.0.3 server.
- What was tested. The freeze was traced through a server's log to the points where it started
  converting again, then made to happen on test servers with the FFmpeg the releases ship and a
  test film with scene cuts just after those points. Read at a TV's pace, 14 of 29 pieces had
  their sound misplaced or missing before the fix and none after. The apps' recovery with their
  tests, and the Android app on an emulator; not on a TV with a real stall, which can't be made
  on demand.

## 3.0.1

The Samsung TV app now runs on 2022 and 2023 Samsung TVs as well as 2024 and later ones. It was
built for the web engine 2024 TVs started with, which 2022 TVs never get, so it wouldn't install
on them. This release changes only the Samsung and LG TV app, so only it was built: the server
and every other app stay at 3.0.0 (the iPhone and iPad app at 2.10.0), and the Cast receiver has
no changes.

**Samsung TVs**

- The app installs on Samsung TVs from 2022 on, which run Tizen 6.5, and on 2023 ones, which run
  Tizen 7.0 until they take Samsung's OS upgrade. Before, it asked for Tizen 8.0, a 2024 TV.
- On those TVs, Movies, Live TV's Scheduled, Series and Reminders lists, the posters of
  Watchlists, a channel's picture in Live TV and the next episode's picture in the player keep
  their places and sizes, and a row still nudges when you reach its end. Nothing changes on 2024
  and later TVs.
- Installing it yourself: the guide to signing the app with your own certificate covers 2022 and
  later TVs, where Developer Mode's 1 2 3 4 5 goes on the Apps screen itself.

**Versions**

- The Samsung and LG TV app is 3.0.1 and works with older servers as 3.0.0 did. The LG app is
  still for 2024 and later LG TVs (webOS 24), and nothing in it changes that a viewer would see.
- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac and Windows apps,
  the Android app and the Apple TV app stay at 3.0.0, and the iPhone and iPad app at 2.10.0.
- What was tested. The app with test data in a desktop browser, with every method newer than 2022
  TVs' web engine taken away: each screen it opens to, with no errors, and the lists and pictures
  that moved measured in place. Not yet on a 2022 or 2023 TV.

## 3.0.0

Home on the TV apps is rows from its first screen. Android TV, Apple TV and the Samsung and LG
TV app open Home on Continue watching with its first card in focus, the focused title's picture
and words at the top of the screen, and the top of the next row in sight under it. The large
card to resume and More to watch are gone. A show's card counts the episodes left to watch and
carries a bar once it is started, in place of New. Plays no longer drop in quality when one
piece of the video stops arriving part way: the server resets that connection after 10
seconds, and the Android app asks again by itself after 10 seconds rather than 45. This release
changes the server, the Android app, the Apple TV app and the Samsung and LG TV app. The iPhone
and iPad app stays at 2.10.0, and the Cast receiver has no changes.

- This release doesn't change the server's database, so going back to 2.10.1 needs no backup.

**Home on the TVs**

- Home opens on the person's first row: Continue watching when anything is in progress, else
  the first row there is, with focus on its first card. The server's pick no longer leads Home
  on the TVs.
- The top of the screen belongs to the focused card: its picture behind, and over it what it
  is, its facts and a line about it. It follows the focus along the row.
- Under the focused row, the next row's name and the top of its cards always show, so it is
  plain there is more below and what it is. Down brings that row up into the same place, and
  up brings the one before back. Each row remembers its card.
- Back from anywhere on Home goes to the first card of the first row, and from there does what
  it did before.
- On Continue watching, Hold OK (a long press on Apple TV, More on LG) offers Go to the episode
  or the show, and Remove from Continue watching. On On now it offers Record and See the guide.
  Android TV and the Samsung and LG app say so under the words on those two rows.
- After the last row comes "That's everything on Home", with Edit rows and Back to the top. The
  count of rows and the line naming the next row are gone; screen readers still hear a row's
  place.
- A row that arrives late, from another server or Live TV, takes its place among the rows.
  Before any key is pressed, Home moves to it if it comes first. After that, the focus and the
  rows on screen stay where they are.
- On LG with the Magic Remote, More sits on the card under the pointer, a row has arrows to move
  along it, the wheel moves between rows, and a click on the next row's slice brings it up.

**Show cards on the TVs**

- A show's card has a round gold count of the episodes left to watch at its top right, from two
  up, and the tick once every episode is watched. One left, or a show of one episode, has no
  count.
- A show that is started and not finished has a gold bar along its bottom for the share of its
  episodes watched.
- This is on every show card on the TVs: Home, the libraries, search, More like this, lists and
  a person's titles. Screen readers hear "6 episodes left" or "Watched" with the title. It needs
  a server from 2.2.0 (API level 34); an older one's show cards have no count and no bar.
- No card on Home has the New tag on the TVs, and no movie card has it anywhere on them. A show
  page's episodes and the Live TV guide keep New, and so do the phone, tablet and web apps.

**Fixes**

- Plays that stepped down in quality on a network with nothing wrong with it. Now and then one
  piece of a play stopped part way: the device got about a second of a six-second piece the
  server had already made, then waited 45 seconds while its buffer ran down, and Automatic
  quality read that as a slow link. The server now resets a connection whose piece has stopped
  moving for 10 seconds, so every player asks again at once on a new connection. This covers
  file playback and Live TV, not direct streams or downloads, and logs each reset as "reset a
  stalled media connection". The server on Windows doesn't watch for this yet.
- The Android app also asks again for a piece that stops for 10 seconds once it has started
  coming, rather than after 45, so it recovers by itself from older servers too.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 3.0.0. The Mac and Windows apps of 2.10.1 offer the update under Check for
  updates.
- The Android app (phone, tablet and Android TV), the Apple TV app and the Samsung and LG TV app
  are 3.0.0, and work with older servers as 2.10.0 did. Google Play's Android TV bundle is
  numbered just above the phone app's, as 2.10.1 said it would be.
- The iPhone and iPad app stays at 2.10.0, which works with a 3.0.0 server as it did with
  2.10.1. The Cast receiver has no changes.
- What was tested. Home on the TVs on each app's emulator or simulator with test data, and the
  LG app in LG's webOS Simulator, not yet on a TV with its remote. The server's reset with real
  connections on macOS and Linux test machines, and the Android app's timeout against a test
  server; neither against a real stall, which can't be made on demand.

## 2.10.1

Review scores now come in from MDBList. In 2.10.0 every fetch failed, and Settings › Server ›
Ratings said "MDBList's replies couldn't be read". Plays whose sound the server converts, such
as those with Boost dialogue on, no longer skip half a second of sound every few minutes. This
release changes only the server, so only the server and what carries it were built: the Docker
image, the Linux packages, and the Mac and Windows apps. Every other app stays at 2.10.0, and
the Cast receiver has no changes.

- This release doesn't change the server's database, so going back to 2.10.0 needs no backup.

**Fixes**

- Review scores. MDBList sends IMDb's link to a title as a number where the server expected
  text, so the server couldn't read any of its replies, and each lookup's titles were put off
  for a day. The server now reads that field whatever it holds. After updating, scores come in
  by themselves: titles put off in 2.10.0 are asked about again once their day has passed.
- Converted sound. Plays that copy the picture and convert the sound (Boost dialogue or Reduce
  loud sounds on, or a file whose sound the device can't play as it is) skipped about half a
  second of sound, with a dropped frame, every two to three minutes. It happened where the
  server went on converting after a pause that had stopped exactly between two pieces of the
  play. The server now starts again one piece earlier there, so the sound runs on unbroken.

**Known**

- Scores don't link to their pages on Rotten Tomatoes, IMDb or the other sites yet, because
  MDBList sends only part of each page's address.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the
  Windows app are 2.10.1. The Mac and Windows apps of 2.10.0 offer the update under Check for
  updates. The Android, iPhone, iPad and Apple TV apps and the Samsung and LG TV app stay at
  2.10.0, which works with a 2.10.1 server as it did with 2.10.0.
- From the Android app's next release, Google Play's Android TV bundle numbers its versions
  just above the phone app's rather than from 1,000,000,000, which left Play too few numbers for
  later versions.
- What was tested. Review scores against MDBList's real replies for two movies and a show,
  through the server's reading, scales and wording, and on test servers against a fake MDBList
  that now answers as MDBList does. The sound fix on test servers, converting to AAC and to
  E-AC-3, and not yet on a TV.

## 2.10.0

Movie and show pages can show review scores beside TMDB's: Rotten Tomatoes (as RT), RT
Audience, IMDb, Metacritic and others. They come from MDBList with the admin's key and are off
until an admin turns them on. What people finish watching here can be marked played on their own
Plex server, for the linked people an admin chooses, and each person can turn that off for
themselves. A paused play is no longer stopped for storage while its conversion winds down. This
release changes the server, the web app and every app, but not the Cast receiver.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.9.1 afterwards needs that backup.

**Review scores**

- An admin turns them on in **Settings › Server › Ratings**. That page now holds the MDBList
  key, the one MDBList lists already use, and Settings › Lists links to it. While scores are
  off, nothing about them is sent to MDBList.
- Each score is a label and a number in the source's own scale, never a logo: "RT 92% · RT
  Audience 88% · IMDb 7.8 · Metacritic 73". The server words every score, so every app shows a
  source the same way, and screen readers hear each by its full name: "Rotten Tomatoes, 92
  percent".
- Settings › Server › Ratings chooses which sources show and in what order, starting with RT,
  RT Audience, IMDb and Metacritic, each with a preview in the server's words. It shows how many
  titles have each score, whether a fetch is under way, when the last and next fetches are,
  MDBList's requests left today, and when and why the last fetch failed.
- Movie and show pages put the chosen scores on a line of their own under the facts, in the
  admin's order. TMDB's ★ leaves the facts while the title has any of them, and stays when it
  has none. Episodes keep TMDB's score. On TVs the line takes no focus and links nowhere.
- Where a title shows one score, it shows its first chosen score in place of TMDB's star: in the
  web app's hover card, list view, search's best match and cards, in the Android tablet's and
  the iPad's Home panel, and in the Samsung and LG TV app's Home panel. The web's list view
  heads that column Reviews. Sorting by Rating still sorts by TMDB's score.
- The web's Details panel lists each score with how many reviews or votes it is from, linked to
  its page on the source's site, with TMDB's last. Admins get **Fetch scores again** in a
  title's More menu.
- In the Android, iPhone, iPad and Apple TV apps, TalkBack and VoiceOver read TMDB's star in the
  server's words: "The Movie Database, 7.8 out of 10".
- **When scores are fetched.** The server fetches every title once, newest first. After that it
  fetches a title again every 2 days in its first 60 days, weekly in its first year and monthly
  after that, and 30 days later for a title MDBList has no entry for. Opening the page of a
  title not yet fetched puts it first, and a request asks about up to 100 titles.
- **How many requests.** Each day, scores use at most half the requests MDBList had left at the
  day's first fetch, and never the last 200, which are kept for lists. When MDBList fails, the
  server waits longer between tries, from 5 minutes up to 6 hours.
- **What MDBList is sent.** The TMDB IDs of the movies and shows in your libraries, with the
  key, and about once a day the key alone, to read how many requests are left. No titles,
  files, accounts or what anyone watched, though MDBList does learn which titles your libraries
  hold.
- TMDB's own score and its vote count are now refreshed on the same schedule, whether or not
  review scores are on.

**Sending watched marks to Plex**

- It is off until an admin turns it on for linked people in **Settings › Plex › Send to Plex**.
  That is three steps: who sends; a check of earlier marks Plex doesn't have yet, numbers first,
  then send them once or not at all; and what changed.
- Then, two minutes after a play here reaches the end, or after Mark as watched on a title, a
  season or a show (including from a device that was offline), the item is marked played on the
  person's Plex server. Each mark uses that person's own Plex access: the owner's, an invited
  account's or a Home profile's. Unwatching within those two minutes sends nothing.
- Nothing is ever marked unwatched in Plex, and marks an import brought here are never sent
  back.
- Each mark adds a view in Plex. Mark as watched is skipped when Plex already shows the item
  watched, while a finished play is sent anyway, and an item only started in Plex counts as
  unwatched. The server keeps a mark from being sent twice after a lost reply or a restart.
- Each person can turn sending off for themselves in **Settings › You › Plex**, which wins over
  the admin's switch. The page names the Plex server and the admin who turned sending on, and
  shows what was sent.
- Marks wait while Plex can't be reached, at growing gaps and as long as Plex asks. After seven
  days they count as couldn't send, and **Send again** queues them once more.
- A Home profile with a PIN waits as needing its PIN, and no PIN is ever sent. Editions, other
  episode orders and specials wait as needing a closer match. An item in two linked libraries is
  marked in both.
- Changing links warns when it would stop someone's sending. Disconnecting drops marks still
  waiting; what was sent stays on Plex.

**Fixes**

- A paused play could stop with "stopped for storage" when the server measured its folder while
  the paused conversion was still writing. The server now waits up to 2 seconds for a paused
  conversion to stop before measuring. Pieces a stopped or replaced conversion left on disk
  without listing them are now deleted, rather than counting against the play's storage until it
  ended. This was seen once, in a Windows test run, and wasn't reproduced.

**Known**

- A movie or show page already open shows new scores when it's opened again. The Android app
  fetches them then. The iPhone, iPad and Apple TV apps load a title's page or Home again the
  next time it shows. The web app marks them out of date without fetching them again.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.10.0. The Mac and Windows apps of 2.9.0 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.10.0 once the App Store approves
  them. The Samsung and LG TV apps' 2.10.0 follows their earlier versions through Samsung's and
  LG's reviews. The Cast receiver has no changes in this release.
- Review scores need a 2.10.0 server (API level 43) with an MDBList key and scores turned on.
  On such a server, apps before 2.10.0 show TMDB's star as before. A 2.10.0 app on an older
  server shows TMDB's star as before, read as it was.
- Sending to Plex needs only the server and its web app. No app changes for it.
- What was tested. Review scores on the server, against a fake MDBList built from MDBList's
  documents. Sending, against a fake Plex built from what a probe found on Plex Media Server
  1.43.6 on 2026-12-07: the probe marked a movie and an episode there for the owner, a Home
  profile and an invited account, each with their own access, and undid each mark afterwards.
  The web app in Chromium at desktop and phone widths, against test servers. The Samsung and LG
  TV app in its fake server at 1920×1080. The Android apps on emulators, and the iPhone, iPad
  and Apple TV apps in simulators, with made-up titles.
- What wasn't tried: a real MDBList key, so no scores have been fetched from MDBList itself; the
  server sending marks to a real Plex server; TVs, phones or tablets; and TalkBack or VoiceOver
  read aloud.

## 2.9.1

Google Play now installs the Android TV app from a release of its own, apart from phones and
tablets, so an update for phones and tablets no longer waits for Google's longer review of the
TV app. Nothing else changes from 2.9.0: the server, the web app and every app work as they
did, and the Cast receiver has no changes.

- This release doesn't change the server's database, so going back to 2.9.0 needs no backup.

**Google Play**

- The Android app's release also builds a bundle for Google Play's Android TV track. It is the
  same app, but only TVs can install it, and its version code starts at 1,000,000,000, so it
  never equals a phone release's. The APK on the GitHub release is still one app for phones,
  tablets and TVs.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app, the Android app, and the Samsung and LG TV app are 2.9.1, built from the same code as
  2.9.0 apart from the Android TV bundle. They aren't offered under Check for updates, since
  2.9.0's do everything 2.9.1's do.
- Android TVs that installed the app from Google Play stay on the version they have until the
  Android TV track's first release, 2.9.1, passes Google's review.

## 2.9.0

Live TV keeps the channel playing while you look for another. The guide opens with the channel
still playing in it, Up and Down open On now rather than stepping through channels, and Last
channel goes back to the one before. A change names the new channel at once and, when the server
has a tuner free, keeps the old one playing until the new one is ready. Each row of titles can
be drawn as posters or wide cards, chosen by each person and by admins for the household, and
Home's headings lead with Movies or TV Shows. This release changes the server, the web app and
every app, but not the Cast receiver.

- This release doesn't change the server's database, so going back to 2.8.0 needs no backup.

**Live TV that keeps playing**

- A channel now belongs to Live TV rather than to its full picture. Opening the guide keeps it
  playing, small, in the guide; going back to the full picture doesn't tune again; and leaving
  Live TV stops it and frees its tuner.
- Nothing steps through channels any more. Up and Down, and the remote's channel keys, open On
  now (Channels on iPhone, iPad and Apple TV) on the channel before or after the one playing,
  and nothing tunes until you pick one.
- **Last channel** is the channel you watched before this one. It comes first in On now, and is
  kept on each device for each server and person.
- A change shows the new channel's banner at once, with Tuning, over the old picture, dimmed
  under "Still showing 4.1 …". Stay on 4.1, or Back (Esc in the web app), keeps the old channel.
  A change that fails offers Back to the old channel first, then On now and Try again.
- With a 2.9.0 server a change is one request, and when a tuner and a conversion are free the
  server starts the new channel while the old one plays on. The old one ends as soon as the
  player reads the new one, or 30 seconds after the new one starts if it never does, so for
  those seconds the change holds two tuners. With nothing free, the old channel ends first and
  its last picture stays on screen while the new one tunes, as with an older server. A recording
  that starts during a change takes the tuner of the channel being tuned, not the one you're
  watching.
- In the web app, the guide plays the channel in its side panel, with what's on and "Plays until
  you leave Live TV", or in a corner where the panel sits under the listings. Full picture or
  Esc goes back to it, and the browser's Back and Forward move between the guide and the picture
  without tuning. Over the picture, O opens On now, ↑ and ↓ open it on the channel before or
  after, L goes to Last channel, G opens the guide and a digit opens Go to channel; a strip over
  the picture names the keys. At phone width the picture stays at the top with On now and Guide
  as tabs under it, and a channel picked in either changes the picture in place.
- On Android TV, with the controls hidden, ▲ and CH− open On now on the channel before the one
  playing and ▼ and CH+ on the one after, and ▶ or the Guide key opens the guide over the
  picture, which shrinks into its corner and keeps playing. The remote's last-channel key goes
  to Last channel. Back from the full picture goes to the Live TV guide with the channel
  playing, and Back again leaves Live TV and stops it. The Ch− and Ch+ buttons are gone; a
  channel cast to the TV still steps as before.
- On an Android phone held upright, the picture stays at the top with an On now / Guide switch
  under it, and a channel picked in either changes the picture in place. On its side, the full
  picture has On now, Guide, Last channel and Quality along the bottom, and Guide shrinks the
  picture to the top left beside the grid. On a tablet, the Live TV guide's panel leads with the
  channel playing, with Pause and Full screen, and Back from the full picture returns to it. The
  channel stops when the app goes to the background, unless it goes into picture in picture,
  which keeps Play and Pause and has no channel buttons.
- On iPad, an open iPhone Duo and Apple TV, leaving a full picture opened from the Live TV tab
  goes to the tab's guide with the channel playing small: at the head of the iPad's panel, and
  beside the Apple TV guide's details. The guide lands on what that channel shows now, marked
  Watching, and Full screen (Select on that programme on Apple TV) goes back without tuning
  again. The channel stops when something else plays, when another tab is chosen (after 2
  seconds on Apple TV, as focus passes the tabs on its way), or when a full picture opened from
  Home, Search or a reminder closes.
- On iPhone held upright, a Channels / Guide switch sits under the picture, and Watch changes
  the picture where it is. On its side, Guide draws the picture small at the top left. The bar
  has Last, Channels, Guide and Quality; Ch− and Ch+ are gone, and closing the player still
  stops the channel. On an iPad with a keyboard, ↑ and ↓ open Channels near the channel playing
  rather than changing channel.
- On Apple TV, Channels starts with Last channel, Go to channel and Guide tiles beside the row
  of channels, Guide opens the guide over the picture with the picture small at the top right,
  and Page Up and Page Down, the channel keys, open Channels on the channel before or after. The
  transport bar keeps only Record. Back closes the guide over the picture first, then stays on
  the old channel during a change, then goes to the Live TV guide with the channel playing.
- On Samsung and LG TVs, the guide plays the channel in its top-right corner, labelled with the
  channel and what's on, with its row marked as playing, and OK on that programme goes full
  screen without tuning again. Right or the Guide key opens the guide over the picture; Back, or
  OK on the programme playing, returns to the picture, and OK on another channel changes to it.
  Back from the full picture to the guide keeps the channel playing, and Back again leaves Live
  TV and stops it, as the guide says. Opening Recordings or Reminders, or going Home, stops it
  too.
- On Samsung and LG TVs, Up and Down, and CH up and down on a Samsung remote, open On now on the
  channel before or after; Left opens it on Last channel, and PRE-CH changes straight to it. The
  Live TV guide opens on Last channel when nothing is playing.

**Posters or wide cards**

- Recently added, Recently released, lists and watchlists can each be drawn as posters or as
  wide cards. Each person chooses for themselves in the row editor: Edit rows in the web app,
  Edit Home or a library's Edit rows on Android phones and tablets, and Home rows on iPhone and
  iPad. On Android TV, Apple TV, and Samsung and LG TVs, a row in Settings › Home rows offers
  Show as wide cards or Show as posters, which saves at once. Admins choose for everyone under
  Settings › Lists › Default rows.
- The choice is kept on the server, so it's the same on every device. A row is drawn as you
  chose, else as the household's default, else as before: Recently released wide and the rest as
  posters. Lists and watchlists, which were always posters, can be wide too. Choosing the
  default stores no choice of your own, so the row follows a later change to the household's.
  Reset to default puts the formats back with the order, and the line under each row in the
  editors names its format ("Built in · Wide cards").
- A wide card's line is what the same title's poster says in that row, so in Recently added it
  says when the title arrived. Only Recently released puts the release date on the picture. On
  the TVs and tablets, the line above a focused title's details follows the row as well:
  "Released …" only in Recently released, "#3 on the list" in a list.
- A title with no backdrop on a wide card shows its whole poster at the left, over a darkened,
  blurred copy of itself, rather than the poster cut to fit. A title with no picture keeps the
  placeholder.

**Home's headings**

- Home's rows lead with what they hold, in bold, with the row's category smaller beside it:
  **Movies** Recently added, **TV Shows** Recently aired, **TV Shows** New from shows you
  follow. Continue watching, Live TV and lists keep their names, and a library's own rows keep
  one part ("Recently added") under the page's heading.
- The server sends these headings, so every app shows them once its server is 2.9.0, older apps
  included.

**Fixes**

- A Live TV channel could stop, in any app, with "Live TV access changed" when the player
  dropped a request while the server was checking that the person may still watch: a request
  the player gave up on, a page left, or a second pick while a channel loaded. The server took
  the cut-short check for a refusal. Now only a definite answer ends a channel: signed out, Live
  TV no longer allowed for the household or the person, the tuner turned off, removed or
  replaced, or the channel turned off or protected. A check that can't be read leaves the
  channel playing, and the player asks again.
- On Android TV, a change of channel went black for about half a second before the new channel
  played; it was seen on a Google TV Streamer running 2.8.0. The last picture now stays until
  the new channel's first frame replaces it, and Automatic's change of quality, which loads the
  same way, keeps its picture too.
- Saving an MDBList key under Settings › Lists showed Key refused although MDBList had just
  accepted it, and Make a list left MDBList out for a while after. Make a list now offers
  MDBList as soon as the key is saved, and Key refused shows when MDBList turns the key down;
  before, a key MDBList had stopped taking still read Key saved while its lists failed. A list
  MDBList won't share with the key says so: "MDBList won't share this list with the server's
  key; it may be private". The server forgets a refusal when MDBList takes the key again,
  another key is saved, or the server restarts.

**Known**

- On Samsung TVs, a channel takes several seconds longer to start than on Android TV, because
  the TV's player fills its own buffer before it plays. The picture then runs far enough behind
  that its badge reads Behind live. This isn't new in 2.9.0.
- On Samsung and LG TVs, a long programme title in the guide can run past its cell rather than
  ending in "…". On Android TV, the guide's line for the time now is drawn over programme
  titles. Neither is new.
- Samsung and LG TVs play one stream at a time, so during a change the old channel stops as the
  new channel's stream opens, rather than when its picture arrives.
- Without guide listings, the Samsung and LG TV app and the iPhone, iPad and Apple TV apps have
  no guide to keep a channel in, so leaving the full picture stops it, as before.
- On Samsung and LG TVs, Are you still watching? closes the guide over the picture until it's
  answered.
- With a server before 2.9.0, a channel picked in the Android tablet's guide is black until it
  plays, rather than showing the old picture.
- On Android before 12, the copy behind a poster on a wide card is soft rather than blurred.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.9.0. The Mac and Windows apps of 2.8.0 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.9.0 once the App Store approves
  them, and the Samsung and LG TV apps' 2.9.0 follows their earlier versions through Samsung's
  and LG's reviews. The Cast receiver has no changes in this release.
- In the apps, keeping a channel across the guide, On now, Last channel and the old picture
  during a change need the app's 2.9.0, with any server it already works with. The old channel
  playing on while the next one tunes needs a 2.9.0 server too (API level 42). Apps before 2.9.0
  change channel on a 2.9.0 server as they did, stopping the old channel before starting the new
  one.
- Choosing a row's format needs a 2.9.0 server (API level 41), in its web app or a 2.9.0 app.
  Apps before 2.9.0 draw each row in the format chosen elsewhere and show Home's new headings,
  but offer no choice, and saving rows in them keeps the formats. In them a row made wide shows
  release dates, as Recently released does, and on the TVs and tablets the line above a focused
  title names its row as Movies or TV Shows rather than Recently added.
- Tested on 2026-12-06 against a test server built from main, with made-up titles and a
  two-tuner HDHomeRun. On a Samsung QN90D: row formats, the channel in the guide's corner, full
  screen without tuning again, the guide over the picture, On now and Last channel, the
  previous-channel key, Go to channel, a change keeping the old channel on until the new one
  played, a failed change's choices, and Back twice stopping the channel and freeing its tuner.
  On a Google TV Streamer: row formats, the guide's picture, On now and Last channel, the guide
  over the picture, typing a channel's number, a failed change's choices, Back twice, and a
  change with no black frame, the old channel moving under Still showing for about 9 seconds
  until the new one's picture. A change took about 9 seconds on the tuner, most of it the server
  waiting for the new channel's video before it says the channel is playing.
- The LG TV app hasn't been tried on a TV. The iPhone, iPad and Apple TV apps were tried in
  simulators and the Android phone and tablet apps on emulators, against test servers with
  made-up channels, not on devices or with a real tuner. The web app was tried in Chromium
  browsers against test servers with made-up titles and two made-up tuners, not in Safari or
  Firefox, and not with Cast, AirPlay or picture in picture while the channel plays in the guide.
  A poster on its blurred copy was seen with made-up pictures, not TMDB's.

## 2.8.0

Continue watching offers the next episode of each show you're watching: finish Season 3,
Episode 3 and Episode 4 is waiting there, and a new season's first episode appears when it
arrives. On Android TV, Apple TV and Samsung and LG TVs, holding OK on a season's tab marks that
season watched or unwatched. The Samsung and LG TV app draws subtitles at Android TV's sizes,
and an episode without a title of its own says its number once. This release changes the
server, the web app, the Cast receiver and every app.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.7.1 afterwards needs that backup.

**Next episodes in Continue watching**

- Continue watching offers one card a show: the episode you're partway through, or else the
  first episode after the furthest one you've finished, outside Specials, that is on the server
  and that you may watch. A next episode's card reads "Next · S3 E4 · 51 min", or carries the
  New mark when it arrived after you'd caught up. It has no progress bar, its button says Play
  rather than Resume, and it plays from the start.
- A show is followed this way for 16 weeks after you finish, play or mark one of its episodes
  here. Watch history imported or synced from Plex doesn't count. A new season's first episode
  is offered when it arrives, however long ago you finished the season before.
- An episode you skipped isn't offered, rewatching an earlier one doesn't bring it back, and a
  missing one is passed over for the next one on the server.
- Remove on a next episode's card takes the show off Continue watching until you play or mark
  one of its episodes. A new episode arriving, an import or time don't bring it back. The web
  app, the Android phone and tablet app, and the iPhone and iPad app offer Undo.
- The show page's Play next follows the same rule; it used to go on from the episode you
  finished most recently. New from shows you follow leaves out an episode Continue watching
  already offers.
- With several servers, the Android, iPhone, iPad, Apple TV, and Samsung and LG TV apps show one
  card a show, whichever server it's on: the one played or arrived most recently.
- Android TV's Watch Next row on the launcher marks a next episode as next and a new one as new.
  Apple TV's Top Shelf says "Next · S2, E5" under it.
- In the web app, Home's note counts the two apart ("2 in progress · 3 next"), and a Continue
  watching card in a row reads as Home's does: "S3 E7 · The Long Dark · 23 min left".
- On Android phones, Continue watching stays at its start when a card arrives in front of the
  first one, so the show you've just finished is in view with its next episode.

**Seasons on the TVs**

- On Android TV, Apple TV, and Samsung and LG TVs, holding OK on a season's tab (a long press on
  Apple TV's remote) opens that season's choices: Mark Season 1 watched or unwatched, and with
  Show missing on, the season's Request, Search now and Monitor. An earlier season can be marked
  from its own tab, and focus stays there.
- The button at the end of the tabs names the season it marks, "Mark Season 2 watched", and a
  hint says what holding OK does while a tab has focus.

**Fixes**

- An episode TMDB has no title for yet said its number twice, as in "Season 3 · Episode 3 ·
  Episode 3" at the top of the Samsung TV app's player. The web app, the TV apps, the phone and
  tablet apps and the Cast receiver now say it once. A title such as "Episode 27" on Season 2,
  Episode 3 still shows.
- The Samsung and LG TV app's subtitles were 22, 28, 34 and 42 pixels high on its 1080 page,
  small enough to strain at from the couch. They are now 38, 48, 58 and 72, with Normal at
  Android TV's 48. The preview in Settings › Audio & subtitles grows with its line rather than
  cutting it off.
- For a person with limits, the player's Up next offered nothing when the next episode was one
  they may not watch. It now offers the one after.

**Known**

- Apple TV's Remove from Continue watching still has no Undo.
- A long press on a season's tab was tried on tvOS 27.2. On tvOS 26.5 and older it may open
  nothing, while the hint still shows.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.8.0. The Mac and Windows apps of 2.7.1 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.8.0 once the App Store approves
  them, and the Samsung and LG TV apps' 2.8.0 follows their earlier versions through Samsung's
  and LG's reviews. The Cast receiver's change reaches TVs when it is next deployed.
- Next episodes need a 2.8.0 server (API level 40) and a 2.8.0 app. Apps before 2.8.0 get
  Continue watching from a 2.8.0 server as they did, though the show page's Play next and the
  player's Up next follow the new rule in them too. 2.8.0's apps ask an older server as before.
- The server's choices were tested against test databases, with Home answering in about a
  tenth of a second for 500 followed shows. The web app and the Samsung TV app in a browser, the Android app on phone and
  TV emulators, and the iPhone and iPad app in simulators were tried against a test server with
  made-up shows. Apple TV against a server, Watch Next on a real launcher, the LG TV app, several
  servers at once outside the tests, and real phones and TVs haven't been. The season choices
  were tried on emulators, simulators and the TV app in a browser, and the subtitle sizes in
  Settings on a Samsung QN90D, not yet during playback.

## 2.7.1

A run of quick ⏪ and ⏩ presses on a Samsung TV no longer lowers the quality or closes the app,
and Live TV's Automatic quality no longer steps down after Go live. This release changes the
server, the web app, the Samsung and LG TV app and the Cast receiver. The Android, iPhone, iPad
and Apple TV apps have no changes.

- This release doesn't change the server's database, so going back to 2.7.0 needs no backup.

**Fixes**

- Pressing ⏪ or ⏩ several times quickly on a Samsung TV could freeze the app, drop the video
  from the original to 720p, and then the TV closed the app and went back to its Home screen.
  The app counted the buffering of its own seeks as stalls, which Automatic took for a slow
  connection, and the converted video's playlist listed every one of the file's subtitle
  tracks, which stops Samsung's player when there are 21 or more. A seek's buffering no longer
  counts, and the server lists at most 16 subtitle tracks in the TV app's playlists: the one
  that's on, the file's default and forced ones, those in the language of that subtitle or of
  the audio, then subtitle files beside the video and downloaded ones. The app's Subtitles menu
  still offers every track.
- Automatic, in the web app, the TV app and the Cast receiver, takes buffering in the second
  after a seek lands for the seek's own, as the Android and Apple apps already do. The server
  also leaves out a stall count that went up while the player was seeking, so apps already
  installed don't step down this way either.
- Live TV's Automatic quality, in the web app, the Samsung and LG TV app and the Cast receiver,
  no longer counts the buffering that Go live, a resume at live after a long pause, or a seek
  from a casting phone brings as a stall. Two of them within two minutes lowered the channel's
  quality.

**Known**

- Each seek on a Samsung TV still holds the picture and the remote for one to two and a half
  seconds while Samsung's player finds the spot; presses made meanwhile wait their turn. A run
  of quick presses is one seek.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app, and the Samsung and LG TV app are 2.7.1. The Mac and Windows apps of 2.7.0 offer the
  update under Check for updates. The Cast receiver's change reaches TVs when it is next
  deployed. 2.7.0's phone, tablet and Apple TV apps work with a 2.7.1 server as they did.
- The seek fix was tested on a 2024 Samsung QN90D against a 2.7.0 server. The subtitle limit,
  the server's stall rule and the Live TV change were tested on test servers, and the LG TV app
  hasn't been tried on a TV.

## 2.7.0

Titles can sort the way you want: an admin can keep The, A and An when sorting by name, or give
one movie or show a sort title of its own. Videos start sooner while the server is busy: a
conversion runs 90 seconds ahead of the player rather than four minutes, a remux no longer takes
a conversion slot, the number of conversions is set from how fast the encoder is, and a play no
longer lists its folder for subtitle files. This release changes the server, the web app, and
how the phone, tablet and TV apps merge grids from several servers.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.6.4 afterwards needs that backup.

**Sorting**

- Settings › Libraries › Sorting has a switch, **Leave out The, A and An**. It is on, as before,
  so nobody's order changes on update. Turned off, every library sorts titles as written, so
  "The Tonight Show" is under T, for everyone. It applies at once, without a rescan, and open
  pages sort again by themselves. Settings search finds it.
- An admin can give one movie or show a sort title: **Sort title…** in its ⋯ menu in the web app,
  below Change poster. The dialog shows how the title sorts now, and the letter it will be listed
  under as you type; **Use the title** clears it. A sort title is used as typed, whatever the
  switch says, and refreshing the title's details from TMDB keeps it. Fix match starts the new
  title without one.
- Every sort by name follows the switch and the sort titles: library grids and their A–Z
  letters, rows from a library, collections, lists sorted by title, a cast member's titles, and
  the titles named in a person's limits, which used to sort with the article.
- The Android, iPhone, iPad, Apple TV, and Samsung and LG TV apps merge Movies and TV Shows from
  several servers in the order each server sorted them, so a server that keeps The or has sort
  titles lines up with the rest. On an older server they leave the article out, as before. The
  Samsung and LG TV app used to compare whole titles here, so "The Avengers" from one server
  came after "Casablanca" from another; it no longer does.

**Playback**

- A converted video runs 90 seconds ahead of the player, rather than four minutes, and goes on
  when the player is 45 seconds from where it stopped. Players keep 30 to 45 seconds, so the
  longer lead helped nobody and slowed the other plays: on a server converting six films at
  once, direct plays beside them took 1.5 to 7 seconds to start. `transcode.vod_ahead` in
  `config.yaml` (`WATCHMYMEDIA_TRANSCODE_VOD_AHEAD`) sets the lead, from 30 seconds to 4 minutes.
- The limit on conversions counts video conversions and Live TV only. A remux or a conversion of
  the sound alone copies the video, costs a fraction of a conversion, and no longer takes a slot,
  so it isn't refused while the server has time to spare. Every ffmpeg together stays under
  three times the limit.
- With a hardware encoder, the limit is set from the 4K HDR test the server runs when it finds
  the encoder: one conversion for every 8 frames a second it measured, from 2 to 32. Two Macs
  that measured 72 and 75 frames a second get 9; one of them ran eight 4K HDR conversions at
  once at 1.4 times real time each. Without a hardware encoder the limit stays 8. A number in
  `transcode.max_sessions` (`WATCHMYMEDIA_TRANSCODE_MAX_SESSIONS`) still replaces it: a
  `config.yaml` copied from the example before 2.7.0 says 8, so set it to 0 for the measured
  limit. Activity's "Every converter slot is in use" counts against the same limit.
- A play takes a video's subtitle files from what the library scan found, rather than listing
  its folder at every start, plan, download and subtitle request. Just after a scan, with the
  same hard drive busy, that listing held starts up for as long as 5 seconds. The folder watcher
  picks up a subtitle file added, changed or removed. Where a folder isn't watched, as on some
  network shares, a new subtitle file is offered after the next scan.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.7.0. The Mac and Windows apps of 2.6.4 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.7.0 once the App Store approves
  them, and the Samsung and LG TV apps' 2.7.0 follows their earlier versions through Samsung's
  and LG's reviews.
- The switch and sort titles need the 2.7.0 server, and are set in the web app. Every app shows
  one server's grid in the server's order. 2.6.4's apps work with a 2.7.0 server, but a grid
  they merge from several servers can put a title out of place when a server keeps The or has
  sort titles.
- Sorting was tested against test servers with made-up movies in a browser, and the apps'
  merges by their own tests; the apps haven't been tried with two servers on a device. The
  shorter lead and the new limit were tested on Macs with VideoToolbox; NVIDIA, Intel and AMD
  encoders and more than eight conversions at once on real hardware haven't been. Subtitle files
  from the scan were tested on macOS, and the folder watcher's part of it not yet on Linux or
  Windows.

## 2.6.4

Live TV takes every HDHomeRun with tuners, not only the CONNECT and PRIME, so a FLEX, SCRIBE or
EXTEND can be added. When a video or a channel is slow to start, the server's log says which step
held it up. This release changes the server. The phone, tablet and TV apps change only their
version number, apart from the Android app's video player library.

- This release doesn't change the server's database, so going back to 2.6.3 needs no backup.

**Fixes**

- Testing the address of an HDHomeRun FLEX, SCRIBE or EXTEND in Settings › Live TV said
  "Something answered, but not a tuner", though the tuner's own page opened in a browser and
  other apps used it. The server took only model numbers beginning with HDHR, the CONNECT's and
  PRIME's; it now takes the FLEX's (HDFX), the SCRIBE's (HDVR) and the EXTEND's (HDTC) as well. A
  SERVIO, which has no tuners of its own, still can't be added.

**Troubleshooting**

- A video that takes 3 seconds or more to start leaves one `slow playback start` warning in the
  server's log, with how long each step took under `steps_ms`: finding the file, choosing how to
  play it, waiting for a free conversion, starting ffmpeg and its first piece of video. A Live
  TV channel waits for 6 seconds of video by design, so it warns from 9 seconds, and adds the
  tuner to its steps. Quicker starts log the same at the debug level.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.6.4. The Mac and Windows apps of 2.6.3 offer the update under
  Check for updates.
- The Android app moves to Media3 1.12.0-rc01, Google's release candidate after the 1.12.0-beta01
  it used, for their fixes to its player. It has been through the app's tests but not yet tried on
  a device. The other apps change only their version number, and 2.6.3's apps work with a 2.6.4
  server as they did with 2.6.3.
- The tuner fix was tested with a made-up tuner answering as each model; only a CONNECT has been
  tried on real hardware, and ATSC 3.0 channels, such as a FLEX 4K's, haven't been tested. The
  start timing was tested on test servers with 1080p and 4K HDR videos. It hasn't yet been tried
  on the server whose starts were slow.

## 2.6.3

Every app now draws each idea with one picture, the same idea the same way everywhere, and a
button that is only a picture shows its name. An episode's first play with subtitles on starts
without buffering. This release changes the web app the server serves, the phone, tablet and TV
apps, the Cast receiver, and how the server starts a video's subtitles.

- This release doesn't change the server's database, so going back to 2.6.2 needs no backup.

**Pictures**

- One picture means one thing, on every app. Trailer has its own picture, so the film strip
  means Movies only. Mark watched is the tick in a circle, the Watched mark's own picture, and
  Mark unwatched is the turned-back arrow. Close, Back and More are each drawn one way. The
  iPhone, iPad and Apple TV apps use Apple's own symbols; the web, Android and the Samsung and
  LG TV apps share one set.
- Characters typed where a picture belongs, such as ✕, ✓, ★, the arrows and "Ch −" and
  "Ch +", are real pictures now. A rating is the gold star and the number, read aloud as
  "Rated 7.8 of 10".
- A button that is only a picture shows its name: on hover and keyboard focus on the web, on a
  long press or under a mouse on Android, under the pointer on iPad, and under focus or LG's
  pointer on the TVs. Screen readers read it everywhere.
- Live, Recording, New and Watched are one mark each, the same on every app. Live and Recording
  are the word on red, with Live in sentence case rather than LIVE. New is the gold badge, and
  Watched the tick in a circle.
- A menu has a picture on every row or on none. The web's account menu and title pages' More
  menus, every card's long-press menu on Android phones and tablets, and Apple TV's menus in
  the guide gain theirs. The TV apps' Settings and More panels stay words.
- On Android TV and the Samsung and LG TV apps, remote keys are drawn the way the remote prints
  them, in one style, in place of typed arrows and several kinds of key box. The on-screen
  keyboards' Delete, Capitals and Space keys are pictures, read by name.
- The Cast receiver marks Live and New as the apps do, and shows the warning picture when a cast
  fails. It loads from cast.watchmy.media rather than from your server, so it changes for every
  server once that is updated.

**Words**

- A recording still being made offers Go live, as Live TV does, in place of Go to now.
- Start over and Play from start are From the start on every app, with its picture.
- Changing channel in Live TV's players and on the cast remotes uses chevrons named Channel down
  and Channel up.
- On Android, Retry, Check again, Try now and Tune again are Try again, Mark as watched is Mark
  watched, and Go to film and More info are Go to movie. On iPhone and iPad, Try TV again is Try
  again.
- On iPad and Apple TV, Full guide is Guide. Apple TV's Live TV asks to Stop rather than Stop
  watching, as its film player does.

**Fixes**

- With subtitles on, the first play of an episode no longer buffers and drops in quality while
  the server reads the whole file for its subtitles. They start at once, read from the part of
  the file being played. On a busy server that whole-file read took over 90 s, was stopped and
  began again; it now carries on to the end, and replaces the parts read when it is done.
- Five buttons on the web had no name a screen reader could read: closing Library status, the
  folder picker and Fix match, the folder picker's Up, and the Live TV player's Guide at phone
  width. AirPlay had none in the iPhone and iPad film player. Each now has one.
- On LG TVs, a screen reader said "Back Back" for the Back key; it says Back once.
- On a narrow Android phone, a row of two or three buttons keeps its words whole, and drops
  their pictures first.
- On Android tablets, a genre's check box and its word are one control, so choosing the word
  ticks it.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.6.3. The Mac and Windows apps of 2.6.2 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.6.3 once the App Store approves
  them, and the Samsung and LG TV apps' 2.6.3 follows their earlier versions through Samsung's
  and LG's reviews.
- The 2.6.3 apps work with older servers, and older apps with a 2.6.3 server, as before.
- The pictures were tested in browsers, Android emulators, iPhone and Apple TV simulators and
  the LG app's preview, against test servers with made-up libraries. They haven't yet been tried
  on real phones, tablets or TVs, with a screen reader, on a Chromecast, or under an iPad's
  pointer.
- The subtitle change was tested on test videos and timed on a real server's USB disk, where
  reading a minute of subtitles took under 0.4 s. It hasn't yet been tried on a TV.

## 2.6.2

The web app plays again when it is opened at a plain http:// address on your network, such as
http://192.168.1.20:27587. This release changes the web app the server serves, and nothing in
the server's own workings or in the phone, tablet and TV apps.

2.6.2 is 2.6.1 with its Mac download fixed: the step that packs the Mac app failed on GitHub's
Mac machines, so 2.6.1 was never offered on the site or in Check for updates. Nothing else
differs from 2.6.1.

- This release doesn't change the server's database, so going back to 2.6.0 needs no backup.

**Fixes**

- Opening the web app at a LAN address over http:// and pressing play showed "crypto.randomUUID
  is not a function", and nothing played; tuning a Live TV channel failed the same way. Browsers
  offer that function only to HTTPS pages and to localhost, and the web app used it to make the
  ID each browser plays under. It now makes the ID in a way that works at any address. The web
  app at an HTTPS address or at localhost wasn't affected.
- Set up recordings in Settings › Live TV offers every folder of a TV Shows or Movies library,
  not only its first, so a recordings folder added to a library with Add a folder can be chosen.
  On Unraid, the TV library's first folder is the template's read-only /tv, so /recordings
  couldn't be chosen; the template now says to add /recordings as a TV folder first. With
  several TV folders, none is chosen to start with.
- Settings › Security lists everything that asks for the password again away from home. It had
  left out a library's folders, someone's limits and the titles allowed or hidden for them, and
  removing someone's passkeys.
- First-run setup's last step points at Library status in the account menu, not a ⟳ button the
  app bar no longer has.
- A recording that clashes with another, when neither can give way, says it is shown at the top
  of Recordings and under Scheduled, rather than under a Won't record section the page doesn't
  have.
- Settings › Users says people can download to watch offline in the iPhone and iPad app as well
  as the Android app.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.6.2. The Mac and Windows apps of 2.6.0 offer the update under
  Check for updates.
- The phone, tablet and TV apps change only their version number, and 2.6.0's work with a 2.6.2
  server as they did with 2.6.0.
- From this release, each release on GitHub also carries the Samsung and LG TV apps and the
  Android APK to install yourself; [docs/apps.md](https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/apps.md) says how.
- The fix was tested by playing a movie in a browser without crypto.randomUUID, as at an http://
  LAN address. It hasn't been tried on an Android phone, or with Live TV on a real tuner.

## 2.6.1

The web app plays again when it is opened at a plain http:// address on your network, such as
http://192.168.1.20:27587. This release changes the web app the server serves, and nothing in
the server's own workings or in the phone, tablet and TV apps.

- This release doesn't change the server's database, so going back to 2.6.0 needs no backup.

**Fixes**

- Opening the web app at a LAN address over http:// and pressing play showed "crypto.randomUUID
  is not a function", and nothing played; tuning a Live TV channel failed the same way. Browsers
  offer that function only to HTTPS pages and to localhost, and the web app used it to make the
  ID each browser plays under. It now makes the ID in a way that works at any address. The web
  app at an HTTPS address or at localhost wasn't affected.
- Set up recordings in Settings › Live TV offers every folder of a TV Shows or Movies library,
  not only its first, so a recordings folder added to a library with Add a folder can be chosen.
  On Unraid, the TV library's first folder is the template's read-only /tv, so /recordings
  couldn't be chosen; the template now says to add /recordings as a TV folder first. With
  several TV folders, none is chosen to start with.
- Settings › Security lists everything that asks for the password again away from home. It had
  left out a library's folders, someone's limits and the titles allowed or hidden for them, and
  removing someone's passkeys.
- First-run setup's last step points at Library status in the account menu, not a ⟳ button the
  app bar no longer has.
- A recording that clashes with another, when neither can give way, says it is shown at the top
  of Recordings and under Scheduled, rather than under a Won't record section the page doesn't
  have.
- Settings › Users says people can download to watch offline in the iPhone and iPad app as well
  as the Android app.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.6.1. The Mac and Windows apps of 2.6.0 offer the update under
  Check for updates.
- The phone, tablet and TV apps change only their version number, and 2.6.0's work with a 2.6.1
  server as they did with 2.6.0.
- From this release, each release on GitHub also carries the Samsung and LG TV apps and the
  Android APK to install yourself; [docs/apps.md](https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/apps.md) says how.
- The fix was tested by playing a movie in a browser without crypto.randomUUID, as at an http://
  LAN address. It hasn't been tried on an Android phone, or with Live TV on a real tuner.

## 2.6.0

Choose what each person can watch: an admin can limit a member by folder, quality, rating and
title, and a title outside someone's limits is absent for them on every app. Settings has a
search field on the web, on Android phones and tablets, and on iPhone and iPad. A weak antenna
channel now says it has no signal.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.5.1 afterwards needs that backup.

**What each person can watch**

- An admin can limit what a member watches, on the member's page in Settings › Users in the web
  app. Limits have four parts: the folders they can watch from, the highest quality they can
  play (4K, 1080p, 720p or SD), the ratings they can watch (Little kids, Older kids, Teens, or a
  highest movie and show rating chosen apart), and movies or shows always allowed or always
  hidden by name. A name wins over the rating, never over the folders or the quality. Admins
  can't be limited.
- Choose what *name* can watch opens a guided setup: folders, quality, rating, titles, then a
  review that names what saving will stop. Nothing is saved before the review. Every step counts
  what the person could watch as you choose, and the rating step shows titles from your library
  on each side of the line. Afterwards each part has a screen of its own.
- Copy limits from… starts from someone else's, and Add a person asks what a new member can
  watch (everything, an age band, or the same as someone else), so their limits exist from the
  account's first moment. Live TV is a switch on the person's page, beside the household's own.
- A title outside someone's limits is absent for them everywhere, as if it weren't on the
  server: Home, rows, search, lists and watchlists, related titles, a cast member's page, links,
  history and activity. No lock is shown, and nothing in their apps says limits exist.
- Saving applies at once, on every device. A play of a title that became hidden stops with
  "This title isn't available any more.", its downloads are removed at the app's next sync, and
  it leaves Continue watching with its place kept in case it's allowed again. History and
  watched marks are kept.
- A file above someone's quality isn't offered to play, to pick as a version or to download, and
  the quality lists in every app stop at it: the player's, Settings' default quality and the
  download choices. A title that exists only above it is hidden, unless you choose to have such
  titles converted down as they play, which is the heaviest work the server does.
- Ratings are TMDB's US ones, and every episode follows its show. Titles with no rating
  (unmatched files, recordings, home videos) are shown unless you switch on hiding them. Someone
  with a rating limit isn't offered titles from outside the library to request.
- A folder added to the server later starts unticked for anyone with chosen folders. Their page
  and the Users list say there is a folder to decide.
- On the web, More › Who can watch this on a movie's or show's page lists every member, whether
  they can watch it and why, with a choice per person: follow their limits, always allow or
  always hide.
- See as *name*, on the person's page, opens the web app as they see it, with a bar across the
  top saying whose view it is. Playing and marking are off while it shows.
- Saving, removing limits and a title by name ask for your password away from home. When two
  admins save the same person's limits, the second is told to reload. Remove limits says what
  comes back, and keeps the account, history, progress and downloads.

**Search settings**

- Settings has a Search settings field at its top on the web, on Android phones and tablets,
  and on iPhone and iPad. Typing filters Settings to the groups and settings that match, with
  the typed letters marked. A setting is found by its name, the heading it sits under, or
  another word people use for it: "DVR" finds Live TV's recordings, "captions" the subtitle
  settings.
- Choosing a match opens its page at the setting, in the middle of the screen with a gold ring
  round it for two seconds. On a phone, Back returns to the matches with what you typed kept; on
  a tablet and the web the list stays beside the page.
- With a keyboard on the web, Down and Up move through the matches, Enter opens one and Escape
  clears the search. On iPad, ⌘F puts the cursor in the field and Return opens the first match.
- Search finds only what Settings shows that person on that server, so a member finds no server
  settings. In the Android, iPhone and iPad apps, an admin who types a server setting's name,
  such as "libraries", is offered Server settings, which opens the web app at that page.
- The TV apps' Settings have no search yet.

**Fixes**

- Tuning a weak antenna channel said "The tuner isn't answering" when the tuner had answered
  that there's no signal: an HDHomeRun says so about 10 seconds in, and the server stopped
  waiting after 8. It now waits up to 15 seconds for the tuner's first reply, so the no-signal
  screen shows, with another channel to try. A tuner that really isn't answering is reported
  after 15 seconds instead of 8.
- On LG TVs, Settings › About said "webOS 2" on a webOS 25 TV. It now shows the TV's own webOS
  version.
- On Samsung and LG TVs, a movie or show that has left the server says "This movie isn't here
  any more" with Back, rather than "Couldn't load this movie" with Try again. A play the server
  ends while the TV is still playing from its buffer now stops with the server's words.
- On iPhone, iPad and Apple TV, a play the server's admin stopped could show "Can't play this"
  with Try again over the stop's message. When a cast was stopped, the bar under the tabs on
  iPhone and iPad went on saying "Playing on TV"; it now says "Playback stopped".
- On Apple TV and the Samsung and LG TVs, focus stays beside a card that leaves the screen while
  it has focus, rather than jumping to the top of the screen or to nothing.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.6.0. The Mac and Windows apps of 2.5.1 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.6.0 once the App Store approves
  them, and the Samsung and LG TV apps' 2.6.0 follows their earlier versions through Samsung's
  and LG's reviews.
- Limits need the 2.6.0 server, and are set in the web app. The server keeps older apps to them
  too: a hidden title can't be opened or played from any app, and plays stay within the
  person's quality. The 2.6.0 apps add the rest: their quality lists stop at the limit, and a
  title leaves an open screen as soon as an admin saves.
- Search settings works with older servers, and the 2.6.0 apps work with older servers.
- Limits were tested against test servers with made-up libraries, in browsers, emulators and
  simulators. They haven't yet been tried on real phones, tablets or TVs, with a real library's
  ratings, with a screen reader, or with the password step away from home. A card's counts
  (episodes, versions) can still include files a person can't play inside a title they can see;
  no hidden title is named.
- The no-signal fix hasn't been tried with a real tuner, nor LG's About on a real LG TV.

## 2.5.1

A library can hold more than one folder: Movies lists every movie folder and TV Shows every TV
folder, and a film or a show with files on two drives is one title. A server that has more than
one Movies or TV Shows library can put them together in Settings. An episode with two files now
offers both, on every app.

2.5.1 is 2.5.0 with its Mac download fixed: the step that packs the Mac app failed on GitHub's
Mac machines, so 2.5.0 was never offered on the site or in Check for updates. Nothing else
differs from 2.5.0.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.4.0 afterwards needs that backup.

**Several folders in a library**

- Add a folder to Movies or TV Shows with Add a folder in Settings › Libraries, or with Add
  another folder in first-run setup. Each folder is read on its own, so a show's folder is still
  the top-level folder in it. A film or a show with files in two folders is one title, with its
  versions to choose from, and a show with seasons on two drives is one show.
- Before, a second folder had to be a second library, and every app's Movies and TV Shows opened
  only the first library of its type: the others were reached only from Home and search.
  Settings › Libraries now says so, lists every folder under its library, and offers to put that
  type's folders in one library.
- Move a folder by dragging it onto another library, or with Move to… on the folder. A review
  says what will change before anything moves: titles both libraries have become one, with the
  files of both; each person keeps the watched mark or place that is further along; history,
  reported problems and downloads follow; and a library left empty goes, with the rows people arranged on
  its page. Moving a folder to a library of the other type reads its files again as that type.
  Away from home it asks for your password.
- Once the folders are together, every app lists everything under Movies and TV Shows. No app
  update is needed.
- A library's page lists its folders. Remove one there, after it says what goes; the files on
  disk are not touched.
- One folder that can't be reached, such as a drive that isn't mounted, fails on its own: its
  files stay as they were and its error shows on that folder, while the library's other folders
  are scanned.
- Radarr and Sonarr, recordings and the Plex import work with every folder of a library.

**Choosing a version**

- An episode with more than one file offers each, as a movie does: the Version choice on the
  web, a Versions list on Android phones and tablets, iPhone and iPad, and Choose a version
  under More in the Samsung and LG TV app. Play and Resume play the version you choose, or else
  the one your place is in. Android TV and Apple TV already offered them; Android TV's Play now
  resumes on the version your place is in.
- On the web, a movie's version, sound, subtitles and File details are now the version Resume
  plays. Two versions with the same picture are told apart: by number, and for admins by the
  folder each is in.

**Fixes**

- On the web, an unmatched file's card, a library's unmatched row and a library's Browse button
  opened the first library of its type rather than their own.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app and the Windows
  app are 2.5.1. The Mac and Windows apps of 2.4.0 offer the update under Check for updates.
- The Android, iPhone, iPad, Apple TV, Samsung and LG apps are 2.5.0, the same code: nothing in
  them changed for 2.5.1. The iPhone, iPad and Apple TV apps follow the App Store's review, and the
  Samsung TV app follows its earlier versions through Samsung's.
- Several folders in a library need the 2.5.1 server; the apps need no update to list them.
  Choosing an episode's version works with older servers.
- A library of several folders hasn't yet been tried on a real library, with a drive that's
  really unmounted, on Windows, or with Radarr, Sonarr and Plex. The new Settings screens haven't
  been tried with a screen reader or the keyboard alone, and no app's episode versions have been
  seen on a screen, only in tests.

## 2.5.0

A library can hold more than one folder: Movies lists every movie folder and TV Shows every TV
folder, and a film or a show with files on two drives is one title. A server that has more than
one Movies or TV Shows library can put them together in Settings. An episode with two files now
offers both, on every app.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.4.0 afterwards needs that backup.

**Several folders in a library**

- Add a folder to Movies or TV Shows with Add a folder in Settings › Libraries, or with Add
  another folder in first-run setup. Each folder is read on its own, so a show's folder is still
  the top-level folder in it. A film or a show with files in two folders is one title, with its
  versions to choose from, and a show with seasons on two drives is one show.
- Before, a second folder had to be a second library, and every app's Movies and TV Shows opened
  only the first library of its type: the others were reached only from Home and search.
  Settings › Libraries now says so, lists every folder under its library, and offers to put that
  type's folders in one library.
- Move a folder by dragging it onto another library, or with Move to… on the folder. A review
  says what will change before anything moves: titles both libraries have become one, with the
  files of both; each person keeps the watched mark or place that is further along; history,
  reported problems and downloads follow; and a library left empty goes, with the rows people arranged on
  its page. Moving a folder to a library of the other type reads its files again as that type.
  Away from home it asks for your password.
- Once the folders are together, every app lists everything under Movies and TV Shows. No app
  update is needed.
- A library's page lists its folders. Remove one there, after it says what goes; the files on
  disk are not touched.
- One folder that can't be reached, such as a drive that isn't mounted, fails on its own: its
  files stay as they were and its error shows on that folder, while the library's other folders
  are scanned.
- Radarr and Sonarr, recordings and the Plex import work with every folder of a library.

**Choosing a version**

- An episode with more than one file offers each, as a movie does: the Version choice on the
  web, a Versions list on Android phones and tablets, iPhone and iPad, and Choose a version
  under More in the Samsung and LG TV app. Play and Resume play the version you choose, or else
  the one your place is in. Android TV and Apple TV already offered them; Android TV's Play now
  resumes on the version your place is in.
- On the web, a movie's version, sound, subtitles and File details are now the version Resume
  plays. Two versions with the same picture are told apart: by number, and for admins by the
  folder each is in.

**Fixes**

- On the web, an unmatched file's card, a library's unmatched row and a library's Browse button
  opened the first library of its type rather than their own.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.5.0. The Mac and Windows apps of 2.4.0 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.5.0 once the App Store approves
  them, and the Samsung TV app's 2.5.0 follows its earlier versions through Samsung's review.
- Several folders in a library need the 2.5.0 server; the apps need no update to list them.
  Choosing an episode's version works with older servers.
- A library of several folders hasn't yet been tried on a real library, with a drive that's
  really unmounted, on Windows, or with Radarr, Sonarr and Plex. The new Settings screens haven't
  been tried with a screen reader or the keyboard alone, and no app's episode versions have been
  seen on a screen, only in tests.

## 2.4.0

Sign in with a passkey, on the web and from the phone and tablet apps, and choose Google
reCAPTCHA beside Cloudflare Turnstile for sign-in protection. The TV apps' Home shows More to
watch under the title you were watching. Sign-in protection's limits are harder to get around.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.3.0 afterwards needs that backup.

**Passkeys**

- Sign in with a passkey on the web: the sign-in page offers the passkeys your browser or
  password manager has for the server, in the name field's list and with Sign in with a
  passkey. Passkeys work when the server is opened at an `https://` address by name, or at
  `localhost` on the server's own machine; not at an IP address or over plain `http`.
- Add, rename and remove your passkeys in Settings › Account & devices, up to 10 each. Adding
  one asks for your password or an existing passkey first. A passkey works only at the address
  it was made at, port included.
- A passkey can stand in for the password when it's asked again away from home, and in Change
  password, for a password you've forgotten.
- Admins see how many passkeys each person has and can remove them. Reset password removes them
  too, unless the box is unticked.
- On Android phones and tablets, iPhone and iPad, Sign in with a passkey opens the server's own
  sign-in page, where your passkey works: approve the device there and the app signs itself in.
  If you signed in on that page to do it, it signs out again once the app is signed in, so a
  shared tablet doesn't stay signed in as you. The TVs keep signing in with their code.
- Owners can turn passkeys off with `auth.passkeys.disabled` in the config. Signing in, adding
  and confirming with one are then refused; saved passkeys are kept for when they're back on.

**Sign-in protection**

- Choose Cloudflare Turnstile or Google reCAPTCHA's "I'm not a robot" checkbox in Settings ›
  Security, one at a time. Settings counts reCAPTCHA's free 10,000 checks a month. Past them,
  password sign-in is refused until the month turns, while passkeys and devices already signed
  in keep working.
- A client can no longer get around the limits on failed sign-ins by naming another address in
  its own forwarding headers, and tokens that aren't real tokens no longer reach the check's
  company. Each client gets 20 failed checks a day. Once the month's reCAPTCHA checks pass
  8,000, at most 10 failed ones an hour go to Google, after which people signing in from away
  wait for the hour to end. People at home are never held.
- The lock on an account after 50 wrong passwords in an hour no longer refuses its owner at
  home.
- A web page on another site can no longer use up the pairing codes your TVs ask for.
- The server no longer starts with sign-in protection off when it can't read the check's saved
  keys: it tries for 30 seconds, then stops and says why. It also warns at start-up about keys
  in the config file that don't look like that check's.

**More to watch on the TVs**

- Android TV, Apple TV and the Samsung and LG TV app show More to watch under Home's large card:
  one title from each of Home's rows, up to eight, each with its row's name and a line about it
  ("2 new episodes · added today", "S02 E04 · 12 min left · ends 8:24 PM"). The three pick the
  same titles from the same Home, and a card stays where it is while you look.
- With several servers, a row this server has nothing in, such as Continue watching when
  nothing is in progress here, now fills with the other servers' titles on Android, iPhone,
  iPad and the TVs. That needs the 2.4.0 server.

**Fixes**

- On iPhone and iPad, signing out now also clears the in-app browser's sign-in to the server's
  page. A server with sign-in protection already signed these apps in through that page.
- On iPad, resizing the window during sign-in with a code, and on iPhone Duo folding it, no
  longer closes the server's page and starts a new code.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.4.0. The Mac and Windows apps of 2.3.0 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.4.0 once the App Store approves
  them, and the Samsung TV app's 2.4.0 follows its earlier versions through Samsung's review.
- The 2.4.0 apps work with older servers, without passkeys there. More to watch needs no newer
  server.
- Passkeys were tested with software authenticators, and in emulators and simulators against
  test servers. They haven't yet been tried in a real browser with a real password manager, in
  Safari or Firefox, on real phones or at a real `https://` name. reCAPTCHA hasn't been tried
  with a real Google key.

## 2.3.0

Dialogue people can hear and subtitles people can read, in every app: Boost dialogue and Reduce
loud sounds, subtitles moved earlier or later for a track that's out of step, and a subtitle
size that follows each person. An app for LG TVs is built from the Samsung TV app's code.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.2.0 afterwards needs that backup.

**Dialogue and loud sounds**

- Boost dialogue makes voices clearer over music and effects, and Reduce loud sounds brings loud
  scenes closer to the level of speech, for watching quietly. Each is Off, Medium or High, in
  Settings › Audio & subtitles and in the player's Audio & subtitles, on the web, Android phones,
  tablets and TVs, iPhone, iPad, Apple TV and the Samsung TV app. They're each person's, the same
  on all their devices, and they apply on Cast and Live TV too.
- The server applies them as it converts the sound, so they sound the same in every app. While
  either is on, a person's sound is converted even when it could have been copied: the picture
  is still copied where it can be and surround stays surround (Dolby Digital Plus 5.1 where the
  device takes it), while lossless sound, Dolby Atmos and passthrough to a receiver come back
  once both are Off. Downloads keep the film's own sound.
- Changing one while watching picks up at the same moment. Activity names them on each play
  ("dialogue boosted (high)").
- Apps released before 2.3.0 get a person's settings too once they've chosen them in a 2.3.0 app,
  since the server applies them.

**Subtitles**

- Subtitle timing, in the player's Audio & subtitles: Earlier and Later in tenths of a second,
  for a track whose subtitles come too soon or too late. It's saved for that track of that file,
  so the person's other devices play it in step, and Reset puts it back. An admin can also save
  a track's timing for everyone who plays the file; anyone's own timing still wins for them.
- Subtitle size: Smaller, Normal, Larger or Largest, in Settings › Audio & subtitles with a
  preview, the same on all the person's devices. On iPhone, iPad, Apple TV and Android phones,
  Normal follows the device's own caption size. On Android TV and in the Samsung TV app, Subtitle
  size moves from Playback › On this TV: a TV that had its own size gives it to the person once,
  unless they've already chosen one.
- The web app and the Cast receiver now draw text subtitles themselves, sized against the
  picture. Subtitles with their own styles keep their size and take the timing; subtitles
  burned into the picture keep their size, and a change of timing starts the play again where it
  was. Safari's own full screen on an iPhone and picture in picture show the browser's subtitles,
  without the size or timing.
- Casting from the web, Android, iPhone or iPad offers the same sound settings and subtitle
  timing for what's playing on the TV.

**LG TVs**

- The Samsung TV app is now one TV app with a half for each make of TV, and the LG half is new:
  the TV's video player through hls.js, the Magic Remote's pointer, Back at Home handed to webOS,
  and a Go to channel button in place of number keys. It installs on an LG TV in Developer Mode;
  it isn't in LG's Content Store and hasn't yet been tried on an LG TV.

**Fixes**

- On iPhone and iPad with several servers, the line over Movies and TV Shows says the same count
  as the bar, every server's titles included.
- On iPad, Settings' About row fits on one line.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.3.0. The Mac and Windows apps of 2.2.0 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.3.0 once the App Store approves
  them, and the Samsung TV app's 2.3.0 follows its earlier versions through Samsung's review.
- The 2.3.0 apps work with older servers, without the sound settings, subtitle timing or a
  person's subtitle size; there the TVs keep their own size.
- The sound settings were measured on test material and tried in browsers, emulators and
  simulators against test servers. They have not yet been tried on a real TV or phone, or tuned
  by ear on real films.

## 2.2.0

The web app and the Android TV, Apple TV and Samsung TV apps are redrawn to lead with what a
viewer wants to know: what a title is, how long it runs, where they were and when it would end.
File and stream detail is one step away. The cast on a title's page opens each person's movies
and shows. An app signed in to several servers shows a title they share as one card, and plays
whichever copy is furthest along. The TV players also get going again when they stick.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.1.0 afterwards needs that backup.
- After the update, the server fetches each title's cast and crew from TMDB again in the
  background, about 40 minutes for 4,000 titles, and only with a TMDB key. Until a title's turn
  comes, its cast shows as before and doesn't open anyone.

**People**

- On the web, on Apple TV, iPhone and iPad, on Android TV and in the Samsung TV app, a cast
  member on a movie's or show's page opens their page: their picture, how many of their titles
  the library has, then those movies and shows, newest first, with the part they play.
- The web app's movie pages add the crew: "Directed by … · Written by …". iPhone and iPad list
  the crew with the cast under Cast and crew.

**Several servers**

- The iPhone, iPad, Apple TV, Android and Samsung TV apps match titles across the servers
  they're signed in to. Search, Continue watching, Recently added, Recently aired, Recently
  released, Movies and TV Shows show a title once, saying "On Living room and Cabin" or the one
  server that has it.
- A title's page says "Also on Cabin", Resume starts from the latest place on any server, and
  Play can use another server's copy. That copy plays from its own server without switching, and
  its progress is kept there.
- Finding a title's copies needs the other servers on 2.2.0. A server that doesn't answer within
  four seconds is left out.

**The web app and the TV apps**

- Continue watching leads Home: the title you're likeliest to resume is drawn large, with time
  left and when it would end ("29 min left · ends 8:41 PM").
- Remove from Continue watching, on the web, Android TV, Apple TV and the Samsung TV app, takes a
  title off the row and keeps the place. Playing it again brings it back.
- 4K, HDR and surround are said once, in words, on a movie's page ("In 4K with Dolby Vision and
  7.1 sound"), and no longer on cards. The tags and codecs are under File details.
- Movies and TV Shows say what's left ("214 movies · 37 you haven't watched"), and show cards say
  where you are: "2 new episodes", "6 left to watch", "3 left · next Thursday". Filters combine,
  with In progress, Following and the content rating, and each library remembers its sort and
  filters on each browser or TV.
- Recordings lead with what's ready to watch, then what's coming up, with a clash and its fix
  first, then series. Recorded episodes say New, watched or the time left, a repeat that won't
  record says when it airs again, and storage is said in hours of room left.
- The Live TV guide opens on Favourites when there are some. Recording and Live marks are red,
  and only they are. Delete is last in More, in plain words, and asks first.
- Home's Recently added, Recently released and Recently aired rows put the newest first across
  all the libraries of a kind, not one library after another.

**The web app**

- The bar has Home, Movies, TV Shows, Live TV and, for admins, Activity. Settings, Library status
  and Sign out are in the account menu, and at phone width the sections move to the foot of the
  window. `/` goes to search from anywhere.
- Home adds a strip of what's happening on the server (a recording under way, a clash in the
  next day, a request that arrived), and On now where the person put that row. A mouse resting
  on a poster shows its facts, Play, Watchlist and Mark watched.
- Movies and TV Shows have Overview, All, Genres and, for films that have them, Collections. A
  collection shows the films the library has, then the ones it lacks, with Request. Views are a
  grid or a list, with an A–Z strip and a poster size.
- A movie's page picks the version, sound and subtitles before playing. A show's page leads with
  the episode to watch next and its season tabs say how much is watched.
- A show remembers the sound and subtitles picked while watching it, and its next episode starts
  with the same choices. Forget sound and subtitles is in the show's More. Hide spoilers, beside
  Show missing, hides the synopses of episodes not yet watched, and follows the person to every
  browser.
- Search puts a best match first, with Resume or Play, then movies, shows, episodes and what's
  on live TV, and sets apart what the library lacks.
- The player shows the title, 10-second skips, the time left and the end time, marks the intro
  and credits, and puts audio and subtitles in one panel. Playback info says in a sentence how
  the stream plays here. Space or K, the arrows, M and F work from the keyboard.
- Activity says what's playing in words, groups History by day and adds "Why it was converted"
  to Stats. Library files can be searched and lists the files that can't be read.

**The TV apps**

- Android TV, Apple TV and the Samsung TV app are redrawn to read from three metres: larger
  text, one focus look, and nothing outside the TV's safe area. Apple TV uses tvOS's own sizes
  and focus.
- A movie's page has Resume or Play, Trailer, Watchlist and More, with the version, audio and
  subtitles, Mark watched and File details under More. The cast is a row of people below.
- The player shows the title, the time left and the end time, with audio and subtitles in one
  panel and Quality in another, kept as this TV's choice.
- In the guide, OK on a later programme offers Record, Record every new episode and Remind me.
- In the Samsung TV app, Return at Home asks Leave WatchMyMedia? with Stay chosen, and sign-in
  opens on Use a password instead, so a habitual OK can't throw away a code someone is typing.

**Fixes**

- On Android TV, a few quick rewinds could leave the player spinning until the viewer left the
  title, with E-AC-3 or AC-3 passed through to the TV. The Android app moves to Media3
  1.12.0-beta01, which has the fix.
- On Android TV and in the Samsung TV app, quick presses of the seek keys now add up to one
  seek, sent once the remote is quiet. Three quick presses back no longer restart the server's
  conversion three times.
- A player that stands still with nothing loading and no error is got going: a seek where it is,
  then the stream loaded again, then "Playback stopped and didn't start again." with Play to try
  once more. This is in the Android, iPhone, iPad, Apple TV and Samsung TV apps.
- On Apple TV, skipping or scrubbing as a play started partway in could leave it buffering for
  good. It now plays from where the viewer went.

**Versions**

- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.2.0. The Mac and Windows apps of 2.1.0 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.2.0 once the App Store approves
  them, and the Samsung TV app's 2.2.0 follows its earlier versions through Samsung's review.
- Apps released before 2.2.0 work with a 2.2.0 server. The 2.2.0 apps work with older servers,
  without people, Remove from Continue watching, the new counts and filters, or one card across
  servers.
- The redesigns have been tried in browsers, in Android and Apple emulators and simulators and
  in the Samsung TV app's preview, against test servers. They have not yet been tried on a real
  TV with its remote, on a phone, or with a screen reader.

## 2.1.0

Everyone can keep the movies and shows they mean to watch on watchlists of their own, in the web
app and in every phone, tablet and TV app, and each watchlist is a row on Home, Movies and TV.
The web app also points people at the phone, tablet and TV apps.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 2.0.1 afterwards needs that backup.
- A Watchlist button on every movie's and show's page saves the title, beside Trailer on a movie
  and beside Notify me on a show. The first save makes a watchlist called Watchlist. With one
  watchlist, the button saves and removes in one press, and on the web, phones and tablets a
  message says so with Undo. With two or more, it opens Save to watchlist, with a check for each
  watchlist and New watchlist. The button says which watchlist holds the title: On Watchlist,
  On Halloween, or On 2 watchlists.
- Titles the library doesn't have can be saved too, from other lists' pages and from Search's
  Not in your library results. Saving never requests a title.
- On phones and tablets, a card's long press offers Add to Watchlist, Remove from Watchlist or
  Save to watchlist. On Android TV and the Samsung TV app, holding OK on a card opens a menu
  with that item and Mark watched, where holding OK used to mark a movie watched at once. On a
  server without watchlists it still does. Apple TV puts the item first in a card's menu.
- Each watchlist is a row: on Home with movies and shows, after New from shows you follow or
  else after Continue watching; first on each Movies screen with its movies, and first on each
  TV screen with its shows. The newest saves come first, and a title that reached the library
  after it was saved moves to the front. Home leaves out what its Continue watching row already
  shows. Under the row, "9 of 12 in your library" says when some titles are still missing.
- Watchlists, in the web's account menu and under Servers in the apps, lists a person's
  watchlists. A watchlist's page can show its movies or its shows alone, sorts by date added,
  title or release year, and has Remove, Rename and Delete. See all at the end of a watchlist's
  row on Movies or TV opens its page on that kind of title.
- A watchlist takes a title off once you finish it after saving it: a movie when you've watched
  it, a show when every episode the library has is watched. Remove titles once watched, on the
  watchlist's page, turns that off. Watching on any app, Mark watched, offline plays and imports
  all count.
- No one else sees a person's watchlists, admins included. Each person can have up to 25, with
  up to 500 titles each, and they don't count towards the limit on lists.
- The phone, tablet and TV apps released before 2.1.0 show a watchlist's row and page as a list.
  The 2.1.0 apps work with older servers, without watchlists.
- The web app has a Get the app button after Search on computers, with the App Store and Google
  Play. On an Android phone or tablet, and in Chrome, Firefox or Edge on an iPhone or iPad, a
  strip above the bar offers the app until Not now or Get hides it. Safari on an iPhone or iPad
  shows Apple's own banner. Neither shows in the players, during sign-in or in a Settings task.
- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 2.1.0. The Mac and Windows apps of 2.0.1 offer the update under
  Check for updates. The iPhone, iPad and Apple TV apps are 2.1.0 once the App Store approves
  them, and the Samsung TV app's 2.1.0 follows its earlier versions through Samsung's review.
- Watchlists have been tried in the web app, on Android, iPhone, iPad and Apple TV emulators
  and simulators, and in the Samsung TV app's preview, against test servers. They have not yet
  been tried on a real TV or a phone, or with a screen reader.

## 2.0.1

Importing from Plex now marks the episodes people watched there, not only the movies. This
release changes only the server and the web app.

- This release doesn't change the server's database, so going back to 2.0.0 needs no backup.
- An import from Plex marked no episodes at all. Check what will change left every watched
  episode alone, saying "Plex uses different or unconfirmed episode numbers", because the server
  looked for each show's episode order under a name Plex doesn't use and never read the order
  its library sets. It now reads the show's order, or else its library's.
- Episodes in a show that Plex numbers in TMDB's aired order are marked by season and episode,
  as before. Episodes numbered in TheTVDB's aired order are marked when the date Plex says they
  aired is the date here. TheTVDB's order mostly agrees with TMDB's, but daily shows, anime and
  some reality shows are numbered differently. When the dates differ, the episode is left alone,
  and Check what will change says its air date doesn't match. DVD and absolute orders are still
  left alone.
- If you checked or imported from Plex before, run Check what will change again in
  Settings › Plex, then import. The earlier imports marked only movies.

## 2.0.0

The phone, tablet and TV apps stay signed in to several servers at once, switch between them
without a password and search all of them together. Search everywhere lists the best matches
first and finds titles however they are typed. From this release the iPhone, iPad and Apple TV
apps carry the server's version number.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 1.8.0 afterwards needs that backup.
- Search lists the best matches first, in the web app and every other app: the title that is
  what you typed, then titles that start with it, then titles where a word starts with it, then
  titles with it anywhere. Before, results came in alphabetical order, so "star" listed the
  first 20 titles with those letters anywhere in them and could leave out a film called Star.
- Search no longer minds accents, punctuation or the order of the words. "amelie" finds Amélie,
  "spiderman" and "spider man" find Spider-Man, and "wall e" finds WALL·E. Words can be left
  out, and a year after them finds the title from that year ("dune 2021"). Everything the old
  search found is still found.
- Search is quicker on a large library. The server finds titles through an index instead of
  reading the whole library for each search: with 40,000 titles a one-word search takes about
  2 ms where it took 34, and ten searches at once take 0.14 s where they took half a second.
  The index adds about 7 MB to a database of that size.
- The Android app (phones, tablets and Android TV) and the iPhone, iPad and Apple TV apps stay
  signed in to as many as 12 servers. The account button, or the last tab on Apple TV, opens
  Servers: the servers this device is signed in to, Add a server and Manage servers. Choosing
  one switches to it at once, with no password, and says "Now on" with its name. A server that
  doesn't answer leaves the app where it was, with Try again. Before, changing servers meant
  signing in again each time.
- Search in those apps asks every server the device is signed in to. The results of the server
  in use come first, and each other server's follow with its name on them. Opening one switches
  to its server and shows the title there. A server that takes longer than four seconds is
  named in a line with Try again, and nothing already on screen moves.
- Settings lists the servers, under Account & devices › Servers on Android and under Server on
  iPhone, iPad and Apple TV. A server's page shows its address, its version and who is signed
  in, with Switch to this server and Remove this server. Removing a server signs this device
  out of it and deletes its downloads from the device. Signing out of the server in use moves
  to the one used most recently rather than to the sign-in screen.
- A server's sign-in goes only to that server. The address an app keeps for a server is where
  it last saw it, and on another network that address can be someone else's machine. So before
  an app sends the sign-in of a server that isn't the one in use, for a search, a download's
  report or a sign-out, it asks the address which server it is, and sends nothing unless the
  server it remembers answers.
- On phones and tablets, Downloads says what the device holds from the other servers, and a
  link or a notification for another server switches to it before it opens. New-episode
  notifications keep their place for each server.
- Removing a server that wasn't the one in use now deletes its downloads from the phone or
  tablet. Before, they stayed on the device.
- Several servers asks nothing new of a server, so the servers the apps worked with before can
  be among them.
- Matching a file to its title waits when the database is busy, for up to a minute, rather
  than giving the file up. Before, such a file could end in Unmatched as "TMDB did not answer:
  database is locked" and wasn't tried again until the next day or a rematch. A file whose
  match still can't be saved stays waiting and is matched on the next run, and Unmatched says
  the database was busy.
- The Samsung TV app gets several servers too, in its 2.0.0 update. That update follows the
  app's first version, which is still in Samsung's review.
- On Android TV, Right from the end of any row of Search's keyboard moves to the results.
  Before, only the keyboard's bottom row could reach them.
- On Android TV, Search's key hints stay under the keyboard rather than running under the
  results. The line under a Live TV result that says what OK does is no longer cut off at the
  foot of the screen, and it goes when focus leaves the row.
- On Android TV, TalkBack is told which Live TV result and which cell of the Live TV guide has
  focus. Before, neither ever said it had focus.
- The iPhone, iPad and Apple TV apps are 2.0.0, the server's own version. Until now their App
  Store version ran ahead of the server's: 1.8.0's apps were 1.11.0.
- On Unraid, WatchMyMedia is in Community Applications: search for it in the Apps tab.

## 1.8.0

The server gets ready for WatchMyMedia's Samsung TV app, signs app requests in by their own token
alone, and the web's Search now stops saying it failed.

- This release doesn't change the server's database, so going back to 1.7.0 needs no backup.
- The Samsung TV app, coming through Samsung's store, runs from the TV's own storage rather than
  from the server's address. The server now lets such an app link by code and use the server
  with its device token, and answers its pages without opening the server to other websites.
  The Samsung app needs this release or newer.
- A request that carries an app's device token is now signed in by that token alone. Before, a
  browser's sign-in cookie sent beside it took over, and a token the server didn't know fell
  back to the cookie's account.
- On a show's page, Search now for missing episodes no longer says it failed when Sonarr took
  the search.

## 1.7.0

Films keep their surround and lossless sound when the server has to convert it, Android TV plays
trailers inside the app, and both TV apps show where a row starts. The server also comes as a
package for Debian, Ubuntu and Fedora.

- This release doesn't change the server's database, so going back to 1.6.1 needs no backup.
- When the server converts a film's audio, it no longer turns every track into AAC at 192 kbps.
  A lossless track (TrueHD, DTS-HD MA, PCM, FLAC or ALAC) becomes FLAC when the picture is sent
  as it is, at Original quality or Automatic's top, and not for a download. A surround track
  becomes Dolby Digital Plus 5.1 at 640 kbps for a device that takes it, when the quality
  allows 4 Mbps or more. Anything else is AAC: 192 kbps for stereo, 64 kbps a channel above
  that. Activity names the format the audio is sent in.
- PCM audio is sent as it is only when a Matroska file plays directly. In any other file the
  server converts it, to FLAC where the device takes it, since the players can't read PCM there.
- Live TV keeps the broadcast's sound when the server converts only the picture (MPEG-2 and
  interlaced channels), for an app that takes that sound. When it converts the sound too, it
  keeps up to 5.1 for the Android, iPhone, iPad and Apple TV apps. The web app and Cast stay in
  stereo for now.
- iPhone and iPad now play 5.1 films directly and mix them down themselves, rather than having
  the server convert them to stereo. Over AirPlay to a 7.1 receiver they ask for eight
  channels. Downloads and Live TV keep 5.1 too. Apple TV's sound is unchanged.
- An Android TV on a soundbar that takes Dolby but only two channels of PCM now gets Dolby
  Digital Plus 5.1 where it used to get audio it played in stereo. The Android app also plays
  PCM in Matroska files directly. Both need a 1.7.0 server.
- The Cast receiver now asks for Dolby Digital Plus 5.1 rather than FLAC when the TV takes
  Dolby, since a TV plays FLAC in stereo. It has been live on cast.watchmy.media since
  2026-11-18 and takes effect with a 1.7.0 server.
- On Android TV, Trailer plays a YouTube trailer inside the app, full screen, instead of handing
  it to the YouTube app. Select pauses and plays, Left and Right jump 10 seconds, and Back goes
  back to the movie. While a trailer is paused, the screen shows its name and how far in it is.
  When a trailer can't play inside the app, Open in YouTube plays it there and comes back to the
  app at the end. A TV without a working web view hands trailers to YouTube as before.
- On Android phones and tablets, YouTube trailers show their picture again. They could play as
  sound over a black screen.
- On Android TV and Apple TV, a row keeps the card before the one you're on in view, and cards
  scrolled past fade at the edge, so a row's first card no longer looks like its seventh.
  Home's hint on a row's first card says what each arrow does.
- On Android TV, holding Left, or pressing it again quickly, stops at a row's first card with a
  small bump instead of running on into the menu. A single Left from the first card still opens
  the menu. On Apple TV, Left on a row's first card bumps the row.
- On Apple TV, Home answers the remote more quickly when you come down into it from the tabs.
- On an iPad with Live TV, switching to a server without Live TV no longer goes back to Settings
  before you sign in.
- The iPhone app is now built with Xcode 27.2, so on the iPhone Duo the App Store build follows
  the hinge: the half-open layouts from 1.6.0 are in it. The build of 1.9.2 left them out.
- The server now comes as a package for Debian 12 and 13, Ubuntu 24.04 and 26.04, and Fedora 44
  and 45, on amd64 and arm64. It installs the server with its own FFmpeg and runs it as a
  service, under its own `watchmymedia` user, that starts with the machine. Setup is in a
  browser at port 27587. The package adds WatchMyMedia's repository, so updates come with the
  system's own, through apt or dnf.
- For a package install, Settings › General › Updates gives the apt or dnf command, and the
  steps for restoring a backup use the service's commands. When the server can't read a library
  folder because of its permissions, the folder check now says so, on every install, where it
  used to say the folder was not found. On a package install it also gives the command that
  lets the server read the folder.
- The Linux downloads (`.tar.gz`) now carry their own FFmpeg, as the Mac's do, so they no longer
  need one on `PATH`.
- A backup saves the settings file the server loaded, even when it is outside the data folder.
- Every app version works with this server, and the new apps work with older servers, without
  the audio changes that need 1.7.0.
- The server, the Docker image, the Debian, Ubuntu and Fedora packages, the Mac app, the Windows
  app and the Android app are 1.7.0. The Mac app and the Windows app of 1.6.1 offer the update
  under Check for updates. The iPhone, iPad and Apple TV apps are 1.10.0 once the App Store
  approves them.
- The audio changes have been tried on an Android phone and an iPad's speakers against a test
  server, and Android TV trailers on a Google TV Streamer. The row changes have been tried on
  Android TV and Apple TV emulators and simulators. The packages have been installed in tests
  on each of the six releases, on both architectures. None of it has yet been tried on a
  soundbar, a Cast TV, headphones, a real Apple TV, or a Linux machine with a GPU.

## 1.6.1

Episodes that TMDB doesn't list yet now play from their show's page, and the web app's search
box suggests titles from your library as you type. This release changes only the server and the
web app.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 1.6.0 afterwards needs that backup.
- An episode file whose show is on TMDB, but whose episode or season TMDB doesn't list, now
  plays as an episode of that show, named after the file. This happens, for example, when your
  files are a streaming release with six episodes and TMDB lists the broadcast's three. Before,
  such files were on no show page and appeared only in Recently added, as a group that could
  not be opened.
- These episodes sit in order on the show's page in every app, keep their place to resume and
  their watched marks, and count in the show's and season's totals. Library lists no longer
  show the same files again as an unmatched card with nowhere to go.
- The file stays in the library's Unmatched list, and the server asks TMDB about it again each
  day. When TMDB lists the episode, it takes TMDB's name and details, and everyone's watched
  marks and places to resume stay. If you match the file by hand or line it up with another
  season, they move with it. People who follow the show hear about the episode once TMDB lists
  it.
- Files already in your library get their episodes when the server next tries unmatched files
  again, within a day of updating, or at once with Match on the library's page in Settings ›
  Libraries. Files named by air date or year, specials and episode 0 still need matching by
  hand.
- In the web app, the search box at the top lists movies, shows and episodes from your library
  as you type, from the second letter: up to five movies and shows, best match first, then up
  to three episodes, then Search for, which opens every result. Arrow keys move through the
  list, Enter opens the highlighted title and Escape closes it. Enter with nothing highlighted
  opens the Search page, as before. The Search page's own box on a phone's browser does the
  same.
- The server's API is unchanged for the apps: every app version works with it, and older apps
  show the new episodes too. The Cast receiver is unchanged.
- The server, the Docker image, the Mac app and the Windows app are 1.6.1. The Mac app and the
  Windows app of 1.6.0 offer the update under Check for updates. The Android, iPhone, iPad and
  Apple TV apps have no changes, so their store versions stay as they are.
- The new episodes have been tried in tests against a stand-in TMDB, not yet on a real library
  or in the apps. The search suggestions have been tried in a browser against a test server
  with made-up titles, not yet on a large library or with a screen reader.

## 1.6.0

The end of every movie and show page now suggests what to watch next from your own library:
the rest of a film's series, and More like this. The iPhone app also makes use of the iPhone
Duo's two screens and its hinge.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 1.5.0 afterwards needs that backup.
- A film that belongs to a series on TMDB, such as a trilogy, ends its page with the series'
  other films that are in your libraries, in release order, under the series' name.
- Every movie and show page ends with More like this: up to 20 titles of the same kind from your
  libraries, best first. TMDB's recommendations for the title count most, then titles that
  share its keywords, its director or creator, or its leading cast. Sharing only a genre is
  never enough. The row appears once at least three titles qualify. Titles you've watched keep
  their place, with the usual mark. A title in two libraries, such as a 4K copy, is shown once.
- This is on the web, phones, tablets, Android TV and Apple TV. On the TVs, pressing down at the
  end of the page reaches the rows.
- The server now asks TMDB for each title's keywords and recommendations along with the details
  it already fetches when it matches a title, so a title matched from now on has its rows at
  once. Titles already in your library are filled in in the background, starting a few minutes
  after the server starts, 200 at a time with a short pause between batches, so their rows
  appear as it goes. A page never waits on TMDB: when its title's recommendations are more than
  90 days old (30 days for a film or show out in the past year), the server fetches them again
  in the background and the page uses what it has meanwhile.
- On the iPhone Duo, the inner screen shows two panes side by side, as an iPad does. Stood half
  open, the player and Live TV put the picture on the upright half and the controls on the half
  lying flat. Held like a book, a show's page puts the episode on one side and its season on
  the other, and Live TV puts a page each side. Folding or unfolding keeps your place, and
  sideways rows stop at the side bar. Pages on iPads also go side by side from a narrower width
  than before.
- The server's API only gained routes, so every app version works with it. Apps from before this
  release just don't show the new rows, and the new apps don't show them on older servers. The
  Cast receiver is unchanged.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.6.0. The
  Mac app and the Windows app of 1.5.0 offer the update under Check for updates. The iPhone,
  iPad and Apple TV apps are 1.9.1 once the App Store approves them.
- All of this has been tried in tests, against a test server in a browser, on Android phone,
  tablet and TV emulators, and on iPhone, iPad, iPhone Duo and Apple TV simulators, with sample
  data. It has not yet been tried on a library matched on TMDB, or on real phones and TVs, so
  how good the suggestions are on real titles is still to be seen.

## 1.5.0

Follow a show and hear when a new episode of it reaches your library. Press Notify me on a
show's page: phones and tablets send a notification, the web app tells you while it's open, and
Home gets a row of new episodes from the shows you follow.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 1.4.7 afterwards needs that backup.
- Notify me is on every show's page, on the web, phones, tablets, Android TV and Apple TV. The
  shows you follow are kept on the server, so a show followed on the TV notifies your phone.
  Settings › Notifications lists them, with Stop notifying, and has each phone's, tablet's or
  browser's own switch.
- An episode is announced once, when it first reaches any of your libraries, and only if its
  file came in during the past week. A better copy from Sonarr, a second version, a copy in a
  4K library, a renamed file or a library added again doesn't announce it again, and nothing
  already in your library is announced. Episodes that come in together, such as a whole season,
  are one notification: "10 new episodes".
- On Android phones and tablets the app checks about once an hour, and later while the phone is
  idle. On iPhone and iPad, iOS decides when the app checks, which can take a few hours, and
  checks stop if you close the app from the app switcher, until you open it again. Opening the
  app checks at once. The phone has to reach your server, so a server you reach only at home
  notifies when the phone is next home.
- The web app shows a banner in a tab you're looking at, and a system notification from a tab
  in the background when the browser allows notifications. It needs an `https://` address or
  `localhost`; from a plain `http://` address it can't, and Settings › Notifications says so.
- Home has a new row, New from shows you follow, with the past week's new episodes. It comes
  after Continue watching, can be moved or hidden like any row, and stays away while it's
  empty. The TVs show new episodes there rather than notifying.
- Mark show watched and Mark season watched no longer mark episodes that haven't aired and
  aren't in your library. Before, an episode that came in after you had caught up arrived
  already watched, with no Play next. The update clears such marks already made, but only on
  episodes that had no air date or hadn't aired when they were marked, and have never been in
  a library.
- On Android phones, tablets and TVs, Sign out now stays signed out after the app restarts, and
  ends the session on the server. Before, the app could sign itself back in on its next start.
- On Android, when the app's notifications are off, Turn on notifications now opens Android's
  notification settings for the app, where they can be turned on. Before, it opened a screen
  whose switch did nothing. Settings shows one card for Live TV reminders and new episodes.
- The server's API only gained routes and optional fields, so every app version works with it.
  Apps from before this release can't follow a show, but show the new Home row to someone who
  follows shows from another device. The new apps work with older servers too, without Notify
  me. The Cast receiver is unchanged.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.5.0. The
  Mac app and the Windows app of 1.4.7 offer the update under Check for updates. The iPhone,
  iPad and Apple TV apps are 1.9.0 once the App Store approves them.
- All of this has been tried in tests, against a test server in a browser, on an Android
  emulator and on an iPhone simulator, and with sample data on Android TV, iPad and Apple TV.
  It has not yet been tried on real phones and TVs. How late a notification comes on a real
  Android phone left idle, or on a real iPhone, is still to be measured, and so is a real
  browser's system notification.

## 1.4.7

Resume picks up where you left off, every Home row ends in a See all card, and the iPhone,
iPad, Apple TV and Android apps get Settings in the web's groups and words.

- The server's database is the same as 1.4.2's through 1.4.5's, so updating needs no backup to
  go back.
- A film or episode left partway could resume several seconds after where you stopped. This
  happened most often on its first play, while the server was still reading the file's
  keyframes, and was seen on Android TV. The server now starts such a play on the keyframe at
  or before the moment asked for, and keeps time exact from one stretch of the stream to the
  next, so nothing is skipped or played twice.
- Resume starts 5 seconds before where you stopped, so you see the last moment again. This
  applies in the web app, on a Chromecast and in every app, and to downloads played offline.
  Continue watching and the saved position stay exact.
- Resuming asks the server once where it asked twice, so playback starts sooner. A seek is
  saved as soon as it lands. Before, it could wait up to 30 seconds while paused, so a step
  back just before leaving could be lost.
- Every Home row with a library behind it ends in a See all card. The card opens that library
  sorted the row's way, such as TV shows by last aired. A list's row ends in a card that opens
  the whole list, titles you don't have included. This is on the web, phones, tablets, Android
  TV and Apple TV.
- The iPhone, iPad, Apple TV and Android apps open Settings on the web's groups, in its order
  and with its names, each saying what is chosen. A setting says Saving, then Saved, or why it
  didn't save and what it is still set to, in its own row.
- In the apps, linking a TV, switching server and changing your password go one step at a
  time and end on what changed. Signing out, signing another device out and removing all
  downloads ask first, and say what is deleted and what stays.
- Change password is new in the apps, and names the devices it signs out. On iPhone, iPad and
  Apple TV, Switch server can sign in with a code from a device that is already signed in. On
  Google TV the skip settings open in a side panel, so getting through Settings takes far fewer
  presses.
- The server's API is unchanged for the apps: older apps work with it as before. These apps
  work with older servers too; there, a resume still asks twice. The Cast receiver already has
  these changes.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.4.7. The
  Mac app and the Windows app of 1.4.5 offer the update under Check for updates. The iPhone,
  iPad and Apple TV apps are 1.8.7 once the App Store approves them.
- All of this has been tried in tests, in a browser against a test server, on Android
  emulators and on iPhone, iPad and Apple TV simulators. It has not yet been tried on real
  phones, TVs and remotes, a Chromecast, or Safari's own video player.

## 1.4.5

Settings on the web, redesigned. Each tab opens on a page that says how things stand and what
to do next, and each task with more than one step takes you through it one step at a time,
with Back, Next and a last screen that says what changed.

- The server's database is the same as 1.4.2's through 1.4.4's, so updating needs no backup to
  go back.
- Every Settings tab opens on a summary with one next step. Connecting Plex, adding Radarr,
  Sonarr or Seerr, adding a library or a tuner, setting up recordings and adding a person each
  have their own page, with a trail that shows where you are in Settings, numbered steps, and
  Back and Next. Links and bookmarks to the old Settings addresses still work.
- Away from home, a button that will ask for your password shows a lock before you press it.
  Once you've entered the password, a chip shows how long it stays confirmed.
- Removing a library asks you to type its name, and says what is removed with it and what
  stays. Away from home, removing a library, removing a tuner and turning off remote admin now
  ask for the password too, as adding a library or a tuner already did.
- Live TV takes more than one tuner: Add another tuner is on the Live TV page, and first-run
  setup uses the same steps. Removing a tuner names the recordings that use it.
- Some errors that never showed now do, next to what you pressed: a library's Scan and Match,
  the Inbox's buttons, and a backup that failed for lack of space or permission.
- Unmatched files are reviewed under Settings › Libraries, and the Movies and TV pages link
  there.
- Your own settings save as you change them, each in its own row, and Audio & subtitles keeps
  its Save button. Changing your password lists the devices it signs out, and signing a device
  out asks first. Link a TV is now under Settings › Account & devices; the link page TVs show as
  a QR code still works.
- Removing the TMDB key says when config.yaml or the environment will bring it back at the next
  restart.
- In the web player, a subtitle set to start "When the audio isn't in my languages" is now
  downloaded automatically when Automatic download is on, as one set to "On" already was.
- The server's API is unchanged for the apps: it only gained optional fields, so every app
  version works with it.
- The server, the Docker image, the Mac app and the Windows app are 1.4.5. The Mac app and the
  Windows app of 1.4.4 offer the update under Check for updates. The Android app has no changes
  and stays at 1.4.4 on Google Play, and the iPhone, iPad and Apple TV apps stay at 1.8.4 in the
  App Store.
- The new Settings have been tried in tests and in a browser against a test server, at home and
  through a stand-in for a visit from away, not yet against real Plex, Radarr, Sonarr, Seerr or
  OpenSubtitles accounts, a real tuner, or Cloudflare's sign-in check on a real address.

## 1.4.4

The Android app's second review: a quicker app that asks the server for less, fixes for
downloads, Live TV and the TV remote, and new features on Google TV and on phones. The server
learns three things that save the apps requests, and stops showing a film's deleted versions.

- The server's database is the same as 1.4.2's and 1.4.3's, so updating needs no backup to go
  back.
- The Mac app and the Windows app were never offered 1.4.3, so their 1.4.2 offers 1.4.4
  directly, with 1.4.3's fixes in it.
- A film no longer lists a version whose file was deleted from its folder. That version showed
  in the apps and wouldn't play.
- The server now hands an app its media token with the answer to Play, so a play needs one
  request where it needed two. While a Live TV channel tunes, an app can wait for it in one
  request instead of asking once a second, and the channel list can be checked for changes
  without being sent again. Older apps are unaffected.
- In the Android app, downloads that stopped when Android closed the app now carry on, after
  a restart too. Live TV at Automatic quality no longer stops a channel with "The connection
  to the server was lost". A video the device can't decode is asked for again in a form it can,
  and the app asks for 4K when the device's decoder can play it, even on a smaller screen.
- On Google TV, Back closes the Live TV reminder banner; on Android 16 and later it closed the
  app. Buttons keep their highlight while they work, and Search, Settings, the library and
  Home put the highlight back where it was when you return.
- New on Google TV: an A–Z strip in the library when it is sorted by title, with Page Up/Down
  and Ch+/Ch− for a screenful; Search that listens for a title (the app asks for the microphone
  the first time you press its key) or hands over to the TV's own keyboard, for accents and
  other alphabets; the remote's Guide, Last, Record, Next and Previous keys; and the season's
  episodes in the player.
- The home screen's Watch Next cards show the film's or episode's picture, not the app's
  banner. On home screens that show apps' channels, a Recently added row holds the newest films
  and shows.
- On phones and tablets, a phone held sideways keeps the phone's layout, and large text no
  longer clips. The player can fill the screen for wide films, and Live TV plays in picture in
  picture with channel buttons. A keyboard and mouse open a card's menu with a right-click or
  the Menu key, and Ctrl+F searches. The launcher icon has shortcuts to Search, Live TV and
  Downloads, and tapping the current tab again goes back to its top.
- Settings › Copy diagnostics copies the app's version and its recent exits, to paste into a
  report. Nothing is sent anywhere.
- Home asks the server for nothing while it sits idle; before, Live TV was asked every 30
  seconds on every screen. Pages reload only for changes to what they show, and the app starts
  and plays sooner.
- The iPhone, iPad and Apple TV apps' own review is in this version too, as 1.8.4 in the App
  Store. Apple TV plays surround to a receiver, a video the device can't decode is asked for
  again, screens reload less and scroll more smoothly, and Apple TV keeps its focus better.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.4.4.
  The iPhone, iPad and Apple TV apps are 1.8.4 once the App Store approves them.
- All of this has been tried in tests, on Android emulators and on iPhone and Apple TV
  simulators, not yet on real TVs and remotes, a Chromecast or a real tuner.

## 1.4.3

A fix for Home on Android TV, where the next row could come in with nothing on it highlighted,
and two smaller fixes: one for playback preferences right after signing in, one for high bit
rate films the server copies.

- The server's database is the same as 1.4.2's, so updating needs no backup to go back.
- On Android TV, pressing ◀ or ▶ just after ▼ on Home, while the next row was still sliding in,
  could leave that row on screen with nothing highlighted. Its cards stayed small, and the next
  ▼ only highlighted the row without moving on. The highlight now moves to the next row as soon
  as you press ▼, and the screen follows it.
- A quick ▶ or OK after ▼ now acts on the row coming in. Before, OK in that moment opened a
  card from the row above. Back also works while a row is sliding in.
- In the Android app, a play started right after signing in could use the default skip,
  autoplay, audio and subtitle preferences in place of yours, when two requests for them
  crossed. The app now asks for them one at a time.
- The server could stop a film it was copying at a high bit rate from a fast disk as over its
  share of the playback storage, in the moment before it trimmed what the player no longer
  needed. It now trims first, and stops the play only when it is still over. This showed in a
  test on busy build machines; no real play was reported stopping this way.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.4.3. The
  Mac app and the Windows app of 1.4.2 offer the update under Check for updates. The iPhone,
  iPad and Apple TV apps stay at 1.8.0 in the App Store; they have the same preferences fix
  waiting for their next version there.
- The Home fix has been tried in tests and on an Android emulator with key presses standing in
  for a remote, not yet on a real TV. The preferences fix and the server fix have been tried
  in tests only.

## 1.4.2

A small release that hardens sign-in on servers using Cloudflare Turnstile, and moves the Unraid
template to its new home.

- The server's database is the same as 1.4.1's, so updating needs no backup to go back.
- With Turnstile on, at most 16 sign-ins at a time now wait on Cloudflare's check. One more is
  told to try again in a second instead of waiting, so a flood of sign-in attempts cannot tie up
  the server. Servers without Turnstile are unaffected.
- The Unraid template now lives at https://github.com/WatchMyMedia/unraid-templates and uses the
  image at `ghcr.io/watchmymedia/watchmymedia`. If you added it by hand, the guide at
  https://watchmy.media/guide/unraid has the new address.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.4.2. The
  Mac app and the Windows app of 1.4.1 offer the update under Check for updates. The iPhone,
  iPad and Apple TV apps have no changes and stay at 1.8.0 in the App Store.

## 1.4.1

WatchMyMedia's source code is now public, at https://github.com/WatchMyMedia/watchmymedia,
under the GNU Affero General Public License, version 3. This is the first release built there,
and it fixes what a review of the server found: high bit rate films stopping a few minutes in,
a rare Live TV hang, and settings any member could change.

- The server's database is the same as 1.4.0's, so updating needs no backup to go back.
- Films and episodes above about 18 Mbps, such as 4K remuxes, no longer stop a few minutes in
  when they are transcoded or copied: since 1.3.0 the server's storage check stopped them as
  their session's files passed 512 MB. A session now keeps within its share of the playback
  storage, so at very high bit rates it buffers less far ahead and seeking back can take a
  moment longer. When the storage as a whole runs short, only as many plays stop as are needed.
- Adding or refreshing a tuner while listings were saving and a recording was starting could
  hang Live TV, the guide and recordings until the server restarted. It no longer can.
- Matching is for admins: Fix match, rematching a movie or show, lining up and hiding unmatched
  files, Scan and Match, and changing posters. Members could use all of these before; they no
  longer see them in the web app.
- A member's lists from MDBList can no longer use up the server's daily MDBList allowance. A
  member gets 20 fetches, then one every 5 minutes, and a list refreshes at most every 10
  minutes; past that the web app says to try again later. Admins are not limited.
- Behind a reverse proxy that isn't in `trusted_proxies`, one person's wrong passwords, failed
  bot checks or pairing attempts no longer lock everyone else out: each person behind the proxy
  counts on their own. Sign-ins no longer record the proxy's address as theirs.
- A backup no longer keeps anyone signed in, so whoever holds one cannot use it to play from
  your server. After restoring a backup, everyone signs in again on each browser, app and TV.
- A scheduled Plex sync now writes only what changed, so it no longer slows the server every
  15 minutes. One Plex item that changes its identity is skipped and counted as unavailable
  instead of pausing the sync; a sync still pauses when many items change at once, as after
  rebuilding the Plex server.
- Links that play media can only play it: they can no longer stop or change someone's play.
- Home rows from lists are quicker to load on servers with many lists.
- The Docker image moves to `ghcr.io/watchmymedia/watchmymedia`. The old address,
  `ghcr.io/taimoorq/watchmymedia`, keeps 1.4.0 and gets no newer versions, so change the image
  in your compose file or container settings to the new one. The Unraid template follows.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.4.1. The
  Mac app and the Windows app of 1.4.0 offer the update under Check for updates. The iPhone,
  iPad and Apple TV apps have no changes and stay at 1.8.0 in the App Store.
- The fixes have been tried in tests, not yet with a real 4K file in a real player, a real
  tuner, a real Plex server or a real reverse proxy.

## 1.4.0

A show, its seasons and its episodes are now one page in every app: the episode on top, the
seasons as tabs under it, and the season's episodes in a row you scroll sideways. And Play next
picks up the episode you were halfway through.

- The server's database is the same as 1.3.3's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- Opening a show puts the episode to watch next on top, with Play, Mark watched and ⋯. Opening
  a season puts its first unfinished episode there, and opening an episode puts that episode
  there. A small label says why it was chosen: Up next, Up next · resume, Start here, or
  Watched it all for a show you've finished.
- Picking a season tab or an episode in the row changes the episode on top without adding a
  step to Back, so Back leaves the show at once. Specials are the last tab, and a show with one
  season has a plain heading instead of a lone tab. The previous and next bar is gone, since
  the row sits right under the episode.
- Each level's actions sit with it: the episode's beside Play and in its ⋯, the season's beside
  the tabs (Mark season watched, and Request season, Search now, Monitor and Show missing where
  Seerr or Sonarr is set up), and the show's under About the show with its overview, cast and
  details.
- On Android TV and Apple TV, the episode on top follows focus as you move along the row.
  Select on an episode moves focus back up to its Play rather than starting it.
- Play next now resumes the episode you were in the middle of and played last. Otherwise it
  is the first unfinished episode after the last one you finished, and only then the first
  unfinished one. Before, an episode skipped long ago won over the one you were watching.
  Specials are still left out. The change is in the server, so every app's Play next follows
  it, older apps included.
- In the web app, links and bookmarks to a show, a season or an episode keep working, and the
  older `?at=` links on Home's cards now open the episode's own address. If an episode is
  gone, its address opens its season and says so.
- The server is built with Go 1.27.4, which fixes a security issue in Go's HTTP library.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.4.0. The
  Mac app and the Windows app of 1.3.3 offer the update under Check for updates. The iPhone,
  iPad and Apple TV apps are 1.8.0 in the App Store.
- The new page has been tried in tests, in a browser, on Android emulators and on iPhone,
  iPad and Apple TV simulators, not yet on real phones, tablets or TVs with their remotes, with
  screen readers, or against a real Sonarr or Seerr.

## 1.3.3

An admin can now change the poster of a movie, a show or a season, and every app shows the new
one. And on a Mac, a download for watching offline no longer stops while the Mac is busy.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 1.3.2 afterwards needs that backup.
- In the web app, an admin has Change poster beside Fix match on a movie's or a show's page.
  Choose one of TMDB's other posters, upload a picture, or paste a link to one. On a show's
  page the same dialog changes the poster of the open season, which can also take one of its
  show's posters. "Use TMDB's poster" puts the original back.
- A poster you choose stays through refreshes from TMDB. The phone, tablet and TV apps show it
  without an update of their own, because the server sends it where it sent the old one.
- An uploaded or linked picture is copied onto the server once, kept in its data folder and
  included in backups. Uploads can be up to 20 MB. A link has to be `http://` or `https://`,
  and one that leads to an address on your home network or tailnet is refused.
- On macOS, the server made a download for watching offline at so low a priority that it got
  no processor time while every core was busy, so the download stalled and the app saw errors
  for as long as the Mac was doing anything else. Downloads now run at a low priority that
  still gets time: about twice as fast beside a play, and no longer stopped on a busy Mac. A
  play running beside a download starts a few percent slower. Linux, Docker and Windows are
  not changed.
- downloads.watchmy.media now counts how many times the Mac app and the Windows app are
  downloaded, and how often they check for updates: a date, a file and a number, and nothing
  about who asked. The privacy page says so.
- The server, the Docker image, the Mac app and the Windows app are 1.3.3. The Mac app and the
  Windows app of 1.3.2 offer the update under Check for updates. The Android app's code is the
  same as 1.3.1's. The iPhone, iPad and Apple TV apps carry one small fix, for a seek
  thumbnail that could fail to appear after an earlier one had failed.
- Changing posters has been tried in tests and in a browser against a made-up TMDB, not yet
  with a picture linked from a real site, and no phone, tablet or TV app has been run showing
  a chosen poster. The download change was measured on one Mac with an SSD, not on a spinning
  disk or a NAS.

## 1.3.2

Admin settings now open through your own `https://` address when the reverse proxy runs on the
server's machine, without listing the proxy in `config.yaml` first. And the web app's Unmatched
view of TV Shows can line up a whole season that TMDB numbers differently from your files.

- This release changes the server's database. Back up before updating: Settings › Backups ›
  Back up now, or `watchmymedia backup`. Going back to 1.3.1 afterwards needs that backup.
- Since 1.1.0 an admin can change server settings from anywhere over HTTPS. Behind a reverse
  proxy that was not in `network.trusted_proxies`, that did not work: the server could not tell
  the visit was HTTPS, so Settings stayed closed and said to use HTTPS on an address that
  already was. The server now takes the proxy's word that the visit was HTTPS when the proxy
  is itself on a trusted network, as one on the server's own machine is (SWAG or Caddy beside
  the server, Docker Desktop included). Nothing to change in `config.yaml`.
- Through such a proxy you count as away from home, even on your own Wi-Fi, because the server
  cannot see who is behind it. So the password is asked again before the riskiest actions
  (accounts, backups, library folders, Plex, tuners, Radarr, Sonarr and Seerr), and a new
  server's first account still cannot be made that way. To be treated as at home through the
  proxy, list it in `trusted_proxies` as before; the README's Security section says how.
- A reverse proxy on another machine outside your trusted networks still has to be listed.
  When it is not, Settings on an `https://` address now says "The server can't tell this
  visit is over HTTPS" and names `trusted_proxies`, instead of asking for HTTPS.
- Turning off Settings › Security › "Let admins change server settings from anywhere, over
  HTTPS" still closes settings away from your home network and tailnet, through a proxy too.
- TV Shows › Unmatched now has a row for each season as your files number it, when the show is
  right but TMDB has no season with that number or the season ends too early. The server
  suggests where the season starts on TMDB and says why: the same show split into different
  seasons, or a later season that TMDB lists as a show of its own. One button matches every
  file in the season.
- When nothing lines up on its own, "Line up…" opens a dialog: choose the season and episode
  the first file is, or another show, and it shows what each file becomes before anything is
  saved. Lining up one season suggests its neighbours.
- A line-up is remembered for its folder, so episodes added to that season later match on
  their own.
- Lining up seasons is for admins, in the web app. Members still see the per-file Season and
  Episode choices. The phone and TV apps have no matching screens and are not changed.
- The server, the Docker image, the Mac app and the Windows app are 1.3.2. The Mac app and the
  Windows app of 1.3.1 offer the update under Check for updates. The Android app's code is the
  same as 1.3.1's, and the iPhone, iPad and Apple TV apps are not changed in this release.
- Both changes have been tried in tests. Season line-ups were also tried in a browser against
  a made-up TMDB, not yet against the real one or a large library. The proxy change has not
  yet been tried behind a real reverse proxy.

## 1.3.1

A fix for subtitles on long films from a spinning disk: picking subtitles no longer stalls the
video, and Android shows the film's own subtitles in direct play. The Android TV player also
shows its Subtitles button when OpenSubtitles found some for a file that has none of its own.

- The server's database is the same as 1.3.0's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- To make the subtitles inside a video file, the server reads the whole file. On a film of about
  four hours from a spinning disk, those reads took longer than the app would wait, and they
  fought playback for the disk: a Google TV that switched to an OpenSubtitles subtitle buffered
  without end. The server now reads the file for its subtitles at low priority, as it already
  did for seek thumbnails, ad-break scans and downloads, so playback comes first. Converting a
  separate subtitle file, or one downloaded from OpenSubtitles, is as quick as before. The fix is
  in the server, so every app gets it when the server is updated.
- When the Android app plays a file as it is, it now shows the file's own text subtitles (SRT,
  WebVTT and MP4 text) straight from the video, rather than asking the server to make them. They
  appear at once, however long the film. Subtitles beside the file, downloaded ones, styled (ASS) and
  picture-based ones work as before, as do downloads for watching offline.
- On Android TV, the player shows its Subtitles button when the file has no subtitles of its own
  but OpenSubtitles found some, as phones and tablets already did. Before, those results could not
  be reached on a TV.
- The server, the Docker image, the Mac app, the Windows app and the Android app are 1.3.1. The
  Mac app and the Windows app of 1.3.0 offer the update under Check for updates. The iPhone, iPad
  and Apple TV apps are not changed in this release.
- The server fix has been tried in tests. The Android changes have been tried in tests and on an
  emulator, not yet on a real Google TV or phone.

## 1.3.0

Home's New badge now clears once you've watched what's new, cards link to the part you click,
and Automatic quality can raise the quality again once your connection recovers, not only lower
it. The server keeps the temporary files of streams within limits, and an admin can set a
ceiling on what it sends away from home. The Docker image can transcode on Intel, AMD and NVIDIA graphics, which
makes it ready for Unraid. This release brings all of this to the server and the web app; the
phone and TV apps get their parts in their next updates.

- The server's database is the same as 1.2.0's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- **New** now means a file arrived in the last 7 days and you haven't watched it (it used to be
  48 hours, watched or not). It goes as soon as you watch the film or episode. A show is New
  while it has an episode added in that time that you haven't watched. The server decides this,
  so the apps show the new meaning too.
- Cards no longer carry a quality badge on Home, in the libraries, in Search or on list pages.
  Quality stays on the title's page and in the player.
- On the web, each part of a card is its own link: the show's title opens the show, "S03" opens
  it on that season, and "E07" or a one-episode card's picture opens the season with that episode
  outlined. Recently aired cards add a line such as "Aired yesterday".
- On Automatic, a stream that dropped to a lower quality on a slow connection now goes back up,
  as far as the original file, once the connection has been fast for a while and the player has
  enough buffered. It plays on from the same point, and Activity shows each change. This is in
  the web app and on Chromecast.
- The server now keeps the temporary files of every stream it converts within limits: 4 GB in
  all, 512 MB for one stream, and at least 1 GB left free on that disk. A new stream is refused,
  rather than filling the disk, when the limits are reached. Settings › Transcoding shows them and
  what's in use. `transcode.max_cache_bytes`, `max_session_bytes` and `min_free_bytes` in
  `config.yaml` change them.
- Settings › Transcoding also has **Remote streaming upload**: a ceiling, in Mbps, for what the
  server sends away from home, shared by every stream and download. To begin with it only
  measures, and Activity › Now playing shows what's reserved and sent; turn on **Enforce the
  ceiling** for it to hold. `network.remote_upload_bps` and `network.enforce_upload` set it in
  `config.yaml` instead.
- Live TV can let people watching the same channel share one tuner and one stream, with
  Automatic quality that goes up and down for each of them. It is off until you set
  `live_tv.share_sources: true` in `config.yaml` (or `WATCHMYMEDIA_LIVE_TV_SHARE_SOURCES=true`).
  Leave it off until you've watched a few channels at once on your own tuner. Recordings keep
  their tuners first, as before.
- Live TV now buffers about six seconds before it starts, so a channel can take a moment longer
  to begin but settles without restarting.
- An experimental, off-by-default way for the web app and Cast to switch quality within one
  stream rather than reloading: `transcode.adaptive_hls: true` in `config.yaml`. It covers SDR
  films and episodes up to 720p and needs `live_tv.share_sources` for Live TV. It has been tried
  only on a test server and in desktop Chrome; leave it off unless you want to test it.
- The Docker image now uses Jellyfin's build of ffmpeg, with the drivers for Intel and AMD
  graphics (VA-API and Quick Sync) as well as NVIDIA's NVENC, and it is smaller (389 MB, from 544 MB on
  amd64). Pass `/dev/dri` to the container for Intel or AMD, or use the NVIDIA Container Toolkit;
  the compose file shows both. The container joins the groups that own `/dev/dri` itself and
  honours `UMASK`.
- On Linux, the transcoding device number now picks the render node (`0` is
  `/dev/dri/renderD128`) for Quick Sync and VA-API.
- **Unraid**: the guide at watchmy.media/guide/unraid installs the image by hand, with GPU
  transcoding, until WatchMyMedia is listed in Community Applications. On Unraid, Settings ›
  General says to update from the Docker page.
- The Android, iPhone, iPad and Apple TV apps are not updated in this release. Their next updates
  take the quality badges off their cards and bring one row a screen on TVs and tablets, and
  Automatic quality going back up. They work with this server as they are.
- The server, the Docker image, the Mac app and the Windows app are 1.3.0. The Mac app and the
  Windows app of 1.2.0 offer the update under Check for updates.
- These have been tried in tests, in a browser and with a Cast receiver on a desktop against test
  servers with made-up libraries. GPU transcoding in the image hasn't run on a real Intel, AMD or
  NVIDIA card yet, nor on Unraid, and the new streaming limits and shared Live TV haven't been
  tried on a real Chromecast or TV, or with a real tuner.

## 1.2.0

Each person can arrange the rows on Home and on each library's Movies or TV screen, and add rows
made from lists: TMDB's charts and searches, MDBList's lists (which follow IMDb's, Rotten
Tomatoes' and Letterboxd's charts), a filter on your library, or a list exported from IMDb or
Letterboxd. A list's row shows the titles your library has, and its page offers Request for the
rest. This release brings it to the web app; the phone and TV apps get it in their next updates.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for lists. To go back to 1.1.0, restore the backup you made
  first.
- **Edit rows** sits after the rows on Home and on a library's Overview. Drag a row by its handle
  or move it with the arrows, hide it, or show it again. Featured stays at the top of Home and the
  totals at the bottom. Your order is kept on the server, so it follows you to every browser and
  device, and **Reset to default** goes back to the household's.
- Admins set the household's order under Settings › Lists › **Default rows**, for Home and for
  each library. Everyone follows it until they arrange their own, and a row someone hasn't placed
  goes where the default puts it. Until anyone changes them, the rows keep 1.1.0's order.
- **Add a row** offers the rows you've hidden, the household's lists and your own, and
  **Make a list**. A row you add goes at the top of the screen; move it from there.
- Make a list can follow TMDB, with the key the server already has: a chart (Trending today or
  this week, Popular, Top rated, Now playing, Upcoming, On the air, Airing today), your own search
  by genre, year, rating, votes and language, or a TMDB list or collection by its link.
- It can follow a list on MDBList, by its address on mdblist.com, once an admin adds the
  household's MDBList key under Settings › Lists; accounts are free, with a daily limit. This is
  how IMDb's, Rotten Tomatoes' and Letterboxd's charts arrive: WatchMyMedia never reads those
  sites' pages.
- It can be a saved filter on your library, which follows the library, so a film you add or watch
  tonight moves in or out of it without a refresh.
- Or it can be an import: an IMDb list export or a Letterboxd export (CSV), or pasted lines of IMDb
  IDs (`tt…`), TMDB links or Title (Year), up to 1 MB and 250 titles. An import is read once.
  Title (Year) lines need the server's TMDB key to be found.
- As you change the options, a preview shows how many of the list's titles are in your library.
  Admins choose **For me** or **For everyone**; a member's lists are seen only by them.
- A list's row shows the titles your library has, in the list's order, with a line such as
  "18 of 50 · From TMDB". A list with nothing in your library isn't drawn. Its page has the whole
  list, the missing titles dimmed, with **Request** where Radarr, Sonarr or Seerr are set up, as
  in Search. The list's page also refreshes, edits or deletes it.
- The server fetches lists in the background: charts, trending, TMDB lists and MDBList lists once
  a day, searches and collections once a week, each only while someone has seen it in the last
  two weeks. It asks TMDB and MDBList for nothing until someone makes a list from them, and lists
  from your library and imports never reach outside. `lists.enabled: false` in `config.yaml`, or
  `WATCHMYMEDIA_LISTS=false`, turns off lists from TMDB and MDBList; library lists and imports
  still work.
- Each person can make 25 lists and a server keeps 200, each up to 250 titles. A screen draws at
  most 30 rows, and the editor marks the rest Not shown.
- Settings › About now has TMDB's notice and credits MDBList for the lists that come from it.
- The Android, iPhone, iPad and Apple TV apps are not updated in this release. Until their next
  updates they show the rows in their usual order, without your arrangement or list rows. The
  iPhone, iPad and Apple TV apps' Audio & subtitles settings (from 1.1.0) come in that update too.
- The server, the Docker image, the Mac app and the Windows app are 1.2.0. The Mac app and the
  Windows app of 1.1.0 offer the update under Check for updates.
- Rows and lists have been tried in tests, in a browser against a test server, and in the phone
  and TV apps on emulators and simulators. Lists from MDBList were built from its published
  documentation and tested against a stand-in, not yet against MDBList itself, and TMDB's lists
  haven't been tried against the real TMDB. Request from a list's page hasn't been tried with
  Radarr, Sonarr or Seerr connected.

## 1.1.0

Admins can change server settings from anywhere over HTTPS, and each person can choose the
languages videos start in: a film starts in your audio language, with subtitles when the audio
isn't one you follow. Both are in the web app, and audio languages are in the Android app of this
release too.

- The server's database is the same as 1.0.0's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- Admins away from home now see every Server page in the web app's Settings, as long as the
  server's address starts with `https://`. At home (on your Wi-Fi, your tailnet or the server
  itself) nothing changes, and a server used only within your home network needs no HTTPS.
- Away from home, the riskier changes ask for the admin's password again first: adding an admin,
  resetting a password or deleting an account; making or downloading a backup; Sign-in
  protection; adding a library or changing its folders; Plex; Live TV tuners; and Radarr, Sonarr
  and Seerr. A browser that has entered it isn't asked again for 10 minutes. Wrong passwords
  make you wait, as at sign-in.
- Over a plain `http://` address away from home, admins see Activity only, as before. The first
  account can still only be created from the home network or tailnet.
- It is on to begin with. To turn it off, open Settings › Security (Sign-in protection's new
  name) and turn off **Let admins change server settings from anywhere, over HTTPS**. It can be
  turned back on only from home. `network.remote_admin` in `config.yaml`, or
  `WATCHMYMEDIA_REMOTE_ADMIN`, sets it instead and wins over the switch.
- Each of those changes made away from home, every password re-entry and every turn of the switch
  writes a line to the server's log: who, what, and the address it came from. It never logs
  passwords, API keys or tokens.
- Behind a reverse proxy on your own domain, the server only knows a visit is HTTPS if it trusts
  the proxy: add the proxy to `network.trusted_proxies` (the server's log names the address).
  Behind a proxy in Docker Desktop, every visitor looks like the same address, so admins are asked
  for the password even at home. On the Mac itself, `http://localhost:27587` or Tailscale skips it.
- Settings › Subtitles is now Settings › Audio & subtitles, in the web app and in the Android app
  on phones, tablets and TVs. Add your audio languages in order. A video starts on its best track
  in the first of them that it has, or on the file's default track when it has none. Commentary
  and audio description are never chosen for you, and a track you pick in the player still wins.
- Start subtitles has a fourth choice, **When the audio isn't in my languages**: forced subtitles
  only when you follow the audio, and full subtitles in your first subtitle language when you
  don't. Someone who never chose how subtitles start gets this choice when they save their first
  audio language, and the page says so once.
- Nothing changes for anyone until they add an audio language: the list starts empty.
- In a browser and when casting, a video that starts on a track other than the file's default is
  remuxed, as when you pick a track by hand. The Android app of this release plays it directly.
  Its downloads start in your audio languages too.
- Recordings follow your audio languages, so a broadcast's second-language track can be chosen.
  Live TV channels still play their first audio track.
- The iPhone, iPad and Apple TV apps get these settings in a later release. Until then, what they
  stream starts in the audio languages set in the web app or the Android app, and their settings
  show the new subtitle choice as Forced only.
- The server, the Mac app, the Windows app and the Android app are 1.1.0. The Windows installer is
  on the download page, and the Windows app of 1.0.0 offers the update under Check for updates.
- Admin settings away from home have been tried in tests and in Chrome against a test server
  behind local proxies, not yet over a real phone connection, SWAG or Tailscale Serve. Audio
  languages have been tried in tests, a browser and an Android emulator on a made-up film with
  three audio tracks, not yet on a real phone, Google TV or Chromecast, or on a real library's
  files.

## 1.0.0

WatchMyMedia 1.0. Movies have trailers: the trailer files you already keep play in WatchMyMedia's
own player, and TMDB's YouTube trailers play in YouTube's. Press Trailer on a movie's page in the
web app or in the Android, iPhone, iPad and Apple TV apps of this release.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for trailers. To go back to an older version, restore the
  backup you made first.
- Trailer sits after Play (or Resume) on a movie's page, and shows only when the movie has a
  trailer this device can play. Apps older than this release don't show it, and this release's
  apps don't show it with an older server.
- Trailer files are read under the names Plex, Jellyfin, Emby and Kodi use: `<movie file>-trailer`
  (also `.trailer`, `_trailer`, ` trailer` and ` - Trailer`), `trailer` or `movie-trailer` in the
  movie's folder, and any video in a `Trailers` folder beside it. They play from the start in
  WatchMyMedia's player, cast like any other video, and stay out of the library's lists, counts,
  History and statistics. They are listed before the YouTube trailers.
- A bare `trailer.mp4` in a movie's folder used to be matched as a second version of the movie.
  The first scan after updating makes it the movie's trailer instead.
- Deleting a movie deletes its trailer files too, once none of the movie's own files are left.
- YouTube trailers come from TMDB with the key your server already has, up to three a movie,
  official trailers first. Movies already in the library get theirs in the background after the
  update, and new and upcoming films are checked again each week, the rest each month. An admin
  can turn them off under Settings › General › Trailers from YouTube, which is on to begin with.
  Trailer files play either way.
- In the web app and on Android phones and tablets, iPhones and iPads, a YouTube trailer plays
  full screen inside the app, in YouTube's own player. On Android TV,
  Google TV and Apple TV, Trailer opens the YouTube app, and an Apple TV without it shows a code
  to scan with your phone. When a video's owner only lets it play on YouTube, the next trailer
  plays, and after the last one you can open it on YouTube.
- Nothing loads from YouTube until you press Trailer. YouTube then receives your network address
  and your browser's or device's details, with your server's web address in the web app or an
  address naming the WatchMyMedia app in the apps, but nothing about your account, library or what
  you watch. The [privacy policy](https://watchmy.media/privacy) has a Trailers section.
- The iPhone, iPad and Apple TV apps are 1.6.0. Their version stays on 1.x, so they move from
  1.5 to 1.6 while the server, the Mac app and the Android app become 1.0.0.
- Trailers have been tried in tests, emulators and simulators, and against made-up trailer files.
  They have not yet been tried on a real phone, iPad, Google TV or Apple TV, cast to a real
  Chromecast, or on a real library's trailer files.

## 0.5.9

Automatic quality no longer lowers the quality in the last seconds of a video, and the subtitle
list puts the subtitles that came with the file first.

- The server's database is the same as 0.5.8's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- At Automatic quality, a video playing at its original quality to the end was told a few
  seconds before the end that it was being lowered for your connection, and History then listed
  the play as transcoded. In those last seconds the player already has the rest of the video, so
  what it has left to play shrinks whatever the connection, and the server took that for a slow
  connection. It now leaves the quality alone once the player has the rest of the video, and a
  connection that falls behind earlier still lowers it as before. Those seconds also no longer
  count as a measurement of the connection, which could make the next video away from home start
  lower than it needed to. The fix is in the server, so every app gets it when the server is
  updated.
- Choosing subtitles lists Off, then the subtitles in the file under In this file, then
  OpenSubtitles: subtitles already downloaded for the video, the search results and the credit.
  OpenSubtitles used to come first. This is in the web app and the Android, iPhone, iPad and
  Apple TV apps of this release.
- The iPhone, iPad and Apple TV apps are 1.5.9.
- Both changes have been tried in tests, emulators and simulators, not yet on a real Google TV,
  phone, iPad or Apple TV.

## 0.5.8

Live TV records. Record a programme from the guide, every new episode of a series, or a channel
at a time you choose. Watch a recording from the start while it records. Finished recordings join
your TV Shows and Movies libraries. Recording works in the web app and in the Android, iPhone,
iPad and Apple TV apps of this release.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for recordings and their schedules. To go back to an older
  version, restore the backup you made first. Recordings already made stay as ordinary video
  files in your libraries. Avoid updating while something is recording: the recording carries on
  after the restart if its end is still ahead, with the minutes in between marked as missing.
- Recording is off until an admin turns it on, in the web app under Settings › Live TV ›
  Recordings. Choose the TV Shows library that series, news and manual recordings go to. Choose a
  Movies library too if you want to record films. Who can record is Admins only by default, or
  Everyone who can watch Live TV.
- Record from a programme in the guide: a film or one-off records straight away, and a series
  asks whether to record just this one or every new episode. A series follows the listings,
  skips episodes it has already recorded or that are in the library, and keeps all its
  recordings or only the latest 1 to 10. In the web app and on phones and tablets, Live TV ›
  Recordings › New recording records a channel at a time you choose: once, daily, on weekdays or
  weekly. The guide marks programmes that will record, are recording or clash.
- Recordings come first for the tuners. Someone watching gets a warning two minutes before a
  recording needs their tuner, and if they set that recording, or are an admin, they can choose
  Don't record it.
  When a new recording clashes with others, the app names the recordings holding the tuners and
  asks which one gives way. The other one is listed under Won't record in Recordings. Recordings
  on the same channel share a tuner, and so does anyone watching that channel. Under Settings ›
  Live TV › Recordings you can also keep tuners for watching, and change how long the warning
  comes before.
- A recording keeps the broadcast as it is, without converting it: about 3 to 7 GB for an hour of
  HD. By default it starts one minute early, ends two minutes late, and stops before the disk has
  less than 50 GB free. A recording that loses signal, is stopped or runs out of space keeps what
  it recorded, with the missing parts marked. Recordings are named so the library reads them as
  episodes or films. Interlaced broadcasts are deinterlaced whenever the server converts them for
  a device; played as they are, they're left to the device.
- Watch from the start plays a recording while it records, without another tuner, and Go to now
  jumps to the latest part. A finished recording plays, resumes, downloads and casts like any
  other video in its library. A recording still being made can't be cast yet.
- Deleting from Recorded, or from the recording's library page, removes only the file
  WatchMyMedia made, under the Who can delete setting. Don't record it again is ticked, so a
  series doesn't record that episode again. Removing a series keeps its recordings.
- Find ad breaks, under Settings › Live TV › Recordings, is experimental and off by default. It
  looks for the black frames and silence around adverts at low priority, giving way to plays
  and recordings. The breaks it is sure of get a Skip Ad button. Each person's Settings ›
  Playback › Ads choice decides whether they are skipped.
- The server's computer must be awake for a recording to start. The Mac app keeps the Mac awake
  while it records, but can't wake a sleeping Mac for one later.
- Recording has been tried end to end with a stand-in tuner on every app, in simulators and
  emulators. It has not yet been tried with a real HDHomeRun recording two broadcasts at once,
  on real TVs and phones, or onto a network drive, and Find ad breaks' accuracy hasn't been
  measured on real recordings.

## 0.5.7

Admins can import what people have watched on Plex, once or every 15 minutes, and undo it.
Everyone can set their subtitle languages and how videos start in the web app. Setup says more
about each folder and what to do next, Docker keeps its data writable when the host user
changes, and the Mac app gets past a port another app is using.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for Plex imports and the viewings they bring in. To go back
  to an older version, stop any Plex imports and restore the backup you made first.
- Admins can import watched status from a Plex server they own, in the web app under
  Settings › Plex. Sign in on Plex's own page, choose the server's address, then link each
  WatchMyMedia person to a Plex account or Home profile, and the Plex movie and TV libraries to
  yours. Home profiles without a PIN are included; one that can't be read can be left out while
  the others go ahead. Connecting imports nothing.
- Check what will change shows, for each person, what an import would mark. Then choose Import
  once, or Import and keep up to date to check Plex every 15 minutes. Progress, rewatches and
  anything marked unwatched in WatchMyMedia always stay as they are, and nothing is changed or
  played on Plex. Episodes import only where TMDB's episode order agrees with Plex's; the rest
  are listed, not guessed.
- In the preview, Leave this unwatched keeps a title from being marked for that person, in this
  import and later ones. An import can be paused, cancelled or retried, and keeps what it has
  already done. Undo imported watch marks takes back only the marks that
  still came from that import, so anything changed since stays. Each import's results say what
  was applied, kept or skipped, and earlier imports can still be undone.
- Earlier viewings from Plex are under Activity › Imported from Plex, apart from WatchMyMedia's
  own History and Stats, and never count as plays here. They follow each person's watch history
  setting and the server's retention limit, and deleting or clearing them keeps them from coming
  back. Backups leave out the Plex sign-in, so a restored server connects to Plex again.
- In the web app, Settings › Subtitles is now for everyone, under You: preferred languages, in
  order, and how videos start: Off, Forced only (the default) or On, as in the Android, iPhone,
  iPad and Apple TV apps. A video starts with the best subtitle on disk in the first language
  that has one. With On, Automatic download (off by default) gets the exact-file match from
  OpenSubtitles after the video starts, when nothing on disk matches. A subtitle you pick in the
  player, or Off, always wins, and Off stays off when you change audio or quality or cast. The
  shared OpenSubtitles account and download permissions are still for admins, in that page's
  Server subtitle service section.
- In setup, Continue saves the folders you typed; if one can't be used, the others stay saved,
  and you can fix or clear it. Check warns when a folder looks like a single show, or like TV
  chosen as movies, and says what to do when it finds no video files. A
  library's last scan error stays on show until a scan works. TMDB and online subtitles can be
  added later: Home and the libraries tell an admin when posters and details are off and link to
  Settings › General. Done no longer starts a second scan.
- Docker: `deploy/docker-compose.yml` stops with a message when `MOVIES_DIR` or `TV_DIR` isn't
  set in `deploy/.env`, rather than mounting a made-up path. With only movies, point `TV_DIR` at
  an empty folder (or the other way round). After changing `PUID` or `PGID`, the next start gives
  the new user the existing `/config` and `/transcode`.
- The Mac app opens setup in the browser on its first launch, and Finish setup… stays in the
  menu until a library or tuner is saved. If another app is using the server's port, the menu
  says so: Use another port… picks a free port and remembers it, or close the other app and
  choose Restart Server. Until then the menu's browser links stay off, so they never open the
  other app.
- Plex imports have been tried with a stand-in Plex server and the subtitle settings with a
  stand-in subtitle service, not yet with real Plex or OpenSubtitles accounts. Setup, Plex and
  subtitles have been tried in a browser, on a desktop and at phone width, and casting with Off
  not yet on a real Chromecast or Google TV.

## 0.5.6

The iPhone and iPad apps cast to a Chromecast or Google TV, download a whole season and open
downloaded episodes offline. The iPhone, iPad and Apple TV apps keep each person's subtitle
choices on the server and explain an empty Home. Admins can reset another person's password.

- The server's database is the same as 0.5.5's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- Admins can reset another person's password in the web app, under Settings › Users › Reset
  password, from an allowed admin network. Enter the new password twice (at least 8 characters)
  and share it with the person. They are signed out of every browser and device, and pending
  device approvals are cancelled; their watch history and settings stay. The admin stays signed
  in. Your own password is still changed under Settings › Account & devices.
- The iPhone and iPad apps cast to a Chromecast or Google TV, on a server with casting on
  (`cast.enabled`, the default). The Cast button opens Google's device chooser. With a TV
  connected, a film or episode you pick plays on the TV; in the player, Cast moves what's playing
  to the TV at the same position, audio, subtitles and quality, once the TV has started it. If
  the TV can't start it, it keeps playing on the phone. A bar at the bottom opens the TV's
  remote: pause, seek, Skip, Next Episode, audio, subtitles, quality, volume, Stop casting and
  Disconnect. Disconnect leaves the TV playing; Continue on this device brings it back where it
  was. Live TV channels cast too, from a 0.5.4 server or newer. A downloaded file keeps playing
  on the phone, and AirPlay works as before. The first tap on Cast asks for Local Network access.
- On iPhone and iPad, a season's menu on the show page has Download season. It shows how many
  episodes, their size at the chosen quality and the space left, and keeps at least 1 GB free.
  Episodes already downloaded or queued, and those not on disk, are left out. If some fail, the
  rest stay, and Retry adds only the missing ones.
- A downloaded episode's page opens offline, with the season's other downloaded episodes,
  Play or Resume, and watched marks that reach the server when it's back. A downloaded copy
  offers audio and subtitles, not a streaming quality it can't change.
- Settings › Subtitles on iPhone and iPad, and Subtitles in the Apple TV app's Settings, keep
  each person's preferred languages, in order, and how videos start: Off, Forced only (the
  default) or On, from a 0.5.6 server. The first time, the device's language is suggested, and
  saved only if you choose it. A video then starts with the best subtitle on disk in the first
  language that has one. A subtitle you pick in the player, or Off, always wins.
- With On, Automatic download (off by default) gets the exact-file match from OpenSubtitles in
  your first language when nothing on disk matches. It starts after the video does and switches
  the subtitle on when it's ready, on the server's OpenSubtitles quota and its download
  permissions, at most once per play. It works when playing on the iPhone, iPad or Apple TV, not
  while casting. Offline, a downloaded copy uses only the subtitles it holds.
- A cast from the iPhone or iPad starts on the TV with the same subtitle preferences, and keeps
  Off when the TV reloads. The web app and the Android app, and their casts, keep their own
  subtitle choices, as before.
- When Home on iPhone, iPad or Apple TV is empty, it says why: the server has no libraries yet,
  a scan is running, a library couldn't be read, or a scan found nothing. Admins get Open the
  web page (its address on Apple TV); others are told to ask the person who runs the server.
  Check again looks again.
- The iPhone, iPad and Apple TV apps no longer turn down a reply from a newer server because of
  a value they don't know yet; they leave out what they can't use.
- watchmy.media's privacy policy now says what subtitles, Live TV listings, downloads and casting
  send, and where.
- The iPhone, iPad and Apple TV apps are 1.5.6.
- Casting from the iPhone and iPad, Download season, offline episode pages and subtitle
  preferences have been tried in simulators, with test servers and a stand-in subtitle service,
  not yet on real iPhones, iPads or Apple TVs, with a real Chromecast or Google TV, or with a real
  OpenSubtitles account. Resetting a password has been tried in Chromium only.

## 0.5.5

A Recently added card for one new episode opens that episode, and the episode's menu has the
show's actions, in the web app and the Android, iPhone, iPad and Apple TV apps. A busy Mac no
longer starts with transcodes capped at 1080p.

- The server's database is the same as 0.5.4's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- When Recently added has one new episode of a show, its card ("S02E03") opens that episode's
  page rather than the show's, on Home and in the TV Shows library's Recently added row, from a
  0.5.5 server. Cards for a season, the complete series or several episodes open the show as
  before, and so does every card from an older server.
- The episode page's ⋯ menu (More on TV) has the show's actions under the show's name: Mark
  Season N watched or unwatched; Mark show watched or unwatched, when more than one season is on
  disk; Request missing seasons, where the show page offers it; and Show or Hide missing
  episodes, the same remembered switch as the show page's. On Android TV and Apple TV it also has
  Cast & details. The apps leave these out while offline.
- In the web app, with Show missing off, the episode page's season row lists the episodes on disk
  and those still to air, as the apps do. It used to list every episode. On Android TV, the
  episode page's Seasons row lists the same seasons as the show page, not every season TMDB
  knows.
- The server's start-up 4K test now times only the conversion's frames, at normal priority. It
  used to count starting ffmpeg too, at low priority, so a busy machine fell under the 48 fps bar:
  an M5 Mac that measured 39 to 51 fps under load with 0.5.4 measures 72 to 75 fps now. The test
  runs again at the first start after updating, so a Mac held at 1080p by a busy start is tested
  again.
- The server's quick checks of encoders, decoding and tone mapping run at normal priority too.
  On a very busy Mac they used to time out, which left transcodes in software at up to 1080p,
  with no hardware decoding or tone mapping.
- On a Windows server, Settings › Transcoding lists the GPUs by name: NVIDIA by CUDA index, Intel
  and AMD by DirectX index. A name doesn't mean the GPU can transcode; the server's tests still
  decide. Default GPU and typing an index still work, and are the choices on other platforms.
  `watchmymedia gpu-adapters` prints the list.
- A Windows tray app and installer, for Windows 11 25H2 or later on x64, are still being built
  and are not in this release.
- The iPhone, iPad and Apple TV apps are 1.5.5.
- Opening an episode from Recently added has been tried in browsers, emulators and simulators,
  not yet on real phones, tablets, iPads or TVs, or with a real Sonarr or Seerr. The new 4K
  timing has been measured on an M5 Mac only. Choosing a GPU by name hasn't been tried on a real
  PC with NVIDIA, Intel or AMD graphics.

## 0.5.4

Live TV casts to a TV, and the guide has favourite channels, search and reminders, in the web app
and the Android, iPhone, iPad and Apple TV apps. Admins see Activity from anywhere, and Home's
banner is picked for the person looking.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for favourite channels, reminders and searching the
  listings. To go back to an older version, restore the backup you made first.
- A Live TV channel casts to a Chromecast or Google TV from the web app's player and from the
  Android phone and tablet app, from a 0.5.4 server. The player becomes the TV's remote: the
  channel's banner, Ch− and Ch+, the channel list, Pause, Go live, Quality on the TV, Continue on
  this browser or phone, and Stop casting. While a TV is connected, Watch in the guide casts, and
  on Android so does Watch on Home. The tuner moves from the browser or phone to the TV, so a cast
  uses one tuner, not two. A TV that can't play Live TV says so, and the channel keeps playing
  where it was.
- On an Android TV or Google TV with the WatchMyMedia app, a cast channel plays in the app, as the
  person who cast it. The iPhone, iPad and Apple TV apps play Live TV on a TV through AirPlay, as
  before.
- With listings on (Settings › Live TV › Guide listings), each person can star channels in the
  guide. A Favourites filter comes first once there is one, with the favourite channels in channel
  order, listings or not. Stars and reminders are each person's own and show on every device they
  sign in to.
- Search listings in the guide finds programmes on now and later, soonest first, and the Search
  page has an On Live TV group. A result opens the guide at it.
- Remind me on a later programme sends a notice before it starts: 5 minutes before by default, or
  1, 10, 15 or when it starts, in Settings › Playback on the web and Settings › Live TV in the apps.
  The web app shows a banner in an open WatchMyMedia tab, or a notification while the tab is in the
  background; nothing comes with no tab open. The Android, iPhone and iPad apps send a
  notification that opens the channel. Android may deliver it up to 10 minutes late, or
  later while the phone or tablet is idle. Android TV and Apple TV show a banner in the app.
- When a listings refresh moves a programme, its reminder follows it to the same episode within
  3 hours and says Moved. One that has gone from the listings says No longer in the listings.
- With an older server, Live TV in the apps works as in 0.5.3.
- Admins see Activity (now playing, history, statistics and downloads) from anywhere they sign
  in, not only from the home network or tailnet. Stopping a play, deleting history and revoking a
  download still work only from there (`network.admin_networks`). So an admin's password used
  from outside also shows the household's viewing and the addresses of their devices.
- Home's banner is now a new episode for the person looking: aired in the last two weeks, on
  disk, and not watched or started. It comes from a show they watch first, then from the show
  whose episode arrived last, so it moves on as episodes arrive. Without one it is the newest movie
  they haven't watched, then the newest show. Every app shows the new pick with no update.
- Transcodes go above 1080p only when the server's start-up test of a whole 4K HDR-to-SDR
  conversion (decode, tone mapping and encode) runs at 48 fps or more. It used to test the encoder
  alone. Apple Silicon lands near that line: an M5 Mac measured 46 to 51 fps, so a Mac busy when
  the server starts may transcode at up to 1080p until the test is run again. Settings › Transcoding
  shows the result, the encoder in use, and Probe details with what passed and what failed; Check
  again reruns the tests. `watchmymedia probe-transcoder` prints the same tests as JSON, without
  opening the library or starting the server.
- On a server with more than one GPU, an admin can choose the one that transcodes in Settings ›
  Transcoding: a CUDA index for NVIDIA, or a DirectX adapter index for Intel and AMD on Windows. Or
  set `transcode.device` (`WATCHMYMEDIA_TRANSCODE_DEVICE`). Streams already playing keep their
  GPU.
- Burning in subtitles no longer fails for a file whose path has an apostrophe.
- On a Windows server, a transcode's playlist is no longer read half-written, or left without its
  end when Windows refuses to replace it while it is being read. Settings' folder examples,
  network paths and share permissions are worded for Windows there. A Windows tray app and
  installer are being built and are not in this release.
- On iPad, Settings opened from the profile button no longer has every row disabled when the
  server has Live TV.
- The iPhone, iPad and Apple TV apps are 1.5.4.
- Casting Live TV has been tried with the receiver in a desktop browser and from emulators, not
  yet on a real Chromecast, Google TV or Cast Connect TV. Reminders have been tried in browsers,
  emulators and simulators, not yet on real phones, tablets or TVs. Choosing a GPU hasn't been
  tried on a real PC with NVIDIA, Intel or AMD graphics.

## 0.5.3

The iPhone and iPad app downloads movies and episodes to watch offline, and WatchMyMedia has a new
logo, a white film reel.

- The server's database is the same as 0.5.2's, so updating needs no backup to go back, though
  one never hurts: Settings › Backups › Back up now, or `watchmymedia backup`.
- People can download movies and episodes to watch offline in the iPhone and iPad app, from a
  0.5.0 server, when Settings › Users › Who can download lets them (admins only by default). The
  Apple TV app has no downloads.
- On a movie's or an episode's page, Download shows the size at the quality chosen in Settings ›
  Downloads. Its sheet lists each quality (Original, 1080p, 720p or 480p) with its size, the
  audio track and subtitles, Wi-Fi only and the space free, and won't start a download that
  would leave less than 1 GB.
- Settings › Downloads shows the space used and what is on the device, removes downloads, and
  sets the quality and Wi-Fi only. At the first download the app asks to send notifications, to
  say when one has finished or couldn't download.
- With no connection to the server, Home says you're offline and shows Continue watching and
  what is on the device, which plays from there. Where you left off and Mark watched reach the
  server when the app is back online, and the newest change wins. A download revoked in Activity
  › Downloads is deleted from the device the next time it connects, and signing out deletes the
  downloads.
- The logo is now a white film reel: in the web app, the Mac app's icon and menu bar, and the
  Android, iPhone, iPad and Apple TV apps' icons.
- The iPhone, iPad and Apple TV apps are numbered one major version ahead of the server, as the
  App Store needs a version above the app's first, 1.0: this release is 1.5.3 there.
- Downloads on iPhone and iPad have been tried on simulators against a test server. Downloading
  with the app in the background or closed, nearly full storage and very large files are still to
  try on real devices.

## 0.5.2

Live TV has programme listings: what's on now and next, two days ahead, with pictures, in the web
app and the Android, iPhone, iPad and Apple TV apps.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for listings and their TMDB matches. To go back to an older
  version, restore the backup you made first.
- Listings are off until an admin turns on Get listings in Settings › Live TV › Guide listings.
  Then the server fetches SiliconDust's guide, the one the HDHomeRun app uses, about once a day:
  two days ahead, or fourteen with SiliconDust's DVR subscription. Only the server contacts
  SiliconDust, and nothing about who watches what is sent. Refresh now fetches at once, four
  times a day.
- The server proves the tuner with the code it reads from the tuner for each fetch. Tuner
  firmware too old to have one, such as `20170815`, needs updating in the HDHomeRun app; until
  then Settings says so, and an admin can enter the email of an HDHomeRun DVR account instead.
- Listings match channels by number. Settings lists each channel's match, flags one whose name
  disagrees with the guide's, and can hide one channel's listings. A channel the guide doesn't
  list shows "No listings" and still plays, and listings more than 36 hours old are marked out of
  date. Without listings, the guide looks and works as in 0.5.1.
- Programmes show their title, episode, times, New, Live and HD, categories and description, the
  show's picture where there is room, and channel logos. Pictures are fetched from SiliconDust on
  first view and kept in the data folder's `live-tv-art`, up to 256 MB; turning listings off
  deletes them and the listings.
- With TMDB configured, and unless an admin turns off TMDB pictures and descriptions, the selected
  programme shows the episode's still or the movie's backdrop, credited to TMDB, and an overview
  where the guide's description is missing or the same on every episode. Only a programme matched
  strictly to the same episode or film gets them; news, sport and shopping are never looked up.
- In the web app, the guide fills its grid with programmes, with the selected programme's picture
  and details beside it, and the player's channel banner and mini guide say what's on now and
  next.
- In the apps, from a 0.5.2 server: the guide's programmes, with details in a sheet on phones, a
  panel beside the grid on tablets and iPad, and above the grid on Google TV and Apple TV; Home's
  On now row and the channel list with each programme's picture and time left; and what's on now
  and next in the player's banner. With an older server, Live TV in the apps works as in 0.5.1.
- Tried with an HDHR4-2US on firmware `20260313` in one market, where the listings matched the
  stations' own schedules. The apps' guides have been tried on emulators and simulators, not yet
  on real TVs.

## 0.5.1

The setup wizard keeps the library folders you enter, the web player shows seek thumbnails, and
Live TV comes to the Android, iPhone, iPad and Apple TV apps.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, to keep why a library's last scan failed. To go back to an
  older version, restore the backup you made first.
- The setup wizard adds the Movies and TV folders you typed or picked when you choose Next. Before,
  only each card's Add library saved its folder: Next dropped one that wasn't added, and with a
  Live TV tuner saved, setup could finish with no library and not come back. What you entered is
  kept if you reload the page or go back a step, and a folder that can't be added keeps its error
  on its own card.
- The folder check in setup and Settings › Libraries counts video files three folders down, so a
  TV folder laid out as Show › Season 1 › episode no longer reads "0 video files".
- A library's folder can no longer be inside another library's folder or hold one, which listed
  the same files twice. A folder that only starts with the same name, such as `/media/Movies2`
  beside `/media/Movies`, is fine.
- The folders in `config.yaml` (`libraries:`) and `WATCHMYMEDIA_MOVIES_PATH` and
  `WATCHMYMEDIA_TV_PATH`, which the Docker image sets to `/movies` and `/tv`, become libraries
  only on a new server, and only folders that exist and hold something; until one does, each start
  tries again. Before, they were added at every start: a library you removed came back, a renamed
  one got its old name back, and a container with no `/tv` mount still got an empty TV Shows
  library. A server that already has libraries doesn't read them again. Add and change libraries
  in Settings › Libraries.
- Entering a TMDB API key while TMDB can't be reached now says so, instead of saying TMDB rejected
  the key.
- The web player shows seek thumbnails: hover over the seek bar or drag along it to see that point
  of the video, with its time. A drag seeks when you let go. The server has made the thumbnails in
  the background since 0.4.7.
- The web player and Cast tell the server which kinds of HDR the screen shows (HDR10, HLG, and
  Dolby Vision where the browser or TV plays it), as the Android app does since 0.4.7, so HDR
  plays as it is only on a screen that shows it.
- The iPhone and iPad show seek thumbnails while you drag the scrubber, from a 0.4.7 server. When
  a 0.5.1 server remuxes or transcodes a video for Apple TV, it gives the player a track made
  from the thumbnails for the system scrubber; not yet checked on a real Apple TV.
- Live TV in the apps: people allowed to watch on a 0.5.0 or later server can browse channels and
  watch on Android phones, tablets and Google TV, and on iPhone, iPad and Apple TV, with channel
  up and down, pause and Go live. While the server offers you Live TV, it takes Settings' place
  in the phones' bottom bar, and Settings opens from your account picture. Closing the player or
  signing out frees the tuner.
- The Android app shows seek thumbnails on phones, tablets and TVs, and follows the playback
  settings 0.5.0 saved: Match frame rate and Audio passthrough on TV, Subtitle size, and quality
  on mobile data. Phones and tablets follow the system caption style, and space, K, J, L and the
  arrow keys work on a keyboard.
- The iPhone, iPad and Apple TV apps tell the server which kinds of HDR the screen shows, as
  Android does, and from a 0.4.7 server play 10-bit HEVC that isn't HDR without a transcode on
  any screen.

## 0.5.0

Live TV from an HDHomeRun antenna tuner in the web app, downloads to watch offline on Android
phones and tablets, and an Android app that starts faster and runs more smoothly.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for downloads and Live TV. To go back to an older version,
  restore the backup you made first.
- Watch antenna channels from an HDHomeRun in the web app. Run the channel scan in the HDHomeRun
  app, then in Settings › Live TV enter the tuner's local address, test it and add it; choose
  Refresh channels after you change its lineup. The server must reach the tuner on ports 80 and
  5004. A server with only a tuner can finish setup without a Movies or TV folder.
- Live TV starts admin-only. Admins choose who may watch, hide channels, and turn off or remove a
  tuner. The guide shows each channel's number and name, without programme listings for now, and
  leaves out protected channels.
- The live player offers quality up to 1080p, channel up and down (arrow keys or Page Up/Down), a
  mini guide (G), pause and Go live. Each viewer takes one tuner and one of the server's
  transcode slots, even when two watch the same channel. Closing the player frees the tuner at
  once; it is also freed after five minutes paused, and within a minute when a browser goes away
  without closing the player. After four hours without input the player asks whether you are
  still watching.
- Live viewers have their own place in Activity › Now playing, where an admin can stop one, and
  Live TV adds nothing to History or Continue Watching. The menu bar app keeps the Mac awake
  while someone watches. It has been tried on an HDHR4-2US with Chrome, not yet with Safari.
  Listings, recording, captions, a choice of audio track, the apps and Cast come later.
- People can download movies and episodes to watch offline in the Android app on phones and
  tablets (not Android TV), from a 0.5.0 server. Settings › Users › Who can download decides who
  may: no one, admins only (the default) or everyone with an account. Activity › Downloads lists
  every download, and Revoke removes one from its device the next time it connects.
- A download that needs converting runs ffmpeg at low priority, one at a time
  (`transcode.max_download_sessions`), and gives its slot to anyone who starts watching. What
  someone watches offline counts toward what is watched and where they left off once the device
  is back online, and the newest change wins. Downloads add nothing to History.
- On Android, download a movie, an episode or a whole season, at Original quality or 1080p, 720p
  or 480p, over Wi-Fi only if you like. Downloads takes Search's place in the phone's bottom bar
  (Search stays at the top) and joins the tablet's rail. With no connection to the server, Home
  shows what is downloaded and it plays from the device. Signing out deletes the downloads.
- The Android app shows its first screen about 0.3 seconds sooner, and the player no longer
  redraws the whole screen four times a second. Posters no longer hold up a page's other
  requests, and the TV library keeps a whole page ready ahead of the remote.
- Android Home and Library show the page's outline while loading instead of a spinner, Mark
  watched shows at once, and Android TV's Watch Next row keeps up with the server. The TV movie
  page can report a problem, as the episode page does.
- Android marks a server reached over plain http from outside the local network as Not
  encrypted. TalkBack reads each card's title once, progress as "45% watched" and the seek bar
  as "12:34 of 45:00", and text fields have clearer outlines.
- New Android playback settings are saved but not used yet: quality on mobile data on phones and
  tablets, and Match frame rate, Audio passthrough and Subtitle size on TV. The player follows
  them in a later version.
- Activity's transcoder card counts only running transcodes; it could read "3 of 1" before.

## 0.4.7

A faster, steadier server, seek thumbnails made ahead of time, HDR sent only to screens that
show it, and fixes across the server and the Android app from a review of both.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for seek thumbnails and Plex. To go back to an older
  version, restore the backup you made first.
- If `transcode.dir` points at a shared folder such as `/tmp` or `/dev/shm`, update soon: older
  servers emptied that whole folder every time they started. The server now keeps its files in
  a `watchmymedia-sessions` folder inside it and clears only that, and the session folders older
  versions left.
- The server makes seek thumbnails in the background, a small picture every 10 seconds of each
  video, for the players to show while you scrub. No player shows them yet; the apps and the web
  player follow. They take about 2 MB per hour of video, in `<data_dir>/trickplay`, which
  backups leave out. The job runs at low priority and pauses while anything is playing and while
  the disk has under 5 GB free. Its first pass reads every file once, which for a large library
  on a NAS takes days. Settings › Transcoding shows how far it has got and what it takes on
  disk, turns it off and deletes the thumbnails.
- HDR video goes only to screens that show HDR. A device that could play 10-bit HEVC but had no
  HDR screen could be sent the HDR video, which looked washed out; it now gets a transcode to
  SDR.
- The Android app tells the server which HDR and Dolby Vision each phone, tablet and TV really
  shows, leaving out formats turned off in the display settings on Android 14 and later. 10-bit
  HEVC that isn't HDR plays without a transcode on any device that decodes it, and Dolby Vision
  is kept only where the device plays that profile (5, 7 or 8); elsewhere the file's HDR10 base
  plays, or a transcode. This needs a 0.4.7 server; with an older one the app plays as before.
- Dolby Vision profile 5 transcodes get their colours right with the ffmpeg in the macOS and
  Windows releases. Settings › Transcoding says whether your server's ffmpeg can, under Dolby
  Vision 5 tone mapping; where it can't, the transcode plays with the colours off and says why.
  The next scan reads Dolby Vision files again once, for the details this needs.
- Pages load faster. On a large library Home takes about a third of the time it did, and library
  pages and Continue Watching less too. Deleting a library of 3,000 files takes 80 ms instead of
  7 s, scans write in batches, and direct play uses less CPU.
- The server starts answering in about a third of a second instead of one and a half, and checks
  its encoders in the background.
- A transcode no longer runs a whole film ahead: it pauses 4 minutes past where you are watching,
  which frees its place for someone else, and goes on when you catch up.
- Stopping or restarting the server stops its ffmpeg too, and after a crash the next start stops
  any ffmpeg left running.
- Saving no longer fails now and then with "database is locked".
- The web app no longer signs you out 30 days after you signed in while you keep using it.
- When TMDB times out, its API key no longer shows up in the log or in files' match errors, and
  updating removes keys already stored there.
- A Radarr, Sonarr or Seerr that is switched off no longer slows movie and season pages by 2–4
  seconds. Their API keys are never sent on through a redirect: an app address that redirects to
  another host or port is now refused, and the error says which address to enter instead.
- Behind a proxy in `network.trusted_proxies`, a request whose `X-Forwarded-For` doesn't end in
  an address now counts as an internet client. A request from the proxy with no header still
  counts as the proxy's own machine, so the menu bar app works behind a proxy on the same Mac.
- Radarr and Sonarr webhooks for files with accents in their names no longer add them a second
  time on macOS, or miss them on Linux.
- Backups can only be read by the account the server runs as.
- The groundwork for importing watch status from Plex is in the server: it can connect a Plex
  server you own and preview an import, but no screen shows it yet, nothing imports and nothing
  is written to Plex. The new `plex-credentials` folder in the data folder stays empty until
  then, and backups leave it out.
- On Android TV, Switch server works every time, not just the first, and signing out shows a new
  sign-in code instead of "Code accepted. Signing in…".
- The Android phone's Library keeps your place when something changes or you pull to refresh.
- On Android, the notification's and a headset's controls are play and pause only, as on the
  iPhone: previous, next and speed there skipped the app's watch reports and could jump to the
  wrong place. Playing from the notification after the app has been in the background reports
  progress again.
- If Android loses the key that protects a saved sign-in, the app signs that account out instead
  of staying signed in with every request failing.
- The Android app keeps sign-ins on the server they belong to: the player sends its sign-in only
  to the server's own addresses, signing in follows no redirects, and nothing follows a redirect
  between http and https. An http address that moves to https on the same host is now saved as
  https, which fixes signing in through it.
- A `watchmymedia://play` link plays only if the TV's own Watch Next row made it; any other opens
  the movie's or episode's page.
- On Android 17, dismissing the question about local network access no longer counts as turning
  it off: the app asks again at the next start, and a cast that comes in while it asks waits for
  the answer.
- The Android phone and TV apps word things alike, as the Apple apps do: a 3840×1600 file is 4K
  on both, libraries sort by title first, a show you've watched opens on its first season, and a
  mark says "Marked as watched". Dates and counts are in English everywhere.
- On Android tablets with Android 16 or later, which ignore it, the player no longer shows a
  rotation lock.
- The chosen season, the library's sort and filters and the search query stay put when Android
  closes the app in the background.

## 0.4.6

Requests through Radarr, Sonarr and Seerr, a page for every episode, and layouts for Android
tablets and the iPad. There was no 0.4.5 release; everything since 0.4.4 is here.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version adds to the database, for the integrations, requests and watch status below. To
  go back to an older version, restore the backup you made first.
- Connect Radarr (5 or later) and Sonarr (4.0.6 or later) under Settings › Integrations. Path
  mappings tell the server where it finds the folders an app names, when the app sees them
  under other paths, as an app in a container does. Connect webhook has the app tell the server
  what it imports, upgrades, renames or deletes, so those files are scanned at once and match
  the movie or series the app has them as, whatever they are called.
- People can ask for what isn't in the library: a movie from Search, or seasons from Show
  missing on a show's page, in the web app and the Android, iPhone, iPad and Apple TV apps.
  Admins pick where each library's requests go (a root folder and quality profile). Admins'
  requests go straight through; everyone else's wait for an admin in Settings › Inbox, unless
  *Everyone's requests go straight through* is on. Everyone follows their own under Settings ›
  Your requests. Sonarr downloads only the episodes the library doesn't have.
- Show missing lists the episodes that aren't on disk and why: downloading (with progress),
  requested, monitored, not monitored or not aired yet. Admins can have Sonarr search for or
  monitor a season.
- Report a problem on a movie or an episode sends it to the Inbox with the file's name, codecs
  and resolution.
- If you run Seerr, connect it under Settings › Integrations and link each person's Seerr
  account under Settings › Users. Requests then go through the linked account, with its
  permissions, quotas and approval, and people without a link can't request. Admins approve
  them in Seerr, which the Inbox links to. Requests made before Seerr was connected stay in the
  Inbox.
- Admins can delete movies, shows, seasons and episodes that Radarr or Sonarr manage, and
  replace a file that has a problem: the app blocklists the release it came from when it can
  tell which, deletes the file and searches again. The confirmation names the files that go and
  whether they go to the app's recycling bin, and watch history stays. WatchMyMedia never
  deletes a file itself, and leaves alone files no connected app manages.
- Who can delete, under Settings › Users, lets everyone with an account delete episodes and
  movies too. Shows, whole seasons and Replace file stay with admins, and the server logs who
  asked for each delete.
- Every episode opens on its own page, in the web app and every app: Play first (or Resume and
  From the start), Mark watched, the previous and next episodes, the rest of the season and the
  show. Its menu has Report a problem, Replace file and Delete episode. Home's episode cards,
  Search, the show page's episode rows and, on the web, Activity open it. Continue Watching
  still plays straight away, and old links to an episode on its season go to its page.
- Android tablets and the iPad have layouts of their own: a navigation rail and two panes on
  Android, and on both, Home, Library, Search and the show and movie pages laid out for the
  width. The episode page shows its season alongside, the Inbox has a list beside the request,
  and the player turns to portrait with its track and quality choices at the side.
- The apps offer requests, Show missing, Report a problem and deleting on servers from 0.4.6
  on. With an older server they work as before.
- The Android app is a third of the size it was: 6 MB, down from 19 MB.
- The server now keeps a note of every watch status set on it, so that a later import, such as
  one from Plex, never overrides a choice made here. Nothing imports yet. Updating also clears
  watch status left behind by movies and episodes that no longer exist, which nothing showed.

## 0.4.4

A security release, from a review of the server, the apps and casting. Each part keeps working
with older versions of the others, so the server and the apps can be updated in any order.

- Back up before updating the server: Settings › Backups › Back up now, or `watchmymedia backup`.
  This version changes how accounts are numbered, and once it has started, an older server can't
  use the database. To go back to an older version, restore the backup you made first.
- A deleted account's number is never given to a new account. A new account could get a deleted
  account's number, and with it that account's devices waiting for approval and its watch
  history. Deleting an account now also deletes its watch history and statistics.
- If your server is behind a reverse proxy that isn't in `trusted_proxies`, such as one on
  another machine on your network, or SWAG in Docker in front of a server outside Docker, the
  people coming through it now count as internet clients. Until now they took the proxy's
  address, which is on your network, so they all passed the local-network check for admin
  settings (0.4.2 fixed this for a proxy on the same machine only). Admins coming through such a
  proxy can't change settings until you add its address to `network.trusted_proxies` in
  `config.yaml`, or to `WATCHMYMEDIA_TRUSTED_PROXIES`. The server's log names the address to add.
- Behind SWAG with `deploy/docker-compose.swag.yml`, the server now trusts SWAG's own address
  rather than its whole Docker network, which let any container on that network pass as a
  forwarded client. In `deploy/.env`, replace `WATCHMYMEDIA_SWAG_SUBNET` with
  `WATCHMYMEDIA_SWAG_PROXY_IP`, SWAG's address on that network (README, "With SWAG"). The new
  compose file doesn't start without it.
- Library scans skip video and subtitle files that are symbolic links, and the server only
  streams files inside a library's folders. Titles whose files are symlinks leave the library at
  the next scan: replace the links with the files, or add the folders they point to as library
  folders.
- At most two password checks run at once, and one at a time for each account and address, so
  sign-in attempts can't pile up work on the server. Extra attempts are told to try again shortly.
- Changing a password cancels the devices waiting for approval to sign in to that account, and a
  device that has been signed out stops getting live updates straight away.
- At most two subtitle conversions run or wait at once, and a request for a subtitle track the
  file doesn't have is refused before ffmpeg starts. Requests while the server is busy are told
  to try again.
- History exports to CSV escape the cells a spreadsheet would run as formulas.
- The Android, iPhone, iPad and Apple TV apps tie a saved sign-in to the address it was made at.
  If a saved server turns up at another address, even one that says it is the same server, the
  app asks you to sign in again instead of sending your sign-in there. Requests and play reports
  stay with the account and server that started them, so switching accounts mid-play no longer
  records the rest of the play to the new account.
- AirPlay from the iPhone and iPad uses the address you signed in at. If your Apple TV can't
  reach the server's public address, sign in at its address on your network.
- The Android app uses HTTPS for a public host name typed without `http://`. Type `http://` to
  use plain HTTP; addresses on your network work as before.
- Watch Next on Android TV and Google TV shows only the signed-in account's titles and is
  cleared when the account changes. Entries left by older versions are removed the first time
  the app starts.
- Casting no longer shares the cast's sign-in with the other phones and computers that join it.
  They can still see and control what's playing, but may not show its artwork.
- `SECURITY.md` in the repository says how to report a security problem privately.

## 0.4.3

- Automatic quality in the Android phone and TV apps and the iPhone, iPad and Apple TV apps,
  as in the web player since 0.4.2. Automatic is first in the player's quality menu and in
  Settings, and it is the default for anyone who hasn't picked a quality. When the connection
  can't keep up, the app steps down mid-play, carrying on from the same moment, and says
  "Lowered to 720p for your connection." The player shows the step it's at, such as
  "Auto · 720p". The apps offer Automatic on servers from 0.4.2 on; on an older server, a
  saved Automatic plays as Original.
- The apps have the 360p · 1 Mbps quality too. If a video still stalls at 360p, the app says
  once that the connection is too slow to play it smoothly.
- Casting at Automatic: the TV steps down the same way, and the Cast remote in the web app and
  the Android app shows the step it's at.
- Changing quality in the apps, or anything else that makes them reload the video, no longer
  stops the picture. The video keeps playing until the new stream is ready, and the new stream
  starts where the old one got to.
- Activity shows the stalls and start-up time that the Android and Apple apps measure, and
  their measured speed when the server converts or remuxes the video, as it already did for the
  web player.
- The apps check the server's version when they start. A server updated after you signed in
  used to keep its old version on the device, so its new features, such as Automatic, didn't
  show until you signed in again.
- The A–Z bar on All shows and All movies jumps to any letter. It only knew the titles on the
  page you were on, so on a large library only the first few letters could be clicked, and the
  later ones had to be reached with the pager.

## 0.4.2

- If your server runs outside Docker on the same machine as its reverse proxy, as the menu bar
  app or the server binary behind Tailscale Serve or behind SWAG in Docker Desktop, add
  `trusted_proxies: [127.0.0.1, "::1"]` under `network:` in `config.yaml`, or set
  `WATCHMYMEDIA_TRUSTED_PROXIES=127.0.0.1,::1`. Behind SWAG in Docker Desktop, also add
  `admin_networks: [local, "!192.168.65.0/24"]`, because Docker Desktop makes every visitor
  look as if they're on your network (README, "Server outside Docker"). Until now, everyone
  coming through such a proxy looked like the machine itself: they all passed the
  local-network check for admin settings, and history recorded every play as 127.0.0.1. They
  now count as internet clients, so admins coming through the proxy can't change settings
  until the line is added. The server's log names the address to add. Servers in Docker are
  not affected.
- Automatic quality in the web player. Automatic is first in the quality menu and is the default
  for anyone who hasn't picked a quality. It starts as high as your connection has carried before, and when
  the connection can't keep up it steps down mid-play, carrying on from the same moment. The
  player shows the step it's at, such as "Auto · 720p". The Android, iPhone and TV apps get
  Automatic in a later release.
- A new 360p · 1 Mbps quality, for slow connections.
- Activity shows an Automatic play as "Automatic · 720p" with each step down and its reason, and
  the player's measured speed and stalls. History keeps the steps down.
- Casting plays videos with Dolby Digital Plus (E-AC3) or Dolby Digital audio. TVs said they
  could take that audio, got it alongside the video, and stopped with "The TV could not play
  this stream." as soon as it started; they now get AAC. The fix is in the TV side of casting,
  which every server version already uses. If a cast still fails, the TV's message now
  includes an error code.
- Casting keeps surround sound. Dolby Digital and Dolby Digital Plus now reach the TV as an
  audio track of their own, which the TV passes on to a soundbar or receiver, instead of being
  converted to stereo AAC. Servers before this one still send those TVs AAC.
- HLS playlists name the codecs they carry, so players no longer have to guess them.
- Videos whose picture starts a moment after their sound, which is common in recordings, play
  when the server converts or remuxes them. They used to fail after 30 seconds, and the phone
  app said it couldn't play them. Seeking back more than two minutes while a conversion is
  still running no longer fails the same way.
- On a Mac, the server keeps one file open for each library folder instead of one for every
  file. On a large library it could fill the Mac's open-file table, which made ffmpeg fail
  with "too many open files in system". A library on a drive that was ejected
  now shows that it isn't being watched; it is watched again after a restart.
- Show pages load much faster on large libraries, and so does the TV app's Unmatched screen,
  which opens many shows at once.
- The phone and TV apps no longer reload the screen they're showing every 15 seconds, which
  slowed the server for everyone. Apps already installed stop as soon as the server is
  updated.
- Signing in to the phone app with a code: once you approve the code on the server's link page,
  it tells you to go back to the app and has a Back to the app button, instead of leaving you in
  the web app. The web app has search on phones. An admin whose server has no libraries yet can
  approve a TV's code without being sent to setup and losing it.
- The Android and iPhone apps, on a server with no accounts yet, open its web page to create
  the first one, instead of a sign-in form that could only say "Wrong name or password".
  Server versions no longer read "vv0.4.1", and the iPhone app's Settings shows its build
  number once.

## 0.4.1

- Casting from the Android app finds your TVs. The Cast button's device list stayed empty on
  every phone; on Android 17 it now opens the system's own device picker, which needs no local
  network access.
- Settings → General no longer fails with "Something went wrong!" when the server has no
  address a TV can reach, such as a server bound to 127.0.0.1 behind a reverse proxy. The
  Casting card says so instead.

## 0.4.0

- Many more files match their show or film: names with accented letters, files named
  differently from their folder, same-name shows from different countries, and more ways of
  numbering episodes. Unmatched files are retried every day, so episodes TMDB adds later are
  picked up.
- The Unmatched screen says when a file has no season and episode numbers, instead of that
  TMDB found nothing.
- Settings → General can check for a newer release and links to its download.
- The menu bar app shows its version at the top of its menu.
- The Mac app's build number comes from its version, so updates are always seen as newer.
