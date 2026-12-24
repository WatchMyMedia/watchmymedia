import { queryOptions, useMutation, useQueryClient, type QueryClient, type QueryFunctionContext } from '@tanstack/react-query'
import { askAgainIn, gathersAgainIn, withNewer, withOlder, type LogTail } from '../lib/logTail'
import type { LogPart } from '../lib/logParts'
import type { FoundLines, LogFound, LogState } from '../lib/logWords'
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

/** What was found while it is on, or the last time it was: a list for each time, told by when that began, so none shows as another's and one that ends keeps its own. */
export const logFoundQuery = ({ detailed, lastRun }: Pick<LogState, 'detailed' | 'lastRun'>) => {
  const began = detailed.on ? detailed.since : lastRun?.startedAt
  return queryOptions({
    queryKey: ['log', 'found', began ? Date.parse(began) : 0],
    queryFn: async ({ signal }) => unwrap(await api.GET('/api/log/found', { signal })).found,
    refetchInterval: (q) => gathersAgainIn(q.state.data),
  })
}

/** Which lines a list has: one part's or every one, and only what the usual log keeps while detailed logging is off; or one found thing's. */
export type LogFilter = { part?: LogPart; usual?: true; found?: never } | { found: number }

/** The most the server gives at once. */
const MOST = 500

// What was found is read again on log.changed, and its lines with it.
const linesKey = (f: LogFilter) => (f.found === undefined ? ['log-lines', f] : ['log', 'lines-of', f.found])
const page = (f: LogFilter): Asked => (f.found === undefined ? f : { ...f, limit: MOST })

/** Reads the newest lines, and then only what is newer than those it has. */
const readOn = (f: LogFilter) => async ({ client, queryKey, signal }: QueryFunctionContext): Promise<LogTail> => {
  const after = client.getQueryData<LogTail>(queryKey)?.lines[0]?.id
  const came = await askLines(after ? { ...f, after, limit: MOST } : page(f), signal)
  // Older lines may have been put under them meanwhile.
  return withNewer(client.getQueryData<LogTail>(queryKey), came)
}

/** The newest lines, read on from on a timer. */
export const logTailQuery = (f: LogFilter) =>
  queryOptions({
    queryKey: linesKey(f),
    queryFn: readOn(f),
    staleTime: 0,
    // Unanswered, it waits as long as it does while nothing comes.
    refetchInterval: (q) => askAgainIn(q.state.data && !q.state.error ? q.state.data.quiet : Infinity),
    // A line is one object for as long as the page has it: comparing them all again would take longer than drawing the new ones.
    structuralSharing: false,
  })

/**
 * One found thing's lines. A marked moment's are every line for a time, so
 * they are read on from; any other's are 200 at most, one page, and one that
 * was logged earlier can join them, so that page is read again.
 */
export const logFoundLinesQuery = (found: number, thing?: LogFound) =>
  queryOptions({
    queryKey: linesKey({ found }),
    queryFn: thing?.severity === 'mark' ? readOn({ found }) : async ({ signal }) => withNewer(undefined, await askLines(page({ found }), signal)),
    refetchInterval: () => gathersAgainIn(thing && [thing]),
    structuralSharing: false,
  })

/** Puts the lines before the oldest one there under it, and says which was the first to come. */
export function useOlderLines(f: LogFilter) {
  const qc = useQueryClient()
  const queryKey = linesKey(f)
  return useMutation({
    mutationFn: async () => {
      for (;;) {
        const before = qc.getQueryData<LogTail>(queryKey)?.lines.at(-1)?.id
        const older = await askLines({ ...page(f), before })
        const had = qc.getQueryData<LogTail>(queryKey)
        const both = had && withOlder(had, older, before)
        if (both) qc.setQueryData(queryKey, both)
        // Newer ones moved the oldest on meanwhile, so it asks from there. They come every other second at the soonest.
        if (both || !had) return older.lines[0]?.id
      }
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

/** Puts how things stand after a press there. A read that was sent before it would bring back how they stood, so it is dropped. */
async function putState(qc: QueryClient, state: LogState | ((had: LogState | undefined) => LogState | undefined)) {
  await qc.cancelQueries({ queryKey: logStateQuery.queryKey })
  qc.setQueryData(logStateQuery.queryKey, state)
}

/** Turns detailed logging on for an hour for some parts, adds an hour, or turns it off. */
export function useSetDetailed() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { action: 'turnOn' | 'addHour' | 'turnOff'; parts?: LogPart[] }) => whileOn(qc, async () => unwrap(await api.PUT('/api/log/detailed', { body }))),
    onSuccess: (state) => putState(qc, state),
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

/** Makes the key that reads the log, in place of the last one. The reply is the only time it is told, and is kept by nobody but who asked. */
export function useMakeLogKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => withConfirm(() => whileOn(qc, async () => unwrap(await api.POST('/api/log/key', { body: { name } }))), 'make a key that reads the server’s log'),
    onSuccess: ({ info }) => putState(qc, (had) => had && { ...had, key: info }),
    gcTime: 0,
  })
}

export function useEndLogKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => unwrap(await api.DELETE('/api/log/key')),
    onSuccess: () => putState(qc, (had) => had && { ...had, key: undefined }),
  })
}

/** Found things with their lines, for copying: one request for each. */
export function readFound(qc: QueryClient, found: readonly LogFound[]): Promise<FoundLines[]> {
  return Promise.all(
    found.map(async (f) => {
      const { lines, more } = await qc.fetchQuery(logFoundLinesQuery(f.id, f))
      return { found: f, lines, more }
    }),
  )
}

/** The last hour as a text file. */
export const LOG_DOWNLOAD = '/api/log/download'
