import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { activityUsersQuery } from '../../api/activity'
import { cardsQuery, heatmapQuery, seriesQuery, type Cards, type Series, type StatItem } from '../../api/stats'
import { Choice, Figures, FilterChip, Heading, Nothing, Ranked, type RankedItem } from '../../components/activity/Parts'
import { choices } from '../../components/activity/choices'
import { quietLink } from '../../components/activity/styles'
import { ChartSection, DataTable, Key } from '../../components/charts/ChartCard'
import { Heatmap } from '../../components/charts/Heatmap'
import { hourLabel, weekday } from '../../components/charts/format'
import { ON_SERIES, SERIES_COLOR } from '../../components/charts/palette'
import { StackedColumns, type ColumnSeries } from '../../components/charts/StackedColumns'
import { busiestWords, changeWords, conversionReasons, peopleSince, periodWords, playShares, reasonsNote, watchedWords, type PlayShare } from '../../lib/activityWords'
import { itemLink, viewingsWords } from '../../lib/viewings'
import { useActivityAdmin, type HistorySearch, type StatsSearch } from './shared'

const PERIODS: [number, string][] = [
  [7, '7 days'],
  [30, '30 days'],
  [90, '90 days'],
  [365, '12 months'],
  [0, 'All time'],
]

const HOUR = 3_600_000

/** The same four figures for the period before, to set beside these. */
type Before = { playedMs: number; plays: number; people?: number; original?: number }

/** The period before's figures; none for all time, or where the server doesn't send them. */
function beforeOf(cards: Cards | undefined): Before | undefined {
  void cards
  return undefined
}

/** The viewings a reason was behind, as History's search; none until History can be narrowed by a reason. */
function reasonSearch(reason: string, search: HistorySearch): HistorySearch | undefined {
  void reason
  void search
  return undefined
}

function dayTick(b: string): string {
  const [y, m, d] = b.split('-').map(Number)
  return new Date(y, m - 1, d ?? 1).toLocaleDateString(undefined, d ? { day: 'numeric', month: 'short' } : { month: 'short', year: '2-digit' })
}

function dayTitle(b: string): string {
  const [y, m, d] = b.split('-').map(Number)
  return new Date(y, m - 1, d ?? 1).toLocaleDateString(undefined, d ? { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' } : { month: 'long', year: 'numeric' })
}

/** Lines from the server as chart series, in hours when showing time. */
function toSeries(s: Series | undefined, byTime: boolean): ColumnSeries[] {
  if (!s) return []
  const labels: Record<string, string> = { episode: 'Episodes', movie: 'Movies', file: 'Unmatched files' }
  const order = ['episode', 'movie', 'file']
  return s.lines
    .map((line) => ({ key: line.key, label: labels[line.key] ?? line.label, color: SERIES_COLOR[line.key] ?? SERIES_COLOR.file, values: line.values.map((v) => (byTime ? v / HOUR : v)) }))
    .sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key))
}

/**
 * Stats: the period in a strip of figures, each day's watching, how it played
 * and why some of it was converted, when people watch and on what, and what
 * was watched most. Each chart has its numbers as a table.
 */
