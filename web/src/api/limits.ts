import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import { fewAtATime } from '../lib/fewAtATime'
import type { TitleViewer, UserLimits } from '../lib/limits'

// What each person can watch: an admin's reads, dry runs and saves of a
// person's limits, and who can watch one title. Saving, removing and a title
// by name ask for the password away from home (callers wrap them in
// withConfirm); reading and checking never do.

/** A person's limits (absent for none), every folder with whether they can watch from it, and counts. */
export const userLimitsQuery = (id: number) =>
  queryOptions({
    queryKey: ['users', id, 'limits'],
    queryFn: async () => unwrap(await api.GET('/api/users/{id}/limits', { params: { path: { id } } })),
  })

/**
 * A dry run of limits that aren't saved: counts after each part, each band
 * and quality, the lists at the line and what saving would stop. Keyed by the
 * limits, so each choice asks once; id 0 for a person not added yet.
 */
export const limitsCheckQuery = (id: number, body: UserLimits) =>
  queryOptions({
    queryKey: ['users', id, 'limits', 'check', body],
    queryFn: async () => unwrap(await api.POST('/api/users/{id}/limits/check', { params: { path: { id } }, body })),
    staleTime: 30_000,
  })

export async function saveUserLimits(id: number, body: UserLimits) {
  return unwrap(await api.PUT('/api/users/{id}/limits', { params: { path: { id } }, body }))
}

export async function removeUserLimits(id: number) {
  return unwrap(await api.DELETE('/api/users/{id}/limits', { params: { path: { id } } }))
}

export async function setUserLimitTitle(id: number, title: { type: 'movie' | 'show'; tmdbId: number }, rule: 'allow' | 'hide' | 'clear') {
  // Only these three: the server refuses fields it doesn't know.
  return unwrap(await api.PUT('/api/users/{id}/limits/titles', { params: { path: { id } }, body: { type: title.type, tmdbId: title.tmdbId, rule } }))
}

/** The same rule for several titles, saved together: all of them or none. */
export async function setUserLimitTitles(id: number, titles: readonly { kind: 'movie' | 'show'; tmdbId: number }[], rule: 'allow' | 'hide' | 'clear') {
  return unwrap(await api.PUT('/api/users/{id}/limits/titles/bulk', { params: { path: { id } }, body: { titles: titles.map((t) => ({ type: t.kind, tmdbId: t.tmdbId, rule })) } }))
}

const titleViewers = async (kind: 'movie' | 'show', id: number, signal?: AbortSignal) =>
  kind === 'movie'
    ? unwrap(await api.GET('/api/movies/{id}/viewers', { params: { path: { id } }, signal }))
    : unwrap(await api.GET('/api/shows/{id}/viewers', { params: { path: { id } }, signal }))

/** Everyone on the server, whether they can watch a movie or show, and why. */
export const titleViewersQuery = (kind: 'movie' | 'show', id: number) =>
  queryOptions({ queryKey: ['viewers', kind, id], queryFn: () => titleViewers(kind, id) })

/** How many titles' viewers are read at a time: the server works each out from the whole library. */
const VIEWERS_AT_ONCE = 3

/**
 * Who can watch each of several titles, in the titles' order. The server
 * answers for one title at a time; `onRead` hears how many it has answered.
 */
export async function severalViewers(titles: readonly { kind: 'movie' | 'show'; id: number }[], { signal, onRead }: { signal?: AbortSignal; onRead?: (n: number) => void } = {}): Promise<TitleViewer[][]> {
  const read = new Map<(typeof titles)[number], TitleViewer[]>()
  const { error } = await fewAtATime(titles, VIEWERS_AT_ONCE, async (t) => {
    read.set(t, (await titleViewers(t.kind, t.id, signal)).items)
    onRead?.(read.size)
  })
  if (error) throw error
  return titles.map((t) => read.get(t) ?? [])
}

/**
 * severalViewers when a dialog opens. A save doesn't read them all again
 * (the dialog works out what it changed), so this isn't one of ['viewers'],
 * which a save refreshes, and nothing of it is kept once the dialog closes.
 */
export const severalViewersQuery = (titles: readonly { kind: 'movie' | 'show'; id: number }[], onRead?: (n: number) => void) =>
  queryOptions({
    queryKey: ['viewers-of-several', titles.map((t) => `${t.kind}-${t.id}`)],
    queryFn: ({ signal }) => severalViewers(titles, { signal, onRead }),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })

/** After a save: the person's limits, the Users list and who can watch each title read again. */
export function invalidateLimits(qc: QueryClient, id: number) {
  void qc.invalidateQueries({ queryKey: ['users'] })
  void qc.invalidateQueries({ queryKey: ['users', id, 'limits'] })
  void qc.invalidateQueries({ queryKey: ['viewers'] })
}
