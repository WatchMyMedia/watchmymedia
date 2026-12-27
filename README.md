<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/export/logo/mark-dark.svg">
    <img src="brand/export/logo/mark-light.svg" width="96" height="96" alt="">
  </picture>
</p>

<h1 align="center">WatchMyMedia</h1>

<p align="center">
  A free, open-source media server and DVR for your own movies, TV shows and live antenna TV,
  with apps for TVs, phones, tablets and the web.
</p>

<p align="center">
  <a href="https://github.com/WatchMyMedia/watchmymedia/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/WatchMyMedia/watchmymedia?label=release&color=5A1414"></a>
  <a href="LICENSE"><img alt="License: AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-5A1414"></a>
  <a href="https://github.com/WatchMyMedia/watchmymedia/pkgs/container/watchmymedia"><img alt="Docker image on ghcr.io" src="https://img.shields.io/badge/docker-ghcr.io-5A1414?logo=docker&logoColor=white"></a>
  <a href="https://ca.unraid.net/apps/watchmymedia-1q0vytr13s083f"><img alt="Unraid Community Applications" src="https://img.shields.io/badge/unraid-Community%20Apps-5A1414?logo=unraid&logoColor=white"></a>
  <a href="https://apps.apple.com/app/watchmymedia/id6828975407"><img alt="App Store" src="https://img.shields.io/badge/App%20Store-iPhone%20%C2%B7%20iPad%20%C2%B7%20Apple%20TV-5A1414?logo=apple&logoColor=white"></a>
  <a href="https://play.google.com/store/apps/details?id=media.watchmy.client"><img alt="Google Play" src="https://img.shields.io/badge/Google%20Play-Android%20%C2%B7%20Google%20TV-5A1414?logo=googleplay&logoColor=white"></a>
</p>

<p align="center">
  <a href="https://watchmy.media">Website</a> ·
  <a href="https://watchmy.media/features">Every feature</a> ·
  <a href="https://watchmy.media/apps">Apps</a> ·
  <a href="https://watchmy.media/download">Download</a> ·
  <a href="https://watchmy.media/guide/">Guide</a> ·
  <a href="https://watchmy.media/faq">FAQ</a> ·
  <a href="docs/README.md">Docs</a>
</p>

Point WatchMyMedia at a Movies folder and a TV folder and it builds a library with posters and
details, then streams it to any web browser and to its apps for Apple TV, Android TV and Google
TV, iPhone, iPad and Android. Add an HDHomeRun tuner to watch and record antenna TV. There is no
account with us: your library, accounts and what you watch stay on your own computer.

<p align="center">
  <img src="docs/screenshots/home.webp" width="49%" alt="The web app's Home page: Continue watching, with The Hitch-Hiker part-way through and Plan 9 from Outer Space below it.">
  <img src="docs/screenshots/movie.webp" width="49%" alt="The page for Plan 9 from Outer Space: its poster and summary, with Resume, From the start, Trailer and Watchlist buttons.">
  <img src="docs/screenshots/show.webp" width="49%" alt="The page for the 1954 series Sherlock Holmes, with its next episode ready to resume and the season below.">
  <img src="docs/screenshots/libraries.webp" width="49%" alt="Settings, Libraries: a next step saying six files in Movies couldn't be matched, with Review 6 unmatched, then the Movies library and its folder, and Search settings at the top of the Settings list.">
</p>

<p align="center"><sub>
  The web app: Home, a movie, a show and Settings › Libraries. The Hitch-Hiker, Plan 9 from Outer
  Space, The Big Trail and the 1954 series Sherlock Holmes are in the public domain in the US.
</sub></p>

## Features

