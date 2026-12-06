import { createContext, useContext, useEffect, useEffectEvent, useMemo, useSyncExternalStore, type RefObject } from 'react'
import type { Input } from './input'
import { HOLD_EVENT } from './input'
import type { Layer } from './router'
import type { KeyInput } from './keys'
import type { Entry } from './nav'
import type { PlayRequest, Route } from './routes'
import type { ActiveSession } from '../session/active'
import type { MediaUrls } from '../session/media'
import type { AppSession, StartState } from '../session/session'
import type { Player } from '../player'
import { from34, from40, from41 } from '../session/features'
import { currentSource, peerSource, peersOf, type Source } from '../session/peerRegistry'
import type { PeerServer } from '../session/peers'

// The contexts the app provides and the hooks screens use. Screens never
// reach for the DOM's keys or the stack themselves.

export const InputContext = createContext<Input | null>(null)
export const AppContext = createContext<AppSession | null>(null)
export const SessionContext = createContext<ActiveSession | null>(null)
/** The app's one player (player/README.md); none where the TV's AVPlay is missing, as in a desktop browser opening the TV build. */
export const PlayerContext = createContext<Player | undefined>(undefined)
export const NavContext = createContext<Nav | null>(null)
export const EntryContext = createContext<Entry<Route> | null>(null)
/** Which layer a component's keys belong to: Dialog and SidePanel set 'modal' for what they hold. */
export const LayerContext = createContext<Layer>('screen')
/**
 * The server a page's title comes from (a title opened in place from
 * another server): its pictures, cast, related titles and plays are that
 * server's. None on the rest of the app, which is the current server's.
 */
export const SourceContext = createContext<Source | null>(null)

/** Moving between screens. */
export type Nav = {
  /** Opens a page on top of this screen (a movie, a list, Requests). */
  push(route: Route): void
  /** Swaps this screen for another, keeping its place in the stack. */
  replace(route: Route): void
  /** A rail section: Home, TV Shows, Movies, Live TV, Search, Settings. */
  openSection(route: Route): void
  /** As Return does: the screen below, or the leave dialog at Home. */
  back(): void
  /** Starts playback: opens the player route (the player engine draws it). */
  play(request: PlayRequest): void
  /** Opens the Servers panel, as the menu's account row does (Choose another server). */
  servers(): void
}

function need<T>(value: T | null, name: string): T {
  if (!value) throw new Error(`${name} is used outside its provider`)
  return value
}

export function useInput(): Input { return need(useContext(InputContext), 'useInput') }
export function useFocus() { return useInput().focus }
export function useApp(): AppSession { return need(useContext(AppContext), 'useApp') }
export function useNav(): Nav { return need(useContext(NavContext), 'useNav') }

/** The app session as it changes: the screen it is on, a switch under way. Screens that list `app.store`'s servers read it to redraw with them. */
export function useAppState(): StartState {
  const app = useApp()
  return useSyncExternalStore(app.subscribe, app.snapshot)
}

/** The app's one Player, which FilePlayback and LivePlayback share; undefined where nothing can play. */
export function usePlayer(): Player | undefined { return useContext(PlayerContext) }

/** The signed-in session: its server, account, query client and media addresses. */
export function useSession(): ActiveSession { return need(useContext(SessionContext), 'useSession') }

/** Whether the current server answers API level 34's features (`session/features.ts`); below it the screens ask it nothing new. */
export function useLevel34(): boolean { return from34(useSession().server.apiLevel) }

/** Whether the current server offers the next episode of each show in Continue watching (API level 40), asked for with `nextUp`. */
export function useNextUp(): boolean { return from40(useSession().server.apiLevel) }

/** Whether the current server keeps a format for each row of titles and sends Home's titles type first (API level 41). */
export function useRowFormats(): boolean { return from41(useSession().server.apiLevel) }

/**
 * The other servers this TV is signed in to and can use, in Servers' order,
 * kept for the session (`session/peerRegistry.ts`): each asked through its
 * own client, which checks which server it is before its sign-in goes out.
 * Redrawn as Servers' list changes.
 */
export function usePeers(): PeerServer[] {
  const app = useApp()
  const session = useSession()
  const state = useAppState()
  const store = app.store.list()
  // eslint-disable-next-line react-hooks/exhaustive-deps
  return useMemo(() => peersOf(app, session).list(), [app, session, state, store])
}

/**
 * Where a page's title comes from: the current server, or another one by
 * its id (a title opened in place). 'gone' when that server is no longer
 * on this TV or signed in here.
 */
