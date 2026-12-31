import { useAuth } from '../authContext'
import { withConfirm } from './withConfirm'
import { mutationOptions, queryOptions, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type ActivitySettings = components['schemas']['ActivitySettings']

export const settingsQuery = queryOptions({
  queryKey: ['settings'],
  queryFn: async () => unwrap(await api.GET('/api/settings')),
})

export const browseQuery = (path: string) =>
  queryOptions({
    queryKey: ['browse', path],
    queryFn: async () => unwrap(await api.GET('/api/settings/browse', { params: { query: { path: path || undefined } } })),
  })

export function checkPath(path: string) {
  return api.POST('/api/settings/check-path', { body: { path } }).then(unwrap)
}

export function testTMDB(apiKey: string) {
  return api.POST('/api/settings/tmdb/test', { body: { apiKey } }).then(unwrap)
}

/**
 * Whether an address reaches this server: the server opens it and looks for
 * itself there, following no redirect. It saves nothing; Away from home saves
 * the address once the answer is `ok`.
 */
export type OutsideAddressCheck = components['schemas']['OutsideAddressCheck']

export async function checkOutsideAddress(address: string): Promise<OutsideAddressCheck> {
  // Away from home the server asks for the password first, as it does to save the address.
  return withConfirm(async () => unwrap(await api.POST('/api/settings/outside-address/check', { body: { address } })), 'check the address for people away from home')
}

/** Checks a token from Try it with whichever sign-in check is on. */
export function checkChallenge(token: string) {
  return api.POST('/api/settings/challenge/check', { body: { token } }).then(unwrap)
}

export type UpdateStatus = components['schemas']['UpdateStatus']

/** What the last update check found. Reading it never checks. */
export const updateStatusQuery = queryOptions({
  queryKey: ['updates'],
  queryFn: async () => unwrap(await api.GET('/api/settings/updates')),
})

/** Asks the server to fetch the release list now. */
export function useCheckForUpdates() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => unwrap(await api.POST('/api/settings/updates/check')),
    onSuccess: (s) => qc.setQueryData(updateStatusQuery.queryKey, s),
  })
}

function useInvalidate(keys: string[]) {
  const qc = useQueryClient()
  return () => keys.forEach((k) => void qc.invalidateQueries({ queryKey: [k] }))
}

export type SettingsChange = components['schemas']['UpdateSettingsInputBody']

/**
 * Saving settings, without React, so a page's save runs in a test as it does
 * on the page: the PUT, asking for the password again where the server wants
 * it, then the caches that follow it.
 */
export function settingsMutation(qc: QueryClient, refreshAuth: () => Promise<unknown> = async () => {}) {
  return mutationOptions({
    mutationFn: async (body: SettingsChange) =>
      withConfirm(async () => unwrap(await api.PUT('/api/settings', { body })), body.upload ? 'change the remote upload limit' : body.remoteAdmin === false ? 'turn off admin settings away from home' : body.outsideAddress !== undefined ? 'change the address for people away from home' : 'change sign-in protection'),
    onSuccess: async (settings, body) => {
      qc.setQueryData(settingsQuery.queryKey, settings)
      // What reads settings is read again; which sources Make a list offers
      // follows the TMDB and MDBList keys saved here.
      for (const key of ['settings', 'health', 'activity', 'trickplay', 'list-sources']) void qc.invalidateQueries({ queryKey: [key] })
      // Settings › Ratings' overview follows the switch, the order and the key.
      // Pages and rows need nothing here: the server tells every client to read
      // its screens again when what cards show changes.
      if (body.ratingsEnabled !== undefined || body.ratingsSources !== undefined || body.listsMdblistKey !== undefined) {
        void qc.invalidateQueries({ queryKey: ['rating-sources'] })
      }
      if (body.remoteAdmin !== undefined) await refreshAuth()
    },
  })
}

export function useUpdateSettings() {
  const auth = useAuth()
  const qc = useQueryClient()
  return useMutation(settingsMutation(qc, auth.refresh))
}

/**
 * Saves some of Watch history's settings. The server takes them as one block,
 * so the rest go with them, as they stand when this one's turn comes: these
 * saves go one at a time, whichever row they are from. Two rows pressed
 * together would otherwise each send the other as it was before.
 */
