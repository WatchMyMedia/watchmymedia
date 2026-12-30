import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { useAuth } from '../../authContext'
import { useNextBasic } from '../features/nextBasic'
import { exitFor, finishedFor, originFrom, type FlowOrigin } from '../../lib/flowOrigin'
import { adminAwayWording } from '../../lib/adminAway'
import { phoneStepLine, stepStates, type FlowStep } from '../../lib/flowSteps'
import { parentOf, parseSettingsPath, tabInfo, type Crumb, type SettingsTab } from '../../lib/settingsRoutes'
import { AwayChips, Breadcrumb, Button, GuardedCaption, HrefLink, Help, Outcome } from './Frame'
import { useGo, usePrefersReducedMotion } from './hooks'
import { Icon } from '../Icon'

export type FooterAction = {
  label: ReactNode
  /** A link to another step or page… */
  href?: string
  /** …or something to run. The primary action runs on Enter too. */
  onClick?: () => void
  guarded?: boolean
  busy?: boolean
  busyLabel?: ReactNode
  disabled?: boolean
  /** Why it is off, said beside it. */
  reason?: ReactNode
  variant?: 'primary' | 'secondary' | 'danger'
  /** It goes on to another task: an arrow after its words. */
  onward?: boolean
}

// A flow whose steps each draw a frame of their own mounts a new frame at
// each step, and a new frame's first render can't see the last one's step.
// Each frame says here which step of which flow it shows; the next frame
// reads it while it renders, before the last one's cleanup clears it, so
// the step still slides the way it went and focus still moves to its
// heading. Leaving the flow clears it, so coming back moves nothing.
let shown: { flow: string; index: number } | null = null

// Where a task was opened from (`?from=features`, `?from=setup`), held the
// same way while its steps go on in the tab, so a step's address needn't
// carry it: a flow that goes on to another flow of its tab keeps it too.
// Leaving the tab's flows drops it. A reload keeps it for the task it was in.
let origin: { tab: SettingsTab; origin: FlowOrigin } | null = null
const ORIGIN_KEY = 'wmm.flowOrigin'

function keptOrigin(tab: SettingsTab, task: string): FlowOrigin | null {
  if (origin?.tab === tab) return origin.origin
  try {
    const kept = JSON.parse(window.sessionStorage.getItem(ORIGIN_KEY) ?? 'null') as { tab?: string; task?: string; origin?: string } | null
    if (kept?.tab === tab && kept.task === task && (kept.origin === 'features' || kept.origin === 'setup')) return kept.origin
  } catch { /* no storage: the address alone says */ }
  return null
}

function useFlowOrigin(tab: SettingsTab): FlowOrigin | null {
  const location = useRouterState({ select: (s) => ({ search: s.location.searchStr, path: s.location.pathname }) })
  const task = parseSettingsPath(location.path)?.task ?? ''
  const fromAddress = originFrom(location.search)
  const [held] = useState(() => fromAddress ?? keptOrigin(tab, task))
  const from = fromAddress ?? held
  useEffect(() => {
    if (!from) return
    const mine = { tab, origin: from }
    origin = mine
    try { window.sessionStorage.setItem(ORIGIN_KEY, JSON.stringify({ tab, task, origin: from })) } catch { /* nothing kept */ }
    return () => {
      if (origin !== mine) return
      origin = null
      try { window.sessionStorage.removeItem(ORIGIN_KEY) } catch { /* nothing kept */ }
    }
  }, [tab, task, from])
  return from
}

/**
 * A focused task: the bar with Exit, the
 * breadcrumb and the away chips; the stepper (a progress line on phones);
 * the step's title and why; the fields with help beside them; and the footer
 * with Back, Skip for now and one filled button that names its action.
 *
 * A one-step task leaves out `steps` and gets Cancel and Save in the footer.
 * The page's Settings sidebar and app bar are not drawn while it is open.
 */
