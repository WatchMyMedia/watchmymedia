import { describe, expect, it } from 'vitest'
import { markAITabSeen, seenAITabs } from './seen'

function memory(): Storage {
  const m = new Map<string, string>()
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v), removeItem: (k) => void m.delete(k), clear: () => m.clear(), key: () => null, length: 0 }
}

describe('the AI tabs’ New mark', () => {
  it('shows on both until each is opened, and stays gone', () => {
    const store = memory()
    expect(seenAITabs(store)).toEqual({ ai: false, 'server-ai': false })
    expect(markAITabSeen(store, 'ai')).toEqual({ ai: true, 'server-ai': false })
    expect(seenAITabs(store)).toEqual({ ai: true, 'server-ai': false })
  })

  it('reads nothing kept, or something broken, as not yet seen', () => {
    const store = memory()
    store.setItem('wmm.ai.tabsSeen', '{not json')
    expect(seenAITabs(store)).toEqual({ ai: false, 'server-ai': false })
    expect(seenAITabs(undefined)).toEqual({ ai: false, 'server-ai': false })
  })
})
