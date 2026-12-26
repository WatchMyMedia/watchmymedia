import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { cardsQuery, playbackQuery } from '../../api/stats'
import { LibraryChip } from '../../components/activity/LibraryChip'
import { Choice, Nothing } from '../../components/activity/Parts'
import { PersonChip } from '../../components/activity/PersonChip'
import { TopLine } from '../../components/activity/TopLine'
import { quietLink } from '../../components/activity/styles'
import { thumb } from '../../components/thumb'
import { periodLength, periodWords, viewingsWords, watchedWords } from '../../lib/activityWords'
import { keptWords, nothingWords } from '../../lib/statsWords'
import { columnsOf, PERIODS, useActivityAdmin, useActivityManage, type StatsSearch } from './shared'
import { Playback } from './stats/Playback'
import { Watching } from './stats/Watching'

/**
 * Stats, seen two ways: what was watched, and how well it played. The period
 * and, for an admin, the person and the library are the same for both, and a
 * member's are their own.
 */
export function Stats({ search }: { search: StatsSearch }) {
  const admin = useActivityAdmin()
  const manage = useActivityManage()
  const navigate = useNavigate()
  const set = (patch: Partial<StatsSearch>) => void navigate({ to: '.', search: { ...search, ...patch }, replace: true })
  const playback = search.view === 'playback'
  const days = search.days ?? 30
  const by = search.by ?? 'time'
  const which = { days, user: admin ? search.user : undefined, library: admin ? search.library : undefined }
  const cards = useQuery({ ...cardsQuery({ ...which, by, conversions: true, compare: true }), enabled: !playback })
  const played = useQuery({ ...playbackQuery(which), enabled: playback })
  const [viewings, playedMs] = playback ? [played.data?.viewings, played.data?.playedMs ?? 0] : [cards.data?.plays, cards.data?.playedMs ?? 0]
  const { keptFrom } = (playback ? played : cards).data ?? {}
  // What is shown while another choice is read is the last one's, and says nothing of this one.
  const stale = (playback ? played : cards).isPlaceholderData
  // How far back the charts go: one library's are counted from the plays kept, as are a member's who has limits, which this page isn't told of.
  const charts = playback || which.library ? 'kept' : admin ? columnsOf(days) : undefined

  return (
    <div>
      <TopLine
        label="Which stats"
        views={[
          { name: 'Watching', link: { to: '/activity/stats', search: { ...search, view: undefined } }, on: !playback },
          { name: 'Playback', link: { to: '/activity/stats', search: { ...search, view: 'playback' } }, on: playback },
        ]}
        of={playback ? played : cards}
      >
        {!!viewings && (
          <>
            <b>{viewingsWords(viewings)}</b>
            {playedMs > 0 && ` · ${watchedWords(playedMs)}`} {periodWords(days)}
          </>
        )}
      </TopLine>

      <div className="mt-3.5 flex flex-wrap items-center gap-x-3.5 gap-y-2.5">
        <div className="flex flex-wrap gap-2" role="group" aria-label="Period">
          {PERIODS.map((d) => (
            <button key={d} type="button" aria-pressed={days === d} onClick={() => set({ days: d === 30 ? undefined : d })} className={`chip ${thumb}`}>
              {d ? periodLength(d) : 'All time'}
            </button>
          ))}
        </div>
        {admin && (
          <div className="flex flex-wrap gap-2">
            <PersonChip user={which.user} onPick={(user) => set({ user })} />
            <LibraryChip library={which.library} onPick={(library) => set({ library })} />
          </div>
        )}
        {!playback && (
          <div className="md:ml-auto">
            <Choice label="Count by" options={[['time', 'Time watched'], ['plays', 'Viewings']] as const} value={by} onPick={(v) => set({ by: v === 'plays' ? v : undefined })} />
          </div>
        )}
      </div>

      {keptFrom && !!viewings && !stale && (
        <p className="mt-3.5 text-[13px] text-neutral-400">
          {keptWords(keptFrom, new Date(), charts)}
          {manage && (
            <>
              {' '}
              <Link to="/settings/history" className={quietLink}>
                History settings
              </Link>
            </>
          )}
        </p>
      )}

      {playback ? <Playback of={played} which={which} /> : <Watching of={cards} which={which} by={by} order={search.order} onOrder={(order) => set({ order })} />}
      {viewings === 0 && !stale && <Nothing>{nothingWords(days, keptFrom, new Date())}</Nothing>}
    </div>
  )
}
