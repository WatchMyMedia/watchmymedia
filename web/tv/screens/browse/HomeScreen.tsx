import { FactText } from '../../ui/Marks'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { unwrap } from '../../../src/api/client'
import { askAt34 } from '../../session/peerRegistry'
import type { PeerServer } from '../../session/peers'
import { chosenCopies, titleKey } from '../../session/chosenCopies'
import { serverHeading } from '../details/copies'
import { COPY_MS, useSlow, within } from '../details/useCopies'
import { MERGED_ROWS, mergeHomeRows, notOnHome, oneCardWords, rowOrder, stillAskingHome, withHere, type OneCardTag, type PeerHome, type TaggedContinue } from './oneCardHome'
import { movieCopiesQuery, showCopiesQuery } from '../../../src/api/copies'
import { bareName } from '../search/crossSearch'
import type { components } from '../../../src/api/schema'
import type { Fact } from '../../../src/lib/score'
import { librariesQuery, liveTVCapabilitiesQuery, liveTVChannelsQuery, tvHomeAsk, tvHomeQuery } from '../../../src/api/queries'
import type { LiveChannel } from '../../../src/api/liveTV'
import { showListings } from '../../../src/lib/liveGuide'
import type { MoreToWatchCard, MoreToWatchStrip } from '../../../src/lib/moreToWatch'
import { homeRows, type ScreenRow } from '../../../src/lib/screenRows'
import { scopeName } from '../../app/focus'
import { useBack, useEntry, useFocus, useKeys, useLevel34, useMediaFor, useMediaUrls, useNav, useNextUp, usePeers, useRowFormats, useSession } from '../../app/hooks'
import { from40 } from '../../session/features'
import { Button } from '../../ui/Button'
import { Icon, Tip } from '../../ui/Icon'
import { ProblemScreen, Skeleton, SkeletonRow, SkeletonText } from '../../ui/States'
import { platform } from '../../platform/current'
import { problemWords } from '../../ui/problemWords'
import { CardActions } from './CardActions'
import { cardPanel } from './cardPanel'
import { homeEmpty } from './emptyHome'
import { useEntryState } from './entryState'
import {
  END_EDIT, END_TOP, HERO_OPEN, HERO_PLAY, HERO_RESTART, STRIP, endKicker, headingLine, homeIsEmpty, homePages, longTitle, pageOfFocus, pageStep, peekLine, resumeHero, resumeLine, rowCounter, rowGroup, rowsHeldBy, sameStrip, totalsLine,
  type HomeData, type HomePage,
} from './homePages'
import { episodeCode, seeAllRoute, stripCard, type RowCard, type RowContext } from './rowCards'
import { toneStyle, useCardActions, useFocusOnArrival, useRowCards } from './browseHooks'
import { CardRow, RowView } from './RowView'
import { useWatchlistsOn } from '../watchlists/useWatchlistsOn'
import { useApp } from '../../app/hooks'
import { Clock } from '../../ui/Clock'
import { endsAtWords, leftWords } from '../../ui/timeWords'
import { isNextUp, nextUpWord, playStart, playWord, remainingMs, timeWords } from '../../../src/lib/nextUp'
import { useNow } from '../live/clock'
import './browse.css'

type Hero = components['schemas']['HomeHero']
type ContinueItem = components['schemas']['ContinueItem']

/** Live TV for Home's row: the channels that can be watched, and whether the server has listings. */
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
    pending: capabilities.isPending || (on && channels.isPending),
  }
}

/**
 * The focused card's picture over the top of the screen, faded into the
 * ground; its tone while it loads or without one. On the first screen it is
 * ground by the middle, so More to watch sits on plain ground.
 */
function Backdrop({ url, seed, short, first }: { url?: string; seed: string; short?: boolean; first?: boolean }) {
  return <div className={`home-backdrop${short ? ' home-backdrop--short' : ''}${first ? ' home-backdrop--first' : ''}`} style={toneStyle(seed)} aria-hidden="true">
    {url && <img key={url} className="home-backdrop__img" src={url} alt="" decoding="async" draggable={false}/>}
    <span className="home-backdrop__fade"/>
  </div>
}

