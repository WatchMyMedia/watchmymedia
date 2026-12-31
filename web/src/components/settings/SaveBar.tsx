import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useBlocker } from '@tanstack/react-router'
import { shouldAskToLeave } from '../../lib/drafts'
import { SAVED_MS, cantSave, leaveWords, saveBar, type Bar, type BarAct, type BarButton } from '../../lib/saveBar'
import { Dialog } from '../Dialog'
import { DoneTick } from '../Icon'
import { Button, GuardedCaption, LockIcon, Pill, Spinner } from './Frame'
import { discardAll, dismissSaved, forgetRun, saveAll, takeFix, useDrafts, type Draft } from './drafts'
import { useAway } from './hooks'
import { SAVE_BAR_SLOT } from './saveBarSlot'

// The save bar, drawn once for every Settings page: it floats at the foot of
// the window from a draft's first change, says what is unsaved by name, then
// how the save went. Pages declare their drafts with `useDraft`
// (./drafts.ts) and draw nothing about saving but `Changed` and `SavedLine`.

/**
 * Beside a control of a draft that differs from what is saved: after its
 * label, or after a section's heading when the control has no label of its
 * own or is a list. It keeps its own case and spacing inside a heading.
 */
export function Changed({ when = true, children = 'Changed' }: { when?: boolean; children?: ReactNode }) {
  // The negative margin keeps the pill from making its line taller, so nothing under it moves when it appears.
  return when ? <span className="-my-1 inline-flex align-middle font-normal tracking-normal normal-case"><Pill tone="now">{children}</Pill></span> : null
}

/** The line that stays beside the thing saved, until it is changed again. The bar has said it aloud already. */
export function SavedLine({ draft, className = 'mt-2' }: { draft: Draft; className?: string }) {
  if (draft.saved === null) return null
  return <p className={`settings-fade text-sm text-emerald-300 ${className}`}><DoneTick />Saved.{draft.saved && ` ${draft.saved}`}</p>
}

/** A focus this soon after a press of the pointer came from that press. */
const POINTER_MS = 500

const still = () => () => {}
const findSlot = () => document.getElementById(SAVE_BAR_SLOT)
const noSlot = () => null

const look: Record<Bar['tone'], string> = {
  waiting: 'border-neutral-300 bg-neutral-100 text-neutral-900',
  ok: 'border-emerald-300 bg-emerald-100 text-emerald-950',
  err: 'border-red-300 bg-red-100 text-red-950',
}

/**
 * The frame's part of saving, mounted once beside the Settings page: the
 * bar, the leave check, and the keys. The bar is drawn in the window's own
 * stack at its foot, as wide as the page's column, which the rule here
 * measures; without that stack (a page drawn alone) it is drawn in place.
 */
