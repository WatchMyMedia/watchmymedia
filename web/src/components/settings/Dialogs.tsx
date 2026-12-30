import { useId, useState, type ReactNode } from 'react'
import { useBlocker } from '@tanstack/react-router'
import { Dialog } from '../Dialog'
import { shouldAskToLeave } from '../../lib/drafts'
import { Button, GuardedCaption, Message, fieldInput } from './Frame'

/**
 * A deliberate remove or a choice whose cost should be seen first:
 * what Stays, what is Deleted, what Stops and what Changes,
 * with real numbers where the server has them. `typeToConfirm` asks for a
 * name to be typed before the button works.
 */
export function ConfirmDialog({
  title, lede, back, stays, deleted, stops, changes, typeToConfirm, confirmLabel, cancelLabel = 'Cancel', danger = true, guarded, busy, error, onConfirm, onClose, children,
}: {
  title: ReactNode
  lede?: ReactNode
  /** What shows again, first: for a remove that gives something back. */
  back?: ReactNode[]
  stays?: ReactNode[]
  deleted?: ReactNode[]
  stops?: ReactNode[]
  /** What carries on, but differently: fewer plays at once, say. */
  changes?: ReactNode[]
  typeToConfirm?: string
  confirmLabel: ReactNode
  cancelLabel?: string
  danger?: boolean
  guarded?: boolean
  busy?: boolean
  error?: ReactNode
  onConfirm: () => void
  onClose: () => void
  children?: ReactNode
}) {
  const id = useId()
  const [typed, setTyped] = useState('')
  const matches = !typeToConfirm || typed.trim() === typeToConfirm.trim()
  const close = () => { if (!busy) onClose() }
  return (
    <Dialog title={title} onClose={close} width="max-w-lg">
      <form className="px-6 pt-3 pb-6" onSubmit={(e) => { e.preventDefault(); if (matches && !busy) onConfirm() }}>
        {lede && <p className="text-sm text-neutral-300">{lede}</p>}
        <div className="mt-4 space-y-3">
          {back && back.length > 0 && <Kept tone="ok" label="Shows again" items={back} />}
          {deleted && deleted.length > 0 && <Kept tone="err" label="Deleted" items={deleted} />}
          {stops && stops.length > 0 && <Kept tone="warn" label="Stops" items={stops} />}
          {changes && changes.length > 0 && <Kept tone="warn" label="Changes" items={changes} />}
          {stays && stays.length > 0 && <Kept tone="ok" label="Stays" items={stays} />}
        </div>
        {children}
        {typeToConfirm && (
          <div className="mt-5">
            <label htmlFor={`${id}-type`} className="block text-sm font-semibold">Type <span className="font-mono text-neutral-100">{typeToConfirm}</span> to confirm</label>
            <input id={`${id}-type`} value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} className={`${fieldInput} mt-1.5`} />
          </div>
        )}
        {error && <Message tone="err" className="mt-4" focus>{error}</Message>}
        <div className="mt-5 flex flex-wrap items-center justify-end gap-3 border-t border-line pt-4">
          {guarded && <GuardedCaption className="basis-full sm:mr-auto sm:basis-auto" />}
          <Button onClick={close} disabled={busy} className="flex-1 sm:flex-none">{cancelLabel}</Button>
          <Button type="submit" variant={danger ? 'danger' : 'primary'} guarded={guarded} busy={busy} disabled={!matches} className="flex-1 sm:flex-none">{confirmLabel}</Button>
        </div>
      </form>
    </Dialog>
  )
}

function Kept({ tone, label, items }: { tone: 'ok' | 'warn' | 'err'; label: string; items: ReactNode[] }) {
  const look = { ok: 'text-emerald-300', warn: 'text-warn', err: 'text-red-300' }[tone]
  return (
    <div className="rounded-lg border border-line bg-ground/60 px-4 py-3">
      <div className={`text-xs font-bold tracking-wider uppercase ${look}`}>{label}</div>
      <ul className="mt-1.5 list-disc space-y-1 pl-5 text-sm text-neutral-300 marker:text-neutral-600">
        {items.map((item, i) => <li key={i}>{item}</li>)}
      </ul>
    </div>
  )
}