export function Stats({ search }: { search: StatsSearch }) {
  const admin = useActivityAdmin()
  const navigate = useNavigate()
  const set = (patch: Partial<StatsSearch>) => void navigate({ to: '.', search: { ...search, ...patch }, replace: true })
  const days = search.days ?? 30
  const byTime = search.by !== 'plays'
  const by = byTime ? 'time' : 'plays'
  const user = admin ? search.user : undefined
  const bucket = days === 0 || days > 90 ? 'month' : 'day'
  const users = useQuery({ ...activityUsersQuery, enabled: admin })
  const cards = useQuery(cardsQuery({ days, by, user, conversions: true }))
  const types = useQuery(seriesQuery({ days, by, user, split: 'type', bucket }))
  const c = cards.data

  // The same viewings in History.
  const history: HistorySearch = { ...(user ? { user } : {}), ...(days ? { days } : {}) }
  const amount = (it: StatItem) => (byTime ? watchedWords(it.playedMs) : viewingsWords(it.plays))
  const people: [number | undefined, string][] = [[undefined, 'Everyone'], ...(users.data?.items ?? []).map((u): [number, string] => [u.user.id, u.user.name])]
  const fade = `transition-opacity ${cards.isPlaceholderData ? 'opacity-50' : ''}`

  return (
    <div className="pt-5">
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2.5">
        <div className="flex flex-wrap gap-2" role="group" aria-label="Period">
          {PERIODS.map(([d, l]) => (
            <button key={d} type="button" aria-pressed={days === d} onClick={() => set({ days: d === 30 ? undefined : d })} className="chip">
              {l}
            </button>
          ))}
        </div>
        {admin && <FilterChip name="Person" value={people.find(([id]) => id === user)?.[1] ?? 'One person'} set={!!user} items={choices(people, user, (id) => set({ user: id }))} />}
        <span className="flex-1 max-md:hidden" />
        <Choice label="Count by" options={[['time', 'Time watched'], ['plays', 'Viewings']] as const} value={by} onPick={(v) => set({ by: v === 'plays' ? 'plays' : undefined })} />
      </div>

      {cards.isError && <p className="mt-4 text-red-400">{cards.error.message}</p>}

      <TheFigures cards={c} days={days} bucket={bucket} user={user} everyone={admin && !user ? users.data?.items : undefined} className={fade} />

      {c?.plays === 0 ? (
        <Nothing>Nothing was watched {periodWords(days) || 'yet'}.</Nothing>
      ) : (
        <>
          <EachDay series={toSeries(types.data, byTime)} buckets={types.data?.buckets ?? []} bucket={bucket} byTime={byTime} dimmed={types.isPlaceholderData} onOpen={bucket === 'day' ? (b) => void navigate({ to: '/activity/history', search: { ...(user ? { user } : {}), from: b, to: b } }) : undefined} />

          <div className="mt-[30px] grid grid-cols-[repeat(auto-fit,minmax(min(460px,100%),1fr))] items-start gap-x-5 gap-y-7">
            <HowItPlayed cards={c} days={days} bucket={bucket} user={user} history={history} />
            <div className="min-w-0">
              <WhenPeopleWatch days={days} by={by} user={user} who={!admin ? 'you' : user ? 'they' : 'people'} />
              {!!c?.topDevices.length && (
                <section aria-labelledby="h-what" className={`mt-7 ${fade}`}>
                  <Heading id="h-what" title="On what" note={c.topDevices.length < TOP ? `${c.topDevices.length} ${c.topDevices.length === 1 ? 'device' : 'devices'}` : 'the five used most'} />
                  <div className="panel mt-3.5 px-[18px] py-1.5">
                    <Ranked items={ranked(c.topDevices, amount, byTime).map((it, i) => ({ ...it, name: [it.name, admin && !user ? c.topDevices[i].subtitle?.split(' · ')[0] : ''].filter(Boolean).join(' · ') }))} />
                  </div>
                </section>
              )}
            </div>
          </div>

          {c && (
            <section aria-labelledby="h-most" className={`mt-[30px] ${fade}`}>
              <Heading id="h-most" title="Most watched" note={periodWords(days)} />
              <div className="mt-3.5 grid grid-cols-[repeat(auto-fit,minmax(min(300px,100%),1fr))] items-start gap-4">
                <Most title="Shows" items={ranked(c.topShows, amount, byTime)} />
                <Most title="Movies" items={ranked(c.topMovies, amount, byTime)} />
                {admin && !user && <Most title="People" items={ranked(c.topUsers, amount, byTime)} />}
              </div>
            </section>
          )}
        </>
      )}
    </div>
  )
}

/** As many of each as the server ranks. */
const TOP = 5

