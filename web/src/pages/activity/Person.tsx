import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { activityUserQuery, cardsQuery, historyQuery, itemLink, seriesQuery, type StatItem } from '../../api/activity'
import { offlineDownloadsQuery } from '../../api/offline'
import { plexHistoryQuery } from '../../api/plex'
import type { components } from '../../api/schema'
import { useAuth } from '../../authContext'
import { Trail } from '../../components/activity/ActivityHead'
import { Failed, Figures, FoldLine, Heading, Nothing, PlainTable, Ranked, type Column } from '../../components/activity/Parts'
import { Avatar } from '../../components/activity/StreamDetail'
import { EntryRow, OpenLink } from '../../components/activity/ViewingRow'
import { rowsPanel } from '../../components/activity/styles'
import { useWatchingNow, type WatchingNow } from '../../components/activity/useWatchingNow'
import { Icon, PageChevron } from '../../components/Icon'
import { LiveMark } from '../../components/Marks'
import { useNow } from '../../components/useNow'
import { deviceWords, idleDevicesWords, sinceWords, sparkWords, splitDevices, watchedWords } from '../../lib/activityWords'
import { dayName, whenShort } from '../../lib/days'
import { formatBytes, plural, relativeTime } from '../../lib/format'
import { byDevice } from '../../lib/offline'
import { beganAt, dayEntries, plexSum, viewingsWords } from '../../lib/viewings'

type Device = components['schemas']['ActivityUserDetail']['deviceList'][number]
type Window = components['schemas']['ActivityUserDetail']['windows'][number]

/** As many devices as the server ranks for a period. */
const RANKED = 5
/** Downloads and what came from Plex are a line each here: asked for once, not followed. */
const ONCE = { refetchInterval: false, staleTime: 5 * 60_000 } as const

/** One person: what they are watching, how much and lately, on what, and what else here is theirs. */
export function Person({ userId }: { userId: number }) {
  const user = useQuery(activityUserQuery(userId))
  const month = useQuery(cardsQuery({ days: 30, by: 'time', user: userId }))
  const watching = useWatchingNow()(userId)
  const now = new Date(useNow(60_000))
  const name = user.data?.user.name
  if (!user.data || !name)
    return (
      <>
        <Trail up={{ to: '/activity/users', label: 'People' }} here="A person" />
        {user.isError ? <Failed message={user.error.message} onRetry={() => void user.refetch()} /> : <p className="mt-6 text-neutral-400">Loading…</p>}
      </>
    )
  const u = user.data
  const most = [...(month.data?.topShows ?? []), ...(month.data?.topMovies ?? [])].sort((a, b) => b.playedMs - a.playedMs).slice(0, 5)
  return (
    <>
      <Trail up={{ to: '/activity/users', label: 'People' }} here={name} />
      <header className="flex flex-wrap items-center gap-x-[18px] gap-y-3.5 pt-6">
        <Avatar name={name} size="lg" />
        <div className="min-w-0 flex-[1_1_240px] max-md:flex-[1_1_180px]">
          <h1 className="text-[26px] font-bold leading-[1.15] tracking-[-.02em]">{name}</h1>
          <Doing now={watching} lastSeen={u.lastSeenAt} admin={u.isAdmin} />
        </div>
        <div className="flex flex-wrap gap-2">
          <Link to="/activity/history" search={{ user: userId }} className="btn btn-sm">
            {name}’s history
          </Link>
          <Link to="/activity/stats" search={{ user: userId }} className="btn btn-sm">
            {name}’s stats
          </Link>
          <Link to="/settings/users/$" params={{ _splat: String(userId) }} className="btn btn-sm">
            Settings for {name}
          </Link>
        </div>
      </header>
      {!u.recordHistory && <p className="mt-4 rounded-xl border border-warn/40 bg-warn/10 px-4 py-3 text-sm text-neutral-200">History is off for {name}: what they watch shows in Now playing but isn’t kept.</p>}

      <HowMuch userId={userId} name={name} windows={u.windows} since={sinceWords(u.firstPlayAt, now)} />

      <div className="mt-7 flex flex-wrap items-start gap-x-8 gap-y-7">
        <div className="flex min-w-0 flex-[999_1_620px] flex-col gap-7 max-md:flex-[1_1_100%]">
          <Lately userId={userId} name={name} now={now} />
          <Devices devices={u.deviceList} month={month.data?.topDevices} playingOn={watching?.deviceId} now={now} />
        </div>
        <aside className="flex min-w-0 flex-[1_1_340px] flex-col gap-[26px] max-md:flex-[1_1_100%]">
          {most.length > 0 && (
            <section aria-labelledby="h-top">
              <Heading id="h-top" small title="Watches most" note="last 30 days" />
              <div className="panel mt-3 px-4 py-1.5">
                <Ranked
                  pictures
                  items={most.map((it) => ({
                    key: `${it.movieId ?? ''}-${it.showId ?? ''}`,
                    name: it.title,
                    link: itemLink({ ...it, type: it.movieId ? 'movie' : 'episode' }) ?? undefined,
                    amount: watchedWords(it.playedMs),
                    share: it.playedMs / most[0].playedMs,
                    poster: it.posterPath,
                  }))}
                />
              </div>
            </section>
          )}
          <Also userId={userId} name={name} now={now} />
        </aside>
      </div>
    </>
  )
}

