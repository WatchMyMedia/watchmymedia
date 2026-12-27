import { useState } from 'react'
import type { InfiniteData, UseInfiniteQueryResult } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { titlesCSV, titlesQuery, type TitleFilter, type TitleLine, type TitleList, type TitlesAsked } from '../../../api/stats'
import { ClearFilters, WhatChip } from '../../../components/activity/FilterChips'
import { MostlyFrom } from '../../../components/activity/HowPlayed'
import { LibraryChip } from '../../../components/activity/LibraryChip'
import { ListFoot, SearchBox } from '../../../components/activity/ListParts'
import { Failed, Figures, FilterChip, Nothing, PlainTable, type Column } from '../../../components/activity/Parts'
import { choices } from '../../../components/activity/choices'
import { useTakesFocus } from '../../../components/activity/focus'
import { quietLink } from '../../../components/activity/styles'
import { useReadAtTop } from '../../../components/activity/useReadAtTop'
import { MoreMenu } from '../../../components/MoreMenu'
import { Poster } from '../../../components/Poster'
import { useNow } from '../../../components/useNow'
import { periodWords, showingWords, titlesWords, watchedWords } from '../../../lib/activityWords'
import { mostlyConverts } from '../../../lib/deviceWords'
import { count, formatBytes } from '../../../lib/format'
import { conversionReasons, mostlyWords } from '../../../lib/statsWords'
import { countsNote, emptyLibrary, emptyList, lastWatched, lastWatchedAlone, lineWords, listLead, orderWords, outOf, sentLine, sortedBy, TITLE_FILTERS, TITLE_SORTS, titleKey, titleLines, titleOrder } from '../../../lib/titlesWords'
import { daysSaid, inHistory, onlyTitle, type HistorySearch, type StatsSearch } from '../shared'

type Set = (patch: Partial<StatsSearch>) => void
type Row = ReturnType<typeof titleLines>[number]

/** The choices that are the list's own, dropped: which titles, and their order. */
const AFRESH = { kind: undefined, filter: undefined, q: undefined, sort: undefined, direction: undefined } satisfies Partial<StatsSearch>

/**
 * The library's titles with what was watched of each: how many nobody watches
 * and the room they take, then one title a line, searched, narrowed and sorted
 * by the server. The chips and the box say what was chosen last; everything
 * else, what the answer on screen was asked for (`shown`), as the last one
 * stays drawn while another is read. It lists and exports; nothing in it
 * changes a title or its files.
 */
export function Library({ of, asked, search, set }: { of: UseInfiniteQueryResult<InfiniteData<TitleList>>; asked: TitlesAsked; search: StatsSearch; set: Set }) {
  const now = new Date(useNow(60_000))
  const more = useReadAtTop(titlesQuery(asked).queryKey, of)
  const pages = of.data?.pages ?? []
  const [first] = pages
  const rows = titleLines(pages)
  const { filter = 'watched', kind, library, q } = search
  const { sort, way } = titleOrder(search)
  const figures = first?.figures
  const shown = first?.asked ?? asked
  // What they all take is known of a whole list, not of a part of it.
  const bytes = isPart(shown) ? undefined : shown.filter === 'never' ? figures?.neverBytes : shown.filter === 'year' ? figures?.notInYearBytes : undefined
  const [went, setWent] = useState<TitleFilter>()
  const start = useTakesFocus<HTMLParagraphElement>(rows.length > 0 && isWhole(shown, went))
  const fade = `transition-opacity ${of.isPlaceholderData ? 'opacity-50' : ''}`
  if (figures?.titles === 0 && !of.isPlaceholderData)
    return (
      <>
        {library && (
          <div className="mt-[18px]">
            <LibraryChip library={library} onPick={(library) => set({ library })} />
          </div>
        )}
        <Nothing>{emptyLibrary(!!library)}</Nothing>
      </>
    )
  return (
    <>
      {!(of.isError && !first) && <InFigures figures={figures} shown={shown} search={search} onShow={setWent} className={fade} />}

      <div className="mt-[22px] flex flex-wrap items-center gap-2">
        <SearchBox label="Search these titles" value={q} says="Search titles" onSearch={(q) => set({ q })} />
        <WhatChip type={kind === 'show' ? 'episode' : kind} onPick={(t) => set({ kind: t === 'episode' ? 'show' : t })} />
        <LibraryChip library={library} onPick={(library) => set({ library })} />
        {/* A narrower table leaves out some of the headings it is sorted by. */}
        <div className="min-[1000px]:hidden">
          <FilterChip name="Order" value={orderWords(sort, way)} items={choices(TITLE_SORTS.map((s) => [s, orderWords(s, s === sort ? way : undefined)] as const), sort, (s) => set(sortedBy(s, search)))} />
        </div>
        {/* Each list has an order of its own, so choosing another starts it in that one. */}
        <FilterChip name="Show" value={TITLE_FILTERS.find(([f]) => f === filter)?.[1]} set={filter !== 'watched'} items={choices(TITLE_FILTERS, filter, (f) => set({ filter: f === 'watched' ? undefined : f, sort: undefined, direction: undefined }))} />
        {(kind || q || library || filter !== 'watched') && <ClearFilters onClear={() => set({ ...AFRESH, library: undefined })} />}
        <div className="ml-auto">
          <MoreMenu label="More" look="more" align="right" items={[{ label: 'Export as CSV', href: titlesCSV(shown) }]} />
        </div>
      </div>

      {!of.isFetchNextPageError && <Failed of={of} />}
      {of.isSuccess && !rows.length && !of.isPlaceholderData && <Nothing>{emptyList(shown)}</Nothing>}

      {rows.length > 0 && (
        <div className={fade}>
          <p ref={start} tabIndex={-1} className="mb-3 mt-4 text-sm text-neutral-300">
            {listLead(shown, first.total, bytes, orderWords(shown.sort, shown.order))}
          </p>
          <div className="panel @container overflow-x-auto">
            <PlainTable label="Titles" columns={columns({ shown, search, now, set })} rows={rows} rowKey={(r) => titleKey(r.line)} />
          </div>
          <ListFoot words={showingWords(rows.length, first.total, false, titlesWords)} rest="more titles" of={of} onMore={more} />
          <p className="mt-6 max-w-[760px] text-[13px] text-neutral-400">{countsNote(first.knownFrom, rows.some((r) => r.twice), now)} This is a list to read and export: nothing on it changes or deletes a file.</p>
        </div>
      )}
    </>
  )
}

