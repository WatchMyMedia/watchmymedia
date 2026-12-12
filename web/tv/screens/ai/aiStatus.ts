import type { AIStatus } from '../../../src/api/ai'
import { aiState, hasFeature, type Feature } from '../../../src/lib/ai/words'
import { from44 } from '../../session/features'

// Whether the AI features are there for the person signed in, from the
// `ai` their auth/me carries (API level 44). A server below 44, or one with
// AI off, sends none, and then no screen changes: an entry point shows only
// for a feature the server says is the person's, never greyed out.

/** The person's AI status on the current server: none below API level 44, or while AI is off for the server. */
export function aiOf(me: { ai?: AIStatus } | null | undefined, apiLevel: number | undefined): AIStatus | undefined {
  if (!from44(apiLevel)) return undefined
  const ai = me?.ai
  return ai && aiState(ai) !== 'off' ? ai : undefined
}

/** Whether a feature's entry point shows. */
export function featureOn(status: AIStatus | undefined, feature: Feature): boolean {
  return hasFeature(status, feature)
}
