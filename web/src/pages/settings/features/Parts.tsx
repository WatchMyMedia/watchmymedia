import { useEffect, useRef, type ReactNode } from 'react'
import { Icon } from '../../../components/Icon'
import { NewMark } from '../../../components/Marks'
import { Button, HrefLink, Pill } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import type { Card, Feature, Task } from '../../../lib/features'
import { buttonFor, FAILED_PILL, failedLine, STATE_PILL, type View } from '../../../lib/featuresPage'
import { fromFeatures } from '../../../lib/flowOrigin'

/** A task's button: guarded tasks carry the lock away from home. */
export function TaskButton({ task, primary, small, full, onClick }: { task: Task; primary?: boolean; small?: boolean; full?: boolean; onClick?: () => void }) {
  const go = useGo()
  return (
    <Button small={small} variant={primary ? 'primary' : 'secondary'} guarded={task.guarded} className={full ? 'w-full sm:w-auto' : ''} onClick={onClick ?? (() => go(fromFeatures(task.href)))}>
      {task.label}
    </Button>
  )
}

/** A bar of the shape a line will have once its reply is in. */
export function Bar({ w = 'w-48', h = 'h-3' }: { w?: string; h?: string }) {
  return <span aria-hidden="true" className={`block ${h} ${w} max-w-full rounded bg-line-2 motion-safe:animate-pulse`} />
}

/** What a card or row needs and sends, in small print under it. */
function FinePrint({ entry }: { entry: Feature }) {
  return (
    <dl className="mt-3 space-y-0.5 text-[12.5px] leading-snug text-neutral-500">
      <div><dt className="inline font-medium text-neutral-400">Needs </dt><dd className="inline">{entry.needs}</dd></div>
      <div><dt className="inline font-medium text-neutral-400">Sends </dt><dd className="inline">{entry.sends}</dd></div>
    </dl>
  )
}

/**
 * One card: its name, with New where it is; what people get; the pill and
 * the state's line; one button; and what it needs and sends. While its
 * reply is on the way it keeps its shape; a reply that failed says so with
 * Try again, and the rest of the page is as it stands.
 */
export function FeatureCard({ card, view, fresh, onRetry, open, onOpen, children }: {
  card: Card
  view: View
  fresh: boolean
  onRetry: () => void
  /** Notifications' panel is open under its card. */
  open?: boolean
  onOpen?: () => void
  children?: ReactNode
}) {
  const s = view.kind === 'state' ? view.state : null
  const pill = s ? STATE_PILL[s.state] : view.kind === 'failed' ? FAILED_PILL : null
  const button = s ? buttonFor(s) : null
  const panel = card.id === 'notifications' && s?.state === 'ready'
  // The panel takes the button's place: focus goes into it as it opens, and back to the button as it closes.
  const opener = useRef<HTMLDivElement>(null)
  const wasOpen = useRef(open)
  useEffect(() => {
    if (wasOpen.current && !open) opener.current?.querySelector('button')?.focus()
    wasOpen.current = open
  }, [open])
  return (
    <article
      id={card.id}
      data-setting={card.id}
      aria-busy={view.kind === 'waiting' || undefined}
      className={`flex scroll-mt-24 flex-col rounded-xl border border-line bg-surface p-4 ${s?.state === 'cant' ? 'opacity-70' : ''} ${open ? 'md:col-span-2' : ''}`}
    >
      <div className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1.5">
        <h4 className="flex min-w-0 flex-wrap items-center gap-2 font-semibold [overflow-wrap:anywhere]">
          {card.name}
          {fresh && <NewMark />}
        </h4>
        {pill ? <Pill tone={pill.tone}>{pill.label}</Pill> : <Bar w="w-20" h="h-5" />}
      </div>
      <p className="mt-1 text-[13.5px] text-neutral-300">{card.gives}</p>
      {view.kind === 'waiting' && <div className="mt-2 space-y-2"><Bar w="w-56" /><Bar w="w-32" h="h-9" /></div>}
      {view.kind === 'failed' && (
        <>
          <p className="mt-2 text-[13.5px] text-neutral-400">{failedLine(card.name)}</p>
          <div className="mt-3"><Button small onClick={onRetry}>Try again</Button></div>
        </>
      )}
      {s && 'line' in s && s.line && <p className={`mt-2 text-[13.5px] ${s.state === 'attention' ? 'text-warn' : 'text-neutral-400'}`}>{s.line}</p>}
      {button && !open && (
        <div className="mt-3" ref={opener}>
          {panel
            ? <Button small className="w-full sm:w-auto" onClick={onOpen}>{button.label}</Button>
            : <TaskButton task={button} small full primary={s?.state === 'attention'} />}
        </div>
      )}
      {open && children}
      <FinePrint entry={card} />
    </article>
  )
}

/** A guide row's mark: the tick when done, its number otherwise. */
export function StepMark({ n, done, tone }: { n: number; done?: boolean; tone?: 'now' | 'bad' }) {
  return (
    <span
      aria-hidden="true"
      className={`grid size-7 shrink-0 place-items-center rounded-full border text-[13px] font-semibold ${
        done ? 'border-emerald-900 bg-emerald-950/60 text-emerald-300'
          : tone === 'now' ? 'border-accent text-accent'
            : tone === 'bad' ? 'border-orange-900 text-warn' : 'border-line-2 text-neutral-400'
      }`}
    >
      {done ? <Icon name="check" size={15} strokeWidth={2.4} /> : n}
    </span>
  )
}

/** A link the size of a button's line, for Change, Bring back and the like. */
export function RowLink({ href, children }: { href: string; children: ReactNode }) {
  return <HrefLink href={fromFeatures(href)} className="inline-flex min-h-[36px] items-center text-sm text-neutral-200 underline hover:text-neutral-100">{children}</HrefLink>
}
