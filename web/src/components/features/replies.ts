import { useQueries } from '@tanstack/react-query'
import { healthQuery, liveTVGuideSettingsQuery, liveTVSettingsQuery, mediaListsQuery, serverQuery, usersQuery } from '../../api/queries'
import { settingsQuery } from '../../api/settings'
import { libraryFoldersQuery } from '../../api/libraryAdmin'
import { integrationQuery, integrationsQuery } from '../../api/integrations'
import { ratingSourcesQuery } from '../../api/ratings'
import { serverAIQuery } from '../../api/ai'
import { plexConnectionsQuery, plexRunsQuery } from '../../api/plex'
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
} as const satisfies Record<Exclude<ReplyName, Follows>, unknown>

// Replies asked for once another is in, by the options their own pages use:
// each Radarr and Sonarr connection's, and the first Plex connection's imports.
type Follows = 'integrationDetails' | 'plexRuns'

export const REPLY_NAMES = [...Object.keys(QUERIES), 'integrationDetails', 'plexRuns'] as ReplyName[]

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

/**
 * Asks for every reply the entries read, side by side; one that fails leaves
 * the others as they are. `from` reads a reply through other options with
 * the same answer, as Home reads the libraries without their folders' counts.
 */
export function useReplies(entries: readonly Feature[], enabled = true, from: Partial<Pick<typeof QUERIES, 'libraries'>> = {}): ReplyState {
  const wanted = new Set(entries.flatMap((e) => e.reads))
  if (wanted.has('integrationDetails')) wanted.add('integrations')
  if (wanted.has('plexRuns')) wanted.add('plex')
  const names = (Object.keys(QUERIES) as (keyof typeof QUERIES)[]).filter((n) => wanted.has(n))
  const options = { ...QUERIES, ...from }
  const results = useQueries({ queries: names.map((n) => ({ ...(options[n] as typeof settingsQuery), enabled })) })
  const data: Partial<Replies> = {}
  const waiting = new Set<ReplyName>()
  const failed = new Set<ReplyName>()
  names.forEach((n, i) => {
    const q = results[i]
    if (q.data !== undefined) (data as Record<string, unknown>)[n] = q.data
    else if (q.isError) failed.add(n)
    else waiting.add(n)
  })

  // Each connection's own reply: one that can't be read leaves its checklist as Integrations does, unknown.
  const arrs = wanted.has('integrationDetails') ? (data.integrations?.items ?? []).filter((c) => c.kind !== 'seerr') : []
  const details = useQueries({ queries: arrs.map((c) => ({ ...integrationQuery(c.id), enabled })) })
  if (wanted.has('integrationDetails')) {
    if (failed.has('integrations')) failed.add('integrationDetails')
    else if (!data.integrations || details.some((q) => q.isPending)) waiting.add('integrationDetails')
    else data.integrationDetails = Object.fromEntries(arrs.map((c, i) => [c.id, details[i].data]))
  }
  const plex = wanted.has('plexRuns') ? data.plex?.items[0] : undefined
  const runs = useQueries({ queries: (plex ? [plex.id] : []).map((id) => ({ ...plexRunsQuery(id), enabled })) })
  if (wanted.has('plexRuns')) {
    if (failed.has('plex') || runs[0]?.isError) failed.add('plexRuns')
    else if (!data.plex || runs[0]?.isPending) waiting.add('plexRuns')
    else data.plexRuns = runs[0]?.data ?? null
  }

  const retry = (which: readonly ReplyName[]) => {
    for (const n of which) {
      const i = names.indexOf(n as keyof typeof QUERIES)
      if (i >= 0) void results[i].refetch()
      if (n === 'integrationDetails') for (const q of details) if (q.isError) void q.refetch()
      if (n === 'plexRuns') void runs[0]?.refetch()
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
