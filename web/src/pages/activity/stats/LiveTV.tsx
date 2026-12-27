import type { UseQueryResult } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { LiveStats } from '../../../api/stats'
import { Bar, Disclosure, Failed, Figures, Heading, Nothing, PlainTable, Ranked, type Column } from '../../../components/activity/Parts'
import { ChartSection, DataTable } from '../../../components/charts/ChartCard'
import { bucketTick, bucketTitle, timeScale } from '../../../components/charts/format'
import { GOLD } from '../../../components/charts/palette'
import { StackedColumns } from '../../../components/charts/StackedColumns'
import { PageChevron } from '../../../components/Icon'
import { periodWords, watchedWords } from '../../../lib/activityWords'
import { count, plural } from '../../../lib/format'
import { anyLive, channelName, countedFrom, fullDays, lastOn, liveBuckets, liveFigures, nothingLive, recordingsWords, serverToday, type LiveChannel } from '../../../lib/liveStatsWords'
import { timesWords } from '../../../lib/wording'
import { columnsOf } from '../shared'

type Of = UseQueryResult<LiveStats>

const quiet = 'text-[13px] text-neutral-400'

/** As many channels as are listed before the rest are folded away. */
const CHANNELS_SHOWN = 12

/**
 * What was watched live: each day, the channels, when no tuner was free and
 * how the recordings came out. An admin's, and nobody's name is in it: the
 * server keeps a total for each channel and day, and nothing else.
 */
export function LiveTV({ of }: { of: Of }) {
  const s = of.data
  if (!s) return <Failed of={of} />
  const now = serverToday(s)
  const from = countedFrom(s, now)
  const full = fullDays(s.days, now)
  const recordings = recordingsWords(s.recordings)
  return (
    <>
      {from && <p className={`mt-3.5 ${quiet}`}>{from}</p>}
      {anyLive(s) ? (
        <section aria-label={s.period ? `Live TV ${periodWords(s.period)}, in figures` : 'Live TV for all time, in figures'} className={`panel mt-[18px] ${fade(of)}`}>
          <Figures items={liveFigures(s)} />
        </section>
      ) : (
        <div className={fade(of)}>
          <Nothing>{nothingLive(s)}</Nothing>
        </div>
      )}

      {s.playedMs > 0 && <EachDay of={of} s={s} />}
      {s.channels.length > 0 && <Channels channels={s.channels} now={now} className={fade(of)} />}

      {(full.lines.length > 0 || recordings) && (
        <div className={`mt-[30px] grid grid-cols-[repeat(auto-fit,minmax(min(460px,100%),1fr))] items-start gap-x-5 gap-y-7 ${fade(of)}`}>
          {full.lines.length > 0 && (
            <section aria-labelledby="h-full" className="min-w-0">
              <Heading id="h-full" title="When no tuner was free" />
              <div className="panel mt-3.5 px-[18px] pb-3.5 pt-1.5">
                <Ranked places={false} items={full.lines} />
                <p className={`border-t border-line pt-2.5 ${quiet}`}>{[full.rest, 'Someone chose a channel while every tuner was in use.', recordings && 'A recording that found none is counted with the recordings.'].filter(Boolean).join(' ')}</p>
              </div>
            </section>
          )}
          {recordings && (
            <section aria-labelledby="h-recorded" className="min-w-0">
              <Heading id="h-recorded" title="Recordings">
                <Link to="/live-tv/recordings" className="more">
                  Open Recordings
                  <PageChevron />
                </Link>
              </Heading>
              <div className="panel mt-3.5">
                <Figures items={recordings.figures} />
                {(recordings.reasons.length > 0 || recordings.kept) && (
                  <div className="border-t border-line px-[18px] pb-3.5 pt-1.5">
                    {recordings.reasons.length > 0 && <Ranked places={false} items={recordings.reasons} />}
                    {recordings.kept && <p className={`pt-2 ${quiet}`}>{recordings.kept}</p>}
                  </div>
                )}
              </div>
            </section>
          )}
        </div>
      )}
      <p className={`mt-[22px] max-w-[760px] ${quiet}`}>The server keeps one total for each channel and day, with nobody’s name and no programs. Anyone whose history isn’t recorded isn’t counted, and History lists nothing watched live.</p>
    </>
  )
}

