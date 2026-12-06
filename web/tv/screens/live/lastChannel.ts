import { platform } from '../../platform/current'

// Last channel: the channel watched before the one on now, kept on this TV
// for each server and account. A TV is shared, so it belongs to the person
// signed in, and it never leaves the TV. Only a channel that played counts:
// a change that failed never becomes the Last channel.

const KEY = platform.storage.lastChannels

/** The channel that played last, and the one that played before it. */
export type KeptChannels = { current?: string; previous?: string }

/** What is kept once `channelId` plays: the one before it becomes the Last channel. */
export function afterPlaying(kept: KeptChannels, channelId: string): KeptChannels {
  return kept.current === channelId ? kept : { current: channelId, previous: kept.current }
}

/**
 * The Last channel while `watching` is on (none: nothing is): the channel
 * before it, or with nothing on the one watched last. Never the one on now.
 */
export function lastChannelFor(kept: KeptChannels, watching?: string): string | undefined {
  const last = watching !== undefined && watching === kept.current ? kept.previous : kept.current
  return last === watching ? undefined : last
}

/** One person's channels on one server. */
export const channelScope = (serverId: string, userId: number) => `${serverId}/${userId}`

// Where the TV's storage can't be written, they are kept until the app closes.
const memory = new Map<string, KeptChannels>()

function readAll(storage: Pick<Storage, 'getItem'> | undefined): Record<string, KeptChannels> {
  try {
    const raw = JSON.parse(storage?.getItem(KEY) ?? '{}') as unknown
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
    const out: Record<string, KeptChannels> = {}
    for (const [scope, value] of Object.entries(raw as Record<string, unknown>)) {
      if (!value || typeof value !== 'object') continue
      const { current, previous } = value as Record<string, unknown>
      out[scope] = { current: typeof current === 'string' && current ? current : undefined, previous: typeof previous === 'string' && previous ? previous : undefined }
    }
    return out
  } catch {
    return {}
  }
}

export function readKept(storage: Pick<Storage, 'getItem'> | undefined, scope: string): KeptChannels {
  return readAll(storage)[scope] ?? memory.get(scope) ?? {}
}

/** Keeps what `kept` says for this person on this server. */
export function saveKept(storage: Pick<Storage, 'getItem' | 'setItem'> | undefined, scope: string, kept: KeptChannels) {
  memory.set(scope, kept)
  const all = readAll(storage)
  all[scope] = kept
  try { storage?.setItem(KEY, JSON.stringify(all)) } catch { /* Kept until the app closes. */ }
}

/** Keeps `channelId` as the channel that played last; returns what is kept now. */
export function keepPlayed(storage: Pick<Storage, 'getItem' | 'setItem'> | undefined, scope: string, channelId: string): KeptChannels {
  const kept = afterPlaying(readKept(storage, scope), channelId)
  saveKept(storage, scope, kept)
  return kept
}

/** The TV's storage; none where it can't be read. */
export function deviceStorage(): Storage | undefined {
  try { return window.localStorage } catch { return undefined }
}
