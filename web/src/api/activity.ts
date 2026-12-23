import { infiniteQueryOptions, keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type LivePlay = components['schemas']['ActivityLivePlay']
export type LiveActivity = components['schemas']['LiveActivity']
export type HistoryRow = components['schemas']['ActivityHistoryRow']
export type PlayItem = components['schemas']['ActivityItem']
export type MediaSide = components['schemas']['ActivityMediaInfo']
export type StatItem = components['schemas']['ActivityStatItem']
export type Cards = components['schemas']['ActivityCards']
export type Series = components['schemas']['ActivitySeries']
export type Heatmap = components['schemas']['ActivityHeatmap']
export type UserSummary = components['schemas']['ActivityUserSummary']
export type PlayAuto = components['schemas']['ActivityPlayAuto']

/** Everything under ['activity'] refetches when a play ends. */
export const liveActivityQuery = queryOptions({
  queryKey: ['activity', 'live'],
  queryFn: async () => unwrap(await api.GET('/api/activity')),
  // Server events say when plays change; positions move on their own, so
  // poll gently too.
  refetchInterval: 15_000,
})

/** History filters, as they appear in the URL. */
export type HistoryFilters = {
  q?: string
  user?: number
  device?: number
  type?: 'movie' | 'episode' | 'file'
  mode?: 'direct' | 'remux' | 'audio' | 'transcode'
  network?: 'local' | 'tailnet' | 'remote'
  from?: string
  to?: string
  completed?: 'true' | 'false'
  movie?: number
  show?: number
  episode?: number
  grouped?: boolean
}

export const historyQuery = (f: HistoryFilters, limit = 50) =>
  infiniteQueryOptions({
    queryKey: ['activity', 'history', f, limit],
    // Typing aborts the previous request (the query key changes and the
    // signal fires); the old rows stay on screen until the new ones arrive.
    queryFn: async ({ pageParam, signal }) =>
      unwrap(
        await api.GET('/api/history', {
          params: { query: { ...f, grouped: f.grouped ?? true, limit, cursor: pageParam || undefined } },
          signal,
        }),
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
  })

export const historyGroupQuery = (groupId: number) =>
  queryOptions({
    queryKey: ['activity', 'group', groupId],
    queryFn: async () => unwrap(await api.GET('/api/history/{groupId}', { params: { path: { groupId } } })),
  })

/** The CSV export URL for the same filters. */
export function historyCSV(f: HistoryFilters): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries({ ...f, grouped: f.grouped ?? true })) {
    if (v !== undefined && v !== '') p.set(k, String(v))
  }
  return `/api/history.csv?${p}`
}

export type StatsParams = { days: number; by: 'plays' | 'time'; user?: number; library?: number }

/** The statistics cards; conversions adds why plays were converted (API level 34), which only Stats shows. */
export const cardsQuery = (p: StatsParams & { conversions?: boolean }) =>
  queryOptions({
    queryKey: ['activity', 'cards', p],
    queryFn: async () => unwrap(await api.GET('/api/stats/cards', { params: { query: p } })),
    placeholderData: keepPreviousData,
  })

export const seriesQuery = (p: StatsParams & { split: 'type' | 'mode' | 'user' | 'network'; bucket: 'day' | 'month' }) =>
  queryOptions({
    queryKey: ['activity', 'series', p],
    queryFn: async () => unwrap(await api.GET('/api/stats/series', { params: { query: { days: p.days, by: p.by, split: p.split, bucket: p.bucket, user: p.user } } })),
    placeholderData: keepPreviousData,
  })

export const heatmapQuery = (p: { days: number; by: 'plays' | 'time'; user?: number }) =>
  queryOptions({
    queryKey: ['activity', 'heatmap', p],
    queryFn: async () => unwrap(await api.GET('/api/stats/heatmap', { params: { query: p } })),
    placeholderData: keepPreviousData,
  })

export const activityUsersQuery = queryOptions({
  queryKey: ['activity', 'users'],
  queryFn: async () => unwrap(await api.GET('/api/activity/users')),
})

export const activityUserQuery = (id: number) =>
  queryOptions({
    queryKey: ['activity', 'users', id],
    queryFn: async () => unwrap(await api.GET('/api/activity/users/{id}', { params: { path: { id } } })),
  })

export function useStopPlay() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ playId, message }: { playId: string; message: string }) =>
      unwrap(await api.POST('/api/activity/{playId}/stop', { params: { path: { playId } }, body: { message } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['activity'] }),
  })
}

export function useDeleteHistory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (groups: number[]) => unwrap(await api.DELETE('/api/history', { body: { groups } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['activity'] }),
  })
}

export function useSetRecordHistory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, on }: { id: number; on: boolean }) => unwrap(await api.PATCH('/api/users/{id}', { params: { path: { id } }, body: { recordHistory: on } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['users'] })
      void qc.invalidateQueries({ queryKey: ['activity', 'users'] })
    },
  })
}

/** What a title's page is found by: a viewing's, a play's or a download's. */
type Linked = Pick<PlayItem, 'movieId' | 'showId' | 'episodeId' | 'seasonNumber'> & { type: string }

/** Where an item's page is, if it has one: a movie's, or an episode's show. */
export function itemLink(it: Linked): { to: '/movies/$movieId'; params: { movieId: string } } | { to: '/shows/$showId'; params: { showId: string } } | null {
  if (it.movieId) return { to: '/movies/$movieId', params: { movieId: String(it.movieId) } }
  if (it.showId) return { to: '/shows/$showId', params: { showId: String(it.showId) } }
  return null
}

/** An episode's own page, for its "S01E02 · Title" line. */
export function episodeLink(it: Linked) {
  if (it.type !== 'episode' || !it.showId || it.seasonNumber == null || !it.episodeId) return null
  return {
    to: '/shows/$showId/seasons/$number/episodes/$episodeId' as const,
    params: { showId: String(it.showId), number: String(it.seasonNumber), episodeId: String(it.episodeId) },
  }
}
