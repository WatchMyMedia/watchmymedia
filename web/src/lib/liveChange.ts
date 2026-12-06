import type { LiveChannel } from '../api/liveTV'
import { filterLiveChannels, liveFailure } from './liveTV'
import { duration, nowAndNext, timeOfDay } from './liveGuide'

/**
 * Live TV on the web as one place with two views of the same channel: the
 * whole picture at /live-tv/watch/<channel>, and the guide at /live-tv with
 * the picture in its side panel. Leaving both stops the channel. These are
 * the rules that need no browser.
 */

export type LiveView = 'picture' | 'guide'
/** How the browser reached an address: a link or a pick, Back or Forward, or the first page. */
export type LiveArrival = 'PUSH' | 'REPLACE' | 'BACK' | 'FORWARD' | 'GO' | 'FIRST'

/**
 * What arriving at a Live TV address does. A link or a pick to a channel's
 * address tunes it; Back or Forward to one shows the channel playing and
 * corrects the address, so history never changes channel by itself.
 */
export function arrive({ channel, how, playing }: { channel?: string; how: LiveArrival; playing?: string }): { tune?: string; address?: string } {
  if (!channel || channel === playing) return {}
  if (how === 'BACK' || how === 'FORWARD' || how === 'GO') return playing ? { address: playing } : { tune: channel }
  return { tune: channel }
}

/** The channel watched before this one, and this one, kept on this browser. */
export type LastChannels = { current?: string; last?: string }
const LAST_KEY = 'wmm.live.lastChannel'

/** After a pick: the channel left becomes Last. Picking Last swaps the two. */
export function afterPick(kept: LastChannels, picked: string): LastChannels {
  if (kept.current === picked) return kept
  return { current: picked, last: kept.current ?? kept.last }
}

export function readLastChannels(): LastChannels {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(LAST_KEY) ?? '{}')
    if (!value || typeof value !== 'object') return {}
    const { current, last } = value as Record<string, unknown>
    return { current: typeof current === 'string' ? current : undefined, last: typeof last === 'string' ? last : undefined }
  } catch {
    return {}
  }
}
export function saveLastChannels(kept: LastChannels) {
  try {
    localStorage.setItem(LAST_KEY, JSON.stringify(kept))
  } catch {
    // Storage refused: Last lasts this visit.
  }
}

/** A row of On now under its title: "48 min left · then Night Ferry at 9:00 PM". */
export function onNowLine(channel: Pick<LiveChannel, 'available' | 'now' | 'next'>, now: number, listings = true): string {
  if (!channel.available) return 'Not in the tuner’s latest lineup'
  if (!listings) return 'Live'
  const { now: on, next } = nowAndNext(channel, now)
  const then = next ? `then ${next.title} at ${timeOfDay(Date.parse(next.start))}` : ''
  if (!on) return then ? `No listings now · ${then}` : 'No listings. It still plays'
  const left = `${duration(Date.parse(on.end) - now)} left`
  return then ? `${left} · ${then}` : left
}

/** On now's order: favourites first, as the guide opens on them, then the rest in channel order. */
export function onNowOrder<T extends { favourite?: boolean }>(channels: T[]): T[] {
  return [...channels.filter((c) => c.favourite), ...channels.filter((c) => !c.favourite)]
}

/** The channel a number or name typed over the picture goes to: the number exactly, else the first match that plays. */
export function goToChannel<T extends Pick<LiveChannel, 'number' | 'name' | 'available' | 'enabled'>>(channels: T[], typed: string): T | undefined {
  const text = typed.trim()
  if (!text) return undefined
  const plays = (c: T) => c.available && c.enabled
  return channels.find((c) => plays(c) && c.number === text) ?? filterLiveChannels(channels, text).find(plays)
}

/** Why a change of channel failed, said of that channel: "No signal on 7.1". */
export function changeFailure(reason: string | undefined, number: string): { title: string; detail: string } {
  if (reason === 'no_signal') return { title: `No signal on ${number}`, detail: 'The tuner couldn’t pick up this channel.' }
  return liveFailure(reason, { watchRecording: false })
}

/** The keys of the whole picture, for the strip above the banner and each control's aria-keyshortcuts. */
export type PictureKey = 'onNow' | 'before' | 'after' | 'guide' | 'last' | 'digit' | 'mute' | 'full' | 'play' | 'info'
export function pictureKey(key: string): PictureKey | undefined {
  switch (key) {
    case 'o': case 'O': return 'onNow'
    case 'ArrowUp': case 'PageUp': return 'before'
    case 'ArrowDown': case 'PageDown': return 'after'
    case 'g': case 'G': return 'guide'
    case 'l': case 'L': return 'last'
    case 'm': case 'M': return 'mute'
    case 'f': case 'F': return 'full'
    case 'i': case 'I': return 'info'
    case ' ': return 'play'
  }
  return /^[0-9]$/.test(key) ? 'digit' : undefined
}