export function SaveBarHost() {
  const { drafts, run } = useDrafts()
  const bar = saveBar(drafts, run)
  const open = drafts.filter((d) => d.dirty)
  // Read again once drawn: the window's stack can be new in the same drawing as this, on a direct load or on leaving a task for its page.
  const slot = useSyncExternalStore(still, findSlot, noSlot)
  const rule = useRef<HTMLDivElement>(null)
  const column = useColumn(rule, !!slot)
  const shown = !!bar

  // Whatever the last save left to say ends when Settings is left: kept, it would greet the next visit.
  useEffect(() => forgetRun, [])

  // The focus never ends on nothing. When the button that held it goes as the
  // bar changes (Saved has none) or the bar itself goes (Discard), the focus
  // returns to where it came to the bar from. A press of the pointer brings
  // nothing back: on a phone that would open the keyboard again.
  const wrap = useRef<HTMLDivElement>(null)
  const focus = useRef<{ inside: boolean; from: HTMLElement | null; pointerAt: number }>({ inside: false, from: null, pointerAt: -Infinity })
  useLayoutEffect(() => {
    const f = focus.current
    if (!f.inside || wrap.current?.contains(document.activeElement)) return
    f.inside = false
    if (f.from?.isConnected) f.from.focus()
  })

  // Ctrl+S, or ⌘S on a Mac, saves while the bar is showing. The key is the
  // bar's for as long as it shows: the browser's own Save dialog has no
  // place over a page that is saving, has just saved, or can't be saved
  // yet. With no bar the browser keeps the key.
  useEffect(() => {
    if (!shown) return
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey || e.key.toLowerCase() !== 's') return
      e.preventDefault()
      if (!document.querySelector('dialog[open], [role="dialog"]')) void saveAll()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [shown])

  // What sits at the foot of the window keeps clear of the bar: a toast rises
  // above it, and a field that takes the focus scrolls to above it.
  useEffect(() => {
    const stack = slot?.parentElement
    if (!shown || !stack) return
    const root = document.documentElement
    const set = () => {
      root.style.setProperty('--save-bar-rise', `${stack.offsetHeight}px`)
      root.style.scrollPaddingBottom = `${stack.offsetHeight}px`
    }
    set()
    const watch = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(set)
    watch?.observe(stack)
    return () => {
      watch?.disconnect()
      root.style.removeProperty('--save-bar-rise')
      root.style.scrollPaddingBottom = ''
    }
  }, [shown, slot])

  const drawn = bar && (
    <div className="pointer-events-none md:pb-4">
      <div
        ref={wrap}
        style={column}
        className="max-md:ml-0! max-md:w-full!"
        onPointerDown={(e) => { focus.current.pointerAt = e.timeStamp }}
        onFocus={(e) => {
          const f = focus.current
          if (!f.inside) f.from = e.timeStamp - f.pointerAt > POINTER_MS && e.relatedTarget instanceof HTMLElement ? e.relatedTarget : null
          f.inside = true
        }}
        onBlur={(e) => { focus.current.inside = e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget) }}
      >
        <TheBar bar={bar} />
      </div>
    </div>
  )
  return (
    <>
      <div ref={rule} aria-hidden="true" />
      {/* Always here, so a screen reader hears each change without the focus moving. */}
      <p role="status" className="sr-only">{bar?.announce}</p>
      {slot ? createPortal(drawn, slot) : drawn}
      <LeaveDrafts names={open.map((d) => d.name)} guarded={open.some((d) => d.guarded)} cantSave={cantSave(drafts)} save={saveAll} />
    </>
  )
}

/** The page's column, as the bar's left edge and width, kept up to date. */
function useColumn(rule: React.RefObject<HTMLDivElement | null>, measured: boolean) {
  const [column, setColumn] = useState<{ marginLeft: number; width: number } | undefined>(undefined)
  useEffect(() => {
    const el = rule.current
    if (!measured || !el) return
    const set = () => {
      const { left, width } = el.getBoundingClientRect()
      setColumn((was) => (was && was.marginLeft === left && was.width === width ? was : { marginLeft: left, width }))
    }
    set()
    const watch = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(set)
    watch?.observe(el)
    window.addEventListener('resize', set)
    return () => { watch?.disconnect(); window.removeEventListener('resize', set) }
  }, [rule, measured])
  return column
}

function act(a: BarAct) {
  if (a === 'discard') return discardAll()
  if (a === 'got-it') return dismissSaved()
  if (a === 'save' || a === 'retry') return void saveAll()
  void takeFix(a.fix)
}

function TheBar({ bar }: { bar: Bar }) {
  const { away, confirmed } = useAway()
  // Saved goes after a moment, but not from under the pointer: it looks again a moment later.
  const root = useRef<HTMLDivElement>(null)
  const passing = bar.tone === 'ok' && bar.buttons.length === 0
  useEffect(() => {
    if (!passing) return
    const timer = window.setInterval(() => {
      // Only a pointer that hovers counts: after a tap, a touch screen keeps the bar "hovered" until the next tap.
      const under = window.matchMedia?.('(hover: hover)').matches && root.current?.matches(':hover')
      if (!under) dismissSaved()
    }, SAVED_MS)
    return () => window.clearInterval(timer)
  }, [passing, bar.what])
  const lock = bar.guarded && away && !confirmed
  return (
    <div
      ref={root}
      role="region"
      aria-label={bar.head}
      className={`settings-fade pointer-events-auto flex flex-col gap-x-3.5 gap-y-2 border-t px-4 py-2.5 text-sm shadow-[0_-8px_30px_rgba(0,0,0,.45)] md:flex-row md:flex-wrap md:items-center md:rounded-xl md:border md:py-2.5 md:pr-3 md:pl-[18px] md:shadow-[0_18px_40px_rgba(0,0,0,.6)] ${look[bar.tone]}`}
    >
      {/* Drawn anew with each look: an alert is announced when it is put on the page, not when a role is added to what was there. */}
      <div key={bar.tone} role={bar.tone === 'err' ? 'alert' : undefined} className="min-w-0 md:flex-[1_1_12rem]">
        <b className={`mr-2 inline-flex items-baseline gap-1.5 font-semibold ${bar.short ? 'max-md:hidden' : ''}`}>
          {bar.busy && <Spinner />}
          {bar.tone === 'ok' && <DoneTick />}
          {bar.head}
        </b>
        {bar.short && <b className="mr-2 font-semibold md:hidden">{bar.short}</b>}
        {' '}
        {bar.what && <span className={bar.short ? 'max-md:hidden' : ''}>{bar.what}</span>}
      </div>
      {bar.why && <span className="text-orange-800">{bar.why}</span>}
      {lock && <GuardedCaption className="text-yellow-800!" />}
      {bar.buttons.length > 0 && (
        <div className="flex gap-2 md:ml-auto md:flex-none">
          {/* By place, so Save is the same button when it turns into Try again, and keeps the focus. */}
          {bar.buttons.map((b, i) => <BarButtonView key={i} button={b} lock={!!b.guarded && lock} />)}
        </div>
      )}
    </div>
  )
}