export function useSource(serverId: string | undefined): Source | 'gone' {
  const session = useSession()
  const peers = usePeers()
  return useMemo(() => {
    if (!serverId || serverId === session.server.id) return currentSource(session)
    const peer = peers.find((p) => p.id === serverId)
    return peer ? peerSource(peer) : 'gone'
  }, [serverId, session, peers])
}

/** The screen's own entry in the stack: its key and the FocusMemory it keeps while under others. */
export function useEntry(): Entry<Route> | null { return useContext(EntryContext) }

/** The child a focus group remembers on this screen (a row's card), for drawing around it on the way back. */
export function useGroupMemory(group: string): string | undefined {
  return useEntry()?.memory.groups[group]
}

/**
 * Image and media addresses for the signed-in server, redrawn when a media
 * token arrives: `imageUrl('/abc.jpg', 'w342')`, `mediaUrl('/api/live-tv/art/7')`.
 * Inside a page from another server (SourceContext), that server's, with
 * its own media token.
 */
export function useMediaUrls() {
  const session = useSession()
  const peer = useContext(SourceContext)?.peer
  const tokens = peer?.tokens ?? session.tokens
  useSyncExternalStore(tokens.subscribe, tokens.snapshot)
  useEffect(() => { peer?.showMedia() }, [peer])
  return peer ? peer.media : session.media
}

/**
 * Image addresses for a card from any server this TV is signed in to: the
 * current server's, or another's (`serverId`) with its own media token,
 * redrawn as tokens arrive. For Home and the libraries, whose cards come
 * from every server.
 */
export function useMediaFor(): (serverId?: string) => MediaUrls {
  const session = useSession()
  const peers = usePeers()
  const subscribe = useMemo(() => (listener: () => void) => {
    const offs = [session.tokens.subscribe(listener), ...peers.map((p) => p.tokens.subscribe(listener))]
    return () => offs.forEach((off) => off())
  }, [session, peers])
  const version = useMemo(() => () => peers.reduce((n, p) => n + p.tokens.snapshot(), session.tokens.snapshot()), [session, peers])
  // A new token redraws the caller; the addresses are read from each server's tokens as they are drawn.
  useSyncExternalStore(subscribe, version)
  return useMemo(() => (serverId?: string) => {
    const peer = serverId && serverId !== session.server.id ? peers.find((p) => p.id === serverId) : undefined
    if (!peer) return session.media
    peer.showMedia()
    return peer.media
  }, [session, peers])
}

/** The page's source, when the page set one: the server its title is on. */
export function usePageSource(): Source | null { return useContext(SourceContext) }

/**
 * A route opened from a page whose title is on another server: a movie,
 * show or person there opens in place from the same server. Anything else,
 * and everything from the current server, is unchanged.
 */
export function routeOn(route: Route, source: Source | null | undefined): Route {
  if (!source?.peer) return route
  return route.name === 'movie' || route.name === 'show' || route.name === 'person' ? { ...route, server: source.id } : route
}

/** A play from a page whose title is on another server: from that server, without switching the app. */
export function playOn(request: PlayRequest, source: Source | null | undefined): PlayRequest {
  return source?.peer && request.kind === 'file' ? { ...request, server: source.id } : request
}

/**
 * Takes remote keys while mounted (and `enabled`): return true to keep a
 * key from going further. Keys go modal → overlay → screen → the app
 * (Return walks back the stack) → moving focus; the layer comes from
 * where the component is (inside a Dialog it is 'modal').
 */
export function useKeys(handler: (input: KeyInput) => boolean | void, enabled = true, layer?: Layer) {
  const input = useInput()
  const contextLayer = useContext(LayerContext)
  const onKey = useEffectEvent(handler)
  const at = layer ?? contextLayer
  useEffect(() => {
    if (!enabled) return
    return input.router.add(at, (i) => onKey(i))
  }, [input, at, enabled])
}

/** Takes Return while mounted: return false to let it go on (to the stack below). */
export function useBack(handler: () => boolean | void, enabled = true, layer?: Layer) {
  useKeys((i) => i.action === 'back' ? handler() !== false : false, enabled, layer)
}

/** Calls `handler` when OK is held on `ref`'s element (or anything inside it). */
export function useHold(ref: RefObject<HTMLElement | null>, handler: (() => void) | undefined) {
  const onHold = useEffectEvent(() => handler?.())
  const has = !!handler
  useEffect(() => {
    const el = ref.current
    if (!el || !has) return
    const listener = (e: Event) => { e.stopPropagation(); onHold() }
    el.addEventListener(HOLD_EVENT, listener)
    return () => el.removeEventListener(HOLD_EVENT, listener)
  }, [ref, has])
}