/** "2026 · 1 season · TV-14 · Drama", then the title's one score: its lead review score, or TMDB's. */
function Facts({ facts, score }: { facts: string[]; score?: Fact }) {
  const parts: ReactNode[] = []
  if (facts.length) parts.push(<span key="f" className="home-facts__text">{facts.join(' · ')}</span>)
  if (score) parts.push(<FactText key="r" fact={score}/>)
  return <p className="home-facts">
    {parts.flatMap((p, i) => (i ? [<span key={`s${i}`} className="home-facts__sep">·</span>, p] : [p]))}
  </p>
}

/** The hero's play, from Home's episode cards when it is one of them (for the player's line under the title). */
function heroPlay(hero: Hero, rows: readonly ScreenRow[]) {
  if (!hero.fileId) return undefined
  const episode = hero.episodeId ? rows.flatMap((r) => r.episodes ?? []).find((e) => e.episodeId === hero.episodeId) : undefined
  const subtitle = episode ? `${episodeCode(episode.seasonNumber, episode.episodeNumber)} · ${episode.title}` : hero.kind === 'episode' ? hero.facts : undefined
  return { kind: 'file' as const, fileId: hero.fileId, title: hero.title, subtitle, backdropPath: hero.backdropPath }
}

/** The server's pick, when nothing is in progress: a kicker, the title, its facts, a line about it and Play. A long title takes the line's place. */
function PickHero({ hero, rows }: { hero: Hero; rows: readonly ScreenRow[] }) {
  const nav = useNav()
  const media = useMediaUrls()
  const play = heroPlay(hero, rows)
  const open = hero.kind === 'episode' && hero.showId && hero.episodeId ? { label: 'Episodes', route: { name: 'show' as const, id: hero.showId, episodeId: hero.episodeId } }
    : hero.showId ? { label: 'Episodes', route: { name: 'show' as const, id: hero.showId } }
      : hero.movieId ? { label: 'More info', route: { name: 'movie' as const, id: hero.movieId } } : undefined
  return <>
    <Backdrop url={media.imageUrl(hero.backdropPath, 'w1280')} seed={hero.title} first/>
    <section className="home-hero" aria-label={hero.kicker || hero.title}>
      {hero.kicker && <p className="tv-kicker">{hero.kicker}</p>}
      <LeadTitle title={hero.title}/>
      <Facts facts={[hero.facts, hero.contentRating ?? ''].filter(Boolean)}/>
      {hero.overview && !longTitle(hero.title) && <p className="home-hero__overview">{hero.overview}</p>}
      <div className="tv-actions home-hero__actions" data-group="home/hero">
        {play && <Button id={HERO_PLAY} variant="primary" icon="play" autoFocus onPress={() => nav.play(play)}>Play</Button>}
        {open && <Button id={HERO_OPEN} variant={play ? 'glass' : 'primary'} autoFocus={!play} onPress={() => nav.push(open.route)}>{open.label}</Button>}
      </div>
    </section>
  </>
}

/** The lead's title: one line at the display size, or two at the title size when it is long. */
function LeadTitle({ title }: { title: string }) {
  return <h1 className={`home-hero__title${longTitle(title) ? ' home-hero__title--long' : ''}`}>{title}</h1>
}

/**
 * What you were watching, when something is in progress: where you are,
 * how much is left and when it would end, with Resume focused, From the start,
 * and the show's episodes or the movie's page. The next episode of a show
 * says how long it is, with Play focused and no From the start: it plays
 * from the start.
 */
