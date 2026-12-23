import { useQuery } from '@tanstack/react-query'
import { Outlet, useRouterState } from '@tanstack/react-router'
import { liveActivityQuery } from '../../api/activity'
import { liveTVActivityQuery, liveTVCapabilitiesQuery } from '../../api/queries'
import { ActivityHead, type ActivityTab } from '../../components/activity/ActivityHead'
import { adminAwayWording } from '../../lib/adminAway'
import { useSettingsAccess } from '../settings/shared'
import { useActivityAdmin, useActivityManage } from './shared'

/** The tabs in order. `under` are the addresses a tab stays lit for; `admins` ones are only theirs. */
const TABS: readonly { to: ActivityTab['to']; label: string; under?: readonly string[]; admins?: boolean }[] = [
  { to: '/activity', label: 'Now playing' },
  // What Plex brought across is History's other source.
  { to: '/activity/history', label: 'History', under: ['/activity/history', '/activity/plex-history'] },
  { to: '/activity/stats', label: 'Stats', under: ['/activity/stats'] },
  { to: '/activity/users', label: 'People', under: ['/activity/users'], admins: true },
  { to: '/activity/downloads', label: 'Downloads', under: ['/activity/downloads'], admins: true },
]

/** One viewing and one person are pages inside a tab, with a trail of their own in place of the tabs. */
const INSIDE = /^\/activity\/(history|users)\/[^/]/

/** Activity: Now playing, History, Stats, and for admins People and Downloads, each its own route under one head. */
export function ActivityLayout() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  return (
    <>
      {!INSIDE.test(path) && <SectionHead path={path} />}
      <Outlet />
    </>
  )
}

function SectionHead({ path }: { path: string }) {
  const admin = useActivityAdmin()
  const manage = useActivityManage()
  const { adminLimit } = useSettingsAccess()
  const live = useQuery(liveActivityQuery)
  const caps = useQuery(liveTVCapabilitiesQuery)
  const liveTV = useQuery({ ...liveTVActivityQuery, enabled: !!caps.data?.enabled && !!caps.data.allowed })
  const watching = (live.data?.plays.length ?? 0) + (liveTV.data?.items.length ?? 0)
  const tabs = TABS.filter((t) => admin || !t.admins).map((t) => ({
    to: t.to,
    label: t.label,
    on: t.under ? t.under.some((u) => path.startsWith(u)) : path.replace(/\/$/, '') === t.to,
    count: t.under ? undefined : watching,
  }))
  // Now playing can be shown to the whole household, by a setting only admins are told of.
  const note = admin || path.replace(/\/$/, '') === '/activity' ? undefined : 'Only you and this server’s admins can see this.'
  return (
    <>
      <ActivityHead title={admin ? 'Activity' : 'Your activity'} tabs={tabs} note={note} />
      {/* Admins away from home read everything; the actions need home. */}
      {admin && !manage && <p className="mt-3 text-[13px] text-neutral-400">{adminAwayWording(adminLimit ?? 'network').long}</p>}
    </>
  )
}