export function FlowFrame({
  tab, crumbs, steps, current, stepHref, title, lede, finished, help, back, skip, next, extra, children, wide, keptOut, forMembers, whenClosed, leaving, arrived, exit: exitTo, phoneLine, doneAfterSteps,
}: {
  tab: SettingsTab
  crumbs: Crumb[]
  steps?: readonly FlowStep[]
  current?: string
  /** Finished steps are links back to themselves. */
  stepHref?: (key: string) => string
  title: ReactNode
  lede?: ReactNode
  /** The finished screen: a tick, or ! when it ended part-way. */
  finished?: 'ok' | 'partial'
  help?: ReactNode
  back?: FooterAction
  skip?: FooterAction
  next?: FooterAction
  /** More buttons in the footer, before the primary one. */
  extra?: ReactNode
  children?: ReactNode
  wide?: boolean
  /** What was kept when the gate closes in the middle. */
  keptOut?: { kept: ReactNode[]; carryOn: ReactNode[] }
  /** What someone who isn't an admin sees, for a page opened from elsewhere that an admin must answer. */
  forMembers?: { body: ReactNode; next: FooterAction }
  /** The footer's action for an admin the gate shuts out, in place of Back to Settings: a page an app opened offers Close. */
  whenClosed?: FooterAction
  /** Exit and the breadcrumb's links go through this instead, for a page that must end something first. */
  leaving?: (href: string) => void
  /**
   * For a task without steps whose screen changes by itself: set as a new
   * screen replaces another, and its heading then takes focus, unless focus
   * is on something still on the page.
   */
  arrived?: string
  /** Where Exit goes and what it names, in place of the breadcrumb's parent; null draws no Exit. */
  exit?: Crumb | null
  /** The finished screen comes after the last step rather than being it, so the last step is drawn as current until `finished`. */
  doneAfterSteps?: boolean
  /** The stepper's line on phones, in place of "Step 2 of 4 · …". */
  phoneLine?: string
}) {
  const auth = useAuth()
  const go = useGo()
  // Opened from Setup & features or from setup, Exit and a finished task's
  // last buttons go back there; the breadcrumb stays the task's own place.
  // An Exit the page gives (setup's own) wins, and null draws none.
  const from = useFlowOrigin(tab)
  const parent = parentOf(crumbs)
  const exit: { label: string; href: string } | null = exitTo === undefined ? exitFor(from, parent) : exitTo && { label: exitTo.label, href: exitTo.href ?? '/settings' }
  // A footer button that leaves the task (Cancel, back to the tab) goes where Exit goes.
  const backTo: FooterAction | undefined = back && from && exit && back.href === (parent.href ?? '/settings') ? { ...back, href: exit.href } : back
  const nextBasic = useNextBasic(!!finished && from === 'features', tab)
  const returning = finished ? finishedFor(from, tab, nextBasic) : null
  const server = tabInfo(tab).group === 'server'
  const isAdmin = auth.user?.isAdmin ?? false
  const closed = server && isAdmin && !auth.adminAllowed
  const member = server && !isAdmin
  const formId = useId()
  const heading = useRef<HTMLHeadingElement>(null)
  const reduced = usePrefersReducedMotion()
  const index = steps && current ? steps.findIndex((s) => s.key === current) : -1
  const flow = [tab, ...crumbs.map((c) => c.label)].join('\n')
  // Steps slide in the direction of travel; focus moves to the new step's
  // heading, from this frame's last step or the frame before it.
  const [travel, setTravel] = useState(() => {
    const from = shown?.flow === flow && index >= 0 && shown.index !== index ? shown.index : null
    return { index, direction: from === null ? '' : index > from ? 'settings-step-forward' : 'settings-step-back', moved: from !== null }
  })
  if (travel.index !== index) setTravel({ index, direction: index > travel.index ? 'settings-step-forward' : 'settings-step-back', moved: true })
  const direction = travel.direction
  // The step whose heading has had focus: none yet when this frame was handed a step.
  const focusedFor = useRef(travel.moved ? null : index)
  // The step's own part of the page, drawn afresh for each step.
  const stepBody = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (focusedFor.current === index) return
    focusedFor.current = index
    // A step whose field took focus as it was drawn (autoFocus) keeps it:
    // the field is where its typing goes. Only a step without one gets its heading.
    const now = document.activeElement
    if (now && now !== heading.current && stepBody.current?.contains(now)) return
    heading.current?.focus()
  }, [index])
  useEffect(() => {
    if (!arrived) return
    const now = document.activeElement
    if (now && now !== document.body && now.isConnected) return
    heading.current?.focus()
  }, [arrived])
  useEffect(() => {
    const mine = { flow, index }
    shown = mine
    return () => {
      if (shown === mine) shown = null
    }
  }, [flow, index])

  // The footer's filled button is the one Enter and a press run: a member's
  // and a shut-out admin's are the frame's own, never the page's step.
  const footerNext: FooterAction | undefined = member && forMembers ? forMembers.next : member || closed ? (closed && whenClosed) || { label: 'Back to Settings', href: '/settings' } : returning ? { label: returning.primary.label, href: returning.primary.href } : next
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!footerNext || footerNext.disabled || footerNext.busy) return
    if (footerNext.href) go(footerNext.href)
    else footerNext.onClick?.()
  }

  let body: ReactNode
  if (member) {
    body = forMembers?.body ?? <p className="rounded-xl border border-line bg-surface p-5">Only admins can change the server’s settings.</p>
  } else if (closed) {
    const words = adminAwayWording(auth.adminLimit ?? 'network')
    body = (
      <div className="space-y-5">
        <FinishedHead tone="partial" title="Server settings just closed for this browser" lede={words.long} />
        <Outcome
          changed={keptOut?.kept ?? ['Steps that had already saved stay saved.', 'Nothing on this step was saved.']}
          next={keptOut?.carryOn ?? [<>Carry on from your home network or tailnet. The {tabInfo(tab).label} page will offer to continue.</>]}
          titles={['What was kept', 'What to do']}
        />
      </div>
    )
  } else {
    body = (
      <div key={current} ref={stepBody} className={reduced ? '' : direction}>
        {finished ? (
          <FinishedHead tone={finished} title={title} lede={lede} headingRef={heading} />
        ) : (
          <>
            <h2 ref={heading} tabIndex={-1} className="text-xl font-semibold tracking-tight outline-none sm:text-[22px]">{title}</h2>
            {lede && <p className="mt-1.5 max-w-2xl text-neutral-400">{lede}</p>}
          </>
        )}
        {help ? (
          <div className="mt-6 grid items-start gap-8 lg:grid-cols-[minmax(0,1fr)_17rem]">
            <div className="min-w-0">{children}</div>
            <Help>{help}</Help>
          </div>
        ) : (
          <div className="mt-6">{children}</div>
        )}
      </div>
    )
  }

  return (
    <div className="flex min-h-screen flex-col bg-ground">
      <header className="sticky top-0 z-30 border-b border-line bg-surface/95 backdrop-blur">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-4 gap-y-1.5 px-4 py-2.5 md:px-7">
          {exit && (
            <HrefLink href={exit.href} onClick={leaving && ((e) => { e.preventDefault(); leaving(exit.href) })} className="inline-flex min-h-[40px] items-center gap-1.5 rounded-md pr-2 text-sm text-neutral-300 hover:text-neutral-100">
              <Icon name="close" size={16} />
              <span className="sm:hidden">Exit</span>
              <span className="hidden sm:inline">Exit to {exit.label}</span>
            </HrefLink>
          )}
          <Breadcrumb crumbs={crumbs} onFollow={leaving} className="order-3 basis-full sm:order-none sm:basis-auto sm:flex-1" />
          <span className="ml-auto sm:ml-0"><AwayChips /></span>
        </div>
      </header>
      {steps && steps.length > 1 && current && !member && <Stepper steps={steps} current={current} stepHref={finished || closed ? undefined : stepHref} phoneLine={phoneLine} finished={doneAfterSteps ? !!finished : undefined} />}
      <main className="mx-auto w-full max-w-6xl flex-1 px-4 pt-6 pb-10 md:px-7">
        <form id={formId} onSubmit={submit} noValidate className={wide ? '' : 'max-w-4xl'}>
          {body}
        </form>
      </main>
      {(back || skip || footerNext || extra || returning) && (
        <footer className="sticky bottom-0 z-20 border-t border-line bg-surface/95 backdrop-blur">
          <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-3 px-4 py-3 md:px-7">
            {backTo && !member && !closed && <FooterButton action={{ variant: 'secondary', ...backTo, label: <><Icon name="arrow-left" size={16} />{backTo.label}</> }} className="flex-1 sm:flex-none" />}
            <span className="hidden flex-1 sm:block" />
            {footerNext?.guarded && !member && !closed && <GuardedCaption className="order-first basis-full sm:order-none sm:max-w-[16rem] sm:basis-auto sm:text-right" />}
            {footerNext?.reason && footerNext.disabled && <span className="order-first basis-full text-[13px] text-warn sm:order-none sm:max-w-[18rem] sm:basis-auto sm:text-right">{footerNext.reason}</span>}
            {!member && !closed && (returning ? returning.second && <FooterButton action={{ variant: 'secondary', label: returning.second.label, href: returning.second.href }} className="flex-1 sm:flex-none" /> : extra)}
            {skip && !member && !closed && <FooterButton action={{ variant: 'secondary', ...skip }} className="flex-1 sm:flex-none" />}
            {footerNext && <FooterButton action={{ variant: 'primary', ...footerNext }} submitFor={footerNext.href ? undefined : formId} className="basis-full sm:basis-auto" />}
          </div>
        </footer>
      )}
    </div>
  )
}

