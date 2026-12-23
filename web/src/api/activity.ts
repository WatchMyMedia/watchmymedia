import { infiniteQueryOptions, keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type LivePlay = components['schemas']['ActivityLivePlay']
export type LiveActivity = components['schemas']['LiveActivity']
export type HistoryRow = components['schemas']['ActivityHistoryRow']
export type PlayItem = components['schemas']['ActivityItem']
export type MediaSide = components['schemas']['ActivityMediaInfo']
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
