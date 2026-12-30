import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap } from './client'
import type { components } from './schema'
import { invalidateWatch } from './watch'
import { invalidateWatchlists } from './watchlists'
import { withConfirm } from './withConfirm'

// Acting on several titles at once (API level 52): one call for all of
// them, and an Undo token good for a minute. The words and rules are in
// lib/bulk.ts.

export type BulkWatchBody = components['schemas']['BulkWatchInputBody']
export type BulkWatchResult = components['schemas']['BulkWatchResult']
export type WatchlistBulkResult = components['schemas']['WatchlistBulkResult']
export type WatchlistBulkTitle = components['schemas']['WatchlistBulkTitle']
export type UndoResult = components['schemas']['UndoResult']
export type BulkDeleteSelection = components['schemas']['BulkDeleteSelection']
export type BulkDeletePreview = components['schemas']['BulkDeletePreview']
export type BulkDeleteRun = components['schemas']['BulkDeleteRun']
export type BulkDeleteApp = components['schemas']['BulkDeleteApp']

const inContinue = ({ queryKey }: { queryKey: readonly unknown[] }) => queryKey[0] === 'home' || queryKey[0] === 'rows'

/** Marks several watched or unwatched, or takes them off Continue watching, in one change. */
export async function bulkWatch(qc: QueryClient, body: BulkWatchBody): Promise<BulkWatchResult> {
  try {
    return unwrap(await api.POST('/api/watch/bulk', { body }))
  } finally {
    invalidateWatch(qc)
    void qc.invalidateQueries({ predicate: inContinue })
  }
}

/** How many Mark watched up to here would mark, asked when an episode's menu opens. */
export const throughQuery = (episodeId: number) =>
  queryOptions({
    queryKey: ['watch-through', episodeId],
    queryFn: async () => unwrap(await api.POST('/api/watch/bulk', { body: { action: 'watched', through: episodeId, preview: true } })),
    staleTime: 0,
    gcTime: 30_000,
  })

/** Puts back what a bulk mark or Continue watching change replaced. */
export async function undoBulkWatch(qc: QueryClient, undo: string): Promise<UndoResult> {
  try {
    return unwrap(await api.POST('/api/watch/bulk/undo', { body: { undo } }))
  } finally {
    invalidateWatch(qc)
    void qc.invalidateQueries({ predicate: inContinue })
  }
}

/** The watchlists, their pages and the titles' own pages. Rows come with the server's event. */
function listsChanged(qc: QueryClient) {
  invalidateWatchlists(qc)
  void qc.invalidateQueries({ queryKey: ['lists'] })
}

/** Saves several titles to a watchlist, or takes them off, in one change. */
export async function bulkWatchlist(qc: QueryClient, listId: number, action: 'add' | 'remove', titles: WatchlistBulkTitle[]): Promise<WatchlistBulkResult> {
  try {
    return unwrap(await api.POST('/api/me/watchlists/{id}/titles/bulk', { params: { path: { id: listId } }, body: { action, titles } }))
  } finally {
    listsChanged(qc)
  }
}

export async function undoWatchlistBulk(qc: QueryClient, undo: string): Promise<UndoResult> {
  try {
    return unwrap(await api.POST('/api/me/watchlists/titles/undo', { body: { undo } }))
  } finally {
    listsChanged(qc)
  }
}

/** What deleting the selection would do, asked of the apps when the dialog opens. */
export const bulkDeletePreviewQuery = (sel: BulkDeleteSelection) =>
  queryOptions({
    queryKey: ['delete-bulk-preview', sel],
    queryFn: async () => unwrap(await api.POST('/api/delete/bulk/preview', { body: sel })),
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })

/** The delete of several running on the server, or the last one; null when none has run since it started. */
export const bulkDeleteRunQuery = queryOptions({
  queryKey: ['delete-bulk'],
  queryFn: async (): Promise<BulkDeleteRun | null> => {
    try {
      return unwrap(await api.GET('/api/delete/bulk'))
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) return null
      throw e
    }
  },
})

/**
 * Starts the delete of several. Away from home the server asks for the
 * password first: given in the dialog, or else in the password dialog.
 */
export async function startBulkDelete(qc: QueryClient, body: components['schemas']['BulkDeleteInputBody'], apps: BulkDeleteApp[]): Promise<BulkDeleteRun> {
  const run = await withConfirm(async () => unwrap(await api.POST('/api/delete/bulk', { body })), 'delete these')
  noteStarted(run.id, apps)
  qc.setQueryData(bulkDeleteRunQuery.queryKey, run)
  return run
}

/** Stops the run after the title in hand. */
export async function stopBulkDelete(qc: QueryClient): Promise<void> {
  try {
    const run = unwrap(await api.POST('/api/delete/bulk/stop'))
    qc.setQueryData(bulkDeleteRunQuery.queryKey, run)
  } finally {
    void qc.invalidateQueries({ queryKey: bulkDeleteRunQuery.queryKey })
  }
}

// The runs this browser started, with the apps their preview named (for
// "Radarr is moving … to its recycling bin"), and the ones dismissed. Kept
// for the tab: the line of a run started here stays until dismissed.

let started: ReadonlyMap<string, BulkDeleteApp[]> = new Map()
let dismissed: ReadonlySet<string> = new Set()
const listeners = new Set<() => void>()
const tell = () => listeners.forEach((l) => l())

function noteStarted(id: string, apps: BulkDeleteApp[]) {
  started = new Map([...started, [id, apps]])
  tell()
}

export function dismissRun(id: string) {
  dismissed = new Set([...dismissed, id])
  tell()
}

export const runsStarted = () => started
export const runsDismissed = () => dismissed

export function subscribeRuns(f: () => void): () => void {
  listeners.add(f)
  return () => void listeners.delete(f)
}
