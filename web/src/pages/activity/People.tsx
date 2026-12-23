import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { activityUsersQuery, type UserSummary } from '../../api/activity'
import { Bar, Choice, Failed, FoldLine, PlainTable, type Column } from '../../components/activity/Parts'
import { PersonLink } from '../../components/activity/ViewingRow'
import { useWatchingNow, type WatchingNow } from '../../components/activity/useWatchingNow'
import { LiveMark } from '../../components/Marks'
import { useNow } from '../../components/useNow'
import { foldedPeople, historyOffWords, neverWords, peopleLead, watchedWords } from '../../lib/activityWords'
import { whenWords } from '../../lib/days'
import { itemShort } from '../../lib/viewings'
import { listed } from '../../lib/wording'

/** A person's last 30 days: how long they watched, what most, and on what. */
type Month = { playedMs: number; most?: string; device?: string }

/** It comes with the list; absent from a server that doesn't send it, whose table then has the time in all. */
function monthOf(u: UserSummary): Month | undefined {
  void u
  return undefined
}

const amountOf = (u: UserSummary) => monthOf(u)?.playedMs ?? u.playedMs

type Order = 'last' | 'most' | 'name'
const ORDERS = [
  ['last', 'Watched last'],
  ['most', 'Watched most'],
  ['name', 'Name'],
] as const

/** People (admins): who watched last, how much, what and on what, in one table; under it, who it leaves out. */
export function People() {
  const users = useQuery(activityUsersQuery)
  const watching = useWatchingNow()
  const now = useNow(60_000)
  const [order, setOrder] = useState<Order>('last')
  const [everyone, setEveryone] = useState(false)
  if (users.isPending) return <p className="mt-6 text-neutral-400">Loading…</p>
  if (users.isError) return <Failed message={users.error.message} onRetry={() => void users.refetch()} />
  const items = users.data.items
  const { shown, never, off } = foldedPeople(items, (u) => !!watching(u.user.id))
  const rows = [...inOrder(shown, order, watching), ...(everyone ? never : [])]
  const months = items.some(monthOf)
  const top = Math.max(1, ...items.map(amountOf))
  const names = (list: readonly UserSummary[]) => list.map((u) => u.user.name)
  const columns: Column<UserSummary>[] = [
    {
      head: 'Person',
      className: 'w-[20%] @max-[720px]:w-[30%]',
      cell: (u) => (
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <PersonLink person={u.user} plain className="font-semibold" />
          {u.isAdmin && <span className="tag">Admin</span>}
          {!u.recordHistory && <span className="pill">History off</span>}
        </span>
      ),
    },
    { head: 'Watched last', className: months ? 'w-[32%]' : '', cell: (u) => <WatchedLast user={u} now={watching(u.user.id)} at={new Date(now)} /> },
    {
      head: months ? 'Last 30 days' : 'In all',
      className: 'w-[20%] @max-[720px]:w-[26%]',
      cell: (u) =>
        amountOf(u) ? (
          <span className="block max-w-[160px]">
            {watchedWords(amountOf(u))}
            <Bar share={amountOf(u) / top} className="mt-1.5" />
          </span>
        ) : (
          <span className="text-neutral-400">Nothing</span>
        ),
    },
    ...(months
      ? [
          { head: 'Watches most', wide: true, className: 'w-[15%]', cell: (u: UserSummary) => monthOf(u)?.most },
          { head: 'Mostly on', wide: true, className: 'w-[13%] text-neutral-400', cell: (u: UserSummary) => monthOf(u)?.device },
        ]
      : []),
  ]
  return (
    <div className="pt-5">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <p className="mr-auto text-[17px] font-semibold tracking-[-.01em]">{peopleLead(items, items.filter((u) => watching(u.user.id)).length, now)}</p>
        <Choice label="Order" options={ORDERS} value={order} onPick={setOrder} />
      </div>
      {rows.length > 0 && (
        <div className="panel @container mt-[18px]">
          <PlainTable label="People" columns={columns} rows={rows} rowKey={(u) => u.user.id} />
        </div>
      )}
      {(never.length > 0 || off.length > 0) && (
        <div className="panel mt-3 divide-y divide-line">
          {never.length > 0 && (
            <FoldLine title={neverWords(names(never))} note={never.length > 1 ? listed(names(never)) : undefined}>
              <button type="button" aria-expanded={everyone} onClick={() => setEveryone((v) => !v)} className="btn btn-sm">
                {everyone ? 'Hide them' : 'Show them'}
              </button>
            </FoldLine>
          )}
          {off.length > 0 && (
            <FoldLine {...historyOffWords(names(off))}>
              {off.length === 1 ? (
                <Link to="/settings/users/$" params={{ _splat: String(off[0].user.id) }} className="btn btn-sm">
                  {off[0].user.name}’s settings
                </Link>
              ) : (
                <Link to="/settings/users" className="btn btn-sm">
                  Users’ settings
                </Link>
              )}
            </FoldLine>
          )}
        </div>
      )}
    </div>
  )
}

/** Watching now comes before whoever watched last. */
function inOrder(users: readonly UserSummary[], order: Order, watching: (id: number) => WatchingNow | undefined): UserSummary[] {
  const last = (u: UserSummary) => (watching(u.user.id) ? Infinity : u.lastPlayed ? Date.parse(u.lastPlayed.stoppedAt) : 0)
  const byName = (a: UserSummary, b: UserSummary) => a.user.name.localeCompare(b.user.name)
  const by = { last: (a: UserSummary, b: UserSummary) => (last(a) === last(b) ? 0 : last(b) - last(a)), most: (a: UserSummary, b: UserSummary) => amountOf(b) - amountOf(a), name: byName }[order]
  return [...users].sort((a, b) => by(a, b) || byName(a, b))
}

function WatchedLast({ user: { lastPlayed }, now, at }: { user: UserSummary; now?: WatchingNow; at: Date }) {
  if (now)
    return (
      <span className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5">
        {now.live ? <LiveMark /> : <span className="pill pill-gold">Watching now</span>}
        <span className="min-w-0 font-medium">
          {now.link ? (
            <Link {...now.link} className="hover:text-accent">
              {now.title}
            </Link>
          ) : (
            now.title
          )}
        </span>
      </span>
    )
  if (!lastPlayed) return <span className="text-neutral-400">Nothing yet</span>
  return (
    <>
      <Link to="/activity/history/$groupId" params={{ groupId: String(lastPlayed.groupId) }} className="font-medium hover:text-accent">
        {itemShort(lastPlayed.item)}
      </Link>
      <span className="text-neutral-400"> · {whenWords(lastPlayed.stoppedAt, at)}</span>
    </>
  )
}
