import type { components } from '../api/schema'
import type { MadeWorkerKey, Placement, Worker, WorkerFileRequest, WorkerFolder, WorkerKey, WorkersHub, WorkerState } from '../api/workers'
import { resolveStep, type FlowStep } from './flowSteps'
import { plural, relativeTime, resolutionLabel, sentence } from './format'
import { encoderLabel } from './transcodingSettings'

// Transcoding workers in words: how the Transcoding page says where video is
// converted, each machine's state, the keys and what revoking one does, the
// Add a worker steps, and Activity's line for each machine. Only words and
// rules: the pages draw them.

/** Where the guide to workers is. */
export const WORKERS_GUIDE = 'https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/workers.md'

type Capabilities = components['schemas']['Capabilities']
type MediaSide = components['schemas']['ActivityMediaInfo']
type Tone = 'ok' | 'warn' | 'err' | 'now' | 'off'

/** "a", "a and b", "a, b and c". */
export function listed(items: readonly string[]): string {
  return items.length < 3 ? items.join(' and ') : `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`
}

/** "12 December", with the year when it isn't this one. */
export function dayWords(iso: string | undefined, now = new Date()): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'long', ...(d.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) })
}

// ---------------------------------------------------------------- the machines

/** Only a ready worker takes new plays; the others' limits aren't free. */
export function takesPlays(w: { state: WorkerState }): boolean {
  return w.state === 'ready'
}

/** With no worker listed and no key to join with, the page is as it was before workers. */
export function noWorkersYet(hub: Pick<WorkersHub, 'workers' | 'keys'>): boolean {
  return hub.workers.length === 0 && !hub.keys.some((k) => !k.revoked)
}

/** Plays at once every machine that takes plays converts, and how many convert now. */
export function capacity(hub: Pick<WorkersHub, 'server' | 'workers'>): { limit: number; used: number; readyWorkers: number } {
  const ready = hub.workers.filter(takesPlays)
  return {
    limit: (hub.server.converts ? hub.server.limit : 0) + ready.reduce((n, w) => n + w.limit, 0),
    used: hub.server.used + hub.workers.reduce((n, w) => n + w.used, 0),
    readyWorkers: ready.length,
  }
}

const FAULTS: readonly WorkerState[] = ['needs_update', 'no_gpu', 'not_answering']

/** How the workers that take no plays stand, a sentence for each kind. */
function standing(workers: readonly Pick<Worker, 'name' | 'state'>[]): string[] {
  const names = (state: WorkerState) => workers.filter((w) => w.state === state).map((w) => w.name)
  const say = (state: WorkerState, one: string, many: string) => {
    const n = names(state)
    return n.length ? `${listed(n)} ${n.length === 1 ? one : many}` : ''
  }
  return [
    say('paused', 'is paused and takes none.', 'are paused and take none.'),
    say('draining', 'is finishing its plays and takes no new ones.', 'are finishing their plays and take no new ones.'),
    say('testing', 'is testing itself.', 'are testing themselves.'),
    say('needs_update', 'needs an update.', 'need an update.'),
    say('no_gpu', 'can’t use its GPU yet.', 'can’t use their GPUs yet.'),
    say('not_answering', 'isn’t answering.', 'aren’t answering.'),
  ].filter(Boolean)
}

export type HubStatus = { tone: Tone & ('ok' | 'warn' | 'err'); title: string; body: string; fix?: string }

/**
 * The sentence at the top of the Transcoding page once there are workers:
 * how many plays convert at once, how many now, and which workers take none.
 * With nothing able to convert it says what still works, and the fix.
 */
export function hubStatus(hub: Pick<WorkersHub, 'server' | 'workers' | 'placement' | 'placementFromConfig' | 'hasKey'>): HubStatus {
  const c = capacity(hub)
  if (c.limit === 0) {
    const why = !hub.server.converts
      ? hub.placementFromConfig
        ? ' No worker is ready, and the server’s configuration sets it to Workers only (workers.placement). Change it there and restart the server.'
        : ' No worker is ready, and this server is set to Workers only.'
      : ' This server’s own limit is 0.'
    return {
      tone: 'err',
      title: 'No machine can convert video right now',
      body: `Plays that need converting are turned away as busy. Plays that don’t need it still work.${why}`,
      fix: !hub.server.converts && !hub.placementFromConfig ? 'Let this server convert too' : undefined,
    }
  }
  const workers = c.readyWorkers === 1 ? '1 worker' : `${c.readyWorkers} workers`
  const who = hub.server.converts ? (c.readyWorkers ? `This server and ${workers}` : 'This server') : workers
  const now = c.used === 0 ? 'None are converting now.' : c.used === 1 ? '1 is converting now.' : `${c.used} are converting now.`
  const others = standing(hub.workers.filter((w) => !takesPlays(w)))
  const leaves = !hub.server.converts ? ['This server leaves converting to them.'] : []
  return {
    tone: hub.workers.some((w) => FAULTS.includes(w.state)) ? 'warn' : 'ok',
    title: `${who} can convert ${plural(c.limit, 'play')} at once`,
    body: [now, ...leaves, ...others].join(' '),
  }
}

