import { useQuery } from '@tanstack/react-query'
import { featuresSeenQuery } from '../../api/features'
import { serverQuery } from '../../api/queries'
import { FEATURES } from '../../lib/features'
import { isNew, newEntries } from '../../lib/featuresSeen'
import type { SettingsTab } from '../../lib/settingsRoutes'

/**
 * Which tabs carry the gold New mark for this admin: Setup & features while
 * any entry is New, and an entry's own tabs while it is. Only admins have a
 * record of what they have seen, so nobody else sees a mark.
 */
export function useNewMarks(admin: boolean): Partial<Record<SettingsTab, boolean>> {
  const seen = useQuery({ ...featuresSeenQuery, enabled: admin })
  const server = useQuery(serverQuery)
  if (!admin || !seen.data) return {}
  const running = server.data?.version
  const marks: Partial<Record<SettingsTab, boolean>> = {}
  if (newEntries(FEATURES, seen.data, running).length) marks.features = true
  for (const e of FEATURES) {
    if (!isNew(e.since, seen.data, running)) continue
    for (const t of e.tabs) marks[t] = true
    // AI features are also each person's own tab.
    if (e.id === 'ai') marks.ai = true
  }
  return marks
}