/** Whether a list has only some of the titles its figure counts: those of one kind, or that match a search. */
const isPart = ({ kind, q }: TitlesAsked) => !!(kind || q)
/** Whether it is all of the titles one figure counts. */
const isWhole = (asked: TitlesAsked, of: TitleFilter | undefined) => (asked.filter ?? 'watched') === of && !isPart(asked)

/** The library in four figures, each with the way to the titles it counts, whatever the list is kept to. That goes once they are what is listed, so `onShow` hears which was pressed. */
function InFigures({ figures: f, shown, search, onShow, className }: { figures: TitleList['figures']; shown: TitlesAsked; search: StatsSearch; onShow: (of: TitleFilter) => void; className: string }) {
  const { days, library } = shown
  const showThem = (to: TitleFilter, n: number, what: string) =>
    !isWhole(shown, to) && n > 0 ? (
      <Link to="/activity/stats" search={{ ...search, ...AFRESH, days: daysSaid(days), library, filter: to === 'watched' ? undefined : to }} onClick={() => onShow(to)} className={quietLink}>
        Show {n === 1 ? 'it' : 'them'}
        <span className="sr-only">, {what}</span>
      </Link>
    ) : undefined
  const line = (says: string, link: ReturnType<typeof showThem>) =>
    (says || link) && (
      <>
        {says}
        {says && link && ' · '}
        {link}
      </>
    )
  const n = (titles: number | undefined) => (titles === undefined ? '…' : titlesWords(titles))
  return (
    <section aria-label="The library in figures" className={`panel mt-[18px] ${className}`}>
      <Figures
        items={[
          { label: days ? `Watched ${periodWords(days)}` : 'Watched', value: n(f?.watched), note: f && line(`of ${count(f.titles)}`, showThem('watched', f.watched, 'the titles watched')) },
          { label: 'Never watched', value: n(f?.never), note: f && line(f.never ? formatBytes(f.neverBytes) : '', showThem('never', f.never, 'the titles never watched')) },
          { label: 'Not watched in a year', value: n(f?.notInYear), note: f && line(f.notInYear ? formatBytes(f.notInYearBytes) : '', showThem('year', f.notInYear, 'the titles not watched in a year')) },
          { label: 'Converted every time', value: n(f?.convertedEveryTime), note: f && line(periodWords(days), showThem('converted', f.convertedEveryTime, 'the titles converted every time')) },
        ]}
      />
    </section>
  )
}

