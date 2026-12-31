import type { ReactNode } from 'react'
import { Control, RingSpot } from './Control'
import { Slide } from './Slide'

export type PromptAction = { id: string; label: string; onPress(): void }

/**
 * A question or a problem over the dimmed picture, in both players: a title,
 * why, what to do, and its answers. The first is the main one and has focus.
 * It sits in the screen, so the screen's own Return and keys answer it.
 */
export function Prompt({ title, why, what, actions }: { title: string; why: ReactNode; what?: ReactNode; actions: PromptAction[] }) {
  return <Slide how="prompt" className="pc-prompt">
    <section role="alertdialog" aria-label={title} className="tv-dialog">
      <h2 className="tv-dialog__title">{title}</h2>
      <p className="tv-lede">{why}</p>
      {what && <p className="tv-note">{what}</p>}
      <div className="tv-dialog__actions pc-answers">
        {actions.map((a, i) => <Control key={a.id} id={a.id} name={a.label} main={i === 0} autoFocus={i === 0} onPress={a.onPress}/>)}
        <RingSpot/>
      </div>
    </section>
  </Slide>
}
