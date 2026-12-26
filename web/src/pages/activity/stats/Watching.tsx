import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { PageChevron } from '../../../components/Icon'
import { heatmapQuery, RANKED, seriesQuery, type Cards, type Series, type Which } from '../../../api/stats'
import { Choice, Failed, Figures, Heading, Ranked, type Asked, type RankedItem } from '../../../components/activity/Parts'
import { DeviceLink } from '../../../components/activity/links'
import { ranked } from '../../../components/activity/ranked'
import { quietLink } from '../../../components/activity/styles'
import { ChartSection, DataTable, Key } from '../../../components/charts/ChartCard'
import { Heatmap } from '../../../components/charts/Heatmap'
import { bucketTick, bucketTitle, hourLabel, weekday } from '../../../components/charts/format'
import { ON_SERIES, SERIES_COLOR } from '../../../components/charts/palette'
import { StackedColumns, type ColumnSeries } from '../../../components/charts/StackedColumns'
import { periodWords, viewingsWords, watchedWords } from '../../../lib/activityWords'
import { busiestWords, changeWords, conversionReasons, deviceNote, mostlyWords, percentOf, playShares, reasonsNote, type ConversionReason } from '../../../lib/statsWords'
import { columnsOf, inHistory, useActivityAdmin, type StatsSearch } from '../shared'

const MINUTE = 60_000
const HOUR = 60 * MINUTE

/** Lines from the server as chart series, in hours when showing time. */
function toSeries(s: Series, per: number): ColumnSeries[] {
  const labels: Record<string, string> = { episode: 'Episodes', movie: 'Movies', file: 'Unmatched files' }
  const order = ['episode', 'movie', 'file']
  return s.lines
    .map((line) => ({ key: line.key, label: labels[line.key] ?? line.label, color: SERIES_COLOR[line.key] ?? SERIES_COLOR.file, values: line.values.map((v) => v / per) }))
    .sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key))
}

/** Which plays, and what the page counts them by. */
type Counted = { which: Which; by: 'time' | 'plays' }

/**
 * What was watched: the period in a strip of figures, each day's watching, how
 * it played and why some of it was converted, when people watch and on what,
 * and what was watched most. Each chart has its numbers as a table.
 */
