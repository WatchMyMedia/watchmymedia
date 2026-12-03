import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'

// Sort title…: an admin sets what a movie or show is listed as when titles
// sort by name, for everyone. Empty clears it.

export type SortTitleKind = 'movie' | 'show'

export function useSetSortTitle() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ kind, id, sortTitle }: { kind: SortTitleKind; id: number; sortTitle: string }) => {
      const params = { path: { id } }
      const body = { sortTitle }
      return unwrap(
        kind === 'movie'
          ? await api.PUT('/api/movies/{id}/sort-title', { params, body })
          : await api.PUT('/api/shows/{id}/sort-title', { params, body }),
      )
    },
    // Grids, rows and lists sorted by name all move; library.changed
    // reaches other tabs.
    onSuccess: () => void qc.invalidateQueries(),
  })
}