const quiet = 'block text-[12.5px] text-neutral-400'
const number = 'text-right tabular-nums'
/** Left out before the other `wide` columns are, so that a tablet's table still has the sizes in sight. */
const FIRST_TO_GO = '@max-[920px]:hidden'

/** The columns, each sorted by a press on its heading: its own way round first, and the other on the next press. */
function columns({ shown, search, now, set }: { shown: TitlesAsked; search: StatsSearch; now: Date; set: Set }): Column<Row>[] {
  const { days, library } = shown
  const counted = (l: TitleLine, these: HistorySearch = {}) => inHistory({ days, library }, { ...onlyTitle(l), ...these })
  const by = (s: typeof shown.sort): Column<Row>['sort'] => ({ on: s === shown.sort ? shown.order : undefined, ask: () => set(sortedBy(s, search)) })
  return [
    {
      head: 'Title',
      sort: by('title'),
      className: 'w-[28%] @max-[720px]:w-[46%]',
      cell: ({ line: l, twice }) => (
        <div className="flex items-center gap-3">
          <Poster path={l.posterPath} size="w92" alt="" className="w-[34px]! shrink-0 rounded @max-[920px]:hidden" />
          <div className="min-w-0">
            {/* Its page keeps the list's choices, for the way back. */}
            <Link to="/activity/stats/titles/$kind/$id" params={{ kind: l.kind, id: String(l.id) }} search={{ ...search, view: undefined }} className="font-semibold hover:text-accent">
              {l.title}
            </Link>
            <span className={quiet}>{lineWords(l, twice)}</span>
            {/* Narrow, what has no column of its own goes under its name. */}
            <span className="hidden text-[12.5px] text-neutral-400 @max-[720px]:block">
              {lastWatchedAlone(l, now)}
              {l.reason && (
                <>
                  <br />
                  <Why line={l} opens={(these) => counted(l, these)} />
                </>
              )}
            </span>
          </div>
        </div>
      ),
    },
    {
      head: 'Viewings',
      sort: by('viewings'),
      className: `w-[8%] @max-[720px]:w-[27%] ${number}`,
      cell: ({ line: l }) =>
        l.viewings ? (
          <Link to="/activity/history" search={counted(l)} className={quietLink}>
            {count(l.viewings)}
            <span className="sr-only"> of {l.title} in History</span>
          </Link>
        ) : (
          <span className="text-neutral-400">0</span>
        ),
    },
    // Of a title with no viewings in the period there is nothing to say.
    { head: 'People', sort: by('people'), wide: true, className: `w-[7%] ${number} ${FIRST_TO_GO}`, cell: ({ line: l }) => l.viewings > 0 && count(l.people) },
    { head: 'Watched', sort: by('time'), wide: true, className: `w-[10%] whitespace-nowrap ${number}`, cell: ({ line: l }) => l.viewings > 0 && watchedWords(l.playedMs) },
    { head: 'Last watched', sort: by('last'), wide: true, className: 'w-[13%]', cell: ({ line: l }) => <span className={l.lastAt ? '' : 'text-neutral-400'}>{lastWatched(l, now)}</span> },
    { head: 'Finished', sort: by('finished'), wide: true, className: `w-[9%] whitespace-nowrap ${FIRST_TO_GO}`, cell: ({ line: l }) => outOf(l.finished, l.viewings) },
    {
      head: 'How it played',
      sort: by('played'),
      wide: true,
      className: 'w-[17%]',
      cell: ({ line: l }) =>
        l.viewings > 0 && (
          <>
            <span className={mostlyConverts(l) ? 'pill' : ''}>{sentLine(l)}</span>
            {l.reason && (
              <span className={`${quiet} mt-1`}>
                <Why line={l} opens={(these) => counted(l, these)} />
              </span>
            )}
          </>
        ),
    },
    { head: 'Size', sort: by('size'), className: `w-[8%] @max-[720px]:w-[27%] whitespace-nowrap ${number}`, cell: ({ line: l }) => formatBytes(l.bytes) },
  ]
}

/** Why a title is converted every time, which opens those viewings, and what that mostly comes from. */
function Why({ line: l, opens }: { line: TitleLine; opens: (these: HistorySearch) => HistorySearch }) {
  const [reason] = conversionReasons(l.reason && { plays: l.reason.plays, reasons: [l.reason] })
  if (!reason) return null
  return (
    <>
      <Link to="/activity/history" search={opens({ reason: reason.key })} className={quietLink}>
        {reason.label}
      </Link>
      {mostlyWords(reason) && (
        <span className="block">
          <MostlyFrom reason={reason} />
        </span>
      )}
    </>
  )
}
