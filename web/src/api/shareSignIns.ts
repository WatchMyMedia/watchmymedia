import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import { withConfirm } from './withConfirm'

/**
 * The NAS and computers a server running as a Windows service signs in to,
 * for Settings › Libraries' Network sign-ins; `service` is false, with none,
 * on any other server. Under ['libraries'], so a scan that finds a share it
 * can't read, or reads one again, refreshes each sign-in's problem.
 */
export const shareSignInsQuery = queryOptions({
  queryKey: ['libraries', 'share-sign-ins'],
  queryFn: async () => unwrap(await api.GET('/api/settings/share-sign-ins')),
})

/**
 * Tries a user and password on the share a path names, and keeps them for
 * every share on that computer when it takes them. A computer that refuses
 * them is a reply with `ok: false`, not an error. Away from home it asks for
 * the password first. The libraries on that computer are scanned again.
 */
export function useSaveShareSignIn() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { path: string; user: string; password: string }) =>
      withConfirm(async () => unwrap(await api.PUT('/api/settings/share-sign-ins', { body })), 'sign in to a network share'),
    onSuccess: (result) => { if (result.ok) void qc.invalidateQueries({ queryKey: ['libraries'] }) },
  })
}

/** Forgets a computer's sign-in: its folders can't be read until it has one again, and their titles stay. */
export function useRemoveShareSignIn() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (host: string) =>
      withConfirm(async () => unwrap(await api.DELETE('/api/settings/share-sign-ins/{host}', { params: { path: { host } } })), 'remove this network sign-in'),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['libraries'] }),
  })
}
