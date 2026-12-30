import { useQuery } from '@tanstack/react-query'
import { useFeaturesSeen } from '../../api/features'
import { serverQuery } from '../../api/queries'
import { CARDS } from '../../lib/features'
import { isNew, newEntries } from '../../lib/featuresSeen'
import type { SettingsTab } from '../../lib/settingsRoutes'

/**
 * Which tabs carry the gold New mark for this admin: Setup & features while
 * any card is New, and while a card is, its own tabs and any other it is
 * set up on (`newOn`), from the same cards the page's New box lists. Only admins have a record of what they have
 * seen, so nobody else sees a mark.
 */
export function useNewMarks(admin: boolean): Partial<Record<SettingsTab, boolean>> {
  const seen = useFeaturesSeen()
  const server = useQuery(serverQuery)
  if (!admin || !seen) return {}
  const running = server.data?.version
  const marks: Partial<Record<SettingsTab, boolean>> = {}
  if (newEntries(CARDS, seen, running).length) marks.features = true
  for (const e of CARDS) {
    if (!isNew(e.since, seen, running)) continue
    for (const t of [...e.tabs, ...(e.newOn ?? [])]) marks[t] = true
  }
  return marks
}
