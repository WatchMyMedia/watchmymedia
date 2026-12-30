import { useCallback } from 'react'
import { useRouterState } from '@tanstack/react-router'

/**
 * Where a task was opened from (`?from=features`, `?from=setup`), carried
 * on the links between its own steps, so every step knows where Exit and
 * the last screen go back to. A link that already says where it is from
 * keeps its own.
 */
export function useKeepFrom() {
  const from = useTaskFrom()
  return useCallback((href: string) => withFrom(href, from), [from])
}

/** The `from` in the address, when it is one these tasks know; any other is as none. */
export function useTaskFrom() {
  return useRouterState({ select: (s) => knownFrom(new URLSearchParams(s.location.searchStr).get('from')) })
}

/** `href` with `from` added to its search, unless it has one or there is none to add. */
export function withFrom(href: string, from: string | null | undefined): string {
  if (!from || /[?&]from=/.test(href)) return href
  const hash = href.indexOf('#')
  const [path, frag] = hash < 0 ? [href, ''] : [href.slice(0, hash), href.slice(hash)]
  return `${path}${path.includes('?') ? '&' : '?'}from=${encodeURIComponent(from)}${frag}`
}

/** Where each `from` returns to: the page of features, and first-run setup's last step. */
export const FROM_RETURNS: Readonly<Record<string, string>> = Object.freeze({
  features: '/settings/features',
  setup: '/setup?step=transcode',
})

/**
 * `from` when it names one of those, else null. Only the object's own
 * names count, so `constructor`, `__proto__` or `toString` in an address
 * are as no `from`.
 */
export function knownFrom(from: string | null | undefined): string | null {
  return from && Object.hasOwn(FROM_RETURNS, from) ? from : null
}

/** Where a task's way out goes for this `from`, else `own`. */
export function fromReturn(from: string | null | undefined, own: string): string {
  const known = knownFrom(from)
  return known ? FROM_RETURNS[known] : own
}

/**
 * Where a task's own way out goes (Leave it running, Cancel): back where it
 * was opened from, else `own`, the task's tab.
 */
export function useTaskReturn(own: string) {
  return fromReturn(useTaskFrom(), own)
}
