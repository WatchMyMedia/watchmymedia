// Stand-in replies for transcoding workers, for tests. Every machine, key,
// address and title here is made up.

import type { components } from '../api/schema'
import type { MadeWorkerKey, Worker, WorkerDetail, WorkerKey, WorkersHub } from '../api/workers'

export const NOW = new Date('2026-12-18T20:00:00Z')
export const VERSION = '3.3.0'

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

export function hub(over: Partial<WorkersHub> = {}): WorkersHub {
  return {
    server: { name: 'Lantern House', capabilities: caps({ hwaccel: 'software', encoder: 'libx264', hevcEncoder: undefined, maxHeight: 2160, speed4k: 30, gpuFilters: false }), limit: 2, used: 1, converts: true },
    workers: [worker('node-a', { used: 1 }), worker('node-b')],
    keys: [key()],
    placement: 'workers_first', placementFromConfig: false, hasKey: true, version: VERSION, image: `ghcr.io/watchmymedia/watchmymedia:${VERSION}`,
    addresses: ['http://192.0.2.10:27587'],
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