/** A machine's state as a pill. */
export function workerPill(w: { state: WorkerState; safeToStop?: boolean }): { tone: Tone; label: string; busy?: boolean } {
  switch (w.state) {
    case 'ready': return { tone: 'ok', label: 'Ready' }
    case 'testing': return { tone: 'off', label: 'Testing', busy: true }
    case 'needs_update': return { tone: 'warn', label: 'Needs update' }
    case 'no_gpu': return { tone: 'warn', label: 'Not used yet' }
    case 'paused': return w.safeToStop ? { tone: 'off', label: 'Paused · safe to stop' } : { tone: 'off', label: 'Paused' }
    case 'draining': return w.safeToStop ? { tone: 'ok', label: 'Safe to stop' } : { tone: 'off', label: 'Stopping' }
    case 'not_answering': return { tone: 'warn', label: 'Not answering' }
  }
  return { tone: 'off', label: w.state }
}

/** What a machine converts with: "Quick Sync", "Software encoder". */
export function convertsWith(caps: Pick<Capabilities, 'hwaccel'> | undefined | null): string {
  if (!caps) return ''
  return caps.hwaccel === 'software' ? 'Software encoder' : encoderLabel(caps.hwaccel)
}

/** What it makes, in short: "4K, HEVC, HDR". */
export function canDoShort(caps: Pick<Capabilities, 'maxHeight' | 'hevcEncoder' | 'toneMap'> | undefined | null): string {
  if (!caps) return ''
  return [caps.maxHeight >= 2160 ? '4K' : '1080p', caps.hevcEncoder ? 'HEVC' : '', caps.toneMap ? 'HDR' : ''].filter(Boolean).join(', ')
}

/** What it makes, in a sentence, for its checks: "Makes H.264 and HEVC up to 4K, turns HDR into SDR, and burns in subtitles." */
export function canDoSentence(caps: Pick<Capabilities, 'maxHeight' | 'hevcEncoder' | 'toneMap' | 'libass'>): string {
  const parts = [`Makes H.264${caps.hevcEncoder ? ' and HEVC' : ''} up to ${caps.maxHeight >= 2160 ? '4K' : '1080p'}`]
  if (caps.toneMap) parts.push('turns HDR into SDR')
  if (caps.libass) parts.push('burns in subtitles')
  if (parts.length === 3) return `${parts[0]}, ${parts[1]}, and ${parts[2]}.`
  return `${parts.join(' and ')}.`
}

/** How a worker reads the library: "reads files itself", "reads most files itself". Nothing before it was offered a file. */
export function readsLine(folders: readonly Pick<WorkerFolder, 'reads'>[]): string {
  if (!folders.length) return ''
  const direct = folders.filter((f) => f.reads === 'direct').length
  if (direct === folders.length) return 'reads files itself'
  if (direct === 0) return 'reads files through this server'
  return direct * 2 >= folders.length ? 'reads most files itself' : 'reads some files itself'
}

/** The 4K test's speed against a film's 24 frames a second: "2.6". */
export function filmSpeed(fps: number): string {
  return (fps / 24).toFixed(1)
}

/** A worker's row on the Transcoding page: what it converts with, or why it takes no plays. */
export function workerLine(w: Pick<Worker, 'state' | 'reason' | 'version' | 'capabilities' | 'folders' | 'safeToStop' | 'used' | 'lastSeen'>, serverVersion: string, now = Date.now()): string {
  const what = [convertsWith(w.capabilities), canDoShort(w.capabilities)].filter(Boolean)
  switch (w.state) {
    case 'ready':
      return [...what, readsLine(w.folders)].filter(Boolean).join(' · ')
    case 'paused':
      return [...what, w.safeToStop ? 'Take new plays is off, and it has nothing left to convert' : `Take new plays is off: it finishes its ${plural(w.used, 'play')}`].join(' · ')
    case 'draining':
      return w.safeToStop ? 'It is stopping and has nothing left to convert, so it is safe to stop now.' : `It is stopping: it finishes its ${plural(w.used, 'play')} and takes no new ones.`
    case 'needs_update':
      return `It runs ${w.version} and this server runs ${serverVersion}. Update it to ${serverVersion} and it takes plays again.`
    case 'testing':
      return 'Testing what it converts with. It takes no new plays until the test ends, in about half a minute.'
    case 'no_gpu':
      return w.reason ? sentence(w.reason) : 'Its GPU can’t be used, so it takes no plays until that is fixed or it is let convert on its processor.'
    case 'not_answering':
      return `Last heard from ${relativeTime(w.lastSeen, now)}. If you stopped it yourself, there is nothing to fix.`
  }
  return w.reason ? sentence(w.reason) : ''
}

