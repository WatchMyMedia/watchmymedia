# WatchMyMedia docs

The reference for running a WatchMyMedia server and for working on its code. For step-by-step
instructions, start with [the guide on watchmy.media](https://watchmy.media/guide/); these
pages have every setting and detail behind it.

## Running a server

- [Install, update and back up](install.md): Docker, Unraid, the Debian, Ubuntu and Fedora
  packages, the Mac and Windows apps and the server on its own, where each keeps its files, and
  updates and backups
- [The library and the web app](library.md): TMDB, review scores from MDBList, scanning, the
  web app's pages, matching, search and Activity
- [Apps, casting and downloads](apps.md): getting the apps, how they find and sign in to a
  server, several servers, Chromecast and AirPlay, and offline downloads
- [Playback and transcoding](playback.md): direct play and transcoding, audio, GPUs, 4K, HDR and
  Dolby Vision, Automatic quality, Skip Intro, seek thumbnails, chapters, trailers and subtitles
- [Transcoding workers](workers.md): other machines on your network converting plays for the
  server, started on Kubernetes, with Docker or Compose, from the Linux packages or on a Mac
  or PC; their keys, the library folders, which machine takes a play, keeping them running,
  and troubleshooting
- [Accessibility](accessibility.md): Boost dialogue, Reduce loud sounds, subtitle size and
  subtitle timing, where each is on every app, and how they work with the device's own caption
  settings
- [Live TV and recording](live-tv.md): HDHomeRun tuners, listings, sharing tuners and recordings
- [AI features](ai.md): turning them on with a key from Anthropic, OpenAI, Google or a model you
  run yourself, whose key each person uses, the monthly limit, what each feature sends, and
  Fix matches, Why a play stuttered, Ask the library, Recap, Tonight and Questions while
  watching
- [Plex, Radarr, Sonarr and Seerr](integrations.md): importing watch history from Plex, and
  requests and file management through Radarr, Sonarr and Seerr
- [Watching away from home](remote-access.md): Tailscale, a reverse proxy with Caddy, and SWAG
- [The server's log](server-log.md): where it is, its level and format, the cleaned copy an admin
  can read from anywhere, detailed logging for an hour at a time, and the key that lets an
  assistant follow it with `curl`
- [Accounts and security](accounts-and-security.md): accounts, the link that shows someone how
  to sign in, media tokens, signing in again
  on a new Android phone, admin settings away from home, sign-in throttling, sign-in
  protection (Cloudflare Turnstile or Google reCAPTCHA), and what new-episode notifications
  in browsers send and where

## Working on the code

- [Development](development.md): the repository's layout, running the server and the web app
  from source, tests, building each app, and test servers
- [Releasing](releasing.md): tagging a version and what the release workflow builds, signs and
  uploads
- [CONTRIBUTING.md](../CONTRIBUTING.md) and [SECURITY.md](../SECURITY.md)