function ResumeHero({ item }: { item: TaggedContinue }) {
  const nav = useNav()
  const media = useMediaFor()(item.oneCard?.server.id)
  const { run } = useCardActions()
  // Hold OK on Resume opens the card's actions, as it does on the row's cards (API level 34).
  const menu = useLevel34() ? () => run({ kind: 'continueMenu', item }) : undefined
  const now = useNow()
  // "2026 · from Cabin": the hero says when Resume plays another server's copy, or a title only it has.
  const line = [resumeLine(item), oneCardWords(item.oneCard, bareName) ?? ''].filter(Boolean).join(' · ')
  const next = isNextUp(item)
  const left = remainingMs(item)
  const fraction = item.durationMs ? Math.min(1, item.positionMs / item.durationMs) : 0
  const picture = item.backdropPath ?? item.stillPath
  // From another server: Resume plays from there, and a title only it has opens in place.
  const from = item.oneCard ? { server: item.oneCard.server.id } : {}
  const only = item.oneCard?.where === 'only' ? from : {}
  const request = { kind: 'file' as const, fileId: item.fileId, title: item.title, subtitle: resumeLine(item) || undefined, backdropPath: picture, ...from }
  const here = item.oneCard?.here
  const open = here?.showId ? { label: 'Episodes', route: { name: 'show' as const, id: here.showId } }
    : here?.movieId ? { label: 'More info', route: { name: 'movie' as const, id: here.movieId } }
      : item.showId ? { label: 'Episodes', route: { name: 'show' as const, id: item.showId, episodeId: item.episodeId, ...only } }
        : item.movieId ? { label: 'More info', route: { name: 'movie' as const, id: item.movieId, ...only } } : undefined
  return <>
    <Backdrop url={media.imageUrl(picture, 'w1280')} seed={item.title} first/>
    <section className="home-hero" aria-label="Pick up where you left off">
      <p className="tv-kicker">{['Continue watching', nextUpWord(item)].filter(Boolean).join(' · ')}</p>
      <LeadTitle title={item.title}/>
      {line && <p className="home-hero__line">{line}</p>}
      {item.durationMs > 0 && <div className="home-hero__progress">
        {!next && <span className="tv-bar home-hero__bar" role="img" aria-label={`${Math.round(item.positionMs / 60_000)} of ${Math.round(item.durationMs / 60_000)} minutes watched`}><i style={{ width: `${Math.round(fraction * 100)}%` }}/></span>}
        <b>{next ? timeWords(item) : leftWords(left)}</b><span className="tv-muted">{endsAtWords(now, left)}</span>
      </div>}
      <div className="tv-actions home-hero__actions" data-group="home/hero">
        <Button id={HERO_PLAY} variant="primary" icon="play" autoFocus onPress={() => nav.play({ ...request, startMs: playStart(item) ?? item.positionMs })} onHold={menu}>{playWord(item)}</Button>
        {!next && <Button id={HERO_RESTART} variant="glass" icon="restart" onPress={() => nav.play({ ...request, startMs: 0 })}>From the start</Button>}
        {open && <Button id={HERO_OPEN} variant="glass" onPress={() => nav.push(open.route)}>{open.label}</Button>}
      </div>
    </section>
  </>
}

function Peek({ text, up }: { text: string; up: boolean }) {
  return <div className={`home-peek${up ? ' home-peek--up' : ''}`} aria-label={up ? 'Row before' : 'Next row'}>
    <Icon name="chev-down"/><span>{text}</span>
  </div>
}

