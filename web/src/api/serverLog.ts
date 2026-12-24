import { infiniteQueryOptions, keepPreviousData, queryOptions, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { askAgainIn, withNewer, withOlder, type LogTail } from '../lib/logTail'
import type { FoundLines, LogFound, LogPart } from '../lib/logWords'
import { ApiError, api, unwrap } from './client'
import type { operations } from './schema'
import { withConfirm } from './withConfirm'

// The log the server keeps, for admins. Everything under ['log'] is read again
// on log.changed: detailed logging was turned on or off or found something, or
// the key was made or ended. The lines themselves are asked for on a timer.

type Asked = NonNullable<operations['listLogLines']['parameters']['query']>
const askLines = async (query: Asked, signal?: AbortSignal) => unwrap(await api.GET('/api/log/lines', { params: { query }, signal }))

/** Whether detailed logging is on, its key, and what is kept. While it is on, its count of lines and the key's last use move without an event. */
export const logStateQuery = queryOptions({
  queryKey: ['log', 'state'],
  queryFn: async ({ signal }) => unwrap(await api.GET('/api/log/state', { signal })),
  refetchInterval: (q) => (q.state.data?.detailed.on ? 30_000 : false),
})

/** What was found while it is on, or the last time it was: two lists, so neither shows as the other. */
export const logFoundQuery = (on: boolean) =>
  queryOptions({
    queryKey: ['log', 'found', on ? 'now' : 'last'],
    queryFn: async ({ signal }) => unwrap(await api.GET('/api/log/found', { signal })).found,
  })

/** One found thing's lines, newest first; a moment that was marked can have many. */
export const logFoundLinesQuery = (found: number) =>
  infiniteQueryOptions({
    queryKey: ['log', 'lines-of', found],
    queryFn: ({ pageParam, signal }) => askLines({ found, limit: 500, before: pageParam || undefined }, signal),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.more ? last.lines.at(-1)?.id : undefined),
  })

/** Which lines the page follows: one part's or every one, and only what the usual log keeps while detailed logging is off. */
export type LogFilter = { part?: LogPart; usual?: true }

/** The newest lines, then only what is newer than those each time it asks again. */
export const logTailQuery = (f: LogFilter) =>
  queryOptions({
    queryKey: ['log-lines', f],
    queryFn: async ({ client, queryKey, signal }): Promise<LogTail> => {
      const after = client.getQueryData<LogTail>(queryKey)?.lines[0]?.id
      const page = await askLines(after ? { ...f, after, limit: 500 } : f, signal)
      // Older lines may have been put under them meanwhile.
      return withNewer(client.getQueryData<LogTail>(queryKey), page)
    },
    staleTime: 0,
    // Unanswered, it waits as long as it does while nothing comes.
    refetchInterval: (q) => askAgainIn(q.state.data && !q.state.error ? q.state.data.quiet : Infinity),
    placeholderData: keepPreviousData,
    // A line is one object for as long as the page has it: comparing them all again would take longer than drawing the new ones.
    structuralSharing: false,
  })

/** Puts the lines before the oldest one there under it. */
export function useOlderLines(f: LogFilter) {
  const qc = useQueryClient()
  const { queryKey } = logTailQuery(f)
  return useMutation({
    mutationFn: async () => {
      const before = qc.getQueryData(queryKey)?.lines.at(-1)?.id
      const page = await askLines({ ...f, before })
      qc.setQueryData(queryKey, (had) => had && withOlder(had, page))
    },
  })
}

/** Said when detailed logging had ended before a press that needs it on. */
export const HAD_ENDED = 'Detailed logging had ended by then. Turn it on again first.'

/** A press that needs detailed logging on: refused because it has ended, the page reads again how it stands. */
async function whileOn<T>(qc: QueryClient, call: () => Promise<T>): Promise<T> {
  try {
    return await call()
  } catch (error) {
    if (!(error instanceof ApiError) || !error.type?.endsWith('/problems/detailed-logging-off')) throw error
    void qc.invalidateQueries({ queryKey: ['log'] })
    throw new Error(HAD_ENDED, { cause: error })
  }
}

/** Turns detailed logging on for an hour for some parts, adds an hour, or turns it off. */
export function useSetDetailed() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { action: 'turnOn' | 'addHour' | 'turnOff'; parts?: LogPart[] }) => whileOn(qc, async () => unwrap(await api.PUT('/api/log/detailed', { body }))),
    onSuccess: (state) => {
      qc.setQueryData(logStateQuery.queryKey, state)
      void qc.invalidateQueries({ queryKey: ['log', 'found'] })
    },
  })
}

/** Marks this moment, with a word on what was seen; its line shows at once. */
export function useMarkMoment() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (note: string) => whileOn(qc, async () => unwrap(await api.POST('/api/log/marks', { body: note ? { note } : {} }))),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['log-lines'] }),
  })
}

/** Makes the key that reads the log, in place of the last one. The reply is the only time it is told. */
export function useMakeLogKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => withConfirm(() => whileOn(qc, async () => unwrap(await api.POST('/api/log/key', { body: { name } }))), 'make a key that reads the server’s log'),
    onSuccess: ({ info }) => qc.setQueryData(logStateQuery.queryKey, (state) => state && { ...state, key: info }),
  })
}

export function useEndLogKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => unwrap(await api.DELETE('/api/log/key')),
    onSuccess: () => qc.setQueryData(logStateQuery.queryKey, (state) => state && { ...state, key: undefined }),
  })
}

/** Found things with their lines, for copying: one request for each. */
export function readFound(qc: QueryClient, found: readonly LogFound[]): Promise<FoundLines[]> {
  return Promise.all(
    found.map(async (f) => {
      const { pages } = await qc.fetchInfiniteQuery(logFoundLinesQuery(f.id))
      return { found: f, lines: pages.flatMap((p) => p.lines), more: !!pages.at(-1)?.more }
    }),
  )
}

/** The last hour as a text file. */
export const LOG_DOWNLOAD = '/api/log/download'
