# Accounts and security

Accounts, sign-in, signing in again on a new phone, admin settings from away from home, how
the server protects them, and what new-episode notifications in browsers send. To
add family and friends, see [the guide](https://watchmy.media/guide/people). To report a
vulnerability, see [SECURITY.md](../SECURITY.md).

## Accounts

On first run the web UI asks you to create the admin account. Every API route needs a
session cookie after that, or an `Authorization: Bearer` token. Admins add users under
Settings. Watch progress, resume and continue-watching are per user.

Admins can reset another person's password under **Settings › Users › Reset password**
over HTTPS away from home, or from an allowed admin network. Enter and confirm a new password (at least 8 characters),
then share it with the person. Resetting signs out all their browsers and devices and
cancels pending device approvals; their watch history and settings stay.
To change your own password, use **Settings › Account & devices**, which asks for your
current password, or for one of your passkeys if you've forgotten it (see Passkeys below). If
no admin can sign in, there is no recovery command yet.

Players that cannot send a cookie or header (TV apps, casting) call
`POST /api/auth/media-token` and add `?access_token=<token>` to media URLs: streams,
HLS playlists, subtitles and artwork. A media token works only on those routes, lasts
six hours, and stops working when the session that made it signs out. HLS playlists
fetched with one pass it on to their segments. Session tokens are never accepted in URLs.

Admin settings and user management work from anywhere an admin signs in over HTTPS.
`network.admin_networks` decides the trusted networks (your LAN and tailnet by default):
first-run setup works only there, and admin settings need neither HTTPS nor a second
password there. Away from those networks, sensitive actions ask for the password again
(see below). Turn off remote admin to restrict settings to the trusted networks.

A request from an untrusted peer carrying `X-Forwarded-For`, `Forwarded` or `X-Real-IP`
may have come through a reverse proxy. Until that proxy is in `network.trusted_proxies`,
its client is unknown: no first-run setup, no password-free admin, and no client address in
watch history. When the proxy itself is on a trusted network (one on the server's own
machine is) and sends `X-Forwarded-Proto: https`, an admin behind it still gets admin
settings as anyone away from home does, with the password asked again; a proxy anywhere
else has to be listed first. A trusted proxy must name the client in `X-Forwarded-For` (Caddy and SWAG's
nginx do by default). A request from its address with a header that does not end in an
address could have come from anyone the proxy serves, so its client is unknown in the same
way. A request from its address with no header at all counts as that machine's own, as the
menu bar app's are, so a trusted proxy that never sends the header would make every client
it forwards look local: check yours does.

### Sending someone a link to sign in

The last step of **Add a person**, and **Share how to sign in** on a person's page in
**Settings › Users**, have a message to send them, with a link that opens the app on this
server with their name filled in:

```
https://tv.example.net/connect#name=Riley
```

**Copy message** copies the whole message, **Copy link** the link alone, and a phone's camera
reads the same link from the QR code. The password is in none of them: give it to the person
yourself. The link is not a key. Anyone can open its page, which says only the server's name, as
the sign-in page does, and the name that is in the link. That name is after the `#`, which
browsers don't send to a server, so it is in no log.

- **On a phone or tablet** the page offers **Open in WatchMyMedia**, the two stores, and watching
  in the browser instead. What an app has to know to open the link is in
  [Apps](apps.md#finding-and-signing-in-to-a-server).
- **On a computer** it offers this browser, whose sign-in has the name filled in, and a QR code
  for a phone.

The link has to use an address that works where the person is. Set it once, in **Settings ›
General › Address for people away from home**: the name of your
[reverse proxy or Tailscale Serve](remote-access.md), such as `tv.example.net`. Every link uses
it from then on, also one made at home. With none set, a link uses the address the admin is at,
and says so where that reaches only people at home. The server connects to the address only
when an admin asks it to check one (servers from API level 53), and then only to ask which server
answers there, saving nothing. It follows no redirect: an address that sends visitors on to
another isn't this server, and the check names where it sends them, so you can type that one
instead. It checks one address at a time. From inside your home that says whether the address
leads to this server, not whether it works from outside: open it on a phone with Wi-Fi off.
Backups keep it.

### What each person can watch

An admin can limit what a member watches, on the member's page under **Settings › Users**
(servers from API level 38; the web app is where they are set). Admins can't be limited:
an admin manages everything. Limits have four parts:

- **Folders**: every folder, or only the ones you check. A title shows when at least one of
  its files is in a checked folder. A folder added to the server later starts unchecked for
  anyone with chosen folders, and their page and the Users list say there is a folder to
  decide.
- **Quality**: the highest of 4K, 1080p, 720p and SD they can play. A file above it isn't
  offered to play, pick as a version or download, and the player's quality menu stops at it.
  A title that exists only above it is hidden, unless you choose to have such titles
  converted down as they play (the heaviest work the server does). HDR isn't part of it.
- **Rating**: Little kids (G, TV-Y, TV-G), Older kids (adds PG, TV-Y7, TV-PG), Teens (adds
  PG-13, TV-14), no rating limit, or a highest movie and show rating chosen apart. Ratings
  are TMDB's US ones, and every episode follows its show. Titles with no rating (unmatched
  files, recordings, home videos) are shown unless you switch on hiding them.
- **Titles by name**: a movie or show always allowed or always hidden. A name wins over the
  rating, never over the folders or the quality.

The first time, **Choose what *name* can watch** opens a guided setup (folders, quality,
rating, titles, then a review); afterward each part has a screen of its own. Every screen
counts what the person could watch as you choose, and the rating shows titles from your
library on each side of the line. **Copy limits from…** starts from someone else's, and
**Add a person** asks what a new member can watch (everything, an age band, or the same as
someone else), so their limits exist from the account's first moment. **Live TV** is a
switch on the person's page, beside the household's own.

Saving applies at once, on every device: a play of a title that became hidden stops with
"This title isn't available any more.", its downloads are removed at the app's next sync,
and it leaves Continue watching with its place kept in case it is allowed again. The review
names what will stop first. A title outside someone's limits is absent everywhere (Home,
search, rows, lists, related titles, a cast member's page, links), as if it weren't on the
server, and nothing in their apps says limits exist. Saving, removing limits and a title by
name ask for the password away from home; looking and counting never do. When two admins
save the same person's limits, the second is told to reload. **Remove limits** says what
comes back, and keeps their account, history, progress and downloads.

From a movie's or show's page, **More › Who can watch this** lists every member, whether
they can watch it and why, with a choice per person: follow their limits, always allow or
always hide. Where a folder or the quality is the reason, the row offers that person's
folders or quality instead. **See as *name***, on the person's page, opens the web app as
they see it (any page with `?as=` and their id): a bar across the top says whose view it
is, playing and marking are off, and rows of what they have watched are left out. Requests
carry `X-View-As`, which the server accepts only from an admin and only on reads. Opening
Settings or Activity, or **Stop seeing as**, ends it.

## Passkeys

A passkey signs you in with your fingerprint, face or screen lock, with nothing to type. It is
one more way in: every account keeps its password.

- **Where they work.** Only in a browser at an `https://` address with a name and a
  certificate the browser trusts, such as `https://media.example.com` or a Tailscale Serve
  address ([remote access](remote-access.md)), and at `http://localhost` in a browser on the
  server's own machine (one the server sees as its own: not through Docker's port
  forwarding). Browsers allow no passkey at an address by number such as
  `http://192.168.1.20:27587`; sign in there with your password.
