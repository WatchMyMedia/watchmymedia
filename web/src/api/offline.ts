import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { fewAtATime } from '../lib/fewAtATime'
import { api, unwrap } from './client'
import { requestOptionsQuery } from './requests'
import type { components } from './schema'

export type OfflineSettings = components['schemas']['OfflineSettings']

/** Who may download to watch offline, for Settings › Users (admins). */
export const offlineSettingsQuery = queryOptions({
  queryKey: ['offline-settings'],
  queryFn: async () => unwrap(await api.GET('/api/settings/offline')),
})

export function useUpdateOfflineSettings() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (access: OfflineSettings['access']) => unwrap(await api.PUT('/api/settings/offline', { body: { access } })),
    onSuccess: (s) => {
      qc.setQueryData(offlineSettingsQuery.queryKey, s)
      void qc.invalidateQueries({ queryKey: requestOptionsQuery.queryKey })
      void qc.invalidateQueries({ queryKey: ['offline', 'downloads'] })
    },
  })
}

/** How often the downloads list refetches: often while something downloads. */
export const downloadsPoll = (transfers: number) => (transfers > 0 ? 3_000 : 30_000)

/** Everyone's downloads and the transfers now, for Activity › Downloads (admins). */
export const offlineDownloadsQuery = queryOptions({
  queryKey: ['offline', 'downloads', 'all'],
  queryFn: async () => unwrap(await api.GET('/api/offline/downloads', { params: { query: { all: true } } })),
  // Nothing announces a transfer; poll, often while one runs.
  refetchInterval: (q) => downloadsPoll(q.state.data?.transfers.length ?? 0),
})

/**
 * Revoke downloads: their devices delete them at their next sync. Several go a
 * few at a time and stop at the first that fails, so the answer says which were
 * revoked, and why no more were.
 */
export function useRevokeDownloads() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (ids: readonly string[]) => fewAtATime(ids, 3, async (id) => unwrap(await api.DELETE('/api/offline/downloads/{id}', { params: { path: { id }, query: { revoke: true } } }))),
    onSettled: () => void qc.invalidateQueries({ queryKey: ['offline', 'downloads'] }),
  })
}
