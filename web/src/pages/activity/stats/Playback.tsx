import type { UseQueryResult } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { Playback as PlaybackStats, Which } from '../../../api/stats'
import { DeviceName } from '../../../components/activity/DeviceName'
import { Disclosure, Failed, Figures, Heading, Nothing, Ranked } from '../../../components/activity/Parts'
import { ChartSection, DataTable } from '../../../components/charts/ChartCard'
import { StackedColumns } from '../../../components/charts/StackedColumns'
import { bucketTick, bucketTitle } from '../../../components/charts/format'
import { GOLD, TROUBLE } from '../../../components/charts/palette'
import { periodWords, viewingsWords } from '../../../lib/activityWords'
import { count, plural } from '../../../lib/format'
import { noTroubleWords, playbackBuckets, playbackFigures, serverFigures, startLines, troubledDevices, troubledPlaces, troubledWays, type PlaybackBucket, type StartLine, type TroubleLine } from '../../../lib/playbackWords'
import { columnsOf, inHistory, useActivityAdmin } from '../shared'

type Of = UseQueryResult<PlaybackStats>
/** The period's days or months, as columns. */
type Columns = { by: 'day' | 'month'; columns: readonly PlaybackBucket[] }

const quiet = 'text-[13px] text-neutral-400'

/**
 * How well it played: how soon plays started, which had trouble and where, and
 * for an admin reading everyone's plays how busy the server was. What the
 * server doesn't know of a period is left out, not said to be nothing.
 */
export function Playback({ of, which }: { of: Of; which: Which }) {
  const p = of.data
  // One person's devices are all theirs.
  const whose = useActivityAdmin() && !which.user
  if (!p) return <Failed of={of} />
  if (!p.viewings) return null
  const by = columnsOf(p.period)
  const columns = playbackBuckets(p, by)
  const figures = playbackFigures(p, new Date())
  const starts = startLines(p.devices, whose)
  return (
    <>
      <div className={`transition-opacity ${of.isPlaceholderData ? 'opacity-50' : ''}`}>
        {figures.length > 0 && (
          <section aria-label={p.period ? `How well the ${periodWords(p.period).replace(/^in the /, '')} played, in figures` : 'How well all of it played, in figures'} className="panel mt-[18px]">
            <Figures items={figures} />
          </section>
        )}
        {!p.known && !p.starts && <Nothing>How these played isn’t known: they are from before the server kept it, or were cut off.</Nothing>}
      </div>

      {p.known > 0 && <Trouble of={of} p={p} which={which} whose={whose} by={by} columns={columns} />}

      {(starts.length > 0 || p.server) && (
        <div className="mt-[30px] grid grid-cols-[repeat(auto-fit,minmax(min(460px,100%),1fr))] items-start gap-x-5 gap-y-7">
          {starts.length > 0 && <Starts lines={starts} dim={of.isPlaceholderData} />}
          {p.server && <Busy of={of} server={p.server} library={!!which.library} by={by} columns={columns} />}
        </div>
      )}
    </>
  )
}

/** The viewings that had trouble: day by day, then on what, from where and how they were sent, each opening them in History. */
function Trouble({ of, p, which, whose, by, columns }: Columns & { of: Of; p: PlaybackStats; which: Which; whose: boolean }) {
  const navigate = useNavigate()
  const id = 'h-trouble'
  const title = by === 'day' ? 'Trouble each day' : 'Trouble each month'
  if (!p.troubled) {
    return (
      <section aria-labelledby={id} className="mt-[30px]">
        <Heading id={id} title={title} />
        <Nothing>{noTroubleWords(p)}</Nothing>
      </section>
    )
  }
  const devices = troubledDevices(p.devices, whose)
  const places = troubledPlaces(p.networks)
  return (
    <>
      <ChartSection
        id={id}
        className="mt-[30px]"
        title={title}
        note="viewings that had trouble"
        of={of}
        chart={
          <StackedColumns
            label={`Viewings that had trouble each ${by}`}
            buckets={columns.map((c) => c.bucket)}
            tick={bucketTick}
            title={bucketTitle}
            series={[{ key: 'trouble', label: 'Had trouble', color: TROUBLE, values: columns.map((c) => c.troubled) }]}
            format={viewingsWords}
            height={150}
            opens={by === 'day' ? { says: 'See these in History', go: (day) => void navigate({ to: '/activity/history', search: inHistory(which, { from: day, to: day, trouble: true }) }) } : undefined}
          />
        }
        table={<DataTable head={[by === 'day' ? 'Day' : 'Month', 'Had trouble', 'Viewings']} rows={columns.map((c) => [bucketTitle(c.bucket), count(c.troubled), count(c.viewings)]).reverse()} />}
        foot={by === 'day' && <p className={`mt-2.5 ${quiet}`}>A column opens that day’s troubled viewings in History.</p>}
      />
      <section aria-labelledby="h-where" className={`mt-[30px] transition-opacity ${of.isPlaceholderData ? 'opacity-50' : ''}`}>
        <Heading id="h-where" title="Where the trouble was" note={`viewings with trouble, of ${p.known < p.viewings ? 'those whose waits are known' : 'all there were'}`} />
        <div className="mt-3.5 grid grid-cols-[repeat(auto-fit,minmax(min(280px,100%),1fr))] items-start gap-4">
          <Where title="On what" lines={devices.lines} note={devices.rest} which={which} />
          <Where title="From where" lines={places.lines} note={places.note} which={which} />
          <Where title="How it was sent" lines={troubledWays(p.sent)} note="Each bar is the share of that kind that had trouble." which={which} />
        </div>
      </section>
    </>
  )
}