- **One address each.** A passkey works at the address it was made at, port included:
  one made at `https://media.example.com` doesn't sign in at `https://media.example.com:8443`.
  If you open the server at two addresses, add one at each. If the server's address changes,
  its passkeys stop working and passwords carry on: add new ones at the new address.
- **Adding one.** **Settings › Account & devices › Passkeys › Add a passkey**. It asks for
  your password first (or an existing passkey), at home too, because a passkey outlives the
  sign-in that made it. Up to 10 per account. Each is named after the browser it was made in;
  rename it in the list.
- **Signing in.** The sign-in page offers **Sign in with a passkey**, and the name field's
  own list offers passkeys, once anyone has made one at that address. A passkey sign-in
  doesn't wait for sign-in protection's check, which is for passwords.
- **In place of the password.** Away from home, the dialog that asks for your password before
  a sensitive admin action takes a passkey instead. **Change password** takes one in place of
  a forgotten current password; it must ask for your fingerprint, face or PIN.
- **Removing one** stops it signing in at once; your password and devices stay. It also
  ends every "it's you" confirmation of the account's from the last ten minutes, since one
  may have been made with that passkey, so the next sensitive step asks again. Where the
  browser can't tell your password manager, delete it there too.
- **Admins** see how many passkeys each person has under **Settings › Users**, can remove a
  person's passkeys, and **Reset password** removes them too unless unchecked: a passkey
  someone else added to an account would otherwise keep working after the reset. An admin
  can't add a passkey for someone else.
