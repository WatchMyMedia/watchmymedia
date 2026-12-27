import { useMemo, useRef, useState, type ReactNode } from 'react'
import { useInfiniteQuery, useQueries, useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { historyCSV, historyGroupQuery, historyQuery } from '../../api/activity'
import { librariesQuery } from '../../api/queries'
import { DeleteViewings } from '../../components/activity/DeleteViewings'
import { ClearFilters, WhatChip } from '../../components/activity/FilterChips'
import { DayList, HistorySource } from '../../components/activity/HistoryFrame'
import { ListFoot, SearchBox } from '../../components/activity/ListParts'
import { Failed, FilterChip, Nothing } from '../../components/activity/Parts'
import { PersonChip } from '../../components/activity/PersonChip'
import { TownsCredit } from '../../components/activity/PlacesCredit'
import { EntryRow, OutcomeWords, RowToggle } from '../../components/activity/ViewingRow'
import { WatchedTrack } from '../../components/activity/WatchedTrack'
import { WhenChip } from '../../components/activity/WhenChip'
import { toFilters, toMenu } from '../../components/activity/focus'
import { SubtitleLink } from '../../components/activity/links'
import { quietLink, smallButton } from '../../components/activity/styles'
import { useReadAtTop } from '../../components/activity/useReadAtTop'
import { useToday } from '../../components/activity/useToday'
import { Icon } from '../../components/Icon'
import { MoreMenu, type MoreItem } from '../../components/MoreMenu'
import { thumb } from '../../components/thumb'
import { placeWords, sentShort, showingWords, timeWords, viewingsWords, watchedWords } from '../../lib/activityWords'
import { noonOn } from '../../lib/days'
import { sittingWords, waitedAt, watchedParts, wentWords } from '../../lib/oneViewing'
import { REASONS } from '../../lib/reasons'
import { itemSaid, itemWords } from '../../lib/titles'
import { beganAt, byDay, datesIn, dayEntries, dayOf, dayTotals, openLabel, outcomeOf, troubleWords, type Entry, type Viewing } from '../../lib/viewings'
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
  // How the page folds it is nothing to the server.
  const { fold, ...filters } = search
  const folds = fold !== false
  const list = historyQuery({ ...filters, dayTotals: true })
  const history = useInfiniteQuery(list)
  const earlier = useReadAtTop(list.queryKey, history)
  // By viewing, not by line: a run that grows as earlier days load stays open, and picked.
  const [open, setOpen] = useState<ReadonlySet<number>>(() => new Set())
  // The viewings chosen to delete, while they are being chosen.
  const [picked, setPicked] = useState<ReadonlySet<number> | null>(null)
  const [asking, setAsking] = useState(false)
  // Its menu began the choosing, and gets focus back as that ends.
  const menu = useRef<HTMLDivElement>(null)
  const stopChoosing = () => {
    toMenu(menu.current)
    setPicked(null)
  }

  const filtered = Object.values(filters).some((v) => v !== undefined)
  const pages = history.data?.pages
  const first = pages?.[0]
  const today = useToday(first?.today, history.refetch)
  const now = new Date(noonOn(today))
  const rows = useMemo(() => pages?.flatMap((p) => p.items) ?? [], [pages])
  const days = useMemo(() => linesByDay(rows, today, folds), [rows, today, folds])
  const totals = useMemo(() => dayTotals(pages ?? []), [pages])

  // Its rows, and the sittings an opened one was told: one begun away and finished at home has a town only in them.
  const opened = useQueries({ queries: [...open].map((g) => ({ ...historyGroupQuery(g), enabled: false })) })
  const places = [...rows, ...opened.flatMap((g) => g.data?.items ?? [])]

  // What isn't in the list any more isn't chosen: Delete takes what can be seen.
  if (picked?.size) {
    const kept = new Set(rows.filter((r) => picked.has(r.groupId)).map((r) => r.groupId))
    if (kept.size < picked.size) setPicked(kept)
  }

  const more: MoreItem[] = [
    { label: 'Fold a run of episodes into one row', checked: folds, onSelect: () => set({ fold: folds ? false : undefined }) },
    { label: 'Export as CSV', href: historyCSV(filters) },
    ...(manage ? [{ label: 'Delete viewings…', divider: true, onSelect: () => setPicked(new Set()) }] : []),
  ]

  return (
    <div>
      <HistorySource plex={false} user={search.user} of={history}>
        {first && (
          <>
            <b>{viewingsWords(first.total, first.totalCapped)}</b>
            {!first.totalCapped && first.playedMs > 0 && ` · ${watchedWords(first.playedMs)}`} {datesIn(search, now)}
          </>
        )}
      </HistorySource>

      <div className="mt-3.5 flex flex-wrap items-center gap-2">
        <SearchBox label="Search this history" value={search.q} says={admin ? 'Search titles, people or devices' : 'Search titles or devices'} onSearch={(q) => set({ q })} />
        <Filters search={search} set={set} admin={admin} now={now} rows={rows} />
        {filtered && <ClearFilters onClear={() => void navigate({ to: '.', search: { fold }, replace: true })} />}
        <div ref={menu} className="ml-auto">
          <MoreMenu label="More" look="more" align="right" items={more} />
        </div>
      </div>

      {picked && (
        <div role="status" className="sticky top-[62px] z-30 mt-3 flex flex-wrap items-center gap-3 rounded-xl border border-line-2 bg-surface-2 px-4 py-2.5 text-sm">
          <span>{picked.size ? `${viewingsWords(picked.size)} chosen` : 'Choose the viewings to delete.'}</span>
          <button type="button" onClick={stopChoosing} className={`${smallButton} ml-auto`}>
            Cancel
          </button>
          <button type="button" disabled={!picked.size} onClick={() => setAsking(true)} className={smallButton}>
            Delete…
          </button>
        </div>
      )}

      {!history.isFetchNextPageError && <Failed of={history} />}
      {history.isSuccess && !rows.length && <Nothing>{filtered ? 'Nothing matches.' : 'Nothing played yet. A play shows here once it lasts two minutes or reaches the credits.'}</Nothing>}

      <DayList days={days} dim={history.isPlaceholderData} total={(d) => totals.get(d.key)}>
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

      {first && rows.length > 0 && <ListFoot words={showingWords(rows.length, first.total, first.totalCapped)} rest="earlier days" of={history} onMore={earlier} />}
      <TownsCredit rows={places} />

      {asking && !!picked?.size && (
        <DeleteViewings
          groups={[...picked]}
          onClose={() => setAsking(false)}
          onDone={() => {
            setAsking(false)
            stopChoosing()
          }}
        />
      )}
    </div>
  )
}

