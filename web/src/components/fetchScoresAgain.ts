import { useFetchScoresAgain } from '../api/ratings'
import { fetchAgainWords } from '../lib/reviews'
import { showToast } from '../lib/toast'
import type { MoreItem } from './MoreMenu'
import { errorText } from './settings/hooks'

/**
 * Fetch scores again, an admin's item in a movie's or a show's ⋯ menu: the
 * server fetches the title's review scores in the background and the page is
 * read again a minute later. A refusal (review scores off, no MDBList key)
 * says why in the server's words.
 */
export function useFetchScoresItem(kind: 'movie' | 'show', id: number, title: string, group?: string): MoreItem {
  const again = useFetchScoresAgain()
  return {
    label: 'Fetch scores again',
    icon: 'refresh',
    group,
    onSelect: () =>
      again.mutate(
        { kind, id },
        {
          onSuccess: () => showToast({ text: fetchAgainWords(title) }),
          onError: (error) => showToast({ text: fetchAgainWords(title, errorText(error)) }),
        },
      ),
  }
}