/** A row screen: the focused card's picture, kicker, title, facts and overview over the row, and what OK does. */
function RowPage({ row, rows, base, autoFocus }: { row: ScreenRow; rows: readonly ScreenRow[]; base: Omit<RowContext, 'now'>; autoFocus: boolean }) {
  const media = useMediaUrls()
  const { cards, now } = useRowCards(row, base)
  const remembered = useEntry()?.memory.groups[rowGroup(row)]
  const [focused, setFocused] = useState(() => Math.max(0, cards.findIndex((c) => `${rowGroup(row)}/${c.key}` === remembered)))
  const at = Math.min(focused, cards.length - 1)
  const panel = cardPanel(row, cards, at, { channels: base.channels, listings: base.listings, now, typeFirst: base.typeFirst })
  // The pictures either side, so moving along the row doesn't show the tone first.
  useEffect(() => {
    for (const i of [at - 1, at + 1]) {
      const path = cardPicture(row, cards, i)
      const url = path && media.imageUrl(path, 'w1280')
      if (url) new Image().src = url
    }
  }, [row, cards, at, media])
  return <>
    <Backdrop url={panel?.picture ? media.imageUrl(panel.picture, 'w1280') : undefined} seed={panel?.seed ?? row.title}/>
    {panel && <section className="home-panel" aria-live="polite">
      <p className="tv-kicker home-kicker">{panel.kicker}</p>
      <h1 className="home-panel__title">{panel.title}</h1>
      {(panel.facts.length > 0 || panel.score) && <Facts facts={panel.facts} score={panel.score}/>}
      {panel.overview && <p className="home-panel__overview">{panel.overview}</p>}
    </section>}
    <div className="home-page-row" data-autofocus={autoFocus || undefined}>
      <RowView row={row} cards={cards} counter={rowCounter(rows, row)} listings={base.listings} onFocusIndex={setFocused} dimPast/>
    </div>
  </>
}

function cardPicture(row: ScreenRow, cards: readonly RowCard[], index: number): string | undefined {
  if (!cards[index] || cards[index].more) return undefined
  switch (row.style) {
    case 'continue': { const c = row.continue?.[index]; return c?.stillPath ?? c?.backdropPath }
    case 'episode': { const e = row.episodes?.[index]; return e?.stillPath ?? e?.showBackdropPath }
    case 'live': return undefined
    default: return row.items?.[index]?.backdropPath
  }
}

/**
 * More to watch, under the lead: a card from each of Home's rows, each
 * doing what it does in its row. The lead holds still while focus is here.
 * ▼ goes on to the first row's screen; the pointer has a button for it
 * beside the heading, and the row's arrows.
 */
function Strip({ picks, base, down, onDown }: { picks: readonly MoreToWatchCard[]; base: Omit<RowContext, 'now'>; down?: string; onDown(): void }) {
  // The minute clock the lead reads too: a card's "ends 8:24 PM" and Live TV's time left move on with it.
  const now = useNow()
  const cards = useMemo(() => picks.flatMap((p) => stripCard(p, { ...base, now }) ?? []), [picks, base, now])
  const end = platform.pointer && down ? <button type="button" className="home-strip__down tv-pointer-only" aria-label={`Down to the first row: ${down}`} tabIndex={-1}
    onMouseDown={(e) => e.preventDefault()} onClick={onDown}><Icon name="chev-down"/><Tip place="before">Down to the first row</Tip></button> : undefined
  return <div className="home-strip" data-home-row data-home-strip>
    <CardRow id={STRIP} title="More to watch" variant="wide" cards={cards} end={end}/>
  </div>
}

/** The server a card's ids are from, when it is another server's title. */
const serverOf = (card: object) => (card as { oneCard?: OneCardTag }).oneCard?.server.id

/** The last screen: Back to the top focused, Edit rows, and what the library holds in titles. */
function EndPage({ home, rows, onTop }: { home: HomeData; rows: readonly ScreenRow[]; onTop(): void }) {
  const nav = useNav()
  const totals = totalsLine(home)
  return <section className="home-end">
    {rows.length > 0 && <p className="tv-kicker">{endKicker(rows)}</p>}
    <h1 className="home-end__title">That’s everything on Home</h1>
    {totals && <p className="home-end__body">{totals}</p>}
    <div className="tv-actions">
      <Button id={END_TOP} variant="primary" autoFocus onPress={onTop}><Icon name="chev-up"/>Back to the top</Button>
      <Button id={END_EDIT} onPress={() => nav.push({ name: 'settings', group: 'homeRows', rowsScreen: 'home' })}>Edit rows</Button>
    </div>
  </section>
}

