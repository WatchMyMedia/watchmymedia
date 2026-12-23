import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, type LinkProps } from '@tanstack/react-router'
import { activityUserQuery, historyQuery, type HistoryRow } from '../../api/activity'
import { offlineDownloadsQuery } from '../../api/offline'
import { plexHistoryQuery } from '../../api/plex'
import type { components } from '../../api/schema'
import { cardsQuery, seriesQuery, type StatItem } from '../../api/stats'
import { useAuth } from '../../authContext'
import { Trail } from '../../components/activity/ActivityHead'
import { Avatar } from '../../components/activity/Avatar'
import { Disclosure, Facts, Failed, Figures, FoldLine, Heading, Nothing, PlainTable, Ranked, type Asked, type Column } from '../../components/activity/Parts'
import { EntryRow, OpenLink } from '../../components/activity/ViewingRow'
import { WatchingNowLine } from '../../components/activity/WatchingNowLine'
import { ranked } from '../../components/activity/ranked'
import { rowsPanel, smallButton } from '../../components/activity/styles'
import { useWatchingNow } from '../../components/activity/useWatchingNow'
import { Icon, PageChevron } from '../../components/Icon'
import { useNow } from '../../components/useNow'
import { deviceWords, viewingsWords, watchedWords } from '../../lib/activityWords'
import { dayName, whenShort } from '../../lib/days'
import { formatBytes, plural, relativeTime } from '../../lib/format'
import { byDevice, heldOn } from '../../lib/offline'
import { idleDevicesWords, sinceWords, sparkWords, splitDevices } from '../../lib/peopleWords'
import { beganAt, dayEntries, plexSum } from '../../lib/viewings'
import { useSettingsAccess } from '../settings/shared'
import { AdminsOnly } from './AdminsOnly'

type Detail = components['schemas']['ActivityUserDetail']
type Device = Detail['deviceList'][number]

/** As many devices as the server ranks for a period. */
const RANKED = 5
/** Downloads and what came from Plex are a line each here: asked for once, not followed. */
const ONCE = { refetchInterval: false, staleTime: 5 * 60_000 } as const

/** One person (admins): what they are watching, how much and lately, on what, and what else here is theirs. */
export function Person({ userId }: { userId: number | undefined }) {
  return (
    <AdminsOnly what="everyone’s activity">
      {userId ? (
        <One userId={userId} />
      ) : (
        <>
          <Up here="A person" />
          <Nothing>{GONE}</Nothing>
        </>
      )}
    </AdminsOnly>
  )
}

const Up = ({ here }: { here: string }) => <Trail up={{ to: '/activity/users', label: 'People' }} here={here} />

const GONE = 'This person isn’t on this server. Their account may have been removed.'

