import { QueryClient, QueryObserver, type QueryObserverOptions } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { SCENE_KEPT_MS, sceneAskCount, sceneQuery, type SceneAnswer, type SceneAsk } from './ai'

// A question in the player costs a call. The same question at the same
// moment shows the answer kept for it; only Ask again, or a try that failed,
// asks anew.

const answer = { outcome: 'answer', text: 'Two people talk in a diner.', positionMs: 1_420_000 } as SceneAnswer
const failed = { outcome: 'failed', failure: { reason: 'provider', providerName: 'this server’s own model' }, positionMs: 1_420_000 } as SceneAnswer
const who = (over: Partial<SceneAsk> = {}): SceneAsk => ({ question: 'who', positionMs: 1_420_000, n: 0, ...over })
const key = (ask: SceneAsk) => sceneQuery(9, ask, {}).queryKey

describe('a question asked in the player', () => {
  it('is one moment within the same three seconds, and another moment past them', () => {
    expect(key(who({ positionMs: 1_421_900 }))).toEqual(key(who()))
    expect(key(who({ positionMs: 1_423_000 }))).not.toEqual(key(who()))
    expect(key(who({ question: 'happened' }))).not.toEqual(key(who()))
    expect(key(who({ n: 1 }))).not.toEqual(key(who()))
  })

  it('keeps its answer for half an hour after the sheet closes, and asks nothing when it is shown again', async () => {
    const qc = new QueryClient()
    const ask = vi.fn(async () => answer)
    const options = { ...sceneQuery(9, who(), {}), queryFn: ask } as unknown as QueryObserverOptions
    expect(options.gcTime).toBe(SCENE_KEPT_MS)
    expect(SCENE_KEPT_MS).toBe(30 * 60_000)
    const first = new QueryObserver(qc, options)
    const closed = first.subscribe(() => {})
    await vi.waitFor(() => expect(first.getCurrentResult().data).toEqual(answer))
    closed()
    // The sheet opens again on the same question at the same moment.
    const second = new QueryObserver(qc, { ...options, queryKey: key(who({ positionMs: 1_421_000 })) })
    const off = second.subscribe(() => {})
    expect(second.getCurrentResult().data).toEqual(answer)
    expect(ask).toHaveBeenCalledTimes(1)
    off()
  })
})

describe('sceneAskCount', () => {
  const ask = { question: 'who' as const, positionMs: 1_420_000 }
  const cached = (qc: QueryClient, n: number, data: SceneAnswer) => qc.setQueryData(key(who({ n })), data)

  it('starts at 0', () => {
    expect(sceneAskCount(new QueryClient(), 9, ask)).toBe(0)
  })

  it('shows the kept answer to the same question at the same moment, and asks anew only on Ask again', () => {
    const qc = new QueryClient()
    cached(qc, 0, answer)
    expect(sceneAskCount(qc, 9, ask)).toBe(0)
    expect(sceneAskCount(qc, 9, { ...ask, positionMs: 1_421_500 })).toBe(0)
    expect(sceneAskCount(qc, 9, ask, true)).toBe(1)
    // After Ask again's answer, that is the one kept.
    cached(qc, 1, answer)
    expect(sceneAskCount(qc, 9, ask)).toBe(1)
  })

  it('asks anew after a failure, which cost no answer', () => {
    const qc = new QueryClient()
    cached(qc, 0, failed)
    expect(sceneAskCount(qc, 9, ask)).toBe(1)
  })

  it('asks anew after a request that failed, and waits on one still asking', async () => {
    const qc = new QueryClient()
    await qc.prefetchQuery({ ...sceneQuery(9, who(), {}), queryFn: () => Promise.reject(new Error('offline')) })
    expect(sceneAskCount(qc, 9, ask)).toBe(1)
    const asking = new QueryClient()
    void asking.prefetchQuery({ ...sceneQuery(9, who(), {}), queryFn: () => new Promise<SceneAnswer>(() => {}) })
    expect(sceneAskCount(asking, 9, ask)).toBe(0)
  })

  it('counts each question, moment and file apart', () => {
    const qc = new QueryClient()
    cached(qc, 0, answer)
    cached(qc, 1, answer)
    expect(sceneAskCount(qc, 9, { ...ask, question: 'happened' })).toBe(0)
    expect(sceneAskCount(qc, 9, { ...ask, positionMs: 1_500_000 })).toBe(0)
    expect(sceneAskCount(qc, 10, ask)).toBe(0)
    expect(sceneAskCount(qc, 9, { question: 'own', text: 'Who is singing?', positionMs: 1_420_000 })).toBe(0)
  })
})
