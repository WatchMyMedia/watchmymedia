import type { ReactNode } from 'react'
import { Poster } from '../../../components/Poster'
import { count, type LimitCounts } from '../../../lib/limits'

// The pieces the screens for what a person can watch are drawn with: the
// tally of what they could watch, a rating's tag, a title's row and a
// choice's counts.

/**
 * How much a person can or could watch, against the whole library. The
 * counts follow each choice, so screen readers hear them change (`live`).
 */
export function Tally({ label, counts, library, note, live }: { label: ReactNode; counts?: LimitCounts; library?: LimitCounts; note?: ReactNode; live?: boolean }) {
  return (
    <section aria-live={live ? 'polite' : undefined} aria-busy={!counts || undefined} className="mt-4 flex flex-wrap items-center gap-x-7 gap-y-2 rounded-xl border border-accent/40 bg-accent/[0.06] px-4 py-3.5 sm:px-5 sm:py-4">
      <span className="basis-full text-xs font-bold tracking-wider text-accent uppercase">{label}</span>
      {counts ? (
        <>
          <span className="text-[21px] leading-tight font-semibold tracking-tight sm:text-2xl">{count(counts.movies)} <small className="text-sm font-medium text-neutral-400">of {library ? `${count(library.movies)} ` : ''}movies</small></span>
          <span className="text-[21px] leading-tight font-semibold tracking-tight sm:text-2xl">{count(counts.shows)} <small className="text-sm font-medium text-neutral-400">of {library ? `${count(library.shows)} ` : ''}shows</small></span>
        </>
      ) : (
        <span className="text-sm text-neutral-400">Counting…</span>
      )}
      {note && <p className="basis-full text-[13.5px] text-neutral-300">{note}</p>}
    </section>
  )
}

/** A rating as titles show it: PG-13 in a box. */
export function Rating({ r }: { r: string }) {
  return <span className="tag align-[1px] text-xs" aria-label={`Rated ${r}`}>{r}</span>
}

/** Ratings in a row, as a band lists them. */
export function Ratings({ list }: { list: readonly string[] }) {
  return <>{list.map((r, i) => <span key={r}>{i > 0 && ' '}<Rating r={r} /></span>)}</>
}

/** "and" between ratings: "PG and TV-PG". */
export function RatingsAnd({ list }: { list: readonly string[] }) {
  return <>{list.map((r, i) => <span key={r}>{i > 0 && (i === list.length - 1 ? ' and ' : ', ')}<Rating r={r} /></span>)}</>
}

/** A choice's counts at its right: "1,150 movies / 260 shows". */
export function ChoiceCounts({ counts }: { counts?: LimitCounts }) {
  if (!counts) return <span className="text-neutral-500">…</span>
  return <>{count(counts.movies)} movies<span className="block text-neutral-400 max-sm:ml-1.5 max-sm:inline">{count(counts.shows)} shows</span></>
}

/** A title in a list: its poster, name and a line, and an action at its right. */
export function TitleLine({ title, poster, line, action }: { title: ReactNode; poster?: string; line?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-3 px-4 py-2.5 sm:flex-nowrap">
      <span className="w-8 shrink-0 overflow-hidden rounded" aria-hidden="true"><Poster path={poster} size="w92" alt="" /></span>
      <div className="min-w-0 flex-1 basis-[calc(100%-44px)] sm:basis-auto">
        <b className="block truncate text-[14.5px] font-semibold">{title}</b>
        {line && <p className="mt-px text-[13px] text-neutral-400">{line}</p>}
      </div>
      {action && <div className="ml-11 flex flex-1 sm:ml-0 sm:flex-none [&>*]:flex-1 sm:[&>*]:flex-none">{action}</div>}
    </div>
  )
}

/** A heading with a word in colour: "Stays · the highest Alex can watch". */
export function Kept({ tone, word, children }: { tone: 'keep' | 'gone'; word: string; children: ReactNode }) {
  return <h4 className="font-medium"><span className={tone === 'keep' ? 'text-emerald-300' : 'text-warn'}>{word}</span> · {children}</h4>
}

/** A file path, in the fixed-width face. */
export function Path({ children }: { children: ReactNode }) {
  return <span className="font-mono text-[0.93em] [overflow-wrap:anywhere]">{children}</span>
}
