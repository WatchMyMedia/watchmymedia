import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { liveTVCapabilitiesQuery } from '../../api/queries'
import { cardsQuery, liveStatsQuery, playbackQuery, titlesQuery } from '../../api/stats'
import { KeptLine } from '../../components/activity/KeptLine'
import { LibraryChip } from '../../components/activity/LibraryChip'
import { Choice, Nothing } from '../../components/activity/Parts'
import { PersonChip } from '../../components/activity/PersonChip'
import { TopLine } from '../../components/activity/TopLine'
import { thumb } from '../../components/thumb'
import { periodLength, periodWords, titlesWords, viewingsWords, watchedWords } from '../../lib/activityWords'
import { keptWords, nothingWords } from '../../lib/statsWords'
import { titlesAsked, viewingsKept } from '../../lib/titlesWords'
import { columnsOf, daysSaid, PERIODS, useActivityAdmin, type StatsSearch } from './shared'
import { Library } from './stats/Library'
import { LiveTV } from './stats/LiveTV'
import { Playback } from './stats/Playback'
import { Watching } from './stats/Watching'

const VIEWS: readonly { name: string; view: StatsSearch['view']; admins?: boolean }[] = [
  { name: 'Watching', view: undefined },
  { name: 'Playback', view: 'playback' },
  { name: 'Library', view: 'library', admins: true },
  { name: 'Live TV', view: 'live', admins: true },
]

/**
 * Stats, seen more than one way: what was watched, how well it played, and for
 * an admin the library's titles with what was watched of each, and what was
 * watched live on a server that has Live TV. The period is the same for all,
 * the library for all but Live TV, and the person for the first two; a
 * member's are their own, and one who follows an address to the titles or to
 * Live TV, which are everyone's, sees what they watched.
 */
export function Stats({ search }: { search: StatsSearch }) {
  const admin = useActivityAdmin()
  const navigate = useNavigate()
  const set = (patch: Partial<StatsSearch>) => void navigate({ to: '.', search: { ...search, ...patch }, replace: true })
  const view = !admin && VIEWS.some((v) => v.admins && v.view === search.view) ? undefined : search.view
  const hasLive = useQuery({ ...liveTVCapabilitiesQuery, enabled: admin }).data?.enabled || view === 'live'
  const days = search.days ?? 30
  const by = search.by ?? 'time'
  const which = { days, user: admin ? search.user : undefined, library: admin ? search.library : undefined }
  const asked = titlesAsked(search)
  const cards = useQuery({ ...cardsQuery({ ...which, by, conversions: true, compare: true }), enabled: !view })
  const played = useQuery({ ...playbackQuery(which), enabled: view === 'playback' })
  const titles = useInfiniteQuery({ ...titlesQuery(asked), enabled: view === 'library' })
  const live = useQuery({ ...liveStatsQuery(days), enabled: view === 'live' })
  const list = titles.data?.pages[0]
  const of = { watching: cards, playback: played, library: titles, live }[view ?? 'watching']
  const [viewings, playedMs] =
    view === 'live' ? [live.data?.viewings, live.data?.playedMs ?? 0] : view === 'playback' ? [played.data?.viewings, played.data?.playedMs ?? 0] : [cards.data?.plays, cards.data?.playedMs ?? 0]
  // What was watched live is kept as totals, which outlive the plays, and says for itself from when they are.
  const { keptFrom } = (view === 'live' ? undefined : view === 'library' ? list : view === 'playback' ? played.data : cards.data) ?? {}
  // What is shown while another choice is read is the last one's, and says nothing of this one.
  const stale = of.isPlaceholderData
  // How far back the charts go: one library's are counted from the plays kept, as are a member's who has limits, which this page isn't told of.
  const charts = view === 'playback' || which.library ? 'kept' : admin ? columnsOf(days) : undefined
  const kept = !keptFrom || stale ? '' : view === 'library' ? viewingsKept(keptFrom, new Date()) : viewings ? keptWords(keptFrom, new Date(), charts) : ''

  return (
    <div>
      <TopLine label="Which stats" views={VIEWS.filter((v) => (admin || !v.admins) && (v.view !== 'live' || hasLive)).map((v) => ({ name: v.name, link: { to: '/activity/stats', search: { ...search, view: v.view } }, on: v.view === view }))} of={of}>
        {view === 'library'
          ? !!list?.figures?.titles && (
              <>
                <b>{titlesWords(list.figures.titles)}</b> in {search.library ? 'this' : 'the'} library
              </>
            )
          : !!viewings && (
              <>
                <b>{viewingsWords(viewings)}</b>
                {playedMs > 0 && ` · ${watchedWords(playedMs)}`} {periodWords(days)}
              </>
            )}
      </TopLine>

      <div className="mt-3.5 flex flex-wrap items-center gap-x-3.5 gap-y-2.5">
        <div className="flex flex-wrap gap-2" role="group" aria-label="Period">
          {PERIODS.map((d) => (
            <button key={d} type="button" aria-pressed={days === d} onClick={() => set({ days: daysSaid(d) })} className={`chip ${thumb}`}>
              {d ? periodLength(d) : 'All time'}
            </button>
          ))}
        </div>
        {/* The list of titles has its library among its own filters, and is nobody's in particular; a channel is in no library, and nobody's name is kept with it. */}
        {admin && view !== 'library' && view !== 'live' && (
          <div className="flex flex-wrap gap-2">
            <PersonChip user={which.user} onPick={(user) => set({ user })} />
            <LibraryChip library={which.library} onPick={(library) => set({ library })} />
          </div>
        )}
        {!view && (
          <div className="md:ml-auto">
            <Choice label="Count by" options={[['time', 'Time watched'], ['plays', 'Viewings']] as const} value={by} onPick={(v) => set({ by: v === 'plays' ? v : undefined })} />
          </div>
        )}
      </div>

      {kept && <KeptLine>{kept}</KeptLine>}

      {view === 'library' ? (
        <Library of={titles} asked={asked} search={search} set={set} />
      ) : view === 'live' ? (
        <LiveTV of={live} />
      ) : view === 'playback' ? (
        <Playback of={played} which={which} />
      ) : (
        <Watching of={cards} which={which} by={by} order={search.order} onOrder={(order) => set({ order })} />
      )}
      {view !== 'library' && view !== 'live' && viewings === 0 && !stale && <Nothing>{nothingWords(days, keptFrom, new Date())}</Nothing>}
    </div>
  )
}