function Where({ title, lines, note, which }: { title: string; lines: TroubleLine[]; note: string; which: Which }) {
  if (!lines.length) return null
  return (
    <div className="panel px-[18px] pb-2 pt-3.5">
      <h3 className="text-sm font-semibold">{title}</h3>
      <Ranked places={false} warn items={lines.map(({ opens, ...line }) => ({ ...line, link: opens && { to: '/activity/history', search: inHistory(which, { ...opens, trouble: true }) } }))} />
      {note && <p className={`pb-2 pt-2.5 ${quiet}`}>{note}</p>}
    </div>
  )
}

/** As many devices as are listed before the rest are folded away. */
const STARTS_SHOWN = 8

/** How long plays take to start on each device: its typical start as a bar, and its slow one as the thin end of it. */
function Starts({ lines, dim }: { lines: StartLine[]; dim: boolean }) {
  const rest = lines.slice(STARTS_SHOWN)
  return (
    <section aria-labelledby="h-starts" className={`min-w-0 transition-opacity ${dim ? 'opacity-50' : ''}`}>
      <Heading
        id="h-starts"
        title="How long plays take to start"
        note={
          <span className="inline-flex flex-wrap items-center gap-x-3.5 gap-y-1">
            <span className="inline-flex items-center gap-1.5">
              <i aria-hidden="true" className="block h-2 w-3.5 rounded-r-[3px] bg-accent" />
              Typically
            </span>
            <span className="inline-flex items-center gap-1.5">
              <i aria-hidden="true" className="block h-0.5 w-3.5 bg-dim" />9 in 10 within
            </span>
          </span>
        }
      />
      <div className="panel mt-3.5 p-[18px]">
        <StartRows lines={lines.slice(0, STARTS_SHOWN)} />
        {rest.length > 0 && (
          <Disclosure name={plural(rest.length, 'more device')}>
            <div className="p-3.5">
              <StartRows lines={rest} />
            </div>
          </Disclosure>
        )}
        <p className={`mt-3.5 ${quiet}`}>From asking to play to the first picture, as each app measured it.{lines.length > 1 && ' Slowest first.'}</p>
      </div>
    </section>
  )
}

function StartRows({ lines }: { lines: readonly StartLine[] }) {
  return (
    <ol className="flex flex-col gap-3 text-[13.5px]">
      {lines.map((s) => (
        // The bars are one scale, so the columns either side of them keep to their width on every line.
        <li key={s.key} className="grid grid-cols-[minmax(0,1.2fr)_minmax(0,2fr)_6.5rem] items-center gap-x-3.5 gap-y-1.5 max-md:grid-cols-[minmax(0,1fr)_auto]">
          <span className="min-w-0">
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1 font-medium">
              <span className="min-w-0 break-words">
                <DeviceName device={s.device} />
              </span>
              {s.marked && <span className="pill pill-warn">Slow starts</span>}
            </span>
            {s.detail && <span className="block text-[12.5px] text-neutral-400">{s.detail}</span>}
          </span>
          <span aria-hidden="true" className="relative block h-2.5 max-md:order-last max-md:col-span-2">
            <i className="absolute left-0 top-1 block h-0.5 rounded-sm bg-dim" style={{ width: `${s.slowShare * 100}%` }} />
            <i className="absolute inset-y-0 left-0 block rounded-r bg-accent" style={{ width: `${s.typicalShare * 100}%` }} />
          </span>
          <span className="text-right tabular-nums text-neutral-400">
            <span className="sr-only">
              typically {s.typical}, 9 in 10 within {s.slow}
            </span>
            <span aria-hidden="true">
              <span className="whitespace-nowrap">{s.typical} ·</span> <span className="whitespace-nowrap">{s.slow}</span>
            </span>
          </span>
        </li>
      ))}
    </ol>
  )
}

/** How busy the server was: the most streams at once each day, then what it sent and which machines converted. */
function Busy({ of, server, library, by, columns }: Columns & { of: Of; server: NonNullable<PlaybackStats['server']>; library: boolean }) {
  const figures = serverFigures(server)
  const streams = (n: number) => plural(n, 'stream')
  return (
    <ChartSection
      id="h-busy"
      title="How busy the server was"
      note={`the most ${library ? 'of this library’s ' : ''}streams at once, each ${by}`}
      of={of}
      chart={
        <StackedColumns
          label={`The most streams at once each ${by}`}
          buckets={columns.map((c) => c.bucket)}
          tick={bucketTick}
          title={bucketTitle}
          series={[{ key: 'peak', label: 'Most at once', color: GOLD[0], values: columns.map((c) => c.peak) }]}
          format={streams}
          height={120}
        />
      }
      table={<DataTable head={[by === 'day' ? 'Day' : 'Month', 'Most at once']} rows={columns.map((c) => [bucketTitle(c.bucket), streams(c.peak)]).reverse()} />}
      foot={figures.length > 0 && <Figures items={figures} className="-mx-[18px] -mb-[18px] mt-3.5 border-t border-line" />}
    />
  )
}
