import type { UndoResult } from '../../api/bulk'
import { problemOf } from '../../api/problems'
import { undoneWords } from '../../lib/bulk'
import { showToast } from '../../lib/toast'

/** Why a bulk change was refused, in the bar's words. */
export function failed(what: string, e: unknown): string {
  if (problemOf(e) === 'selection-too-large') return 'Select up to 500 titles at once.'
  return `Couldn’t ${what}: ${e instanceof Error ? e.message : 'try again'}`
}

/** Undo's press: the change goes back, and only what stayed is said. */
export function undoing(run: () => Promise<UndoResult>) {
  return () =>
    void run()
      .then((r) => {
        const words = undoneWords(r)
        if (words) showToast({ text: words })
      })
      .catch((e: unknown) => showToast({ text: problemOf(e) === 'undo-expired' ? 'It’s too late to undo that.' : `Couldn’t undo: ${e instanceof Error ? e.message : 'try again'}` }))
}
