import { useCallback, useMemo, useRef, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import { healthQuery, librariesQuery, serverQuery } from '../../api/queries'
import { settingsQuery } from '../../api/settings'
import { requestOptionsQuery } from '../../api/requests'
import { myPlexSendingQuery } from '../../api/plexSending'
import { shareSignInsQuery } from '../../api/shareSignIns'
import { useEventState } from '../../api/events'
import { useAuth } from '../../authContext'
import { useGuideExtras } from '../../components/liveTV/useGuideExtras'
import { useCanFollow } from '../../components/newEpisodeHooks'
import { revealSettingAgain, useRevealSetting } from '../../components/settings/reveal'
import { adminAwayWording } from '../../lib/adminAway'
import { settingsSearchGroups } from '../../lib/settingsIndex'
import { parseSettingsPath, settingsCrumbs, settingsHref, shownTabs, type SettingsCondition, type SettingsGroup, type SettingsTab } from '../../lib/settingsRoutes'
import { resultCount, searchGroups, typedWords, type GroupHit, type Marked } from '../../lib/settingsSearch'
import { soundAndSubtitlesOn } from '../../lib/sound'
import { Breadcrumb, HrefLink } from '../../components/settings/Frame'
import { SaveBarHost } from '../../components/settings/SaveBar'
import { MarkedText, SearchField } from './SettingsSearch'
import { HIT, moveThroughHits } from './settingsSearchKeys'
import { useSettingsAccess } from './shared'
import { Icon } from '../../components/Icon'
import { NewMark } from '../../components/Marks'
import { useNewMarks } from '../../components/features/useNewMarks'
import { useRecordSeenOnLeave } from '../../components/features/recordSeen'
import { canWebPush } from '../../lib/webPush'

type SettingsPath = `/settings/${SettingsTab}`
const tabPath = (tab: SettingsTab): SettingsPath => `/settings/${tab}`

/** A row of the sidebar: a tab, or, while searching, a tab with the matches on its page under it. */
type Row = { tab: SettingsTab; label: Marked; line?: Marked | null; hits?: GroupHit['items']; matched?: boolean }

/**
 * Settings: a tab per page, in a You group everyone has and a Server group
 * for admins. Phones show the tabs as a list on /settings and one page at a
 * time; wider screens keep the tabs beside the page and open on Playback.
 *
 * Each tab opens on its hub; pages under it keep the tabs beside them, and a
 * task's flow takes the whole window with its own Exit.
 *
 * Search settings, at the top of the tabs, filters them to the tabs and
 * settings that match what is typed. The text lasts while Settings is open,
 * across its pages and tasks, and goes when Settings is left.
 */
export function SettingsLayout() {
  const path = useRouterState({ select: (s) => s.location.pathname.replace(/\/$/, '') })
  const page = parseSettingsPath(path)
  const [query, setQuery] = useState('')
  useRevealSetting()
  if (page?.kind === 'flow') return <Outlet />
  return <SettingsWithTabs path={path} query={query} onQuery={setQuery} />
}

function SettingsWithTabs({ path, query, onQuery }: { path: string; query: string; onQuery: (q: string) => void }) {
  const { admin, adminLimit } = useSettingsAccess()
  const auth = useAuth()
  const index = path === '/settings'
  const page = parseSettingsPath(path)
  const hash = useRouterState({ select: (s) => s.location.hash })
  const libraries = useQuery({ ...librariesQuery, enabled: admin })
  const settings = useQuery({ ...settingsQuery, enabled: admin })
  const server = useQuery(serverQuery)
  const unmatched = libraries.data?.items.reduce((n, l) => n + l.unmatchedCount, 0) ?? 0
  const protection = settings.data?.challenge
  const options = useQuery(requestOptionsQuery)
  const canRequest = !!(options.data?.movies || options.data?.shows)
  const inbox = options.data?.inbox ?? 0
  // Following shows comes with API level 29.
  const follows = useCanFollow()
  const reminders = useGuideExtras()
  const sound = soundAndSubtitlesOn(server.data?.apiLevel)
  const passkeys = !!auth.passkeysOn
  // Sending to Plex is on for this person: You › Plex has their own switch.
  const mySending = useQuery(myPlexSendingQuery())
  const sending = !!mySending.data?.available
  // AI features are on for the server: the person's status is there (API level 44).
  const ai = !!auth.user?.ai
  // The server runs as a Windows service: Libraries lists its network sign-ins.
  const signIns = useQuery({ ...shareSignInsQuery, enabled: admin })
  const service = !!signIns.data?.service
  // Fix subtitle timing, on Audio & subtitles: the server says whether it is on (API level 54).
  const fixTiming = admin && settings.data?.subtitles?.fixTiming !== undefined
  // Even when WatchMyMedia is closed, on Notifications (API level 45).
  const push = canWebPush(server.data?.apiLevel)
  const holds = useCallback(
    (c: SettingsCondition) => ({ admin, follows, requests: canRequest, reminders, sound, passkeys, sending, ai, push, service, fixTiming })[c],
    [admin, follows, canRequest, reminders, sound, passkeys, sending, ai, push, service, fixTiming],
  )
  const marks = useNewMarks(admin)
  useRecordSeenOnLeave()

  const field = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLElement>(null)
  const searching = typedWords(query).length > 0
  const result = useMemo(() => searchGroups(settingsSearchGroups(holds), query), [holds, query])
  // An admin kept out away from home: how many matches the closed Server group holds.
  const closed = useMemo(() => {
    if (!adminLimit || !searching) return 0
    const groups = settingsSearchGroups((c) => c === 'admin' || holds(c)).filter((g) => shownTabs(() => true).some((t) => t.tab === g.id && t.group === 'server'))
    return searchGroups(groups, query).count
  }, [adminLimit, searching, holds, query])

  const extra: Partial<Record<SettingsTab, (current: boolean) => ReactNode>> = {
    inbox: () =>
      inbox > 0 && (
        <span title={`${inbox.toLocaleString()} waiting`} className="rounded-full bg-accent px-1.5 text-[11px] font-semibold text-black">
          {inbox.toLocaleString()}
        </span>
      ),
    // Problem reports still need an admin when no request backend is connected.
    // The Server group itself is restricted by useSettingsAccess.
    libraries: () =>
      unmatched > 0 && (
        <span title={`${unmatched.toLocaleString()} files need a match`} className="rounded-full bg-warn px-1.5 text-[11px] font-semibold text-black">
          {unmatched.toLocaleString()}
        </span>
      ),
    security: (current) => protection?.enabled && <span className={`text-xs font-medium ${current ? 'md:text-emerald-700' : ''} text-emerald-400`}>On</span>,
  }
  // New while an entry of Setup & features is new to this admin: the page itself, and the tabs each new entry is set up on, beside any count they show.
  for (const tab of Object.keys(marks) as SettingsTab[]) {
    const own = extra[tab]
    extra[tab] = (current) => <>{own?.(current)}<NewMark /></>
  }

  const tabs = shownTabs(holds)
  const plain = (label: string): Marked => ({ text: label, marks: [] })
  const rows = (group: SettingsGroup): Row[] => searching
    ? result.groups.filter((g) => tabs.find((t) => t.tab === g.id)?.group === group)
      .map((g) => ({ tab: g.id as SettingsTab, label: g.name, line: g.line, hits: g.items, matched: g.matched }))
    : tabs.filter((t) => t.group === group).map((t) => ({ tab: t.tab, label: plain(t.label) }))
  const you = rows('you')
  const serverRows = rows('server')

  // Wide screens show Setup & features to an admin on /settings itself, and Playback to anyone else, so that tab is the current one there.
  const isCurrent = (tab: SettingsTab) => (!index && page !== null && page.tab === tab) || (index && tab === (admin ? 'features' : 'playback'))
  const isOpen = (tab: SettingsTab, id: string) => page?.tab === tab && hash === id
  // Phones go back one level: from a page under a tab to the tab's hub.
  const up = page && page.kind === 'item' ? { label: page.label, href: settingsHref(page.tab) } : { label: 'Settings', href: '/settings' }
  const firstHit = () => list.current?.querySelector<HTMLElement>(`[${HIT}]`) ?? null
  const none = searching && result.count === 0 && closed === 0
  const member = !admin && !adminLimit

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-8 md:flex-row md:items-start md:gap-12">
      <aside className={`${index ? '' : 'hidden'} md:sticky md:top-20 md:-mx-1 md:block md:max-h-[calc(100dvh-6rem)] md:w-58 md:shrink-0 md:overflow-y-auto md:overscroll-contain md:px-1 md:pb-3`}>
        <h1 className="mb-4 text-2xl font-semibold tracking-tight md:px-3">Settings</h1>
        <SearchField value={query} onChange={onQuery} inputRef={field}
          onDown={() => firstHit()?.focus()}
          onEnter={() => firstHit()?.click()} />
        <p role="status" className={`px-1 md:px-3 ${!searching ? 'sr-only' : none ? 'pt-2 text-[14.5px] font-semibold text-neutral-100 [overflow-wrap:anywhere]' : 'min-h-6 pt-1 text-[12.5px] text-neutral-400'}`}>
          {!searching ? '' : none ? `No settings match “${query.trim()}”` : result.count ? resultCount(result.count) : ''}
        </p>
        {none && (
          <div className="px-1 pt-1 text-sm md:px-3">
            <p className="text-neutral-400">Search looks at the names of settings and the headings they sit under. Try another word, such as subtitles or password.</p>
            {member && <p className="mt-1.5 text-neutral-400">The server’s own settings are shown to admins only.</p>}
            <button type="button" onClick={() => { onQuery(''); field.current?.focus() }}
              className="mt-3 inline-flex min-h-[44px] items-center rounded-md border border-line-2 bg-surface-2 px-3.5 text-sm font-semibold text-neutral-100 hover:bg-surface">
              Clear search
            </button>
          </div>
        )}
        <nav ref={list} aria-label="Settings sections" className={`space-y-6 ${searching ? 'mt-2' : 'mt-5'}`} onKeyDown={(e) => moveThroughHits(e, list.current, field.current)}>
          {you.length > 0 && <TabGroup label="You" rows={you} isCurrent={isCurrent} isOpen={isOpen} extra={extra} searching={searching} />}
          {serverRows.length > 0 && <TabGroup label="Server" rows={serverRows} isCurrent={isCurrent} isOpen={isOpen} extra={extra} searching={searching} />}
          {adminLimit && (!searching || closed > 0) && (
            <div>
              <GroupLabel>Server</GroupLabel>
              <p className="flex gap-2.5 rounded-lg border border-line-2 p-3 text-sm text-neutral-400">
                <Icon name="lock" size={16} className="mt-0.5 shrink-0" />
                <span>
                  {closed > 0 && <b className="block font-semibold text-neutral-200">{closed.toLocaleString()} more in Server settings</b>}
                  {adminAwayWording(adminLimit).short}
                </span>
              </p>
            </div>
          )}
        </nav>
        {searching && result.count > 0 && (
          <p className="mt-4 hidden text-xs leading-7 text-neutral-400 md:block md:px-3">
            <Key label="Down"><Icon name="arrow-down" size={12} strokeWidth={2.6} /></Key> <Key label="Up"><Icon name="arrow-up" size={12} strokeWidth={2.6} /></Key> move · <Key>Enter</Key> opens · <Key>Esc</Key> clears
          </p>
        )}
        {!searching && <ServerCard name={settings.data ? settings.data.serverName || settings.data.serverNameDefault : undefined} />}
      </aside>
      <div className={`${index ? 'hidden md:block' : ''} min-w-0 flex-1`}>
        <HrefLink href={up.href} className="-ml-1.5 mb-2 inline-flex min-h-[44px] items-center gap-1 pr-2 text-sm text-neutral-300 hover:text-neutral-100 md:hidden">
          <Icon name="arrow-left" size={16} />
          {up.label}
        </HrefLink>
        <Outlet />
        <SaveBarHost />
      </div>
    </div>
  )
}

