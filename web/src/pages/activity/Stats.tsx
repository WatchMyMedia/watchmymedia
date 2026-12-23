import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { cardsQuery, heatmapQuery, seriesQuery, type Cards, type Series } from '../../api/stats'
import { Choice, Failed, Figures, Heading, Nothing, Ranked, type Asked, type RankedItem } from '../../components/activity/Parts'
import { PersonChip } from '../../components/activity/PersonChip'
import { ranked } from '../../components/activity/ranked'
import { quietLink } from '../../components/activity/styles'
import { ChartSection, DataTable, Key } from '../../components/charts/ChartCard'
import { Heatmap } from '../../components/charts/Heatmap'
import { hourLabel, weekday } from '../../components/charts/format'
import { ON_SERIES, SERIES_COLOR } from '../../components/charts/palette'
import { StackedColumns, type ColumnSeries } from '../../components/charts/StackedColumns'
import { thumb } from '../../components/thumb'
import { periodWords, viewingsWords, watchedWords } from '../../lib/activityWords'
import { dateFormat } from '../../lib/dateFormat'
import { busiestWords, changeWords, conversionReasons, deviceNote, percentOf, playShares, reasonsNote } from '../../lib/statsWords'
import { useActivityAdmin, type HistorySearch, type StatsSearch } from './shared'

const PERIODS: [number, string][] = [
  [7, '7 days'],
  [30, '30 days'],
  [90, '90 days'],
  [365, '12 months'],
  [0, 'All time'],
]

const MINUTE = 60_000
const HOUR = 60 * MINUTE

/** A day ("2026-12-01") or a month ("2026-12") the server counted by, said one way or the other. */
function bucketWords(b: string, day: Intl.DateTimeFormatOptions, month: Intl.DateTimeFormatOptions): string {
  const [y, m, d] = b.split('-').map(Number)
  return dateFormat(d ? day : month).format(new Date(y, m - 1, d ?? 1))
}

