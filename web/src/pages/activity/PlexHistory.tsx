import { useEffect, useState } from 'react'
import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { plexHistoryPagesQuery, plexHistoryQuery, resetPlexHistoryPages, useClearPlexHistory, useDeletePlexHistory, type PlexHistoryFilters, type PlexHistoryItem } from '../../api/plex'
import { activityUsersQuery } from '../../api/activity'
import { useAuth } from '../../authContext'
import { ClearFilters, WhatChip, WhenChip } from '../../components/activity/FilterChips'
import { DayList, HistoryFoot, HistorySearchBox, HistorySource } from '../../components/activity/HistoryFrame'
import { Failed, Nothing } from '../../components/activity/Parts'
import { PersonChip } from '../../components/activity/PersonChip'
import { HistoryRow } from '../../components/activity/ViewingRow'
import { quietLink, smallButton } from '../../components/activity/styles'
import { dayTold, useToday } from '../../components/activity/useToday'
import { OpensElsewhere } from '../../components/Icon'
import { MoreMenu, type MoreItem } from '../../components/MoreMenu'
import { PlexConfirmation } from '../../components/PlexConfirmation'
import { timeWords } from '../../lib/activityWords'
import { authScope } from '../../lib/authScope'
import { dayFrom, noonOn } from '../../lib/days'
import { plexReason } from '../../lib/plex'
import { plexHistoryCursor, plexHistoryRows, retainPlexHistoryHead } from '../../lib/plexHistory'
import { itemSaid, itemWords, type Titled } from '../../lib/titles'
import { byDay, datesIn, dayOf, plexSum, showingWords, titlesWords } from '../../lib/viewings'
import { useSettingsAccess } from '../settings/shared'
import type { PlexSearch } from './shared'

const PLEX_GUIDE = 'https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/integrations.md#watch-history-from-plex'

/**
 * History's other source: what Plex still had and brought across, for one
 * person at a time. Plex gives a title and a date, so a line says Watched and
 * no more, and none of it is added to what was watched here.
 */
export function PlexHistory({ search }: { search: PlexSearch }) {
  const auth = useAuth()
  const { admin } = useSettingsAccess()
  // A role or network change must not leave another person's history showing.
  const userId = admin && search.user !== auth.user?.id ? search.user : undefined
  return <Imported key={`${auth.user?.id}:${userId ?? 'me'}`} userId={userId} admin={admin} search={search} />
}

/** Why the list couldn't be read, which the server says only for a person it doesn't have. */
const unread = (error: Error | null) => (error?.message === 'history_not_found' ? plexReason(error.message) : 'Couldn’t read imported viewings. Check your connection and try again.')

/** What a line of Plex's is of: an episode by its show and number, a movie by its name. */
const titled = (item: PlexHistoryItem): Titled => ({ type: item.show ? 'episode' : 'movie', title: item.title, showTitle: item.show, seasonNumber: item.season, episodeNumber: item.episode })

