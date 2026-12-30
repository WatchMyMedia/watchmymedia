import { useNavigate } from '@tanstack/react-router'
import type { FooterAction } from '../../components/settings/Flow'
import type { LiveSetupStep } from '../../lib/liveTVSettingsRules'
import { backFrom, setupHref, stepAfter, type SetupFacts, type SetupPlan } from '../../lib/setupRules'

/** What every step knows: the path, the facts so far, and where it is. */
export type SetupContext = {
  plan: SetupPlan
  facts?: SetupFacts
  step: LiveSetupStep
  /** The path as saved, where step one shows the one its typed folders lead to: Exit goes by what is saved. */
  saved?: SetupPlan
}

/**
 * Moves between setup's steps, each at its own address, so Back and a reload
 * stay put. A move made once what was typed is saved passes the leave check;
 * any other (Skip for now) asks while something typed isn't saved.
 */
export function useSetupMove() {
  const navigate = useNavigate()
  return (step: LiveSetupStep, { saved = false }: { saved?: boolean } = {}) => void navigate({ to: '/setup', search: { step }, ignoreBlocker: saved })
}

/** Back to the step before, named; none on step one or the last screen. */
export function backTo(ctx: SetupContext): FooterAction | undefined {
  const back = ctx.step === 'done' ? null : backFrom(ctx.plan, ctx.step)
  return back ? { label: back.label, href: setupHref(back.key) } : undefined
}

/** The step after this one's name, for "Continue to …". */
export function nextLabel(ctx: SetupContext) {
  const next = stepAfter(ctx.plan, ctx.step)
  return { key: next, label: ctx.plan.steps.find((s) => s.key === next)?.label }
}

