import { queryOptions, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { ApiError, api, unwrap } from './client'
import type { components } from './schema'
import { authScope } from '../lib/authScope'

// Sending watched marks made here to the Plex server: who sends, what was
// sent, the check of what earlier marks would go, and each person's own
// switch. Polling is what the pages trust; plex.sending.changed only makes a
// change show sooner.

export type PlexSending = components['schemas']['PlexSending']
export type PlexSendingPerson = components['schemas']['PlexSendingPerson']
export type PlexSendCounts = components['schemas']['PlexSendCounts']
export type PlexSendExample = components['schemas']['PlexSendExample']
export type PlexSendCheck = components['schemas']['PlexSendCheck']
export type PlexSendCheckPerson = components['schemas']['PlexSendCheckPerson']
export type PlexSendCheckCounts = components['schemas']['PlexSendCheckCounts']
export type PlexSendCheckExample = components['schemas']['PlexSendCheckExample']
export type MyPlexSending = components['schemas']['MyPlexSending']

const myKey = () => ['plex', 'my-sending', authScope()] as const

/** Who sends and what was sent, on the admin's Plex page and in its flow. */
export const plexSendingQuery = (id: number) =>
  queryOptions({
    queryKey: ['plex', id, 'sending'],
    queryFn: async ({ signal }) => unwrap(await api.GET('/api/integrations/plex/connections/{id}/sending', { params: { path: { id } }, signal })),
    // A mark waits about two minutes before it goes: poll sooner while any wait.
    refetchInterval: (query) => ((query.state.data?.waiting ?? 0) > 0 ? 15_000 : 30_000),
  })

/** A check of what earlier marks would be sent, followed while it reads Plex. */
export const plexSendCheckQuery = (id: number, checkId: string) =>
  queryOptions({
    queryKey: ['plex', id, 'send-check', checkId],
    queryFn: async ({ signal }) => unwrap(await api.GET('/api/integrations/plex/connections/{id}/send-checks/{checkId}', { params: { path: { id, checkId } }, signal })),
    enabled: !!checkId,
    staleTime: 0,
    refetchInterval: (query) => (!query.state.error && query.state.data?.status === 'running' ? 1_000 : false),
    retry: false,
  })

/**
 * The signed-in person's own switch and what was sent for them. A server
 * without sending answers 404; that is the same as nothing to show.
 */
export const myPlexSendingQuery = () => queryOptions({
  queryKey: myKey(),
  queryFn: async ({ signal }): Promise<MyPlexSending | null> => {
    try {
      return unwrap(await api.GET('/api/me/plex-sending', { signal }))
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) return null
      throw error
    }
  },
  // Queuing a mark sends no event, so a waiting count only moves by polling.
  refetchInterval: (query) => (!query.state.data?.available ? false : query.state.data.waiting > 0 ? 15_000 : 30_000),
})

/** What a plex.sending.changed refetches: the admin's view and the person's own. */
export function invalidatePlexSending(qc: QueryClient) {
  void qc.invalidateQueries({
    predicate: ({ queryKey }) => queryKey[0] === 'plex' && (queryKey[2] === 'sending' || queryKey[1] === 'my-sending'),
  })
}

export function useSavePlexSending(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: components['schemas']['PlexSendingUpdate']) =>
      unwrap(await api.PUT('/api/integrations/plex/connections/{id}/sending', { params: { path: { id } }, body })),
    onSuccess: (sending) => {
      qc.setQueryData(plexSendingQuery(id).queryKey, sending)
      invalidatePlexSending(qc)
    },
  })
}

/** Send again: marks that couldn't be sent, for these people or everyone. */
export function useRetryPlexSending(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (userIds: number[]) =>
      unwrap(await api.POST('/api/integrations/plex/connections/{id}/sending/retry', { params: { path: { id } }, body: { userIds } })),
    onSuccess: () => invalidatePlexSending(qc),
  })
}

export function useStartPlexSendCheck(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (userIds: number[]) =>
      unwrap(await api.POST('/api/integrations/plex/connections/{id}/send-checks', { params: { path: { id } }, body: { userIds } })),
    onSuccess: (check) => qc.setQueryData(plexSendCheckQuery(id, check.id).queryKey, check),
  })
}

/** Queue what a complete check found. The check is used once. */
export function useSendPlexSendCheck(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (checkId: string) =>
      unwrap(await api.POST('/api/integrations/plex/connections/{id}/send-checks/{checkId}/send', { params: { path: { id, checkId } } })),
    onSuccess: () => invalidatePlexSending(qc),
  })
}

export function useSaveMyPlexSending() {
  const qc = useQueryClient()
  return useMutation({
    onMutate: () => authScope(),
    mutationFn: async (on: boolean) => unwrap(await api.PUT('/api/me/plex-sending', { body: { on } })),
    onSuccess: (mine, _on, scope) => {
      if (scope !== authScope()) return
      qc.setQueryData(myKey(), mine)
      invalidatePlexSending(qc)
    },
  })
}
