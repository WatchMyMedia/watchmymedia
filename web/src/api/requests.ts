import { keepPreviousData, queryOptions, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import type { SeasonEpisodes, SonarrAction } from '../lib/bulk'
import { fewAtATime } from '../lib/fewAtATime'
import { api, unwrap } from './client'
import type { components } from './schema'

export type MediaRequest = components['schemas']['MediaRequest']
export type RequestState = components['schemas']['RequestState']
export type Requestable = components['schemas']['Requestable']
export type Problem = components['schemas']['Problem']
export type QueueDownload = components['schemas']['QueueDownload']
export type RequestOptions = components['schemas']['RequestOptions']

/** What the signed-in user may request, report and manage. */
export const requestOptionsQuery = queryOptions({
  queryKey: ['requests', 'options'],
  queryFn: async () => unwrap(await api.GET('/api/requests/options')),
  staleTime: 60_000,
})

/** TMDB's movies and shows for a search, with where each stands. */
export const requestableSearchQuery = (q: string) =>
  queryOptions({
    queryKey: ['requests', 'search', q],
    queryFn: async () => unwrap(await api.GET('/api/requests/search', { params: { query: { q } } })),
    enabled: q.length > 0,
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  })

/** One movie or show to request, with a show's seasons. */
export const requestableQuery = (mediaType: 'movie' | 'tv', tmdbId: number) =>
  queryOptions({
    queryKey: ['requests', 'lookup', mediaType, tmdbId],
    queryFn: async () => unwrap(await api.GET('/api/requests/lookup', { params: { query: { mediaType, tmdbId } } })),
  })

export const myRequestsQuery = queryOptions({
  queryKey: ['requests', 'mine'],
  queryFn: async () => unwrap(await api.GET('/api/requests/mine')),
})

export const inboxQuery = queryOptions({
  queryKey: ['requests', 'inbox'],
  queryFn: async () => unwrap(await api.GET('/api/requests/inbox')),
})

export const requestSettingsQuery = queryOptions({
  queryKey: ['requests', 'settings'],
  queryFn: async () => unwrap(await api.GET('/api/requests/settings')),
})

/** Anything showing requests or missing episodes is stale after a change. */
function invalidateRequests(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ['requests'] })
  void qc.invalidateQueries({ queryKey: ['show'] })
  void qc.invalidateQueries({ queryKey: ['movie'] })
  // A collection's films the library lacks carry their request state.
  void qc.invalidateQueries({ queryKey: ['collection'] })
}

function useInvalidateRequests() {
  const qc = useQueryClient()
  return () => invalidateRequests(qc)
}

export function useCreateRequest() {
  const inv = useInvalidateRequests()
  return useMutation({
    mutationFn: async (body: { mediaType: 'movie' | 'tv'; tmdbId: number; seasons?: number[] }) => unwrap(await api.POST('/api/requests', { body })),
    onSuccess: inv,
  })
}

export function useCancelRequest() {
  const inv = useInvalidateRequests()
  return useMutation({
    mutationFn: async (id: number) => unwrap(await api.DELETE('/api/requests/{id}', { params: { path: { id } } })),
    onSuccess: inv,
  })
}

export function useDecideRequest() {
  const inv = useInvalidateRequests()
  return useMutation({
    mutationFn: async ({ id, approve, note }: { id: number; approve: boolean; note?: string }) =>
      unwrap(await api.POST('/api/requests/{id}/decision', { params: { path: { id } }, body: { approve, note } })),
    onSuccess: inv,
  })
}

export function useUpdateRequestSettings() {
  const inv = useInvalidateRequests()
  return useMutation({
    mutationFn: async (approval: 'admins' | 'everyone') => unwrap(await api.PATCH('/api/requests/settings', { body: { approval } })),
    onSuccess: inv,
  })
}

export function useReportProblem() {
  const inv = useInvalidateRequests()
  return useMutation({
    mutationFn: async (body: { itemType: 'movie' | 'episode'; itemId: number; fileId?: number; kind: Problem['kind']; note?: string }) =>
      unwrap(await api.POST('/api/problems', { body })),
    onSuccess: inv,
  })
}

export function useResolveProblem() {
  const inv = useInvalidateRequests()
  return useMutation({
    mutationFn: async (id: number) => unwrap(await api.POST('/api/problems/{id}/resolve', { params: { path: { id } } })),
    onSuccess: inv,
  })
}

const searchMissing = async (showId: number, body: { season: number; episodes?: number[] }) => unwrap(await api.POST('/api/shows/{id}/search', { params: { path: { id: showId } }, body }))

const monitorEpisodes = async (showId: number, body: { season: number; episodes?: number[]; monitored: boolean }) =>
  unwrap(await api.POST('/api/shows/{id}/monitor', { params: { path: { id: showId } }, body }))

/** Admins: have Sonarr search for a season's (or some episodes') files now. */
export function useSearchMissing(showId: number) {
  const inv = useInvalidateRequests()
  return useMutation({ mutationFn: (body: { season: number; episodes?: number[] }) => searchMissing(showId, body), onSuccess: inv })
}

/** Admins: monitor or unmonitor a season (or some episodes) in Sonarr. */
export function useMonitorEpisodes(showId: number) {
  const inv = useInvalidateRequests()
  return useMutation({ mutationFn: (body: { season: number; episodes?: number[]; monitored: boolean }) => monitorEpisodes(showId, body), onSuccess: inv })
}

/**
 * Admins: Search now, Monitor or Unmonitor for episodes of several seasons,
 * one call a season and one after another. Stops at the first refused: which
 * seasons went ahead, and why the rest didn't.
 */
export async function askSonarr(qc: QueryClient, showId: number, action: SonarrAction, seasons: readonly SeasonEpisodes[]) {
  const r = await fewAtATime(seasons, 1, (s) => (action === 'search' ? searchMissing(showId, s) : monitorEpisodes(showId, { ...s, monitored: action === 'monitor' })))
  if (r.done.length) invalidateRequests(qc)
  return r
}
