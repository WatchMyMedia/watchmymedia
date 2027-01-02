import { lazy, Suspense, useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { liveTVGuideQuery } from '../../api/queries'
import { cancelRecording } from '../../api/recordings'
import type { LiveChannel, LiveQuality, LiveSession } from '../../api/liveTV'
import { changeFailure, goToChannel, onNowLine, onNowOrder, pictureKey, type LiveView } from '../../lib/liveChange'
import { duration, episodeLine, FETCH_HOURS, fetchBlock, nowAndNext, progress, shortDayTime, timeOfDay, timeRange } from '../../lib/liveGuide'
import { markLook, recordingMarkWords, takeoverWords } from '../../lib/liveRecordings'
import { filterLiveChannels, liveFailure, nextLiveChannel } from '../../lib/liveTV'
import type { LiveLeaving, LiveState, LiveTVController } from '../../lib/liveTVController'
import { behindWords, liveModeWords, livePlaybackWords } from '../../lib/liveWords'
import { AbovePage } from '../AbovePage'
import { CastButton } from '../Cast'
import { Icon, IconButton, Tip } from '../Icon'
import { ReadArea } from '../ReadArea'
import { LiveMark, NewMark, RecordingDot } from '../Marks'
import { ChannelName } from './LiveGuide'
import { RecordControls } from './LiveRecordings'
import type { VideoState } from './LiveVideo'
import { useRecordingMutation } from './useRecordings'

// Who holds the tuners, for an admin when every one is busy: Activity's own rows, loaded only then.
const LiveActivity = lazy(() => import('./LiveActivity').then((m) => ({ default: m.LiveActivity })))

/** Where the one picture is drawn: the whole window, over the guide's side panel, in a corner, or pinned above the guide at phone width. */
export type FrameMode = 'full' | 'docked' | 'corner' | 'pinned' | 'hidden'

/** What the picture's controls show and do, from the Live TV layout that owns the channel. */
export type Picture = {
  controller: LiveTVController
  state: LiveState
  mode: FrameMode
  view: LiveView
  now: number
  listings: boolean
  channels: LiveChannel[]
  /** The channel picked: tuning, playing, or the one a change failed to reach. */
  channel?: LiveChannel
  /** The channel whose picture shows: the one being left while a change runs. */
  onScreen?: LiveSession['channel']
  last?: LiveChannel
  leaving?: LiveLeaving
  changing: boolean
  failedChange: boolean
  ended: boolean
  playing: boolean
  video: VideoState
  volume: number
  muted: boolean
  quality: LiveQuality
  qualities: LiveQuality[]
  notice: string
  castOffered: boolean
  notLive: boolean
  hold: boolean
  fullscreen: boolean
  pip: boolean
  pipOffered: boolean
  prompt: 'none' | 'ask' | 'expired'
  queryError?: Error | null
  unavailable: boolean
  admin: boolean
  pauseSeconds: number
  pauseLimitSeconds?: number
  choose: (id: string) => void
  retry: () => void
  stay: () => void
  dismiss: () => void
  leave: () => void
  goGuide: () => void
  /** At phone width: On now or Guide under the picture, as tabs. */
  showTab: (view: LiveView) => void
  fullPicture: () => void
  togglePlay: () => void
  goLive: () => void
  toggleMute: () => void
  changeVolume: (value: number) => void
  toggleFullscreen: () => void
  togglePip: () => void
  chooseQuality: (value: string) => void
  setNotice: (notice: string) => void
  refetch: () => void
}

const control = 'btn btn-clear min-h-11 text-white disabled:opacity-40'
// A round button on the picture.
const round = 'inline-grid size-11 shrink-0 place-items-center rounded-full text-neutral-100 hover:bg-white/15 disabled:opacity-40 md:size-12'
// A small button on the picture in the guide's panel.
const small = 'inline-flex h-8 min-w-8 shrink-0 items-center justify-center gap-1.5 rounded-[7px] border border-white/20 bg-ground/60 px-2 text-[12.5px] font-semibold text-neutral-100 hover:bg-ground/85 disabled:opacity-40'
const kbd = 'inline-grid min-w-[22px] place-items-center rounded-[5px] border border-white/25 px-1.5 text-[11px] font-bold leading-5 text-neutral-100'
const spinner = 'inline-block size-3.5 shrink-0 animate-spin rounded-full border-2 border-white/30 border-t-accent motion-reduce:animate-none'

const name = (c?: Pick<LiveChannel, 'number' | 'name'>) => (c ? `${c.number} ${c.name}` : '')
const qualityLabel = (value: string, session?: LiveSession, actual?: string) => (value === 'auto' ? (session?.automatic && actual ? `Auto · ${actual}` : 'Automatic') : `Up to ${value}p`)
function actualQuality(session: LiveSession | undefined, video: VideoState) {
  const adaptive = session?.directive ? session.directive.adaptive : session?.adaptive
  if (adaptive) return video.height ? `${video.height}p` : 'Starting'
  if (!session?.automatic) return undefined
  return session.actualQuality === 'original' ? 'Original' : session.actualQuality ? `${session.actualQuality}p` : 'Starting'
}
function nowOn(pic: Picture, channel?: LiveChannel) {
  return pic.listings && channel ? nowAndNext(channel, pic.now) : { now: undefined, next: undefined }
}

/** The picture over the whole window: the channel and what is on, the controls, On now at the left and About at the right. */
export function FullOverlays({ pic }: { pic: Picture }) {
  const [panel, setPanel] = useState<{ kind: 'onNow'; focus?: string } | { kind: 'info' } | undefined>()
  const [goTo, setGoTo] = useState<string | undefined>()
  const onNowButton = useRef<HTMLButtonElement>(null)
  const infoButton = useRef<HTMLButtonElement>(null)
  const ordered = useMemo(() => onNowOrder(pic.channels), [pic.channels])
  const onNowOpen = panel?.kind === 'onNow'
  const info = panel?.kind === 'info'
  const { now: onNow, next: upNext } = nowOn(pic, pic.channel)
  const session = pic.state.session
  const actual = actualQuality(session, pic.video)
  const behind = pic.playing && (pic.video.behind || pic.video.paused) ? behindWords(pic.video.behindSeconds) : undefined
  const keeps = pic.onScreen?.number

  function openOnNow(which: 'here' | 'before' | 'after') {
    const here = pic.state.channel ?? ''
    const focus = which === 'here' ? here : nextLiveChannel(ordered, here, which === 'before' ? -1 : 1)?.id ?? here
    setPanel({ kind: 'onNow', focus })
  }
  function closePanel() {
    const button = panel?.kind === 'info' ? infoButton : onNowButton
    setPanel(undefined)
    button.current?.focus()
  }
  function pickFromList(id: string) {
    setPanel(undefined)
    pic.choose(id)
  }
  // Keys over the picture. Escape closes one layer at a time, or stays on
  // the channel being left; it never leaves Live TV.
  useEffect(() => {
    const key = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey) return
      if (event.key === 'Escape') {
        if (goTo !== undefined) setGoTo(undefined)
        else if (pic.failedChange && pic.leaving) pic.stay()
        else if (panel) closePanel()
        else if (pic.changing) pic.stay()
        else return
        event.preventDefault()
        return
      }
      const target = event.target
      if (target instanceof HTMLElement && (target.matches('input, select, textarea') || target.isContentEditable)) return
      if (target instanceof HTMLElement && target.closest('[data-live-list]') && ['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return
      if (pic.failedChange || pic.prompt === 'ask') return
      const action = pictureKey(event.key)
      if (!action) return
      if (action === 'play' && target instanceof HTMLElement && target.closest('button, a')) return
      pic.controller.noteInput()
      event.preventDefault()
      switch (action) {
        case 'onNow': openOnNow('here'); break
        case 'before': openOnNow('before'); break
        case 'after': openOnNow('after'); break
        case 'guide': pic.goGuide(); break
        case 'last': if (pic.last) pic.choose(pic.last.id); break
        case 'digit': setPanel(undefined); setGoTo(event.key); break
        case 'mute': pic.toggleMute(); break
        case 'full': pic.toggleFullscreen(); break
        case 'info': setPanel((open) => (open?.kind === 'info' ? undefined : { kind: 'info' })); break
        case 'play': pic.togglePlay(); break
      }
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  })

  const left = onNowOpen ? 'md:left-[420px]' : ''
  const right = info ? 'md:right-[400px]' : ''
  const steady = (pic.playing || pic.state.phase === 'tuning') && !pic.changing && !pic.failedChange
  const failure = pic.failedChange ? changeFailure(pic.state.error, pic.channel?.number ?? 'this channel') : liveFailure(pic.state.error)
  return <>
    {pic.changing && <span aria-hidden="true" className="pointer-events-none absolute inset-0 z-[2] bg-black/55" />}

    {/* The top: back to the guide, the channel and what is on, Record, Cast and More. */}
    <header className={`absolute inset-x-0 top-0 z-20 flex items-center gap-2.5 bg-gradient-to-b from-black/75 to-transparent px-3 pb-11 pt-3 md:gap-3.5 md:px-7 md:pt-5 ${left} ${right}`}>
      <button type="button" onClick={pic.goGuide} aria-keyshortcuts="G" aria-label={keeps ? `Guide. ${keeps} keeps playing` : 'Guide'} className="tip-host btn btn-ghost min-h-11 shrink-0 pl-1.5 pr-3 text-neutral-100"><Icon name="chev-left" size={20} /><span className="hidden sm:inline">Guide</span><Tip place="below-start" className="sm:hidden">Guide</Tip></button>
      {pic.channel && <span className="inline-flex min-h-9 shrink-0 items-center gap-2 rounded-[9px] bg-ground/60 py-1 pl-1.5 pr-3 ring-1 ring-inset ring-white/15"><ChannelName channel={pic.channel} /></span>}
      <div className="flex min-w-0 flex-col leading-tight">
        <h1 className="truncate text-base font-[650] md:text-xl">{onNow?.title ?? pic.channel?.name ?? 'Live TV'}</h1>
        {onNow && episodeLine(onNow) && <span className="truncate text-[13.5px] text-neutral-300">{episodeLine(onNow)}</span>}
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-1.5">
        {onNow && pic.playing && !pic.changing && <span className="hidden flex-wrap items-center gap-1.5 md:flex [&_.btn]:border-white/15 [&_.btn]:bg-ground/55 [&_[role=status]]:text-[13px]"><RecordControls programme={onNow} now={pic.now} /></span>}
        {pic.castOffered && <CastButton variant="player" notLive={pic.notLive} />}
        <IconButton ref={infoButton} className={round} aria-expanded={info} aria-controls="live-info" aria-keyshortcuts="I" label="More: about this program and stream details" tip="below-end" icon="more" size={22} onClick={() => setPanel((open) => (open?.kind === 'info' ? undefined : { kind: 'info' }))} />
      </div>
    </header>

    {/* The middle: errors, the first tune, a change that failed, and the end of a play. */}
    <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center p-4">
      {pic.queryError ? <div role="alert" className="pointer-events-auto max-w-md space-y-4 rounded-xl border border-line-2 bg-surface p-6 text-center"><h2 className="text-xl font-semibold">Unable to load this channel</h2><p className="text-sm text-neutral-300">{pic.queryError.message}</p><button type="button" className={control} onClick={pic.refetch}>Try again</button></div>
        : pic.unavailable ? <div className="pointer-events-auto max-w-md space-y-4 rounded-xl border border-line-2 bg-surface p-6 text-center"><h2 className="text-xl font-semibold">This channel is not available</h2><p className="text-sm text-neutral-300">Return to Live TV to see the channels you can watch.</p><button type="button" onClick={pic.goGuide} className={`${control} w-full`}>Back to the guide</button></div>
          : pic.failedChange && pic.leaving ? <FailedChange pic={pic} title={failure.title} detail={failure.detail} onNow={() => openOnNow('here')} />
            : pic.ended ? <section role="status" className="pointer-events-auto max-h-full w-full max-w-xl overflow-y-auto rounded-xl border border-line-2 bg-surface p-6"><h2 className="text-xl font-semibold">{failure.title}</h2><p className="mt-2 text-sm leading-relaxed text-neutral-300">{failure.detail}</p><div className="mt-5 flex flex-wrap gap-3"><button type="button" onClick={pic.retry} className="btn btn-primary min-h-11">{pic.state.error === 'pause_expired' || pic.state.error === 'inactive' ? 'Resume live' : 'Try again'}</button>{pic.state.error === 'recording' && session?.takeoverRecordingId && <Link to="/live-tv/recordings/$recordingId/watch" params={{ recordingId: session.takeoverRecordingId }} search={{ title: session.takeoverTitle, back: '/live-tv' }} className="btn min-h-11">Watch it from the start</Link>}<button type="button" onClick={pic.goGuide} className="btn min-h-11">Back to the guide</button></div>{pic.admin && pic.state.error === 'tuners_busy' && <div className="mt-5 border-t border-line pt-4"><Suspense fallback={null}><LiveActivity canStop /></Suspense><Link to="/activity" className="mt-3 inline-flex min-h-11 items-center text-sm underline">Open Activity</Link></div>}</section>
              : !pic.playing && !pic.leaving ? <div role="status" className="text-center"><span aria-hidden="true" className="mb-4 inline-block h-8 w-8 animate-spin rounded-full border-2 border-white/20 border-t-accent motion-reduce:animate-none" /><p className="text-lg font-medium">Tuning {pic.channel?.number || 'channel'}…</p><p className="mt-2 text-sm text-neutral-400">{pic.hold ? 'Checking what the TV can play' : 'Starting the live broadcast'}</p></div> : null}
    </div>

    {/* The keys, for a keyboard: one strip, out of the way of the picture. */}
    {steady && !panel && pic.playing && <p role="note" aria-label="Keys" className="absolute bottom-[184px] left-12 z-[15] hidden items-center gap-[18px] whitespace-nowrap rounded-[10px] border border-white/15 bg-ground/80 px-3.5 py-2 text-[12.5px] text-neutral-300 lg:flex">
      {pic.last && <span className="inline-flex items-center gap-1.5"><span className={kbd}>L</span>Last channel</span>}
      <span className="inline-flex items-center gap-1.5"><span className={kbd} aria-hidden="true">O</span><span className={kbd} aria-hidden="true"><Icon name="arrow-up" size={12} /></span><span className={kbd} aria-hidden="true"><Icon name="arrow-down" size={12} /></span><span className="sr-only">O, Up, Down, Page Up or Page Down:</span>On now</span>
      <span className="inline-flex items-center gap-1.5"><span className={kbd}>G</span>Guide</span>
      <span className="inline-flex items-center gap-1.5"><span className={kbd}>0–9</span>Go to channel</span>
      <span className="inline-flex items-center gap-1.5"><span className={kbd}>Esc</span>Close</span>
    </p>}

    {/* The foot: now and next, or the channel being changed to; then the controls. */}
    {(pic.playing || pic.state.phase === 'tuning' || pic.changing) && !pic.failedChange && <div className={`absolute inset-x-0 bottom-0 z-20 bg-gradient-to-t from-black/90 to-transparent px-3 pb-4 pt-16 md:px-12 md:pb-5 ${left} ${right} ${panel ? 'max-md:hidden' : ''}`}>
      {pic.changing && pic.leaving ? <ChangeBanner pic={pic} /> : <div className="flex items-end gap-8">
        <section aria-label="On now" className="flex min-w-0 max-w-[620px] flex-1 flex-col gap-1.5">
          <p className="text-xs font-bold uppercase tracking-[.08em] text-neutral-300">{onNow ? `Now · ${timeRange(Date.parse(onNow.start), Date.parse(onNow.end))}` : 'Live · no listings for this channel now'}</p>
          <p className="truncate text-lg font-bold tracking-[-.01em] md:text-[22px]">{onNow?.title ?? pic.channel?.name}</p>
          {onNow && <div className="flex items-center gap-3"><span className="meter flex-1 bg-white/25" role="img" aria-label={`${Math.round((pic.now - Date.parse(onNow.start)) / 60_000)} minutes in`}><i style={{ width: `${progress(onNow, pic.now)}%` }} /></span><span className="whitespace-nowrap text-[13.5px]">{duration(Date.parse(onNow.end) - pic.now)} left</span></div>}
        </section>
        {upNext && <section aria-label="Next" className="ml-auto hidden min-w-0 flex-col gap-1 text-right md:flex">
          <p className="text-xs font-bold uppercase tracking-[.08em] text-neutral-300">Next · {timeOfDay(Date.parse(upNext.start))}</p>
          <p className="truncate font-semibold">{upNext.title}</p>
          {(episodeLine(upNext) || markLook(upNext.recording)) && <p className="inline-flex items-center justify-end gap-[7px] text-[13px] text-neutral-300">{episodeLine(upNext)}{markLook(upNext.recording) && markLook(upNext.recording) !== 'hollow' && <><RecordingDot />{recordingMarkWords(upNext.recording).toLowerCase()}</>}</p>}
        </section>}
      </div>}
      {pic.playing && pic.video.paused && <p role="status" className="mt-3 text-sm text-neutral-300">Paused · About one minute buffered. Tuner releases in {Math.floor(pic.pauseSeconds / 60)}:{String(pic.pauseSeconds % 60).padStart(2, '0')}.</p>}
      <div className="mt-3.5 flex flex-wrap items-center gap-x-2 gap-y-2">
        <IconButton className={round} disabled={!pic.playing} onClick={pic.togglePlay} label={pic.video.paused ? 'Play' : 'Pause'} icon={pic.video.paused ? 'play' : 'pause'} size={22} tip="above-start" />
        {pic.playing && !pic.changing && (behind ? <>
          <span className="inline-flex min-h-[26px] items-center rounded-md bg-ground/70 px-2.5 text-xs font-semibold tabular-nums">{behind}</span>
          <button type="button" className="btn btn-clear btn-sm" onClick={pic.goLive}><Icon name="next" size={15} />Go live</button>
        </> : <LiveMark large />)}
        {!pic.playing && !pic.changing && <span className="text-xs text-neutral-300">Tuning…</span>}
        <span className="ml-1.5 flex items-center gap-1.5 md:ml-3.5">
          {pic.last && <button type="button" onClick={() => pic.choose(pic.last!.id)} aria-keyshortcuts="L" aria-label={`Last channel: ${name(pic.last)}${nowOn(pic, pic.last).now ? `, ${nowOn(pic, pic.last).now!.title}` : ''}`} className={`tip-host ${control} px-3`}><Icon name="last-channel" size={17} /><span className="hidden sm:inline">Last · {pic.last.number}</span><Tip place="above" className="sm:hidden">{`Last · ${pic.last.number}`}</Tip></button>}
          <button ref={onNowButton} type="button" aria-expanded={onNowOpen} aria-controls="live-on-now" aria-keyshortcuts="O ArrowUp ArrowDown PageUp PageDown" onClick={() => (onNowOpen ? closePanel() : openOnNow('here'))} className={`tip-host ${control} px-3 ${onNowOpen ? 'border-white/45 bg-white/15' : ''}`}><Icon name="list" size={17} /><span className="hidden sm:inline">On now</span><Tip place="above" className="sm:hidden">On now</Tip></button>
          <button type="button" onClick={pic.goGuide} aria-keyshortcuts="G" aria-label={keeps ? `Guide. ${keeps} keeps playing` : 'Guide'} className={`tip-host ${control} px-3`}><Icon name="guide" size={17} /><span className="hidden sm:inline">Guide</span><Tip place="above" className="sm:hidden">Guide</Tip></button>
        </span>
        <span className="ml-auto flex items-center gap-1.5">
          <QualitySelect pic={pic} actual={actual} />
          <IconButton className={round} onClick={pic.toggleMute} aria-keyshortcuts="M" label={pic.muted || pic.volume === 0 ? 'Unmute' : 'Mute'} icon={pic.muted || pic.volume === 0 ? 'mute' : 'volume'} size={21} tip="above" />
          {!onNowOpen && <label className="hidden md:block"><span className="sr-only">Volume</span><input type="range" min={0} max={100} value={Math.round((pic.muted ? 0 : pic.volume) * 100)} onChange={(event) => pic.changeVolume(Number(event.target.value) / 100)} className="w-[110px] accent-neutral-100" /></label>}
          {pic.pipOffered && <IconButton className={`${round} ${pic.pip ? 'text-accent' : ''}`} disabled={!pic.playing} onClick={pic.togglePip} aria-pressed={pic.pip} label="Picture in picture" icon="pip" size={21} tip="above" />}
          <IconButton className={`${round} max-sm:hidden`} onClick={pic.toggleFullscreen} aria-keyshortcuts="F" label={pic.fullscreen ? 'Leave full screen' : 'Full screen'} aria-pressed={pic.fullscreen} icon={pic.fullscreen ? 'unfull' : 'full'} size={21} tip="above-end" />
        </span>
      </div>
      {session?.automatic && session.switchStatus && session.switchStatus !== 'ready' && !pic.changing && <p role="status" className="mt-2 text-xs text-neutral-300">{session.switchStatus === 'preparing' ? 'Preparing another quality while this channel keeps playing.' : session.switchStatus === 'waiting_capacity' ? 'Keeping this quality until the server has room to improve it.' : session.switchStatus === 'source_wait' ? 'Waiting for new broadcast segments.' : 'Keeping the current quality after a switch could not finish.'}</p>}
    </div>}

    {/* On now: every channel and what is on, from the left. The channel keeps playing; one changes only when it is picked. */}
    {onNowOpen && <aside id="live-on-now" aria-label="On now" className="absolute inset-y-0 left-0 z-30 flex w-full flex-col gap-3.5 border-r border-line-2 bg-surface/97 px-4 pb-6 pt-5 md:w-[420px] md:px-[22px]">
      <OnNowHead pic={pic} onClose={closePanel} />
      <div className="-mx-2.5 min-h-0 flex-1 overflow-y-auto px-0.5"><OnNowRows pic={pic} initial={panel.focus} onPick={pickFromList} /></div>
      <button type="button" onClick={pic.goGuide} className="btn btn-sm self-start">Open the guide</button>
    </aside>}

    {info && <aside id="live-info" aria-label="About this program" className="absolute inset-y-0 right-0 z-30 flex w-full flex-col border-l border-line-2 bg-surface/97 md:w-[400px]"><InfoPanel pic={pic} onClose={closePanel} /></aside>}

    {goTo !== undefined && <GoToChannel pic={pic} initial={goTo} onClose={() => setGoTo(undefined)} />}
  </>
}

/** On now's heading: the time, and a line saying the channel keeps playing while the list is open. */
function OnNowHead({ pic, onClose }: { pic: Picture; onClose: () => void }) {
  const guideState = useQuery({ ...liveTVGuideQuery(fetchBlock(pic.now), FETCH_HOURS), enabled: pic.listings, select: (reply) => reply.state })
  const favourites = pic.channels.some((c) => c.favourite)
  const keeps = pic.onScreen ? `${pic.onScreen.number} keeps playing while you look.` : ''
  return <div>
    <div className="flex items-center gap-2.5">
      <h2 className="min-w-0 flex-1 text-lg font-[650]">{pic.listings ? 'On now' : 'Channels'}</h2>
      <span className="text-[13px] text-neutral-400">{timeOfDay(pic.now)}</span>
      <IconButton className="inline-grid size-10 shrink-0 place-items-center rounded-full text-neutral-100 hover:bg-white/15" label="Close On now" aria-keyshortcuts="Escape" icon="close" size={18} tip="below-end" onClick={onClose} />
    </div>
    {(favourites || keeps) && <p className="text-[13px] text-neutral-400">{favourites ? 'Your favorites first. ' : ''}{keeps}</p>}
    {guideState.data?.stale && <p className="text-xs text-neutral-400">Listings last updated {guideState.data.updatedAt ? shortDayTime(Date.parse(guideState.data.updatedAt), pic.now) : 'over 36 hours ago'} and may be out of date</p>}
  </div>
}

/**
 * The channels and what is on each: Last channel first, then favourites,
 * then the rest. The arrows move through it; Enter or a click picks.
 */
export function OnNowRows({ pic, initial, onPick }: { pic: Picture; initial?: string; onPick: (id: string) => void }) {
  const list = useRef<HTMLUListElement>(null)
  const ordered = useMemo(() => onNowOrder(pic.channels), [pic.channels])
  useEffect(() => {
    if (initial) list.current?.querySelector<HTMLElement>(`[data-row="${CSS.escape(initial)}"]`)?.focus()
  }, [initial])
  function move(event: ReactKeyboardEvent<HTMLUListElement>) {
    const rows = [...(list.current?.querySelectorAll<HTMLButtonElement>('button[data-row]:not(:disabled)') ?? [])]
    const at = rows.findIndex((row) => row === document.activeElement)
    const to = event.key === 'ArrowDown' ? at + 1 : event.key === 'ArrowUp' ? at - 1 : event.key === 'Home' ? 0 : event.key === 'End' ? rows.length - 1 : undefined
    if (to === undefined || at < 0) return
    event.preventDefault()
    rows[Math.max(0, Math.min(rows.length - 1, to))]?.focus()
  }
  const here = pic.state.channel
  const lastOn = nowOn(pic, pic.last).now
  const row = 'flex min-h-[58px] w-full items-center gap-2.5 rounded-[10px] border border-transparent px-2.5 py-1.5 text-left hover:bg-surface-2 focus-visible:border-accent focus-visible:bg-raise focus-visible:outline-none disabled:opacity-40'
  return <ul ref={list} data-live-list onKeyDown={move} className="flex flex-col gap-0.5">
    {pic.last && <li className="mb-1 border-b border-line-2 pb-1.5"><button type="button" data-row="last" aria-keyshortcuts="L" onClick={() => onPick(pic.last!.id)} aria-label={`Last channel: ${name(pic.last)}${lastOn ? `, ${lastOn.title}` : ''}`} className={row}>
      <span aria-hidden="true" className="grid h-[26px] w-[42px] shrink-0 place-items-center text-neutral-300"><Icon name="last-channel" size={20} /></span>
      <span className="min-w-0 flex-1 leading-snug"><span className="block truncate font-semibold">Last channel</span><span className="block truncate text-[12.5px] text-neutral-400">{name(pic.last)}{lastOn ? ` · ${lastOn.title}` : ''}</span></span>
    </button></li>}
    {ordered.map((c) => {
      const on = nowOn(pic, c).now
      const current = c.id === here
      const recording = on?.recording?.state === 'recording'
      return <li key={c.id}><button type="button" data-row={c.id} disabled={!c.available} aria-current={current ? 'true' : undefined} onClick={() => onPick(c.id)} className={`${row} ${current ? 'bg-raise' : ''}`}>
        <span className="flex w-[108px] shrink-0 items-center gap-2"><ChannelName channel={c} /></span>
        <span className="min-w-0 flex-1 leading-snug">
          <span className="flex items-center gap-2"><span className="min-w-0 flex-1 truncate font-semibold">{on?.title ?? (c.available ? c.name : 'Unavailable')}</span>{current && <span className="pill pill-gold">Watching</span>}</span>
          <span className="block truncate text-[12.5px] text-neutral-400">{onNowLine(c, pic.now, pic.listings)}</span>
        </span>
        {recording && <RecordingDot label="Recording now" />}
      </button></li>
    })}
  </ul>
}

/** A change in progress: the new channel's banner at once, and the channel left still showing until the new one is ready. */
function ChangeBanner({ pic }: { pic: Picture }) {
  const { now: on, next } = nowOn(pic, pic.channel)
  const left = pic.leaving!.session.channel
  return <div className="flex flex-wrap items-end gap-x-8 gap-y-3">
    <section role="status" aria-label={`Changing to ${name(pic.channel)}`} className="flex min-w-0 max-w-[760px] flex-[1_1_320px] flex-col gap-1.5">
      <p className="flex items-center gap-2.5">{pic.channel && <ChannelName channel={pic.channel} />}<span className="ml-1.5 inline-flex min-h-[26px] items-center gap-2 whitespace-nowrap rounded-md bg-ground/70 px-2.5 text-[12.5px] font-semibold ring-1 ring-inset ring-white/20"><span aria-hidden="true" className={spinner} />Tuning</span></p>
      <p className="truncate text-lg font-bold tracking-[-.01em] md:text-[22px]">{on?.title ?? pic.channel?.name}{on && episodeLine(on) && <span className="font-medium text-neutral-300"> · {episodeLine(on)}</span>}</p>
      <p className="flex flex-wrap items-center gap-2 text-[13.5px] text-neutral-300">{on ? <>{on.live && <LiveMark />}{timeRange(Date.parse(on.start), Date.parse(on.end))}{next && ` · next: ${next.title} at ${timeOfDay(Date.parse(next.start))}`}</> : 'No listings. It still plays'}</p>
    </section>
    <section aria-label="The picture" className="ml-auto flex flex-col items-end gap-2">
      <p className="text-xs font-bold uppercase tracking-[.08em] text-neutral-300">{pic.leaving!.playing ? `Still showing ${name(left)}` : `${name(left)} stopped`}</p>
      <button type="button" onClick={pic.stay} aria-keyshortcuts="Escape" className="btn btn-clear btn-sm">{pic.leaving!.playing ? `Stay on ${left.number}` : `Back to ${left.number}`}<span aria-hidden="true" className={kbd}>Esc</span></button>
    </section>
  </div>
}

/** A change that failed: back to the channel left first, On now, or the new channel again. */
function FailedChange({ pic, title, detail, onNow }: { pic: Picture; title: string; detail: string; onNow: () => void }) {
  const left = pic.leaving!.session.channel
  return <section role="alertdialog" aria-modal="true" aria-labelledby="live-change-failed" aria-describedby="live-change-failed-why" className="pointer-events-auto w-full max-w-md rounded-xl border border-line-2 bg-surface p-6">
    <h2 id="live-change-failed" className="text-xl font-semibold">{title}</h2>
    <p id="live-change-failed-why" className="mt-2 text-sm leading-relaxed text-neutral-300">{detail}</p>
    <div className="mt-5 flex flex-wrap gap-2.5">
      <button type="button" autoFocus onClick={pic.stay} className="btn btn-primary min-h-11">Back to {name(left)}</button>
      <button type="button" onClick={onNow} className="btn min-h-11">On now</button>
      <button type="button" onClick={pic.retry} className="btn min-h-11">Try {pic.channel?.number ?? 'it'} again</button>
    </div>
  </section>
}

function QualitySelect({ pic, actual, className = '' }: { pic: Picture; actual?: string; className?: string }) {
  return <label className={`relative ${className}`}>
    <span className="sr-only">Live TV quality</span>
    <Icon name="sliders" size={15} className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-neutral-100" />
    <select aria-label="Live TV quality" value={pic.quality} onChange={(event) => pic.chooseQuality(event.target.value)} className="chip min-h-9 appearance-none border-white/30 bg-transparent pl-8 pr-3 text-neutral-100 [&>option]:bg-surface [&>option]:text-neutral-100">
      {pic.qualities.map((value) => <option key={value} value={value}>{qualityLabel(value, pic.state.session, actual)}</option>)}
    </select>
  </label>
}

/**
 * About this programme, and how it plays here: the sentence first, the
 * numbers closed. At phone width it also holds Record and the quality.
 * The title and Close stay at the top, and the rest scrolls under them.
 */
function InfoPanel({ pic, onClose, compact = false }: { pic: Picture; onClose: () => void; compact?: boolean }) {
  const { now: onNow } = nowOn(pic, pic.channel)
  const session = pic.state.session
  const actual = actualQuality(session, pic.video)
  const mode = session?.directive?.mode ?? session?.mode
  const modeReason = session?.directive?.modeReason ?? session?.modeReason
  const sides = compact ? 'px-4' : 'px-4 md:px-[22px]'
  return <>
    <div className={`flex shrink-0 items-center gap-2.5 pb-3.5 pt-5 ${sides}`}><h2 className="flex-1 text-lg font-[650]">About this program</h2><IconButton className="inline-grid size-10 shrink-0 place-items-center rounded-full text-neutral-100 hover:bg-white/15" label="Close" icon="close" size={18} tip="below-end" onClick={onClose} /></div>
    <ReadArea label="About this program" className="flex-1" inner={`flex flex-col gap-3.5 pb-6 ${sides}`}>
      {onNow ? <>
        <div>
          <p className="text-[17px] font-[650]">{onNow.title}</p>
          <p className="mt-0.5 text-[13.5px] text-neutral-300">{[episodeLine(onNow), timeRange(Date.parse(onNow.start), Date.parse(onNow.end))].filter(Boolean).join(' · ')}</p>
        </div>
        {(onNow.new || onNow.rating || onNow.categories?.length) && <p className="flex flex-wrap gap-1.5">{onNow.new && <NewMark />}{onNow.rating && <span className="pill pill-line">{onNow.rating}</span>}{onNow.categories?.length ? <span className="pill">{onNow.categories.join(' · ')}</span> : null}</p>}
        {onNow.description && <p className="text-[13.5px] leading-relaxed text-neutral-300">{onNow.description}</p>}
        {pic.playing && <span className={`flex flex-wrap items-center gap-2 ${compact ? '' : 'md:hidden'}`}><RecordControls programme={onNow} now={pic.now} /></span>}
      </> : <p className="text-sm text-neutral-300">{pic.channel ? name(pic.channel) : 'This channel'} has no listings now. It still plays.</p>}
      {compact && <QualitySelect pic={pic} actual={actual} className="self-start" />}
      <div className="mt-1.5 flex flex-col gap-2.5 border-t border-line-2 pt-4">
        <p className="text-[14.5px] leading-relaxed">{session ? livePlaybackWords({ mode, modeReason, automatic: session.automatic, actualQuality: session.actualQuality, quality: session.quality, height: pic.video.height }) : 'Tuning the channel.'}</p>
        {session && <details className="tech bg-surface-2">
          <summary className="!min-h-11">Stream details</summary>
          <div className="tech-body">
            <dl className="dl">
              {liveModeWords(mode) && <><dt>Mode</dt><dd>{liveModeWords(mode)}</dd></>}
              <dt>Quality</dt><dd>{pic.quality === 'auto' ? `Automatic${actual ? `, now ${actual}` : ''}` : `Up to ${pic.quality}p`}</dd>
              {!!session.renditionBitrate && <><dt>Bitrate</dt><dd>{(session.renditionBitrate / 1e6).toFixed(1)} Mb/s</dd></>}
              {pic.playing && <><dt>Buffer</dt><dd>{Math.round(pic.video.bufferedSeconds)} s ahead</dd></>}
            </dl>
          </div>
        </details>}
        {!!pic.pauseLimitSeconds && <p className="text-[13px] text-neutral-400">The tuner is released {duration(pic.pauseLimitSeconds * 1000)} after you pause.</p>}
      </div>
    </ReadArea>
  </>
}

/** Digits typed over the picture: the channel they go to, picked with Enter. */
function GoToChannel({ pic, initial, onClose }: { pic: Picture; initial: string; onClose: () => void }) {
  const [text, setText] = useState(initial)
  const match = goToChannel(pic.channels, text)
  const matches = text.trim() ? filterLiveChannels(pic.channels, text).filter((c) => c.available && c.enabled).slice(0, 5) : []
  const go = (id: string) => { onClose(); pic.choose(id) }
  return <div role="dialog" aria-modal="true" aria-labelledby="live-go-to" className="absolute left-1/2 top-24 z-40 w-[min(26rem,calc(100%-2rem))] -translate-x-1/2 rounded-xl border border-line-2 bg-surface/97 p-4 shadow-2xl">
    <h2 id="live-go-to" className="text-sm font-semibold text-neutral-300">Go to channel</h2>
    <form onSubmit={(event) => { event.preventDefault(); if (match) go(match.id) }}>
      <input autoFocus value={text} onChange={(event) => setText(event.target.value)} onKeyDown={(event) => { if (event.key === 'Escape') { event.preventDefault(); onClose() } }} aria-label="Channel number or name" inputMode="decimal" className="mt-2 min-h-11 w-full rounded-lg border border-line-2 bg-ground px-3 text-lg tabular-nums text-neutral-100" />
    </form>
    {matches.length > 0 && <ul className="mt-2 flex flex-col gap-0.5">{matches.map((c) => <li key={c.id}><button type="button" onClick={() => go(c.id)} className={`flex min-h-11 w-full items-center gap-2.5 rounded-lg px-2 text-left hover:bg-surface-2 ${match?.id === c.id ? 'bg-raise' : ''}`}>
      <span className="flex w-[108px] shrink-0 items-center gap-2"><ChannelName channel={c} /></span>
      <span className="min-w-0 flex-1 truncate text-sm text-neutral-300">{nowOn(pic, c).now?.title ?? c.name}</span>
    </button></li>)}</ul>}
    <p className="mt-2 text-xs text-neutral-400">{match ? `Enter goes to ${name(match)}.` : text.trim() ? 'No channel that plays matches.' : 'Type a channel number or name.'}</p>
  </div>
}

/** The picture in the guide's side panel or a corner: Live, and Pause, Mute and Full picture when the pointer is over it. */
export function SmallOverlays({ pic }: { pic: Picture }) {
  const { now: on } = nowOn(pic, pic.channel)
  const failed = pic.failedChange || pic.ended
  const failure = pic.failedChange ? changeFailure(pic.state.error, pic.channel?.number ?? 'this channel') : liveFailure(pic.state.error)
  return <>
    {pic.playing && !pic.changing && !failed && <LiveMark className="absolute left-2.5 top-2.5 z-[3]" />}
    {pic.changing && <>
      <span aria-hidden="true" className="pointer-events-none absolute inset-0 z-[2] bg-black/55" />
      <span role="status" className="absolute left-2.5 top-2.5 z-[3] inline-flex min-h-[26px] items-center gap-2 rounded-md bg-ground/75 px-2.5 text-[12.5px] font-semibold ring-1 ring-inset ring-white/20"><span aria-hidden="true" className={spinner} />Tuning {pic.channel?.number}</span>
    </>}
    {!pic.playing && !pic.leaving && !failed && <div role="status" className="absolute inset-0 z-[2] grid place-items-center text-sm"><span className="inline-flex items-center gap-2"><span aria-hidden="true" className={spinner} />Tuning {pic.channel?.number ?? 'the channel'}…</span></div>}
    {failed && <div role="alert" className="absolute inset-0 z-[4] flex flex-col items-center justify-center gap-2.5 bg-black/75 p-3 text-center">
      <p className="text-sm font-semibold">{failure.title}</p>
      <div className="flex flex-wrap justify-center gap-2">
        {pic.leaving && <button type="button" onClick={pic.stay} className="btn btn-primary btn-sm">Back to {pic.leaving.session.channel.number}</button>}
        <button type="button" onClick={pic.retry} className="btn btn-sm">Try again</button>
        {!pic.leaving && <button type="button" onClick={pic.dismiss} className="btn btn-sm">Close</button>}
      </div>
    </div>}
    {!failed && <div role="group" aria-label="The picture’s controls" className="absolute inset-x-0 bottom-0 z-[3] flex items-center gap-1.5 bg-gradient-to-t from-black/85 to-transparent px-2.5 pb-3 pt-8 opacity-0 transition-opacity duration-150 focus-within:opacity-100 group-hover:opacity-100 motion-reduce:transition-none [@media(hover:none)]:opacity-100">
      <IconButton className={small} disabled={!pic.playing} onClick={pic.togglePlay} label={pic.video.paused ? 'Play' : 'Pause'} icon={pic.video.paused ? 'play' : 'pause'} size={16} tip="above-start" />
      <IconButton className={small} onClick={pic.toggleMute} label={pic.muted || pic.volume === 0 ? 'Unmute' : 'Mute'} icon={pic.muted || pic.volume === 0 ? 'mute' : 'volume'} size={16} tip="above" />
      <button type="button" onClick={pic.fullPicture} aria-keyshortcuts="Escape" className={`${small} ml-auto`}><Icon name="full" size={14} />Full picture</button>
    </div>}
    {on && !failed && <span aria-hidden="true" className="absolute inset-x-0 bottom-0 z-[4] h-[3px] bg-white/20"><span className="block h-full bg-accent" style={{ width: `${progress(on, pic.now)}%` }} /></span>}
  </>
}

/** The picture pinned at the top at phone width: Live, and Pause, Cast and Full screen on a tap. */
export function PinnedOverlays({ pic }: { pic: Picture }) {
  const [shown, setShown] = useState(true)
  const paused = pic.video.paused
  useEffect(() => {
    if (!shown || paused) return
    const timer = window.setTimeout(() => setShown(false), 4000)
    return () => window.clearTimeout(timer)
  }, [shown, paused])
  const controls = (shown || paused) && pic.playing
  const { now: on } = nowOn(pic, pic.channel)
  return <>
    <div aria-hidden="true" className="absolute inset-0 z-[2]" onClick={() => setShown((open) => !open)} />
    {pic.changing && <span aria-hidden="true" className="pointer-events-none absolute inset-0 z-[2] bg-black/55" />}
    {pic.playing && !pic.changing && <LiveMark className="absolute left-3 top-3 z-[3]" />}
    {!pic.playing && !pic.leaving && !pic.ended && <div role="status" className="pointer-events-none absolute inset-0 z-[2] grid place-items-center text-sm"><span className="inline-flex items-center gap-2"><span aria-hidden="true" className={spinner} />Tuning {pic.channel?.number ?? 'the channel'}…</span></div>}
    {controls && <div role="group" aria-label="The picture’s controls" className="pointer-events-none absolute inset-0 z-[3] grid place-items-center bg-black/25">
      <IconButton className="pointer-events-auto inline-grid size-16 place-items-center rounded-full bg-ground/70 text-white" onClick={pic.togglePlay} label={paused ? 'Play' : 'Pause'} icon={paused ? 'play' : 'pause'} size={30} tip="below" />
    </div>}
    {(controls || !pic.playing) && pic.castOffered && <span className="absolute right-1 top-0.5 z-[4]"><CastButton variant="player" notLive={pic.notLive} /></span>}
    {controls && <IconButton className="absolute bottom-1.5 right-1 z-[4] inline-grid size-11 place-items-center rounded-full text-neutral-100" onClick={pic.toggleFullscreen} label={pic.fullscreen ? 'Leave full screen' : 'Full screen'} icon={pic.fullscreen ? 'unfull' : 'full'} size={21} tip="above-end" />}
    {on && <span role="img" aria-label={`${Math.round((pic.now - Date.parse(on.start)) / 60_000)} minutes in`} className="absolute inset-x-0 bottom-0 z-[4] h-[3px] bg-white/20"><span className="block h-full bg-accent" style={{ width: `${progress(on, pic.now)}%` }} /></span>}
  </>
}

/** Under the pinned picture: what plays, More, and the On now and Guide switch. */
export function PinnedRows({ pic }: { pic: Picture }) {
  const [info, setInfo] = useState(false)
  const { now: on } = nowOn(pic, pic.channel)
  const failure = pic.failedChange ? changeFailure(pic.state.error, pic.channel?.number ?? 'this channel') : liveFailure(pic.state.error)
  let line: ReactNode
  if (pic.queryError) line = <p role="alert" className="min-w-0 flex-1 text-sm text-warn">{pic.queryError.message}</p>
  else if (pic.unavailable) line = <p className="min-w-0 flex-1 text-sm">This channel is not available.</p>
  else if (pic.failedChange && pic.leaving) line = <>
    <p role="alert" className="min-w-0 flex-[1_1_100%] text-sm font-semibold">{failure.title}</p>
    <button type="button" onClick={pic.stay} className="btn btn-primary btn-sm">Back to {pic.leaving.session.channel.number}</button>
    <button type="button" onClick={pic.retry} className="btn btn-sm">Try again</button>
  </>
  else if (pic.ended) line = <>
    <p role="status" className="min-w-0 flex-1 text-sm font-semibold">{failure.title}</p>
    <button type="button" onClick={pic.retry} className="btn btn-sm">{pic.state.error === 'pause_expired' || pic.state.error === 'inactive' ? 'Resume live' : 'Try again'}</button>
  </>
  else if (pic.changing && pic.leaving) line = <>
    <p role="status" className="inline-flex min-w-0 flex-1 items-center gap-2 text-sm"><span aria-hidden="true" className={spinner} /><span className="truncate">Changing to <b>{name(pic.channel)}</b></span></p>
    <button type="button" onClick={pic.stay} className="btn btn-sm">{pic.leaving.playing ? 'Stay on' : 'Back to'} {pic.leaving.session.channel.number}</button>
  </>
  else if (!pic.playing) line = <p role="status" className="inline-flex min-w-0 flex-1 items-center gap-2 text-sm"><span aria-hidden="true" className={spinner} />Tuning {pic.channel?.number ?? 'the channel'}…</p>
  else line = <p className="flex min-w-0 flex-1 items-center gap-2 text-sm"><Icon name="playing" size={14} className="shrink-0 text-accent" /><span className="truncate"><b>{name(pic.channel)}</b><span className="text-neutral-300">{on ? ` · ${on.title} · ${duration(Date.parse(on.end) - pic.now)} left` : ' · Live'}</span></span></p>
  return <>
    <div className="flex min-h-12 flex-wrap items-center gap-2 py-1 pl-4 pr-0.5">
      {line}
      <IconButton className="ib ib-ghost shrink-0" label="More: record, quality, about this program" icon="more" size={20} tip="below-end" onClick={() => setInfo(true)} />
    </div>
    <div className="flex items-center gap-4 px-4 pb-3">
      <div role="group" aria-label="Show" className="seg flex flex-1">
        <button type="button" aria-pressed={pic.view === 'picture'} onClick={pic.view === 'picture' ? undefined : () => pic.showTab('picture')} className="min-h-[38px] flex-1 justify-center text-sm">On now</button>
        <button type="button" aria-pressed={pic.view === 'guide'} onClick={pic.view === 'guide' ? undefined : () => pic.showTab('guide')} className="min-h-[38px] flex-1 justify-center text-sm">Guide</button>
      </div>
      <Link to="/live-tv/recordings" className="text-[13.5px] text-neutral-300 hover:text-accent">Recordings</Link>
    </div>
    {info && <AbovePage role="dialog" aria-modal="true" aria-label="About this program" className="fixed inset-0 z-50 flex flex-col bg-surface"><InfoPanel pic={pic} onClose={() => setInfo(false)} compact /></AbovePage>}
  </>
}

/** Over whichever view is open: a recording about to take the tuner, a passing notice, and Are you still watching. */
export function LiveNotices({ pic, contained }: { pic: Picture; contained: boolean }) {
  const cancel = useRecordingMutation(cancelRecording)
  const [dismissed, setDismissed] = useState('')
  const session = pic.state.session
  // One takeover is one warning: OK, or Don't record it, puts it away until another comes.
  const takeoverKey = session?.takeoverAt ? `${session.takeoverRecordingId ?? ''}@${session.takeoverAt}` : ''
  const warning = !!takeoverKey && pic.playing && dismissed !== takeoverKey
  const column = 'pointer-events-none mx-auto flex max-w-xl flex-col items-center gap-2'
  const notices = (warning || pic.notice) && <>
    {/* The warning is announced as it appears; OK puts it away for this takeover. */}
    {warning && session?.takeoverAt && <section role="alert" className="pointer-events-auto flex w-full flex-wrap items-center gap-3 rounded-xl border border-warn/60 bg-ground/95 p-4">
      <p className="min-w-0 flex-1 basis-64 text-sm text-neutral-200">{takeoverWords(session.takeoverAt, session.takeoverTitle ?? 'a program', pic.now)} You can watch the recording from the start.</p>
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className={control} onClick={() => setDismissed(takeoverKey)}>OK</button>
        {session.takeoverCanCancel && session.takeoverRecordingId && <button type="button" disabled={cancel.isPending || (cancel.isSuccess && cancel.variables === session.takeoverRecordingId)} className={control} onClick={() => cancel.mutate(session.takeoverRecordingId!, { onSuccess: () => setDismissed(takeoverKey) })}>Don’t record it</button>}
      </div>
      {cancel.isError && <p role="alert" className="basis-full text-sm text-warn">{cancel.error.message}</p>}
    </section>}
    {pic.notice && <p role="status" className="pointer-events-auto w-fit max-w-lg rounded-lg border border-white/20 bg-black/85 px-4 py-2 text-center text-sm text-white">{pic.notice}</p>}
  </>
  return <>
    {notices && (contained
      ? <div className={`${column} absolute inset-x-4 top-24 z-30`}>{notices}</div>
      : <AbovePage modal={false} className={`${column} fixed inset-x-4 top-20 z-[55]`}>{notices}</AbovePage>)}
    {pic.prompt === 'ask' && pic.playing && <AbovePage key={pic.fullscreen ? 'full' : 'page'} role="dialog" aria-modal="true" aria-labelledby="live-still-watching" className="fixed inset-0 z-50 grid place-items-center bg-black/80 p-4"><div className="w-full max-w-sm rounded-xl border border-white/20 bg-surface p-6 text-white">
      <h2 id="live-still-watching" className="text-xl font-semibold">Are you still watching?</h2>
      <p className="mt-2 text-sm text-neutral-300">Your tuner will be released in one minute unless you continue.</p>
      <button type="button" autoFocus onClick={pic.controller.noteInput} className="btn btn-primary mt-5 min-h-11 w-full">Continue watching</button>
      <button type="button" onClick={pic.leave} className="btn mt-2 min-h-11 w-full">Stop watching</button>
    </div></AbovePage>}
  </>
}