/** This server's row: what it converts with, how far, and whether it takes plays. */
export function serverLine(caps: Pick<Capabilities, 'hwaccel' | 'maxHeight'> | undefined | null, converts: boolean, gpu?: string): string {
  if (!caps) return converts ? 'It hasn’t said which encoder it uses yet.' : 'Set to leave converting to workers.'
  const software = caps.hwaccel === 'software'
  const label = software ? 'Software encoder' : `${encoderLabel(caps.hwaccel)}${gpu ? ` on ${gpu}` : ''}`
  return [`${label}, up to ${caps.maxHeight >= 2160 ? '4K' : '1080p'}.`, software ? 'No GPU was found here.' : '', converts ? '' : 'Set to leave converting to workers.'].filter(Boolean).join(' ')
}

/** "2 of 3 at once", and how full that is, from 0 to 100. */
export function loadWords(used: number, limit: number): { text: string; label: string; percent: number } {
  return {
    text: `${used} of ${limit}`,
    label: `${used} of ${plural(limit, 'play')} at once`,
    percent: limit > 0 ? Math.min(100, Math.round((used / limit) * 100)) : 0,
  }
}

// ---------------------------------------------------------------- which machine takes a play

export const PLACEMENTS: readonly { value: Placement; title: string; detail: string }[] = [
  { value: 'workers_first', title: 'Workers first', detail: 'A play goes to a free worker that can do it. This server converts only when no worker can.' },
  { value: 'server_first', title: 'This server first', detail: 'Workers take plays once this server is converting all it can.' },
  { value: 'workers_only', title: 'Workers only', detail: 'This server never converts video. When no worker is free, a play is turned away as busy, the way it is today when the server is full.' },
]

export const PLACEMENT_CONFIGURED = 'Set in the server’s configuration (workers.placement). Change it there and restart the server.'

/** Said in the row once a choice is saved. */
export function placementSaved(p: Placement): string {
  switch (p) {
    case 'workers_first': return 'New plays go to workers first.'
    case 'server_first': return 'New plays go to this server first.'
    case 'workers_only': return 'New plays go only to workers.'
  }
  return ''
}

// ---------------------------------------------------------------- keys

/** A key's row: when it was made and who joined with it. */
export function keyLine(k: Pick<WorkerKey, 'configured' | 'created' | 'revoked' | 'workers'>, now = new Date()): string {
  if (k.revoked) return `Revoked ${dayWords(k.revoked, now)}. No machine joins with it.`
  const joined = k.workers === 0 ? 'no worker has joined with it yet' : `${plural(k.workers, 'worker')} joined with it`
  return `${k.configured ? 'Set in the server’s configuration' : `Made ${dayWords(k.created, now)}`} · ${joined}`
}

export const CONFIGURED_KEY = 'Set in the server’s configuration (WATCHMYMEDIA_WORKERS_KEY). Change or remove it there.'

/** What revoking a key stops, changes and leaves, with the real counts. */
export function revokeWords(k: WorkerKey, hub: Pick<WorkersHub, 'server' | 'workers'>): { title: string; lede: string; stops: string[]; changes: string[]; stays: string[] } {
  const joined = hub.workers.filter((w) => w.keyId === k.id && w.joined).map((w) => w.name)
  const them = joined.length ? listed(joined) : plural(k.joined, 'worker')
  const stops = k.joined === 0
    ? ['No machine is joined with it now, so nothing stops converting.']
    : [
        `${them} ${k.joined === 1 ? 'stops' : 'stop'} converting for this server.`
        + (k.plays === 0
          ? ' Nothing is converting on them now.'
          : ` ${k.plays === 1 ? '1 play is' : `${k.plays} plays are`} converting on them now. Each moves to another machine if one can take it, and stops if none can.`),
      ]
  const total = capacity(hub).limit
  const without = Math.max(0, total - k.limit)
  const othersReady = hub.workers.some((w) => takesPlays(w) && w.keyId !== k.id)
  let changes: string
  if (k.limit === 0) changes = 'How many plays convert at once stays the same: none of its workers is taking plays now.'
  else if (without === 0) changes = `This server and its workers convert ${plural(total, 'play')} at once. Without them nothing converts video: plays that need it are turned away as busy until a worker joins with another key, or this server is let convert.`
  else if (!othersReady && hub.server.converts) changes = `This server and its workers convert ${plural(total, 'play')} at once. This server alone converts ${without}.`
  else changes = `This server and its workers convert ${plural(total, 'play')} at once. Without these workers, ${without}.`
  return {
    title: `Revoke the key ${k.name}?`,
    lede: 'Every machine that joined with it is cut off at once and can’t join again with it.',
    stops,
    changes: [changes],
    stays: ['Each worker’s name and its settings, in case it joins again with a new key.', 'Everything else on the Transcoding page.'],
  }
}

// ---------------------------------------------------------------- Add a worker