const fade = (of: Of) => `transition-opacity ${of.isPlaceholderData ? 'opacity-50' : ''}`

/** The time watched live in each day's column, or each month's. */
function EachDay({ of, s }: { of: Of; s: LiveStats }) {
  const by = columnsOf(s.period)
  const columns = liveBuckets(s, by)
  const { per, unit } = timeScale(Math.max(...columns.map((c) => c.playedMs)))
  return (
    <ChartSection
      id="h-live-days"
      className="mt-[30px]"
      title={by === 'day' ? 'Each day' : 'Each month'}
      note="time watched live, on any channel"
      of={of}
      chart={
        <StackedColumns
          label={`Time watched live each ${by}`}
          unit={unit}
          buckets={columns.map((c) => c.bucket)}
          tick={bucketTick}
          title={bucketTitle}
          series={[{ key: 'live', label: 'Watched live', color: GOLD[0], values: columns.map((c) => c.playedMs / per) }]}
          format={(v) => watchedWords(v * per)}
          height={170}
        />
      }
      table={<DataTable head={[by === 'day' ? 'Day' : 'Month', 'Watched live', 'Viewings', 'No tuner free']} rows={columns.map((c) => [bucketTitle(c.bucket), watchedWords(c.playedMs), count(c.viewings), count(c.refused)]).reverse()} />}
    />
  )
}

/** Every channel watched or chosen in vain, the most watched first. */
function Channels({ channels, now, className }: { channels: LiveChannel[]; now: Date; className: string }) {
  const most = Math.max(1, ...channels.map((c) => c.playedMs))
  const columns: Column<LiveChannel>[] = [
    {
      head: 'Channel',
      cell: (c) => (
        <>
          <b className="break-words font-semibold">{channelName(c)}</b>
          {c.name && <span className="block text-[12.5px] text-neutral-400">{c.number}</span>}
        </>
      ),
    },
    {
      head: 'Watched',
      className: 'w-[28%]',
      cell: (c) => (
        <>
          {c.playedMs > 0 ? watchedWords(c.playedMs) : 'Not watched'}
          {c.playedMs > 0 && <Bar share={c.playedMs / most} className="mt-1.5" />}
          {/* A narrow table has no room for the column that says this. */}
          {c.refused > 0 && <span className="mt-1 block text-[12.5px] text-neutral-400 @min-[720px]:hidden">No tuner free {timesWords(c.refused)}</span>}
        </>
      ),
    },
    { head: 'Viewings', className: 'text-right! tabular-nums', cell: (c) => count(c.viewings) },
    { head: 'No tuner free', wide: true, className: 'text-right! tabular-nums', cell: (c) => (c.refused ? count(c.refused) : <span className="sr-only">Never</span>) },
    { head: 'Last watched', wide: true, cell: (c) => lastOn(c, now) || <span className="sr-only">Never</span> },
  ]
  const table = (label: string, rows: LiveChannel[]) => <PlainTable label={label} columns={columns} rows={rows} rowKey={(c) => `${c.number} ${c.name}`} />
  const rest = channels.slice(CHANNELS_SHOWN)
  return (
    <section aria-labelledby="h-channels" className={`mt-[30px] ${className}`}>
      <Heading id="h-channels" title="Channels" note="most watched first" />
      <div className="panel @container mt-3.5 overflow-x-auto">{table('Channels', channels.slice(0, CHANNELS_SHOWN))}</div>
      {rest.length > 0 && (
        <Disclosure name={plural(rest.length, 'more channel')}>
          <div className="@container overflow-x-auto">{table('More channels', rest)}</div>
        </Disclosure>
      )}
    </section>
  )
}
