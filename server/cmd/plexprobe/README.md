# Plex compatibility probe

`plexprobe` reads one library of a Plex Media Server through the adapter the
server's Plex import uses (`internal/plex`) and prints counts and reason codes as
JSON. Use it to check the adapter against a Plex installation you are allowed to
test: unless asked to mark items played (`-mark`, below), it changes nothing on
that server. It enumerates nothing on the network and writes no file. It is not
part of the server and nothing else runs it.

## Run its tests

From `server/`, with the repository's Go toolchain:

```sh
go test ./internal/plex ./cmd/plexprobe
go test -race ./internal/plex ./cmd/plexprobe
```

All fixtures are authored synthetic examples, not captured personal responses.
Tests use `httptest` and never contact Plex. Authentication tests generate
ephemeral keys in memory; fixture credential strings are deliberately fictional.
They prove the adapter's protocol behavior, not that a real Plex service accepts
the assumptions represented by those fixtures.

## Read a live server

Use an explicitly authorized disposable Plex installation and fictional media.
The probe can also run on an existing installation only with its owner's explicit
authorization. It does not enumerate the network, auto-select a server, change a
watch mark, create an account/profile, refresh metadata or migrate credentials.

Configure these environment variables locally. Keep tokens out of shell history,
command arguments, repository files and captured logs; use a secret manager or a
hidden terminal prompt. Do not paste credentials into a chat or a pull request.

| Variable | Meaning |
| --- | --- |
| `WMM_PLEX_PROBE_URL` | Explicit PMS origin, including port; no query, credentials or path. Prefer HTTPS. Explicit HTTP is accepted for a controlled local test. |
| `WMM_PLEX_PROBE_TOKEN` | Token for the user context being tested on that server. The probe does not obtain or guess it. |
| `WMM_PLEX_PROBE_MACHINE_ID` | Independently known machine identifier of the selected test installation. |
| `WMM_PLEX_PROBE_SECTION_ID` | One visible movie or TV section to read. |
| `WMM_PLEX_PROBE_ACCOUNT_ID` | Optional independently verified **PMS-local** history account ID; omit it to probe current state only. Do not copy a cloud account ID here by assumption. |
| `WMM_PLEX_PROBE_HISTORY_SINCE` | Optional RFC3339 lower bound, requiring `WMM_PLEX_PROBE_ACCOUNT_ID`; normalized down to a whole UTC second. Use a recent window when all retained history exceeds the cap. |
| `WMM_PLEX_PROBE_CLIENT_ID` | Optional identifier associated with an existing grant; otherwise the read probe creates a random identifier. The fresh sign-in mode preserves its generated identifier throughout the run. |

Then, from `server/`:

```sh
go run ./cmd/plexprobe -live
```

Without `-live`, the command shows usage without reading credentials or making
requests. The command has a five-minute overall deadline; each request defaults
to 15 seconds and 4 MiB. A collection is capped at 100 pages of 200 items, at most
20,000 items. Reaching a cap is a failure, never a successful truncated import.
For bounded history, set `WMM_PLEX_PROBE_HISTORY_SINCE` locally (for example
`2026-10-01T00:00:00Z`). Invalid timestamps or a lower bound without a history
account ID fail before any network request, including in fresh-auth mode.
It reads all leaves of the one selected section to observe omitted/zero/positive
state fields, rather than filtering to watched items.

Output is JSON with version, capability statuses, counts and sanitized reasons.
`historyCoverage` records the requested scope: `not_requested`, `all_retained`,
or `since`, with the canonical `historySince` for a bounded read. Coverage alone
is not a success verdict: check `history.status`, including after failures.
It excludes server/user IDs, addresses, titles, paths and credentials. Plain `-live`
labels the user binding `caller_supplied_not_verified_by_probe`: valid returned
history filters do not prove that the caller supplied the correct account mapping.
Do not call a report a successful per-user integration merely because both reads
returned HTTP 200. Empty history cannot prove user identity or lifetime coverage.

Exit 0 means the requested reads completed. Exit 1
means a requested capability failed (current-state counts can still be present if
only history failed). Exit 2 means invalid/missing input or arguments. Keep the
report together with the explicit test scenario and expected counts.

### Fresh owner sign-in and renewal

To test the recommended new-device authentication flow, set the same origin,
machine and section variables, plus `WMM_PLEX_PROBE_CLOUD_ACCOUNT_ID` to the
independently known owner account ID. This is a cloud identity, distinct from the
optional PMS history-account ID. An existing `WMM_PLEX_PROBE_TOKEN` is ignored:

```sh
go run ./cmd/plexprobe -live -auth
```