/** Ranked items as lines: each linked to its own page, its bar beside the most of them. */
function ranked(items: readonly StatItem[], amount: (it: StatItem) => string, byTime: boolean): RankedItem[] {
  const of = (it: StatItem) => (byTime ? it.playedMs : it.plays)
  const most = Math.max(1, ...items.map(of))
  return items.map((it, i) => ({
    key: `${it.movieId ?? ''}-${it.showId ?? ''}-${it.userId ?? ''}-${it.deviceId ?? ''}-${i}`,
    name: it.title,
    link: it.deviceId ? undefined : it.userId ? { to: '/activity/users/$userId', params: { userId: String(it.userId) } } : itemLink({ ...it, type: it.movieId ? 'movie' : 'episode' }) ?? undefined,
    amount: amount(it),
    share: of(it) / most,
    poster: it.posterPath,
    person: !!it.userId && !it.deviceId,
  }))
}

function Most({ title, items }: { title: string; items: RankedItem[] }) {
  if (!items.length) return null
  return (
    <div className="panel px-[18px] pb-2 pt-3.5">
      <h3 className="text-sm font-semibold">{title}</h3>
      <Ranked items={items} pictures />
    </div>
  )
}

type Scope = { days: number; bucket: 'day' | 'month'; user?: number }

/** How each viewing was sent, counted: the strip's share and the split bar are the same request. */
function useShares({ days, bucket, user }: Scope): { shares: PlayShare[]; dimmed: boolean } {
  const modes = useQuery(seriesQuery({ days, by: 'plays', user, split: 'mode', bucket }))
  return { shares: playShares(modes.data?.lines ?? []), dimmed: modes.isPlaceholderData }
}

/** The period in figures, each beside the same one for the period before where the server tells it. */
function TheFigures({ cards: c, days, bucket, user, everyone, className }: Scope & { cards: Cards | undefined; everyone?: readonly Parameters<typeof peopleSince>[0][number][]; className: string }) {
  const { shares } = useShares({ days, bucket, user })
  const [now] = useState(Date.now)
  const before = beforeOf(c)
  const watched = everyone && Math.min(everyone.length, peopleSince(everyone, days, now))
  const original = shares.find((s) => s.key === 'original')?.share ?? 0
  return (
    <section aria-label={days ? `The ${periodWords(days).replace(/^in the /, '')} in figures` : 'All time in figures'} className={`panel mt-[18px] ${className}`}>
      <Figures
        items={[
          { label: 'Watched', value: c ? watchedWords(c.playedMs) : '…', note: c && changeWords(c.playedMs, before?.playedMs, days, 'time') },
          { label: 'Viewings', value: c ? c.plays.toLocaleString('en-US') : '…', note: c && changeWords(c.plays, before?.plays, days, 'viewings') },
          ...(watched !== undefined ? [{ label: 'People who watched', value: `${watched} of ${everyone!.length}`, note: changeWords(watched, before?.people, days, 'people') }] : []),
          ...(shares.length ? [{ label: 'Played as the file is', value: `${original}%`, note: changeWords(original, before?.original, days, 'share') }] : []),
        ]}
      />
    </section>
  )
}

function EachDay({ series, buckets, bucket, byTime, dimmed, onOpen }: { series: ColumnSeries[]; buckets: string[]; bucket: 'day' | 'month'; byTime: boolean; dimmed: boolean; onOpen?: (bucket: string) => void }) {
  const words = (v: number) => (byTime ? watchedWords(v * HOUR) : viewingsWords(Math.round(v)))
  return (
    <ChartSection
      id="h-days"
      className="mt-[30px]"
      title={bucket === 'day' ? 'Each day' : 'Each month'}
      note={
        <span className="inline-flex flex-wrap items-center gap-x-3.5 gap-y-1">
          {series.map((s) => (
            <Key key={s.key} color={s.color}>
              {s.label}
            </Key>
          ))}
        </span>
      }
      dimmed={dimmed}
      chart={<StackedColumns label={`${byTime ? 'Hours watched' : 'Viewings'} each ${bucket}, episodes and movies stacked`} buckets={buckets} tick={dayTick} title={dayTitle} series={series} format={words} height={210} onOpen={onOpen} />}
      table={<DataTable head={[bucket === 'day' ? 'Day' : 'Month', ...series.map((s) => s.label)]} rows={buckets.map((b, i) => [dayTitle(b), ...series.map((s) => words(s.values[i]))]).reverse()} />}
    />
  )
}

