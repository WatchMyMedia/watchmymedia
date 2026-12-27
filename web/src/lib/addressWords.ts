import { awayWords, viewingsWords, type CameFrom } from './activityWords'
import { dayKey, dayName, midSentence, onDay } from './days'

// An address plays came from, in words: the kind of network it is on and when
// it was seen, and near which town it is where the server says.

/** "On your home network", "Over your tailnet", "Away from home" or "Away · near Leeds"; nothing where the network isn't known. */
export function onNetwork(from: CameFrom): string {
  if (!from.network) return ''
  return from.network === 'local' ? 'On your home network' : from.network === 'tailnet' ? 'Over your tailnet' : awayWords(from)
}

/** "first seen December 13, last on December 14", "first seen yesterday, last today", or "seen only on December 14". */
export function seenWords(firstAt: string, lastAt: string, now: Date, locale?: string): string {
  const last = onDay(lastAt, now, locale)
  if (dayKey(new Date(firstAt)) === dayKey(new Date(lastAt))) return `seen only ${last}`
  return `first seen ${midSentence(dayName(firstAt, now, locale))}, last ${last}`
}

/** "2 viewings · Dec 14", "9 viewings · today": how many came from an address, and when the newest did. */
export function viewingsLast({ viewings, lastAt }: { viewings: number; lastAt: string }, now: Date, locale?: string): string {
  return `${viewingsWords(viewings)} · ${midSentence(dayName(lastAt, now, locale, 'short'))}`
}

/** "See its 11 viewings in History". */
export const inHistoryWords = (viewings: number) => `See its ${viewings === 1 ? 'viewing' : viewingsWords(viewings)} in History`

/** The most the server lists of an address's people, and of a device's addresses, newest first. */
const LISTED = 50

/** Under a list that stops there, that it does. */
export const newestOnly = (rows: readonly unknown[]) => (rows.length < LISTED ? '' : `The ${LISTED} seen last are listed.`)

/** "1 address", "3 addresses"; nothing where there may be more than are listed. */
export const addressesWords = (rows: readonly unknown[]) => (rows.length < LISTED ? `${rows.length} ${rows.length === 1 ? 'address' : 'addresses'}` : '')