The command shows a transient Plex authorization URL on the terminal's diagnostic
stream. Open it and complete sign-in on Plex's own page. Do not capture that URL
in logs or a pull request. The command verifies the expected owner, renews the new grant,
verifies the owner again and selects the exact owned server resource. It then runs
an unauthenticated PMS identity preflight and checks the resource credential. An
HTTP 401 response can use the explicit owner-only device bridge described
below; a missing credential never silently substitutes the account token.
The JSON report separates `resourcePmsAccess` and its `httpStatus`,
`ownerDeviceBridge`, `pmsCredentialSource` and `pmsIdentityPreflight` from the final
PMS read result. A successful bridge must not conceal the rejected resource JWT.
History identity supplied to the CLI remains separately caller-bound.

Local in-memory copies of the key, client ID and credentials are retained only
until process exit; no private files are written. This does not end remote
credential validity. Authorizing the test grant can add a device entry to Plex; remove
only that temporary test entry in Plex's Authorized Devices settings when finished,
never the server's PMS device. This CLI mode does not automate Home switching or
invited-user checks, and the history ID given to the CLI is not upgraded to a
verified binding.

### Mark items played

`-mark` is the probe's one write, with an undo when asked. It finds out what Plex does when an item is
marked played for a person: which request it takes, whether the view count rises
each time, whether a position is cleared, whether Play History gains an entry,
and whether marking for one person leaves the owner's own state alone. Run it
only on items the server's owner chose for the test, for people they named, and
mark the items unplayed afterwards, in Plex or with `WMM_PLEX_PROBE_MARK_UNDO=1`.

Set the origin, machine and owner variables as for the fresh sign-in, leave out
the section, and name up to five marks, comma separated:

| Entry | Person | Credential used |
| --- | --- | --- |
| `owner=KEY` | the server's owner | the owner's server credential |
| `home:PLEXUSERID=KEY` | a Home member without a PIN | the profile's own, after a Home switch from the owner, checked to be that profile |
| `shared:PLEXUSERID=KEY` | an invited account | their shared credential for this server |

`KEY` is the item's rating key, shown in Plex Web's address when the item is
open. A credential that turns out to be the owner's is refused for anyone else,
and an item the person can't read is never marked. Nor is one they have already
watched or started, unless `WMM_PLEX_PROBE_MARK_WATCHED=1`: marking it unplayed
afterwards would lose their count or their place.

```sh
WMM_PLEX_PROBE_MARKS='owner=KEY,home:PLEXUSERID=KEY' go run ./cmd/plexprobe -live -auth -mark
```

Optional: `WMM_PLEX_PROBE_MARK_METHOD` is `PUT` (the default, as Plex's reference
documents) or `GET` (as some clients send), and `WMM_PLEX_PROBE_MARK_TWICE=1`
marks each item a second time. `WMM_PLEX_PROBE_MARK_UNDO=1` marks each item
unplayed again once the probe has read it after the mark, with
`PUT /:/unscrobble` and the same person's credential, and reads it once more.
That is the only way to undo a mark for an invited account without them. Plex
then holds no view count or last viewed time for the person, so the undo loses
any count or place they had: leave `WMM_PLEX_PROBE_MARK_WATCHED` unset unless
the item is a test item. History options don't apply: the probe finds each
person's history account by the rule above. The report gives, per mark, the
item's type, whether it is an edition, the view count, whether it has a
position and the position in seconds, before and after, the last viewed time in
seconds after the mark, the owner's own count before and after for someone
else's mark, the Play History entries since the mark, and the same state after
an undo. It gives no titles, IDs or addresses.

## What the adapter relies on

