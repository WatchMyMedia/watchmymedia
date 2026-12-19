// Stand-in replies for transcoding workers, for tests. Every machine, key,
// address and title here is made up.

import type { components } from '../api/schema'
import type { JoinRequest, MadeWorkerKey, Worker, WorkerDetail, WorkerKey, WorkersHub } from '../api/workers'

export const NOW = new Date('2026-12-18T20:00:00Z')
/** What a release's server says it runs: stamped with a v. */
export const VERSION = 'v3.3.0'
/** The same release as its packages, images and files are named. */
export const RELEASE = '3.3.0'

type Capabilities = components['schemas']['Capabilities']

export function caps(over: Partial<Capabilities> = {}): Capabilities {
  return {
    detected: '2026-12-18T19:30:00Z', encoder: 'h264_qsv', encoders: ['h264_qsv', 'hevc_qsv', 'libx264'], ffmpeg: '/usr/lib/watchmymedia/ffmpeg', gpuFilters: true,
    hevcEncoder: 'hevc_qsv', hwaccel: 'qsv', libass: true, maxHeight: 2160, overlay: true, speed4k: 62, toneMap: true, ...over,
  }
}

export function worker(name: string, over: Partial<Worker> = {}): Worker {
  return {
    name, state: 'ready', joined: true, safeToStop: false, version: VERSION, keyId: 1, address: '192.0.2.17', capabilities: caps(), software: false, allowSoftware: false,
    paused: false, maxPlays: 0, automatic: 3, limit: 3, used: 0, folders: [], firstSeen: '2026-12-12T18:00:00Z', lastSeen: '2026-12-18T19:59:00Z', ...over,
  }
}

/** A worker that found no GPU it can open. */
export function noGpu(name: string, over: Partial<Worker> = {}): Worker {
  return worker(name, {
    state: 'no_gpu', software: true, limit: 0, automatic: 1, capabilities: caps({ hwaccel: 'software', encoder: 'libx264', hevcEncoder: undefined, maxHeight: 1080, speed4k: undefined, gpuFilters: false }),
    reason: 'Its GPU can’t be used: it takes no plays until it is fixed, or let convert on its processor.',
    diagnostics: [{ encoder: 'h264_qsv', stage: 'device', ok: false, detail: 'no render node in /dev/dri' }, { encoder: 'libx264', stage: 'fixture', ok: true }],
    ...over,
  })
}

export function key(over: Partial<WorkerKey> = {}): WorkerKey {
  return { id: 1, name: 'Cluster', configured: false, created: '2026-12-12T18:00:00Z', lastUsed: '2026-12-18T19:59:00Z', workers: 2, joined: 2, plays: 1, limit: 6, ...over }
}

/** How the server names itself in the lines that start a worker: its ID and its address. */
const ASKS = 'lantern-7f3c,http://192.0.2.10:27587'

/** The server's docker run line for a worker, as it writes it, with a GPU's flags. */
function dockerRun(gpu = '') {
  return `docker run -d --name watchmymedia-worker --restart unless-stopped --network host -v watchmymedia-worker:/data -e WATCHMYMEDIA_WORKER_SERVER=${ASKS}${gpu} ghcr.io/watchmymedia/watchmymedia:${RELEASE} worker`
}

/** The lines the server gives for starting and updating a worker, by GPU. */
export const COMMANDS: NonNullable<WorkersHub['commands']> = {
  linux: `curl -fsSL https://downloads.watchmy.media/worker | sudo sh -s -- --server ${ASKS}`,
  docker: dockerRun(),
  dockerGpu: { intel: dockerRun(' --device /dev/dri'), amd: dockerRun(' --device /dev/dri'), nvidia: dockerRun(' --gpus all') },
  update: {
    deb: `sudo apt install watchmymedia-worker=${RELEASE}`,
    rpm: `sudo dnf install watchmymedia-worker-${RELEASE}`,
    docker: `docker rm -f watchmymedia-worker && ${dockerRun()}`,
    dockerGpu: { intel: `docker rm -f watchmymedia-worker && ${dockerRun(' --device /dev/dri')}`, amd: `docker rm -f watchmymedia-worker && ${dockerRun(' --device /dev/dri')}`, nvidia: `docker rm -f watchmymedia-worker && ${dockerRun(' --gpus all')}` },
  },
}

export function hub(over: Partial<WorkersHub> = {}): WorkersHub {
  return {
    server: { name: 'Lantern House', capabilities: caps({ hwaccel: 'software', encoder: 'libx264', hevcEncoder: undefined, maxHeight: 2160, speed4k: 30, gpuFilters: false }), limit: 2, used: 1, converts: true },
    workers: [worker('node-a', { used: 1 }), worker('node-b')],
    keys: [key()],
    placement: 'workers_first', placementFromConfig: false, hasKey: true, version: VERSION, image: `ghcr.io/watchmymedia/watchmymedia:${RELEASE}`,
    addresses: ['http://192.0.2.10:27587'],
    commands: COMMANDS,
    ...over,
  }
}

/** The Transcoding page before any worker: no key ever made. */
export function emptyHub(): WorkersHub {
  return hub({ workers: [], keys: [], hasKey: false })
}

export function detail(name: string, over: Partial<WorkerDetail> = {}): WorkerDetail {
  return { ...worker(name), keyName: 'Cluster', plays: [], ...over }
}

export function made(over: Partial<MadeWorkerKey> = {}): MadeWorkerKey {
  return {
    key: 'wmw_standinstandinstandinstandin',
    info: key({ id: 2, name: 'Cluster 2', workers: 0, joined: 0, plays: 0, limit: 0 }),
    file: { name: 'watchmymedia-workers.yaml', content: 'apiVersion: v1\nkind: Secret\nstringData:\n  key: "wmw_standinstandinstandinstandin"\n', command: 'kubectl apply -f watchmymedia-workers.yaml' },
    ...over,
  }
}

/** A machine asking to join: a Linux box with an Intel GPU, asked two minutes before NOW. */
export function request(over: Partial<JoinRequest> = {}): JoinRequest {
  return {
    id: 'r1', name: 'nas-box', install: 'deb', system: { os: 'linux', arch: 'amd64', model: 'Intel N100' }, address: '192.0.2.31',
    askedAt: '2026-12-18T19:58:00Z', expiresAt: '2026-12-18T20:08:00Z', ...over,
  }
}

/** The Mac app asking, just now. */
export function macRequest(over: Partial<JoinRequest> = {}): JoinRequest {
  return request({ id: 'r2', name: 'Robin’s Mac mini', install: 'macos-app', system: { os: 'darwin', arch: 'arm64', model: 'Mac mini with M4' }, address: '192.0.2.23', askedAt: '2026-12-18T20:00:00Z', ...over })
}

/** A Mac that joined by approval: a key of its own, VideoToolbox, 7 at once. */
export function macWorker(over: Partial<Worker> = {}): Worker {
  return worker('Robin’s Mac mini', {
    install: 'macos-app', system: { os: 'darwin', arch: 'arm64', model: 'Mac mini with M4' }, ownKey: true, keyId: 9, address: '192.0.2.23', automatic: 7, limit: 7,
    capabilities: caps({ hwaccel: 'videotoolbox', encoder: 'h264_videotoolbox', hevcEncoder: 'hevc_videotoolbox', speed4k: 140 }), ...over,
  })
}
