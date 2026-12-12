import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback } from 'react'
import type { AIStatus } from '../../../src/api/ai'
import { isAIUnavailable, type Feature } from '../../../src/lib/ai/words'
import { useSession } from '../../app/hooks'
import { currentSource } from '../../session/peerRegistry'
import { meOn, ME_KEY } from '../../session/viewer'
import { aiOf, featureOn } from './aiStatus'

/**
 * The person's AI status on the current server (API level 44), from the
 * auth/me the shell already reads: undefined while AI is off, below 44, or
 * before it loads, so nothing shows until the server says so.
 */
export function useAIStatus(): AIStatus | undefined {
  const session = useSession()
  const me = useQuery(meOn(currentSource(session)))
  return aiOf(me.data, session.server.apiLevel)
}

/** Whether a feature's entry point shows on the current server. */
export function useFeature(feature: Feature): boolean {
  return featureOn(useAIStatus(), feature)
}

/**
 * After a refusal: when the server said the feature isn't the person's any
 * more (403 ai-unavailable), read auth/me and the AI replies again, so its
 * entry point goes. True when it was that.
 */
export function useAIRefused(): (error: unknown) => boolean {
  const qc = useQueryClient()
  return useCallback((error: unknown) => {
    if (!isAIUnavailable(error)) return false
    void qc.invalidateQueries({ queryKey: ME_KEY })
    void qc.invalidateQueries({ queryKey: ['ai'], predicate: (q) => q.queryKey[1] !== 'ask' && q.queryKey[1] !== 'scene' })
    return true
  }, [qc])
}