/** Under the name: what is on now, or when they were last here. */
function Doing({ now, lastSeen, admin }: { now?: WatchingNow; lastSeen?: string; admin: boolean }) {
  return (
    <p className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1.5 text-[13.5px]">
      {now ? (
        <>
          {now.live ? <LiveMark /> : <span className="pill pill-gold">Watching now</span>}
          <span>
            {now.link ? (
              <Link {...now.link} className="font-medium hover:text-accent">
                {now.title}
              </Link>
            ) : (
              <span className="font-medium">{now.title}</span>
            )}
            {now.where && <span className="text-neutral-400"> · {now.where}</span>}
          </span>
        </>
      ) : (
        <span className="text-neutral-400">{[admin ? 'Admin' : '', lastSeen ? `last seen ${relativeTime(lastSeen)}` : 'not seen yet'].filter(Boolean).join(' · ')}</span>
      )}
    </p>
  )
}

/** Their time in one strip: the last 30 days with a line of its days, the last day and week, and since they first watched. */
function HowMuch({ userId, name, windows, since }: { userId: number; name: string; windows: readonly Window[]; since: string }) {
  const series = useQuery(seriesQuery({ days: 30, by: 'time', user: userId, split: 'type', bucket: 'day' }))
  const values = series.data?.buckets.map((_, i) => series.data.lines.reduce((n, l) => n + (l.values[i] ?? 0), 0)) ?? []
  const figure = (days: number, label?: string) => {
    const w = windows.find((x) => x.days === days)
    return w ? [{ label: label ?? w.label, value: watchedWords(w.playedMs), note: viewingsWords(w.plays) }] : []
  }
  return (
    <section aria-label={`How much ${name} has watched`} className="panel mt-6">
      <Figures items={[...figure(30).map((f) => ({ ...f, beside: <Spark values={values} /> })), ...figure(1), ...figure(7), ...figure(0, since)]} />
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

function Lately({ userId, name, now }: { userId: number; name: string; now: Date }) {
  const auth = useAuth()
  const recent = useInfiniteQuery({ ...historyQuery({ user: userId }, 12), staleTime: 60_000 })
  const entries = dayEntries(recent.data?.pages[0]?.items ?? [], true).slice(0, 5)
  return (
    <section aria-labelledby="h-lately">
      <Heading id="h-lately" title="Lately">
        <Link to="/activity/history" search={{ user: userId }} className="more">
          All of {name}’s history
          <PageChevron />
        </Link>
      </Heading>
      {entries.length ? (
        <ul className={`mt-3.5 ${rowsPanel}`}>
          {entries.map((e) => (
            <EntryRow key={e.key} entry={e} people={false} dated at={whenShort(beganAt(e.rows[0]), now)} end={<OpenLink entry={e} you={auth.user?.id === userId} />} />
          ))}
        </ul>
      ) : (
        recent.isSuccess && <Nothing>Nothing yet.</Nothing>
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
          <PlainTable label="Devices" columns={columns} rows={all ? [...used, ...idle] : used} rowKey={(d) => d.device.id ?? d.device.name} />
        </div>
      )}
      {idle.length > 0 && (
        <div className="panel mt-3">
          <FoldLine {...idleDevicesWords(idle, now)}>
            <button type="button" aria-expanded={all} onClick={() => setAll((v) => !v)} className="btn btn-sm">
              {all ? `Hide ${idle.length === 1 ? 'it' : 'them'}` : `Show ${idle.length === 1 ? 'it' : 'them'}`}
            </button>
          </FoldLine>
        </div>
      )}
      {addresses.length > 0 && (
        <details className="tech mt-3">
          <summary>
            Addresses<span className="hint max-md:hidden">Where each device last connected from</span>
          </summary>
          <div className="tech-body">
            <dl className="dl text-[13px]">
              {addresses.map((d) => (
                <div key={d.device.id} className="contents">
                  <dt>{d.device.name}</dt>
                  <dd className="font-mono text-xs">{d.lastIp}</dd>
                </div>
              ))}
            </dl>
          </div>
        </details>
      )}
    </section>
  )
}

/** What else on the server is theirs: downloads on their devices, and what came from Plex. */
function Also({ userId, name, now }: { userId: number; name: string; now: Date }) {
  const downloads = useQuery({ ...offlineDownloadsQuery, ...ONCE })
  const plex = useQuery({ ...plexHistoryQuery(userId), ...ONCE })
  const held = (downloads.data?.items ?? []).filter((d) => d.user?.id === userId)
  const devices = byDevice(held, [])
  const titles = plex.data?.items ?? []
  const brought = titles.length ? plexSum(titles, plex.data?.next !== undefined, now) : undefined
  if (!held.length && !brought) return null
  const line = 'flex items-center gap-3 px-4 py-3 text-[13.5px] hover:text-accent'
  return (
    <section aria-labelledby="h-also">
      <Heading id="h-also" small title={`Also ${name}’s`} />
      <div className="panel mt-3 divide-y divide-line">
        {held.length > 0 && (
          <Link to="/activity/downloads" className={line}>
            <span className="min-w-0 flex-1">
              <b className="font-semibold">{plural(held.length, 'download')}</b>
              <span className="text-neutral-400">
                {' '}
                · {formatBytes(devices.reduce((n, d) => n + d.bytes, 0))} on {devices.length === 1 ? devices[0].name : plural(devices.length, 'device')}
              </span>
            </span>
            <Icon name="chev" size={15} className="shrink-0 text-neutral-400" />
          </Link>
        )}
        {brought && (
          <Link to="/activity/plex-history" search={{ user: userId }} className={line}>
            <span className="min-w-0 flex-1">
              <b className="font-semibold">{brought.count} from Plex</b>
              <span className="text-neutral-400"> · {brought.brought}</span>
            </span>
            <Icon name="chev" size={15} className="shrink-0 text-neutral-400" />
          </Link>
        )}
      </div>
    </section>
  )
}
