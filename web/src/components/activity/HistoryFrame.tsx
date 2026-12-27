import type { ReactNode } from 'react'
import type { Day } from '../../lib/viewings'
import { TopLine, type Answering } from './TopLine'
import { rowsPanel } from './styles'

// History is one page over two sources, what was watched here and what Plex
// brought across: this is what both are drawn with.

/** Which of the two is shown, keeping the person chosen, and what it adds up to. */
export function HistorySource({ plex, user, of, children }: { plex: boolean; user?: number; of: Answering; children?: ReactNode }) {
  const search = user ? { user } : {}
  return (
    <TopLine
      label="Which history"
      views={[
        { name: 'Watched here', link: { to: '/activity/history', search }, on: !plex },
        { name: 'Brought from Plex', link: { to: '/activity/plex-history', search }, on: plex },
      ]}
      of={of}
    >
      {children}
    </TopLine>
  )
}

/** Rows under the day each is in, with what the day adds up to once that is known. */
export function DayList<D extends Day<unknown>>({ days, total, dim = false, children }: { days: readonly D[]; total: (day: D, last: boolean) => string | undefined; dim?: boolean; children: (day: D) => ReactNode }) {
  return (
    <div className={dim ? 'opacity-60' : ''}>
      {days.map((d, i) => {
        const sum = total(d, i === days.length - 1)
        return (
          <section key={d.key} aria-label={d.name}>
            <div className="mb-2.5 mt-[26px] flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
              <h2 className="text-base font-[650]">{d.name}</h2>
              {sum && <span className="ml-auto text-[13px] text-neutral-400 max-md:ml-0 max-md:basis-full">{sum}</span>}
            </div>
            <ul className={rowsPanel}>{children(d)}</ul>
          </section>
        )
      })}
    </div>
  )
}
