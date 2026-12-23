import { useEffect, useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { plexHistoryPagesQuery, plexHistoryQuery, resetPlexHistoryPages, useClearPlexHistory, useDeletePlexHistory, type PlexHistoryItem } from '../../api/plex'
import { usersQuery } from '../../api/queries'
import { useAuth } from '../../authContext'
import { DayList, HistoryFoot, HistorySource } from '../../components/activity/HistoryFrame'
import { Failed, FilterChip } from '../../components/activity/Parts'
import { HistoryRow } from '../../components/activity/ViewingRow'
import { choices } from '../../components/activity/choices'
import { quietLink } from '../../components/activity/styles'
import { OpensElsewhere } from '../../components/Icon'
import { MoreMenu, type MoreItem } from '../../components/MoreMenu'
import { PlexConfirmation } from '../../components/PlexConfirmation'
import { useNow } from '../../components/useNow'
import { timeWords } from '../../lib/activityWords'
import { authScope } from '../../lib/authScope'
import { plural } from '../../lib/format'
import { plexReason } from '../../lib/plex'
import { plexHistoryCursor, plexHistoryRows, retainPlexHistoryHead } from '../../lib/plexHistory'
import { byDay, itemWords, plexSum } from '../../lib/viewings'
import { useSettingsAccess } from '../settings/shared'
import type { PlexHistorySearch } from './shared'

const PLEX_GUIDE = 'https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/integrations.md#watch-history-from-plex'

/**
 * History's other source: what Plex still had and brought across, for one
 * person at a time. Plex gives a title and a date, so a line says Watched and
 * no more, and none of it is added to what was watched here.
 */
export function PlexHistory({ search }: { search: PlexHistorySearch }) {
  const auth = useAuth()
  const { admin } = useSettingsAccess()
  // A role or network change must not leave another person's history showing.
  const userId = admin && search.user !== auth.user?.id ? search.user : undefined
  return <Imported key={`${auth.user?.id}:${userId ?? 'me'}`} userId={userId} admin={admin} />
}

/** What a line of Plex's is called: an episode by its show and number, a movie by its name. */
const words = (item: PlexHistoryItem) => itemWords({ type: item.show ? 'episode' : 'movie', title: item.title, showTitle: item.show, seasonNumber: item.season, episodeNumber: item.episode })

function Imported({ userId, admin }: { userId?: number; admin: boolean }) {
  const auth = useAuth()
  const navigate = useNavigate()
  const scope = authScope()
  const people = useQuery({ ...usersQuery, enabled: admin })
  const history = useQuery(plexHistoryQuery(userId))
  const retainedOptions = plexHistoryPagesQuery(userId, history.data)
  const retained = useInfiniteQuery(retainedOptions)
  const qc = useQueryClient()
  const remove = useDeletePlexHistory(userId)
  const clear = useClearPlexHistory(userId)
  const [deleting, setDeleting] = useState<PlexHistoryItem | 'all' | null>(null)
  const [notice, setNotice] = useState('')
  useEffect(() => {
    // A complete head is authoritative for the entire list, including a clear
    // from another device. Do not let its old snapshots return on a later import.
    if (history.data && history.data.next === undefined && (retained.data?.pages.length || retained.isFetching)) {
      void resetPlexHistoryPages(qc, userId, scope)
    }
  }, [history.data, retained.data, retained.isFetching, qc, userId, scope])
  const now = new Date(useNow(60_000))
  const rows = plexHistoryRows(history.data, retained.data)
  const more = plexHistoryCursor(history.data, retained.data) !== undefined
  const earlier = async () => {
    if (!retained.data?.pages.length && history.data) qc.setQueryData(retainedOptions.queryKey, retainPlexHistoryHead(history.data))
    await retained.fetchNextPage()
  }
  const refresh = () => void resetPlexHistoryPages(qc, userId, scope).then(() => history.refetch())
  const error = history.error ?? retained.error
  const busy = history.isFetching || retained.isFetching

  const other = userId ? (people.data?.items.find((u) => u.id === userId)?.name ?? 'this person') : undefined
  const name = other ?? auth.user?.name ?? 'you'
  const sum = rows.length ? plexSum(rows, more, now) : undefined
  const options: [number | undefined, string][] = [[undefined, auth.user?.name ?? 'You'], ...(people.data?.items ?? []).filter((u) => u.id !== auth.user?.id).map((u): [number, string] => [u.id, u.name])]
  const items: MoreItem[] = [
    ...(admin ? [{ label: 'Plex import settings', link: { to: '/settings/plex' as const } }] : []),
    // Nothing brought, nothing to delete.
    ...(rows.length ? [{ label: admin ? 'Delete what came from Plex…' : 'Delete what you brought from Plex…', divider: admin, onSelect: () => setDeleting('all') }] : []),
  ]

  return (
    <div>
      <HistorySource plex user={userId}>
        {sum ? (
          <>
            <b>{sum.count}</b> {other ?? 'you'} watched in Plex, {sum.brought}
          </>
        ) : history.isPending ? (
          'Loading…'
        ) : null}
      </HistorySource>
      <p className="mt-3 max-w-[760px] text-[13.5px] text-neutral-400">
        Watched in Plex before {other ?? 'you'} moved here. It stays apart from what was watched here and doesn’t change Stats. Plex doesn’t say how long a play lasted or what it played on.{' '}
        <a href={PLEX_GUIDE} target="_blank" rel="noreferrer" className={quietLink}>
          How this works
          <OpensElsewhere />
        </a>
      </p>

      <div className="mt-3.5 flex flex-wrap items-center gap-2">
        {admin && <FilterChip name="Person" value={options.find(([id]) => id === userId)?.[1] ?? 'One person'} set={!!userId} items={choices(options, userId, (user) => void navigate({ to: '.', search: { user }, replace: true }))} />}
        <span className="flex-1" />
        <button type="button" disabled={busy} onClick={refresh} className="btn btn-sm">
          Refresh viewings
        </button>
        <MoreMenu label="More" look="more" align="right" items={items} />
      </div>

      {notice && (
        <p role="status" className="mt-4 rounded-lg border border-line-2 p-3 text-sm text-neutral-200">
          {notice}
        </p>
      )}
      {error && (
        <Failed
          message={error.message === 'history_not_found' ? plexReason(error.message) : 'Couldn’t read imported viewings. Check your connection and try again.'}
          onRetry={() => { if (retained.isError) void earlier(); else void history.refetch() }}
        />
      )}
      {history.isSuccess && !rows.length && (
        <div className="panel mt-5 p-5">
          <h2 className="font-medium">No imported viewings yet</h2>
          <p className="mt-1 text-sm text-neutral-400">
            An admin can connect Plex under Settings › Plex and choose your account. If your watched choices came across but no viewings appear, Plex may not
            supply earlier history or history recording may be off here.
          </p>
          <p className="mt-3 text-sm text-neutral-400">Your watched choices and plays in WatchMyMedia stay as they are.</p>
        </div>
      )}

      <DayList days={byDay(rows, (r) => r.viewedAt, now)} total={(d, last) => (last && more ? undefined : plural(d.rows.length, 'title'))}>
        {(d) =>
          d.rows.map((item) => {
            const { title, subtitle } = words(item)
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
                end={<MoreMenu label={`More for ${[title, subtitle].filter(Boolean).join(', ')}`} look="row" align="right" items={[{ label: 'Delete this viewing…', onSelect: () => setDeleting(item) }]} />}
              />
            )
          })
        }
      </DayList>
      {rows.length > 0 && <HistoryFoot words={more ? `Showing ${rows.length.toLocaleString('en-US')} titles` : ''} more={more} loading={retained.isFetchingNextPage} onMore={() => void earlier()} />}

      {deleting && (
        <PlexConfirmation
          title={deleting === 'all' ? 'Delete all imported Plex history?' : 'Delete this imported viewing?'}
          description={
            deleting === 'all'
              ? `Delete earlier viewings brought across for ${name} and prevent those older events returning on the next check. Watched choices, WatchMyMedia plays and Plex stay as they are. Later Plex viewings can still be imported.`
              : `Delete “${[words(deleting).title, words(deleting).subtitle].filter(Boolean).join(' · ')}” from ${name}’s imported history and prevent that viewing returning on the next check. Watched choices, WatchMyMedia plays and Plex stay as they are.`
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
