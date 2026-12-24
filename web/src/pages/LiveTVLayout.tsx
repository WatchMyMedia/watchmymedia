import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Outlet, useNavigate, useRouter, useRouterState } from '@tanstack/react-router'
import { liveTVCapabilitiesQuery, liveTVChannelsQuery, serverQuery } from '../api/queries'
import { liveTransport, type LiveSession } from '../api/liveTV'
import { useAuth } from '../authContext'
import { useCast } from '../cast/sender'
import { FullOverlays, LiveNotices, OnNowRows, PinnedOverlays, PinnedRows, SmallOverlays, type FrameMode, type Picture } from '../components/liveTV/LivePicture'
import { LiveVideo, type VideoState } from '../components/liveTV/LiveVideo'
import { LiveGuideContext, LiveSlotContext, setLiveChrome, type LiveGuideLink } from '../components/liveTV/liveChrome'
import { afterPick, arrive, readLastChannels, saveLastChannels, type LiveView } from '../lib/liveChange'
import { RECEIVER_WAIT_MS, liveCastMode, serverCastsLive } from '../lib/liveCast'
import { nowAndNext, showListings } from '../lib/liveGuide'
import { LIVE_QUALITIES, liveEdge, liveQuality, liveViewingPrompt, pauseExpired, saveLiveQuality, savedLiveQuality } from '../lib/liveTV'
import { LiveTVController } from '../lib/liveTVController'
import { heard } from '../lib/play/playerEvents'
import { liveNowPlaying } from '../lib/mediaSession'
import { useMediaSession } from '../components/useMediaSession'
import { parseVolume } from '../lib/liveWords'
import { LiveRemote } from './LiveRemote'

const WATCH = /^\/live-tv\/watch\/([^/]+)\/?$/
const VOLUME_KEY = 'wmm.live.volume'
function storedVolume(): number {
  try {
    return parseVolume(localStorage.getItem(VOLUME_KEY))
  } catch {
    return 1
  }
}
function useMedia(query: string) {
  return useSyncExternalStore((change) => {
    const list = window.matchMedia(query)
    list.addEventListener('change', change)
    return () => list.removeEventListener('change', change)
  }, () => window.matchMedia(query).matches)
}

/** Where the picture lies over the guide's side panel: a track as tall as the panel can travel, and the picture's place in it. */
type Dock = { beside: boolean; top: number; left: number; width: number; height: number; slot: number; sticky?: number }
const sameDock = (a?: Dock, b?: Dock) => a === b || (!!a && !!b && a.beside === b.beside && a.top === b.top && a.left === b.left && a.width === b.width && a.height === b.height && a.slot === b.slot && a.sticky === b.sticky)
const firstVideo: VideoState = { paused: true, behind: false, behindSeconds: 0, bufferedSeconds: 0, muted: false, volume: 1 }

/**
 * Live TV as one place: the guide at /live-tv and the whole picture at
 * /live-tv/watch/<channel> are two views of the same channel, which plays
 * on while either is open and stops when the person leaves Live TV. The
 * picture is one element, moved between the whole window, the guide's side
 * panel (or a corner when the panel sits under the listings) and the top of
 * the page at phone width, so it never restarts.
 *
 * A channel changes only when it is picked. Back and Forward move between
 * the views and never change channel: an address of another channel reached
 * that way is corrected to the channel playing.
 *
 * While this browser casts to a TV that plays Live TV, the picture view is
 * the TV's remote, as Player is for files.
 */
