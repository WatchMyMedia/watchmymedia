import type { ReactNode } from 'react'
import { MoreMenu, type MoreItem } from '../MoreMenu'
import { cardTech } from './styles'

/**
 * Something being watched now: its picture, what it is and who has it on, how
 * far in and how it is sent, and its state with a menu at the end. Narrow, how
 * it is sent goes under the title and the end sits in the corner.
 */
export function WatchingRow({ label, art, title, subtitle, person, place, how, decision, state, menu, hint, children }: {
  label: string
  art: ReactNode
  title: ReactNode
  subtitle: ReactNode
  person: ReactNode
  place: string
  /** How far in it is. */
  how: ReactNode
  decision: { chip: string; warn: boolean; why: string }
  state: ReactNode
  menu: { label: string; items: MoreItem[] }
  /** Beside "Stream details", where there is room. */
  hint?: string
  /** The stream's numbers, one press away. */
  children: ReactNode
}) {
  return (
    <article aria-label={label} className="panel @container relative flex min-w-0 flex-col has-[[role=menu]]:z-20">
      <div className="relative flex items-start gap-x-[18px] gap-y-3 px-4 py-3.5 @max-[640px]:flex-wrap @max-[640px]:px-3">
        <div className="w-[60px] shrink-0">{art}</div>
        <div className="flex min-w-0 flex-[1.05_1_0] flex-col gap-[7px]">
          <div className="@max-[640px]:pr-[100px]">
            <h3 className="text-base font-semibold leading-[1.3]">{title}</h3>
            <p className="mt-0.5 text-[12.5px] text-neutral-400">{subtitle}</p>
          </div>
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[13.5px]">
            {person}
            <span className="text-neutral-400">{place}</span>
          </p>
        </div>
        <div className="flex min-w-0 flex-[1_1_0] flex-col gap-2 pt-1 @max-[640px]:basis-full @max-[640px]:pt-0">
          {how}
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1.5 text-[13px] text-neutral-400">
            <span className={`pill ${decision.warn ? 'pill-warn' : ''}`}>{decision.chip}</span>
            {decision.why}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-1.5 @max-[640px]:absolute @max-[640px]:right-2 @max-[640px]:top-2.5">
          {state}
          {menu.items.length > 0 && <MoreMenu look="row" align="right" label={menu.label} items={menu.items} />}
        </div>
      </div>
      <details className={cardTech}>
        <summary>
          Stream details
          {hint && <span className="hint @max-[640px]:hidden">{hint}</span>}
        </summary>
        {children}
      </details>
    </article>
  )
}
