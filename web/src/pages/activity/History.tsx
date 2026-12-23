import { useMemo, useState, type ReactNode } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { activityUsersQuery, historyCSV, historyGroupQuery, historyQuery } from '../../api/activity'
import { DeleteViewings } from '../../components/activity/DeleteViewings'
import { DayList, HistoryFoot, HistorySearchBox, HistorySource } from '../../components/activity/HistoryFrame'
import { Failed, FilterChip, Nothing } from '../../components/activity/Parts'
import { EntryRow, OutcomeWords, RowToggle } from '../../components/activity/ViewingRow'
import { WatchedTrack } from '../../components/activity/WatchedTrack'
import { choices } from '../../components/activity/choices'
import { SubtitleLink } from '../../components/activity/links'
import { quietLink, smallButton } from '../../components/activity/styles'
import { Icon } from '../../components/Icon'
import { MoreMenu, type MoreItem } from '../../components/MoreMenu'
import { thumb } from '../../components/thumb'
import { useNow } from '../../components/useNow'
import { placeWords, sentShort, timeWords, viewingsWords, watchedWords } from '../../lib/activityWords'
import { dayFrom, dayKey, noonOn } from '../../lib/days'
import { openedWords, sittingWords, watchedParts } from '../../lib/oneViewing'
import { itemSaid, itemWords } from '../../lib/titles'
import { beganAt, byDay, datesIn, datesWords, dayEntries, dayTotal, openLabel, outcomeOf, showingWords, troubleWords, type Entry, type Viewing } from '../../lib/viewings'
import { toFilters } from './filters'
import { useActivityAdmin, useActivityManage, type HistorySearch } from './shared'

type Patch = (patch: Partial<HistorySearch>) => void

/**
 * History: everything played here, newest first and by day, each viewing
 * saying what came of it, with a run of episodes on one line and the rest a
 * press away. Members see their own; admins the household's.
 */