export function useUpdateActivitySettings() {
  const qc = useQueryClient()
  const update = useUpdateSettings()
  return useMutation({
    scope: { id: 'activity-settings' },
    mutationFn: async (change: Partial<ActivitySettings>) => {
      const { activity } = await qc.ensureQueryData(settingsQuery)
      return update.mutateAsync({ activity: { ...activity, ...change } })
    },
  })
}

/** How far seek thumbnails have got: the Seek thumbnails card asks again while there is work. */
export const trickplayQuery = queryOptions({
  queryKey: ['trickplay'],
  queryFn: async () => unwrap(await api.GET('/api/trickplay')),
})

/** Deletes every file's seek thumbnails. */
export function useDeleteTrickplay() {
  const inv = useInvalidate(['trickplay', 'settings'])
  return useMutation({
    mutationFn: async () => unwrap(await api.DELETE('/api/trickplay')),
    onSuccess: inv,
  })
}

export function useCreateLibrary() {
  const inv = useInvalidate(['libraries', 'home'])
  return useMutation({
    mutationFn: async (body: { type: 'movie' | 'tv'; name: string; path: string }) => withConfirm(async () => unwrap(await api.POST('/api/libraries', { body })), 'add a library'),
    onSuccess: inv,
  })
}

export function useUpdateLibrary() {
  const inv = useInvalidate(['libraries', 'home'])
  return useMutation({
    mutationFn: async ({ id, ...body }: { id: number; name: string; path: string }) =>
      withConfirm(async () => unwrap(await api.PUT('/api/libraries/{id}', { params: { path: { id } }, body })), 'change this library’s folders'),
    onSuccess: inv,
  })
}

/** What a change to which titles a library holds makes stale: the libraries, Home, every library's titles and its rows. */
const TITLES_MOVED = ['libraries', 'home', 'items', 'rows']

export function useDeleteLibrary() {
  const inv = useInvalidate(TITLES_MOVED)
  return useMutation({
    mutationFn: (id: number) => withConfirm(async () => unwrap(await api.DELETE('/api/libraries/{id}', { params: { path: { id } } })), 'remove this library'),
    onSuccess: inv,
  })
}

/** Adds a folder to a library, which scans it. */
export function useAddLibraryFolder() {
  const inv = useInvalidate(['libraries', 'home'])
  return useMutation({
    mutationFn: async ({ id, path }: { id: number; path: string }) =>
      withConfirm(async () => unwrap(await api.POST('/api/libraries/{id}/folders', { params: { path: { id } }, body: { path } })), 'add a folder to this library'),
    onSuccess: inv,
  })
}

/** Takes a folder out of a library: its files leave, and the titles that were only in it. */
export function useRemoveLibraryFolder() {
  const inv = useInvalidate(TITLES_MOVED)
  return useMutation({
    mutationFn: ({ id, folderId }: { id: number; folderId: number }) =>
      withConfirm(async () => unwrap(await api.DELETE('/api/libraries/{id}/folders/{folderId}', { params: { path: { id, folderId } } })), 'remove this folder from its library'),
    onSuccess: inv,
  })
}

/** Moves folders into the library `into`, together or not at all, and says what it did. */
export function useMoveLibraryFolders() {
  const inv = useInvalidate(TITLES_MOVED)
  return useMutation({
    mutationFn: ({ into, folders }: { into: number; folders: number[] }) =>
      withConfirm(async () => unwrap(await api.POST('/api/libraries/{id}/folders/move', { params: { path: { id: into } }, body: { folders } })), 'move folders to another library'),
    onSuccess: inv,
  })
}

export function useCreateBackup() {
  const inv = useInvalidate(['settings'])
  return useMutation({
    mutationFn: async () => withConfirm(async () => unwrap(await api.POST('/api/backups')), 'make a backup'),
    onSuccess: inv,
  })
}

/** Check confirmation before starting the browser's streamed download. */
export function useDownloadBackup() {
  return useMutation({
    mutationFn: () => withConfirm(async () => unwrap(await api.POST('/api/backups/download')), 'download a backup'),
    onSuccess: () => { window.location.assign('/api/backups/download') },
  })
}
