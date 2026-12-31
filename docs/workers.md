# Transcoding workers

How to have other machines on your network convert plays for the server: mini PCs with Intel
graphics, a box with an NVIDIA card, a Mac. The server stays the server; the workers take the
costly part, converting video a device can't play as it is. For how the server decides what
to convert, see [Playback and transcoding](playback.md).

## What a worker is

A worker is the same program as the server, started as `watchmymedia worker`. A Mac or a
Windows PC runs it from the WatchMyMedia app, a Linux machine from its own package, and Docker
and Kubernetes from the server's image. It joins by asking the server and being approved once
by the code it shows, which gives it a key of its own, or with a key made for a cluster or a
Compose file ([Adding a worker](#adding-a-worker)). It needs no library, no database and no open port: it connects
to the server, and nothing connects to it. When it starts it tests what its ffmpeg can
convert with, as the server does, times itself, and tells the server when it joins. The
server then sends it plays to convert, and the worker sends each piece back as it finishes.
People and apps still connect only to the server, which sends them what the worker made.

What a worker converts, for now, is the video of library plays the server would otherwise
convert itself. The rest stays on the server: plays sent as they are or repackaged, plays
where only the sound is converted, Live TV, recordings still being written, downloads
converted for a phone, adaptive HLS, seek thumbnails, and intro and credits detection. Plays
that need no converting never go to a worker.

A worker reads each file through the server, with nothing to mount, or by itself where it
has the same library folders ([The library folders](#the-library-folders)). It is given the
file of a play it converts while it converts it, and nothing else: it can't list the library,
read the database or sign in as anyone. A workers key is an admin's secret all the same: a
machine on your network with it could join, receive the files of the plays sent to it and
send back the wrong video. Workers talk to the server over plain HTTP, or HTTPS when the
address they are given is `https://`.

A server that has never had a workers key or an approved machine has no workers to list,
and reads nothing for them. It still answers a machine on the local network that asks to
join, so that an admin can approve it.

So far a worker has been tested converting on the processor, and the Docker image and the
Linux packages have been seen to start a worker that joins its server. Nothing has run on a
Kubernetes cluster or converted on a worker's GPU yet.

## Before you start

- **The same local network.** Workers join over the local network only: the server refuses
  a worker whose address isn't on it (10.x, 172.16 to 172.31, 192.168.x, link-local, and
  IPv6 unique local and link-local addresses). Tailscale's addresses, 100.64.0.0/10, count
  as a tailnet, not the local network, and so does a cluster that gives its pods addresses in
  that range. Give workers the server's own address and port, not a public name or a reverse
  proxy's.
- **The server's port open to them.** A server that listens only on its own machine, as the
  setups in [Watching away from home](remote-access.md) make it with
  `WATCHMYMEDIA_BIND=127.0.0.1` or `WATCHMYMEDIA_HOST=127.0.0.1`, can't be reached by a
  worker on another machine.
- **The same version, exactly.** A worker of any other version, older, newer or a
  pre-release, joins and is listed as needing an update, and takes no plays. Update the
  server and its workers together ([Updating](#updating)).
- **A GPU and its driver.** The image carries the Intel and AMD drivers, and an NVIDIA card
  needs the
  [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html)
  on its machine. On the Debian, Ubuntu and Fedora packages the driver comes from the
  distribution ([GPUs](install.md#debian-ubuntu-and-fedora)); a Mac uses VideoToolbox. A
  worker that finds no GPU it can use still joins, but takes no plays until an admin lets it
  convert on its processor. One whose ffmpeg has no H.264 encoder that works at all stops,
  with an error that says to run `watchmymedia probe-transcoder`.
- **Room on the network.** A worker that reads through the server reads a file as fast as it
  converts it, which is faster than it plays until it is 90 seconds ahead: a 4K file of
  80 Mb/s converted at four times its speed is read at about 320 Mb/s, so two such starts
  fill a gigabit link. Giving workers the library folders avoids it.

## Adding a worker

In the web app, **Settings › Transcoding › Add a worker** takes you through it. Its first step
asks where the worker runs:

- **A Mac or a Windows PC**: the WatchMyMedia app, set to help convert only, with no server on
  it ([macOS and Windows](#macos-and-windows)).
- **A Debian, Ubuntu or Fedora machine**: one command that installs the `watchmymedia-worker`
  package and starts it ([The Linux package](#the-linux-package)).
- **Docker**: one `docker run` line ([Docker and Compose](#docker-and-compose)).
- **Kubernetes or Docker Compose**: a file with a key in it ([A key in a file](#a-key-in-a-file)).

### Asking to join

A Mac, a PC, the Linux package and a `docker run` container ask to join. Each finds the
server on the network, or is given its address, and shows a four-character code: the app on
its screen, the Linux command in the terminal, and Docker in `docker logs watchmymedia-worker`.
Settings › Transcoding lists each request under **Machines that asked to help**, and the step
that started it moves on by itself. **Approve…** asks for the code the machine shows, so only a
machine you started can join, whatever name it gives. The Mac and Windows apps can also have an
admin sign in for that approval alone, on the Mac or in the PC's browser
([Signing in to approve a machine](accounts-and-security.md#security)), and approve themselves.

Approved, the machine joins with a key of its own, which no other machine has, and nothing
secret is copied from one machine to the other. Requests come only from the local network
and go away after 10 minutes, and at most five wait at once. **Turn away** keeps that machine
from asking again for a day. **Remove** on a machine's page forgets it and its key; to help
again it asks again, and is approved once more.

### A key in a file

For Kubernetes and Compose, whose machines come and go, the server makes a key that every
machine started with it joins with, with nobody approving each one:

1. **Where it runs.** Kubernetes or Compose, its GPU (Intel, AMD, NVIDIA, or none), the address
   workers reach this server at, a name for the key, and whether the worker will have the
   library folders itself. The page suggests this server's own addresses on the network; from
   inside a Kubernetes cluster it is usually the server's Service, such as
   `http://watchmymedia.media.svc:27587`. An address that isn't on your network is refused
   before any key is made. A name is taken when all its addresses are on your network, or,
   when this server can't look it up, when it is one a home or cluster network gives: one
   word, or one ending in `.local`, `.lan`, `.home`, `.home.arpa`, `.internal`,
   `.localdomain`, `.svc` or `.cluster.local`. Away from home, making a key asks for your
   password first ([Admin settings away from home](accounts-and-security.md#admin-settings-away-from-home)).
2. **The file.** The server makes the key and writes the file that starts the worker with
   the server's address, its version and the key filled in, with the command that starts it.
   The key is in that file and on that page once: the server keeps only its hash. Keep the
   file, or the Secret it makes, with your other secrets.
3. **Start it** with the command, and watch the workers join on the same page. Each one shows
   what it converts with, how many plays it takes at once, and anything wrong, such as a GPU
   it can't open.

| How it starts | File | Command |
|---|---|---|
| Kubernetes | `watchmymedia-workers.yaml` | `kubectl apply -f watchmymedia-workers.yaml` (with `-n <namespace>` when the address is a Service's) |
| Compose | `watchmymedia-worker.yaml` | `docker compose -f watchmymedia-worker.yaml up -d` |

[deploy/workers](../deploy/workers/) has these files as examples, written from the same
templates, with a placeholder key, the address `192.0.2.10` and the version `X.Y.Z` to
replace. A key made this way works for any worker given it as `WATCHMYMEDIA_WORKER_KEY`, as
the env files there show for `docker run` and the Linux package.

### Keys in your configuration

For configuration kept in git, the key can come from the configuration instead, with nothing
made in a browser:

1. `watchmymedia worker-key` prints a new key (`wmw_` and 43 more characters) and reads and
   changes nothing. From the image:
   `docker run --rm ghcr.io/watchmymedia/watchmymedia:X.Y.Z worker-key`.
2. Give it to the server as `workers.key` in `config.yaml`, or `WATCHMYMEDIA_WORKERS_KEY`,
   and restart it. Any key of at least 16 characters works. Settings › Transcoding lists it
   as set in the configuration, and only the configuration changes or removes it.
3. Give the same key to each worker as `WATCHMYMEDIA_WORKER_KEY` (singular `WORKER`), or put
   it in a file and name the file in `WATCHMYMEDIA_WORKER_KEY_FILE`.

On Kubernetes, one Secret can then hold the key for both:

```bash
kubectl -n media create secret generic watchmymedia-worker \
  --from-literal=key="$(docker run --rm ghcr.io/watchmymedia/watchmymedia:X.Y.Z worker-key)"
```

The server's container reads it as `WATCHMYMEDIA_WORKERS_KEY` from that Secret, and the
workers' DaemonSet from one of the examples in [deploy/workers](../deploy/workers/), without
the Secret at its top, reads it as `WATCHMYMEDIA_WORKER_KEY` as it does now. Which machine
takes a play can be set the same way, with `workers.placement`
([Which machine takes a play](#which-machine-takes-a-play)).

## Kubernetes

The server runs as you run it now, one replica with its data on a volume; the files here
start only the workers. Each is a Secret with the key and a DaemonSet: one worker on each
node that matches, with one GPU where the file asks for one, named after its node, so a pod that replaces it keeps its
name and what an admin set for it. A worker has no Service, no volume claim and no cluster
rights; an `emptyDir` of up to 2 GiB at `/work` holds the few seconds of video waiting to be
sent. One worker converts several plays at once, so one a node is enough. Its pod gets 60
seconds to finish what it is converting when it is stopped.

| Example | Nodes | The GPU |
|---|---|---|
| [kubernetes-intel.yaml](../deploy/workers/kubernetes-intel.yaml) | `intel.feature.node.kubernetes.io/gpu: "true"` | `gpu.intel.com/i915: 1` from Intel's GPU device plugin; a GPU on the xe driver (Lunar Lake, Battlemage and later) is `gpu.intel.com/xe` |
| [kubernetes-amd.yaml](../deploy/workers/kubernetes-amd.yaml) | `feature.node.kubernetes.io/amd-gpu: "true"` | `amd.com/gpu: 1` from AMD's GPU device plugin |
| [kubernetes-nvidia.yaml](../deploy/workers/kubernetes-nvidia.yaml) | `nvidia.com/gpu.present: "true"` | `nvidia.com/gpu: 1` from NVIDIA's device plugin; add `runtimeClassName: nvidia` where NVIDIA's runtime isn't the node's default |
| [kubernetes-dri.yaml](../deploy/workers/kubernetes-dri.yaml) | `watchmy.media/worker: "true"`, which you set | The node's `/dev/dri`, in a privileged container, with the node's render group |
| [kubernetes-no-gpu.yaml](../deploy/workers/kubernetes-no-gpu.yaml) | `watchmy.media/worker: "true"`, which you set | None: it converts on the node's processor once an admin allows it |
| [kubernetes-library.yaml](../deploy/workers/kubernetes-library.yaml) | as the Intel one | as the Intel one, with the library folders mounted read-only at the server's paths |

The first three need the vendor's device plugin, and Node Feature Discovery (NVIDIA's GPU
Feature Discovery for NVIDIA) to label the nodes; the plugin gives each pod its GPU's
device. For a cluster without the plugin, the `/dev/dri` form works with Intel and AMD:
label each node that should run a worker. The worker joins the group that owns the GPU's
device by itself, since its pod starts as root; the file can also name the node's render
group (`supplementalGroups`), whose number `getent group render` prints on the node.

```bash
kubectl label node node-a watchmy.media/worker=true
kubectl -n media apply -f watchmymedia-workers.yaml
kubectl -n media get pods -l app=watchmymedia-worker -o wide
kubectl -n media logs ds/watchmymedia-worker
```

`kubectl logs ds/…` shows one worker's log; give a pod's name for another's.

## Docker and Compose

The worker runs from the server's own image with the command `worker`. Add a worker's Docker
step gives the line, with this server and its version filled in and the GPU you chose. The
container asks to join, and `docker logs watchmymedia-worker` shows its code
([Asking to join](#asking-to-join)). Its key is kept in the `watchmymedia-worker` volume, so it
joins again by itself when the container is made again:

```bash
docker run -d --name watchmymedia-worker --restart unless-stopped --network host \
  -v watchmymedia-worker:/data -e WATCHMYMEDIA_WORKER_SERVER=http://192.0.2.10:27587 \
  --device /dev/dri ghcr.io/watchmymedia/watchmymedia:X.Y.Z worker
```

With a key made for it instead ([A key in a file](#a-key-in-a-file)), the env file holds the
server and the key, as [docker-intel.env](../deploy/workers/docker-intel.env) does with your
values in it:

```bash
docker run -d --name watchmymedia-worker --restart unless-stopped --stop-timeout 60 \
  --env-file watchmymedia-worker.env -e WATCHMYMEDIA_WORKER_NAME="$(hostname)" \
  --device /dev/dri \
  ghcr.io/watchmymedia/watchmymedia:X.Y.Z worker
```

For an NVIDIA card, `--gpus all` in place of `--device /dev/dri`
([docker-nvidia.env](../deploy/workers/docker-nvidia.env)). With the library folders, add a
read-only `-v` for each at the server's path
([docker-library.env](../deploy/workers/docker-library.env)). As with the server, the worker
runs as `PUID` and `PGID` (1000 unless set) in the group that owns `/dev/dri`.

The Compose files do the same: [compose-intel.yaml](../deploy/workers/compose-intel.yaml),
[compose-nvidia.yaml](../deploy/workers/compose-nvidia.yaml) and
[compose-library.yaml](../deploy/workers/compose-library.yaml), started with
`docker compose -f watchmymedia-worker.yaml up -d`. They give the container the machine's
host name (`uts: host`), which the worker goes by.

The image's health check reports the worker healthy once it has joined its server, so
`docker ps` shows whether it has; `docker logs watchmymedia-worker` shows why not.

## The Linux package

On Debian 12 and 13, Ubuntu 24.04 and 26.04, and Fedora 44 and 45, for amd64 and arm64, a
machine that only converts plays takes the `watchmymedia-worker` package. The command refuses
other releases, derivatives such as Linux Mint included, before it changes anything: run the
worker in Docker there. Add a worker gives the command, which names your server
by its ID, address and public key:

```bash
curl --proto '=https' -fsSL https://downloads.watchmy.media/worker | sudo sh -s -- --server ID,ADDRESS,KEY
```

It adds WatchMyMedia's apt or dnf repository, checking that its key is WatchMyMedia's,
installs the package, writes the server into the worker's settings and starts it. Where the
server runs another version, the worker first moves to it. Then the command shows what to
approve:

```text
Found Den at http://192.168.1.10:27587.
Asking to join as nas-box. Code: 7KQ2
Approve it on Den, in Settings > Transcoding.
```

An admin types that code on the server, in Settings › Transcoding. The command reads it from
the worker itself, not from its log, which shows whatever answers at the server's address.
With the server's public key, the worker knows it is asking that server before it first
asks. Without `--server` the worker asks the server it finds on the network. Run again, it
changes nothing that is already in place, and shows the code again, or that the worker has
joined. Run with another server, the worker first leaves the one it joined, which forgets
this machine, then asks the new one. If the worker hasn't asked within ten minutes, it stops waiting; the worker goes on
trying, and running the command again shows the code once it has.

- It runs as its own `watchmymedia-worker` user, in the `render` group. Its settings are in
  `/etc/watchmymedia-worker/worker.env`, which only root and the worker can read; its key,
  the server it follows and each play's files are in `/var/lib/watchmymedia-worker`, which
  only the worker can read. It answers no health checks: systemd watches it.
- It runs what its server sends it, so its service keeps it in a sandbox: it writes only its
  own folder, holds no privileges, and opens no device but the GPU's: Intel's and AMD's
  under `/dev/dri`, and NVIDIA's `/dev/nvidia*`. `/home` is hidden from it, so a library
  there is sent by the server file by file. See
  [The Linux package's sandbox](#the-linux-packages-sandbox) to loosen it.
- It stays on its server's version. When the server runs another one, the worker writes
  `update.json` in its folder, and the package's `watchmymedia-worker-update.path` installs
  that version with apt or dnf, older or newer. WatchMyMedia's repositories hold the last
  ten releases and no pre-releases, so a worker can't follow a server on a beta, or on a
  release older than those ten: it stays where it is until its server is on one it can
  follow, and `journalctl -u watchmymedia-worker-update` says why. A release that isn't
  in the repositories yet is tried again after 5 minutes, then less often, up to every
  6 hours. The worker never moves to a version from before workers joined by approval
  (3.3.0), nor more than once in 15 minutes.
- The system's own updates (`apt upgrade`, `dnf upgrade`) leave the worker alone, so they
  never take it past its server: the package pins its own version for apt
  (`/etc/apt/preferences.d/watchmymedia-worker.pref`; a pin of yours on the whole
  repository doesn't change that, one of yours for `watchmymedia-worker` does), and for dnf
  hides every repository's versions of the worker, WatchMyMedia's and any other
  (`/etc/dnf/repos.override.d/50-watchmymedia-worker.repo`). Only its update unit moves
  it, reading WatchMyMedia's repository alone, so another repository that is down doesn't
  stop it.
- To stop the worker updating by itself, create an empty file named `no-auto-update` in
  its folder and restart it:
  `sudo touch /var/lib/watchmymedia-worker/no-auto-update` and
  `sudo systemctl restart watchmymedia-worker`. The server's page then shows its updates
  as off. Delete the file and restart it to turn them back on. While they are off, choose
  the version by naming it:
  `sudo apt-get install --allow-downgrades watchmymedia-worker=3.3.0`, or
  `sudo dnf install --repo=watchmymedia --setopt=watchmymedia.excludepkgs= watchmymedia-worker-3.3.0`.
- Removing the package tells the server the worker has left, when the server can be
  reached (if it can't, remove the worker there, in Settings › Transcoding), and removes its
  folder, with the machine's key and the server it followed, on Debian, Ubuntu and Fedora
  alike. `worker.env` stays: `sudo apt-get purge watchmymedia-worker` removes it and the
  repository's entry on Debian and Ubuntu; on Fedora dnf keeps it as `worker.env.rpmsave`
  if you changed it, and the repository's key stays in rpm's keyring, as every
  repository's does: `sudo rm -r /etc/watchmymedia-worker` and
  `sudo rpmkeys --delete 3C3CE93DA59EBE83C4B3ED24CB959CFB56BCDBB9` remove those. A worker
  the server removed waits rather than exiting.
- It can't be installed beside the server's package, and the script refuses a machine that
  has the server.

The server's own package carries the worker's service too, off until you turn it on, for a
machine that runs both. Its settings are in `/etc/watchmymedia/worker.env`. Put the
`worker.env` Add a worker wrote in its place, or fill in the server's address and key, then
start it:

```bash
sudo install -m 0640 -o root -g watchmymedia worker.env /etc/watchmymedia/worker.env
sudo systemctl enable --now watchmymedia-worker
journalctl -u watchmymedia-worker
```

It runs as the `watchmymedia-worker` user, as in the worker's own package, never as the
server's `watchmymedia`, and in the same sandbox, since it runs what another server sends it.
The server's own files are closed to that user and hidden from it as well:
`/var/lib/watchmymedia` (the database, keys and backups), `/var/cache/watchmymedia` and
`/etc/watchmymedia`. If `config.yaml` moves the server's data or cache elsewhere, hide that
folder too: `sudo systemctl edit watchmymedia-worker` and add, under `[Service]`,
`InaccessiblePaths=-/srv/watchmymedia` with your folder's path. An update restarts it only if
it was running; removing the package stops and disables it with the server. When the server refuses its key, the
worker stops and is not started again, since the same key would be refused again. Fix
`worker.env`, then `sudo systemctl restart watchmymedia-worker`.

## macOS and Windows

The Mac and Windows apps can each be a worker, with no server on the computer. On first launch
the app asks what the computer will do, and **Help my server convert video** makes it a
worker. It lists the WatchMyMedia servers on the network, or takes an address (**Other
Server…** on a Mac, **Enter an address…** on a PC). It asks the one you pick to join and shows
its code ([Asking to join](#asking-to-join)). Then it tests what it converts with, for about a
minute, and says it is ready. A computer that is a server now switches with **Make This Mac a
Worker…** in the Mac's menu, or **Make this PC a worker…** in the Windows tray's. That stops
the server and keeps its library, and **Use as a Server…** switches back.

- **A Mac** converts with VideoToolbox. It converts from when someone logs in, or, with
  **Starts** set to **Before anyone logs in**, as a system service after a restart with nobody
  logged in ([Mac app](install.md#mac-app)).
- **A PC** tests the NVIDIA, Intel or AMD card it finds. It converts from when someone signs
  in, or, with **Before anyone signs in**, as the Windows service `WatchMyMediaWorker`
  ([A worker for another server](../windows/README.md#a-worker-for-another-server)).
- Both keep the computer awake while it's plugged in and while they convert. Their Settings
  have **Take new plays**, **Plays at once**, the name, **Starts**, **Update automatically**,
  and **Leave**, which has the server forget the computer. They move to their server's exact
  version by themselves ([Updating](#updating)).

Without the app, the program from the server's archive runs a worker too
([the server on its own](install.md#the-server-on-its-own)), with ffmpeg beside it, where the
worker finds it. In the folder you unpacked, run the program with the word `worker`. It is
named for its version and system there, such as `watchmymedia-X.Y.Z-darwin-arm64`; the
examples call it `watchmymedia`. Given a key made for it ([A key in a file](#a-key-in-a-file)),
on a Mac:

```bash
WATCHMYMEDIA_WORKER_SERVER=http://192.0.2.10:27587 \
WATCHMYMEDIA_WORKER_KEY=wmw_… \
./watchmymedia worker
```

and in PowerShell on Windows:

```powershell
$env:WATCHMYMEDIA_WORKER_SERVER = "http://192.0.2.10:27587"
$env:WATCHMYMEDIA_WORKER_KEY = "wmw_…"
.\watchmymedia.exe worker
```

It runs until you stop it: Ctrl+C lets it finish what it is converting first, and a second
Ctrl+C stops it at once. Nothing installs it as a service that way.

## The library folders

**Through the server**, the default: the worker asks the server for each file as ffmpeg
reads it, a few blocks ahead, and needs nothing mounted. It costs the server's disk and the
network the reading, on top of the converted video coming back.

**By itself**, where the worker has the same files: give it the library folders, read-only,
at the same paths as the server has them, and it notices by itself. Where they are at other
paths on the worker, `WATCHMYMEDIA_WORKER_PATHS` says where, as pairs of the server's folder
and the worker's, comma between pairs: `WATCHMYMEDIA_WORKER_PATHS=/media=/mnt/media`. Each
path is absolute, as each machine sees it, a Windows server's included; a file under several
goes by the longest. Told that the worker will have the library folders, Add a worker writes
a read-only mount for each into the file, at the server's path, with a note on where to point
it. The worker reads them as its own user: `PUID` (1000 unless set) in Docker and on
Kubernetes, and `watchmymedia-worker` with either Linux package, which has to be let in to
each folder as the server's user is ([install](install.md#debian-ubuntu-and-fedora)):
`sudo setfacl -R -m u:watchmymedia-worker:rX <folder>`. A text subtitle track inside a file
that has to be burned in is usually sent by the server as a small file of its own, so the
worker doesn't read the whole file twice.

Before a worker reads a library folder's files by itself, it proves it has the same files.
The server names a play's file, its size, three 4 KB ranges at random places in it and a
random number, and the worker answers with a SHA-256 hash of the number and those ranges as
its own copy has them; the server compares it with its own. A match holds for that folder
while the worker stays joined. A missing file, one of another size, a copy that differs or
one it can't read sends the play through the server, without the viewer noticing; a file
there that later is missing or of another size has the folder checked again.

To see which a worker uses, open it in Settings › Transcoding: each library folder it has
been offered says whether it reads the files itself or through this server, and why (it has
no such file, its file is another size, or its copy differs from the server's). For admins,
Activity says it in the Stream details of each play a worker converts. The server's log has a line, `worker reads a
library folder`, whenever a worker's answer for a folder changes.

## Which machine takes a play

Settings › Transcoding has three choices, for plays that start from then on; plays already
going stay where they are:

- **Workers first**, the default: a play goes to a worker that can take it, and this server
  converts it only when none can.
- **This server first**: this server converts until it is converting all it can, then plays
  go to workers.
- **Workers only**: this server never converts video. A play no worker can take is turned
  away as busy, as a full server turns one away. With no worker joined, that is every play
  that needs converting.

`workers.placement` in `config.yaml` (`WATCHMYMEDIA_WORKERS_PLACEMENT`: `workers_first`,
`server_first` or `workers_only`) sets it instead, and the page then can't change it. Without
any workers key none of it applies, and the server converts every play itself.

Among the workers that may take a play, the one that gives the device more of what it asked
for comes first: subtitles burned in as asked, then the taller picture, HDR kept, colors
mapped right, and HEVC. Between equals, the one with the most of its limit free takes it. A
worker is passed over while it is paused, testing, on another version, without a GPU and not
allowed to convert without one, stopping, or full. So is one whose GPU failed a play a short
while ago, for 30 seconds at first and up to 15 minutes if it goes on failing, unless only
workers may convert and no other can take the play.

Each machine converts so many plays at once. This server's limit is
`transcode.max_sessions`, set from its speed test unless you set it
([GPUs](playback.md#gpus)). A worker's comes from its own speed test by the same rules,
unless it is started with `WATCHMYMEDIA_WORKER_MAX` or an admin sets **Plays at once** on its
page, which wins. A play on a worker counts against the worker's limit, not the server's.
When every machine that may take a play is full, the play is refused with a busy reply, as
a server on its own refuses one when it is full.

For admins, Activity names the machine converting each play, and shows each worker's share
in use beside this server's.

## Keeping workers running

Settings › Transcoding lists this server and each worker with its state, and the keys. A
worker's page has what it is converting now, what it converts with, how it reads each library
folder, and what you can set for it. What you set is kept by the worker's name, so a machine
that joins under that name keeps it:

- **Take new plays.** Turned off, the worker takes no new plays. A play on it moves its next
  part to a machine of the same kind, where the viewer sees nothing, and otherwise finishes
  on this worker. Turn it off before shutting the machine down, and wait until its page says
  it is safe to stop.
- **Plays at once.** Automatic, from its speed test or `WATCHMYMEDIA_WORKER_MAX`, or a
  number from 1 to 64.
- **Test again.** It tests what it converts with again, which takes about half a minute; it
  takes no new plays meanwhile, and its plays carry on.
- **Use it without a GPU**, for a worker that found none: it then converts on its processor.
- **Remove.** For a machine that joined by approval, it revokes the machine's key at once:
  the machine stops converting for this server, and its plays move to another machine where
  one can take them. To help again it asks again, and is approved once more. A worker on a
  shared key is removed only once it isn't running, since it would join again with that key:
  stop it first, or revoke the key. One on a shared key not heard from for a week leaves the
  list by itself.

| State | What it means |
|---|---|
| Ready | It takes plays |
| Testing | It is testing what it converts with again |
| Needs update | It runs another version than the server, and takes no plays |
| No GPU | It found no GPU it can use, and takes no plays until it is allowed to convert without one |
| Paused | Take new plays is off |
| Stopping | It was told to stop, and is finishing what it converts |
| Not answering | It isn't connected: it stopped, or the server lost it |

### Stopping a worker

Stopping a worker (`docker stop`, deleting its pod, `systemctl stop`, or Ctrl+C) lets it
finish first: it tells the server, which sends it nothing more, finishes the parts it is
converting and leaves. A second stop stops it at once. The files give it 60 seconds. Its
page says when it is safe to stop: paused with no plays left on it, or stopping with nothing
left to convert.

When a worker stops or is lost (the server notices within two seconds of its connection
closing, or 15 seconds of silence), each play on it converts its next part on another
machine, from where it got to. On a machine of the same kind, with the same GPU, driver and
version, the play carries on without a break. On another kind, or on this server, the video
can't follow on from what the player has, so that stream ends and the app starts another
where the play was, after a short wait. A play no other machine can take ends.

A play whose conversion fails twice on a worker leaves it the same way and isn't given back to
it. One that a worker can't start at all starts on another machine, or on this server where
your setting lets it convert.

When the server restarts, every play ends, as it always has. Workers keep trying to reach it,
waiting up to 30 seconds between tries, and join again by themselves.

### Revoking a key

Under the keys on Settings › Transcoding, **Revoke** cuts off at once every worker that
joined with the key, and none can join with it again; the plays on them move to another
machine where one can take them. The workers stay listed with their settings, in case they
join again with a new key. Away from home it asks for your password first. The key in the
configuration isn't revoked here: change or remove it there.

A worker refused its key stops. The Linux package's stays stopped; Docker and Kubernetes
start it again with a growing wait, and each start is one more wrong key, so stop those
workers or start them with a new key.

### Updating

A worker takes plays only on the server's exact version, so update them together. While
they differ, the workers not yet updated are listed as needing an update and take no plays,
and the server converts in their place; with Workers only, plays that need converting are
turned away until a worker is on the server's version.

- **Kubernetes**: the image's tag, in the file or with
  `kubectl -n media set image ds/watchmymedia-worker worker=ghcr.io/watchmymedia/watchmymedia:X.Y.Z`.
- **Docker**: `docker rm -f watchmymedia-worker`, then the same `docker run` with the new tag.
  A worker that asked to join keeps its key in its volume and joins again by itself.
- **Compose**: the tag in the file, then `docker compose -f watchmymedia-worker.yaml up -d`.
- **The Linux package**: the worker's package installs its server's version itself; the
  server's package updates with the system's other updates.
- **The Mac app**: it moves itself to the server's exact version, newer or older, unless
  automatic updates are off (`no-auto-update`, below). The app does it while someone is
  logged in, the service before anyone is. It downloads that release from
  downloads.watchmy.media, checks the download's signature and the app's, waits for the
  worker's plays to finish or move to another machine, replaces the app and starts it again.
  It installs only an app whose service runs WatchMyMedia's own helper alone (the launch
  constraint in its service's settings), checks the new app again just before it replaces the
  old one and once it is in place, and puts the old one back if that check fails. It keeps
  the old app until the new one has passed a last check at its first start, and puts the old
  one back then too if it fails. The app also checks its worker program's signature before it
  runs it and once it has started, and refuses one WatchMyMedia didn't sign: it puts the old
  app back, and the worker's page says why. When the old app can't be put back, the worker
  neither joins its server nor converts, and its page says so; it tries again after a minute,
  doubling to once an hour, and the page says when. Where the service runs the worker, only
  the service installs updates. When the app does it, another program running as the same
  account could change the new app's files after they are checked; the checks above refuse a
  worker program changed that way, and anything else such a program could do, it could
  already do as that account. Plays still going after half an hour put the update off. A
  version that fails is tried again an hour later, then two hours, doubling to once a day,
  and the worker's page says why; another version is tried at once. A worker updated three
  times in an hour, or six in a day, waits before the next. The feed keeps the ten newest
  releases of each channel, so a server on an older version is said to be too old for the
  Mac's updates: update the server. The app must be one the account can replace (installed by
  that account), or the update fails without asking for a password: install the new version
  by hand.
- **The Windows app**: it follows the server's version, but never to one before 3.3.0. With
  **Update automatically** on, a scheduled task installs it with nobody there: any version,
  newer or older, for the worker the service runs (**Before anyone signs in**), and only a
  newer release of the kind installed, a beta only over a beta, for one that runs while
  someone is signed in, since that person could write what it asks for. Anything else, and
  any version with Update automatically off or after a try failed, waits in the tray's menu
  as **Install WatchMyMedia X…**, which asks for an administrator. The version comes from the download site's release
  list, and only an installer whose size, SHA-256, update signature and Authenticode signature
  all match is installed
  ([A worker for another server](../windows/README.md#a-worker-for-another-server)).

## Troubleshooting

**A worker doesn't appear.** Read its log: `kubectl logs`, `docker logs watchmymedia-worker`
or `journalctl -u watchmymedia-worker`. On Kubernetes, no pods at all means no node has the
label the file selects; a pod that stays Pending is on a node that doesn't offer the GPU the
file asks for (`kubectl describe pod` says so): install the device plugin, or use the
`/dev/dri` form and label the nodes. A pod the server refuses restarts over and over
(CrashLoopBackOff). In the log (in Docker each line is JSON, with these words in `msg`):

- `worker can't reach the server; trying again`, with the error: the address or port is
  wrong, or a firewall is in the way. The worker keeps trying.
- `the server takes no workers: give it a workers key`: the server has no key. Make one with
  Add a worker, or set `WATCHMYMEDIA_WORKERS_KEY` and restart the server.
- `error: the server refused the worker (401 Unauthorized: not a key this server takes)`:
  the key is wrong or revoked. The server's log says `worker refused: not a key this server
  takes`, with the worker's name and address.
- `error: the server refused the worker (403 Forbidden: workers join from the local network
  only)`: the server sees the worker's address as off the local network: a Tailscale
  address, a pod network in 100.64.0.0/10, a public IPv6 address, or a proxy between them.

The server's log has `worker joined` for each worker that joins, with its version, what it
converts with and where from. Two machines with the same name take each other's place over
and over: give each its own `WATCHMYMEDIA_WORKER_NAME`.

**Turned away for a while.** Ten wrong keys from one address in five minutes have every join
from that address refused, even with the right key, until the five minutes have passed. The
worker waits and tries again by itself.

**Needs update.** The worker's page names both versions. On the worker's machine,
`/usr/lib/watchmymedia/watchmymedia version` prints its version with the Linux packages
(`watchmymedia version` with the server's), and
`docker exec watchmymedia-worker watchmymedia version` in Docker.

**No GPU.** The worker's page says what failed, such as `/dev/dri/renderD128: permission
denied`. Fix it and press Test again, or let it convert on its processor. To see every test,
run `watchmymedia probe-transcoder` on the machine as the worker runs:
`docker run --rm --device /dev/dri ghcr.io/watchmymedia/watchmymedia:X.Y.Z probe-transcoder`
with Docker (or `--gpus all`),
`sudo -u watchmymedia-worker /usr/lib/watchmymedia/watchmymedia probe-transcoder` with
either Linux package. In a container the GPU has to be given to it:

- Intel and AMD in Docker: `--device /dev/dri`. The image puts the worker in the group that
  owns the device, whatever the host calls it.
- NVIDIA in Docker: the NVIDIA Container Toolkit and `--gpus all`.
- Kubernetes with a device plugin: the plugin gives the pod the device. Without one, a GPU
  mounted from the node opens only in a privileged container with the node's render group:
  use the `/dev/dri` form.
- The Linux package: the distribution's driver ([GPUs](install.md#debian-ubuntu-and-fedora)).
  Its sandbox opens only the GPU's devices; one it refuses says `operation not permitted`.

### The Linux package's sandbox

The worker's service lets it open the devices of an Intel, AMD or NVIDIA GPU and no others,
by their kind in `/proc/devices` (`drm`, and `nvidia*`). To check it on a machine with
one of those GPUs, after the worker has joined:

```bash
grep -E ' (drm|nvidia.*)$' /proc/devices
systemctl show watchmymedia-worker -p DevicePolicy -p DeviceAllow
journalctl -u watchmymedia-worker -b | grep -iE 'gpu|not permitted'
```

The first lists the GPU's kinds of device, and the second what the worker may open; the
worker's page on the server then shows its GPU's encoders, and its test passes. A
`not permitted` in the log is the sandbox refusing a device, or a call the GPU's driver
makes.

To loosen it, `sudo systemctl edit watchmymedia-worker` and add lines under `[Service]`,
then `sudo systemctl restart watchmymedia-worker`. For a Rockchip board's encoder, whose
devices are in the `video` group:

```ini
[Service]
SupplementaryGroups=video
DeviceAllow=/dev/mpp_service rw
DeviceAllow=/dev/rga rw
DeviceAllow=/dev/mali0 rw
DeviceAllow=char-dma_heap rw
```

NVIDIA's encoder needs `/dev/nvidia-uvm`, which appears once the driver's `nvidia-uvm`
module is loaded. A desktop loads it; on a machine without one, the driver loads it the
first time a program asks, with `nvidia-modprobe`, which can't in the worker's sandbox: the
worker can gain no privileges and load no modules. Where `ls /dev/nvidia-uvm` finds nothing,
have systemd run it, outside the sandbox, before each start of the worker:

```ini
[Service]
ExecStartPre=+/usr/bin/nvidia-modprobe -u -c=0
```

(`-u` names the unified-memory module, which it loads, and with `-c=0` it makes that
module's device, `/dev/nvidia-uvm`; `command -v nvidia-modprobe` says where it is, if not in
`/usr/bin`.)

NVIDIA's driver lets every user open its devices unless its module options say otherwise.
Where they set `NVreg_DeviceFileGID` and `NVreg_DeviceFileMode=0660`, as Debian's driver
packages offer (commented out, with the `video` group, 44), `ls -l /dev/nvidia0` shows that
group, and the worker, in `render` alone, needs it too: add `SupplementaryGroups=video` under
`[Service]`, as for a Rockchip board.

On Linux the server converts with NVENC, Quick Sync, VA-API (which AMD's GPUs use there: AMF
is for Windows) and Rockchip's encoder, not with a V4L2 encoder such as a Raspberry Pi's, so
there is nothing to open for one.

For a library under `/home`, `ProtectHome=read-only`. To lift the device and system call
limits altogether, to see whether they are what stops a GPU:

```ini
[Service]
DevicePolicy=auto
DeviceAllow=
SystemCallFilter=
```

**Plays don't go to workers.** Activity says which machine converts each play. A play stays
on the server when it needs no converting, when it is one a worker doesn't convert yet (Live
TV, a recording still being written, a download), with This server first while the server
has room, or when every worker is paused, full, on another version or without a GPU.

**Large files start slowly.** The worker is reading them through the server: give it the
library folders ([The library folders](#the-library-folders)).

## Settings reference

A worker takes its settings from its environment only; it reads no `config.yaml`.

| Variable | Default | What |
|---|---|---|
| `WATCHMYMEDIA_WORKER_SERVER` | none: required | The server's address: `http://` or `https://`, a host and a port, nothing after, such as `http://192.0.2.10:27587` |
| `WATCHMYMEDIA_WORKER_KEY` | none: this or the next is required | The workers key |
| `WATCHMYMEDIA_WORKER_KEY_FILE` | none | A file holding the key, in place of the one above (not both) |
| `WATCHMYMEDIA_WORKER_KEY_FD` | none | The number of an open descriptor the worker inherits (on Windows, an inheritable handle) to read the key from, for a program that starts the worker and keeps the key out of its environment. Not with `WATCHMYMEDIA_WORKER_KEY` |
| `WATCHMYMEDIA_WORKER_KEY_STDIN` | none | `1` to read the key from the first line of standard input (an empty line is none), for a program that can pass the worker only its standard input. Not with either of the two above |
| `WATCHMYMEDIA_WORKER_NAME` | the machine's host name | What the server calls it, 1 to 64 characters, with no slash and not `add`: each machine needs its own |
| `WATCHMYMEDIA_WORKER_DIR` | `watchmymedia-worker` in the system's temporary folder | Its working folder: the plays it converts, and its last test |
| `WATCHMYMEDIA_WORKER_MAX` | `0`, from its speed test | Plays it converts at once, unless an admin sets Plays at once on its page |
| `WATCHMYMEDIA_WORKER_PATHS` | none | Where it has the server's library folders, as `server=worker` pairs, comma between pairs |
| `WATCHMYMEDIA_WORKER_HEALTH` | `127.0.0.1:27587` | A loopback address and port that answer `GET /api/health` (200 once joined, 503 until then), or `off`. Nothing answers when the port is taken, as by a server on the same machine |
| `WATCHMYMEDIA_TRANSCODE_HWACCEL`, `WATCHMYMEDIA_TRANSCODE_DEVICE`, `WATCHMYMEDIA_FFMPEG_PATH` | as for the server | What it converts with ([GPUs](playback.md#gpus)); ffmpeg is looked for beside the program, then on `PATH` |
| `WATCHMYMEDIA_LOG_LEVEL`, `WATCHMYMEDIA_LOG_FORMAT` | `info`, `text` (`json` in the image) | Its log, as [the server's](server-log.md#the-log-itself) |

A worker runs its server's exact version. When the server runs another, from 3.3.0 on, the
worker names it in `update.json` in its folder, which the Mac and Windows apps and the Linux
package install. An empty file named `no-auto-update` in the worker's folder stops that: restart
the worker after making or deleting it. A server before 3.3.0 can't take workers that join by
approval, so the worker stays as it is and says the server needs updating first.

The Linux package's service sets `WATCHMYMEDIA_WORKER_DIR=/var/lib/watchmymedia-worker` and
`WATCHMYMEDIA_WORKER_HEALTH=off`; the Kubernetes files set the folder to `/work` and the name
to the node's.

The server's own:

| `config.yaml` | Variable | Default | What |
|---|---|---|---|
| `workers.key` | `WATCHMYMEDIA_WORKERS_KEY` | none | A key workers may join with, at least 16 characters, beside those made in Settings |
| `workers.placement` | `WATCHMYMEDIA_WORKERS_PLACEMENT` | unset: Settings chooses, Workers first until changed | `workers_first`, `server_first` or `workers_only`; set here, it wins over Settings |

`GET /api/settings/workers` gives admins what Settings › Transcoding shows of the workers,
their keys and the placement.
