import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'

/**
 * What removing a library would take with it, for the Remove dialog.
 * Under ['libraries', id] so a scan or a
 * match refreshes it. Nothing changes on the server.
 */
export const libraryRemovalQuery = (id: number) =>
  queryOptions({
    queryKey: ['libraries', id, 'removal'],
    queryFn: async () => unwrap(await api.GET('/api/libraries/{id}/removal', { params: { path: { id } } })),
    staleTime: 30_000,
  })

/**
 * Every library with each folder's file count, for the Settings pages that
 * list folders: the count reads every file's path in a library of several,
 * so nothing else asks for it. Under ['libraries'], so whatever refreshes
 * the libraries refreshes it.
 */
export const libraryFoldersQuery = queryOptions({
  queryKey: ['libraries', 'folder-counts'],
  queryFn: async () => unwrap(await api.GET('/api/libraries', { params: { query: { folderCounts: true } } })),
})

/** What removing one of a library's folders would take with it, for the Remove dialog. Nothing changes on the server. */
export const folderRemovalQuery = (id: number, folderId: number) =>
  queryOptions({
    queryKey: ['libraries', id, 'folders', folderId, 'removal'],
    queryFn: async () => unwrap(await api.GET('/api/libraries/{id}/folders/{folderId}/removal', { params: { path: { id, folderId } } })),
    staleTime: 30_000,
  })

/**
 * What moving folders into a library would do, for the review before it.
 * Nothing changes on the server. Never kept: the review is read again each
 * time it opens, and a refusal is shown as it is, not retried. Its key is
 * outside ['libraries'] on purpose: the move itself and the scan after it
 * refresh the libraries, and each refresh asked again about a move that
 * was already made, five times in a row, to be refused each time.
 */
export const folderMoveQuery = (into: number, folders: readonly number[]) =>
  queryOptions({
    queryKey: ['library-folder-move', into, folders.join(',')],
    queryFn: async () =>
      unwrap(await api.GET('/api/libraries/{id}/folders/move', {
        params: { path: { id: into }, query: { folders: [...folders] } },
        // The server reads the folders comma separated, as one value.
        querySerializer: { array: { style: 'form', explode: false } },
      })),
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })
