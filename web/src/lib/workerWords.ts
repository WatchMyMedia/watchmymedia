import type { components } from '../api/schema'
import type { Worker, WorkerState } from '../api/workers'

// What a machine that converts is called and how it stands, for Activity and
// for the worker pages. Apart from the rest of the workers' words, which only
// Settings needs.

type Capabilities = components['schemas']['Capabilities']
type Backend = components['schemas']['Settings']['hwaccel']
export type Tone = 'ok' | 'warn' | 'err' | 'now' | 'off'

export const ENCODER_LABELS: Record<Backend, string> = {
  auto: 'Automatic', software: 'Software', videotoolbox: 'VideoToolbox', nvenc: 'NVENC', qsv: 'Quick Sync', vaapi: 'VAAPI', amf: 'AMF', rkmpp: 'Rockchip',
}

export function encoderLabel(backend: string): string {
  return ENCODER_LABELS[backend as Backend] ?? backend
}

/** "12 December", with the year when it isn't this one. */
export function dayWords(iso: string | undefined, now = new Date()): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'long', ...(d.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) })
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

/** Why a machine takes no plays that need converting, beside its state; nothing for one that does. */
export function takesNoneWords(state: WorkerState): string {
  switch (state) {
    case 'paused': return 'Takes no plays until you turn it back on'
    case 'no_gpu': return 'Takes no plays until its GPU can be used'
    case 'needs_update': return 'Takes no plays until it runs this server’s version'
    case 'testing': return 'Takes no new plays while it tests itself'
    case 'draining': return 'Finishes the plays it has and takes no more'
    case 'not_answering': return 'Isn’t connected to this server'
    default: return ''
  }
}

/** How a worker reads a play's file, for Activity. */
export function readsWords(reads: string | undefined): string {
  return reads === 'direct' ? 'Itself, from the library folder' : reads === 'server' ? 'Through this server' : ''
}

/** An ffmpeg encoder's name as the page calls it: h264_qsv is "Quick Sync", libx264 the "Software encoder". */
export function encoderNameWords(encoder: string | undefined): string {
  if (!encoder) return ''
  const m = /_(qsv|nvenc|vaapi|videotoolbox|amf|rkmpp)$/.exec(encoder)
  if (m) return encoderLabel(m[1])
  return /^lib(x26[45]|svtav1|aom|vpx)/.test(encoder) ? 'Software encoder' : encoder
}