/** How long a page takes to slide; a jump of more than one page doesn't slide. */
const PAGE_MS = 320

/**
 * Home one row a screen: ▲ ▼ page, focus moving first
 * and the screen sliding after, so a key pressed during the slide acts on
 * the row arriving. A held key's repeats are swallowed, so they can't skip
 * screens. Only the page showing and the ones either side are drawn, and
 * only the one showing takes focus. The first page is the lead with More to
 * watch under it, one screen: ▼ from the lead goes into the strip and ▼
 * again to the first row's screen. Return from the strip goes to the lead,
 * from a row page to the first page's lead, and from the lead to the
 * shell's Leave WatchMyMedia? (on LG, to webOS).
 */
function HomePager({ home, resume, rows, base, onShown }: { home: HomeData; resume?: ContinueItem; rows: readonly ScreenRow[]; base: Omit<RowContext, 'now'>; onShown?: (rows: readonly ScreenRow[]) => void }) {
  const entry = useEntry()
  const focus = useFocus()
  const root = useRef<HTMLDivElement>(null)
  const lead = resume ?? home.hero
  const live = base.channels.length > 0
  // The strip on screen: while Home's rows are the same, its cards keep their places and a row that answers late
  // adds its card after them. Kept with Home's entry, so coming back from a title finds it as it was.
  const [before, setBefore] = useEntryState<MoreToWatchStrip | undefined>('home-strip', undefined)
  const pages = useMemo(() => homePages(lead, rows, { live, before, serverOf }), [lead, rows, live, before])
  const strip = pages[0]?.kind === 'start' ? pages[0].strip : undefined
  if (strip && !sameStrip(before, strip)) setBefore(strip)
  // The rows drawn, each on a screen of its own: what the counters and the last page count.
  const drawnRows = useMemo(() => pages.flatMap((p) => (p.kind === 'row' ? [p.row] : [])), [pages])
  const [pageKey, setPageKey] = useEntryState<string>('home-page', () => pageOfFocus(pages, entry?.memory.last) ?? pages[0].key)
  const index = Math.max(0, pages.findIndex((p) => p.key === pageKey))
  const [jump, setJump] = useState(false)
  useFocusOnArrival()

  /** Puts focus in More to watch on the first page `pageEl`: on the card it last had, else its first. False without one. */
  const focusStrip = useCallback((pageEl: Element | null | undefined) => {
    const stripEl = pageEl?.querySelector<HTMLElement>('[data-home-strip]')
    const remembered = entry?.memory.groups[STRIP]
    return !!stripEl && (!!(remembered && focus.focusId(remembered, stripEl)) || focus.focusFirst(stripEl))
  }, [entry, focus])

  /**
   * Puts focus on a page: a row's card it last had, else its first, else
   * its first button. On the first page, the strip's card it last had, else
   * its first; the lead's Resume (or Play) when asked for or without a strip.
   */
  const focusPage = useCallback((i: number, toLead = false) => {
    const el = root.current?.querySelector<HTMLElement>(`[data-home-page="${i}"]`)
    if (!el) return
    const page = pages[i]
    if (page.kind === 'start') {
      if (!toLead && focusStrip(el)) return
      if (!focus.focusFirst(el.querySelector('.home-hero'))) focus.focusFirst(el)
      return
    }
    const remembered = page.kind === 'row' ? entry?.memory.groups[rowGroup(page.row)] : undefined
    const row = el.querySelector<HTMLElement>('[data-home-row]')
    if (!(remembered && focus.focusId(remembered, el)) && !(row && focus.focusFirst(row))) focus.focusFirst(el)
  }, [pages, entry, focus, focusStrip])

  const goTo = useCallback((i: number, toLead = false) => {
    if (i < 0 || i >= pages.length) return
    flushSync(() => {
      setJump(Math.abs(i - index) > 1)
      setPageKey(pages[i].key)
    })
    focusPage(i, toLead)
  }, [pages, index, setPageKey, focusPage])

  const inStrip = () => !!(document.activeElement as HTMLElement | null)?.closest('[data-home-strip]')

  useKeys((input) => {
    const active = document.activeElement as HTMLElement | null
    if (scopeName(active) !== 'content') return false
    // ▶ past the hero's last button stays there, rather than dropping into the row below.
    if (input.action === 'right' && active?.closest('.home-hero') && !active.nextElementSibling) return true
    if (input.action !== 'up' && input.action !== 'down') return false
    const pageEl = active?.closest<HTMLElement>('[data-home-page]')
    const at = Number(pageEl?.dataset.homePage ?? index)
    const page = pages[at]
    // The first page's lead and strip are one screen. ▲ from the lead stays: it is the top. ▲ from the strip goes
    // to the lead's button it last had (its group remembers it). ▼ from the lead goes into the strip on the card it
    // last had, else its first (not the card nearest the button); ▼ from the strip, to the first row's screen.
    if (page?.kind === 'start' && input.action === 'up') return !inStrip()
    if (page?.kind === 'start' && !inStrip() && focusStrip(pageEl)) return true
    const next = pageStep(pages.length, at, input.action)
    if (next !== undefined && !input.repeat) goTo(next)
    return true
  })
  useBack(() => {
    if (index > 0) { goTo(0, true); return true }
    if (pages[0].kind !== 'start' || !inStrip()) return false
    focusPage(0, true)
    return true
  })

  useEffect(() => {
    if (!jump) return
    const timer = setTimeout(() => setJump(false), PAGE_MS)
    return () => clearTimeout(timer)
  }, [jump])
  // Another server answering late can change Home's pages (its Continue watching can change what leads):
  // when what had focus went with them, focus goes to the page Home is on, the first page's lead.
  useEffect(() => {
    if (document.activeElement && document.activeElement !== document.body) return
    focusPage(index, true)
  }, [pages, index, focusPage])
  // The rows the page showing holds in their order from now on: another server's late cards join their ends.
  const shown = pages[index]
  const shownRows = useMemo(() => rowsHeldBy(shown), [shown])
  useEffect(() => { onShown?.(shownRows) }, [onShown, shownRows])

  const listings = base.listings
  const drawn = pages.map((page, i) => ({ page, i })).filter(({ i }) => Math.abs(i - index) <= 1)
  return <div className="home" ref={root}>
    <div className={`home__track${jump ? ' home__track--jump' : ''}`} style={{ transform: `translateY(calc(${-index} * 67.5rem))` }}>
      {drawn.map(({ page, i }) => {
        const peek = peekLine(pages, i, listings)
        const next = pages[i + 1]
        return <section key={page.key} className="home__page" data-home-page={i} inert={i !== index} style={{ top: `calc(${i} * 67.5rem)` }}>
          <Page page={page} home={home} resume={resume} rows={drawnRows} base={base} first={i === 0} onTop={() => goTo(0, true)}
            down={next?.kind === 'row' ? headingLine(next.row, listings) : undefined} onDown={() => goTo(i + 1)}/>
          <Peek text={peek.text} up={peek.up}/>
        </section>
      })}
    </div>
  </div>
}