function One({ userId }: { userId: number }) {
  const you = useAuth().user?.id === userId
  // What came from Plex is an admin's to read from home, and one's own from anywhere.
  const { admin: atHome } = useSettingsAccess()
  // All of it at once: nothing here waits to be told who they are.
  const user = useQuery(activityUserQuery(userId))
  const month = useQuery(cardsQuery({ days: 30, by: 'time', user: userId }))
  const daily = useQuery(seriesQuery({ days: 30, by: 'time', user: userId, split: 'type', bucket: 'day' }))
  const recent = useInfiniteQuery({ ...historyQuery({ user: userId }, 12), staleTime: 60_000 })
  const downloads = useQuery({ ...offlineDownloadsQuery, ...ONCE })
  const plex = useQuery({ ...plexHistoryQuery(you ? undefined : userId), ...ONCE, enabled: you || atHome })
  const watching = useWatchingNow()(userId)
  const now = new Date(useNow(60_000))
  if (!user.data)
    return (
      <>
        <Up here="A person" />
        {user.isPending && <p className="mt-6 text-neutral-400">Loading…</p>}
        <Failed of={user} gone={GONE} />
      </>
    )
  const u = user.data
  const { name } = u.user
  const held = heldOn(byDevice((downloads.data?.items ?? []).filter((d) => d.user?.id === userId), []))
  const titles = plex.data?.items ?? []
  const brought = titles.length ? plexSum(titles, plex.data?.next !== undefined, now) : undefined
  const theirs = { user: userId }
  return (
    <>
      <Up here={name} />
      <header className="flex flex-wrap items-center gap-x-[18px] gap-y-3.5 pt-6">
        <Avatar name={name} size="lg" />
        <div className="min-w-0 flex-[1_1_240px] max-md:flex-[1_1_180px]">
          <h1 className="text-[26px] font-bold leading-[1.15] tracking-[-.02em]">{name}</h1>
          <div className="mt-2 text-[13.5px]">
            {watching ? <WatchingNowLine now={watching} where /> : <p className="text-neutral-400">{[u.isAdmin ? 'Admin' : '', u.lastSeenAt ? `last seen ${relativeTime(u.lastSeenAt)}` : 'not seen yet'].filter(Boolean).join(' · ')}</p>}
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          <Link to="/activity/history" search={theirs} className={smallButton}>
            {name}’s history
          </Link>
          <Link to="/activity/stats" search={theirs} className={smallButton}>
            {name}’s stats
          </Link>
          <Link to="/settings/users/$" params={{ _splat: String(userId) }} className={smallButton}>
            Settings for {name}
          </Link>
        </div>
      </header>
      {!u.recordHistory && <p className="mt-4 rounded-xl border border-warn/40 bg-warn/10 px-4 py-3 text-sm text-neutral-200">History is off for {name}: what they watch shows in Now playing but isn’t kept.</p>}

      <HowMuch name={name} windows={u.windows} since={sinceWords(u.firstPlayAt, now)} daily={daily.data?.buckets.map((_, i) => daily.data.lines.reduce((n, l) => n + (l.values[i] ?? 0), 0))} />

      <div className="mt-7 flex flex-wrap items-start gap-x-8 gap-y-7">
        <div className="flex min-w-0 flex-[999_1_620px] flex-col gap-7 max-md:flex-[1_1_100%]">
          <Lately userId={userId} name={name} you={you} of={recent} rows={recent.data?.pages[0]?.items} now={now} />
          <Devices devices={u.deviceList} month={month.data?.topDevices} playingOn={watching?.deviceId} now={now} />
        </div>
        <aside className="flex min-w-0 flex-[1_1_340px] flex-col gap-[26px] max-md:flex-[1_1_100%]">
          <WatchesMost of={month} items={[...(month.data?.topShows ?? []), ...(month.data?.topMovies ?? [])]} />
          {(held.downloads > 0 || brought) && (
            <section aria-labelledby="h-also">
              <Heading id="h-also" small title={`Also ${name}’s`} />
              <div className="panel mt-3 divide-y divide-line">
                {held.downloads > 0 && <AlsoLine link={{ to: '/activity/downloads', search: theirs }} what={plural(held.downloads, 'download')} note={`${formatBytes(held.bytes)} on ${held.on ?? plural(held.devices, 'device')}`} />}
                {brought && <AlsoLine link={{ to: '/activity/plex-history', search: theirs }} what={`${brought.count} from Plex`} note={brought.brought} />}
              </div>
            </section>
          )}
        </aside>
      </div>
    </>
  )
}

/** Their time in one strip: the last 30 days with a line of its days, the last day and week, and since they first watched. */
function HowMuch({ name, windows, since, daily }: { name: string; windows: Detail['windows']; since: string; daily?: readonly number[] }) {
  const figure = (days: number, label?: string) => {
    const w = windows.find((x) => x.days === days)
    return w ? [{ label: label ?? w.label, value: watchedWords(w.playedMs), note: viewingsWords(w.plays) }] : []
  }
  return (
    <section aria-label={`How much ${name} has watched`} className="panel mt-6">
      <Figures items={[...figure(30).map((f) => ({ ...f, beside: daily && <Spark values={daily} /> })), ...figure(1), ...figure(7), ...figure(0, since)]} />
    </section>
  )
}

function Spark({ values }: { values: readonly number[] }) {
  const top = Math.max(1, ...values)
  return (
    <span role="img" aria-label={sparkWords(values)} className="flex h-11 min-w-[180px] flex-1 items-end gap-[3px]">
      {values.map((v, i) => (
        <i key={i} className={`block min-w-0 flex-1 rounded-t-sm ${v > 0 ? 'bg-accent' : 'bg-raise'}`} style={{ height: `${v > 0 ? Math.max(8, (v / top) * 100) : 4}%` }} />
      ))}
    </span>
  )
}

