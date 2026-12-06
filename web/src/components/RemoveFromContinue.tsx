import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import type { components } from '../api/schema'
import { hideFromContinueWatching, showInContinueWatching } from '../api/watch'
import { continueTarget, hiddenWords } from '../lib/continueWatching'
import { showToast } from '../lib/toast'
import { IconButton } from './Icon'

type ContinueItem = components['schemas']['ContinueItem']

/**
 * The × beside a Continue watching item: it leaves the row at once and its
 * place is kept (a next episode's show stays off until one of its episodes
 * is played), with Undo in the message at the foot of the window.
 * name is what the button and the message call it ("Night Shift Diner").
 */
export function RemoveFromContinue({ item, name, className = '' }: { item: ContinueItem; name: string; className?: string }) {
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const target = continueTarget(item)
  if (!target) return null
  const remove = () => {
    setBusy(true)
    hideFromContinueWatching(qc, target)
      .then(() =>
        showToast({
          text: hiddenWords(name, item),
          undo: () => void showInContinueWatching(qc, target).catch((e: Error) => showToast({ text: `${name} couldn’t come back: ${e.message}` })),
        }),
      )
      .catch((e: Error) => showToast({ text: `${name} couldn’t be removed: ${e.message}` }))
      .finally(() => setBusy(false))
  }
  return (
    <IconButton disabled={busy} onClick={remove} label={`Remove ${name} from Continue watching`} icon="close" size={16} tip="below-end" className={`ib ib-sm ${className}`} />
  )
}