/** The days of a list, each with its viewings as lines. */
const linesByDay = (rows: readonly Viewing[], today: string, folds: boolean) => byDay(rows, dayOf, new Date(noonOn(today))).map((d) => ({ ...d, entries: dayEntries(d.rows, folds) }))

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

/** What + Filter holds: each group's choices, one of them at a time. */
const MORE = [
  { key: 'mode', name: 'How it played', picks: [['direct', 'As it is'], ['remux', 'Repackaged'], ['audio', 'Sound converted'], ['transcode', 'Video converted']] },
  { key: 'network', name: 'Where', picks: [['local', 'At home'], ['tailnet', 'Away, on the tailnet'], ['remote', 'Away, over the internet']] },
  { key: 'completed', name: 'Finished or not', picks: [['true', 'Finished'], ['false', 'Stopped early']] },
  { key: 'trouble', name: 'How it went', picks: [[true, 'Had trouble']] },
  { key: 'type', name: 'Files', picks: [['file', 'Files that aren’t matched']] },
] as const

function Filters({ search, set, admin, now, rows }: { search: HistorySearch; set: Patch; admin: boolean; now: Date; rows: readonly Viewing[] }) {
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
  if (search.reason) applied.push({ key: 'reason', name: 'Converted', label: REASONS[search.reason] })
  // Only Stats narrows by library, and its link says which by number.
  const libraries = useQuery({ ...librariesQuery, enabled: !!search.library, staleTime: 60_000 })
  if (search.library) applied.push({ key: 'library', name: 'Library', label: libraries.data?.items.find((l) => l.id === search.library)?.name ?? 'One library' })
  // Only who connected from an address narrows by one, whole.
  if (search.ip) applied.push({ key: 'ip', name: 'Address', label: search.ip })
  const [row] = rows
  if (search.device) applied.push({ key: 'device', name: 'Device', label: row?.device?.name ?? 'One device' })
  if (search.movie || search.show || search.episode) {
    const title = row ? [itemWords(row.item).title, search.episode ? itemWords(row.item).subtitle : ''].filter(Boolean).join(' · ') : 'One title'
    applied.push({ key: search.movie ? 'movie' : search.show ? 'show' : 'episode', name: 'Title', label: title })
  }
  return (
    <>
      {admin && <PersonChip user={search.user} onPick={(user) => set({ user })} />}
      <WhenChip search={search} now={now} onPick={set} />
      <WhatChip type={search.type} other="Files" onPick={(type) => set({ type })} />
      {applied.map((f) => (
        <button
          key={f.key}
          type="button"
          aria-label={`Stop showing only ${f.label}`}
          onClick={(e) => {
            toFilters(e.currentTarget)
            set({ [f.key]: undefined })
          }}
          className={`chip max-w-full border-line-3 bg-raise pl-3 pr-2.5 ${thumb}`}
        >
          {f.name} <b className="min-w-0 max-w-[280px] truncate font-semibold text-neutral-100">{f.label}</b>
          <Icon name="close" size={13} />
        </button>
      ))}
      <FilterChip name="Filter" items={items} />
    </>
  )
}

// ---------------------------------------------------------------- an opened row

/** A viewing opened in its row: how it went, where along the title, its sittings, and its own page. */
function OpenedViewing({ viewing: v }: { viewing: Viewing }) {
  const group = useQuery(historyGroupQuery(v.groupId))
  if (group.isPending) return <p className="text-sm text-neutral-400">Loading…</p>
  if (group.isError) return <Failed of={group} className="" />
  const told = group.data
  return (
    <div className="max-w-[720px]">
      <p className="text-sm">{wentWords(v, told)}</p>
      <div className="mt-3.5">
        <WatchedTrack parts={watchedParts(told)} waitsAtMs={waitedAt(told)} durationMs={v.durationMs} />
      </div>
      <OpenedLines>
        {told.items.map((s) => (
          <li key={s.id} className={openedLine}>
            <When at={s.startedAt} />
            <span>{sittingWords(s)}</span>
            <span className="text-neutral-400">{[placeWords(s), sentShort({ mode: s.mode, step: s.detail?.stream.step }).toLowerCase(), troubleWords(s)?.toLowerCase()].filter(Boolean).join(' · ')}</span>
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