/** The split between original, sound converted and video converted, and why any of it was. */
function HowItPlayed({ cards, history, ...scope }: Scope & { cards: Cards | undefined; history: HistorySearch }) {
  const { shares, dimmed } = useShares(scope)
  const reasons = conversionReasons(cards?.conversions)
  const converted = cards?.conversions?.plays ?? 0
  const most = Math.max(1, ...reasons.map((r) => r.count))
  const opens = reasons.some((r) => reasonSearch(r.key, history))
  if (!shares.length) return null
  const total = shares.reduce((n, s) => n + s.count, 0)
  return (
    <section aria-labelledby="h-how" className="min-w-0">
      <Heading id="h-how" title="How it played" note={total === cards?.plays ? viewingsWords(total) : undefined} />
      <div className={`panel mt-3.5 p-[18px] transition-opacity ${dimmed ? 'opacity-50' : ''}`}>
        <div role="img" aria-label={shares.map((s) => `${s.label} ${s.share}%`).join(', ')} className="flex h-[30px] gap-0.5">
          {shares.map((s) => (
            <span key={s.key} className="flex min-w-[38px] items-center overflow-hidden rounded px-2 text-[12.5px] font-semibold" style={{ flex: `${s.share} 1 0`, background: SERIES_COLOR[s.key], color: ON_SERIES[s.key] }}>
              {s.share}%
            </span>
          ))}
        </div>
        <ul className="mt-3.5 flex flex-col gap-2 text-[13.5px]">
          {shares.map((s, i) => (
            <li key={s.key} className="flex items-center gap-2">
              <i aria-hidden="true" className="block size-3 rounded-[3px]" style={{ background: SERIES_COLOR[s.key] }} />
              {/* The original is two of History's ways of sending, a file as it is and one repackaged, and it narrows by one. */}
              {s.key === 'original' ? (
                s.label
              ) : (
                <Link to="/activity/history" search={{ ...history, mode: s.key === 'sound' ? 'audio' : 'transcode' }} className={quietLink}>
                  {s.label}
                </Link>
              )}
              <span className="text-neutral-400">{i ? s.count.toLocaleString('en-US') : viewingsWords(s.count)}</span>
            </li>
          ))}
        </ul>
        {reasons.length > 0 && (
          <>
            <h3 className="mt-[22px] text-[14.5px] font-semibold">Why it was converted</h3>
            <div className="mt-1">
              <Ranked
                places={false}
                items={reasons.map((r) => {
                  const search = reasonSearch(r.key, history)
                  return { key: r.key, name: r.label, amount: viewingsWords(r.count), share: r.count / most, link: search && { to: '/activity/history' as const, search } }
                })}
              />
            </div>
            <p className="mt-3 text-[13px] text-neutral-400">{[reasonsNote(reasons, converted), opens ? 'Each line opens those viewings in History.' : ''].filter(Boolean).join(' ')}</p>
          </>
        )}
      </div>
    </section>
  )
}

function WhenPeopleWatch({ days, by, user, who }: { days: number; by: 'time' | 'plays'; user?: number; who: 'you' | 'they' | 'people' }) {
  const heat = useQuery(heatmapQuery({ days, by, user }))
  const values = heat.data?.values.map((row) => row ?? new Array<number>(24).fill(0)) ?? []
  const words = (v: number) => (by === 'time' ? watchedWords(v) : viewingsWords(v))
  const week = [1, 2, 3, 4, 5, 6, 0]
  return (
    <ChartSection
      id="h-when"
      title={who === 'you' ? 'When you watch' : who === 'they' ? 'When they watch' : 'When people watch'}
      note={busiestWords(values)}
      dimmed={heat.isPlaceholderData}
      chart={heat.data ? <Heatmap label={`${by === 'time' ? 'Time watched' : 'Viewings started'} by weekday and hour`} values={values} max={heat.data.max} format={words} /> : null}
      table={<DataTable head={['Hour', ...week.map((d) => weekday(d))]} rows={Array.from({ length: 24 }, (_, h) => [hourLabel(h), ...week.map((d) => words(values[d]?.[h] ?? 0))])} />}
    />
  )
}
