import { useEffect } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { markFeaturesSeen } from '../../api/features'
import { useAuth } from '../../authContext'
import { onFeaturesPage } from '../../lib/featuresSeen'

// The page is recorded as seen once it was drawn with something New on it,
// and only when it is left for somewhere else, the tab closed or reloaded:
// so the New marks stay while the admin reads them, going between Settings
// and its tab. One record a tab, kept outside React, since the page that
// was shown can be gone (Settings left) by the time it is sent.
let shown = false
let pending: number | undefined

function record(refresh: () => Promise<void>, keepalive = false) {
  if (!shown) return
  shown = false
  markFeaturesSeen({ page: true }, keepalive).then(() => refresh(), () => undefined)
}

/** The page says it is drawn, with something New for this admin on it. */
export function usePageShown(withNew: boolean) {
  useEffect(() => {
    if (withNew) shown = true
  }, [withNew])
}

/** Settings records the page as seen when it is left: for another address, by leaving Settings, or as the tab closes or reloads. */
export function useRecordSeenOnLeave() {
  const { refresh } = useAuth()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const on = onFeaturesPage(path)
  useEffect(() => {
    if (!on) record(refresh)
  }, [on, refresh])
  useEffect(() => {
    if (!on) return
    const hide = () => record(refresh, true)
    window.addEventListener('pagehide', hide)
    return () => window.removeEventListener('pagehide', hide)
  }, [on, refresh])
  // Leaving Settings. StrictMode ends and starts every effect once more
  // as it draws: the record waits a moment, and drawing again cancels it.
  useEffect(() => {
    window.clearTimeout(pending)
    return () => {
      pending = window.setTimeout(() => record(refresh), 0)
    }
  }, [refresh])
}

/** For tests: forgets what the last page drew. */
export function forgetShown() {
  shown = false
  window.clearTimeout(pending)
}
