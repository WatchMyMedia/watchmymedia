import { putAwayOf } from '../../api/features'
import { useAuth } from '../../authContext'
import { BASICS, isDone } from '../../lib/features'
import { fromFeatures, type NextBasic } from '../../lib/flowOrigin'
import type { SettingsTab } from '../../lib/settingsRoutes'
import { useNow } from '../useNow'
import { entryView, useReplies } from './replies'

/**
 * The first basic that isn't done or put away, for a task opened from Setup &
 * features to offer on its last screen. The basic the task belongs to is left
 * out: its reply may not have caught up with what the task just saved.
 */
export function useNextBasic(enabled: boolean, tab: SettingsTab): NextBasic | null {
  const auth = useAuth()
  const replies = useReplies(BASICS, enabled)
  const now = useNow()
  if (!enabled) return null
  const putAway = putAwayOf(replies.data.settings) ?? []
  for (const basic of BASICS) {
    if (basic.tabs.includes(tab) || putAway.includes(basic.id)) continue
    const view = entryView(basic, replies, now, auth.user?.id)
    if (view.kind !== 'state') return null
    if (isDone(view.state) || view.state.state === 'cant') continue
    if (!('task' in view.state)) continue
    // Setup's own step keeps setup's last screen: only a Settings task comes back to the page.
    return { label: `Next: ${basic.name}`, href: fromFeatures(view.state.task.href) }
  }
  return null
}
