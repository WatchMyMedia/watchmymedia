import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import { settingsQuery } from './settings'
import type { components } from './schema'

// What Setup & features reads and writes of its own: what an admin has seen
// (kept with their account) and the basics put away with Not now (kept for
// the server, so every admin and browser agrees). Every field is optional in
// its reply, so the page decides by whether it is there.

type Settings = components['schemas']['Settings']
type UpdateStatus = components['schemas']['UpdateStatus']

/** The signed-in admin's own record of what they have seen of Setup & features; null for a member. */
export const featuresSeenQuery = queryOptions({
  queryKey: ['me', 'features-seen'],
  queryFn: async () => unwrap(await api.GET('/api/auth/me')).featuresSeen ?? null,
})

/** Records that this admin has seen the page, or dismissed a strip: the server writes its own version. */
export async function markFeaturesSeen(which: { page?: true; strip?: true }) {
  unwrap(await api.POST('/api/auth/me/features-seen', { body: which }))
}

/** Records what was seen, and reads it again: the tab's mark and Home's strip follow. */
export function useMarkFeaturesSeen() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: markFeaturesSeen,
    onSettled: () => qc.invalidateQueries({ queryKey: featuresSeenQuery.queryKey }),
  })
}

/** The basics and Live TV guide tasks put away, from the settings the page already reads. Null on a server without them. */
export function putAwayOf(settings: Pick<Settings, 'setupPutAway'> | undefined): string[] | null {
  return settings?.setupPutAway ?? null
}

/** Puts basics away, or brings them back, for every admin: only what changes is sent, so two admins never undo each other. */
export function usePutAway() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (change: { add?: string[]; remove?: string[] }) => unwrap(await api.PUT('/api/settings', { body: { setupPutAway: change } })),
    onSuccess: (settings) => {
      qc.setQueryData(settingsQuery.queryKey, settings)
      void qc.invalidateQueries({ queryKey: settingsQuery.queryKey })
    },
  })
}

/** The running version's release notes, in Markdown; null on a build that isn't a release. */
export function currentNotesOf(status: Pick<UpdateStatus, 'currentNotes'> | undefined): string | null {
  const notes = status?.currentNotes
  return notes?.trim() ? notes : null
}