The official authentication flow distinguishes `authToken` from PIN polling and
`auth_token` from refresh. Expired authentication can return HTTP 498. Refresh
uses a nonce and a signed device JWT; polling carries a signed JWT in its query,
so errors cannot include URLs. The official resource-discovery example uses
`clients.plex.tv`. Migrating an existing legacy token to JWT can expire that
token; the adapter deliberately omits migration and rejects existing credentials
on new-device authentication calls. [Official PMS/authentication reference](https://developer.plex.tv/pms/#section/Authenticating-with-Plex)

The official reference specifies JWT in `X-Plex-Token`, but PMS 1.43.5 rejected
the resource JWT with HTTP 401. A maintainer reported the same behavior and an
`/api/v2/devices` bridge on 2026-08-25; its maintained client reads a JSON array
whose device credential field is `token`. That path worked for the server's owner. PMS 1.43.6.11212 accepted the owner's
resource credential on 2026-12-07, so the bridge wasn't needed there.
[Maintainer report](https://forums.plex.tv/t/question-on-https-clients-plex-tv-api-v2-resources-and-jwt-authentication/934478),
[client implementation](https://github.com/clambin/mediaclients/blob/main/plex/plextv/plextv.go)

`OwnerDeviceCredential` requires prior verification of the owner and exact owned
resource under the same cloud credential. It selects exactly one matching machine
with product `Plex Media Server`; missing/duplicate matches fail. The device
inventory has no ownership field, so it cannot establish ownership on its own.
This is an owner-only bridge, never a fallback for invited or Home-profile reads.
The server's legacy device credential has a lifetime independent of the test
grant. **Do not remove the PMS device to clean up a probe.** Whatever holds these
credentials must revalidate the cloud grant, stop work when authorization is lost,
and purge all locally held derived credentials on disconnect or revocation even if
a PMS token still works.

The shared-user token endpoint and Home switch are separate maintained-client
paths. A shared token is for the chosen server, not proof of cloud-account access.
PlexAPI maps a verified server owner to local history account 1 and other users to
their exact cloud/Home numeric ID. `ResolveHistoryIdentity` applies that maintained
rule only with verified owner/resource/subject inputs and exact `/accounts`
membership; it rejects missing or ambiguous matches and never compares names.
Its evidence label records a rule plus inventory, not independent playback proof.
Comparing a user token's history without an account filter with the
administrator's history filtered to the resolved local ID corroborates a binding;
empty history cannot. [PlexAPI account implementation](https://python-plexapi.readthedocs.io/en/latest/_modules/plexapi/myplex.html),
[server implementation](https://python-plexapi.readthedocs.io/en/latest/_modules/plexapi/server.html)

Refreshing the original device key returned the owner identity. Managed-profile
access therefore reacquires a profile credential from the renewed owner grant and
verifies the selected profile again before discovering its server credential.
An unprotected profile supports this sequence; PIN-protected profiles stay
unsupported until their authorization and renewal behavior is verified.

GUID expansion with `includeGuids=1` and treating omitted `viewCount` as zero are
maintained-client conventions. The probe uses the former. Its read keeps the
latter as an unknown state; `-mark` reads an omitted count with no last viewed
time as never viewed, as PMS 1.43.6 showed (below). [Base implementation](https://python-plexapi.readthedocs.io/en/latest/_modules/plexapi/base.html),
[video implementation](https://python-plexapi.readthedocs.io/en/latest/_modules/plexapi/video.html)

Marking an item played was checked on PMS 1.43.6.11212 on 2026-12-07, on one
movie, for the owner and for a Home profile without a PIN, switched to from the
owner. `PUT /:/scrobble` with `key` and `identifier=com.plexapp.plugins.library`
was accepted for both. Each call raised that person's view count by one, so two
calls left a count of two, and set the last viewed time to the time of the call.
Marking the profile's item left the owner's count unchanged, and neither mark
added a Play History entry. Before the marks, Plex left the view count out of
the item altogether: an item nobody has viewed has no count, rather than a count
of zero.

The rest was checked on the same server later on 2026-12-07, one mark per
person and item, each marked unplayed again afterwards. A mark on a movie the
owner had started, with a position of about a minute, cleared the position.
Before it, Plex gave no view count, the position, and a last viewed time from
when that play began; after it, a count of one, no position, and the time of
the mark. So an item someone has started and not finished has a last viewed
time and no count, and only a count above zero means watched. A partial play
moves the last viewed time too, so that time alone doesn't show whether a mark
went in. An invited account's shared credential for the server marked a movie
the same way. So did a Home profile's credential on an episode, and `GET` in
place of `PUT`. None of these changed the owner's count or added a Play History
entry. The owner's account had Plex's Sync My Watch State and Ratings on, and
the owner's mark reached plex.tv: the account's private activity showed it
within about 30 seconds, and the title's Discover page showed it watched within
two minutes. Marking the item unplayed on the server cleared both. After
`PUT /:/unscrobble` with the person's own credential, Plex gave no view count,
last viewed time or position, the same as an item never viewed. Not checked:
editions, as the server had none, and whether an invited account's or a Home
profile's mark reaches plex.tv.

History is independently available or unavailable. The [Plex dashboard guide](https://support.plex.tv/articles/200871837-status-and-dashboard/)
describes Play History as a Pass feature; test the API capability instead of
promising that detailed history is free. Cloud-synchronized state is not proof of
playback on the selected server, and does not reconstruct all past viewings.
[Watch-state support article](https://support.plex.tv/articles/sync-watch-state-and-ratings/)
