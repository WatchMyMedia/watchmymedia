import type { QueryClient, UseQueryOptions } from '@tanstack/react-query'
import { unwrap } from '../../src/api/client'
import type { components } from '../../src/api/schema'
import { from38 } from './features'
import type { Source } from './peerRegistry'

// The person signed in, as far as what they can watch goes (API level 38).
// An admin may limit it; the app has no screen for that and never says so.
// What is outside the limits is absent from every reply, and `auth/me`
// carries the highest quality they may play, where the quality pickers stop.

export type Me = components['schemas']['User']

/** The current server's `auth/me`; another server's sits under its own 'peer' key. */
export const ME_KEY = ['me'] as const

/**
 * Who is signed in on `source` (the current server, or another one a title
 * plays from, whose account and limits are that server's): null from a
 * server below API level 38, which is asked nothing.
 */
export function meOn(source: Source): UseQueryOptions<Me | null, Error, Me | null, readonly unknown[]> {
  return {
    queryKey: source.peer ? ['peer', source.id, 'me'] : ME_KEY,
    queryFn: async ({ signal }) => {
      // Another server says which level it answers once it has said which server it is.
      if (source.peer) await source.peer.verify(signal)
      if (!from38(source.peer ? source.peer.apiLevel : source.apiLevel)) return null
      return unwrap(await source.api.GET('/api/auth/me', { signal }))
    },
    staleTime: 5 * 60_000,
  }
}

/**
 * What `library.changed` refetches when it names no library (`libraryId`
 * 0): the server sends that to one person when an admin saves their limits,
 * and everything they see may have changed. The shared table
 * (`../src/api/eventInvalidation.ts`) refetches Home, lists and the title
 * pages; a library's grid and rows, its files, a cast member's titles,
 * search, the copies found by TMDB id, Live TV's capabilities (their own
 * switch), whether they may request (not with a rating limit) and their
 * highest quality are this. An `ai.changed` reads auth/me again too, for
 * the AI features it lists (API level 44).
 */
export function invalidateEverythingTheySee(qc: QueryClient, event: string, data: unknown) {
  // A key, a switch or the server's AI changed: which AI features the person has is in auth/me.
  if (event === 'ai.changed') { void qc.invalidateQueries({ queryKey: ME_KEY }); return }
  if (event !== 'library.changed') return
  const id = (data as { libraryId?: unknown } | null)?.libraryId
  if (typeof id === 'number' && id > 0) return
  for (const queryKey of [['items'], ['rows'], ['files'], ['person'], ['search'], ['copies'], ['live-tv', 'capabilities'], ['requests', 'options'], ME_KEY]) {
    void qc.invalidateQueries({ queryKey })
  }
}