export const ADD_STEPS: readonly FlowStep[] = [
  { key: 'where', label: 'Where it runs', guarded: true },
  { key: 'start', label: 'Start it' },
  { key: 'check', label: 'Check it' },
  { key: 'ready', label: 'Ready' },
]

/**
 * The step an address opens. Nothing past the first step opens before the
 * key is made, and Ready only once a worker that joined with it is ready.
 */
export function addStep(requested: string | undefined, made: boolean, readyWorkers: number): FlowStep {
  return resolveStep(ADD_STEPS, requested, (key) => (key === 'check' ? made && readyWorkers > 0 : made))
}

/** The three ways in the first step; Compose and mounting /dev/dri are chosen on the file's step. */
export type StartChoice = 'kubernetes' | 'docker' | 'linux'
export type Gpu = WorkerFileRequest['gpu']

export const START_CHOICES: readonly { value: StartChoice; title: string; detail: string }[] = [
  { value: 'kubernetes', title: 'Kubernetes', detail: 'A pod on every node that has a GPU' },
  { value: 'docker', title: 'Docker', detail: 'A container on another machine' },
  { value: 'linux', title: 'Linux', detail: 'Installed from the .deb or .rpm' },
]

// Intel and AMD are told apart: on Kubernetes each has its own device plugin.
export const GPU_CHOICES: readonly { value: Gpu; title: string; detail: string }[] = [
  { value: 'intel', title: 'Intel', detail: 'Quick Sync' },
  { value: 'amd', title: 'AMD', detail: 'VAAPI' },
  { value: 'nvidia', title: 'NVIDIA', detail: 'NVENC' },
  { value: 'none', title: 'None', detail: 'Its processor converts' },
]

export type AddDraft = {
  start: StartChoice
  gpu: Gpu
  server: string
  name: string
  /** The name was typed, so a change of how it starts leaves it. */
  named: boolean
  library: boolean
  /** Where the worker has each library folder, by the server's path; blank is the same path. */
  paths: Record<string, string>
  /** On the file's step: mount the node's /dev/dri in place of a device plugin. */
  dri: boolean
  /** On the file's step: Docker Compose in place of docker run. */
  compose: boolean
}

const DEFAULT_NAME: Record<StartChoice, string> = { kubernetes: 'Cluster', docker: 'Docker', linux: 'Linux' }

/** A name no other key has: "Cluster", else "Cluster 2". */
export function freeKeyName(base: string, keys: readonly Pick<WorkerKey, 'name'>[]): string {
  const taken = new Set(keys.map((k) => k.name.trim().toLowerCase()))
  if (!taken.has(base.toLowerCase())) return base
  for (let i = 2; ; i++) if (!taken.has(`${base} ${i}`.toLowerCase())) return `${base} ${i}`
}

export function startDraft(hub: Pick<WorkersHub, 'addresses' | 'keys'>): AddDraft {
  return { start: 'kubernetes', gpu: 'intel', server: hub.addresses[0] ?? '', name: freeKeyName(DEFAULT_NAME.kubernetes, hub.keys), named: false, library: false, paths: {}, dri: false, compose: false }
}

/** A change of how it starts names the key for it, unless a name was typed. */
export function chooseStart(d: AddDraft, start: StartChoice, keys: readonly Pick<WorkerKey, 'name'>[]): AddDraft {
  return { ...d, start, name: d.named ? d.name : freeKeyName(DEFAULT_NAME[start], keys) }
}

/** The draft differs from how the step opened: leaving asks first. */
export function draftChanged(d: AddDraft, first: AddDraft): boolean {
  return d.start !== first.start || d.gpu !== first.gpu || d.server.trim() !== first.server.trim() || d.name.trim() !== first.name.trim() || d.library !== first.library || Object.values(d.paths).some((p) => p.trim())
}

/** What the file is written for. Paths go only where the worker has a folder somewhere else. */
export function fileRequest(d: AddDraft, folders: readonly string[]): WorkerFileRequest {
  const how: WorkerFileRequest['how'] = d.start === 'kubernetes' ? (d.dri && (d.gpu === 'intel' || d.gpu === 'amd') ? 'kubernetes-dri' : 'kubernetes') : d.start === 'docker' ? (d.compose ? 'compose' : 'docker') : 'linux'
  const paths = d.library ? folders.map((f) => ({ server: f, worker: (d.paths[f] ?? '').trim() })).filter((p) => p.worker && p.worker !== p.server) : []
  return { how, gpu: d.gpu, server: d.server.trim(), library: d.library, ...(paths.length ? { paths } : {}) }
}

/** The same file, so going on needs no new one. */
export function sameRequest(a: WorkerFileRequest, b: WorkerFileRequest): boolean {
  return JSON.stringify(a) === JSON.stringify(b)
}

export type DraftErrors = { server?: string; name?: string }