- **The phone and tablet apps** sign in with a passkey through the server's own page: they
  show a code and open the page, you sign in there with a passkey or your password and
  approve the device. TVs sign in with a code as before.
- **Turning them off.** `auth.passkeys.disabled: true` in `config.yaml`
  (`WATCHMYMEDIA_AUTH_PASSKEYS_DISABLED=true`) refuses signing in with a passkey, adding one
  and confirming with one, and the sign-in page stops offering them. People can still see,
  rename and remove theirs under Settings, and nothing is deleted: they work again when it
  is turned back on.
- **What the server keeps** is each passkey's public half, the address it belongs to, its
  name and when it was made and last used. Nothing goes to an outside service. The server's
  log records passkey sign-ins, additions, renames and removals (an admin's Remove passkeys
  and a Reset password that removes them included, with how many), and a password changed
  with a passkey in place of the current one, with who and from where, never a key.

## Signing in again on a new phone

When you move to a new Android phone or tablet, the WatchMyMedia app can sign you back in to
your servers without your password. It uses a restore key: a key Android keeps for the app in
the phone's backup, which comes back on the new phone when you copy your old phone to it by
cable or wirelessly, or restore it from your Google backup.

- **How it works.** The app makes one key and enrolls it with each server it is signed in to,
  in the background. On the new phone it signs each server's challenge with the key, and each
  server signs the new phone in as a device of its own, which appears in your list of devices.
  The old phone stays signed in. For the new phone to know whom to ask, the app's own backup
  keeps the list of servers that hold the key: each one's name and address and your user
  name there, never a password or a sign-in. The app enrolls the key when you sign in, and
  at its next start with a server you were already signed in to.
- **Phones and tablets only.** TVs and other apps don't have one.
- **What the server checks.** The key must be one enrolled here, from the same app: Android
  marks every reply with a fingerprint of the certificate the app is signed with, and the
  server keeps the one it saw at enrollment, so another app, or a copy of the app signed by
  someone else, can't use the key. The reply must answer a challenge the server gave in the
  last five minutes, which works once, and be signed for this server. A key that counts its
  uses must count up. The new phone doesn't ask for your fingerprint, face or PIN, because
  Android doesn't for a restore key; the key is only as safe as the phone's backup, which
  Android encrypts with the phone's screen lock when it goes to Google.
- **When a key stops working.** A key belongs to every device that has held it: the phone
  that enrolled it and each phone it signed in. Signing any of them out, removing it from
  your list of devices, an unused device sign-in running out after a year, a password reset
  that signs everyone out, and deleting the account all delete the key, since any of those
  phones may still have it. **Remove restore key**, beside a phone that has one in the web
  app's **Settings › Account & devices**, deletes the key and keeps the phone signed in;
  admins can remove anyone's under **Everyone's**. The app enrolls its key with that server
  again only the next time it signs in there; until then, a new phone restored from its
  backup has to sign in to that server another way.
- **Not a passkey.** A restore key isn't listed or counted with passkeys and can't sign in
  anywhere else, and passkeys never sign in through it.
- **Sign-in protection** doesn't apply to it: the new phone can't show Turnstile or
  reCAPTCHA. Failed tries count against the address they come from and against the key,
  and wait as wrong passwords do.
- **Turning it off.** It is on by default. An admin can turn it off with the
  `restoreKeys` setting (`PUT /api/settings` with `{"restoreKeys": false}`): new phones are
  then refused, and apps stop offering it. Keys already enrolled stay, and work again when
  it is turned back on.
- **What the server keeps** is each key's public half, the app's certificate fingerprint,
  the devices that held it, and when it was enrolled and last used. Nothing goes to an
  outside service. Backups leave restore keys out, as they leave out sign-ins. The server's
  log records enrollments, sign-ins with a key, failures and removals, with who and from
  where, never a key.