/**
 * Wraps a Server page: its content for admins the gate lets in, else why it
 * is not shown: the approved away wording for
 * an admin kept out, and one line for a member, with no form and no buttons.
 */

export function ServerOnly({ children, tab }: { children: ReactNode; tab?: SettingsTab }) {
  const { admin, adminLimit } = useSettingsAccess()
  const path = useRouterState({ select: (s) => s.location.pathname })
  if (admin) return children
  const page = parseSettingsPath(path)
  const crumbs = settingsCrumbs(tab ?? page?.tab ?? 'general')
  const title = crumbs[crumbs.length - 1].label
  return (
    <div>
      <Breadcrumb crumbs={crumbs} className="mb-3" />
      <h2 className="mb-6 text-[22px] font-semibold tracking-tight">{title}</h2>
      <div className="rounded-xl border border-line bg-surface p-5">
        {adminLimit ? (
          <>
            <p>{adminAwayWording(adminLimit).long}</p>
            <p className="mt-2.5 text-sm text-neutral-400">
              Playback, Audio &amp; subtitles and Account &amp; devices work from anywhere. So does reading{' '}
              <Link to="/activity" className="text-neutral-200 underline">Activity</Link>.
            </p>
          </>
        ) : (
          <>
            <p>Only admins can change the server’s settings.</p>
            <p className="mt-2 text-sm text-neutral-400">
              Your own settings are under <Link to="/settings/playback" className="text-neutral-200 underline">Playback</Link>,{' '}
              <Link to="/settings/subtitles" className="text-neutral-200 underline">Audio &amp; subtitles</Link> and{' '}
              <Link to="/settings/account" className="text-neutral-200 underline">Account &amp; devices</Link>.
            </p>
          </>
        )}
      </div>
    </div>
  )
}

