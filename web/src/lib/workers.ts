import type { components } from '../api/schema'
import type { JoinRequest, MadeWorkerKey, Placement, TurnedAway, Worker, WorkerCommands, WorkerFileRequest, WorkerFolder, WorkerKey, WorkersHub, WorkerState, WorkerSystem, WorkerUpdateCommand } from '../api/workers'
import { resolveStep, type FlowStep } from './flowSteps'
import { APP_RETURN, joinCode } from './joinCode'
import { plural, relativeTime, resolutionLabel, sentence } from './format'
import { timeOfDay } from './liveGuide'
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
function standing(workers: readonly Pick<Worker, 'name' | 'state' | 'ownKey' | 'capabilities'>[]): string[] {
  const joining = workers.filter(waitingToJoin).map((w) => w.name)
  const names = (state: WorkerState) => workers.filter((w) => w.state === state && !waitingToJoin(w)).map((w) => w.name)
  const say = (state: WorkerState, one: string, many: string) => {
    const n = names(state)
    return n.length ? `${listed(n)} ${n.length === 1 ? one : many}` : ''
  }
  return [
    joining.length ? `${listed(joining)} ${joining.length === 1 ? 'is approved and hasn’t joined yet.' : 'are approved and haven’t joined yet.'}` : '',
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
    tone: hub.workers.some((w) => FAULTS.includes(w.state) && !waitingToJoin(w)) ? 'warn' : 'ok',
    title: `${who} can convert ${plural(c.limit, 'play')} at once`,
    body: [now, ...leaves, ...others].join(' '),
  }
}

/**
 * Approved and never joined: a machine of its own that hasn't tested yet. It
 * joins by itself once it runs, so it isn't a fault.
 */
export function waitingToJoin(w: { state: WorkerState } & Partial<Pick<Worker, 'ownKey' | 'capabilities'>>): boolean {
  return w.state === 'not_answering' && !!w.ownKey && !w.capabilities
}

const DAY = 86_400_000

/**
 * The day a worker with a key of its own was last seen, once that is more
 * than a day ago, else ''. Such a worker never leaves the list by itself,
 * since its key is its own: it stays, not seen since then, until removed.
 */
export function notSeenSince(w: { state: WorkerState } & Partial<Pick<Worker, 'ownKey' | 'capabilities' | 'lastSeen'>>, now = Date.now()): string {
  if (w.state !== 'not_answering' || !w.ownKey || waitingToJoin(w) || !w.lastSeen) return ''
  const seen = Date.parse(w.lastSeen)
  return Number.isNaN(seen) || now - seen < DAY ? '' : dayWords(w.lastSeen, new Date(now))
}