Everything here is part of the free server and its apps, with no paid tier and no plugins. Each
line links to a page that says what it does and on which apps;
[every feature is on one page](https://watchmy.media/features).

| | What you get |
|---|---|
| **[Live TV and DVR](https://watchmy.media/features/live-tv-dvr)** | Antenna channels from an HDHomeRun tuner, in a browser and in every app, with a program guide, favorite channels and reminders. Record one program, every new episode of a series, or a channel at a time you choose. |
| **[Library and metadata](https://watchmy.media/features/library)** | Movies and TV shows from your own folders, matched on TMDB for posters, cast and details. Rotten Tomatoes, IMDb and Metacritic scores, collections, More like this, trailers, and search that forgives capitals, accents and punctuation. |
| **[Skip Intro and Next episode](https://watchmy.media/features/watching)** | Skip Intro, Skip Recap, Skip Credits and Next episode, found even in files without chapters. Continue watching with the next episode, seek thumbnails, chapters, watchlists, and rows each person arranges. |
| **[4K, HDR and hardware transcoding](https://watchmy.media/features/4k-hdr-transcoding)** | Direct play when a device can, otherwise a remux or a transcode, on the GPU where there is one (VideoToolbox, NVENC, Quick Sync, VA-API, AMF). HDR10, HLG and Dolby Vision, tone mapped for screens that don't show HDR. Automatic quality, and workers on other computers. |
| **[Sound, subtitles and accessibility](https://watchmy.media/features/sound-subtitles)** | Lossless and surround sound as FLAC, E-AC-3 5.1 or AAC, whichever the device plays. Boost dialogue and Reduce loud sounds. Subtitles from the file, from files beside it or from OpenSubtitles, with size, timing and languages for each person. |
| **[Family accounts and parental controls](https://watchmy.media/features/family-sharing)** | An account per person, with their own Continue watching, progress and history. Limits by folder, age rating, quality and title. Follow a show for new episodes. Requests through Radarr and Sonarr, or Seerr. |
| **[Remote access and security](https://watchmy.media/features/remote-access)** | Watch away from home over Tailscale or your own HTTPS domain, with no relay and no account with us. Invite links, passkeys, Turnstile or reCAPTCHA on sign-in, and the admin's password asked again before risky changes. |
| **[Apps, casting and downloads](https://watchmy.media/apps)** | Apps for Apple TV, Android TV and Google TV, iPhone, iPad and Android, and a web app. Chromecast and AirPlay. Downloads to watch offline on phones and tablets. |
| **[Running your server](https://watchmy.media/features/server)** | Apps for Mac and Windows, packages for Debian, Ubuntu and Fedora, Unraid and Docker. Who's watching right now, every play's history and stats, a server log, daily backups and Check for updates. Watched history imported from Plex and sent back to it. |
| **[AI, with your own key](https://watchmy.media/features/ai)** | Optional, and off until an admin turns it on. Ask the library in plain words, ask about the scene you're watching, or get a recap up to where you are. It uses your own key from Anthropic, OpenAI or Google, or a model you run yourself. |

Not included: music, photos, IPTV or M3U playlists, and apps for Roku and Xbox.

## Platforms

| Runs the server | Versions | As |
|---|---|---|
| Mac | macOS 14 or later, Apple silicon or Intel | A menu bar app |
| Windows | Windows 11 25H2 or later, x64 | An app in the notification area |
| Debian and Ubuntu | Debian 13 and 12, Ubuntu 26.04 and 24.04; amd64 and arm64 | A package, updated through apt |
| Fedora | Fedora 45 and 44; x86_64 and aarch64 | A package, updated through dnf |
| Unraid | 6.12 or later | A Community Applications app |
| Docker | amd64 and arm64 | `ghcr.io/watchmymedia/watchmymedia` |

| Watch on | Versions | From |
|---|---|---|
| Any web browser | | The server itself |
| iPhone and iPad | iOS and iPadOS 18 or later | [App Store](https://apps.apple.com/app/watchmymedia/id6828975407) |
| Apple TV | tvOS 18 or later | [App Store](https://apps.apple.com/app/watchmymedia/id6828975407) |
| Android phones and tablets, Android TV and Google TV | Android 8.0 or later | [Google Play](https://play.google.com/store/apps/details?id=media.watchmy.client), or the APK on each [release](https://github.com/WatchMyMedia/watchmymedia/releases) ([how](docs/apps.md#installing-the-apk-yourself)) |
| Fire TV on Fire OS | | The APK on each [release](https://github.com/WatchMyMedia/watchmymedia/releases) ([how](docs/apps.md#installing-the-apk-yourself)). A stick on Vega OS, such as the Fire TV Stick 4K Select, runs no Android apps: its app is on its way to Amazon's Appstore |
| Samsung TVs | 2022 or later | The unsigned app on each [release](https://github.com/WatchMyMedia/watchmymedia/releases), signed with your own certificate ([how](docs/apps.md#installing-on-a-samsung-tv)) |
| LG TVs | 2024 or later (webOS 24) | The `.ipk` on each [release](https://github.com/WatchMyMedia/watchmymedia/releases), in Developer Mode ([how](docs/apps.md#installing-on-an-lg-tv)) |
| Chromecast and AirPlay devices | | Cast from a browser or the apps |

The Samsung and LG TV apps are on their way to Samsung's and LG's stores; until then, install
them yourself as above. They are one app with a half for each make; its code is in
[web/tv](web/tv/README.md).

## Install

1. **Install the server** on the computer that holds your movies and shows:
   - **Mac or Windows**: download the app from [watchmy.media/download](https://watchmy.media/download)
     ([guide](https://watchmy.media/guide/install)).
   - **Debian or Ubuntu**, and **Fedora**: install the package
     ([Debian or Ubuntu](https://watchmy.media/guide/debian-ubuntu), [Fedora](https://watchmy.media/guide/fedora)).
   - **Unraid**: Apps › search for WatchMyMedia › Install ([guide](https://watchmy.media/guide/unraid)).
   - **Docker** on another Linux computer or a NAS ([guide](https://watchmy.media/guide/docker)).
2. **Set it up** in your browser: create your account, add your Movies and TV folders, and
   paste a free TMDB key ([guide](https://watchmy.media/guide/setup)).
3. **Watch** in a browser, or sign in to the apps on your phones, tablets and TVs
   ([guide](https://watchmy.media/guide/watch-at-home)).

On Debian, Ubuntu and Fedora the newest package installs from a terminal, and adds
WatchMyMedia's repository so later versions come with the system's updates:

```bash
# Debian and Ubuntu
wget -O watchmymedia.deb "https://downloads.watchmy.media/apt/latest?arch=$(dpkg --print-architecture)"
sudo apt install ./watchmymedia.deb

# Fedora (arm64 in place of amd64 on ARM)
curl -fLo watchmymedia.rpm "https://downloads.watchmy.media/rpm/latest?arch=amd64"
sudo dnf install ./watchmymedia.rpm
```

Coming from Plex, Jellyfin, Emby or Kodi? [Migrating](https://watchmy.media/migrating) says what
comes across, and your Plex watch history can come with you.

## Documentation

**Running a server.** The [guide](https://watchmy.media/guide/) goes step by step, and
[Troubleshooting](https://watchmy.media/guide/troubleshooting) covers what goes wrong. The
reference in [docs/](docs/README.md) has every setting and detail:
[Install, update and back up](docs/install.md) ·
[The library and the web app](docs/library.md) ·
[Apps, casting and downloads](docs/apps.md) ·
[Playback and transcoding](docs/playback.md) ·
[Transcoding workers](docs/workers.md) ·
[Accessibility](docs/accessibility.md) ·
[Live TV and recording](docs/live-tv.md) ·
[Plex, Radarr, Sonarr and Seerr](docs/integrations.md) ·
[Watching away from home](docs/remote-access.md) ·
[Accounts and security](docs/accounts-and-security.md) ·
[Changelog](CHANGELOG.md)

**Working on the code.**
[Development](docs/development.md) (building and testing from source) ·
[Releasing](docs/releasing.md) ·
[Contributing](CONTRIBUTING.md) ·
[Security policy](SECURITY.md)

## License

WatchMyMedia is free software under the GNU Affero General Public License, version 3
([LICENSE](LICENSE)). The bundled ffmpeg has its own license
([deploy/macos/FFMPEG-LICENSE.md](deploy/macos/FFMPEG-LICENSE.md)). A server that looks up
[where addresses are](docs/library.md#where-addresses-are) fetches databases with terms of their
own: [IP Geolocation by DB-IP](https://db-ip.com), under
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), or with an admin's MaxMind key GeoLite
Data created by MaxMind, available from <https://www.maxmind.com>.
[CONTRIBUTING.md](CONTRIBUTING.md) says how to send changes.
