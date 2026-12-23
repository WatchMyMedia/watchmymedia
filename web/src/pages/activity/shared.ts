import type { HistoryFilters } from '../../api/activity'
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

/**
 * History as the URL holds it: its filters, days as a preset counted back from
 * today, and fold for a run of episodes shown one by one.
 */
export type HistorySearch = Omit<HistoryFilters, 'grouped'> & { days?: number; fold?: false }

/** A whole number from 1 up, which every id and count of days in an address is; anything else says nothing. */
export function positive(v: unknown): number | undefined {
  const n = typeof v === 'number' ? v : typeof v === 'string' && v !== '' ? Number(v) : NaN
  return Number.isSafeInteger(n) && n > 0 ? n : undefined
}

const str = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)
const oneOf = <T extends string>(v: unknown, xs: readonly T[]) => (xs.includes(v as T) ? (v as T) : undefined)

export function validateHistorySearch(s: Record<string, unknown>): HistorySearch {
  return {
    q: str(s.q),
    user: positive(s.user),
    device: positive(s.device),
    type: oneOf(s.type, ['movie', 'episode', 'file'] as const),
    mode: oneOf(s.mode, ['direct', 'remux', 'audio', 'transcode'] as const),
    network: oneOf(s.network, ['local', 'tailnet', 'remote'] as const),
    from: str(s.from),
    to: str(s.to),
    days: positive(s.days),
    completed: oneOf(s.completed, ['true', 'false'] as const),
    movie: positive(s.movie),
    show: positive(s.show),
    episode: positive(s.episode),
    fold: s.fold === false || s.fold === 'false' ? false : undefined,
  }
}

/** One person's of a list everyone's can be in: what came from Plex, and Downloads. */
export type PersonSearch = { user?: number }

export function validatePersonSearch(s: Record<string, unknown>): PersonSearch {
  return { user: positive(s.user) }
}

/** Stats' choices in the address; time watched is the default measure, so by names plays only. */
export type StatsSearch = { days?: number; by?: 'plays'; user?: number }

export function validateStatsSearch(s: Record<string, unknown>): StatsSearch {
  const days = Number(s.days)
  return {
    days: [7, 30, 90, 365, 0].includes(days) && s.days !== undefined && s.days !== '' ? days : undefined,
    by: s.by === 'plays' ? 'plays' : undefined,
    user: positive(s.user),
  }
}