function FooterButton({ action, submitFor, className = '' }: { action: FooterAction; submitFor?: string; className?: string }) {
  const go = useGo()
  return (
    <Button
      variant={action.variant}
      guarded={action.guarded}
      busy={action.busy}
      busyLabel={action.busyLabel}
      disabled={action.disabled}
      type={submitFor ? 'submit' : 'button'}
      form={submitFor}
      onClick={submitFor ? undefined : () => (action.href ? go(action.href) : action.onClick?.())}
      className={className}
    >
      {action.label}
      {action.onward && <Icon name="arrow-right" size={16} />}
    </Button>
  )
}

function FinishedHead({ tone, title, lede, headingRef }: { tone: 'ok' | 'partial'; title: ReactNode; lede?: ReactNode; headingRef?: React.Ref<HTMLHeadingElement> }) {
  return (
    <div className="flex items-start gap-3.5">
      <span aria-hidden="true" className={`grid h-10 w-10 shrink-0 place-items-center rounded-full border-[1.5px] text-xl font-bold ${tone === 'ok' ? 'border-emerald-800 bg-emerald-950/60 text-emerald-300' : 'border-orange-900 bg-orange-950/50 text-warn'}`}>
        {tone === 'ok' ? <Icon name="check" size={20} strokeWidth={2.6} /> : '!'}
      </span>
      <div className="min-w-0">
        <h2 ref={headingRef} tabIndex={-1} className="text-xl font-semibold tracking-tight outline-none sm:text-[22px]">{title}</h2>
        {lede && <p className="mt-1.5 max-w-2xl text-neutral-400">{lede}</p>}
      </div>
    </div>
  )
}

