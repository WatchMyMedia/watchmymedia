import { TonightOfferRow, TonightOfferWords } from '../ai/TonightOffer'
import { useAIStatus } from '../ai/useAI'
import { FactText } from '../../ui/Marks'
import { memo, useCallback, useEffect, useMemo, useRef, useState, type FocusEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { unwrap } from '../../../src/api/client'
import { askAt34 } from '../../session/peerRegistry'
import type { PeerServer } from '../../session/peers'
import { chosenCopies, titleKey } from '../../session/chosenCopies'
import { serverHeading } from '../details/copies'
import { COPY_MS, useSlow, within } from '../details/useCopies'
import { MERGED_ROWS, mergeHomeRows, notOnHome, rowOrder, stillAskingHome, withHere, type PeerHome, type TaggedContinue } from './oneCardHome'
import { movieCopiesQuery, showCopiesQuery } from '../../../src/api/copies'
import type { components } from '../../../src/api/schema'
import { librariesQuery, liveTVCapabilitiesQuery, liveTVChannelsQuery, tvHomeAsk, tvHomeQuery } from '../../../src/api/queries'
import type { LiveChannel } from '../../../src/api/liveTV'
import { showListings } from '../../../src/lib/liveGuide'
import { canRecord } from '../../../src/lib/liveRecordings'
import { homeRows, type ScreenRow } from '../../../src/lib/screenRows'
import { scopeName } from '../../app/focus'
import { useBack, useEntry, useFocus, useKeys, useLevel34, useMediaUrls, useNav, useNextUp, usePeers, useRowFormats, useSession } from '../../app/hooks'
import { from40 } from '../../session/features'
import { Button } from '../../ui/Button'
import { Icon, Tip } from '../../ui/Icon'
import { Hint } from '../../ui/Keys'
import { ROW_START_EVENT } from '../../ui/Row'
import { ProblemScreen, Skeleton } from '../../ui/States'
import { platform } from '../../platform/current'
import { problemWords } from '../../ui/problemWords'
import { CardActions } from './CardActions'
import { cardPanel, keysLine, type CardPanel, type KeysLine } from './cardPanel'
import { homeEmpty } from './emptyHome'
import { useEntryState } from './entryState'
import {
  END_EDIT, END_TOP, drawnItems, headingLine, homeIsEmpty, homeItems, itemOfFocus, itemStep, longTitle, placeAfterChange, posterRow, returnStep, rowGroup, rowPlace, rowsShown, sliceOf,
  totalsLine, trackShift, trackTops, type HomeData, type HomeItem, type HomePlace,
} from './homePages'
import { rowCards, seeAllRoute, type RowCard, type RowContext } from './rowCards'
import { toneStyle, useFocusOnArrival, useRowCards } from './browseHooks'
import { RowView } from './RowView'
import { useWatchlistsOn } from '../watchlists/useWatchlistsOn'
import { useApp } from '../../app/hooks'
import { Clock } from '../../ui/Clock'
import { useNow } from '../live/clock'
import './browse.css'

/** Live TV for Home's row: the channels that can be watched, whether the server has listings, and whether this person may record. */
function useLive() {
  const session = useSession()
  const capabilities = useQuery(liveTVCapabilitiesQuery)
  const on = !!capabilities.data?.enabled && !!capabilities.data.allowed && !!capabilities.data.playback
  const channels = useQuery({ ...liveTVChannelsQuery, enabled: on })
  const items = channels.data?.items
  const available = useMemo(() => (on && items ? items.filter((c) => c.available) : []), [on, items])
  return {
    channels: available as readonly LiveChannel[],
    listings: showListings(session.server.apiLevel, capabilities.data),
    canRecord: canRecord(session.server.apiLevel, capabilities.data),
    pending: capabilities.isPending || (on && channels.isPending),
  }
}

/** The focused card's picture over the top of the screen, faded into the ground at the left and the foot; its tone while it loads or without one. */
function Backdrop({ url, seed }: { url?: string; seed: string }) {
  return <div className="home-backdrop" style={toneStyle(seed)} aria-hidden="true">
    {url && <img key={url} className="home-backdrop__img" src={url} alt="" decoding="async" draggable={false}/>}
    <span className="home-backdrop__fade"/>
  </div>
}

/**
 * The focused card's words at the top of the screen: the kicker (with
 * Live's dot on On now), the title (two lines a size down when it is long),
 * the fact the row is about in bold before the others, a line or two about
 * it, and on the rows where OK plays at once, what OK and Hold OK do. The
 * pointer has the card's More button instead, so the keys line hides while
 * it shows.
 */
function Words({ panel, keys }: { panel: CardPanel; keys?: KeysLine }) {
  const long = longTitle(panel.title)
  const parts: ReactNode[] = []
  if (panel.lead) parts.push(<b key="l" className="home-facts__lead">{panel.lead}</b>)
  if (panel.facts.length) parts.push(<span key="f" className="home-facts__text">{panel.facts.join(' · ')}</span>)
  if (panel.score) parts.push(<FactText key="r" fact={panel.score}/>)
  return <section className="home-words" aria-live="polite">
    <p className={`tv-kicker home-words__kicker${panel.ai ? ' home-words__kicker--ai' : ''}`}>{panel.live && <span className="home-words__dot" aria-hidden="true"/>}{panel.ai && <Icon name="ai"/>}{panel.kicker}</p>
    <h1 className={`home-words__title${long ? ' home-words__title--long' : ''}`}>{panel.title}</h1>
    {parts.length > 0 && <p className="home-facts">{parts.flatMap((p, i) => (i ? [<span key={`s${i}`} className="home-facts__sep">·</span>, p] : [p]))}</p>}
    {panel.overview && <p className={`home-words__about${long ? ' home-words__about--one' : ''}`}>{panel.overview}</p>}
    {keys && <p className="home-keys"><Hint keys="ok">{keys.ok}</Hint>{keys.hold && <Hint keys="hold-ok">{keys.hold}</Hint>}</p>}
  </section>
}

/** The picture a card's words are drawn over, for loading the ones either side early. */
function cardPicture(row: ScreenRow, cards: readonly RowCard[], index: number): string | undefined {
  if (!cards[index] || cards[index].more || cards[index].tile) return undefined
  switch (row.style) {
    case 'continue': { const c = row.continue?.[index]; return c?.stillPath ?? c?.backdropPath }
    case 'episode': { const e = row.episodes?.[index]; return e?.stillPath ?? e?.showBackdropPath }
    case 'live': return undefined
    default: return row.items?.[index]?.backdropPath
  }
}

/**
 * The top of the screen for the focused row: its focused card's picture and
 * words, following focus along the row (`at`); before focus is in it, the
 * card the row remembers.
 */
function RowWords({ row, base, at }: { row: ScreenRow; base: Omit<RowContext, 'now'>; at?: number }) {
  const media = useMediaUrls()
  const remembered = useEntry()?.memory.groups[rowGroup(row)]
  // The minute clock: "ends 8:24 PM" and On now's time left move on with it.
  const now = useNow()
  const cards = useMemo(() => rowCards(row, { ...base, now }), [row, base, now])
  const index = Math.max(0, Math.min(at ?? cards.findIndex((c) => `${rowGroup(row)}/${c.key}` === remembered), cards.length - 1))
  const panel = cardPanel(row, cards, index, { channels: base.channels, listings: base.listings, now, typeFirst: base.typeFirst })
  // The pictures either side, so moving along the row doesn't show the tone first.
  useEffect(() => {
    for (const i of [index - 1, index + 1]) {
      const path = cardPicture(row, cards, i)
      const url = path && media.imageUrl(path, 'w1280')
      if (url) new Image().src = url
    }
  }, [row, cards, index, media])
  return <>
    <Backdrop url={panel?.picture ? media.imageUrl(panel.picture, 'w1280') : undefined} seed={panel?.seed ?? row.title}/>
    {panel && <Words panel={panel} keys={keysLine(row, cards[index])}/>}
  </>
}

/** One of the pointer's round buttons beside the focused row's name, which move a row up or down. They never take focus. */
function MoveButton({ label, icon, off, onPress }: { label: string; icon: 'chev-up' | 'chev-down'; off?: boolean; onPress(): void }) {
  return <button type="button" className="home-move tv-pointer-only" aria-label={label} aria-disabled={off || undefined} tabIndex={-1}
    onMouseDown={(e) => e.preventDefault()} onClick={off ? undefined : onPress}><Icon name={icon}/><Tip place="before">{label}</Tip></button>
}

/**
 * A row of Home's: its name, and its cards drawn with the kit's Row. Drawn
 * again only when what it is given changes, so moving along the focused row
 * leaves the others (the slice among them) alone.
 */
const HomeRow = memo(function HomeRow({ row, place, base, end }: { row: ScreenRow; place: string; base: Omit<RowContext, 'now'>; end?: ReactNode }) {
  const { cards } = useRowCards(row, base)
  return <div className={`home-row${posterRow(row) ? ' home-row--poster' : ''}`} data-home-row>
    <RowView row={row} cards={cards} place={place} listings={base.listings} end={end} dimPast/>
  </div>
})

/** Under the last row: the end's name, and what it holds. */
function EndLine() {
  return <h2 className="tv-h2 home-end-line">That’s everything on Home<small>Back to the top · Edit rows</small></h2>
}

/** The end: Back to the top focused, Edit rows, and what the library holds in titles. */
function EndPage({ home, onTop }: { home: HomeData; onTop(): void }) {
  const nav = useNav()
  const totals = totalsLine(home)
  return <section className="home-end" aria-label="The end of Home">
    <h1 className="home-end__title">That’s everything on Home</h1>
    {totals && <p className="home-end__body">{totals}</p>}
    <div className="tv-actions">
      <Button id={END_TOP} variant="primary" autoFocus onPress={onTop}><Icon name="chev-up"/>Back to the top</Button>
      <Button id={END_EDIT} onPress={() => nav.push({ name: 'settings', group: 'homeRows', rowsScreen: 'home' })}>Edit rows</Button>
    </div>
  </section>
}

const rem = (px: number) => `${px / 16}rem`

/**
 * Home in rows, from the first screen: the focused row's name and cards
 * under its focused card's picture and words, and under it the next row's
 * name and the top of its cards, always at the same height. ▲ ▼ bring the
 * row before or after into the focused row's place, focus moving first and
 * the rows sliding after, so a key pressed during the slide acts on the row
 * arriving; a held key's repeats are swallowed. Only the focused row and
 * the ones beside it are drawn, and only the focused one takes focus. After
 * the last row comes the end. Return goes to the first row's first card,
 * and from there to the shell's Leave WatchMyMedia? (on LG, to webOS).
 * With the pointer, round buttons beside the row's name and the wheel move
 * a row up or down, and a click on the next row's slice brings it up.
 * Rows that change under the focus (another server's arriving late, one
 * emptied) don't move it: see placeAfterChange.
 */
function HomeRows({ home, rows, base, onShown }: { home: HomeData; rows: readonly ScreenRow[]; base: Omit<RowContext, 'now'>; onShown?: (rows: readonly ScreenRow[]) => void }) {
  const entry = useEntry()
  const focus = useFocus()
  const root = useRef<HTMLDivElement>(null)
  const live = base.channels.length > 0
  // Tonight's offer (API level 44): the server sends it only while the person
  // may have Tonight and hasn't answered, when the feature itself reads
  // turned off; the TV adds only that AI is on for them.
  const aiOn = useAIStatus() !== undefined
  const items = useMemo(() => homeItems(rows, live, aiOn), [rows, live, aiOn])
  const tops = useMemo(() => trackTops(items), [items])
  // The rows drawn, for each one's place ("Row 2 of 7") that a screen reader hears.
  const drawnRows = useMemo(() => items.flatMap((i) => (i.kind === 'row' ? [i.row] : [])), [items])
  // Which item has focus, kept with Home's entry so coming back from a title finds it; where it was, for when it goes.
  const [place, setPlace] = useEntryState<HomePlace>('home-item', () => {
    const key = itemOfFocus(items, entry?.memory.last) ?? items[0].key
    return { key, at: Math.max(0, items.findIndex((i) => i.key === key)) }
  })
  // Whether the person has pressed a key or used the pointer since Home opened (coming back to it counts):
  // until then a row that arrives above the first becomes where Home opens.
  const [moved, setMoved] = useEntryState<boolean>('home-moved', () => itemOfFocus(items, entry?.memory.last) !== undefined)
  const after = placeAfterChange(items, place, moved)
  const index = after.index
  const item = items[index]
  const [jump, setJump] = useState(false)
  // The rows changed under the focus: they move at once, so the focused row stays where it is on screen.
  if (after.still && !jump) setJump(true)
  // The focused row's focused card, for its words: as focus moves along the row, else the card the row remembers.
  const [card, setCard] = useState<{ key: string; at: number }>()
  useFocusOnArrival()

  /**
   * Puts focus on an item: a row's card it last had, or the card now in its
   * place when a dialog's Remove took it, else its first; the end's Back to
   * the top.
   */
  const focusItem = useCallback((i: number) => {
    const el = root.current?.querySelector<HTMLElement>(`[data-home-item="${i}"]`)
    const it = items[i]
    if (!el || !it) return
    const remembered = it.kind === 'row' ? entry?.memory.groups[rowGroup(it.row)] : undefined
    if (remembered && focus.focusId(remembered, el)) return
    if (!focus.focusInPlace(el) && !focus.focusFirst(el.querySelector('[data-home-row]'))) focus.focusFirst(el)
  }, [items, entry, focus])

  /** Brings item `i` into the focused place, and focus with it; `start` puts focus on its first card. */
  const goTo = useCallback((i: number, start = false) => {
    if (i < 0 || i >= items.length) return
    flushSync(() => {
      setMoved(true)
      setJump(Math.abs(i - index) > 1)
      setPlace({ key: items[i].key, at: i })
    })
    const row = start ? root.current?.querySelector(`[data-home-item="${i}"] .tv-row`) : undefined
    if (row) row.dispatchEvent(new Event(ROW_START_EVENT))
    else focusItem(i)
  }, [items, index, setPlace, setMoved, focusItem])

  // The first key or pointer move ends Home's waiting on a late first row.
  useEffect(() => {
    if (moved) return
    const kinds = ['keydown', 'mousedown', 'wheel', ...(platform.pointer ? ['mousemove'] : [])]
    const mark = () => setMoved(true)
    for (const kind of kinds) window.addEventListener(kind, mark, true)
    return () => { for (const kind of kinds) window.removeEventListener(kind, mark, true) }
  }, [moved, setMoved])

  useKeys((input) => {
    const active = document.activeElement as HTMLElement | null
    if (scopeName(active) !== 'content' || (input.action !== 'up' && input.action !== 'down')) return false
    const at = Number(active?.closest<HTMLElement>('[data-home-item]')?.dataset.homeItem ?? index)
    const next = itemStep(items.length, at, input.action)
    if (next !== undefined && !input.repeat) goTo(next)
    return true
  })
  useBack(() => {
    const active = document.activeElement as HTMLElement | null
    const at = Number(active?.closest<HTMLElement>('[data-index]')?.dataset.index ?? 0)
    if (returnStep(index, at) === 'leave') return false
    goTo(0, true)
    return true
  })

  // A row that went (its last card left it, or it was hidden elsewhere) gives its place to the item now there:
  // the next row comes up into it, and focus with it when it had it.
  useEffect(() => {
    if (item.key !== place.key || index !== place.at) setPlace({ key: item.key, at: index })
  }, [item, index, place, setPlace])
  // A row that arrived above the first before the person moved: Home opens on it, on its first card.
  useEffect(() => {
    if (after.start) focusItem(0)
  }, [after.start, focusItem])
  useEffect(() => {
    if (document.activeElement && document.activeElement !== document.body) return
    focusItem(index)
  }, [items, index, focusItem])
  useEffect(() => {
    if (!jump) return
    const timer = setTimeout(() => setJump(false), SLIDE_MS)
    return () => clearTimeout(timer)
  }, [jump])
  // The rows on screen keep their cards' order from now on: another server's late cards join their ends.
  const shownRows = useMemo(() => rowsShown(items, index), [items, index])
  useEffect(() => { onShown?.(shownRows) }, [onShown, shownRows])

  const onFocus = (e: FocusEvent) => {
    const el = e.target as HTMLElement
    const at = Number(el.closest<HTMLElement>('[data-home-item]')?.dataset.homeItem)
    const cell = el.closest<HTMLElement>('[data-index]')
    if (items[at] && cell) setCard({ key: items[at].key, at: Number(cell.dataset.index) })
  }

  const listings = base.listings
  const next = sliceOf(items, index)
  // The same buttons while focus moves along the row, so the focused row isn't drawn again for them.
  const moves = useMemo(() => platform.pointer && item.kind === 'row' && <span className="home-moves">
    <MoveButton label={index === 0 ? 'This is the first row' : 'The row above'} icon="chev-up" off={index === 0} onPress={() => goTo(index - 1)}/>
    <MoveButton label={next && next.kind !== 'end' ? `The row below: ${headingLine(next.row, listings)}` : 'The end of Home'} icon="chev-down" onPress={() => goTo(index + 1)}/>
  </span>, [item.kind, index, next, listings, goTo])
  return <div className="home" ref={root} data-wheel-rows onFocus={onFocus}>
    {item.kind === 'row' && <RowWords row={item.row} base={base} at={card?.key === item.key ? card.at : undefined}/>}
    {item.kind === 'tonight' && <TonightOfferWords row={item.row}/>}
    <div className={`home__track${jump ? ' home__track--jump' : ''}`} style={{ transform: `translateY(${rem(trackShift(items, tops, index))})` }}>
      {drawnItems(items.length, index).map((i) => {
        const it: HomeItem = items[i]
        return <div key={it.key} className={`home-item${i < index ? ' home-item--gone' : ''}${i > index ? ' home-item--slice' : ''}`} data-home-item={i} inert={i !== index} style={{ top: rem(tops[i]) }}>
          {it.kind === 'row' ? <HomeRow row={it.row} place={rowPlace(drawnRows, it.row)} base={base} end={i === index ? moves : undefined}/>
            : it.kind === 'tonight' ? <TonightOfferRow row={it.row}/>
            : i === index ? <EndPage home={home} onTop={() => goTo(0, true)}/> : <EndLine/>}
        </div>
      })}
    </div>
    {platform.pointer && next && <div className="home-slice-hit" aria-hidden="true" onClick={() => goTo(index + 1)}/>}
  </div>
}

/** How long the rows take to slide; a jump of more than one row doesn't slide. */
const SLIDE_MS = 300

/** Loading: the shapes of the words and the first row, and who it is waiting for under them. Focus waits on the menu meanwhile. */
function HomeSkeleton() {
  const session = useSession()
  return <div className="home home-skeleton" aria-busy="true">
    <div className="home-skeleton__words" aria-hidden="true">
      <Skeleton width="16.25rem" height="1.625rem"/>
      <Skeleton width="40rem" height="4.5rem"/>
      <Skeleton width="32.5rem" height="2rem"/>
      <Skeleton width="51.25rem" height="1.875rem"/>
      <Skeleton width="37.5rem" height="1.875rem"/>
    </div>
    <div className="home-skeleton__row" aria-hidden="true">
      <Skeleton width="20rem" height="2.375rem"/>
      <div className="home-skeleton__cards">{[0, 1, 2, 3, 4].map((i) => <Skeleton key={i} width="var(--wide-w)" height="var(--wide-h)"/>)}</div>
    </div>
    <p className="home-skeleton__wait" role="status"><span className="tv-spinner" aria-hidden="true"/>Getting your rows from {session.server.name}…</p>
  </div>
}

/** Nothing to watch yet: why, Check again focused, Live TV when there is some, and Choose another server. */
function EmptyHome({ libraries, liveTV, onRetry }: { libraries: components['schemas']['Library'][] | undefined; liveTV: boolean; onRetry(): void }) {
  const session = useSession()
  const app = useApp()
  const nav = useNav()
  const words = homeEmpty(libraries, session.isAdmin)
  const address = session.isAdmin && words.setup ? session.baseUrl : undefined
  return <ProblemScreen title={words.title} extra={address && <p className="home-address">{address}</p>} actions={[
    { id: 'home/retry', label: 'Check again', onPress: onRetry },
    ...(liveTV ? [{ id: 'home/live', label: 'Live TV', onPress: () => nav.openSection({ name: 'live' }) }] : []),
    { id: 'home/servers', label: 'Choose another server', onPress: () => (app.store.list().length > 1 ? nav.servers() : app.addServer()) },
  ]}>
    {words.body}
  </ProblemScreen>
}

const NO_PEERS: PeerServer[] = []
const peerHomeKey = (id: string) => ['peer', id, 'home', 'arranged']

/**
 * Every other signed-in server's Home, for one card across servers (API
 * level 34): asked at once, each through its own client after the identity
 * check, with search's 4 s; a server below level 34 is left out without a
 * word, and one at level 40 is asked for its next episodes too. Its states
 * end the merged rows: still asking, or Try again.
 */
function usePeerHomes(on: boolean) {
  const peers = usePeers()
  const asked = on ? peers : NO_PEERS
  const queryClient = useQueryClient()
  // One answer for every server, which useQueries keeps the same objects while nothing in it changed: the rows
  // merged from it and their cards are then worked out again only when a server's Home did.
  const { homes, pending, failed } = useQueries({
    queries: asked.map((peer) => ({
      queryKey: peerHomeKey(peer.id),
      queryFn: async ({ signal }: { signal: AbortSignal }) =>
        (await within(COPY_MS, signal, (s) => askAt34(peer, s, async (api, s2) => unwrap(await api.GET('/api/home', { params: { query: tvHomeAsk(from40(peer.apiLevel)) }, signal: s2 }))))) ?? null,
      retry: false,
      staleTime: 30_000,
    })),
    combine: (results) => ({
      homes: asked.flatMap((peer, i): PeerHome[] => { const home = results[i]?.data; return home ? [{ server: { id: peer.id, name: peer.name }, home }] : [] }),
      pending: asked.flatMap((peer, i) => (results[i]?.isPending ? [serverHeading(peer.name)] : [])),
      failed: asked.flatMap((peer, i) => (results[i]?.isError ? [{ id: peer.id, name: serverHeading(peer.name) }] : [])),
    }),
  })
  const slow = useSlow(pending)
  const retry = useCallback((id: string) => {
    const peer = asked.find((p) => p.id === id)
    if (!peer) return
    peer.forget()
    void queryClient.refetchQueries({ queryKey: peerHomeKey(id), exact: true })
  }, [asked, queryClient])
  return { homes, slow, failed, retry }
}

/**
 * Home (route `home`): the server's rows in the person's order
 * (`GET /api/home?arranged=true`) with Live TV's where the person put it,
 * merged from every signed-in server, then the end with Edit rows. Rows
 * refresh as the server's events invalidate Home.
 */
export function HomeScreen() {
  const home = useQuery(tvHomeQuery(useNextUp()))
  const libraries = useQuery(librariesQuery)
  const live = useLive()
  const session = useSession()
  const libs = libraries.data?.items
  const menu = useWatchlistsOn()
  const continueMenu = useLevel34()
  const typeFirst = useRowFormats()
  const others = usePeerHomes(continueMenu)
  const { slow, failed } = others
  const base = useMemo<Omit<RowContext, 'now'>>(() => {
    const refs = libs ?? []
    return {
      libraries: refs, channels: live.channels, listings: live.listings, menu, continueMenu, typeFirst, onHome: true, canRecord: live.canRecord,
      seeAll: (target, row) => { const route = seeAllRoute(target, row, refs, typeFirst); return route && { kind: 'open', route } },
      // Every row filled from every server ends with who is still being asked, or who didn't answer.
      tail: (row) => !MERGED_ROWS.has(row.id) ? [] : [
        ...(slow.length ? [{ key: 'wait', variant: row.style === 'poster' ? 'poster' as const : 'wide' as const, title: '', tile: { kind: 'wait' as const, text: stillAskingHome(slow) } }] : []),
        ...failed.map((f) => ({ key: `retry-${f.id}`, variant: row.style === 'poster' ? 'poster' as const : 'wide' as const, title: '', label: notOnHome(f.name),
          tile: { kind: 'retry' as const, text: notOnHome(f.name) }, press: { kind: 'retryServer' as const, id: f.id } })),
      ],
    }
  }, [libs, live.channels, live.listings, live.canRecord, menu, continueMenu, typeFirst, slow, failed])
  // Every row the server sent, the empty ones too: a row empty here can be filled from the other servers. The rows
  // this TV draws are picked after the merge (homeItems).
  const own = useMemo(() => (home.data ? homeRows(home.data) : []), [home.data])
  // Rows on screen keep their order (`frozen`), so a server that answers late adds to their ends.
  const [frozen, setFrozen] = useState<ReadonlyMap<string, string[]>>(() => new Map())
  const currentId = session.server.id
  const merged = useMemo(() => mergeHomeRows(own, currentId, others.homes, frozen, (c) => {
    if (!c.tmdbId) return undefined
    return chosenCopies().get(c.kind === 'movie' ? titleKey({ kind: 'movie', tmdbId: c.tmdbId }) : titleKey({ kind: 'episode', showTmdbId: c.tmdbId, season: c.seasonNumber ?? 0, episode: c.episodeNumber ?? 0 }))
  }), [own, currentId, others.homes, frozen])
  // A Continue watching title only another server's row has may be in this server's library too: asked by its TMDB id,
  // it says "from Boathouse" and its page is this server's own.
  const elsewhere = ((merged.find((r) => r.style === 'continue')?.continue ?? []) as TaggedContinue[]).filter((c) => c.oneCard?.where === 'only' && c.tmdbId)
  const ownCopies = useQueries({ queries: elsewhere.map((c) => (c.kind === 'movie' ? movieCopiesQuery(c.tmdbId!) : showCopiesQuery(c.tmdbId!))) })
  const hereKey = ownCopies.map((q) => q.data?.items[0]?.id ?? (q.isPending ? 'p' : '-')).join(',')
  const rows = useMemo(() => merged.map((r) => (r.style !== 'continue' ? r : {
    ...r, continue: withHere(r.continue ?? [], (c) => {
      const at = elsewhere.findIndex((x) => x === c)
      const id = at >= 0 ? ownCopies[at]?.data?.items[0]?.id : undefined
      return id === undefined ? undefined : c.kind === 'movie' ? { movieId: id } : { showId: id }
    }),
  // eslint-disable-next-line react-hooks/exhaustive-deps
  })), [merged, hereKey])
  // Continue watching keeps its order once Home is up, whichever row has focus: it is where Home opens, and
  // where Return goes.
  const onShown = useCallback((shown: readonly ScreenRow[]) => {
    const continued = rows.find((r) => r.style === 'continue')
    const add = [...shown, continued].flatMap((r) => {
      if (!r || frozen.has(r.id)) return []
      const order = rowOrder(rows.find((x) => x.id === r.id) ?? r, currentId)
      return order ? [[r.id, order] as const] : []
    })
    if (add.length) setFrozen((was) => new Map([...was, ...add]))
  }, [rows, currentId, frozen])

  // Try again leaves the row while the server is asked again: focus goes to the card before it first.
  const focus = useFocus()
  const retryServer = (id: string) => {
    const before = (document.activeElement as HTMLElement | null)?.closest('[data-index]')?.previousElementSibling?.querySelector<HTMLElement>('[data-focus]')
    if (before) focus.focus(before)
    others.retry(id)
  }
  const body = (() => {
    if (home.isPending || libraries.isPending || live.pending) return <HomeSkeleton/>
    if (home.isError) {
      const words = problemWords(home.error)
      return <ProblemScreen title={`Couldn’t load Home. ${words.title}`} actions={[{ id: 'home/retry', label: 'Try again', onPress: () => void home.refetch() }]}>{words.body}</ProblemScreen>
    }
    if (homeIsEmpty(rows, live.channels.length > 0)) return <EmptyHome libraries={libs} liveTV={live.channels.length > 0} onRetry={() => { void home.refetch(); void libraries.refetch() }}/>
    return <CardActions onRetry={retryServer}><HomeRows home={home.data} rows={rows} base={base} onShown={onShown}/></CardActions>
  })()
  return <>{body}<Clock/></>
}