/** What the leave check says when it asks, with what Stays and what is Lost. */
export type LeaveCheckWords = { title: ReactNode; lede?: ReactNode; stays?: ReactNode; lost?: ReactNode; after?: ReactNode; leave?: string; stay?: string }

/** Where a move would go: its path, and the address's search as the router reads it. */
export type LeaveTo = { pathname: string; search: unknown }

/**
 * The leave check: while `when` is true, leaving this
 * address by Exit, Back, a breadcrumb, the browser's back button or closing
 * the tab asks first. `what` says what isn't saved. Addresses under `within`
 * (the other steps of a flow that keeps its choices) don't ask. With
 * `bySearch` the steps of one flow share a path and are told apart by the
 * address's search (`/setup?step=…`), so a move to another of them asks too.
 * With `words` it says what Stays and what is Lost, worded for where the move
 * goes when it is a function, and Stay on this step is the filled button, as
 * leaving first-run setup asks.
 */
export function LeaveCheck({ when, what = 'What you typed on this step isn’t saved. The steps before it are.', within, bySearch, words }: {
  when: boolean
  what?: ReactNode
  within?: string
  bySearch?: boolean
  words?: LeaveCheckWords | ((to: LeaveTo) => LeaveCheckWords)
}) {
  const blocker = useBlocker({
    shouldBlockFn: ({ current, next }) => bySearch && when && current.pathname === next.pathname
      ? JSON.stringify(current.search ?? {}) !== JSON.stringify(next.search ?? {})
      : shouldAskToLeave(when, current.pathname, next.pathname, within),
    enableBeforeUnload: when,
    withResolver: true,
  })
  if (blocker.status !== 'blocked') return null
  if (words) {
    const said = typeof words === 'function' ? words({ pathname: blocker.next.pathname, search: blocker.next.search }) : words
    return (
      <Dialog title={said.title} onClose={() => blocker.reset()} width="max-w-xl">
        <div className="px-6 pt-2 pb-6">
          {said.lede && <p className="text-sm text-neutral-300">{said.lede}</p>}
          {(said.stays || said.lost) && (
            <ul className="mt-3 space-y-1 text-sm text-neutral-300">
              {said.stays && <li><b className="font-semibold text-neutral-100">Stays:</b> {said.stays}</li>}
              {said.lost && <li><b className="font-semibold text-neutral-100">Lost:</b> {said.lost}</li>}
            </ul>
          )}
          {said.after && <p className="mt-2.5 text-sm text-neutral-400">{said.after}</p>}
          <div className="mt-5 flex flex-wrap justify-end gap-3 border-t border-line pt-4">
            <Button onClick={() => blocker.proceed()} className="flex-1 sm:flex-none">{said.leave ?? 'Leave without saving'}</Button>
            <Button variant="primary" onClick={() => blocker.reset()} className="flex-1 sm:flex-none">{said.stay ?? 'Stay on this step'}</Button>
          </div>
        </div>
      </Dialog>
    )
  }
  return (
    <Dialog title="Leave this step?" onClose={() => blocker.reset()} width="max-w-md">
      <div className="px-6 pt-2 pb-6">
        <p className="text-sm text-neutral-300">{what}</p>
        <div className="mt-5 flex justify-end gap-3 border-t border-line pt-4">
          <Button onClick={() => blocker.reset()} className="flex-1 sm:flex-none">Keep editing</Button>
          <Button variant="primary" onClick={() => blocker.proceed()} className="flex-1 sm:flex-none">Leave</Button>
        </div>
      </div>
    </Dialog>
  )
}