function BarButtonView({ button, lock }: { button: BarButton; lock: boolean }) {
  return (
    // Off is said, not set: a button that is disabled while it holds the focus drops it.
    <button
      type="button"
      aria-disabled={button.disabled || undefined}
      aria-busy={button.busy || undefined}
      onClick={() => { if (!button.disabled) act(button.act) }}
      className={`inline-flex min-h-[44px] flex-1 items-center justify-center gap-1.5 rounded-md border px-3.5 whitespace-nowrap aria-disabled:cursor-not-allowed aria-disabled:opacity-55 md:min-h-[36px] md:flex-none ${button.primary ? 'border-brand bg-brand font-semibold text-white' : 'border-neutral-400 bg-white text-neutral-900'}`}
    >
      {button.busy ? <Spinner /> : lock && <LockIcon />}
      {button.label}
      {lock && <span className="sr-only"> (asks for your password)</span>}
    </button>
  )
}

/**
 * The leave check on a page with drafts, made from the list the save bar
 * keeps: it names what isn't saved, and can save it. Save and leave leaves
 * only when every draft saved; when one is refused the page stays, and the
 * bar says why. While the drafts can't be sent as they are, it is off and
 * says why. A task keeps `LeaveCheck`: a step half filled in can't be saved.
 */
function LeaveDrafts({ names, guarded, cantSave, save }: { names: string[]; guarded?: boolean; cantSave?: string; save: () => Promise<boolean> }) {
  const when = names.length > 0
  const [saving, setSaving] = useState(false)
  const blocker = useBlocker({
    shouldBlockFn: ({ current, next }) => shouldAskToLeave(when, current.pathname, next.pathname),
    enableBeforeUnload: when,
    withResolver: true,
  })
  // Nothing is unsaved any more: Save and leave went through, or a save that was on its way when the
  // person turned to go has landed. Either way there is nothing left to ask, and they go where they meant to.
  const asked = blocker.status === 'blocked'
  const proceed = blocker.proceed
  useEffect(() => {
    if (asked && !when) proceed?.()
  }, [asked, when, proceed])
  if (!asked || !when) return null
  const words = leaveWords(names)
  const close = () => { if (!saving) blocker.reset() }
  const saveAndLeave = async () => {
    setSaving(true)
    const saved = await save()
    setSaving(false)
    if (!saved) blocker.reset()
  }
  return (
    <Dialog title={words.title} onClose={close} width="max-w-[34rem]">
      <div className="px-6 pt-2 pb-6">
        <p className="text-sm text-neutral-300">{words.body}</p>
        {cantSave && <p className="mt-2 text-sm text-warn">{cantSave}</p>}
        <div className="mt-5 flex flex-col-reverse gap-3 border-t border-line pt-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-end">
          {guarded && <GuardedCaption className="sm:order-last sm:basis-full sm:text-right" />}
          <Button onClick={close} disabled={saving}>Keep editing</Button>
          <Button onClick={() => blocker.proceed()} disabled={saving}>Leave without saving</Button>
          <Button variant="primary" guarded={guarded} busy={saving} busyLabel="Saving…" disabled={!!cantSave} onClick={() => void saveAndLeave()}>Save and leave</Button>
        </div>
      </div>
    </Dialog>
  )
}
