import { useQueries } from '@tanstack/react-query'
import { healthQuery, liveTVGuideSettingsQuery, liveTVSettingsQuery, mediaListsQuery, serverQuery, usersQuery } from '../../api/queries'
import { settingsQuery } from '../../api/settings'
import { libraryFoldersQuery } from '../../api/libraryAdmin'
import { integrationsQuery } from '../../api/integrations'
import { ratingSourcesQuery } from '../../api/ratings'
import { serverAIQuery } from '../../api/ai'
import { plexConnectionsQuery } from '../../api/plex'
import { workersHubQuery } from '../../api/workers'
import type { Feature, ReplyName, Replies } from '../../lib/features'

// The replies Setup & features reads, each by the query options its own
// Settings page uses, so the page and the tab share one cache and one answer.

const QUERIES = {
  settings: settingsQuery,
  libraries: libraryFoldersQuery,
  liveTV: liveTVSettingsQuery,
  liveTVGuide: liveTVGuideSettingsQuery,
  integrations: integrationsQuery,
  lists: mediaListsQuery,
  ratings: ratingSourcesQuery,
  serverAI: serverAIQuery,
  plex: plexConnectionsQuery,
  users: usersQuery,
  workers: workersHubQuery,
  server: serverQuery,
} as const satisfies Record<ReplyName, unknown>

export const REPLY_NAMES = Object.keys(QUERIES) as ReplyName[]

export type ReplyState = {
  /** What has come in so far. */
  data: Partial<Replies>
  /** Still on the way. */
  waiting: ReadonlySet<ReplyName>
  /** Failed, with no answer to show. */
  failed: ReadonlySet<ReplyName>
  /** Asks again for these. */
  retry: (names: readonly ReplyName[]) => void
}

/** Asks for every reply the entries read, side by side; one that fails leaves the others as they are. */
export function useReplies(entries: readonly Feature[], enabled = true): ReplyState {
  const names = REPLY_NAMES.filter((n) => entries.some((e) => e.reads.includes(n)))
  const results = useQueries({ queries: names.map((n) => ({ ...(QUERIES[n] as typeof settingsQuery), enabled })) })
  const data: Partial<Replies> = {}
  const waiting = new Set<ReplyName>()
  const failed = new Set<ReplyName>()
  names.forEach((n, i) => {
    const q = results[i]
    if (q.data !== undefined) (data as Record<string, unknown>)[n] = q.data
    else if (q.isError) failed.add(n)
    else waiting.add(n)
  })
  const retry = (which: readonly ReplyName[]) => {
    for (const n of which) {
      const i = names.indexOf(n)
      if (i >= 0) void results[i].refetch()
    }
  }
  return { data, waiting, failed, retry }
}

/** How one entry stands: still waiting, couldn't be checked, or its state. */
export type EntryView =
  | { kind: 'waiting' }
  | { kind: 'failed'; retry: () => void }
  | { kind: 'state'; state: ReturnType<Feature['state']> }

export function entryView(entry: Feature, r: ReplyState, now: number, me?: number): EntryView {
  const failed = entry.reads.filter((n) => r.failed.has(n))
  if (failed.length) return { kind: 'failed', retry: () => r.retry(failed) }
  if (entry.reads.some((n) => r.waiting.has(n) || r.data[n] === undefined)) return { kind: 'waiting' }
  try {
    return { kind: 'state', state: entry.state(r.data, { now, me, platform: r.data.server?.platform }) }
  } catch {
    return { kind: 'failed', retry: () => r.retry(entry.reads) }
  }
}

export { healthQuery }
