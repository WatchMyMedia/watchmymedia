// The "New" mark beside Settings' two AI tabs: there until this browser
// has opened the tab once, so it marks what is new without staying for good.

export type AITab = 'ai' | 'server-ai'

const KEY = 'wmm.ai.tabsSeen'

type Store = Pick<Storage, 'getItem' | 'setItem'>

export function seenAITabs(store: Store | undefined): Record<AITab, boolean> {
  try {
    const raw = JSON.parse(store?.getItem(KEY) ?? '{}') as Partial<Record<AITab, unknown>>
    return { ai: raw.ai === true, 'server-ai': raw['server-ai'] === true }
  } catch {
    return { ai: false, 'server-ai': false }
  }
}

/** Notes a tab as opened; the same value back when it was already. */
export function markAITabSeen(store: Store | undefined, tab: AITab): Record<AITab, boolean> {
  const seen = seenAITabs(store)
  if (seen[tab]) return seen
  const next = { ...seen, [tab]: true }
  try {
    store?.setItem(KEY, JSON.stringify(next))
  } catch {
    // Private windows may refuse: the mark then shows again next visit.
  }
  return next
}
