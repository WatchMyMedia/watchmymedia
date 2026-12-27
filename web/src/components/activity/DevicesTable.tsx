import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import type { DeviceEntry } from '../../api/activity'
import { deviceWords, networkWords, viewingsWords, waitWords, watchedWords } from '../../lib/activityWords'
import { asItIs, devicesOn, firstUsedWords, idleWords, lineKey, mostlyConverts, noTroubleWords, usedWhen } from '../../lib/deviceWords'
import { Icon } from '../Icon'
import { useNow } from '../useNow'
import { Bar, FoldLine, PlainTable, type Column } from './Parts'
import { DeviceLink, PersonLink } from './links'
import { smallButton } from './styles'
import { useWatchingOn } from './useWatchingNow'

/** A line of the table; `within` is a browser of the line above it, which stands for several. */
type Row = { entry: DeviceEntry; within?: boolean }

const quiet = 'block text-[12.5px] text-neutral-400'

/**
 * Devices as a table: when each was used last and where, how much in the last
 * 30 days and how that went. A line for a person's browsers of one kind opens
 * in place to each of them, and the devices not used lately are folded into a
 * line under the table. `people` says whose each is, in everyone's.
 */
export function DevicesTable({ used, idle, people = false }: { used: readonly DeviceEntry[]; idle: readonly DeviceEntry[]; people?: boolean }) {
  const now = new Date(useNow(60_000))
  const watching = useWatchingOn()
  const [all, setAll] = useState(false)
  const [open, setOpen] = useState<ReadonlySet<string>>(() => new Set())
  const turn = (key: string) =>
    setOpen((was) => {
      const next = new Set(was)
      if (!next.delete(key)) next.add(key)
      return next
    })
  const rows = [...used, ...(all ? idle : [])].flatMap((entry): Row[] => [{ entry }, ...(open.has(lineKey(entry)) ? (entry.browsers ?? []).map((b) => ({ entry: b, within: true })) : [])])
  const top = Math.max(1, ...used.map((e) => e.last30Days.playedMs))
  const columns: Column<Row>[] = [
    {
      head: 'Device',
      className: `${people ? 'w-[25%]' : 'w-[30%]'} @max-[720px]:w-[33%] @max-[720px]:pr-1.5`,
      cell: ({ entry: e, within }) => (
        <div className={within ? 'pl-4' : ''}>
          {e.browsers ? <Browsers name={e.device.name} count={e.browsers.length} open={open.has(lineKey(e))} onToggle={() => turn(lineKey(e))} /> : <DeviceLink device={e.device} className="font-semibold" />}
          <span className={quiet}>{within ? firstUsedWords(e.firstSeenAt, now).replace(/^f/, 'F') : deviceWords(e.device)}</span>
          {people && !within && (
            <span className="hidden text-[12.5px] text-neutral-400 @max-[720px]:block">
              <PersonLink person={e.user} plain className="max-w-full" />
            </span>
          )}
        </div>
      ),
    },
    // Narrow, whose it is goes under its name.
    ...(people ? [{ head: 'Person', wide: true, className: 'w-[12%]', cell: ({ entry: e, within }: Row) => !within && <PersonLink person={e.user} /> }] : []),
    {
      head: 'Used last',
      className: 'w-[17%] @max-[720px]:w-[29%] @max-[720px]:pr-1',
      cell: ({ entry: e }) => (
        <>
          {watching(devicesOn(e)) ? <span className="pill pill-gold @max-[720px]:whitespace-normal @max-[720px]:px-1.5">Watching now</span> : usedWhen(e.lastPlayedAt, now)}
          {/* Narrow, a town's long name runs into the room between the columns before it breaks. */}
          {e.network && <span className={`${quiet} break-words @max-[720px]:-mr-2.5`}>{networkWords(e)}</span>}
        </>
      ),
    },
    {
      head: 'Last 30 days',
      className: 'w-[16%] @max-[720px]:w-[18%] @max-[720px]:pr-1',
      cell: ({ entry: { last30Days: p } }) =>
        p.viewings ? (
          <span className="block max-w-[160px]">
            {watchedWords(p.playedMs)}
            <Bar share={p.playedMs / top} className="mt-1.5" />
          </span>
        ) : (
          <span className="text-neutral-400">Nothing</span>
        ),
    },
    {
      head: 'Played as the file is',
      wide: true,
      className: 'w-[13%] whitespace-normal',
      cell: ({ entry: { last30Days: p } }) => {
        const share = asItIs(p)
        return share !== undefined && <span className={mostlyConverts(p) ? 'pill' : ''}>{share}%</span>
      },
    },
    { head: 'Starts in', wide: true, className: 'w-[8%] text-right tabular-nums', cell: ({ entry: { last30Days: p } }) => p.startMs !== undefined && <span className="whitespace-nowrap">{waitWords(p.startMs)}</span> },
    { head: 'Trouble', className: 'w-[10%] @max-[720px]:w-[21%]', cell: ({ entry }) => <Trouble entry={entry} /> },
  ]
  return (
    <>
      {rows.length > 0 && (
        <div className="panel @container overflow-x-auto">
          <PlainTable label="Devices" columns={columns} rows={rows} rowKey={({ entry, within }) => (within ? `${lineKey(entry)} alone` : lineKey(entry))} />
        </div>
      )}
      {idle.length > 0 && (
        <div className="panel mt-3 first:mt-0">
          <FoldLine {...idleWords(idle, now)}>
            <button type="button" aria-expanded={all} onClick={() => setAll((v) => !v)} className={smallButton}>
              {`${all ? 'Hide' : 'Show'} ${idle.length === 1 ? 'it' : 'them'}`}
            </button>
          </FoldLine>
        </div>
      )}
    </>
  )
}

/** A person's browsers of one kind, under one name: the button that shows each of them. */
function Browsers({ name, count, open, onToggle }: { name: string; count: number; open: boolean; onToggle: () => void }) {
  return (
    <button type="button" aria-expanded={open} onClick={onToggle} className="flex items-center gap-1.5 text-left font-semibold hover:text-accent max-md:min-h-11">
      <span>
        {name} · {count} browsers
      </span>
      <Icon name={open ? 'chev-up' : 'chev-down'} size={14} className="shrink-0 text-neutral-400" />
    </button>
  )
}

/** How many of its last 30 days' viewings had trouble, and the way to them. A line for several browsers has no one device to open History for. */
function Trouble({ entry: { device, browsers, last30Days: p } }: { entry: DeviceEntry }) {
  if (!p.troubled) return <span className="text-neutral-400">{noTroubleWords(p)}</span>
  // Narrow, the number stands under its heading alone.
  const words = (
    <>
      {p.troubled}
      <span className="@max-[720px]:sr-only">{viewingsWords(p.troubled).replace(/^\S+/, '')}</span>
    </>
  )
  return browsers || !device.id ? (
    <span className="pill pill-warn">{words}</span>
  ) : (
    <Link to="/activity/history" search={{ device: device.id, trouble: true, days: 30 }} className="pill pill-warn hover:bg-warn/25">
      {words}
    </Link>
  )
}
