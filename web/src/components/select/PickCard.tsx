import type { ReactNode } from 'react'
import type { CardPick } from './pick'
import { PickCircle, PickCover } from './SelectionBar'

/**
 * A card a selection can hold: the circle over its picture, and while
 * selecting the whole card as the press target, with nothing in it opening.
 * Without `pick` it is the card alone.
 */
export function PickCard({ pick, children }: { pick?: CardPick; children: ReactNode }) {
  if (!pick) return <div>{children}</div>
  return (
    <div className={`group/pick relative ${pick.on ? 'picked' : ''} ${pick.waiting ? 'opacity-40' : ''}`}>
      {pick.mode && <PickCover onPress={pick.onPress} />}
      {/* The circle shows under the pointer, and stays while selecting; the keyboard reaches it once selecting. */}
      <PickCircle on={pick.on} label={pick.label} shown={pick.mode} focusable={pick.mode} onPress={pick.onPress} />
      <div inert={pick.mode || undefined}>{children}</div>
    </div>
  )
}
