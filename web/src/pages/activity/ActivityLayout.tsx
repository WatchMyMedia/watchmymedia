import { Outlet, useRouterState } from '@tanstack/react-router'
import { ActivityHead, type ActivityTab } from '../../components/activity/ActivityHead'
import { useLiveNow } from '../../components/activity/useLiveNow'
import { adminAwayWording } from '../../lib/adminAway'
import { useSettingsAccess } from '../settings/shared'
import { useActivityAdmin, useActivityManage } from './shared'

/** The tabs in order. `under` are the addresses a tab stays lit for; `admins` ones are only theirs, and `manage` ones too, where server settings open. */
const TABS: readonly { to: ActivityTab['to']; label: string; under?: readonly string[]; admins?: boolean; manage?: boolean }[] = [
  { to: '/activity', label: 'Now playing' },
  // What Plex brought across is History's other source.
  { to: '/activity/history', label: 'History', under: ['/activity/history', '/activity/plex-history'] },
  { to: '/activity/stats', label: 'Stats', under: ['/activity/stats'] },
  { to: '/activity/users', label: 'People', under: ['/activity/users'], admins: true },
  { to: '/activity/devices', label: 'Devices', under: ['/activity/devices'], admins: true },
  { to: '/activity/downloads', label: 'Downloads', under: ['/activity/downloads'], admins: true },
  { to: '/activity/log', label: 'Log', under: ['/activity/log'], manage: true },
]

/** One title of the library's, in Stats, which is everyone's too though its tab is a member's. */
const TITLE = /^\/activity\/stats\/titles\/[^/]/
/** One viewing, one person, one device and one title are pages inside a tab, with a trail of their own in place of the tabs; all but the first are only an admin's to open. */
const inside = (path: string, admin: boolean) => /^\/activity\/history\/[^/]/.test(path) || (admin && (/^\/activity\/(users|devices)\/[^/]/.test(path) || TITLE.test(path)))

/** Activity: Now playing, History, Stats, and for admins People, Devices, Downloads and the server's Log, each its own route under one head. */
export function ActivityLayout() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  const admin = useActivityAdmin()
  return (
    <>
      {!inside(path, admin) && <SectionHead path={path} admin={admin} />}
      <Outlet />
    </>
  )
}

function SectionHead({ path, admin }: { path: string; admin: boolean }) {
  const manage = useActivityManage()
  const { adminLimit } = useSettingsAccess()
  const { plays, sessions } = useLiveNow()
  const watching = plays.length + sessions.length
  const tabs = TABS.filter((t) => (admin || !t.admins) && (manage || !t.manage)).map((t) => ({
    to: t.to,
    label: t.label,
    // A member at a title's address is in none of their own tabs.
    on: t.under ? t.under.some((u) => path.startsWith(u)) && !TITLE.test(path) : path.replace(/\/$/, '') === t.to,
    count: t.under ? undefined : watching,
  }))
  // Said of a member's own pages. Not of Now playing, which a setting only admins are told of can show the
  // whole household, nor of an address that isn't theirs to open, which has no tab here and nothing to see.
  const note = !admin && tabs.some((t) => t.on && t.to !== '/activity') ? 'Only you and this server’s admins can see this.' : undefined
  return (
    <>
      <ActivityHead tabs={tabs} note={note} />
      {/* Admins away from home read everything; the actions need home. */}
      {admin && !manage && <p className="mt-3 text-[13px] text-neutral-400">{adminAwayWording(adminLimit ?? 'network').long}</p>}
    </>
  )
}
