import { useCallback, useEffect, useState } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { originFrom, returnFor, withOrigin, type FlowOrigin } from '../../lib/flowOrigin'
import { parseSettingsPath, type SettingsTab } from '../../lib/settingsRoutes'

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

export function useFlowOrigin(tab: SettingsTab): FlowOrigin | null {
  const location = useRouterState({ select: (s) => ({ search: s.location.searchStr, path: s.location.pathname }) })
  const task = parseSettingsPath(location.path)?.task ?? ''
  // Only a Settings task goes back: first-run setup, drawn in this frame, keeps its own last screen.
  const settings = location.path.startsWith('/settings/')
  const fromAddress = settings ? originFrom(location.search) : null
  const [held] = useState(() => (settings ? fromAddress ?? keptOrigin(tab, task) : null))
  const from = settings ? fromAddress ?? held : null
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

/** Where the task on screen was opened from, as its frame holds it, for what the task itself says and links to. */
export function useTaskOrigin(tab: SettingsTab): FlowOrigin | null {
  const location = useRouterState({ select: (s) => ({ search: s.location.searchStr, path: s.location.pathname }) })
  if (!location.path.startsWith('/settings/')) return null
  return originFrom(location.search) ?? keptOrigin(tab, parseSettingsPath(location.path)?.task ?? '')
}

/**
 * Where a task's own ending goes once it is done or left (a one-step task's
 * Save, Leave it running): back to the page or setup it was opened from,
 * else `own`, its tab.
 */
export function useTaskEnd(tab: SettingsTab): (own: string) => string {
  const from = useTaskOrigin(tab)
  return (own) => returnFor(from) ?? own
}

/** Adds where the task was opened from to a link to another of its steps, so a reload there, or the same step at another address, keeps it. */
export function useKeepOrigin(tab: SettingsTab): (href: string) => string {
  const from = useTaskOrigin(tab)
  return useCallback((href: string) => withOrigin(href, from), [from])
}
