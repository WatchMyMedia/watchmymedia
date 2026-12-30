import type { ReactNode } from 'react'
import { Icon } from '../Icon'

export type OutcomeLine = { text: ReactNode; done: boolean }

/**
 * "What changed" and "What happens next" on a task's last screen, where what
 * changed is a line a part with its tick, and a part left undone has an empty
 * mark in its place. `Outcome` in Frame.tsx is the same pair as two lists.
 * `kept`, where a task can tell, is what the visit found and left as it was,
 * under its own heading, so What changed holds only what this visit did.
 */
export function TickedOutcome({ changed, kept, next, titles = ['What changed', 'What happens next'] }: { changed: OutcomeLine[]; kept?: OutcomeLine[]; next: ReactNode[]; titles?: [string, string] }) {
  return (
    <div className="grid gap-4 md:grid-cols-2">
      <div className="rounded-xl border border-line bg-surface p-5">
        <h3 className="text-xs font-semibold tracking-[.06em] text-neutral-400 uppercase">{titles[0]}</h3>
        {changed.length ? <Lines lines={changed} /> : <p className="mt-2 py-[7px] text-[14.5px] text-neutral-400">Nothing was changed on this visit.</p>}
        {kept && kept.length > 0 && (
          <>
            <h3 className="mt-4 text-xs font-semibold tracking-[.06em] text-neutral-400 uppercase">Left as it was</h3>
            <Lines lines={kept} />
          </>
        )}
      </div>
      <div className="rounded-xl border border-line bg-surface p-5">
        <h3 className="text-xs font-semibold tracking-[.06em] text-neutral-400 uppercase">{titles[1]}</h3>
        <ul className="mt-2 list-disc space-y-1.5 pl-5 text-sm text-neutral-300 marker:text-neutral-500">
          {next.filter(Boolean).map((item, i) => <li key={i}>{item}</li>)}
        </ul>
      </div>
    </div>
  )
}

function Lines({ lines }: { lines: OutcomeLine[] }) {
  return (
    <ul className="mt-2">
      {lines.map((line, i) => (
        <li key={i} className="flex items-start gap-2.5 py-[7px] text-[14.5px]">
          <span aria-hidden="true" className={`mt-px grid h-5 w-5 shrink-0 place-items-center rounded-full ${line.done ? 'border border-emerald-800 bg-emerald-950 text-emerald-300' : 'border-[1.5px] border-dashed border-dim'}`}>
            {line.done && <Icon name="check" size={12} strokeWidth={2.6} />}
          </span>
          <span className="min-w-0 [overflow-wrap:anywhere]">
            <span className="sr-only">{line.done ? 'Done: ' : 'Not done: '}</span>
            {line.text}
          </span>
        </li>
      ))}
    </ul>
  )
}
