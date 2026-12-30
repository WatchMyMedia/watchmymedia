import { useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { bulkDeleteRunQuery } from '../api/bulk'
import { useCanManage } from '../api/delete'
import { itemsQuery, type ItemSort } from '../api/queries'
import { browseTitle, runWaiting, titleKey, type SelectedTitle } from '../lib/bulk'
import { MAX_SELECTION } from '../lib/selection'
import { sortOptions } from '../lib/browseOptions'
import {
  DEFAULT_SIZE,
  NO_FILTERS,
  filtersActive,
  pictureChoices,
  posterMin,
  ratedChoices,
  serverFilters,
  showChips,
  startingChoices,
  type BrowseChoices,
  type BrowsePrefs,
  type ChipFilter,
  type PictureFilter,
} from '../lib/browsePrefs'
import type { ItemFilter } from '../lib/browseOptions'
import { BrowseAZRail, BrowseChips, BrowsePosterSize, BrowseSelect, BrowseViewToggle } from './BrowseControls'
import { BulkDeleteDialog } from './DeleteDialog'
import { BrowseList, LibraryCard, type CardPick } from './LibraryCard'
import { Icon } from './Icon'
import type { BrowseItem } from './PosterCard'
import { DeleteRunLine } from './select/DeleteRunLine'
import { SelectionBar } from './select/SelectionBar'
import { TitleActions } from './select/TitleActions'
import { useCanSelect, useIsAdmin, useSelection, type Listed } from './select/useSelection'

const PAGE = 120

type Props = {
  libraryId: number
  type: 'movie' | 'tv'
  q?: string
  /** A row's See all: the sort and filters it opens the grid with, ahead of what was remembered. */
  initial?: { sort?: ItemSort; filter?: ItemFilter; genre?: string; decade?: number }
  prefs: BrowsePrefs
  save: (change: Partial<BrowsePrefs>) => void
  /** Counts for the Show chips, from the library's totals. */
  counts?: Partial<Record<ChipFilter, number>>
}

/**
 * A library's titles: the Show chips, Genre, Decade, Rated and More
 * (picture), Clear filters, Sort, Grid or List, the poster size, and the A–Z
 * rail at the side. The chip, the picture, the rating, the genre and the
 * decade combine. Every choice is remembered on this browser for the
 * library. Titles come a page at a time, Show more adding the next.
 */
export function BrowseGrid({ libraryId, type, q, initial = {}, prefs, save, counts = {} }: Props) {
  const [choices, setChoices] = useState<BrowseChoices>(() => startingChoices(initial, prefs))
  const [pages, setPages] = useState<number[]>([0])
  const [current, setCurrent] = useState<string>()
  const view = prefs.view ?? 'grid'
  const size = prefs.size ?? DEFAULT_SIZE
  const columns = prefs.columns ?? {}
  const listRef = useRef<HTMLUListElement | HTMLDivElement>(null)
  // The offset an A–Z jump scrolls to once its page has loaded.
  const jumpTo = useRef<number | null>(null)
  const { sort, genre, decade, rated } = choices
  const filters = serverFilters(choices)
  const results = useQueries({ queries: pages.map((offset) => itemsQuery(libraryId, { sort, filter: '', filters, contentRating: rated, genre, decade, q, limit: PAGE, offset })) })
  const first = results[0]
  const loaded = results.every((r) => r.data && !r.isPlaceholderData)
  const list = results.flatMap((r) => r.data?.items ?? [])
  const total = first.data?.total ?? 0
  const start = pages[0]
  const end = start + list.length

  // Selecting several: the bar takes the filters' place, so what is listed
  // stays the list it was; pages coming and going leave the ticks alone.
  const qc = useQueryClient()
  const selectable = useCanSelect()
  const admin = useIsAdmin()
  const canBulkDelete = useCanManage() && admin
  const listed = useMemo(() => toListed(list), [list])
  const sel = useSelection(listed, { settled: false })
  const [deleting, setDeleting] = useState(false)
  const [fetchingAll, setFetchingAll] = useState(false)
  const run = useQuery({ ...bulkDeleteRunQuery, enabled: admin })
  const waiting = useMemo(() => runWaiting(run.data), [run.data])
  const most = Math.min(total, MAX_SELECTION)
  // Select all's second step: the rest of the list, from its start, up to the most at once.
  const selectRest = async () => {
    setFetchingAll(true)
    try {
      const offsets = Array.from({ length: Math.ceil(most / PAGE) }, (_, i) => i * PAGE)
      const all = await Promise.all(offsets.map((offset) => qc.fetchQuery(itemsQuery(libraryId, { sort, filter: '', filters, contentRating: rated, genre, decade, q, limit: PAGE, offset }))))
      sel.addAll(toListed(all.flatMap((r) => r.items)))
    } finally {
      setFetchingAll(false)
    }
  }
  const pickFor = (it: BrowseItem): CardPick | undefined => {
    if (!selectable || it.kind === 'unmatched') return undefined
    const key = titleKey(it)
    return { on: sel.isOn(key), mode: sel.mode, label: `Select ${it.title}${it.year ? `, ${it.year}` : ''}`, onPress: (e) => sel.press(key, e), waiting: waiting.has(key) }
  }

  const choose = (change: Partial<BrowseChoices>) => {
    const next = { ...choices, ...change }
    setChoices(next)
    setPages([0])
    setCurrent(undefined)
    save({ sort: next.sort, filter: next.filter, picture: next.picture, rated: next.rated, genre: next.genre, decade: next.decade })
  }

  // The server lists every letter in the whole filtered list, not just the pages loaded.
  const letters = useMemo(() => new Map((first.data?.letters ?? []).map((l) => [l.letter, l.offset])), [first.data])
  const available = useMemo(() => new Set(letters.keys()), [letters])

  const scrollTo = (at: number) => {
    const el = listRef.current?.querySelector(`[data-row="${at - pages[0]}"]`)
    el?.scrollIntoView({ behavior: 'smooth', block: 'start' })
    ;(el?.querySelector('a') as HTMLElement | null)?.focus({ preventScroll: true })
  }

  const jump = (letter: string) => {
    const at = letters.get(letter)
    if (at === undefined) return
    setCurrent(letter)
    const page = Math.floor(at / PAGE) * PAGE
    if (at >= start && at < end && loaded) scrollTo(at)
    else {
      jumpTo.current = at
      setPages(page === pages[pages.length - 1] + PAGE ? [...pages, page] : [page])
    }
  }

  useEffect(() => {
    const at = jumpTo.current
    if (at === null || !loaded) return
    jumpTo.current = null
    if (at >= start && at < end) scrollTo(at)
    // scrollTo reads the list as drawn; it changes with the pages.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loaded, start, end])

  const facets = first.data?.facets
  const genreCounts = first.data?.genreCounts ?? {}
  const pictures = pictureChoices(type)
  const ratings = ratedChoices(facets?.contentRatings, first.data?.contentRatingCounts)
  const narrowed = filtersActive(choices)
  const sorts = sortOptions(type)
  const gridStyle = { '--pm': `${posterMin(size)}px`, '--pms': `${posterMin(size, true)}px` } as CSSProperties

  return (
    <section aria-label={type === 'tv' ? 'All shows' : 'All movies'}>
      {sel.mode ? (
        <SelectionBar
          label={type === 'tv' ? 'Selected shows' : 'Selected movies'}
          count={sel.count}
          full={sel.full}
          onAll={!sel.everything && listed.length > 0 ? sel.all : undefined}
          more={
            sel.everything && sel.count < most && listed.length < total
              ? { label: total > MAX_SELECTION ? `Select the first ${MAX_SELECTION}` : `Select all ${total.toLocaleString()}`, onSelect: () => void selectRest(), busy: fetchingAll }
              : undefined
          }
          onCancel={sel.cancel}
        >
          <TitleActions titles={sel.titles} canDelete={canBulkDelete} onEnd={sel.cancel} onDelete={() => setDeleting(true)} />
        </SelectionBar>
      ) : (
        <>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <BrowseChips
            label="Show"
            options={showChips(type).map((c) => ({ ...c, count: c.value ? counts[c.value] : undefined }))}
            value={choices.filter}
            onChange={(v) => choose({ filter: v })}
          />
          {facets && facets.genres.length > 0 && (
            <BrowseSelect
              label="Genre"
              value={genre}
              options={[{ value: '', label: 'Any' }, ...facets.genres.map((g) => ({ value: g, label: genreCounts[g] !== undefined ? `${g} (${genreCounts[g]})` : g }))]}
              onChange={(v) => choose({ genre: v })}
            />
          )}
          {type === 'movie' && facets && facets.decades.length > 0 && (
            <BrowseSelect
              label="Decade"
              value={String(decade)}
              options={[{ value: '0', label: 'Any' }, ...facets.decades.map((d) => ({ value: String(d), label: `${d}s` }))]}
              onChange={(v) => choose({ decade: Number(v) })}
            />
          )}
          {(ratings.length > 1 || rated) && (
            <BrowseSelect label="Rated" value={rated} options={ratings.some((r) => r.value === rated) ? ratings : [...ratings, { value: rated, label: rated }]} onChange={(v) => choose({ rated: v })} />
          )}
          <BrowseSelect
            label="More"
            name="Picture"
            value={choices.picture}
            options={[{ value: '' as PictureFilter, label: 'Any' }, ...pictures]}
            onChange={(v) => choose({ picture: v })}
          />
          {narrowed && (
            <button type="button" onClick={() => choose(NO_FILTERS)} className="btn btn-ghost btn-sm text-accent hover:text-neutral-100 max-md:min-h-10">
              Clear filters
            </button>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2 md:ml-auto">
          <BrowseSelect label="Sort" value={sort} options={sorts} onChange={(v: ItemSort) => choose({ sort: v })} />
          <BrowseViewToggle value={view} onChange={(v) => save({ view: v })} />
          {view === 'grid' ? (
            <BrowsePosterSize value={size} onChange={(v) => save({ size: v })} />
          ) : (
            <span role="group" aria-label="Columns" className="inline-flex items-center gap-1.5 max-md:hidden">
              <span aria-hidden="true" className="text-[13px] text-neutral-400">
                Columns
              </span>
              <button type="button" aria-pressed={!!columns.size} onClick={() => save({ columns: { ...columns, size: !columns.size } })} className="chip">
                Size
              </button>
            </span>
          )}
          {selectable && total > 0 && (
            <button type="button" onClick={sel.start} className="btn btn-sm max-md:min-h-10">
              <Icon name="select" size={16} />
              Select
            </button>
          )}
        </div>
      </div>
      <p className="mt-3 text-[13px] text-neutral-400">
        Your filters, sort and view are remembered for {type === 'tv' ? 'TV Shows' : 'Movies'} on this browser.
      </p>
        </>
      )}
      <DeleteRunLine />
      {deleting && (
        <BulkDeleteDialog
          titles={sel.titles}
          onClose={() => setDeleting(false)}
          onStarted={() => {
            setDeleting(false)
            sel.cancel()
          }}
        />
      )}

      <div className="mt-4 flex items-start gap-4">
        <div className="min-w-0 flex-1">
          {first.isPending && <p className="text-neutral-400">Loading…</p>}
          {first.isError && <p className="text-red-400">{first.error.message}</p>}
          {first.data && total === 0 && (
            <p className="text-neutral-400">
              {q ? `Nothing matches “${q}”.` : narrowed ? 'Nothing here matches these filters.' : 'Nothing here yet. Matched titles appear once metadata has been fetched.'}
              {narrowed && (
                <>
                  {' '}
                  <button type="button" onClick={() => choose(NO_FILTERS)} className="underline hover:text-neutral-100">
                    Clear filters
                  </button>
                </>
              )}
            </p>
          )}
          {start > 0 && (
            <div className="mb-6 flex justify-center">
              <button type="button" onClick={() => setPages([start - PAGE, ...pages])} className="btn">
                Show earlier
              </button>
            </div>
          )}
          {view === 'grid' ? (
            <ul
              ref={listRef as React.RefObject<HTMLUListElement>}
              style={gridStyle}
              className="grid grid-cols-[repeat(auto-fill,minmax(min(var(--pms),42%),1fr))] gap-x-3 gap-y-[18px] md:grid-cols-[repeat(auto-fill,minmax(min(var(--pm),42%),1fr))] md:gap-x-4 md:gap-y-[22px]"
            >
              {list.map((it, i) => (
                <li key={`${it.kind}-${it.id}`} data-row={i} className="min-w-0 scroll-mt-24">
                  <LibraryCard item={it} pick={pickFor(it)} />
                </li>
              ))}
            </ul>
          ) : (
            <div ref={listRef as React.RefObject<HTMLDivElement>}>{list.length > 0 && <BrowseList items={list} type={type} columns={columns} pick={pickFor} />}</div>
          )}
          {total > 0 && (
            <div className="mt-8 flex flex-wrap items-center justify-center gap-3">
              <span className="text-[13px] text-neutral-400">
                {start > 0 ? `${(start + 1).toLocaleString()}–${end.toLocaleString()}` : end.toLocaleString()} of {total.toLocaleString()}
              </span>
              {end < total && (
                <button type="button" disabled={!loaded} onClick={() => setPages([...pages, pages[pages.length - 1] + PAGE])} className="btn">
                  Show more
                </button>
              )}
            </div>
          )}
        </div>
        {sort === 'title' && total > 12 && <BrowseAZRail available={available} current={current} onJump={jump} />}
      </div>
    </section>
  )
}

/** The cards a selection can hold, in the order listed. */
function toListed(items: readonly BrowseItem[]): Listed<SelectedTitle>[] {
  return items.flatMap((it) => {
    const t = browseTitle(it)
    return t ? [{ key: titleKey(it), title: t }] : []
  })
}

/**
 * The Genres tab: each genre with its count and its titles in a row, and a
 * way to the whole library filtered by it.
 */
export function BrowseGenres({ libraryId, type, onGenre }: { libraryId: number; type: 'movie' | 'tv'; onGenre: (genre: string) => void }) {
  const items = useQuery(itemsQuery(libraryId, { sort: 'title', filter: '', limit: 1000, offset: 0 }))
  const groups = useMemo(() => {
    const m = new Map<string, BrowseItem[]>()
    for (const it of items.data?.items ?? []) {
      if (it.kind === 'unmatched') continue
      for (const g of it.genres.length ? it.genres : ['Other']) m.set(g, [...(m.get(g) ?? []), it])
    }
    return [...m.entries()].sort(([a], [b]) => a.localeCompare(b))
  }, [items.data])
  if (items.isPending) return <p className="text-neutral-400">Loading…</p>
  if (items.isError) return <p className="text-red-400">{items.error.message}</p>
  if (!groups.length) return <p className="text-neutral-400">No genres yet. They come with each title’s details once it is matched.</p>
  return (
    <div className="space-y-9">
      {groups.map(([genre, list]) => (
        <section key={genre} aria-label={genre}>
          <div className="rowh">
            <h2>{genre}</h2>
            <span className="note">
              {list.length.toLocaleString()} {type === 'tv' ? (list.length === 1 ? 'show' : 'shows') : list.length === 1 ? 'movie' : 'movies'}
            </span>
            {genre !== 'Other' && (
              <button type="button" onClick={() => onGenre(genre)} className="more inline-flex items-center gap-0.5">
                See all <Icon name="chev" size={13} />
              </button>
            )}
          </div>
          <ul className="scrollbar-hide -mx-1 mt-3.5 flex gap-3 overflow-x-auto px-1 pb-1.5 pt-1 md:gap-4">
            {list.slice(0, 24).map((it) => (
              <li key={`${it.kind}-${it.id}`} className="w-[124px] shrink-0 md:w-[152px]">
                <LibraryCard item={it} />
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
