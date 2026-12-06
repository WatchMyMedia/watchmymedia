import type { components } from '../../../src/api/schema'
import { isNextUp, nextUpWord } from '../../../src/lib/nextUp'

// What a Continue watching card's actions say.

type ContinueItem = components['schemas']['ContinueItem']

/**
 * The menu's words: its kicker, its page's item, the note under it and the
 * note once removed. Removing a next episode takes its show off the row
 * until one of its episodes is played.
 */
export function continueMenuWords(item: Pick<ContinueItem, 'kind' | 'next' | 'isNew'>): { kicker: string; open: string; note: string; removed: string } {
  const open = item.kind === 'episode' ? 'Episodes' : 'More info'
  if (isNextUp(item))
    return {
      kicker: `Continue watching · ${nextUpWord(item)}`,
      open,
      note: 'Removing it takes the show off Continue watching. It comes back when you play one of its episodes.',
      removed: 'Removed from Continue watching. Playing an episode brings it back.',
    }
  return {
    kicker: 'Continue watching',
    open,
    note: 'Removing it keeps your place. It comes back when you play it again.',
    removed: 'Removed from Continue watching. Your place is kept.',
  }
}
