import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import { settingsQuery } from './settings'
import type { FeaturesSeen } from '../lib/featuresSeen'

// What Setup & features reads and writes of its own: what an admin has seen
// (kept with their account) and the basics put away with Not now (kept for
// the server, so every admin and browser agrees). Every field is optional in
// its reply: an older server has none of them, and the page then marks
// nothing New and keeps Not now as it was.

/** The signed-in admin's own record, with what they have seen of Setup & features. */
export const featuresSeenQuery = queryOptions({
  queryKey: ['me', 'features-seen'],
  queryFn: async () => {
    const me = unwrap(await api.GET('/api/auth/me')) as { featuresSeen?: FeaturesSeen }
    return me.featuresSeen ?? null
  },
})

type SeenPost = (path: '/api/auth/me/features-seen', init: { body: { page?: true; strip?: true } }) => Promise<{ data?: undefined; error?: unknown; response: Response }>

/** Records that this admin has seen the page, or dismissed a strip: the server writes its own version. */
export async function markFeaturesSeen(which: { page?: true; strip?: true }) {
  const post = (api.POST as unknown as SeenPost).bind(api)
  unwrap(await post('/api/auth/me/features-seen', { body: which }))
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
export function putAwayOf(settings: unknown): string[] | null {
  const ids = (settings as { setupPutAway?: string[] } | undefined)?.setupPutAway
  return Array.isArray(ids) ? ids : null
}

type PutAwayChange = { setupPutAway: { add?: string[]; remove?: string[] } }
type SettingsPut = (path: '/api/settings', init: { body: PutAwayChange }) => Promise<{ data?: unknown; error?: unknown; response: Response }>

/** Puts basics away, or brings them back, for every admin: only what changes is sent, so two admins never undo each other. */
export function usePutAway() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (change: { add?: string[]; remove?: string[] }) => {
      const put = (api.PUT as unknown as SettingsPut).bind(api)
      return unwrap(await put('/api/settings', { body: { setupPutAway: change } }))
    },
    onSuccess: (settings) => {
      if (settings) qc.setQueryData(settingsQuery.queryKey, settings as never)
      void qc.invalidateQueries({ queryKey: settingsQuery.queryKey })
    },
  })
}

/** The running version's release notes, in Markdown, from the update status; null on a build that isn't a release or a server without them. */
export function currentNotesOf(status: unknown): string | null {
  const notes = (status as { currentNotes?: unknown } | undefined)?.currentNotes
  return typeof notes === 'string' && notes.trim() ? notes : null
}