function Page({ page, home, resume, rows, base, first, onTop, down, onDown }: {
  page: HomePage; home: HomeData; resume?: ContinueItem; rows: readonly ScreenRow[]; base: Omit<RowContext, 'now'>; first: boolean; onTop(): void
  /** The next row's name, for the strip's way down. */
  down?: string
  onDown(): void
}) {
  switch (page.kind) {
    case 'start': return <>
      {resume ? <ResumeHero item={resume}/> : home.hero && <PickHero hero={home.hero} rows={rows}/>}
      {page.strip.cards.length > 0 && <Strip picks={page.strip.cards} base={base} down={down} onDown={onDown}/>}
    </>
    case 'row': return <RowPage row={page.row} rows={rows} base={base} autoFocus={first}/>
    case 'end': return <EndPage home={home} rows={rows} onTop={onTop}/>
  }
}

/** Loading: the lead's lines and buttons, More to watch's cards, and who it is waiting for at the foot. Focus waits on the menu meanwhile. */
function HomeSkeleton() {
  const session = useSession()
  return <div className="home home-skeleton" aria-busy="true">
    <div className="home-hero">
      <SkeletonText width="16.25rem"/>
      <Skeleton width="40rem" height="4.5rem"/>
      <Skeleton width="32.5rem" height="2rem" radius="1rem"/>
      <div className="tv-actions home-hero__actions" aria-hidden="true"><Skeleton width="13.125rem" height="var(--button-h)" radius="2.375rem"/><Skeleton width="11.875rem" height="var(--button-h)" radius="2.375rem"/></div>
    </div>
    <div className="home-strip" aria-hidden="true"><SkeletonRow variant="wide" count={5}/></div>
    <p className="home-skeleton__wait" role="status"><span className="tv-spinner tv-spinner--big" aria-hidden="true"/>Getting Home from {session.server.name}…</p>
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
 * Home (route `home`): the server's rows in the person's order
 * (`GET /api/home?arranged=true`), one a screen, with the hero first and
 * Edit rows last; Live TV's row where the person put it. Rows refresh as
 * the server's events invalidate Home.
 */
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
  // merged from it, More to watch and its cards are then worked out again only when a server's Home did.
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
      libraries: refs, channels: live.channels, listings: live.listings, menu, continueMenu, typeFirst,
      seeAll: (target, row) => { const route = seeAllRoute(target, row, refs, typeFirst); return route && { kind: 'open', route } },
      // Every row filled from every server ends with who is still being asked, or who didn't answer.
      tail: (row) => !MERGED_ROWS.has(row.id) ? [] : [
        ...(slow.length ? [{ key: 'wait', variant: row.style === 'poster' ? 'poster' as const : 'wide' as const, title: '', tile: { kind: 'wait' as const, text: stillAskingHome(slow) } }] : []),
        ...failed.map((f) => ({ key: `retry-${f.id}`, variant: row.style === 'poster' ? 'poster' as const : 'wide' as const, title: '', label: notOnHome(f.name),
          tile: { kind: 'retry' as const, text: notOnHome(f.name) }, press: { kind: 'retryServer' as const, id: f.id } })),
      ],
    }
  }, [libs, live.channels, live.listings, menu, continueMenu, typeFirst, slow, failed])
  // Every row the server sent, the empty ones too: a row empty here can be filled from the other servers. The rows
  // this TV draws are picked after the merge (homePages).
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
  // Continue watching keeps its order once Home is up, whatever page shows: its first title is the lead.
  const onShown = useCallback((shown: readonly ScreenRow[]) => {
    const continued = rows.find((r) => r.style === 'continue')
    const add = [...shown, continued].flatMap((r) => {
      if (!r || frozen.has(r.id)) return []
      const order = rowOrder(rows.find((x) => x.id === r.id) ?? r, currentId)
      return order ? [[r.id, order] as const] : []
    })
    if (add.length) setFrozen((was) => new Map([...was, ...add]))
  }, [rows, currentId, frozen])

  const resume = useMemo(() => resumeHero(rows), [rows])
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
    if (homeIsEmpty(home.data, rows, live.channels.length > 0)) return <EmptyHome libraries={libs} liveTV={live.channels.length > 0} onRetry={() => { void home.refetch(); void libraries.refetch() }}/>
    return <CardActions onRetry={retryServer}><HomePager home={home.data} resume={resume?.item} rows={resume?.rows ?? rows} base={base} onShown={onShown}/></CardActions>
  })()
  return <>{body}<Clock/></>
}