export function LiveTVLayout() {
  const auth = useAuth()
  const admin = !!auth.user?.isAdmin && auth.adminAllowed
  const router = useRouter()
  const navigate = useNavigate()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const match = WATCH.exec(pathname)
  const view: LiveView = match ? 'picture' : 'guide'
  const urlChannel = match ? decodeURIComponent(match[1]) : undefined
  const caps = useQuery(liveTVCapabilitiesQuery)
  const server = useQuery(serverQuery)
  const queryClient = useQueryClient()
  // From API level 42 the server changes channel in one request, keeping the channel left until the new one is read.
  const [controller] = useState(() => new LiveTVController(liveTransport, undefined, { heard, changesInOneCall: () => (queryClient.getQueryData(serverQuery.queryKey)?.apiLevel ?? 0) >= 42 }))
  const state = useSyncExternalStore(controller.subscribe, controller.getSnapshot)
  const listings = showListings(server.data?.apiLevel, caps.data)
  const channels = useQuery({ ...liveTVChannelsQuery, enabled: !!caps.data?.allowed && !!caps.data?.enabled })
  const list = useMemo(() => channels.data?.items ?? [], [channels.data])
  const channelOf = useCallback((id?: string) => (id ? list.find((c) => c.id === id) : undefined), [list])

  // Casting: a connected TV says what it plays in its first state; wait for it a moment before tuning here.
  const cast = useCast()
  const castsLive = serverCastsLive(server.data?.apiLevel, caps.data)
  const connected = cast.status === 'connected'
  const [waitedOut, setWaitedOut] = useState(false)
  const castMode = liveCastMode({ connected, server: castsLive, receiver: cast.receiver, waitedOut })
  useEffect(() => {
    if (castMode !== 'waiting') return
    const timer = window.setTimeout(() => setWaitedOut(true), RECEIVER_WAIT_MS)
    return () => window.clearTimeout(timer)
  }, [castMode])
  const [remote, setRemote] = useState(false)
  // Continue on this browser keeps playing here until this connection ends.
  const [declined, setDeclined] = useState(false)
  if (declined && !connected) setDeclined(false)
  if (castMode === 'remote' && !remote && !declined) setRemote(true)
  const hold = castMode === 'waiting'

  // The channel picked last, and the one before it for Last channel. An
  // address of a channel is the first pick.
  const [first] = useState(() => {
    const stored = readLastChannels()
    return { wanted: urlChannel, kept: urlChannel ? afterPick(stored, urlChannel) : stored }
  })
  const [wanted, setWanted] = useState(first.wanted)
  const [kept, setKept] = useState(first.kept)
  const wantedRef = useRef(first.wanted)
  const keptRef = useRef(first.kept)
  // Last as it was when a change began. The channel being left is still the
  // one watched, so picks during a change count from there: staying puts Last
  // back, and a third channel makes the one being left Last.
  const beganRef = useRef(first.kept)
  useEffect(() => { saveLastChannels(first.kept) }, [first])
  const [notice, setNotice] = useState('')
  const pick = useCallback((id: string) => {
    wantedRef.current = id
    setWanted(id)
    setNotice('')
    if (!controller.getSnapshot().leaving) beganRef.current = keptRef.current
    const next = afterPick(beganRef.current, id)
    if (next === keptRef.current) return
    keptRef.current = next
    saveLastChannels(next)
    setKept(next)
  }, [controller])
  const viewRef = useRef(view)
  useEffect(() => { viewRef.current = view }, [view])

  // History: a link or a pick to a channel's address tunes it; Back or
  // Forward to one shows the channel playing.
  useEffect(() => router.history.subscribe(({ location, action }) => {
    const reached = WATCH.exec(location.pathname)
    if (!reached && location.pathname.replace(/\/$/, '') !== '/live-tv') return
    const next = arrive({ channel: reached ? decodeURIComponent(reached[1]) : undefined, how: action.type, playing: wantedRef.current })
    if (next.tune) pick(next.tune)
    else if (next.address) {
      const channelId = next.address
      const liveFrom = location.state.liveFrom
      queueMicrotask(() => void navigate({ to: '/live-tv/watch/$channelId', params: { channelId }, replace: true, state: { liveFrom } }))
    }
  }), [router, navigate, pick])

  const [quality, setQuality] = useState(savedLiveQuality)
  const selectedQuality = quality === 'auto' && !caps.data?.automatic ? '1080' : quality
  const chooseQuality = useCallback((value: string) => {
    const next = liveQuality(value)
    setQuality(next)
    setNotice('')
    saveLiveQuality(next)
  }, [])

  const wantedChannel = channelOf(wanted)
  const canPlay = !!wanted && !hold && !remote && !!caps.data?.enabled && !!caps.data.allowed && !!caps.data.playback && !!wantedChannel?.available
  useEffect(() => {
    if (canPlay && wanted) void controller.switchTo(wanted, selectedQuality)
    else void controller.stop()
  }, [canPlay, wanted, selectedQuality, controller])

  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    let ticks = 0
    const timer = window.setInterval(() => {
      setNow(Date.now()); ticks++
      if (controller.getSnapshot().phase === 'tuning' || ticks % 10 === 0) void controller.poll(ticks % 10 === 0)
    }, 1000)
    const leave = () => { void controller.stop() }
    const restore = (event: PageTransitionEvent) => { if (event.persisted) window.location.reload() }
    window.addEventListener('pagehide', leave)
    window.addEventListener('pageshow', restore)
    // Leaving Live TV stops the channel.
    return () => { window.clearInterval(timer); window.removeEventListener('pagehide', leave); window.removeEventListener('pageshow', restore); void controller.stop() }
  }, [controller])
  const prompt = liveViewingPrompt(state.lastInput, now)
  useEffect(() => { if (prompt === 'expired' && (state.phase === 'playing' || state.phase === 'tuning')) void controller.stop('inactive') }, [prompt, state.phase, controller])

  // The pictures: the channel being left on top until the new one's first
  // frame, then the new one. Their order never changes, so neither restarts.
  const leaving = state.leaving
  const playingSession = state.phase === 'playing' ? state.session : undefined
  const sessions = [leaving?.session, playingSession].filter((s, i, all): s is LiveSession => !!s && all.findIndex((t) => t?.id === s.id) === i)
  const shownId = leaving ? leaving.session.id : playingSession?.id
  const videos = useRef(new Map<string, HTMLVideoElement>())
  const register = useCallback((id: string, element: HTMLVideoElement | null) => {
    if (element) videos.current.set(id, element)
    else videos.current.delete(id)
  }, [])
  const shownRef = useRef(shownId)
  useEffect(() => { shownRef.current = shownId }, [shownId])
  const shownVideo = useCallback(() => (shownRef.current ? videos.current.get(shownRef.current) : undefined), [])
  const settle = useCallback((id: string) => controller.settleChange(id), [controller])
  const [video, setVideo] = useState<VideoState>(firstVideo)
  const [volume, setVolume] = useState(storedVolume)
  const [muted, setMuted] = useState(false)
  const changeVolume = useCallback((value: number) => {
    setVolume(value)
    try { localStorage.setItem(VOLUME_KEY, String(value)) } catch { /* the level lasts this visit */ }
    if (value > 0) setMuted(false)
  }, [])
  const toggleMute = useCallback(() => setMuted((on) => !on), [])
  const toLive = useCallback((element: HTMLVideoElement) => {
    if (shownRef.current) controller.eventsOf(shownRef.current)?.jumped()
    element.currentTime = liveEdge(element.seekable.start(0), element.seekable.end(element.seekable.length - 1))
  }, [controller])
  const goLive = useCallback(() => {
    const element = shownVideo()
    if (element?.seekable.length) { toLive(element); void element.play().catch(() => setNotice('Press Play to resume.')) }
  }, [shownVideo, toLive])
  const togglePlay = useCallback(() => {
    const element = shownVideo()
    if (!element) return
    if (!element.paused) { element.pause(); return }
    if (element.seekable.length && pauseExpired(element.currentTime, element.seekable.start(0), element.seekable.end(element.seekable.length - 1))) {
      toLive(element)
      setNotice('Your pause passed the buffer. Resuming at live.')
    }
    void element.play().catch(() => setNotice('Playback could not resume. Try the channel again.'))
  }, [shownVideo, toLive])
  const [pip, setPip] = useState(false)
  const togglePip = useCallback(() => {
    const element = shownVideo()
    if (!element) return
    if (document.pictureInPictureElement) void document.exitPictureInPicture().catch(() => undefined)
    else void element.requestPictureInPicture().catch(() => setNotice('Picture in picture isn’t available for this channel.'))
  }, [shownVideo])
  useEffect(() => {
    const element = shownId ? videos.current.get(shownId) : undefined
    if (!element) return
    const enter = () => setPip(true), leave = () => setPip(false)
    element.addEventListener('enterpictureinpicture', enter); element.addEventListener('leavepictureinpicture', leave)
    return () => { element.removeEventListener('enterpictureinpicture', enter); element.removeEventListener('leavepictureinpicture', leave) }
  }, [shownId])

  const frame = useRef<HTMLDivElement>(null)
  const [fullscreen, setFullscreen] = useState(false)
  useEffect(() => {
    const onFull = () => setFullscreen(!!document.fullscreenElement && document.fullscreenElement === frame.current)
    document.addEventListener('fullscreenchange', onFull)
    return () => document.removeEventListener('fullscreenchange', onFull)
  }, [])
  const toggleFullscreen = useCallback(() => {
    if (document.fullscreenElement) void document.exitFullscreen()
    else void frame.current?.requestFullscreen().catch(() => setNotice('Full screen isn’t available in this browser.'))
  }, [])

  // Moving between the views. The Guide button goes Back when the picture
  // was opened from the guide, and Full picture goes Back when the guide
  // was opened from the picture, so the browser's Back agrees with both.
  const goGuide = useCallback(() => {
    if (router.history.location.state.liveFrom === 'guide') router.history.back()
    else void navigate({ to: '/live-tv', state: { liveFrom: 'picture' } })
  }, [router, navigate])
  const fullPicture = useCallback(() => {
    const id = wantedRef.current
    if (!id) return
    if (router.history.location.state.liveFrom === 'picture') router.history.back()
    else void navigate({ to: '/live-tv/watch/$channelId', params: { channelId: id }, state: { liveFrom: 'guide' } })
  }, [router, navigate])
  /**
   * At phone width On now and Guide are two tabs under the picture: a switch
   * adds no history, keeps where Live TV was opened from, and starts at the top.
   */
  const showTab = useCallback((tab: LiveView) => {
    const id = wantedRef.current
    const state = (prev: { liveFrom?: 'guide' | 'picture' }) => ({ liveFrom: prev.liveFrom })
    if (tab === 'guide') void navigate({ to: '/live-tv', replace: true, state }).then(() => window.scrollTo(0, 0))
    else if (id) void navigate({ to: '/live-tv/watch/$channelId', params: { channelId: id }, replace: true, state }).then(() => window.scrollTo(0, 0))
  }, [navigate])
  /** A pick: in the picture view the address follows the channel, keeping where the view was opened from. */
  const choose = useCallback((id: string) => {
    if (viewRef.current === 'picture') void navigate({ to: '/live-tv/watch/$channelId', params: { channelId: id }, replace: true, state: (prev) => ({ liveFrom: prev.liveFrom }) })
    else pick(id)
  }, [navigate, pick])
  const stay = useCallback(() => {
    const back = controller.getSnapshot().leaving?.session.channel.id
    if (back) choose(back)
  }, [controller, choose])
  const retry = useCallback(() => {
    setNotice('')
    if (wantedRef.current) void controller.switchTo(wantedRef.current, selectedQuality)
  }, [controller, selectedQuality])
  const dismiss = useCallback(() => {
    wantedRef.current = undefined
    setWanted(undefined)
  }, [])
  const leave = useCallback(() => {
    dismiss()
    if (viewRef.current === 'picture') goGuide()
  }, [dismiss, goGuide])

  // Where the picture goes.
  const wide = useMedia('(min-width: 640px)')
  const present = !!wanted && !remote && (state.phase !== 'idle' || !!leaving)
  const root = useRef<HTMLDivElement>(null)
  const slotRef = useRef<HTMLElement | null>(null)
  const [slotElement, setSlotElement] = useState<HTMLElement | null>(null)
  const slot = useCallback((element: HTMLElement | null) => { slotRef.current = element; setSlotElement(element) }, [])
  const [measured, setDock] = useState<Dock | undefined>()
  const dock = slotElement ? measured : undefined
  const mode: FrameMode = view === 'picture' ? (remote ? 'hidden' : wide || fullscreen ? 'full' : 'pinned')
    : !present ? 'hidden' : fullscreen ? 'full' : !wide ? 'pinned' : dock?.beside ? 'docked' : 'corner'
  /**
   * Follows the guide's side panel without moving the picture into it: the
   * panel's top stays still and its inner part sticks under the bar, so the
   * picture lies in a track as tall as the inner part can travel, and sticks
   * the same distance from the top.
   */
  const measure = useCallback(() => {
    const place = slotRef.current, area = root.current
    const inner = place?.parentElement, aside = inner?.parentElement, row = aside?.parentElement
    let next: Dock | undefined
    if (place && area && inner && aside && row) {
      const r = area.getBoundingClientRect(), a = aside.getBoundingClientRect(), w = row.getBoundingClientRect(), i = inner.getBoundingClientRect(), s = place.getBoundingClientRect()
      const offset = s.top - i.top
      const style = getComputedStyle(inner)
      next = {
        beside: a.top - w.top < 2,
        top: Math.round(a.top - r.top + offset),
        left: Math.round(s.left - r.left),
        width: Math.round(s.width),
        slot: Math.round(s.height),
        height: Math.round(s.height + aside.offsetHeight - inner.offsetHeight),
        sticky: style.position === 'sticky' ? Math.round((Number.parseFloat(style.top) || 0) + offset) : undefined,
      }
    }
    setDock((previous) => (sameDock(previous, next) ? previous : next))
  }, [])
  useEffect(() => {
    if (!slotElement) return
    const observer = new ResizeObserver(() => measure())
    const inner = slotElement.parentElement, aside = inner?.parentElement
    for (const element of [root.current, aside, inner, slotElement]) if (element) observer.observe(element)
    window.addEventListener('resize', measure)
    return () => { observer.disconnect(); window.removeEventListener('resize', measure) }
  }, [slotElement, measure])

  // The app's bars give way to the whole picture, and the top one to the pinned picture.
  useLayoutEffect(() => { setLiveChrome(mode === 'full' ? { top: false, foot: false } : mode === 'pinned' ? { top: false, foot: true } : undefined) }, [mode])
  useLayoutEffect(() => () => setLiveChrome(undefined), [])
  const wrapper = useRef<HTMLDivElement>(null)
  const [pinnedHeight, setPinnedHeight] = useState(0)
  useEffect(() => {
    const element = wrapper.current
    if (mode !== 'pinned' || !element) return
    const observer = new ResizeObserver(() => setPinnedHeight(element.offsetHeight))
    observer.observe(element)
    return () => observer.disconnect()
  }, [mode])
  // In the guide, Escape goes back to the whole picture.
  useEffect(() => {
    if (mode !== 'docked' && mode !== 'corner') return
    const key = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return
      const target = event.target
      if (target instanceof HTMLElement && (target.matches('input, select, textarea') || target.isContentEditable || target.closest('[role="dialog"], [role="menu"], [role="listbox"]'))) return
      fullPicture()
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  }, [mode, fullPicture])

  const watching = present ? channelOf(state.channel ?? wanted) : undefined
  const minute = Math.floor(now / 60_000)
  const programme = useMemo(() => (listings && watching ? nowAndNext(watching, minute * 60_000).now : undefined), [listings, watching, minute])
  const link = useMemo<LiveGuideLink>(() => ({ watching, programme, docked: mode === 'docked', pinned: mode === 'pinned', moved: measure, fullPicture }), [watching, programme, mode, measure, fullPicture])

  // The system's media controls name the channel on screen (the one being
  // left, during a change) and play and pause it through the picture's own
  // control. While the picture ignores its keys (Still watching? asked, a
  // change that failed) a press only counts as someone there. The picture
  // can't be sought and a channel changes only when one is picked, so the
  // system gets no position, seeking or previous and next. Casting shows the
  // remote, which leaves them empty.
  const failed = state.phase === 'error' || state.phase === 'ended'
  const onScreenSession = leaving?.session ?? playingSession
  const onScreen = channelOf(onScreenSession?.channel.id) ?? onScreenSession?.channel
  const onScreenNow = listings && onScreen ? nowAndNext(onScreen, minute * 60_000).now : undefined
  const pipOffered = typeof document !== 'undefined' && document.pictureInPictureEnabled
  const held = prompt === 'ask' || (failed && !!leaving)
  useMediaSession({
    on: !remote && !!onScreen,
    nowPlaying: onScreen ? liveNowPlaying(onScreen, onScreenNow) : undefined,
    playing: !video.paused,
    handlers: {
      play: () => { controller.noteInput(); if (!held && video.paused) togglePlay() },
      pause: () => { controller.noteInput(); if (!held && !video.paused) togglePlay() },
      // Chrome calls this when the tab is left while the channel plays, to open picture in picture by itself.
      ...(pipOffered ? { enterpictureinpicture: () => { if (!pip) togglePip() } } : {}),
    },
  })

  const session = state.session
  const pauseSeconds = session?.paused ? Math.max(0, session.pauseRemainingSeconds - Math.max(0, Math.floor((now - new Date(session.lastSeenAt).getTime()) / 1000))) : 300
  const blocked = !!caps.data && (!caps.data.enabled || !caps.data.allowed || !caps.data.playback)
  const missing = !!wanted && !!channels.data && (!wantedChannel || !wantedChannel.available)
  const changing = !!leaving && (state.phase === 'tuning' || state.phase === 'playing')
  const last = kept.last && kept.last !== state.channel ? channelOf(kept.last) : undefined
  const pic: Picture = {
    controller, state, mode, view, now, listings, channels: list,
    channel: channelOf(state.channel ?? wanted),
    onScreen: leaving?.session.channel ?? playingSession?.channel,
    last: last?.available ? last : undefined,
    leaving, changing,
    failedChange: failed && !!leaving,
    ended: failed && !leaving,
    playing: state.phase === 'playing',
    video, volume, muted,
    quality: selectedQuality,
    qualities: LIVE_QUALITIES.filter((value) => value !== 'auto' || caps.data?.automatic),
    notice, castOffered: castsLive, notLive: castMode === 'notLive', hold, fullscreen, pip,
    pipOffered,
    prompt,
    queryError: caps.error || channels.error,
    unavailable: blocked || missing,
    admin, pauseSeconds, pauseLimitSeconds: caps.data?.pauseSeconds,
    choose, retry, stay, dismiss, leave, goGuide, fullPicture, showTab, togglePlay, goLive, toggleMute, changeVolume, toggleFullscreen, togglePip, chooseQuality, setNotice,
    refetch: () => { void caps.refetch(); void channels.refetch() },
  }

  const place: Record<FrameMode, string> = {
    full: 'fixed inset-0 z-50 bg-black',
    docked: 'pointer-events-none absolute z-[5]',
    corner: 'fixed bottom-4 right-4 z-30 w-80 max-w-[calc(100vw-2rem)]',
    pinned: 'fixed inset-x-0 top-0 z-30 border-b border-line-2 bg-ground text-neutral-100 shadow-[0_10px_18px_rgba(0,0,0,.45)]',
    hidden: 'hidden',
  }
  const shape: Record<FrameMode, string> = {
    full: 'relative h-dvh min-h-100 w-full',
    docked: `group pointer-events-auto rounded-t-[11px] ${dock?.sticky !== undefined ? 'sticky' : 'relative'}`,
    corner: 'group relative aspect-video rounded-xl shadow-2xl ring-1 ring-white/15',
    pinned: 'relative aspect-video w-full',
    hidden: 'relative',
  }
  return <LiveGuideContext.Provider value={link}><LiveSlotContext.Provider value={slot}>
    <div ref={root} className="relative">
      {mode === 'pinned' && <div aria-hidden="true" style={{ height: pinnedHeight }} />}
      <Outlet />
      {mode === 'pinned' && view === 'picture' && <section aria-label="On now" className="-mx-4 sm:mx-0"><OnNowRows pic={pic} onPick={choose} /></section>}
      <div ref={wrapper} className={place[mode]} style={mode === 'docked' && dock ? { top: dock.top, left: dock.left, width: dock.width, height: dock.height } : undefined}>
        <div ref={frame} onPointerDown={controller.noteInput} onKeyDown={controller.noteInput} style={mode === 'docked' && dock ? { top: dock.sticky, height: dock.slot } : undefined}
          className={`${shape[mode]} overflow-hidden bg-black text-white`}>
          {sessions.map((s) => <LiveVideo key={s.id} session={s} controller={controller} shown={s.id === shownId} volume={volume} muted={muted} onState={setVideo} onPlaying={settle} register={register} />)}
          {mode === 'full' && <FullOverlays pic={pic} />}
          {(mode === 'docked' || mode === 'corner') && <SmallOverlays pic={pic} />}
          {mode === 'pinned' && <PinnedOverlays pic={pic} />}
          {mode !== 'hidden' && <LiveNotices pic={pic} contained={mode === 'full'} />}
        </div>
        {mode === 'pinned' && <PinnedRows pic={pic} />}
      </div>
      {remote && view === 'picture' && <LiveRemote channelId={urlChannel ?? ''} controller={controller} onLocal={() => { setDeclined(true); setRemote(false) }} />}
    </div>
  </LiveSlotContext.Provider></LiveGuideContext.Provider>
}
