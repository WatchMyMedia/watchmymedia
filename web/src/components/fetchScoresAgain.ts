import { useQueryClient } from '@tanstack/react-query'
import { fetchScoresAgain } from '../lib/ratingsActions'
import { showToast } from '../lib/toast'
import type { MoreItem } from './MoreMenu'

/**
 * Fetch scores again, an admin's item in a movie's or a show's ⋯ menu: the
 * server fetches the title's review scores in the background and the page is
 * read again a minute later. A refusal (review scores off, no MDBList key)
 * says why in the server's words.
 */
export function useFetchScoresItem(kind: 'movie' | 'show', id: number, title: string, group?: string): MoreItem {
  const qc = useQueryClient()
  return {
    label: 'Fetch scores again',
    icon: 'refresh',
    group,
    onSelect: () => void fetchScoresAgain(qc, kind, id, title).then((text) => showToast({ text })),
  }
}
