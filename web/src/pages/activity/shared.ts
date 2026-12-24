import type { HistoryFilters, Reason } from '../../api/activity'
import { PART_NAMES, type LogPart } from '../../lib/logParts'
import { useAuth } from '../../authContext'

/** True for an admin, who sees everyone's activity from any network. */
export function useActivityAdmin(): boolean {
  const auth = useAuth()
  return auth.user?.isAdmin ?? false
}

/** True for an admin on an admin network, who can also stop plays, delete history and revoke downloads. */
export function useActivityManage(): boolean {
  const auth = useAuth()
  return (auth.user?.isAdmin ?? false) && auth.adminAllowed
}

/** History as the URL holds it: its filters, and fold for a run of episodes shown one by one. */
export type HistorySearch = Omit<HistoryFilters, 'dayTotals'> & { fold?: false }

/** The most the server takes of each: the letters of a search, and the days of a period. */
export const LONGEST_SEARCH = 200
const MOST_DAYS = 36_500

/** A whole number from 1 up, which every id and count of days in an address is; anything else says nothing. */
export function positive(v: unknown): number | undefined {
  const n = typeof v === 'number' ? v : typeof v === 'string' && v !== '' ? Number(v) : NaN
  return Number.isSafeInteger(n) && n > 0 ? n : undefined
}

/** A search as typed, as much of it as the server takes. */
const words = (v: unknown) => (typeof v === 'string' && v !== '' ? [...v].slice(0, LONGEST_SEARCH).join('') : undefined)

/** A day of the calendar as "2026-12-01". Anything else says nothing, as the 31st of February does: it is read as some other day. */
function day(v: unknown): string | undefined {
  if (typeof v !== 'string' || !/^[1-9]\d{3}-\d\d-\d\d$/.test(v)) return undefined
  const at = new Date(`${v}T00:00Z`)
  return !Number.isNaN(at.getTime()) && at.toISOString().startsWith(v) ? v : undefined
}

const oneOf = <T extends string>(v: unknown, xs: readonly T[]) => (xs.includes(v as T) ? (v as T) : undefined)
const yes = (v: unknown) => (v === true || v === 'true' ? true : undefined)

const REASONS: readonly Reason[] = ['video-format', 'resolution', 'bitrate', 'smaller', 'audio-format', 'audio-channels', 'audio-track', 'container', 'subtitles', 'sound-settings', 'other']

export function validateHistorySearch(s: Record<string, unknown>): HistorySearch {
  const asked = positive(s.days)
  const days = asked && asked <= MOST_DAYS ? asked : undefined
  // A period counted back from today has its own first and last day; two days the wrong way round are the days between them.
  const dates = days ? [] : [day(s.from), day(s.to)]
  const [from, to] = dates[0] && dates[1] ? dates.sort() : dates
  return {
    q: words(s.q),
    user: positive(s.user),
    device: positive(s.device),
    type: oneOf(s.type, ['movie', 'episode', 'file'] as const),
    mode: oneOf(s.mode, ['direct', 'remux', 'audio', 'transcode'] as const),
    network: oneOf(s.network, ['local', 'tailnet', 'remote'] as const),
    days,
    from,
    to,
    completed: oneOf(s.completed, ['true', 'false'] as const),
    trouble: yes(s.trouble),
    reason: oneOf(s.reason, REASONS),
    movie: positive(s.movie),
    show: positive(s.show),
    episode: positive(s.episode),
    fold: s.fold === false || s.fold === 'false' ? false : undefined,
  }
}

/** What came from Plex, as the URL holds it: whose, and what of it. */
export type PlexSearch = Pick<HistorySearch, 'user' | 'q' | 'days' | 'from' | 'to'> & { type?: 'movie' | 'episode' }

export function validatePlexSearch(s: Record<string, unknown>): PlexSearch {
  const { user, q, days, from, to, type } = validateHistorySearch(s)
  return { user, q, days, from, to, type: type === 'file' ? undefined : type }
}

/** One person's downloads, of everyone's. */
export type PersonSearch = { user?: number }

export function validatePersonSearch(s: Record<string, unknown>): PersonSearch {
  return { user: positive(s.user) }
}

const PARTS = Object.keys(PART_NAMES) as LogPart[]

/** The log's lines as the address asks for them: one part of the server's, or one found thing's alone. Everything is no part of it, and says nothing. */
export type LogSearch = { part?: LogPart; found?: number }

export function validateLogSearch(s: Record<string, unknown>): LogSearch {
  const found = positive(s.found)
  const part = oneOf(s.part, PARTS)
  return { found, part: found || part === 'everything' ? undefined : part }
}

/** The periods Stats has, in days; 0 is all time. */
export const PERIODS: readonly number[] = [7, 30, 90, 365, 0]

/** Stats' choices in the address; time watched is the default measure, so by names plays only. */
export type StatsSearch = { days?: number; by?: 'plays'; user?: number }

export function validateStatsSearch(s: Record<string, unknown>): StatsSearch {
  const days = Number(s.days)
  return {
    days: PERIODS.includes(days) && s.days !== undefined && s.days !== '' ? days : undefined,
    by: s.by === 'plays' ? 'plays' : undefined,
    user: positive(s.user),
  }
}