export function History({ search: asked }: { search: HistorySearch }) {
  const admin = useActivityAdmin()
  const manage = useActivityManage()
  const navigate = useNavigate()
  // A member's is their own whoever the address names, so a person narrows nothing for them.
  const search = admin ? asked : { ...asked, user: undefined }
  const set: Patch = (patch) => void navigate({ to: '.', search: { ...search, ...patch }, replace: true })
  const history = useInfiniteQuery(historyQuery(toFilters(search)))
  // By viewing, not by line: a run that grows as earlier days load stays open, and picked.
  const [open, setOpen] = useState<ReadonlySet<number>>(() => new Set())
  // The viewings chosen to delete, while they are being chosen.
  const [picked, setPicked] = useState<ReadonlySet<number> | null>(null)
  const [asking, setAsking] = useState(false)
  const minute = useNow(60_000)
  const now = new Date(minute)
  // The same words all day, so the days aren't made again each minute.
  const today = dayKey(new Date(minute))

  const { fold, ...narrowed } = search
  const folds = search.fold !== false
  const filtered = Object.values(narrowed).some((v) => v !== undefined)
  const pages = history.data?.pages
  const rows = useMemo<Viewing[]>(() => pages?.flatMap((p) => p.items) ?? [], [pages])
  const days = useMemo(() => linesByDay(rows, today, folds), [rows, today, folds])
  const first = pages?.[0]

  // What isn't in the list any more isn't chosen: Delete takes what can be seen.
  if (picked?.size) {
    const kept = new Set(rows.filter((r) => picked.has(r.groupId)).map((r) => r.groupId))
    if (kept.size < picked.size) setPicked(kept)
  }

  const more: MoreItem[] = [
    { label: 'Fold a run of episodes into one row', checked: folds, onSelect: () => set({ fold: folds ? false : undefined }) },
    { label: 'Export as CSV', href: historyCSV(toFilters(search)) },
    ...(manage ? [{ label: 'Delete viewings…', divider: true, onSelect: () => setPicked(new Set()) }] : []),
  ]

  return (
    <div>
      <HistorySource plex={false} user={search.user}>
        {first ? (
          <>
            <b>{viewingsWords(first.total, first.totalCapped)}</b>
            {!first.totalCapped && first.playedMs > 0 && ` · ${watchedWords(first.playedMs)}`} {datesIn(search, now)}
          </>
        ) : history.isPending ? (
          'Loading…'
        ) : null}
      </HistorySource>

      <div className="mt-3.5 flex flex-wrap items-center gap-2">
        <HistorySearchBox value={search.q} says={admin ? 'Search titles, people or devices' : 'Search titles or devices'} onSearch={(q) => set({ q })} />
        <Filters search={search} set={set} admin={admin} now={now} rows={rows} />
        {filtered && (
          <button type="button" onClick={() => void navigate({ to: '.', search: { fold }, replace: true })} className={`${quietLink} px-1 text-[13px] ${thumb}`}>
            Clear filters
          </button>
        )}
        <span className="flex-1" />
        <MoreMenu label="More" look="more" align="right" items={more} />
      </div>

      {picked && (
        <div role="status" className="sticky top-[62px] z-30 mt-3 flex flex-wrap items-center gap-3 rounded-xl border border-line-2 bg-surface-2 px-4 py-2.5 text-sm">
          <span>{picked.size ? `${viewingsWords(picked.size)} chosen` : 'Choose the viewings to delete.'}</span>
          <button type="button" onClick={() => setPicked(null)} className={`${smallButton} ml-auto`}>
            Cancel
          </button>
          <button type="button" disabled={!picked.size} onClick={() => setAsking(true)} className={smallButton}>
            Delete…
          </button>
        </div>
      )}

      {!history.isFetchNextPageError && <Failed of={history} />}
      {history.isSuccess && !rows.length && <Nothing>{filtered ? 'Nothing matches.' : 'Nothing played yet. A play shows here once it lasts two minutes or reaches the credits.'}</Nothing>}

      <DayList days={days} dim={history.isPlaceholderData} total={(d, last) => dayTotal(d.rows, !last || !history.hasNextPage)}>
        {(d) =>
          d.entries.map((entry) => {
            const groups = entry.rows.map((r) => r.groupId)
            const isOpen = groups.some((g) => open.has(g))
            return (
              <EntryRow
                key={entry.key}
                entry={entry}
                people={admin}
                pick={picked && <Pick entry={entry} picked={groups.filter((g) => picked.has(g)).length} onPick={(on) => setPicked(withThese(picked, groups, on))} />}
                end={<RowToggle open={isOpen} label={openLabel(entry, !admin, isOpen)} onToggle={() => setOpen(withThese(open, groups, !isOpen))} />}
              >
                {isOpen && (entry.rows.length > 1 ? <OpenedRun entry={entry} /> : <OpenedViewing viewing={entry.rows[0]} />)}
              </EntryRow>
            )
          })
        }
      </DayList>

      {first && rows.length > 0 && <HistoryFoot words={showingWords(rows.length, first.total, first.totalCapped)} of={history} />}

      {asking && !!picked?.size && (
        <DeleteViewings
          groups={[...picked]}
          onClose={() => setAsking(false)}
          onDone={() => {
            setAsking(false)
            setPicked(null)
          }}
        />
      )}
    </div>
  )
}

/** The days of a list, each with its viewings as lines. */
const linesByDay = (rows: readonly Viewing[], today: string, folds: boolean) => byDay(rows, (r) => r.startedAt, new Date(noonOn(today))).map((d) => ({ ...d, entries: dayEntries(d.rows, folds) }))

/** The set with these in it, or without any of them. */
function withThese<T>(was: ReadonlySet<T>, these: readonly T[], on: boolean): ReadonlySet<T> {
  const next = new Set(was)
  for (const t of these) {
    if (on) next.add(t)
    else next.delete(t)
  }
  return next
}

/** Its tick box, with room around it for a thumb; neither ticked nor clear while only some of a run is chosen. */
function Pick({ entry, picked, onPick }: { entry: Entry; picked: number; onPick: (on: boolean) => void }) {
  const [first] = entry.rows
  const all = picked === entry.rows.length
  return (
    <label className="-my-2 -ml-2 grid size-9 shrink-0 cursor-pointer place-items-center max-md:size-11">
      <input
        type="checkbox"
        checked={all}
        ref={(box) => {
          if (box) box.indeterminate = picked > 0 && !all
        }}
        onChange={() => onPick(!all)}
        aria-label={`Choose ${entry.rows.length > 1 ? `${entry.rows.length} episodes of ${itemWords(first.item).title}` : itemSaid(first.item)}`}
        className="size-4 accent-[var(--color-accent)]"
      />
    </label>
  )
}