function Imported({ userId, admin, search }: { userId?: number; admin: boolean; search: PlexSearch }) {
  const auth = useAuth()
  const navigate = useNavigate()
  const set = (patch: Partial<PlexSearch>) => void navigate({ to: '.', search: { ...search, user: userId, ...patch }, replace: true })
  const scope = authScope()
  const qc = useQueryClient()
  // The server's day, once a reply has named it, this list's or another's. The list is read again every half minute, so it turns with the server's.
  const [named, setNamed] = useState(() => dayTold(qc))
  const now = new Date(noonOn(useToday(named)))
  const { q, type, days, from, to } = search
  // Its list goes by first and last day alone.
  const first = days ? dayFrom(1 - days, now) : from
  const filters: PlexHistoryFilters = { q, type, from: first, to }
  const filtered = Object.values(filters).some((v) => v !== undefined)
  // Whose it is, which only a name needs.
  const people = useQuery({ ...activityUsersQuery, enabled: !!userId, staleTime: 60_000 })
  const history = useQuery({ ...plexHistoryQuery(userId, filters), placeholderData: keepPreviousData })
  if (history.data?.today && history.data.today !== named) setNamed(history.data.today)
  const retainedOptions = plexHistoryPagesQuery(userId, history.data, filters)
  const retained = useInfiniteQuery(retainedOptions)
  const remove = useDeletePlexHistory(userId)
  const clear = useClearPlexHistory(userId)
  const [deleting, setDeleting] = useState<PlexHistoryItem | 'all' | null>(null)
  const [notice, setNotice] = useState('')
  useEffect(() => {
    // A complete head is authoritative for its whole list, including a clear
    // from another device. Do not let its old snapshots return on a later import.
    if (history.data && history.data.next === undefined && (retained.data?.pages.length || retained.isFetching)) {
      void resetPlexHistoryPages(qc, userId, scope, { q, type, from: first, to })
    }
  }, [history.data, retained.data, retained.isFetching, qc, userId, scope, q, type, first, to])
  const rows = plexHistoryRows(history.data, retained.data)
  // Until a search answers, what shows is the one before it, which has no more to ask for.
  const more = !history.isPlaceholderData && plexHistoryCursor(history.data, retained.data) !== undefined
  const earlier = async () => {
    if (!retained.data?.pages.length && history.data) qc.setQueryData(retainedOptions.queryKey, retainPlexHistoryHead(history.data))
    await retained.fetchNextPage()
  }
  const refresh = () => void resetPlexHistoryPages(qc, userId, scope).then(() => history.refetch())
  const busy = history.isFetching || retained.isFetching

  const other = userId ? (people.data?.items.find((u) => u.user.id === userId)?.user.name ?? 'this person') : undefined
  const name = other ?? auth.user?.name ?? 'you'
  const sum = history.data && plexSum(history.data, now)
  const items: MoreItem[] = [
    ...(admin ? [{ label: 'Plex import settings', link: { to: '/settings/plex' as const } }] : []),
    // Nothing brought, nothing to delete; what a search leaves out is brought all the same.
    ...(rows.length || filtered ? [{ label: admin ? 'Delete what came from Plex…' : 'Delete what you brought from Plex…', divider: admin, onSelect: () => setDeleting('all') }] : []),
  ]

  return (
    <div>
      <HistorySource plex user={userId} of={history}>
        {sum?.total ? (
          <>
            <b>{sum.count}</b> {[`${other ?? 'you'} watched in Plex${filtered ? '' : ','}`, filtered ? datesIn(search, now) : sum.brought].filter(Boolean).join(' ')}
          </>
        ) : null}
      </HistorySource>
      <p className="mt-3 max-w-[760px] text-[13.5px] text-neutral-400">
        What {other ?? 'you'} watched in Plex, kept apart from what was watched here: it doesn’t change Stats. Plex doesn’t say how long a play lasted or what it played on.{' '}
        <a href={PLEX_GUIDE} target="_blank" rel="noreferrer" className={quietLink}>
          How this works
          <OpensElsewhere />
        </a>
      </p>

      <div className="mt-3.5 flex flex-wrap items-center gap-2">
        <HistorySearchBox value={q} says="Search titles" onSearch={(q) => set({ q })} />
        {admin && <PersonChip user={userId} none={auth.user?.name} without={auth.user?.id} onPick={(user) => set({ user })} />}
        <WhenChip search={search} now={now} onPick={set} />
        <WhatChip type={type} onPick={(type) => set({ type })} />
        {filtered && <ClearFilters onClear={() => void navigate({ to: '.', search: { user: userId }, replace: true })} />}
        <div className="ml-auto flex items-center gap-2">
          <button type="button" disabled={busy} onClick={refresh} className={smallButton}>
            Refresh viewings
          </button>
          <MoreMenu label="More" look="more" align="right" items={items} />
        </div>
      </div>

      {notice && (
        <p role="status" className="mt-4 rounded-lg border border-line-2 p-3 text-sm text-neutral-200">
          {notice}
        </p>
      )}
      <Failed of={history} message={unread(history.error)} />
      {history.isSuccess && !rows.length && filtered && <Nothing>Nothing matches.</Nothing>}
      {history.isSuccess && !rows.length && !filtered && (
        <div className="panel mt-5 p-5">
          <h2 className="font-medium">No imported viewings yet</h2>
          <p className="mt-1 text-sm text-neutral-400">
            An admin can connect Plex under Settings › Plex and choose your account. If your watched choices came across but no viewings appear, Plex may not
            supply earlier history or history recording may be off here.
          </p>
          <p className="mt-3 text-sm text-neutral-400">Your watched choices and plays in WatchMyMedia stay as they are.</p>
        </div>
      )}

      <DayList days={byDay(rows, dayOf, now)} dim={history.isPlaceholderData} total={(d, last) => (last && more ? undefined : titlesWords(d.rows.length))}>
        {(d) =>
          d.rows.map((item) => {
            const { title, subtitle } = itemWords(titled(item))
            return (
              <HistoryRow
                key={item.id}
                at={timeWords(item.viewedAt)}
                title={
                  item.itemType === 'movie' && item.itemId ? (
                    <Link to="/movies/$movieId" params={{ movieId: String(item.itemId) }} className="hover:text-accent">
                      {title}
                    </Link>
                  ) : (
                    title
                  )
                }
                subtitle={subtitle}
                outcome={{ done: true, text: 'Watched' }}
                where="In Plex"
                end={<MoreMenu label={`More for ${itemSaid(titled(item))}`} look="row" align="right" items={[{ label: 'Delete this viewing…', onSelect: () => setDeleting(item) }]} />}
              />
            )
          })
        }
      </DayList>
      {sum && rows.length > 0 && <HistoryFoot words={showingWords(rows.length, sum.total, sum.capped, titlesWords)} of={retained} more={more} onMore={earlier} />}

      {deleting && (
        <PlexConfirmation
          title={deleting === 'all' ? 'Delete all imported Plex history?' : 'Delete this imported viewing?'}
          description={
            deleting === 'all'
              ? `Delete earlier viewings brought across for ${name} and prevent those older events returning on the next check. Watched choices, WatchMyMedia plays and Plex stay as they are. Later Plex viewings can still be imported.`
              : `Delete “${itemSaid(titled(deleting))}” from ${name}’s imported history and prevent that viewing returning on the next check. Watched choices, WatchMyMedia plays and Plex stay as they are.`
          }
          confirm={deleting === 'all' ? 'Delete imported history' : 'Delete this viewing'}
          action={() => (deleting === 'all' ? clear.mutateAsync() : remove.mutateAsync(deleting.id))}
          onDone={() => {
            setDeleting(null)
            setNotice('Imported history deleted. Watched choices and WatchMyMedia plays were kept.')
          }}
          onClose={() => setDeleting(null)}
        />
      )}
    </div>
  )
}
