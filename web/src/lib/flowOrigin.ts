// Where a Settings task goes back to when it was opened from somewhere that
// isn't its tab: Setup & features (`?from=features`) or first-run setup's
// Away from home step (`?from=setup`). The frame keeps it while the task's
// steps go on, so no task passes anything for it. The breadcrumb stays the
// task's real place.

import { settingsHref, tabInfo, type Crumb, type SettingsTab } from './settingsRoutes'

export type FlowOrigin = 'features' | 'setup'

export const FEATURES_HREF = '/settings/features'
/** Setup's last step, where a task opened from its step 4 returns. */
export const SETUP_RETURN_HREF = '/setup?step=transcode'

/** Where the address says the task was opened from, if anywhere. */
export function originFrom(search: string): FlowOrigin | null {
  const from = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search).get('from')
  return from === 'features' || from === 'setup' ? from : null
}

/** An address with `?from=` added, for a task opened from the page or from setup. */
export function withOrigin(href: string, origin: FlowOrigin): string {
  const [path, hash = ''] = href.split('#')
  const sep = path.includes('?') ? '&' : '?'
  return `${path}${sep}from=${origin}${hash ? `#${hash}` : ''}`
}

/** A task opened from Setup & features: a Settings address comes back to the page; others go as they are. */
export function fromFeatures(href: string): string {
  return href.startsWith('/settings/') ? withOrigin(href, 'features') : href
}

/** What Exit names and opens: one level up from the task, or where it was opened from. */
export function exitFor(origin: FlowOrigin | null, parent: Crumb): { label: string; href: string } {
  if (origin === 'features') return { label: 'Setup & features', href: FEATURES_HREF }
  if (origin === 'setup') return { label: 'setup', href: SETUP_RETURN_HREF }
  return { label: parent.label, href: parent.href ?? '/settings' }
}

/** The basic a finished task offers next: the first that isn't done or put away. */
export type NextBasic = { label: string; href: string }

/**
 * A finished task's footer when it was opened from elsewhere: its filled
 * button goes on to the next basic that isn't done, or back to the page,
 * with the feature's own tab as the second link; from setup, it goes on to
 * setup's last step. Null when the task was opened from its tab.
 */
export function finishedFor(origin: FlowOrigin | null, tab: SettingsTab, next: NextBasic | null): { primary: { label: string; href: string }; second?: { label: string; href: string } } | null {
  if (origin === 'setup') return { primary: { label: 'Continue to Video conversion', href: SETUP_RETURN_HREF } }
  if (origin !== 'features') return null
  return {
    primary: next ? { label: next.label, href: next.href } : { label: 'Back to Setup & features', href: FEATURES_HREF },
    second: { label: `Open ${tabInfo(tab).label}`, href: settingsHref(tab) },
  }
}
