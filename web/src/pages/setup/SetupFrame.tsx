import type { ReactNode } from 'react'
import { markFeaturesSeen } from '../../api/setup'
import { FlowFrame, type FooterAction } from '../../components/settings/Flow'
import { useGo } from '../../components/settings/hooks'
import type { LiveSetupStep } from '../../lib/liveTVSettingsRules'
import { setupExit, setupHref, setupPhoneLine, stepperSteps } from '../../lib/setupRules'
import type { SetupContext } from './move'

/**
 * Setup in the frame every Settings task uses: Exit to Setup & features
 * (none on step one until there is something to watch), the numbered steps,
 * Back naming the step it goes to, Skip for now with what it costs, and one
 * filled button that names what it does. Leaving by Exit marks this
 * version's features seen, as finishing does.
 */
export function SetupFrame({ ctx, title, lede, help, back, skip, skipCaption, next, finished, children, wide }: {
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
}) {
  const go = useGo()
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
      leaving={(href) => {
        void markFeaturesSeen()
        go(href)
      }}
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
    >
      {children}
    </FlowFrame>
  )
}