/** A machine's state as a pill. */
export function workerPill(w: { state: WorkerState; safeToStop?: boolean } & Partial<Pick<Worker, 'ownKey' | 'capabilities' | 'lastSeen'>>, now = Date.now()): { tone: Tone; label: string; busy?: boolean } {
  if (waitingToJoin(w)) return { tone: 'off', label: 'Not joined yet' }
  if (notSeenSince(w, now)) return { tone: 'off', label: 'Not seen' }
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

/**
 * A worker's row on the Transcoding page: what it converts with, on which
 * GPU as this server's row says it ("VideoToolbox on Apple M4"), or why
 * it takes no plays.
 */
export function workerLine(w: Pick<Worker, 'state' | 'reason' | 'version' | 'capabilities' | 'folders' | 'safeToStop' | 'used' | 'lastSeen' | 'install' | 'ownKey' | 'system'>, serverVersion: string, now = Date.now()): string {
  if (waitingToJoin(w)) return 'Approved, and it hasn’t joined yet. It joins by itself once it’s running, and tests what it converts with.'
  const gpu = w.capabilities && w.capabilities.hwaccel !== 'software' && w.system?.gpu ? ` on ${w.system.gpu}` : ''
  const what = [convertsWith(w.capabilities) + gpu, canDoShort(w.capabilities)].filter(Boolean)
  switch (w.state) {
    case 'ready':
      return [...what, readsLine(w.folders), isApp(w.install) ? 'the WatchMyMedia app' : ''].filter(Boolean).join(' · ')
    case 'paused':
      return [...what, w.safeToStop ? 'Take new plays is off, and it has nothing left to convert' : `Take new plays is off: it finishes its ${plural(w.used, 'play')}`].join(' · ')
    case 'draining':
      return w.safeToStop ? 'It is stopping and has nothing left to convert, so it is safe to stop now.' : `It is stopping: it finishes its ${plural(w.used, 'play')} and takes no new ones.`
    case 'needs_update':
      return `It runs ${versionWords(w.version)} and this server runs ${versionWords(serverVersion)}. Update it to ${versionWords(serverVersion)} and it takes plays again.`
    case 'testing':
      return 'Testing what it converts with. It takes no new plays until the test ends, in about half a minute.'
    case 'no_gpu':
      return w.reason ? sentence(w.reason) : 'Its GPU can’t be used, so it takes no plays until that is fixed or it is let convert on its processor.'
    case 'not_answering': {
      const since = notSeenSince(w, now)
      if (since) return `Not seen since ${since}. If it’s gone for good, remove it, which revokes its key.`
      return `Last heard from ${relativeTime(w.lastSeen, now)}. If you stopped it yourself, there is nothing to fix.`
    }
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

/** Why a machine joined by approval can't use its GPU, by where it runs. */
export function placeGpuHint(place: JoinPlace): string {
  switch (place) {
    case 'linux': return gpuHint('linux')
    case 'docker': return gpuHint('docker')
    case 'windows': return 'On a PC this is usually the graphics card’s driver: install the newest one from NVIDIA, Intel or AMD.'
  }
  return ''
}

/** A worker's checks as step 3 lists them: joined, its GPU, its speed. */
export function workerChecks(w: Worker, keyName: string | undefined, serverVersion: string): Check[] {
  // A machine approved one by one joins with a key of its own, which has no name.
  const with_ = keyName ? `Joined with the key ${keyName}` : 'Joined with a key of its own'
  const joined: Check = w.state === 'needs_update'
    ? { state: 'warn', title: with_, text: `It runs ${versionWords(w.version)} and this server runs ${versionWords(serverVersion)}: a worker takes plays only on the same version. Update it to ${versionWords(serverVersion)}.` }
    : { state: 'ok', title: with_, text: `Version ${versionWords(w.version)}, the same as this server.` }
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
  const kube = input.how === 'kubernetes' || input.how === 'kubernetes-dri'
  return {
    title: `${listed(ready)} ${one ? 'is' : 'are'} converting for this server`,
    lede,
    changed: [
      convertingNow(hub, ready),
      placementLine(hub.placement),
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

/** How many plays convert at once now, against before the workers named. */
function convertingNow(hub: Pick<WorkersHub, 'server' | 'workers'>, ready: readonly string[]): string {
  const total = capacity(hub).limit
  // Before these workers: this server's share, and any workers that were already converting.
  const added = hub.workers.filter((w) => takesPlays(w) && ready.includes(w.name)).reduce((n, w) => n + w.limit, 0)
  const others = hub.workers.some((w) => takesPlays(w) && !ready.includes(w.name))
  if (!hub.server.converts) return `Its workers convert ${plural(total, 'play')} at once.`
  return others
    ? `This server and its other workers could convert ${plural(total - added, 'play')} at once. Now they convert ${total}.`
    : `This server could convert ${plural(total - added, 'play')} at once. With its workers it converts ${total}.`
}

function placementLine(p: Placement): string {
  if (p === 'workers_first') return 'Plays go to workers first. This server converts only when no worker can.'
  if (p === 'server_first') return 'Plays go to this server first. Workers take plays once it is converting all it can.'
  return 'This server never converts video: its workers take every play that needs converting.'
}

/**
 * Ready, opened again (a reload) for a worker this server no longer has
 * by that name: removed or renamed since. Said on Start it, where the flow
 * goes back to.
 */
export function readyGoneWords(name: string): { title: string; body: string } {
  return { title: `${name} isn’t on this server now`, body: 'It was removed or renamed since it was approved. To add a machine, start it again.' }
}

/** The finished screen for a machine joined by approval: what changed and what happens next. */
export function joinReadyWords(w: Pick<Worker, 'name' | 'install' | 'system'>, hub: Pick<WorkersHub, 'server' | 'workers' | 'placement'>): { title: string; lede: string; changed: string[]; next: string[] } {
  const where = theMachine(w)
  const app = where.startsWith('the ')
  return {
    title: `${w.name} is converting for this server`,
    lede: 'The next play that needs converting can go to it.',
    changed: [
      convertingNow(hub, [w.name]),
      placementLine(hub.placement),
      `${w.name} has a key of its own, kept on ${app ? where : 'it'}. Removing it on its page revokes the key.`,
      'Nothing changed for people watching: they still connect only to this server.',
    ],
    next: [
      'When it stops, its plays move to another machine where one can take them, and it joins again when it is back.',
      installWords(w.install).update.text,
      'Where it has a library folder at the same path, it reads the files itself. Others it reads through this server.',
      'Activity shows which machine is converting each play.',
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

/** The most plays at once a machine can be set to; the server refuses more. */
export const MOST_PLAYS = 16

/**
 * The choices of plays at once, as every app and the server list them:
 * "Automatic (7)" with the number the machine measured, then 1 to 16.
 * Before it has measured, Automatic alone, unless a number was set
 * before (it measures again after an update), which stays chosen.
 */
export function limitChoices(w: Pick<Worker, 'automatic' | 'maxPlays'>): { value: number; label: string }[] {
  const automatic = { value: 0, label: w.automatic > 0 ? `Automatic (${w.automatic})` : 'Automatic' }
  if (w.automatic <= 0 && w.maxPlays <= 0) return [automatic]
  return [automatic, ...Array.from({ length: MOST_PLAYS }, (_, i) => ({ value: i + 1, label: String(i + 1) }))]
}

/** The Plays at once row's line. */
export function limitLine(w: Pick<Worker, 'automatic' | 'maxPlays'> & { install?: string }): string {
  const test = isApp(w.install) ? 'its own test' : 'its speed test'
  return w.maxPlays === 0 ? `Automatic: ${w.automatic}, from ${test}.` : `Set to ${w.maxPlays}. Automatic would be ${w.automatic}, from ${test}.`
}

/** Take new plays, as a worker's page says it: briefly for the app on a Mac or PC, which pauses in its own Settings too. */
export function takePlaysWords(install?: string): string {
  return isApp(install)
    ? 'Turn off to pause it. Plays already there finish first.'
    : 'Turn this off before you shut the machine down. The plays it is converting finish here, no new ones start, and this page says when it is safe to stop.'
}

/** The app's page's one line for what it converts: "2 plays", "For Sam on Living room TV, and Jo on iPad." */
export function playsForWords(plays: readonly { user: { name: string }; device: { name?: string } }[]): { title: string; detail: string } | null {
  if (!plays.length) return null
  const who = plays.map((p) => `${p.user.name} on ${p.device.name || 'a device'}`)
  const said = who.length < 2 ? who[0] : `${who.slice(0, -1).join(', ')}, and ${who[who.length - 1]}`
  return { title: plural(plays.length, 'play'), detail: `For ${said}.` }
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

// ---------------------------------------------------------------- joining by approval

// A machine of its own (a Mac, a PC, a Linux machine, a container) joins by
// asking: it shows a four-character code, and an admin approves it once,
// on the machine or here, which makes it a key of its own. A cluster still
// joins with a key in its file (Kubernetes above).

/** The characters a code is made of: no 0 and O, no 1 and I. */
export { CODE_ALPHABET, joinCode } from './joinCode'

/** What a code is made of, said under the field it is typed in. */
export const CODE_MAKEUP = 'Letters and numbers, no 0, 1, I or O.'

/** What kind of machine asked, from how it was installed, else its system. */
export type MachineKind = 'mac' | 'pc' | 'linux' | 'docker' | 'other'

export function machineKind(install?: string, os?: string): MachineKind {
  switch (install) {
    case 'macos-app': return 'mac'
    case 'windows-app':
    case 'windows-service': return 'pc'
    case 'deb':
    case 'rpm': return 'linux'
    case 'docker': return 'docker'
  }
  switch (os?.toLowerCase()) {
    case 'darwin':
    case 'macos': return 'mac'
    case 'windows': return 'pc'
    case 'linux': return 'linux'
  }
  return 'other'
}

/** The app's own installs: approved by signing in on the machine, and set up in its Settings there too. */
export function isApp(install?: string): boolean {
  return install === 'macos-app' || install === 'windows-app' || install === 'windows-service'
}

const OS_NAME: Record<string, string> = { darwin: 'Mac', macos: 'Mac', windows: 'Windows', linux: 'Linux', freebsd: 'FreeBSD' }

/** What it is, in short: "Linux · Intel N100", "Mac mini with M4", "Docker on Linux · NVIDIA GeForce RTX 4060". */
export function systemWords(system: WorkerSystem | undefined, install?: string): string {
  const os = system?.os ? (OS_NAME[system.os.toLowerCase()] ?? system.os) : ''
  const model = system?.model?.trim() ?? ''
  const gpu = system?.gpu?.trim() ?? ''
  // A model that names the system says it already ("Mac mini with M4").
  const named = !!os && !!model && model.toLowerCase().includes(os.toLowerCase())
  const head = install === 'docker' ? `Docker${os ? ` on ${os}` : ''}` : named ? model : os
  const parts = [head, named ? '' : model, gpu].filter(Boolean)
  return parts.filter((p, i) => parts.findIndex((q) => q.toLowerCase() === p.toLowerCase()) === i).join(' · ')
}

/** When it asked, on the Transcoding page: "asked just now", "asked 2 minutes ago". */
export function askedAgo(askedAt: string, now = Date.now()): string {
  const m = Math.floor((now - Date.parse(askedAt)) / 60_000)
  if (!(m >= 1)) return 'asked just now'
  return m < 60 ? `asked ${plural(m, 'minute')} ago` : `asked at ${timeOfDay(Date.parse(askedAt))}`
}

/**
 * When and where from, before the address the server saw it at: "asked 2
 * minutes ago from", or "Asked just now from" leading the line.
 */
export function askedFromWords(asked: string, after: boolean): string {
  if (!asked) return after ? 'from' : 'From'
  return `${after ? asked : asked.charAt(0).toUpperCase() + asked.slice(1)} from`
}

/** When it asked, where the time is compared with the machine's: "asked at 20:42". */
export function askedAtWords(askedAt: string, locale?: string): string {
  const at = Date.parse(askedAt)
  return Number.isNaN(at) ? '' : `asked at ${timeOfDay(at, locale)}`
}

/** The heading over the machines asking. */
export function askingTitle(n: number): string {
  return n === 1 ? '1 machine is asking to help' : `${n} machines are asking to help`
}

export const ASKING_NOTE = 'Approve asks for the code the machine shows, so only one you started can join. Requests come only from this network and go away after 10 minutes; Turn away keeps that machine from asking again for a day.'

/** Until when a hold lasts: "8:16 PM", "tomorrow at 8:16 PM", "20 December at 8:16 PM". */
export function untilWords(iso: string, now = new Date(), locale?: string): string {
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) return 'for a day'
  const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  const days = Math.round((day(at) - day(now)) / 86_400_000)
  const time = timeOfDay(at.getTime(), locale)
  return days <= 0 ? `until ${time}` : days === 1 ? `until tomorrow at ${time}` : `until ${dayWords(iso, now)} at ${time}`
}

/**
 * How this visit answered a machine that asked: approved or turned away
 * here, or let ask again after.
 */
export type AskingAnswer = { kind: 'approved'; worker: string } | { kind: 'turned-away' } | { kind: 'let-ask' }

/**
 * A machine that asked during a visit, in its place in the list: still
 * asking, or what became of it. A row that ends leaves its line where it
 * was, so nothing under it moves and nothing said goes with the row.
 */
export type AskingSlot = { request: JoinRequest } & (
  | { state: 'asking' }
  | { state: 'approved'; worker: string; by?: string; here: boolean }
  | { state: 'turned-away'; hold?: TurnedAway; here: boolean }
  | { state: 'let-ask' }
  | { state: 'gone' }
)

/** The hold a turned-away request left: a hold's id is its request's. */
export function holdFor(r: Pick<JoinRequest, 'id'>, holds: readonly TurnedAway[] | undefined): TurnedAway | undefined {
  return holds?.find((h) => h.id === r.id)
}

/**
 * Every machine seen asking this visit, each in its place: answered here,
 * answered elsewhere (a worker of its name approved since it asked, or a
 * hold under its name and address), or gone without a trace (it ran out).
 * A hold listed this visit (`held`, by request id) that is gone since, or
 * whose time is up, was lifted: the machine can ask again.
 */
export function askingSlots(
  seen: readonly JoinRequest[], current: readonly JoinRequest[], answered: Readonly<Record<string, AskingAnswer>>,
  hub?: { workers?: readonly Worker[]; turnedAway?: readonly TurnedAway[] }, held: readonly string[] = [], now = Date.now(),
): AskingSlot[] {
  return seen.map((request): AskingSlot => {
    if (current.some((q) => q.id === request.id)) return { request, state: 'asking' }
    const a = answered[request.id]
    if (a?.kind === 'approved') return { request, state: 'approved', worker: a.worker, here: true }
    if (a?.kind === 'let-ask') return { request, state: 'let-ask' }
    const listed = holdFor(request, hub?.turnedAway)
    const hold = listed && !(Date.parse(listed.until) <= now) ? listed : undefined
    if (!hold && (listed || held.includes(request.id))) return { request, state: 'let-ask' }
    if (a?.kind === 'turned-away' || hold) return { request, state: 'turned-away', hold, here: a?.kind === 'turned-away' }
    const w = approvedFor(request, hub?.workers)
    if (w) return { request, state: 'approved', worker: w.name, by: w.approvedBy, here: false }
    return { request, state: 'gone' }
  })
}

/**
 * The worker a request became once approved, here or anywhere: the one
 * the server says was approved from it (`request`), whatever it is called
 * now. Never found by name, address or system: the server numbers a name
 * already taken, and anyone can ask as a name. The server forgets which
 * request it was about ten minutes on, and when it restarts; then no
 * worker is it.
 */
export function approvedFor(r: Pick<JoinRequest, 'id'>, workers: readonly Worker[] | undefined): Worker | undefined {
  return workers?.find((x) => x.request === r.id)
}

/** A list's entry: a machine's row or line, or the older ones that stopped asking, folded into one. */
export type AskingEntry = AskingSlot | { state: 'folded'; count: number }

/**
 * The machines that stopped asking, as a list keeps them: the newest
 * `keep` lines, and the older ones folded into one where the first of them
 * was, so a page left open while many lapse stays short. Lines for what
 * someone did (approved, turned away, let ask again) all stay.
 */
export function foldStopped(slots: readonly AskingSlot[], keep = 5): AskingEntry[] {
  const gone = slots.filter((x) => x.state === 'gone')
  const folded = new Set<AskingSlot>(gone.slice(0, Math.max(0, gone.length - keep)))
  if (!folded.size) return [...slots]
  const out: AskingEntry[] = []
  for (const x of slots) {
    if (!folded.has(x)) out.push(x)
    else if (!out.some((e) => e.state === 'folded')) out.push({ state: 'folded', count: folded.size })
  }
  return out
}

/** The one line the older machines that stopped asking fold into. */
export function foldedWords(count: number): string {
  return `${count === 1 ? '1 more machine' : `${count} more machines`} stopped asking.`
}

/** What a line in a row's place says. Names are the machine's own, for the page to set apart. */
export function askingSlotWords(slot: Exclude<AskingSlot, { state: 'asking' }>, now = new Date(), locale?: string): { tone: 'ok' | 'info'; title: string; body: string } {
  const r = slot.request
  switch (slot.state) {
    case 'approved':
      return {
        tone: 'ok',
        title: slot.here ? `${slot.worker} is approved` : `${slot.worker} was approved${slot.by ? ` by ${slot.by}` : ''}`,
        body: 'It tests what it converts with, about a minute, then takes plays.',
      }
    case 'turned-away':
      return {
        tone: 'info',
        title: `${r.name} was turned away`,
        body: `Nothing was made for it. No machine at ${slot.hold?.address ?? r.address} can ask to help ${slot.hold ? untilWords(slot.hold.until, now, locale) : 'for a day'}.`,
      }
    case 'let-ask':
      return { tone: 'info', title: `${r.name} can ask again`, body: `Machines at ${r.address} can ask to help again. If it doesn’t ask by itself, start it again.` }
    case 'gone':
      return { tone: 'info', title: `${r.name} stopped asking`, body: 'Its request ran out after 10 minutes, or someone else answered it. If the machine still shows a code, it has asked again.' }
  }
}

/** The machines turned away whose hold lasts, but not those already said in a line this visit. */
export function holdsListed(holds: readonly TurnedAway[] | undefined, slots: readonly AskingSlot[], now = Date.now()): TurnedAway[] {
  const said = new Set(slots.flatMap((s) => (s.state === 'turned-away' && s.hold ? [s.hold.id] : [])))
  return (holds ?? []).filter((h) => !said.has(h.id) && !(Date.parse(h.until) <= now))
}

/** A hold's line on Transcoding: what the machine said it is, where from, and until when. */
export function holdLine(h: TurnedAway, now = new Date(), locale?: string): { what: string; until: string } {
  return { what: systemWords(h.machine), until: `Can’t ask ${untilWords(h.until, now, locale)}` }
}

/** Let it ask again, or Undo, that failed without the server's own words. */
export const LET_ASK_FAILED = 'Couldn’t let it ask again. Try again in a moment.'

export const HOLDS_NOTE = 'A machine turned away, and any machine at its address, can’t ask to help until its time is up. Let it ask again ends that now.'

/** A machine asking or joined, as the words name it. */
type Named = { name: string; install?: string; system?: Pick<WorkerSystem, 'os'> }

/**
 * "the Mac", "the PC", "nas-box": what the approval's words call the
 * machine, on a page its own app opened. Never "this Mac": the app opens
 * the page on the machine asking, but its link can be opened anywhere.
 */
function theMachine(r: Named): string {
  const kind = machineKind(r.install, r.system?.os)
  if (isApp(r.install) && kind === 'mac') return 'the Mac'
  if (isApp(r.install) && kind === 'pc') return 'the PC'
  return r.name
}

/** A machine's words at the start of a sentence: "The Mac", or its name as it is. */
const sentenceStart = (m: string) => (m.startsWith('the ') ? `The ${m.slice(4)}` : m)

/**
 * The approval page's words: the question, what it gets, and who is
 * approving. Where the machine's own app opened the page (`fromApp`) they
 * say too that approving there lets in that machine alone, in place of any
 * code; anywhere else its code is typed.
 */
export function approveWords(r: Named, serverName: string | undefined, admin: string | undefined, fromApp = false) {
  const server = serverName?.trim() || 'this server'
  return {
    title: `Let ${r.name} convert for ${server}?`,
    lede: 'It gets files that need converting, and sends the video back. It can’t see accounts or change settings.',
    fine: `${admin ? `Signed in as ${admin}, an admin. ` : ''}${sentenceStart(fromApp ? theMachine(r) : r.name)} gets its own key; your password stays with the server.`,
    typed: fromApp ? '' : `Type the code ${r.name} shows to approve it. A link alone can’t approve a machine.`,
    only: fromApp ? `Approving here lets in ${r.name} and no other: the WatchMyMedia app on it finishes the approval.` : '',
  }
}

/** How long an app's page waits for the machine's own app to finish an approval handed to it. */
export const APP_ANSWER_MS = 10_000

/** The longest a grant lasts, as the server holds it: two minutes, or less when its request ends sooner. */
export const GRANT_MS = 120_000

/** Where an app's page hands the machine's own app its grant: the app redeems it to finish approving. */
export function grantReturn(requestId: string, grant: string): string {
  return `${APP_RETURN.approved}?${new URLSearchParams({ request: requestId, grant })}`
}

/**
 * The words while the machine's own app finishes, and once it hasn't in
 * time: the browser may still be asking whether to open the app, so
 * neither blames the app.
 */
export function grantWords(r: Named): { finishing: { title: string; lede: string; wait: string }; silent: { title: string; lede: string } } {
  const m = theMachine(r)
  const app = `the WatchMyMedia app on ${m}`
  return {
    finishing: {
      title: `Finishing on ${m}`,
      lede: `${sentenceStart(app)} finishes approving it. This page says when it has.`,
      wait: `Waiting for ${app}`,
    },
    silent: {
      title: `Still waiting for ${app}`,
      lede: `If your browser asked to open WatchMyMedia, allow it. Or type the code ${m} shows to approve it here.`,
    },
  }
}

/**
 * What became of a request the approval page shows, as the hub now has
 * it: still asking; approved, as the worker it became (`approvedFor`); or
 * gone without one (it ran out, or someone turned it away).
 */
export function requestOutcome(r: Pick<JoinRequest, 'id'>, hub: Pick<WorkersHub, 'requests' | 'workers'>):
  { state: 'asking' } | { state: 'approved'; worker: Worker } | { state: 'gone' } {
  if ((hub.requests ?? []).some((q) => q.id === r.id)) return { state: 'asking' }
  const worker = approvedFor(r, hub.workers)
  return worker ? { state: 'approved', worker } : { state: 'gone' }
}

/**
 * Leaving the page while the machine's app holds a grant, when taking it
 * back failed: the app can still finish the approval until the grant runs
 * out, so the page doesn't say it wasn't approved, and goes on showing how
 * it stands.
 */
export function grantKeptWords(r: Named, why: string): { title: string; lede: string } {
  const m = theMachine(r)
  return {
    title: `${r.name} may still be approved`,
    lede: `Taking back the approval didn’t work: ${clause(why)}. The WatchMyMedia app on ${m} can still finish it within two minutes.`,
  }
}

/**
 * Taking the grant back found none out, while the request is still listed
 * or the list can't be read: the app may be finishing the approval with it
 * this moment, so the page doesn't say it wasn't approved, and goes on
 * showing how it stands.
 */
export function grantInUseWords(r: Named): { title: string; lede: string } {
  return {
    title: `${r.name} may still be approved`,
    lede: `The WatchMyMedia app on ${theMachine(r)} may be finishing it, so it couldn’t be taken back. This page says how it ends.`,
  }
}

/** How a request stands while the page waits to see whether a grant it couldn't take back is used. */
export function grantStandsWords(state: 'asking' | 'gone', r: Pick<Named, 'name'>): string {
  return state === 'asking' ? `${r.name} is still asking: not approved yet.` : `${r.name} is no longer asking, and wasn’t approved.`
}

/**
 * Signing out on the approval page didn't work: said, never swallowed, and
 * for a sign-in made there for the approval, how long it lasts by itself.
 */
export function signOutFailedWords(admin: string | undefined, why: string, forApproval = true): { title: string; body: string } {
  return {
    title: `This browser is still signed in${admin ? ` as ${admin}` : ''}`,
    body: `Signing out didn’t work: ${clause(why)}.${forApproval ? ' This sign-in ends by itself within 10 minutes.' : ''}`,
  }
}

/** A reason as the middle of a sentence: no full stop, and lower case unless it starts with a name or a capital word. */
function clause(why: string): string {
  const t = why.trim().replace(/[.!]+$/, '')
  return /^[A-Z][a-z’']/.test(t) && !/^(I|WatchMyMedia)\b/.test(t) ? t.charAt(0).toLowerCase() + t.slice(1) : t
}

/**
 * The field an admin types the machine's code in, so a hurried click can't
 * approve a machine nobody started: its label, and where that machine shows
 * the code.
 */
export function codeFieldWords(r: Named): { label: string; hint: string } {
  const app = isApp(r.install) && theMachine(r)
  const where = app
    ? `In the WatchMyMedia app on ${app.replace('the ', 'that ')}.`
    : r.install === 'docker'
      ? 'In the container’s log: docker logs -f watchmymedia-worker.'
      : 'In the terminal where you ran the command, or in its log.'
  return { label: `Code ${r.name} shows`, hint: `${where} ${CODE_MAKEUP}` }
}

/**
 * What was typed in the code field, checked for its shape before anything
 * is sent: the code as the server reads it, or why it can't be one. Only
 * the server knows the machine's code, and says when it isn't this.
 */
export function typedCode(typed: string, r: Pick<Named, 'name'>): { code: string } | { error: string } {
  if (!typed.trim()) return { error: `Type the code ${r.name} shows.` }
  const code = joinCode(typed)
  if (!code) return { error: `A code is four characters. ${CODE_MAKEUP}` }
  return { code }
}

/** The server's refusal of a code that isn't the machine's, as the field says it. */
export function wrongCodeWords(r: Pick<Named, 'name'>): string {
  return `That’s not the code ${r.name} shows.`
}

export { APP_RETURN, approveSearch } from './joinCode'

/** The warning beside a request whose name is like a worker's: the same name, or the server's number after it. */
export function nameLikeWords(like: string): string {
  return `A worker is already called ${like}. If this is that machine set up again, remove the old one once this one joins; if not, check it’s one you started.`
}

/** Once approved: what happens now, said where it was approved. */
export function approvedWords(r: Named, fromApp = false): { title: string; lede: string } {
  const m = theMachine(r)
  const app = m.startsWith('the ')
  const tests = 'It tests what it converts with, about a minute, then takes plays.'
  return {
    title: `${r.name} is approved`,
    lede: [app ? `The ${m.slice(4)} moves on by itself.` : '', tests, fromApp ? 'You can close this tab.' : app ? '' : 'Its page says how the test went.'].filter(Boolean).join(' '),
  }
}

/**
 * The approval page left with Not now, for an app that opened it: the
 * request stays, so it can still be approved on Transcoding. Without the
 * request (gone, or unreadable), only that nothing was approved.
 */
export function notApprovedWords(r?: Pick<JoinRequest, 'name'>): { title: string; lede: string } {
  const back = 'If the WatchMyMedia app didn’t come back by itself, switch to it. You can close this tab.'
  if (!r) return { title: 'Nothing was approved', lede: back }
  return { title: `${r.name} wasn’t approved`, lede: `Its request stays on the Transcoding page for 10 minutes from when it asked, and can be approved there. ${back}` }
}

/** Once turned away. */
export function turnedAwayWords(r: Pick<JoinRequest, 'name'>): { title: string; lede: string } {
  return { title: `${r.name} was turned away`, lede: 'It can’t ask again for a day. Nothing was made for it.' }
}

/** A request that isn't there any more: it ran out, or someone answered it. A link that names none was cut short. */
export function requestGoneWords(named: boolean): { title: string; body: string } {
  if (!named) {
    return {
      title: 'This link names no machine',
      body: 'The app that opened it names one. The machines asking now are on the Transcoding page.',
    }
  }
  return {
    title: 'That machine is no longer asking',
    body: 'A request goes away after 10 minutes, or once someone approves it or turns it away. If the machine still shows a code, it has asked again: approve that one on the Transcoding page.',
  }
}

/** The refusals approving and turning away can meet, beside the request. */
export function requestRefusalWords(status: number | undefined, message: string): string {
  if (status === 404) return 'That request has gone: it ran out after 10 minutes, or someone answered it. If the machine still shows a code, it has asked again.'
  if (status === 409) return message ? sentence(message) : 'A worker already has that name. Rename the one on this server first, or give the machine another name.'
  return sentence(message || 'Something went wrong, and nothing was changed. Try again.')
}

// ---- Add a worker, joined by approval

export type JoinPlace = 'mac' | 'windows' | 'linux' | 'docker' | 'compose' | 'kubernetes'

/**
 * The places that join with a key in a file rather than by asking: a
 * cluster, and Compose, whose containers share their file.
 */
export function joinsWithKey(place: JoinPlace | null | undefined): place is 'compose' | 'kubernetes' {
  return place === 'compose' || place === 'kubernetes'
}

export const JOIN_PLACES: readonly { value: JoinPlace; title: string; detail: string }[] = [
  { value: 'mac', title: 'A Mac', detail: 'The WatchMyMedia app. You approve it on the Mac.' },
  { value: 'windows', title: 'A Windows PC', detail: 'The WatchMyMedia app. You approve it on the PC.' },
  { value: 'linux', title: 'Linux', detail: 'One command. It asks to join, and you approve it here.' },
  { value: 'docker', title: 'Docker', detail: 'One command. It asks to join, and you approve it here.' },
  { value: 'compose', title: 'Docker Compose', detail: 'A file with a key in it. Containers started from it join by themselves.' },
  { value: 'kubernetes', title: 'Kubernetes', detail: 'A file for every node with a GPU. Pods join by themselves.' },
]

/** A machine of its own: where it runs, start it, approve it, ready. Approving makes its key, so that step asks for the password away from home. */
export const JOIN_STEPS: readonly FlowStep[] = [
  { key: 'where', label: 'Where it runs' },
  { key: 'start', label: 'Start it' },
  { key: 'approve', label: 'Approve it', guarded: true },
  { key: 'ready', label: 'Ready' },
]

/** A cluster keeps today's steps: its key is made on the first, and its pods join by themselves. */
export function stepsFor(place: JoinPlace): readonly FlowStep[] {
  return joinsWithKey(place) ? ADD_STEPS : JOIN_STEPS
}

/**
 * The step an address opens when a machine joins by approval: Start it once
 * the place is chosen, Approve it only once a machine of that kind asked,
 * and Ready only once one was approved.
 */
export function joinStep(requested: string | undefined, s: { chosen: boolean; asked: boolean; approved: boolean }): FlowStep {
  return resolveStep(JOIN_STEPS, requested, (key) => (key === 'where' ? s.chosen : key === 'start' ? s.asked || s.approved : key === 'approve' ? s.approved : true))
}

/** Where a machine runs, from how it was installed and its system. */
export function placeOf(install?: string, os?: string): Exclude<JoinPlace, 'kubernetes'> | undefined {
  const kind = machineKind(install, os)
  return kind === 'pc' ? 'windows' : kind === 'other' ? undefined : kind
}

/** The requests from machines of that kind, newest first. */
export function askingFrom(place: JoinPlace, requests: readonly JoinRequest[] | undefined): JoinRequest[] {
  return (requests ?? []).filter((r) => placeOf(r.install, r.system?.os) === place).sort((a, b) => Date.parse(b.askedAt) - Date.parse(a.askedAt))
}

/** What Add a worker keeps for a reload of the tab: where it runs and what it saw, never a key. */
export type KeptJoin = { place: JoinPlace | null; seen: Seen | null; approved: string | null; dockerGpu: DockerGpu }

/** What a reload finds kept, if it is whole; anything else starts afresh. */
export function keptJoin(raw: string | null): KeptJoin | null {
  try {
    const k = JSON.parse(raw ?? 'null') as Partial<KeptJoin> | null
    if (!k || typeof k !== 'object') return null
    const place = JOIN_PLACES.some((p) => p.value === k.place) ? (k.place as JoinPlace) : null
    const seen = k.seen && Array.isArray(k.seen.requests) && Array.isArray(k.seen.keys)
      && k.seen.requests.every((x) => typeof x === 'string') && k.seen.keys.every((x) => typeof x === 'number') ? k.seen : null
    const approved = typeof k.approved === 'string' ? k.approved : null
    const dockerGpu = DOCKER_GPUS.some((g) => g.value === k.dockerGpu) ? (k.dockerGpu as DockerGpu) : 'dri'
    return { place, seen, approved, dockerGpu }
  } catch {
    return null
  }
}

/** The waiting row's words while the server's events are out of reach: it looks for itself. */
export const LOOKING_WORDS = 'This page can’t hear from the server just now, so it looks every few seconds.'

/**
 * What the start step found when it opened, so it moves on only for what
 * arrives after: requests by id, and machines with keys of their own by
 * key, so one renamed meanwhile isn't taken for a new one.
 */
export type Seen = { requests: string[]; keys: number[] }

export function seenIn(hub: Pick<WorkersHub, 'workers' | 'requests'>): Seen {
  return { requests: (hub.requests ?? []).map((r) => r.id), keys: hub.workers.filter((w) => w.ownKey).map((w) => w.keyId) }
}

/**
 * What arrived while the start step waited: a machine of that kind asking,
 * or one that joined, approved on the machine itself, which finishes the
 * approve step before the page gets there.
 */
export function arrived(place: JoinPlace, hub: Pick<WorkersHub, 'workers' | 'requests'>, seen: Seen): { request?: JoinRequest; worker?: Worker } {
  const worker = hub.workers.find((w) => w.ownKey && !seen.keys.includes(w.keyId) && placeOf(w.install, w.system?.os) === place)
  if (worker) return { worker }
  const request = askingFrom(place, hub.requests).find((r) => !seen.requests.includes(r.id))
  return request ? { request } : {}
}

// A release's tag, as release.yml takes them (apple/scripts/version.sh
// checks the same): 3.3.0, or a pre-release such as 3.3.0-beta.1, whose
// GitHub release has its own app files under its own tag. A build between
// tags (3.3.0-12-gabc1234, 3.3.0-beta.1-3-gabc1234) has none.
const RELEASE = /^\d+\.\d+\.\d+(-(alpha|beta|rc)\.?\d*)?$/

/**
 * A version as people read it: a release is stamped `v3.3.0`, and the
 * pages and the download links say 3.3.0. Only one leading v goes.
 */
export function versionWords(version: string): string {
  return version.replace(/^v(?=\d)/, '')
}

/**
 * This server's own version of the app, or, for a build that isn't a
 * release, the download page, which opens in a tab of its own.
 */
export function appDownload(kind: 'mac' | 'windows', stamped: string): { href: string; release: boolean } {
  const version = versionWords(stamped)
  if (!RELEASE.test(version)) return { href: 'https://watchmy.media/download', release: false }
  const file = kind === 'mac' ? `WatchMyMedia-${version}.dmg` : `WatchMyMedia-${version}-x64-setup.exe`
  return { href: `https://github.com/WatchMyMedia/watchmymedia/releases/download/v${version}/${file}`, release: true }
}

export type DockerGpu = 'dri' | 'nvidia' | 'none'

export const DOCKER_GPUS: readonly { value: DockerGpu; title: string; detail: string }[] = [
  { value: 'dri', title: 'Intel or AMD', detail: 'Its /dev/dri' },
  { value: 'nvidia', title: 'NVIDIA', detail: 'With NVIDIA’s container toolkit' },
  { value: 'none', title: 'None', detail: 'Its processor converts' },
]

/**
 * How a container is given its GPU: by the GPU the worker names
 * (`system.gpu`, such as NVIDIA or Intel), else by what its test found it
 * converts with.
 */
export function dockerGpuOf(gpu: string | undefined, hwaccel?: string): DockerGpu {
  if (gpu) return /nvidia/i.test(gpu) ? 'nvidia' : 'dri'
  return hwaccel === 'nvenc' ? 'nvidia' : !hwaccel || hwaccel === 'software' ? 'none' : 'dri'
}

/**
 * The server's docker run line for the GPU chosen, as the server gives it:
 * the page builds no command of its own. Intel and AMD are given the same
 * /dev/dri. A server that sends only the processor's line gives that.
 */
export function dockerLine(lines: Pick<WorkerCommands, 'docker' | 'dockerGpu'>, gpu: DockerGpu): string {
  const withGpu = gpu === 'nvidia' ? lines.dockerGpu?.nvidia : gpu === 'dri' ? lines.dockerGpu?.intel : undefined
  return withGpu ?? lines.docker
}

/** What the Linux or Docker machine prints, as step 2 shows it: its own name and code go where the angle brackets are. */
export function joinPrintout(serverName: string, address: string): string[] {
  const at = address.replace(/^[a-z]+:\/\//i, '').replace(/\/$/, '')
  return [
    at ? `Found ${serverName} at ${at}` : `Found ${serverName}`,
    'Asking to join as <its name>. Code: <four characters>',
    `Approve it on ${serverName}, in Settings > Transcoding`,
  ]
}

/** The waiting line on step 2, by where it runs. */
export function waitingFor(place: JoinPlace): string {
  return place === 'mac' ? 'Waiting for a Mac to ask' : place === 'windows' ? 'Waiting for a PC to ask' : 'Waiting for a machine to ask'
}

/** Step 3's title and why, for one machine or several. */
export function approveStepWords(asking: readonly { request: Pick<JoinRequest, 'name'> }[], asked = asking.length): { title: string; lede: string } {
  if (!asking.length) return { title: 'No machine is asking now', lede: 'What became of each is below. A machine that asks again shows here; Back goes to Start it.' }
  if (asked === 1) return { title: `Approve ${asking[0].request.name}`, lede: 'A machine asked to help convert for this server. Type the code it shows to approve it.' }
  return { title: `${asked} machines asked`, lede: 'Approve the one you started: type the code it shows. The others stay on the Transcoding page.' }
}

// ---- a worker's page, by how it was installed

/** A sentence, then, where there is one, the command that does it and the words that lead to it. */
export type Doing = { text: string; how?: string; command?: string }
export type InstallWords = { installedAs: string; update: Doing; stop: Doing }

/**
 * What its page says about how it was installed, how it updates and how to
 * stop it. The update lines are the server's (`commands.update`), which
 * move it to this server's exact version; a container's is chosen by the
 * GPU it converts with.
 */
export function installWords(install: string | undefined, update?: WorkerUpdateCommand, gpu: DockerGpu = 'none'): InstallWords {
  const now = 'To move it to this server’s version, on its machine:'
  switch (install) {
    case 'macos-app':
      return {
        installedAs: 'The WatchMyMedia app for Mac',
        update: { text: 'It updates itself when this server does.' },
        stop: { text: 'Turn off Take new plays above, or choose Pause Converting in WatchMyMedia’s menu on the Mac. Quitting the app moves its plays to another machine.' },
      }
    case 'windows-app':
    case 'windows-service':
      return {
        installedAs: install === 'windows-service' ? 'The WatchMyMedia app for Windows, running as a Windows service before anyone signs in' : 'The WatchMyMedia app for Windows',
        update: { text: 'It updates itself when this server does.' },
        stop: { text: 'Turn off Take new plays above, or right-click WatchMyMedia’s icon by the clock and choose Pause converting. Quitting the app moves its plays to another machine.' },
      }
    case 'deb':
      return {
        installedAs: 'The watchmymedia-worker package, from WatchMyMedia’s apt list',
        update: { text: 'It updates with the system’s other packages.', how: update && now, command: update?.deb },
        stop: { text: 'Turn off Take new plays above.', how: 'To stop the service on the machine, which first finishes its plays:', command: 'sudo systemctl stop watchmymedia-worker' },
      }
    case 'rpm':
      return {
        installedAs: 'The watchmymedia-worker package, from WatchMyMedia’s dnf list',
        update: { text: 'It updates with the system’s other packages.', how: update && now, command: update?.rpm },
        stop: { text: 'Turn off Take new plays above.', how: 'To stop the service on the machine, which first finishes its plays:', command: 'sudo systemctl stop watchmymedia-worker' },
      }
    case 'docker':
      return {
        installedAs: 'A Docker container',
        update: {
          text: 'When this server updates, start it again from this server’s image. Its key is in its volume, so it joins again by itself.',
          how: update && 'On its machine:',
          command: update && dockerLine(update, gpu),
        },
        stop: { text: 'Turn off Take new plays above.', how: 'To stop the container, which first finishes its plays:', command: 'docker stop watchmymedia-worker' },
      }
    case 'archive':
      return {
        installedAs: 'The program from WatchMyMedia’s download, started by hand',
        update: { text: 'Replace the program with this server’s release when this server updates. A worker on another version takes no plays.' },
        stop: { text: 'Turn off Take new plays above, then stop the program the way it was started.' },
      }
  }
  return {
    installedAs: '',
    update: { text: 'Update it when you update this server. A worker on another version waits and takes no plays.' },
    stop: { text: 'Turn off Take new plays above, then stop it the way it was started.' },
  }
}

/** The line under a worker's settings: on the app, the same settings are on the machine too. */
export function settingsNote(install: string | undefined): string {
  const kind = machineKind(install)
  if (isApp(install)) return `The same settings as in WatchMyMedia’s Settings on the ${kind === 'mac' ? 'Mac' : 'PC'}. Change them here or there. Each saves when you change it.`
  return 'Each saves when you change it, and reaches the worker within a few seconds.'
}

/** A rename the server refused: another worker has the name, or its own words. */
export function renameRefusal(status: number | undefined, tried: string, message: string): string {
  if (status === 409) return `Another worker is called ${tried}. Choose another name; this one is as it was.`
  return `${sentence(message || 'Something went wrong')} The name is as it was.`.replace(/\.\. /, '. ')
}

/**
 * A worker's page's first line, before its address: what it is, when it
 * joined and with what, and its version. "The WatchMyMedia app on a Mac ·
 * approved by Robin on 18 December · version 3.3.0, the same as this
 * server". Who approved it, from servers that say.
 */
export function workerLede(w: Pick<Worker, 'joined' | 'firstSeen' | 'lastSeen' | 'state' | 'version' | 'install' | 'system' | 'ownKey' | 'approvedBy' | 'approvedAt'> & { keyName?: string }, serverVersion: string, now = Date.now()): string {
  const kind = machineKind(w.install, w.system?.os)
  const what = isApp(w.install) ? `The WatchMyMedia app on a ${kind === 'mac' ? 'Mac' : 'PC'}` : 'Worker'
  const key = w.keyName ? `the key ${w.keyName}` : 'its key'
  const when = !w.joined ? `last heard from ${relativeTime(w.lastSeen, now)}` : w.ownKey ? `approved ${w.approvedBy ? `by ${w.approvedBy} ` : ''}on ${dayWords(w.approvedAt ?? w.firstSeen, new Date(now))}` : `joined ${dayWords(w.firstSeen, new Date(now))} with ${key}`
  // A worker that isn't answering may be on another version without the
  // server having said so, so the versions themselves decide.
  const same = w.state !== 'needs_update' && (!serverVersion || versionWords(w.version) === versionWords(serverVersion))
  // The app updates itself to the server's version, so only a difference is said.
  const matches = isApp(w.install) ? '' : ', the same as this server'
  return [what, when, `version ${versionWords(w.version)}${same ? matches : serverVersion ? `, and this server runs ${versionWords(serverVersion)}` : ''}`].join(' · ')
}

/**
 * A second machine joined with this worker's own key while it was
 * connected, and was refused: a copied Keychain or folder, or a PC running
 * the app and the service at once. Removing it revokes the key, and the
 * one machine kept then asks again.
 */
export function duplicateWords(w: Pick<Worker, 'name' | 'duplicateFrom'>): { title: string; body: string } | null {
  if (!w.duplicateFrom) return null
  return {
    title: `Another machine is using ${w.name}’s key`,
    body: `A second machine, at ${w.duplicateFrom}, joined with it and was refused. That happens when its key was copied, or one PC runs the app and its service at once. To start again from one machine, remove ${w.name}, stop the other machine, and approve the one you keep when it asks.`,
  }
}

/** What removing a machine with a key of its own does: the key goes at once. */
export function removeMachineWords(w: Pick<Worker, 'name' | 'used' | 'joined' | 'install' | 'system'>): { detail: string; lede: string; stops: string[]; deleted: string[]; stays: string[]; back: string } {
  const m = theMachine(w)
  const app = m.startsWith('the ')
  const plays = w.used ? `Its ${plural(w.used, 'play')} move to another machine` : 'Nothing is converting on it now'
  const back = app ? `To bring it back, set it up on ${m} and approve it again.` : `To bring it back, start it again and approve it when it asks.`
  return {
    detail: `${plays}${w.joined ? `${w.used ? '' : ','} and it stops at once` : ''}.${app && w.joined ? ` ${sentenceStart(m)} says it was removed.` : ''} ${app ? 'To bring it back, set it up there and approve it again.' : back}`,
    lede: `Its key is revoked at once${w.joined ? ', so it stops converting for this server' : ''}.`,
    stops: [w.used ? `${w.name}’s ${plural(w.used, 'play')}: each moves to another machine if one can take it, and stops if none can.` : `${w.name} converting for this server.`],
    deleted: ['Its key, and its settings here: Take new plays, Plays at once and its name.'],
    stays: ['The other workers.'],
    back,
  }
}

/** What the Transcoding page says once a worker's page removed it: what went, and how to bring it back. */
export function removedWords(w: Pick<Worker, 'name' | 'ownKey' | 'install' | 'system' | 'used' | 'joined'> & { keyName?: string }): { title: string; body: string } {
  if (w.ownKey) {
    const words = removeMachineWords(w)
    return { title: `${w.name} was removed`, body: `Its key is revoked, so it no longer converts for this server. ${words.back}` }
  }
  return { title: `${w.name} was removed`, body: `It left this list. If it starts again with ${w.keyName ? `the key ${w.keyName}` : 'its key'}, it joins again as new.` }
}