function TabGroup({ label, rows, isCurrent, isOpen, extra, searching }: {
  label: string
  rows: Row[]
  isCurrent: (tab: SettingsTab) => boolean
  isOpen: (tab: SettingsTab, id: string) => boolean
  extra: Partial<Record<SettingsTab, (current: boolean) => ReactNode>>
  searching: boolean
}) {
  return (
    <div>
      <GroupLabel>{label}</GroupLabel>
      {/* Phones get rows to open, wider screens a column of tabs. */}
      <ul className="divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface md:space-y-0.5 md:divide-y-0 md:overflow-visible md:rounded-none md:border-0 md:bg-transparent">
        {rows.map((r) => {
          const current = isCurrent(r.tab)
          // A tab shown only as the parent of its settings is a link, but not a match the keys go to.
          const hit = searching && r.matched ? { [HIT]: '' } : {}
          return (
            <li key={r.tab}>
              <Link
                to={tabPath(r.tab)}
                {...hit}
                aria-current={current ? 'page' : undefined}
                className={`flex min-h-[52px] items-center gap-3 px-4 hover:bg-surface-2 md:min-h-[36px] md:rounded-lg md:px-3 ${
                  current ? 'md:bg-neutral-100 md:font-medium md:text-black md:hover:bg-neutral-100' : 'md:text-neutral-300 md:hover:text-neutral-100'
                }`}
              >
                <span className="flex min-w-0 flex-1 flex-col py-1">
                  <span><MarkedText value={r.label} current={current} /></span>
                  {r.line && <small className={`text-xs ${current ? 'text-neutral-400 md:text-neutral-600' : 'text-neutral-400'}`}><MarkedText value={r.line} current={current} /></small>}
                </span>
                {extra[r.tab]?.(current)}
                <Icon name="chev" size={16} className="text-neutral-500 md:hidden" />
              </Link>
              {r.hits && r.hits.length > 0 && (
                <ul className="pb-1.5 md:ml-5 md:mt-0.5 md:border-l md:border-line md:pb-0 md:pl-2">
                  {r.hits.map((h) => {
                    const open = isOpen(r.tab, h.id)
                    return (
                      <li key={h.id}>
                        <Link
                          to={tabPath(r.tab)}
                          hash={h.id}
                          hashScrollIntoView={false}
                          onClick={() => { if (open) revealSettingAgain() }}
                          {...{ [HIT]: '' }}
                          aria-label={`${h.name.text}, in ${r.label.text}`}
                          className={`flex min-h-[44px] flex-col justify-center py-1.5 pl-8 pr-4 text-[14.5px] leading-snug hover:bg-surface-2 md:min-h-0 md:rounded-md md:px-2.5 md:text-[13.5px] ${
                            open ? 'bg-surface-2 font-semibold text-neutral-100 md:ring-1 md:ring-line-2' : 'text-neutral-300 hover:text-neutral-100'
                          }`}
                        >
                          <span><MarkedText value={h.name} /></span>
                          {h.line && <small className="text-xs font-normal text-neutral-400"><MarkedText value={h.line} /></small>}
                        </Link>
                      </li>
                    )
                  })}
                </ul>
              )}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** A key to press; `label` names one drawn as a picture. */
function Key({ children, label }: { children: ReactNode; label?: string }) {
  return <kbd aria-label={label} className="inline-grid min-w-5 place-items-center rounded border border-line-2 bg-surface-2 px-1 font-mono text-[11px] text-neutral-300 align-[-0.25em] min-h-5">{children}</kbd>
}

function GroupLabel({ children }: { children: ReactNode }) {
  return <div className="px-1 pb-2 text-xs font-semibold uppercase tracking-wider text-neutral-400 md:px-3">{children}</div>
}

/** The server's name, version and live-update connection, under the tabs. */
function ServerCard({ name }: { name?: string }) {
  const health = useQuery(healthQuery)
  const { connected } = useEventState()
  if (!health.data) return null
  return (
    <div className="mt-6 rounded-lg border border-line p-3 text-xs text-neutral-400">
      <div className="flex items-center gap-2 font-medium text-neutral-200">
        <span aria-hidden="true" className="h-2 w-2 rounded-full bg-emerald-400" />
        {name || 'Server running'}
      </div>
      <div className="mt-0.5">
        Version {health.data.version} · <span className={connected ? '' : 'text-warn'}>events {connected ? 'connected' : 'reconnecting'}</span>
      </div>
    </div>
  )
}