function Lately({ userId, name, you, of, rows, now }: { userId: number; name: string; you: boolean; of: Asked; rows?: readonly HistoryRow[]; now: Date }) {
  const entries = dayEntries(rows ?? [], true).slice(0, 5)
  return (
    <section aria-labelledby="h-lately">
      <Heading id="h-lately" title="Lately">
        <Link to="/activity/history" search={{ user: userId }} className="more">
          All of {name}’s history
          <PageChevron />
        </Link>
      </Heading>
      {entries.length > 0 && (
        <ul className={`mt-3.5 ${rowsPanel}`}>
          {entries.map((e) => (
            <EntryRow key={e.key} entry={e} people={false} dated at={whenShort(beganAt(e.rows[0]), now)} end={<OpenLink entry={e} you={you} admin />} />
          ))}
        </ul>
      )}
      {!rows ? <Failed of={of} /> : !entries.length && <Nothing>Nothing yet.</Nothing>}
    </section>
  )
}

function WatchesMost({ of, items }: { of: Asked; items: readonly StatItem[] }) {
  if (!items.length && !of.isError) return null
  return (
    <section aria-labelledby="h-top">
      <Heading id="h-top" small title="Watches most" note="last 30 days" />
      {items.length ? (
        <div className="panel mt-3 px-4 py-1.5">
          <Ranked pictures items={ranked([...items].sort((a, b) => b.playedMs - a.playedMs).slice(0, 5), 'time')} />
        </div>
      ) : (
        <Failed of={of} />
      )}
    </section>
  )
}

/** The devices they use, with those not used for a month folded away, and where each last connected from. */
function Devices({ devices, month, playingOn, now }: { devices: readonly Device[]; month?: readonly StatItem[]; playingOn?: number; now: Date }) {
  const [all, setAll] = useState(false)
  const { used, idle } = splitDevices(devices, now.getTime())
  if (!devices.length) return null
  // The server ranks the few used most, so one outside a full list was used, but how much isn't known.
  const time = (d: Device) => {
    const it = month?.find((m) => m.deviceId === d.device.id)
    return it ? watchedWords(it.playedMs) : month && month.length < RANKED ? <span className="text-neutral-400">Nothing</span> : ''
  }
  const columns: Column<Device>[] = [
    { head: 'Device', className: 'w-[34%]', cell: (d) => <b className="font-semibold">{d.device.name}</b> },
    { head: 'App', wide: true, className: 'w-[24%] text-neutral-400', cell: (d) => deviceWords(d.device) },
    { head: 'Last used', className: 'w-[20%]', cell: (d) => (playingOn && d.device.id === playingOn ? 'Now' : dayName(d.lastSeenAt, now)) },
    { head: 'Last 30 days', cell: time },
  ]
  const addresses = devices.filter((d) => d.lastIp)
  return (
    <section aria-labelledby="h-dev">
      <Heading id="h-dev" title="Devices" note={`${used.length ? used.length : 'none'} used in the last 30 days`} />
      {(used.length > 0 || all) && (
        <div className="panel @container mt-3.5">
          <PlainTable label="Devices" columns={columns} rows={all ? [...used, ...idle] : used} rowKey={(d, i) => d.device.id ?? `${d.device.name} ${i}`} />
        </div>
      )}
      {idle.length > 0 && (
        <div className="panel mt-3">
          <FoldLine {...idleDevicesWords(idle, now)}>
            <button type="button" aria-expanded={all} onClick={() => setAll((v) => !v)} className={smallButton}>
              {`${all ? 'Hide' : 'Show'} ${idle.length === 1 ? 'it' : 'them'}`}
            </button>
          </FoldLine>
        </div>
      )}
      {addresses.length > 0 && (
        <Disclosure name="Addresses" hint={<span className="hint max-md:hidden">Where each device last connected from</span>}>
          <div className="tech-body">
            <Facts facts={addresses.map((d) => [d.device.name, d.lastIp, 'font-mono text-xs', d.device.id])} />
          </div>
        </Disclosure>
      )}
    </section>
  )
}

/** Something else of theirs in Activity: how much of it, and its page. */
function AlsoLine({ link, what, note }: { link: Pick<LinkProps, 'to' | 'search'>; what: string; note: string }) {
  return (
    <Link {...link} className="flex items-center gap-3 px-4 py-3 text-[13.5px] hover:text-accent">
      <span className="min-w-0 flex-1">
        <b className="font-semibold">{what}</b>
        <span className="text-neutral-400"> · {note}</span>
      </span>
      <Icon name="chev" size={15} className="shrink-0 text-neutral-400" />
    </Link>
  )
}