// ---------------------------------------------------------------- the filters

/** The periods counted back from today; one an address brings that isn't here is offered beside them. */
const WHEN: readonly [number | undefined, string][] = [
  [undefined, 'All time'],
  [1, 'Today'],
  [7, 'Last 7 days'],
  [30, 'Last 30 days'],
  [90, 'Last 90 days'],
  [365, 'Last 12 months'],
]

const WHAT = [
  [undefined, 'Movies and shows'],
  ['movie', 'Movies'],
  ['episode', 'Shows'],
] as const

/** What + Filter holds: each group's choices, one of them at a time. */
const MORE = [
  { key: 'mode', name: 'How it played', picks: [['direct', 'As it is'], ['remux', 'Repackaged'], ['audio', 'Sound converted'], ['transcode', 'Video converted']] },
  { key: 'network', name: 'Where', picks: [['local', 'At home'], ['tailnet', 'Away, on the tailnet'], ['remote', 'Away, over the internet']] },
  { key: 'completed', name: 'Finished or not', picks: [['true', 'Finished'], ['false', 'Stopped early']] },
  { key: 'type', name: 'Files', picks: [['file', 'Files that aren’t matched']] },
] as const

function Filters({ search, set, admin, now, rows }: { search: HistorySearch; set: Patch; admin: boolean; now: Date; rows: readonly Viewing[] }) {
  // The activity list of people, which admins read from any network.
  const people = useQuery({ ...activityUsersQuery, enabled: admin, staleTime: 60_000 })
  const custom = !!(search.from || search.to)
  const when = search.days && !WHEN.some(([days]) => days === search.days) ? [...WHEN, [search.days, datesWords(search, now)] as const] : WHEN
  const everyone: [number | undefined, string][] = [[undefined, 'Everyone'], ...(people.data?.items ?? []).map(({ user }): [number, string] => [user.id, user.name])]
  const items: MoreItem[] = MORE.flatMap(({ key, name, picks }) =>
    picks.map(([value, label]) => {
      const checked = search[key] === value
      return { label, id: `${key} ${value}`, group: name, one: true, checked, stays: true, onSelect: () => set({ [key]: checked ? undefined : value }) }
    }),
  )
  // Filters chosen from the menu, or that a link brought, each with the way to drop it.
  const applied = MORE.flatMap(({ key, name, picks }): { key: keyof HistorySearch; name: string; label: string }[] => {
    const label = picks.find(([value]) => value === search[key])?.[1]
    return label ? [{ key, name, label }] : []
  })
  const [row] = rows
  if (search.device) applied.push({ key: 'device', name: 'Device', label: row?.device?.name ?? 'One device' })
  if (search.movie || search.show || search.episode) {
    const title = row ? [itemWords(row.item).title, search.episode ? itemWords(row.item).subtitle : ''].filter(Boolean).join(' · ') : 'One title'
    applied.push({ key: search.movie ? 'movie' : search.show ? 'show' : 'episode', name: 'Title', label: title })
  }
  return (
    <>
      {admin && <FilterChip name="Person" value={everyone.find(([id]) => id === search.user)?.[1] ?? 'One person'} set={!!search.user} items={choices(everyone, search.user, (user) => set({ user }))} />}
      <FilterChip
        name="When"
        value={datesWords(search, now)}
        set={!!search.days || custom}
        items={[
          ...choices(when, custom ? null : search.days, (days) => set({ days: days ?? undefined, from: undefined, to: undefined })),
          { label: 'Dates…', one: true, checked: custom, onSelect: () => set({ days: undefined, from: search.from ?? dayFrom(-6), to: search.to ?? dayFrom(0) }) },
        ]}
      />
      {custom && (
        <span className="flex items-center gap-1.5 text-[13px] text-neutral-400">
          <DateBox label="From" value={search.from} onChange={(from) => set({ from })} />
          to
          <DateBox label="To" value={search.to} onChange={(to) => set({ to })} />
        </span>
      )}
      <FilterChip name="What" value={WHAT.find(([type]) => type === search.type)?.[1] ?? 'Files'} set={!!search.type} items={choices(WHAT, search.type, (type) => set({ type }))} />
      {applied.map((f) => (
        <button key={f.key} type="button" aria-label={`Stop showing only ${f.label}`} onClick={() => set({ [f.key]: undefined })} className={`chip border-line-3 bg-raise pl-3 pr-2.5 ${thumb}`}>
          {f.name} <b className="max-w-[200px] truncate font-semibold text-neutral-100">{f.label}</b>
          <Icon name="close" size={13} />
        </button>
      ))}
      <FilterChip name="Filter" items={items} />
    </>
  )
}