## Admin settings away from home

Admins can open every Server page over HTTPS. Away from the trusted networks,
WatchMyMedia asks for the admin's password again before adding an admin, resetting a
password, removing someone's passkeys or deleting an account; saving or removing
someone's limits, or allowing or hiding a title for them; making or downloading a
backup; changing sign-in protection or the remote upload limit, or turning admin
settings away from home off; adding or removing a library, changing its folder, or
adding, moving or removing one of its folders; checking or changing the address for people
away from home; signing in to Plex or connecting or disconnecting a Plex server; adding, testing,
moving or removing a tuner; connecting, changing, testing or removing Radarr, Sonarr or
Seerr; making or revoking a [transcoding workers](workers.md) key; making a
[key that reads the server's log](server-log.md#follow-it-with-a-key); and turning
[AI features](ai.md) on, or saving or removing the server's AI key. **Settings ›
Security** lists the same while admin settings away from home are on.

Confirmation lasts ten minutes for that sign-in alone. A restart forgets it, and several
wrong passwords trigger the sign-in throttle. Over plain HTTP away from home, admins can
still read Activity, but server settings remain closed. First-run setup always needs a
trusted network. A server used only within a private LAN can keep using plain HTTP;
this feature requires neither internet exposure nor HTTPS for that LAN.

Under Settings › Security, turn off **Let admins change server settings from anywhere,
over HTTPS** to restrict admin to the home network or tailnet. Turning it back on needs a
trusted network. `network.remote_admin: false` (or `WATCHMYMEDIA_REMOTE_ADMIN=false`)
forces it off; `true` forces it on. Either config value wins over the switch. Unset uses
the saved switch, which starts on.

The server logs every sensitive action away from home, its result, the admin and client
address; password confirmations (including failures and throttling); and changes to the
switch. Logs contain no passwords, API keys or tokens. Read the terminal/service output,
`docker compose logs`, `journalctl`, or `~/Library/Logs/WatchMyMedia/server.log` for the
Mac app.

The server also keeps a cleaned copy of its log for admins to read: 14 days of it at most, or 7
for the extra lines of detailed logging, without the names of the people who have an account, with no
addresses, with file names in place of folders, and with nothing in the words of anyone who isn't
signed in. An admin can make a key that reads that copy and nothing else, for an assistant or a
script, for as long as detailed logging is on. It ends sooner if that admin's password changes, or
they are signed out everywhere. Whoever has the key learns which films and episodes were played, from
their file names, and what the server did for them, but not who watched or where from.

While detailed logging covers Playback or Live TV, the server also asks the apps that are playing
something for what their players see: the first picture, waits, jumps, changes of quality, sound and
subtitles, and the player's errors. They send that with the reports of where the play is that they
send anyway, and only while they are asked. They send nothing about the device, no crash reports and
nothing of their own logs.
[The server's log](server-log.md) has what is taken out and what isn't, and how the key works.

### Setting up away from home in one go

**Settings › Security › Away from home › Set up…** goes through the three in order, and opens
on the first still to do. Each can be skipped, and each is still on its own page afterwards.

1. **The address** people use away from home. The server opens the address itself and saves it
   only once it finds itself there. It refuses an address that reaches only this computer or the
   home network (`localhost`, `127.0.0.1`, `192.168.…`, a name without a dot), saying what to type
   instead; a tailnet name or address is taken. When nothing answers at the address, which some
   routers cause for a machine inside the home, **Save it without the check** keeps it unchecked,
   and the last step says so: open it on a phone with Wi-Fi off to see that it works.
2. **[Sign-in protection](#sign-in-protection)**, the same steps as **Turn on** in Security. The
   check shows only at the name people sign in at, so from any other address the step sends you
   there. With admin settings from anywhere off, server settings may not open at that name,
   since the server may not count you as at home there: the step says so and offers the next
   step first.
3. **Admin settings from anywhere**, above. It can be turned on only from the home network or
   tailnet. Turned off from away from home, it closes server settings for that browser at once,
   and the task ends there.

The last step lists what this visit changed apart from what it found and left as it was.

## Security

- **Throttling.** After five failed sign-ins for an account from one address, further
  attempts from that address wait 30 seconds, doubling up to 15 minutes. An address
  gets 20 failures across all names before the same waits, and an account 50 failures
  an hour from everywhere together. Someone guessing from one place cannot lock the
  owner out from another, and the account's hourly lock never refuses the owner at home:
  a device on your admin networks (the home network and tailnet) still signs in, and its
  failures still count. When `network.admin_networks` takes every address (`any`),
  nobody counts as at home, so the lock applies to everyone. Unknown names are throttled like real ones, and a wrong name
  and a wrong password get the same answer in the same time. The address is the real
  client's, so set `network.trusted_proxies` when a proxy sits in front. Without it, a
  proxy on this machine or your network counts its clients apart by the address its
  headers name, which nobody vouches for, so one visitor cannot lock out the others;
  and all of its clients together get five times one address's allowance, so a visitor
  who names a new address in every request, or none, is still stopped there. A machine
  on the internet that sends those headers itself counts as the one client it is,
  whatever they say. Signed-in devices behind an unlisted proxy show no address, as
  watch history does.
  At most two password checks run at once, and only one sign-in for a given
  account/address pair; the bot check runs before a sign-in takes one. Excess attempts
  receive 429 with `Retry-After` rather than accumulating password-hashing work in
  memory.
- **Passwords** are stored with argon2id. New passwords need at least 8 characters;
  older, shorter ones still work.
- **Cookies** are HttpOnly and SameSite=Lax. They are also Secure with
  `auth.secure_cookies` or whenever the request came over HTTPS (directly, or through a
  trusted proxy's `X-Forwarded-Proto`). Each sign-in gets a new session token.
- **Signing in to approve a machine.** A browser opened from a worker app's approval
  link can sign in for that approval alone. Only an admin's account can, and while it
  lasts it has an admin's access. Its cookie lasts until the browser closes. It is
  signed out when the machine's request ends: approved by anyone, turned away,
  withdrawn, given up on the page, or ten minutes after the machine asked. Using it
  never makes it last longer, and restarting the server signs it out.
- **Revocation.** Pending device approvals require a still-valid approving
  session. Changing a password cancels all pending approvals for that account,
  including ones approved from the session that stays signed in. Event streams
  recheck the session before each event and at every keep-alive.
- **Deleted accounts** never lend their IDs to new accounts. Deletion removes
  their watch history, statistics and active playback tracking.
- **Cross-site requests.** POST, PUT, PATCH and DELETE requests that a browser sends
  for another site are refused, including a sibling subdomain. Apps and scripts,
  which send no `Origin` or `Sec-Fetch-Site`, are not affected, and neither are
  the Samsung and LG TV apps, whose pages run from the TV itself: they sign in
  with a code or a password, then send their device's token.
- **Errors** from the database or the filesystem reach clients as a bare 500. The
  detail goes to the server log with the request ID.

### Sign-in protection

Sign-in protection (optional, off by default) puts a check that the person is not a
bot on the sign-in and first-run setup pages. The check runs before the password is
tried, and a passkey sign-in, or a new phone signing in again with its restore key,
doesn't wait for it. Choose one of two, in
**Settings → Security → Turn on**:

- **Cloudflare Turnstile**: free with no monthly limit. Needs a Cloudflare account.
- **Google reCAPTCHA**: the "I'm not a robot" checkbox. Free for 10,000 sign-in checks a
  month. Needs a Google Cloud project.

Only one is on at a time. **Switch to …** on the same page changes to the other: the
new keys replace the old ones once the new secret key is accepted, so sign-in is never
left with no check or with two, and the old keys are forgotten.

**Cloudflare Turnstile**:

1. In the Cloudflare dashboard, open Turnstile and add a widget. List every host name
   you open the server at (for example `watchmymedia.example.com`; add `localhost` if
   you sign in on the server itself). Managed mode is fine.
2. In WatchMyMedia, choose Cloudflare Turnstile, paste the site key and secret key,
   and choose Check and save. The server checks the secret with Cloudflare before
   saving it.
3. The page reloads at Try it. If the widget fails, the site key or its host names are
   wrong. Fix them before you sign out, or nobody can sign in.

**Google reCAPTCHA**:

1. Open Google Cloud's reCAPTCHA page (Fraud Defense), or
   [google.com/recaptcha/admin/create](https://www.google.com/recaptcha/admin/create),
   and create a key. Making one there sets up a Google Cloud project if you have none.
2. Choose Challenge (v2), then the "I'm not a robot" checkbox. Score-based (v3) keys
   and the invisible badge don't work here.
3. Add every domain you open the server at (subdomains are included; add `localhost`
   if you sign in on the server itself), and leave domain verification on: the server
   doesn't check the host name itself.
4. Open the key's Integration tab and choose Use legacy key. In WatchMyMedia, choose
   Google reCAPTCHA, paste the site key and the legacy secret key, and choose Check and
   save. The server checks the secret with Google before saving it.
5. The page reloads at Try it. If the box shows an error for the site owner, the key
   isn't set up for this address, or it isn't an "I'm not a robot" checkbox key.

Google's free 10,000 checks a calendar month are shared by every site in your Google
organization. Security shows about how many this server has used this month, and
warns past 8,000. **Over the limit, without billing linked, sign-in fails closed**:
Google then answers that every check passed, which would wave everyone through just
when someone is using the checks up, so the server refuses password sign-in with a 503
("Google's free checks for this month are used up") and says so in its log and on the
Security page, until a check passes again. Link billing in Google Cloud, wait for the
month to turn, or switch to Turnstile.

Junk sent in place of a token could spend those checks too, so the server guards them:

- A token that isn't shaped like one (too short, too long, or with characters no token
  has) is refused without asking Google.
- A rejected token counts against the address's sign-in throttle, and an address gets
  20 rejected checks a day, for either check.
- Once this month's checks pass 8,000 (80% of the free 10,000, as Security counts them,
  across restarts), the rest are kept from junk too: past 10 rejected checks in an hour
  across the whole server, password sign-in from away from home waits until the hour is
  up (429 with `Retry-After`). Junk from many addresses can then spend at most 240 checks
  a day, so the last 2,000 last at least eight days of it rather than an afternoon.
  Sign-in at home, passkeys and signed-in devices carry on. Before 8,000 there is no
  ceiling for the server, only the limits per address, so a few rejected tokens can't
  hold everyone's sign-in up.

**For both**:

- **In config.** Keys can also come from `auth.turnstile` or `auth.recaptcha` in
  `config.yaml`, or from `WATCHMYMEDIA_AUTH_TURNSTILE_SITE_KEY` and
  `WATCHMYMEDIA_AUTH_TURNSTILE_SECRET_KEY`, or `WATCHMYMEDIA_AUTH_RECAPTCHA_SITE_KEY` and
  `WATCHMYMEDIA_AUTH_RECAPTCHA_SECRET_KEY` (the legacy secret key). Set one block, not
  both: the server doesn't start with keys for both. Keys in config override the keys
  saved in Settings, which then cannot change them or switch the check. Keys in a block
  that don't look like that check's (Google's under `auth.turnstile`, say) are named in
  the log at start-up.
- **At start-up.** If the server can't read the keys saved in Settings (the database
  busy with another program, say), it tries again for 30 seconds and then doesn't
  start, saying why, rather than run with sign-in protection off.
- **The page's Content-Security-Policy** allows the check that is on, and only while it
  is on: Cloudflare's script and frame (`https://challenges.cloudflare.com`), or
  Google's (`https://www.google.com/recaptcha/` and `https://www.gstatic.com/recaptcha/`
  for scripts, `https://www.google.com/recaptcha/` and
  `https://recaptcha.google.com/recaptcha/` for frames, and
  `https://www.google.com/recaptcha/` for requests). The script loads only on the pages
  that show the check. Whatever is on, the policy also lets a page open the link of
  the Mac and Windows worker apps (`watchmymedia-worker:`) in a frame, which the page
  that approves a machine asking to join uses to hand the app on that machine its
  approval; a proxy that sets a policy of its own needs to allow it too.
- **The client's address.** The server sends the check's company each client's real
  address, never a proxy's.
- **If Cloudflare or Google is unreachable**, sign-in and setup fail with a 503 until
  it is back. Without its answer the check cannot pass, and letting sign-ins through
  would let bots in whenever the check is down. People already signed in, and
  signed-in TVs and phones, keep working.
- **Locked out** (a deleted widget or key, a new host name, Google's free checks used
  up): set `auth.turnstile.disabled: true` or `auth.recaptcha.disabled: true` (or
  `WATCHMYMEDIA_AUTH_TURNSTILE_DISABLED=true` or
  `WATCHMYMEDIA_AUTH_RECAPTCHA_DISABLED=true`) and restart. Either name turns sign-in
  protection off, whichever check is on, until you remove it.
- **Going back to an older release** with Google reCAPTCHA on turns sign-in
  protection off, since older releases know only Turnstile's keys.
- **TV and phone apps** cannot show either check, so password sign-in from an app is
  refused while sign-in protection is on. `GET /api/server` reports `turnstile: true`
  for either check (and `challenge` names it), and apps sign in by linking instead:
  the app shows a code, and you approve it at `/link` in a browser.

## New-episode notifications in browsers

When someone follows a show, the apps tell them when a new episode of it arrives. A browser
can be told too, with no WatchMyMedia tab open, by Web Push. The server sends these
notifications itself, through the browser maker's push service, with no service of ours in
between.

- **Off until each person turns it on**, in each browser. There is no server setting: a
  browser that has turned notifications on is the switch. Turning them off there, signing
  out of that browser or deleting the account stops them. One person can have them on in
  up to 10 browsers.
- **What is sent**: the show's name, the episode (its season, number and title, or how
  many arrived), and the page of the web app to open. Nothing else about the library, and
  only shows and episodes the person may see under [their limits](#what-each-person-can-watch).
  Episodes that arrive together come as one notification, at most one a minute for each
  browser.
- **Where it goes**: to the push service of the browser's maker (Google's for Chrome,
  Mozilla's for Firefox, Apple's for Safari, Microsoft's for Edge), which passes it on to
  the browser. The message is encrypted for that browser before it leaves your server. The
  push service can't read it: it sees only its size, when it was sent, and that it came
  from your server's internet address. If the browser is offline, the push service keeps
  the message for up to a day.
- **Only to the internet.** The server sends only to push service addresses that lead to
  the internet, never to one in your own network, and checks again each time it connects.
  A push service that answers that a browser's subscription has gone has it removed; one
  that asks the server to slow down, or fails, gets nothing for as long as it asked, or
  for a minute and then longer, and the episodes wait for the next notification.
- **The server's key.** The server makes its Web Push key pair the first time a browser
  asks for it, and keeps the private half in its database with its other keys. Backups
  leave the key and the browsers' subscriptions out, so after a restore people turn
  notifications on again in each browser.
- **Where it is turned on**: in the web app, Settings › You › Notifications › *Even when
  WatchMyMedia is closed*, in each browser. The same page lists the browsers it is on in,
  with when each was turned on and last sent a notification, and *Remove* turns it off in
  any of them.
- Browsers offer notifications only to a page opened over HTTPS (or on `localhost`), and
  Safari on iPhone and iPad only to a web app added to the Home Screen; on an iPhone or
  iPad in a browser tab, the page says how to add it.

## Apps and playback

The native apps keep saved credentials tied to the selected scheme, hostname,
port and proxy path. Moving a saved server to another address requires sign-in
again, even if it reports the same server ID. Apple apps use the selected address
for AirPlay; choose and sign in at a LAN address explicitly if the AirPlay device
cannot reach the public address. Android tries HTTPS for an unqualified public
hostname; LAN addresses and explicitly entered HTTP addresses remain supported.

Requests and playback reports retain the account/server that started them.
Android TV removes Watch Next entries when the account changes and ignores stale
launcher links. Older unscoped launcher entries are removed on first launch.
Cast status and shared artwork omit credentials; older senders can still load
and control playback, but shared artwork may be absent.

Subtitle conversions are bounded to two simultaneous or pending jobs, and
unknown embedded subtitle indices are rejected before starting ffmpeg. Busy
requests receive a retryable response. Streaming refuses files outside the
configured library root, and scans omit symlinked media and subtitle sidecars.
Keep library directories writable only by trusted users.

The account identity migration preserves existing account and session IDs and
prevents IDs from being reused after deletion. Back up the database before an
upgrade. Restore the pre-upgrade backup when rolling back to an older server;
do not run an older binary against the migrated database. See [SECURITY.md](../SECURITY.md)
for vulnerability reporting and deployment boundaries.
