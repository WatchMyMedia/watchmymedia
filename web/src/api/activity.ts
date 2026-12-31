import { infiniteQueryOptions, keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap } from './client'
import type { components, operations } from './schema'

export type LivePlay = components['schemas']['ActivityLivePlay']
export type LiveActivity = components['schemas']['LiveActivity']
export type HistoryRow = components['schemas']['ActivityHistoryRow']
export type MediaSide = components['schemas']['ActivityMediaInfo']
export type UserSummary = components['schemas']['ActivityUserSummary']
export type PlayAuto = components['schemas']['ActivityPlayAuto']
/** A device in the list of them, or a line that stands for a person's browsers of one kind. */
export type DeviceEntry = components['schemas']['ActivityDeviceEntry']

/** Everything under ['activity'] refetches when a play ends. */
export const liveActivityQuery = queryOptions({
  queryKey: ['activity', 'live'],
  queryFn: async () => unwrap(await api.GET('/api/activity')),
  // Server events say when plays change; positions move on their own, so
  // poll gently too.
  refetchInterval: 15_000,
})

type HistoryQuery = NonNullable<operations['listHistory']['parameters']['query']>

/** Why a viewing was converted, as Stats counts them and History is narrowed by one. */
export type Reason = Exclude<NonNullable<HistoryQuery['reason']>, ''>

/** History filters, as they appear in the URL. */
export type HistoryFilters = {
  q?: string
  user?: number
  device?: number
  /** One address, whole: the viewings any part of which came from it, as who connected from an address counts them. */
  ip?: string
  type?: 'movie' | 'episode' | 'file'
  mode?: 'direct' | 'remux' | 'audio' | 'transcode'
  network?: 'local' | 'tailnet' | 'remote'
  /** Today and the days before it, so many in all, by the server's calendar; as Stats counts the same number. */
  days?: number
  from?: string
  to?: string
  completed?: 'true' | 'false'
  /** Only those that had trouble. */
  trouble?: true
  reason?: Reason
  movie?: number
  show?: number
  episode?: number
  library?: number
  /** Has each day a page touches say all it holds. */
  dayTotals?: true
}

export const historyQuery = (f: HistoryFilters, limit = 50) =>
  infiniteQueryOptions({
    queryKey: ['activity', 'history', f, limit],
    // Typing aborts the previous request (the query key changes and the
    // signal fires); the old rows stay on screen until the new ones arrive.
    queryFn: async ({ pageParam, signal }) =>
      unwrap(
        await api.GET('/api/history', {
          params: { query: { ...f, grouped: true, limit, cursor: pageParam || undefined } },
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

/** Where a list is downloaded as CSV: its route with what the list was asked for, less what wasn't said. */
export function csvAddress(route: string, query: object): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(query)) {
    if (v !== undefined && v !== '') p.set(k, String(v))
  }
  return `${route}?${p}`
}

/** The CSV export URL for the same filters. */
export const historyCSV = (f: HistoryFilters): string => csvAddress('/api/history.csv', { ...f, grouped: true })

export const activityUsersQuery = queryOptions({
  queryKey: ['activity', 'users'],
  queryFn: async () => unwrap(await api.GET('/api/activity/users')),
})

export const activityUserQuery = (id: number) =>
  queryOptions({
    queryKey: ['activity', 'users', id],
    queryFn: async () => unwrap(await api.GET('/api/activity/users/{id}', { params: { path: { id } } })),
  })

/** Every device with a viewing in the history, newest first (admins). */
export const activityDevicesQuery = queryOptions({
  queryKey: ['activity', 'devices'],
  queryFn: async () => unwrap(await api.GET('/api/activity/devices')),
})

export const activityDeviceQuery = (id: number) =>
  queryOptions({
    queryKey: ['activity', 'devices', id],
    queryFn: async () => unwrap(await api.GET('/api/activity/devices/{id}', { params: { path: { id } } })),
  })

/** Who played from an address (admins); 404 when nothing in the history came from it. */
export const activityAddressQuery = (address: string) =>
  queryOptions({
    queryKey: ['activity', 'addresses', address],
    // Null for an address nothing in the history came from: an answer, and not a failure to ask about again.
    queryFn: async () => {
      try {
        return unwrap(await api.GET('/api/activity/addresses/{address}', { params: { path: { address } } }))
      } catch (e) {
        if (e instanceof ApiError && e.status === 404) return null
        throw e
      }
    },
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
      void qc.invalidateQueries({ queryKey: ['activity', 'users'] })
      // Their switch is in this list, so the save ends with it read again.
      return qc.invalidateQueries({ queryKey: ['users'] })
    },
  })
}
