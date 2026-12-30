import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useAuth } from '../authContext'
import type { FeaturesSeen } from '../lib/featuresSeen'
import { api, unwrap } from './client'
import { settingsQuery } from './settings'
import type { components } from './schema'

// What Setup & features reads and writes of its own: what an admin has seen
// (kept with their account) and the basics put away with Not now (kept for
// the server, so every admin and browser agrees). Every field is optional in
// its reply, so the page decides by whether it is there.

type Settings = components['schemas']['Settings']
type UpdateStatus = components['schemas']['UpdateStatus']

/**
 * The signed-in admin's own record of what they have seen of Setup &
 * features, as the auth status the app already holds gives it, so nothing
 * asks the server again for it; null for a member and on a server without it.
 */
export function useFeaturesSeen(): FeaturesSeen | null {
  const { user } = useAuth()
  return (user?.isAdmin && (user.featuresSeen as FeaturesSeen | undefined)) || null
}

/** What can be recorded as seen: the page, Home's note of new features, Home's setup strip. */
export type SeenPart = { page?: true; strip?: true; setupStrip?: true }

/**
 * Records that this admin has seen the page, or dismissed a strip: the
 * server writes its own version. `keepalive` sends it to outlast a page
 * that is closing or reloading.
 */
export async function markFeaturesSeen(which: SeenPart, keepalive = false) {
  // setupStrip is newer than the generated body; a server without it ignores it.
  unwrap(await api.POST('/api/auth/me/features-seen', { body: which as { page?: boolean; strip?: boolean }, keepalive }))
}

/** Records what was seen, then reads the auth status again: the tab's mark and Home's strip follow. */
export function useMarkFeaturesSeen() {
  const { refresh } = useAuth()
  return useMutation({
    mutationFn: (which: SeenPart) => markFeaturesSeen(which),
    onSuccess: () => refresh(),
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