/** Numbered steps; finished ones are ticked links back. On phones, a
 * progress bar and "Step 2 of 4 · Libraries · next: Review". */
export function Stepper({ steps, current, stepHref, phoneLine, finished }: { steps: readonly FlowStep[]; current: string; stepHref?: (key: string) => string; phoneLine?: string; finished?: boolean }) {
  const states = stepStates(steps, current, finished)
  return (
    <div className="mx-auto w-full max-w-6xl px-4 pt-4 md:px-7">
      <div className="sm:hidden">
        <div className="flex gap-1" aria-hidden="true">
          {states.map((s, i) => <i key={i} className={`h-1 flex-1 rounded-full ${steps[i].skipped ? 'bg-line-2' : s === 'done' ? 'bg-emerald-400' : s === 'now' ? 'bg-accent' : 'bg-line-2'}`} />)}
        </div>
        <p className="mt-2 text-[13px] text-neutral-400">{phoneLine ?? phoneStepLine(steps, current)}</p>
      </div>
      <ol aria-label="Steps" className="hidden sm:flex">
        {steps.map((step, i) => {
          const state = states[i]
          const skipped = step.skipped && state === 'done'
          const mark = skipped ? '–' : state === 'done' ? <Icon name="check" size={14} strokeWidth={2.8} /> : String(i + 1)
          const label = state === 'done' && stepHref && i < steps.length - 1 ? (
            <HrefLink href={stepHref(step.key)} className="underline decoration-line-2 underline-offset-[3px] hover:text-neutral-100">{step.label}</HrefLink>
          ) : step.label
          return (
            <li key={step.key} aria-current={state === 'now' ? 'step' : undefined} className={`relative flex flex-1 flex-col items-center gap-1.5 px-1 text-center text-[13px] ${state === 'now' ? 'font-semibold text-neutral-100' : state === 'done' ? 'text-neutral-300' : 'text-neutral-500'}`}>
              {i > 0 && <span aria-hidden="true" className={`absolute top-3.5 right-1/2 h-[1.5px] w-full ${states[i - 1] === 'done' && !skipped ? 'bg-emerald-800' : 'bg-line-2'}`} />}
              <span aria-hidden="true" className={`relative z-10 grid h-7 w-7 place-items-center rounded-full border-[1.5px] text-[13px] font-semibold ${skipped ? 'border-line-2 bg-ground text-neutral-400' : state === 'done' ? 'border-emerald-800 bg-emerald-950 text-emerald-300' : state === 'now' ? 'border-accent bg-accent text-black' : 'border-line-2 bg-ground'}`}>{mark}</span>
              <span>
                <span className="sr-only">{skipped ? 'Skipped: ' : state === 'done' ? 'Done: ' : state === 'now' ? 'Current: ' : ''}</span>
                {label}
                {step.note && <small className="block text-[11.5px] font-normal text-neutral-500">{step.note}</small>}
                {step.guarded && <GuardedStepNote />}
              </span>
            </li>
          )
        })}
      </ol>
    </div>
  )
}

function GuardedStepNote() {
  return <AwayOnly><small className="block text-[11.5px] font-normal text-amber-300">asks for your password</small></AwayOnly>
}

function AwayOnly({ children }: { children: ReactNode }) {
  const auth = useAuth()
  const away = (auth.user?.isAdmin ?? false) && auth.adminAllowed && auth.onAdminNetwork === false
  return away ? children : null
}
