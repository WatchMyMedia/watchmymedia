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

// The one list of where a task goes back to. Only these names are read from
// an address: anything else in `from` (another word, `constructor`) is none.
const RETURNS: { readonly [O in FlowOrigin]: string } = { features: FEATURES_HREF, setup: SETUP_RETURN_HREF }

function isOrigin(from: string | null): from is FlowOrigin {
  return from !== null && Object.prototype.hasOwnProperty.call(RETURNS, from)
}

/** Where the address says the task was opened from, if anywhere. */
export function originFrom(search: string): FlowOrigin | null {
  const from = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search).get('from')
  return isOrigin(from) ? from : null
}

/** Where a task opened from `origin` goes back to once it is done; null for one opened from its tab. */
export function returnFor(origin: FlowOrigin | null): string | null {
  return origin ? RETURNS[origin] : null
}

/** An address with `?from=` added, for a task opened from the page or from setup; one that has its own keeps it, and none is added for null. */
export function withOrigin(href: string, origin: FlowOrigin | null): string {
  if (!origin || /[?&]from=/.test(href)) return href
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

type Link = { label: string; href: string }

/** The way back to where the task was opened from, as a button or a banner says it. */
export function wayBack(origin: FlowOrigin): Link {
  return origin === 'setup' ? { label: 'Continue to Video conversion', href: SETUP_RETURN_HREF } : { label: 'Back to Setup & features', href: FEATURES_HREF }
}

/**
 * A finished task's footer when it was opened from elsewhere. One that ended
 * as planned, whose own button only goes back to its tab, gets a new filled
 * button: from the page, on to the next basic that isn't done, or back to the
 * page, with the feature's tab as the second link; from setup, on to setup's
 * last step. One that ended part-way, or whose own button does something or
 * goes somewhere else (Retry import, Review 3 unmatched), keeps it, with the
 * way back beside it (`keep`). Null when the task was opened from its tab.
 */
export function finishedFor(origin: FlowOrigin | null, tab: SettingsTab, next: NextBasic | null, own: { partial: boolean; next?: { href?: string; onClick?: () => void }; hub: string }): { primary?: Link; second?: Link; keep?: true } | null {
  if (!origin) return null
  const button = own.next
  const plain = !own.partial && (!button || (!button.onClick && (!button.href || button.href === own.hub || button.href === settingsHref(tab))))
  if (!plain) return { keep: true, second: wayBack(origin) }
  if (origin === 'setup') return { primary: wayBack('setup') }
  return {
    primary: next ? { label: next.label, href: next.href } : wayBack('features'),
    second: { label: `Open ${tabInfo(tab).label}`, href: settingsHref(tab) },
  }
}

/** Only a button that names no place follows Exit; one that names where it goes ("Back to Transcoding") goes there. */
export function followsExit(label: unknown): boolean {
  return label === 'Cancel'
}