function DateBox({ label, value, onChange }: { label: string; value: string | undefined; onChange: (value: string | undefined) => void }) {
  return <input type="date" aria-label={label} value={value ?? ''} onChange={(e) => onChange(e.target.value || undefined)} className="min-h-[34px] rounded-lg border border-line-2 bg-surface px-2.5 text-[13px] text-neutral-200 max-md:min-h-11" />
}

// ---------------------------------------------------------------- an opened row

/** A viewing opened in its row: how it went, where along the title, its sittings, and its own page. */
function OpenedViewing({ viewing: v }: { viewing: Viewing }) {
  const group = useQuery(historyGroupQuery(v.groupId))
  if (group.isPending) return <p className="text-sm text-neutral-400">Loading…</p>
  if (group.isError) return <Failed of={group} className="" />
  const sittings: Viewing[] = group.data.items
  return (
    <div className="max-w-[720px]">
      <p className="text-sm">{openedWords(v, sittings)}</p>
      <div className="mt-3.5">
        <WatchedTrack parts={watchedParts(sittings)} durationMs={v.durationMs} />
      </div>
      <OpenedLines>
        {sittings.map((s) => (
          <li key={s.id} className={openedLine}>
            <When at={s.startedAt} />
            <span>{sittingWords(s)}</span>
            <span className="text-neutral-400">{[placeWords(s.network), sentShort({ mode: s.mode, step: s.detail?.stream.step }).toLowerCase(), troubleWords(s)?.toLowerCase()].filter(Boolean).join(' · ')}</span>
          </li>
        ))}
      </OpenedLines>
      <Link to="/activity/history/$groupId" params={{ groupId: String(v.groupId) }} className={`${smallButton} mt-3.5`}>
        Open this viewing
      </Link>
    </div>
  )
}

/** A run opened in its row: each episode's line, and its viewing. */
function OpenedRun({ entry }: { entry: Entry }) {
  return (
    <OpenedLines>
      {entry.rows.map((r) => (
        <li key={r.id} className={openedLine}>
          <When at={beganAt(r)} />
          <span className="min-w-0 flex-[1_1_180px] font-medium text-neutral-100">
            <SubtitleLink item={r.item} />
          </span>
          <span className="flex flex-[0_0_200px] flex-wrap items-center gap-x-2 gap-y-1 max-md:flex-auto">
            <OutcomeWords {...outcomeOf(r)} percent={undefined} />
          </span>
          <Link to="/activity/history/$groupId" params={{ groupId: String(r.groupId) }} className={quietLink}>
            Open<span className="sr-only"> the viewing of {itemWords(r.item).subtitle}</span>
          </Link>
        </li>
      ))}
    </OpenedLines>
  )
}

const openedLine = 'flex flex-wrap items-center gap-x-3.5 gap-y-0.5 py-2'

function OpenedLines({ children }: { children: ReactNode }) {
  return <ul className="mt-3.5 max-w-[720px] divide-y divide-line text-[13px] text-neutral-300 first:mt-0">{children}</ul>
}

function When({ at }: { at: string }) {
  return <span className="flex-[0_0_62px] whitespace-nowrap text-neutral-400">{timeWords(at)}</span>
}
