import { useCallback } from 'react'
import { useRouterState } from '@tanstack/react-router'

/**
 * Where a task was opened from (`?from=features`, `?from=setup`), carried
 * on the links between its own steps, so every step knows where Exit and
 * the last screen go back to. A link that already says where it is from
 * keeps its own.
 */
export function useKeepFrom() {
  const from = useRouterState({ select: (s) => new URLSearchParams(s.location.searchStr).get('from') })
  return useCallback((href: string) => withFrom(href, from), [from])
}

/** `href` with `from` added to its search, unless it has one or there is none to add. */
export function withFrom(href: string, from: string | null | undefined): string {
  if (!from || /[?&]from=/.test(href)) return href
  const hash = href.indexOf('#')
  const [path, frag] = hash < 0 ? [href, ''] : [href.slice(0, hash), href.slice(hash)]
  return `${path}${path.includes('?') ? '&' : '?'}from=${encodeURIComponent(from)}${frag}`
}

/** Where each `from` returns to: the page of features, and first-run setup's last step. */
export const FROM_RETURNS: Record<string, string> = {
  features: '/settings/features',
  setup: '/setup?step=transcode',
}

/**
 * Where a task's own way out goes (Leave it running, Cancel): back where it
 * was opened from, else `own`, the task's tab.
 */
export function useTaskReturn(own: string) {
  const from = useRouterState({ select: (s) => new URLSearchParams(s.location.searchStr).get('from') })
  return (from && FROM_RETURNS[from]) || own
}