export function Watching({ of: cards, which, by, order, onOrder }: Counted & { of: UseQueryResult<Cards>; order: StatsSearch['order']; onOrder: (order: StatsSearch['order']) => void }) {
  const admin = useActivityAdmin()
  const navigate = useNavigate()
  const { days, user } = which
  const bucket = columnsOf(days)
  const types = useQuery(seriesQuery({ ...which, by, split: 'type', bucket }))
  const c = cards.data
  // One person's have nobody to be ranked among.
  const everyone = admin && !user
  const byPeople = everyone && order === 'people'
  const fade = `transition-opacity ${cards.isPlaceholderData ? 'opacity-50' : ''}`

  return (
    <>
      <TheFigures of={cards} cards={c} days={days} className={fade} />

      {c?.plays !== 0 && (
        <>
          <EachDay of={types} data={types.data} bucket={bucket} onOpen={bucket === 'day' ? (b) => void navigate({ to: '/activity/history', search: inHistory(which, { from: b, to: b }) }) : undefined} />

          <div className="mt-[30px] grid grid-cols-[repeat(auto-fit,minmax(min(460px,100%),1fr))] items-start gap-x-5 gap-y-7">
            <HowItPlayed cards={c} which={which} />
            <div className="min-w-0">
              <WhenPeopleWatch which={which} by={by} who={!admin ? 'you' : user ? 'they' : 'people'} />
              {(c ? c.topDevices.length > 0 : cards.isError) && (
                <section aria-labelledby="h-what" className={`mt-7 ${fade}`}>
                  <Heading id="h-what" title="On what" note={c && (c.topDevices.length < RANKED ? `${c.topDevices.length} ${c.topDevices.length === 1 ? 'device' : 'devices'}` : 'the five used most')}>
                    {/* Only an admin has the devices' own tab. */}
                    {admin && (
                      <Link to="/activity/devices" className="more">
                        All devices
                        <PageChevron />
                      </Link>
                    )}
                  </Heading>
                  {c ? (
                    <div className="panel mt-3.5 px-[18px] py-1.5">
                      <Ranked items={ranked(c.topDevices, by).map((it, i) => ({ ...it, detail: deviceNote(c.topDevices[i].subtitle, everyone), link: deviceLink(admin, c.topDevices[i].deviceId) }))} />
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
              <Heading id="h-most" title="Most watched" note={periodWords(days)}>
                {everyone && !!c && c.topShows.length + c.topMovies.length > 0 && (
                  <div className="ml-auto max-md:ml-0 max-md:basis-full">
                    <Choice label="Order shows and movies" options={[['most', by === 'time' ? 'By time' : 'By viewings'], ['people', 'By people']] as const} value={byPeople ? 'people' : 'most'} onPick={(v) => onOrder(v === 'people' ? v : undefined)} />
                  </div>
                )}
              </Heading>
              {c ? (
                <div className="mt-3.5 grid grid-cols-[repeat(auto-fit,minmax(min(300px,100%),1fr))] items-start gap-4">
                  <Most title="Shows" items={byPeople ? ranked(c.popularShows, 'people') : ranked(c.topShows, by)} />
                  <Most title="Movies" items={byPeople ? ranked(c.popularMovies, 'people') : ranked(c.topMovies, by)} />
                  {everyone && <Most title="People" items={ranked(c.topUsers, by)} />}
                </div>
              ) : (
                <Failed of={cards} />
              )}
            </section>
          )}
        </>
      )}
    </>
  )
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
      chart={<StackedColumns label={`${byTime ? 'Time watched' : 'Viewings'} each ${bucket}, episodes and movies stacked`} unit={byTime ? (per === HOUR ? 'h' : 'min') : undefined} buckets={buckets} tick={bucketTick} title={bucketTitle} series={series} format={words} height={210} opens={onOpen && { says: 'See this day in History', go: onOpen }} />}
      table={<DataTable head={[bucket === 'day' ? 'Day' : 'Month', ...series.map((s) => s.label)]} rows={buckets.map((b, i) => [bucketTitle(b), ...series.map((s) => words(s.values[i]))]).reverse()} />}
    />
  )
}

/** The split between original, sound converted and video converted, and why any of it was. */
function HowItPlayed({ cards, which }: { cards: Cards | undefined; which: Which }) {
  const modes = useQuery(seriesQuery({ ...which, by: 'plays', split: 'mode', bucket: columnsOf(which.days) }))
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
                  <Link to="/activity/history" search={inHistory(which, { mode: s.key === 'sound' ? 'audio' : 'transcode' })} className={quietLink}>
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
                  items={reasons.map((r) => ({ key: r.key, name: r.label, detail: mostlyFrom(r), amount: viewingsWords(r.count), share: r.count / most, link: { to: '/activity/history', search: inHistory(which, { reason: r.key }) } }))}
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

/** A device's own page, which only an admin may open. */
const deviceLink = (admin: boolean, id: number | undefined): RankedItem['link'] => (admin && id ? { to: '/activity/devices/$deviceId', params: { deviceId: String(id) } } : undefined)

/** Under a reason, what it mostly came from: a device, or a person, whose page it opens. */
function mostlyFrom(reason: ConversionReason) {
  const mostly = mostlyWords(reason)
  if (!mostly) return undefined
  const { before, from, after } = mostly
  return (
    <>
      {before}
      {'device' in from ? (
        <DeviceLink device={from.device} className={quietLink} />
      ) : (
        <Link to="/activity/users/$userId" params={{ userId: String(from.person.id) }} className={quietLink}>
          {from.says}
        </Link>
      )}
      {after}
    </>
  )
}

function WhenPeopleWatch({ which, by, who }: Counted & { who: 'you' | 'they' | 'people' }) {
  const heat = useQuery(heatmapQuery({ ...which, by }))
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
