import type { ReactNode } from 'react'
import { LeaveCheck } from '../../components/settings/Dialogs'
import { FlowFrame, type FooterAction } from '../../components/settings/Flow'
import { HrefLink } from '../../components/settings/Frame'
import type { LiveSetupStep } from '../../lib/liveTVSettingsRules'
import { leaveWords, setupExit, setupHref, setupPhoneLine, stepperSteps, type SetupFacts, type Typed } from '../../lib/setupRules'
import type { SetupContext } from './move'

/**
 * Setup in the frame every Settings task uses: Exit to Setup & features
 * (none on step one until there is something to watch), the numbered steps,
 * Back naming the step it goes to, Skip for now with what it costs, and one
 * filled button that names what it does.
 */
export function SetupFrame({ ctx, title, lede, help, back, skip, skipCaption, next, finished, children, wide, ownForms }: {
  ctx: SetupContext
  title: ReactNode
  lede?: ReactNode
  help?: ReactNode
  back?: FooterAction
  skip?: FooterAction
  /** What skipping costs, beside Skip for now. */
  skipCaption?: ReactNode
  next?: FooterAction
  finished?: boolean
  children?: ReactNode
  wide?: boolean
  /** Step one's cards are forms of their own, so the frame draws none around them. */
  ownForms?: boolean
}) {
  const exit = setupExit(ctx.saved ?? ctx.plan)
  // The last screen draws every step, ticked or skipped, as a finished flow's does.
  const current = ctx.step === 'done' ? ctx.plan.steps[ctx.plan.steps.length - 1].key : ctx.step
  return (
    <FlowFrame
      tab="general"
      crumbs={[{ label: 'Set up your server' }]}
      exit={exit}
      steps={stepperSteps(ctx.plan, ctx.step, ctx.facts)}
      current={current}
      stepHref={(key) => setupHref(key as LiveSetupStep)}
      phoneLine={setupPhoneLine(ctx.plan, ctx.step)}
      doneAfterSteps
      keptOut={{
        kept: ['Steps that had already saved stay saved.', 'Nothing on this step was saved.'],
        carryOn: ['Carry on from your home network or tailnet. Setup & features will offer to continue.'],
      }}
      title={title}
      lede={lede}
      help={help}
      back={back}
      skip={skip}
      extra={skipCaption ? <span className="order-first basis-full text-[12.5px] leading-snug text-neutral-400 sm:order-none sm:max-w-[27rem] sm:basis-auto sm:text-right">{skipCaption}</span> : undefined}
      next={next}
      finished={finished ? 'ok' : undefined}
      wide={wide}
      ownForms={ownForms}
      forMembers={{ body: <ForMembers />, next: { label: 'Go to Home', href: '/' } }}
    >
      {children}
    </FlowFrame>
  )
}

/**
 * Setup's one leave rule: any way off a step that would lose something typed
 * and not saved asks first, to another step (Skip for now, Back, the steps
 * above, the browser's Back) as well as out of setup (Exit, a link, a
 * reload, closing the tab). A move made once it is saved passes.
 */
export function SetupLeaveCheck({ when, step, facts, typed }: { when: boolean; step: 'sources' | 'tmdb' | 'subtitles'; facts?: SetupFacts; typed: Typed }) {
  return <LeaveCheck when={when} bySearch words={(to) => leaveWords(step, facts, typed, to.pathname === '/setup')} />
}

/** Someone who isn't an admin: setup is an admin's, and their own settings are elsewhere, as Settings says. */
export function ForMembers() {
  return (
    <div className="rounded-xl border border-line bg-surface p-5">
      <p>Only admins can change the server’s settings.</p>
      <p className="mt-2 text-sm text-neutral-400">
        Your own settings are under <HrefLink href="/settings/playback" className="text-neutral-200 underline">Playback</HrefLink>,{' '}
        <HrefLink href="/settings/subtitles" className="text-neutral-200 underline">Audio &amp; subtitles</HrefLink> and{' '}
        <HrefLink href="/settings/account" className="text-neutral-200 underline">Account &amp; devices</HrefLink>.
      </p>
    </div>
  )
}