/** What the first step can tell before asking the server. */
export function checkDraft(d: AddDraft): DraftErrors {
  const out: DraftErrors = {}
  const server = d.server.trim()
  if (!server) out.server = 'Give the address the worker uses to reach this server, such as http://192.0.2.10:27587.'
  else if (!/^https?:\/\/[^/\s]+\/?$/i.test(server)) out.server = 'Give it as http:// or https://, then the name or address and the port, with nothing after, such as http://192.0.2.10:27587.'
  const name = d.name.trim()
  if (!name) out.name = 'Give the key a name, so you can tell later which machines joined with it.'
  else if ([...name].length > 64) out.name = 'Keep the name to 64 characters or fewer.'
  return out
}

/** A refusal of the first step, beside the field it is about. */
export function makeKeyRefusal(problem: string | undefined, message: string): { field: 'server' | 'name' | null; text: string } {
  // The server's words name the address and the fix; these stand in only if it sent none.
  if (problem === 'worker-address') return { field: 'server', text: message ? sentence(message) : 'Use an address on this server’s own network: a worker on the internet or a tailnet can’t join.' }
  if (/key's name|key’s name/.test(message)) return { field: 'name', text: 'Keep the name to 64 characters or fewer.' }
  return { field: null, text: sentence(message) }
}

/** Step 2's title and why, by how it starts. */
export function startWords(req: Pick<WorkerFileRequest, 'how' | 'gpu'>): { title: string; lede: string; keep: string; then: string; where: string } {
  const gpuName = { intel: 'an Intel', amd: 'an AMD', nvidia: 'an NVIDIA', none: '' }[req.gpu]
  switch (req.how) {
    case 'kubernetes':
    case 'kubernetes-dri':
      return {
        title: 'Start the worker on your cluster',
        lede: req.how === 'kubernetes' && gpuName
          ? `Save this file and apply it. It starts a worker on every node that has ${gpuName} GPU.`
          : 'Save this file and apply it. It starts a worker on each node you label for workers, as the file says at the top.',
        keep: 'Keep the file, or the Secret it makes. Machines you start later with the same key join by themselves.',
        then: 'Then apply it',
        where: 'On a machine with kubectl',
      }
    case 'docker':
      return { title: 'Start the worker with Docker', lede: 'Save this file on the machine that will convert, then run the command beside it. It starts the worker in a container.', keep: 'Keep the file. Machines you start later with the same file join by themselves.', then: 'Then start it', where: 'On that machine, beside the file' }
    case 'compose':
      return { title: 'Start the worker with Docker Compose', lede: 'Save this file on the machine that will convert, then start it with Docker Compose.', keep: 'Keep the file. Machines you start later with the same file join by themselves.', then: 'Then start it', where: 'On that machine, beside the file' }
    case 'linux':
      return { title: 'Start the worker on Linux', lede: 'Install WatchMyMedia’s .deb or .rpm on the machine that will convert, save this file there, then run the commands. They turn on the worker’s service, which the package leaves off.', keep: 'Keep the file. Machines you set up later with the same file join by themselves.', then: 'Then turn it on', where: 'On that machine, beside the file' }
  }
  return { title: 'Start the worker', lede: '', keep: '', then: 'Then start it', where: '' }
}

/** The usual reasons nothing joined, most likely first, with the command that shows each. */
export function waitingReasons(how: WorkerFileRequest['how'], server: string): { title: string; text: string; command?: string }[] {
  const away = { title: 'The address isn’t on your network.', text: 'This server only lets machines on its own network join as workers.' }
  switch (how) {
    case 'kubernetes':
    case 'kubernetes-dri':
      return [
        { title: 'The pods aren’t running.', text: 'This lists them. Pending means no node offers the GPU the file asks for.', command: 'kubectl get pods -l app=watchmymedia-worker' },
        { title: 'They can’t reach this server.', text: `The file sends them to ${server}. A worker’s log says what it tried.`, command: 'kubectl logs ds/watchmymedia-worker' },
        away,
      ]
    case 'docker':
      return [
        { title: 'The container isn’t running.', text: 'This lists it. If it isn’t there, docker run said why when it started.', command: 'docker ps -a --filter name=watchmymedia-worker' },
        { title: 'It can’t reach this server.', text: `The file sends it to ${server}. Its log says what it tried.`, command: 'docker logs watchmymedia-worker' },
        away,
      ]
    case 'compose':
      return [
        { title: 'The container isn’t running.', text: 'This lists it, and says why it stopped.', command: 'docker compose -f watchmymedia-worker.yaml ps -a' },
        { title: 'It can’t reach this server.', text: `The file sends it to ${server}. Its log says what it tried.`, command: 'docker compose -f watchmymedia-worker.yaml logs' },
        away,
      ]
    case 'linux':
      return [
        { title: 'The service isn’t running.', text: 'This says whether it started, and why not.', command: 'systemctl status watchmymedia-worker' },
        { title: 'It can’t reach this server.', text: `The file sends it to ${server}. Its log says what it tried.`, command: 'journalctl -u watchmymedia-worker -n 50' },
        away,
      ]
  }
  return [away]
}

/** How long step 3 has been looking: "Under a minute so far", "2 minutes so far". */
export function waitedWords(ms: number): string {
  const m = Math.floor(ms / 60_000)
  return m < 1 ? 'Under a minute so far.' : `${plural(m, 'minute')} so far.`
}

/** Two minutes of nothing: time to say the usual reasons. */
export const WAIT_BEFORE_REASONS_MS = 2 * 60_000

/** Why the wait can take a while, by how it starts. */
export function waitingWhy(how: WorkerFileRequest['how']): string {
  if (how === 'kubernetes' || how === 'kubernetes-dri') return 'Starting a pod for the first time can take a few minutes while it fetches the image.'
  if (how === 'linux') return 'A worker joins within seconds of its service starting.'
  return 'Starting it for the first time can take a few minutes while Docker fetches the image.'
}

export type Check = { state: 'ok' | 'warn' | 'run' | 'wait'; title: string; text?: string }

/** A failed GPU check's own words, from its test. */
export function gpuFault(w: Pick<Worker, 'diagnostics'>): string | undefined {
  // The first hardware step that failed with a reason: opening the device, choosing it, or encoding on it.
  return (w.diagnostics ?? []).find((d) => !d.ok && d.detail && !/^lib/.test(d.encoder))?.detail?.trim().replace(/[.\s]+$/, '')
}

/** Where a GPU usually goes missing, by how it starts. */
export function gpuHint(how: WorkerFileRequest['how']): string {
  switch (how) {
    case 'kubernetes': return 'On Kubernetes this is usually the node not giving the pod its GPU: check the device plugin runs there.'
    case 'kubernetes-dri': return 'On Kubernetes this is usually the pod’s user not being in the node’s render group.'
    case 'docker':
    case 'compose': return 'In Docker this is usually the container not being given /dev/dri, or --gpus all for NVIDIA.'
    case 'linux': return 'On Linux this is usually the GPU’s driver missing, or the service’s user not being in the render group.'
  }
  return ''
}

/** A worker's checks as step 3 lists them: joined, its GPU, its speed. */
export function workerChecks(w: Worker, keyName: string, serverVersion: string): Check[] {
  const joined: Check = w.state === 'needs_update'
    ? { state: 'warn', title: `Joined with the key ${keyName}`, text: `It runs ${w.version} and this server runs ${serverVersion}: a worker takes plays only on the same version. Update it to ${serverVersion}.` }
    : { state: 'ok', title: `Joined with the key ${keyName}`, text: `Version ${w.version}, the same as this server.` }
  if (w.state === 'needs_update') return [joined, { state: 'wait', title: `Its GPU, once it runs ${serverVersion}` }, { state: 'wait', title: `Speed, once it runs ${serverVersion}` }]
  const caps = w.capabilities
  if (w.state === 'testing' || !caps) return [joined, { state: 'run', title: 'Testing its GPU', text: 'This takes about half a minute.' }, { state: 'wait', title: 'Speed, once the GPU is tested' }]
  let gpu: Check
  if (caps.hwaccel !== 'software') gpu = { state: 'ok', title: `GPU works, through ${encoderLabel(caps.hwaccel)}`, text: canDoSentence(caps) }
  else if (w.allowSoftware) gpu = { state: 'ok', title: 'Converts on its processor', text: `You let it convert without a GPU. ${canDoSentence(caps)}` }
  else return [joined, { state: 'warn', title: 'Its GPU can’t be used' }, { state: 'wait', title: 'Speed, once the GPU works' }]
  const speed: Check = caps.speed4k
    ? { state: 'ok', title: `Fast enough for ${plural(w.limit, 'play')} at once`, text: `Its 4K test ran at ${Math.round(caps.speed4k)} frames a second, about ${filmSpeed(caps.speed4k)} times the speed a film plays.` }
    : { state: 'ok', title: `Takes ${plural(w.limit, 'play')} at once`, text: 'From its test.' }
  return [joined, gpu, speed]
}

/** Two workers whose checks came out the same, so the second can fold its away. */
export function sameResults(a: Worker, b: Worker): boolean {
  return a.state === b.state && a.version === b.version && a.limit === b.limit && a.capabilities?.encoder === b.capabilities?.encoder && a.capabilities?.maxHeight === b.capabilities?.maxHeight
}

const SMALL = ['no', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine']
const small = (n: number) => SMALL[n] ?? String(n)

/** Step 3's title and why, once workers joined: "Two are ready and one needs a fix." */
export function joinedWords(joined: readonly Pick<Worker, 'state'>[]): { title: string; lede: string } {
  const ready = joined.filter(takesPlays).length
  const testing = joined.filter((w) => w.state === 'testing').length
  const fix = joined.length - ready - testing
  let said: string
  if (joined.length === 1) said = ready ? 'It is ready.' : testing ? 'It is still testing.' : 'It needs a fix.'
  else {
    const part = (n: number, one: string, many: string) => (n ? `${small(n)} ${n === 1 ? one : many}` : '')
    const all = listed([part(ready, 'is ready', 'are ready'), part(fix, 'needs a fix', 'need a fix'), part(testing, 'is still testing', 'are still testing')].filter(Boolean))
    said = `${all[0].toUpperCase()}${all.slice(1)}.`
  }
  return {
    title: `${joined.length === 1 ? '1 worker' : `${joined.length} workers`} joined`,
    lede: `Each one tests itself before it takes a play: its GPU and how fast it converts. ${said}`,
  }
}

/** The finished screen: what changed and what happens next. */
export function readyWords(input: { ready: readonly string[]; waiting: readonly Pick<Worker, 'name' | 'state'>[]; hub: Pick<WorkersHub, 'server' | 'workers' | 'placement'>; keyName: string; how: WorkerFileRequest['how']; library: boolean }): { title: string; lede: string; changed: string[]; next: { text: string; worker?: string }[] } {
  const { ready, waiting, hub } = input
  const one = ready.length === 1
  const waits = (w: Pick<Worker, 'state'>) => (w.state === 'no_gpu' ? 'waits until its GPU can be used' : w.state === 'needs_update' ? 'waits for an update' : w.state === 'testing' ? 'is still testing itself' : 'waits')
  const lede = [`The next play that needs converting ${one ? 'can go to it' : 'goes to one of them'}.`, ...waiting.map((w) => `${w.name} joined too, and ${waits(w)}.`)].join(' ')
  const total = capacity(hub).limit
  const placement = hub.placement === 'workers_first'
    ? 'Plays go to workers first. This server converts only when no worker can.'
    : hub.placement === 'server_first'
      ? 'Plays go to this server first. Workers take plays once it is converting all it can.'
      : 'This server never converts video: its workers take every play that needs converting.'
  const kube = input.how === 'kubernetes' || input.how === 'kubernetes-dri'
  // Before these workers: this server's share, and any workers that were already converting.
  const added = hub.workers.filter((w) => takesPlays(w) && ready.includes(w.name)).reduce((n, w) => n + w.limit, 0)
  const others = hub.workers.some((w) => takesPlays(w) && !ready.includes(w.name))
  const converting = !hub.server.converts
    ? `Its workers convert ${plural(total, 'play')} at once.`
    : others
      ? `This server and its other workers could convert ${plural(total - added, 'play')} at once. Now they convert ${total}.`
      : `This server could convert ${plural(total - added, 'play')} at once. With its workers it converts ${total}.`
  return {
    title: `${listed(ready)} ${one ? 'is' : 'are'} converting for this server`,
    lede,
    changed: [
      converting,
      placement,
      `The key ${input.keyName} was made. Any machine started with it joins by itself.`,
      'Nothing changed for people watching: they still connect only to this server.',
    ],
    next: [
      { text: `When a worker stops${kube ? ' or its node is drained' : ''}, its plays move to another machine where one can take them, and the worker joins again when it is back.` },
      { text: 'Update the workers when you update this server. A worker on another version waits and takes no plays.' },
      ...waiting.filter((w) => w.state === 'no_gpu').map((w) => ({ text: `To use ${w.name}, fix its GPU and press Test again on its page.`, worker: w.name })),
      { text: input.library ? 'Where a worker has a library folder at the same path, it reads the files itself, checking each file before it uses it. Others it reads through this server.' : 'The workers read each file through this server. Large files start sooner if you give the workers your media folders at the same paths. They notice by themselves.' },
      { text: 'Activity shows which machine is converting each play.' },
    ],
  }
}

/** The key, the file and what it was written for, held while Add a worker is open. */
export type HeldKey = { key: string; info: WorkerKey; file: MadeWorkerKey['file']; request: WorkerFileRequest }

// ---------------------------------------------------------------- problems

/** The words for each refusal the workers' calls name, beside what failed. */
export function workerProblemWords(problem: string | undefined, name?: string): string | undefined {
  switch (problem) {
    case 'worker-joined': return `${name ?? 'This worker'} is running, so it would join again with its key. Stop it first, or revoke its key to cut off every machine that uses it.`
    case 'worker-key-configured': return CONFIGURED_KEY
    case 'placement-configured': return PLACEMENT_CONFIGURED
    case 'worker-address': return 'That address isn’t on this server’s network. Use one of this server’s own addresses.'
  }
  return undefined
}

// ---------------------------------------------------------------- a worker's page and Activity

const CODEC: Record<string, string> = { hevc: 'HEVC', h265: 'HEVC', h264: 'H.264', avc: 'H.264', av1: 'AV1', vp9: 'VP9', mpeg2video: 'MPEG-2' }

function video(m: MediaSide | undefined): string {
  if (!m) return ''
  const codec = m.videoCodec ? (CODEC[m.videoCodec.toLowerCase()] ?? m.videoCodec.toUpperCase()) : ''
  return [resolutionLabel(m.width, m.height), codec].filter(Boolean).join(' ')
}

/** "4K HEVC to 1080p H.264". */
export function conversionWords(source: MediaSide | undefined, sent: MediaSide | undefined): string {
  const from = video(source)
  const to = video(sent)
  return from && to ? `${from} to ${to}` : to || from
}

/** "2.4 times the speed it plays". */
export function speedWords(speed: number): string {
  return speed > 0 ? `${speed < 10 ? speed.toFixed(1) : Math.round(speed)} times the speed it plays` : 'starting'
}

/** How a worker reads a play's file, for Activity. */
export function readsWords(reads: string | undefined): string {
  return reads === 'direct' ? 'Itself, from the library folder' : reads === 'server' ? 'Through this server' : ''
}

/** A machine's line in Activity: what it converts with and what it is converting, or why it takes none. */
export function machineActivityLine(m: { state: WorkerState; encoder: string; hwaccel?: string }, titles: readonly string[]): string {
  // Beside its pill, so these say why it takes no plays rather than the pill again.
  switch (m.state) {
    case 'paused': return 'Takes no plays until you turn it back on'
    case 'no_gpu': return 'Takes no plays until its GPU can be used'
    case 'needs_update': return 'Takes no plays until it runs this server’s version'
    case 'testing': return 'Takes no new plays while it tests itself'
    case 'not_answering': return 'Isn’t connected to this server'
  }
  const encoder = m.hwaccel ? convertsWith({ hwaccel: m.hwaccel as Capabilities['hwaccel'] }) : encoderNameWords(m.encoder)
  return [encoder, titles.length ? titles.join(', ') : 'nothing now'].filter(Boolean).join(' · ')
}

/**
 * How often a worker's page reads the worker again: every few seconds only
 * while something is about to change by itself (its test, or the last plays
 * of one that was told to stop), so the page can say when it is safe to stop.
 */
export function workerPagePoll(w: Pick<Worker, 'state' | 'joined' | 'safeToStop'> | undefined): number | false {
  if (!w || !w.joined) return false
  if (w.state === 'testing') return 5000
  if ((w.state === 'paused' || w.state === 'draining') && !w.safeToStop) return 5000
  return false
}

/** The choices of plays at once: Automatic, then 1 up to a few past what it does now. */
export function limitChoices(w: Pick<Worker, 'automatic' | 'maxPlays'>): number[] {
  const top = Math.min(16, Math.max(4, w.automatic * 2, w.maxPlays))
  return Array.from({ length: top }, (_, i) => i + 1)
}

/** The Plays at once row's line. */
export function limitLine(w: Pick<Worker, 'automatic' | 'maxPlays'>): string {
  return w.maxPlays === 0 ? `Automatic: ${w.automatic}, from its speed test.` : `Set to ${w.maxPlays}. Automatic would be ${w.automatic}, from its speed test.`
}

/** A folder's row on a worker's page. */
export function folderLine(f: WorkerFolder, name: string): string {
  if (f.reads === 'direct') return `${name} has this folder at the same place, so it reads the files itself.`
  return f.why ? `${sentence(f.why)} So this server sends it each file as it converts.` : `Not found on ${name}, so this server sends it each file as it converts.`
}

/** What a worker can do, as its page lists it. */
export function canDoRows(caps: Capabilities): [string, string][] {
  return [
    ['Converts with', caps.hwaccel === 'software' ? 'Its processor, with the software encoder' : encoderLabel(caps.hwaccel)],
    ['Makes', `H.264${caps.hevcEncoder ? ' and HEVC' : ''}, up to ${caps.maxHeight >= 2160 ? '4K' : '1080p'}`],
    ['HDR', caps.toneMap ? (caps.gpuFilters ? 'Turns HDR into SDR on the GPU' : 'Turns HDR into SDR') : 'Can’t turn HDR into SDR'],
    ['Subtitles', caps.libass ? 'Burns them in when a device needs that' : 'Can’t burn them in'],
    ['Speed', caps.speed4k ? `4K at ${Math.round(caps.speed4k)} frames a second, about ${filmSpeed(caps.speed4k)} times the speed a film plays` : 'Not tested in 4K'],
  ]
}

/** An ffmpeg encoder's name as the page calls it: h264_qsv is "Quick Sync", libx264 the "Software encoder". */
export function encoderNameWords(encoder: string | undefined): string {
  if (!encoder) return ''
  const m = /_(qsv|nvenc|vaapi|videotoolbox|amf|rkmpp)$/.exec(encoder)
  if (m) return encoderLabel(m[1])
  return /^lib(x26[45]|svtav1|aom|vpx)/.test(encoder) ? 'Software encoder' : encoder
}