const dayTick = (b: string) => bucketWords(b, { day: 'numeric', month: 'short' }, { month: 'short', year: '2-digit' })
const dayTitle = (b: string) => bucketWords(b, { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' }, { month: 'long', year: 'numeric' })

/** Lines from the server as chart series, in hours when showing time. */
function toSeries(s: Series, per: number): ColumnSeries[] {
  const labels: Record<string, string> = { episode: 'Episodes', movie: 'Movies', file: 'Unmatched files' }
  const order = ['episode', 'movie', 'file']
  return s.lines
    .map((line) => ({ key: line.key, label: labels[line.key] ?? line.label, color: SERIES_COLOR[line.key] ?? SERIES_COLOR.file, values: line.values.map((v) => v / per) }))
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
  const cards = useQuery(cardsQuery({ days, by, user, conversions: true, compare: true }))
  const types = useQuery(seriesQuery({ days, by, user, split: 'type', bucket }))
  const c = cards.data

  // The same viewings in History.
  const history: HistorySearch = { ...(user ? { user } : {}), ...(days ? { days } : {}) }
  const fade = `transition-opacity ${cards.isPlaceholderData ? 'opacity-50' : ''}`

  return (
    <div className="pt-5">
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2.5">
        <div className="flex flex-wrap gap-2" role="group" aria-label="Period">
          {PERIODS.map(([d, l]) => (
            <button key={d} type="button" aria-pressed={days === d} onClick={() => set({ days: d === 30 ? undefined : d })} className={`chip ${thumb}`}>
              {l}
            </button>
          ))}
        </div>
        {admin && <PersonChip user={user} onPick={(id) => set({ user: id })} />}
        <span className="flex-1 max-md:hidden" />
        <Choice label="Count by" options={[['time', 'Time watched'], ['plays', 'Viewings']] as const} value={by} onPick={(v) => set({ by: v === 'plays' ? 'plays' : undefined })} />
      </div>

      <TheFigures of={cards} cards={c} days={days} className={fade} />

      {c?.plays === 0 ? (
        <Nothing>Nothing was watched {periodWords(days) || 'yet'}.</Nothing>
      ) : (
        <>
          <EachDay of={types} data={types.data} bucket={bucket} onOpen={bucket === 'day' ? (b) => void navigate({ to: '/activity/history', search: { ...(user ? { user } : {}), from: b, to: b } }) : undefined} />

          <div className="mt-[30px] grid grid-cols-[repeat(auto-fit,minmax(min(460px,100%),1fr))] items-start gap-x-5 gap-y-7">
            <HowItPlayed cards={c} days={days} bucket={bucket} user={user} history={history} />
            <div className="min-w-0">
              <WhenPeopleWatch days={days} by={by} user={user} who={!admin ? 'you' : user ? 'they' : 'people'} />
              {(c ? c.topDevices.length > 0 : cards.isError) && (
                <section aria-labelledby="h-what" className={`mt-7 ${fade}`}>
                  <Heading id="h-what" title="On what" note={c && (c.topDevices.length < TOP ? `${c.topDevices.length} ${c.topDevices.length === 1 ? 'device' : 'devices'}` : 'the five used most')} />
                  {c ? (
                    <div className="panel mt-3.5 px-[18px] py-1.5">
                      <Ranked items={ranked(c.topDevices, by).map((it, i) => ({ ...it, detail: deviceNote(c.topDevices[i].subtitle, admin && !user) }))} />
                    </div>
                  ) : (
                    <Failed of={cards} />
                  )}
                </section>
              )}
            </div>
          </div>

          {(c || cards.isError) && (
            <section aria-labelledby="h-most" className={`mt-[30px] ${fade}`}>
              <Heading id="h-most" title="Most watched" note={periodWords(days)} />
              {c ? (
                <div className="mt-3.5 grid grid-cols-[repeat(auto-fit,minmax(min(300px,100%),1fr))] items-start gap-4">
                  <Most title="Shows" items={ranked(c.topShows, by)} />
                  <Most title="Movies" items={ranked(c.topMovies, by)} />
                  {admin && !user && <Most title="People" items={ranked(c.topUsers, by)} />}
                </div>
              ) : (
                <Failed of={cards} />
              )}
            </section>
          )}
        </>
      )}
    </div>
  )
}

/** As many of each as the server ranks. */
const TOP = 5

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

/** The period in figures, each beside the same one for the period before where the server has that. */
function TheFigures({ of, cards: c, days, className }: { of: Asked; cards: Cards | undefined; days: number; className: string }) {
  const before = c?.previous
  const original = percentOf(c?.originalPlays, c?.plays)
  if (!c && of.isError) return <Failed of={of} />
  return (
    <section aria-label={days ? `The ${periodWords(days).replace(/^in the /, '')} in figures` : 'All time in figures'} className={`panel mt-[18px] ${className}`}>
      <Figures
        items={[
          { label: 'Watched', value: c ? watchedWords(c.playedMs) : '…', note: c && changeWords(c.playedMs, before?.playedMs, days, 'time') },
          { label: 'Viewings', value: c ? c.plays.toLocaleString('en-US') : '…', note: c && changeWords(c.plays, before?.plays, days, 'viewings') },
          // One person's cards have no people to be out of.
          ...(c?.watchers !== undefined && c.people ? [{ label: 'People who watched', value: `${c.watchers} of ${c.people}`, note: changeWords(c.watchers, before?.watchers, days, 'people') }] : []),
          ...(original !== undefined ? [{ label: 'Played as the file is', value: `${original}%`, note: changeWords(original, percentOf(before?.originalPlays, before?.plays), days, 'share') }] : []),
        ]}
      />
    </section>
  )
}

/** Each day or month in a column: the time in hours, or in minutes where the most of any is within one. */
function EachDay({ of, data, bucket, onOpen }: { of: Parameters<typeof ChartSection>[0]['of']; data: Series | undefined; bucket: 'day' | 'month'; onOpen?: (day: string) => void }) {
  const buckets = data?.buckets ?? []
  const byTime = data?.by === 'time'
  const most = data ? Math.max(0, ...buckets.map((_, i) => data.lines.reduce((n, l) => n + (l.values[i] ?? 0), 0))) : 0
  const per = !byTime ? 1 : most > HOUR ? HOUR : MINUTE
  const series = data ? toSeries(data, per) : []
  const words = (v: number) => (byTime ? watchedWords(v * per) : viewingsWords(Math.round(v)))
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
      of={of}
      chart={<StackedColumns label={`${byTime ? 'Time watched' : 'Viewings'} each ${bucket}, episodes and movies stacked`} unit={byTime ? (per === HOUR ? 'h' : 'min') : undefined} buckets={buckets} tick={dayTick} title={dayTitle} series={series} format={words} height={210} opens={onOpen && { says: 'See this day in History', go: onOpen }} />}
      table={<DataTable head={[bucket === 'day' ? 'Day' : 'Month', ...series.map((s) => s.label)]} rows={buckets.map((b, i) => [dayTitle(b), ...series.map((s) => words(s.values[i]))]).reverse()} />}
    />
  )
}

/** The split between original, sound converted and video converted, and why any of it was. */
function HowItPlayed({ cards, history, days, bucket, user }: Scope & { cards: Cards | undefined; history: HistorySearch }) {
  const modes = useQuery(seriesQuery({ days, by: 'plays', user, split: 'mode', bucket }))
  const shares = playShares(modes.data?.lines ?? [])
  const reasons = conversionReasons(cards?.conversions)
  const converted = cards?.conversions?.plays ?? 0
  const most = Math.max(1, ...reasons.map((r) => r.count))
  if (!shares.length && !modes.isError) return null
  const total = shares.reduce((n, s) => n + s.count, 0)
  return (
    <section aria-labelledby="h-how" className="min-w-0">
      <Heading id="h-how" title="How it played" note={total && total === cards?.plays ? viewingsWords(total) : undefined} />
      {!modes.data ? (
        <Failed of={modes} />
      ) : (
        <div className={`panel mt-3.5 p-[18px] transition-opacity ${modes.isPlaceholderData ? 'opacity-50' : ''}`}>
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
                  items={reasons.map((r) => ({ key: r.key, name: r.label, amount: viewingsWords(r.count), share: r.count / most, link: { to: '/activity/history', search: { ...history, reason: r.key } } }))}
                />
              </div>
              <p className="mt-3 text-[13px] text-neutral-400">{[reasonsNote(reasons, converted), 'Each line opens those viewings in History.'].filter(Boolean).join(' ')}</p>
            </>
          )}
        </div>
      )}
    </section>
  )
}

function WhenPeopleWatch({ days, by, user, who }: { days: number; by: 'time' | 'plays'; user?: number; who: 'you' | 'they' | 'people' }) {
  const heat = useQuery(heatmapQuery({ days, by, user }))
  const values = heat.data?.values.map((row) => row ?? new Array<number>(24).fill(0)) ?? []
  const byTime = heat.data?.by === 'time'
  const words = byTime ? watchedWords : viewingsWords
  const week = [1, 2, 3, 4, 5, 6, 0]
  return (
    <ChartSection
      id="h-when"
      title={who === 'you' ? 'When you watch' : who === 'they' ? 'When they watch' : 'When people watch'}
      note={busiestWords(values)}
      of={heat}
      chart={heat.data ? <Heatmap label={`${byTime ? 'Time watched' : 'Viewings started'} by weekday and hour`} values={values} max={heat.data.max} format={words} /> : null}
      table={<DataTable head={['Hour', ...week.map((d) => weekday(d))]} rows={Array.from({ length: 24 }, (_, h) => [hourLabel(h), ...week.map((d) => words(values[d]?.[h] ?? 0))])} />}
    />
  )
}
