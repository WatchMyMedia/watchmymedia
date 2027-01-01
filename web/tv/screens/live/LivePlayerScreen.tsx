import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState, useSyncExternalStore, type CSSProperties } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import type { LiveChannel } from '../../../src/api/liveTV'
import { liveTVCapabilitiesQuery, liveTVRecordingsQuery } from '../../../src/api/queries'
import { cancelRecording } from '../../../src/api/recordings'
import { nowAndNext } from '../../../src/lib/liveGuide'
import { useFocus, useKeys, useNav, useSession } from '../../app/hooks'
import type { KeyInput } from '../../app/keys'
import { platform } from '../../platform/current'
import { useVideoSurface } from '../../app/surface'
import { recordPlaybackError } from '../../app/playbackErrors'
import type { PlayRequest } from '../../app/routes'
import type { LivePlayback } from '../../player'
import { showNote } from '../../ui/notes'
import { ProblemScreen } from '../../ui/States'
import { placeholderTone } from '../../ui/tones'
import { useNow } from './clock'
import { GoToChannelDialog, GoToChannelPanel } from './GoToChannel'
import { useLiveTV, useRecordingAction } from './liveData'
import { liveProblem, loggedKind, lowerQuality, type ProblemAction } from './liveProblems'
import { registerTuner, useLivePlayback } from './livePlayback'
import { LAST_ENTRY, busyWords, controlsNoteHere, favouritesFirst, onNowOpening } from './livePlayerModel'
import { BusyDialog, ChangeFailedDialog, ChannelBanner, Controls, OnNowPanel, ProblemDialog, ProblemPage, QUALITY_ID, QualityMenu, StillShowing, StillWatching, TakeoverBanner, TopClock, Tuning } from './LivePlayerParts'
import { BANNER_MS, CONTROLS_MS, liveBackAction, liveKeyAction, numberKey, type LivePanel } from './liveRemote'
import { channelLabel, matchWords, onNowCards, qualityShort } from './liveWords'
import { Guide } from './GuideBody'
import { afterPlaying, channelScope, deviceStorage, lastChannelFor, readKept, saveKept } from './lastChannel'
import { useKeepLive } from './liveKeeper'
import { RecordPanel } from './RecordPanel'
import { useKeepFocus } from '../player/keepFocus'
import { useRing } from '../player/ring'
import { Shade } from '../player/Slide'
import './live.css'
import './livePlayer.css'
import { usePointerMove } from '../../app/pointer'

/**
 * The Live TV player, which the player route
 * draws for a channel: one LivePlayback for the session, the channel
 * banner, the controls, On now with Last channel, the guide over the
 * picture, Quality, Go to channel, a change tuning over the old picture,
 * Still watching and the problems.
 */
export function LivePlayerScreen({ play }: { play: Extract<PlayRequest, { kind: 'live' }> }) {
  const nav = useNav()
  const engine = useLivePlayback()
  if (!engine) return <div className="tv-page"><ProblemScreen icon="warning" title="This can’t play Live TV" actions={[{ id: 'live/back', label: 'Back', onPress: () => nav.back() }]}>
    Live TV plays in the WatchMyMedia app on {platform.words.aTv}.
  </ProblemScreen></div>
  return <LivePlayer channelId={play.channelId} live={engine.live} preview={engine.preview}/>
}

const SWITCH_WORDS: Record<string, string> = {
  preparing: 'Preparing another quality while this channel keeps playing.',
  waiting_capacity: 'Keeping this quality until the server has room to improve it.',
  source_wait: 'Waiting for new broadcast segments.',
  failed: 'Keeping the current quality after a switch could not finish.',
}

function LivePlayer({ channelId, live, preview }: { channelId: string; live: LivePlayback; preview: boolean }) {
  const nav = useNav()
  const focus = useFocus()
  const session = useSession()
  const state = useSyncExternalStore(live.subscribe, live.snapshot)
  const caps = useQuery(liveTVCapabilitiesQuery)
  const tv = useLiveTV()
  const listings = !!caps.data?.guide
  const now = useNow()
  const [shownControls, setControls] = useState(false)
  const [panel, setPanel] = useState<LivePanel>()
  // Go to channel's pad, for a remote without number keys.
  const [goTo, setGoTo] = useState(false)
  const [recording, setRecording] = useState(false)
  // The channel whose banner has had its time.
  const [bannerDone, setBannerDone] = useState<string>()
  const [lastKey, setLastKey] = useState(() => Date.now())
  const want = useRef<string | undefined>(undefined)
  const cancel = useRecordingAction(cancelRecording)
  const scope = channelScope(session.server.id, session.account.userId)
  const [kept, setKept] = useState(() => readKept(deviceStorage(), scope))

  // Tune on open; the channel already on (from the guide's corner) plays on as it is.
  useEffect(() => { void live.open(channelId) }, [live, channelId])
  // The channel stays on while the player is open; the Live TV guide below keeps it once the player closes.
  useKeepLive(live)
  useRing()
  // A reminder's Watch changes channel here rather than opening another player.
  useEffect(() => registerTuner((id) => { setPanel(undefined); void live.open(id) }), [live])

  const channel = state.channel
  const terminal = state.phase === 'error' || state.phase === 'ended'
  const playing = state.phase === 'playing'
  const tuning = state.phase === 'loading' || state.phase === 'tuning'
  // The channel a change left, which Stay and Back to go to.
  const changedFrom = state.changedFrom ? state.channels.find((c) => c.id === state.changedFrom) : undefined
  // A change tuning over the old picture, held still and dimmed.
  const changing = tuning && state.holding
  const problem = terminal && state.failure ? liveProblem(state.failure, {
    number: channel?.number, admin: session.isAdmin, quality: state.quality, pauseMinutes: caps.data?.pauseSeconds ? Math.max(1, Math.round(caps.data.pauseSeconds / 60)) : undefined,
  }) : undefined
  const changeFailed = !!problem && !!changedFrom
  const prompt = state.askStillWatching
  // Every tuner busy: what is recording on them, to say so and offer it from its start.
  const busy = problem && !changeFailed && state.failure?.reason === 'tuners_busy'
  const recordingNow = useInfiniteQuery({ ...liveTVRecordingsQuery('now'), enabled: !!busy && tv.canRecord })
  const holders = recordingNow.data?.pages.flatMap((p) => p.items) ?? []
  const busyWhy = busy ? busyWords(holders, recordingNow.data?.pages[0]?.tuners) : undefined
  // Each failure goes in Settings › About's log of the last playback errors, as a code.
  // The engine words a failure afresh on each tick, so it is logged by what it is, once until it clears.
  const failed = state.failure ? `${state.failure.reason ?? ''}:${state.failure.title}` : ''
  const logFailure = useEffectEvent(() => {
    const kind = state.failure && loggedKind(state.failure.reason)
    if (kind) recordPlaybackError({ media: 'live', kind, channel: channel?.number })
  })
  useEffect(() => { if (failed) logFailure() }, [failed])
  const controls = shownControls
  const banner = !!channel && channel.id !== bannerDone

  // Last channel, kept on this TV: a channel counts once it plays.
  if (playing && channel?.id && kept.current !== channel.id) setKept(afterPlaying(kept, channel.id))
  useEffect(() => { if (kept.current) saveKept(deviceStorage(), scope, kept) }, [kept, scope])
  const lastId = lastChannelFor(kept, channel?.id)
  const lastChannel = state.channels.find((c) => c.id === lastId && c.available && c.enabled)
  // The banner stays while the channel tunes, and goes a few seconds after it plays.
  useEffect(() => {
    const id = channel?.id
    if (!id || !playing) return
    const timer = setTimeout(() => setBannerDone(id), BANNER_MS)
    return () => clearTimeout(timer)
  }, [channel?.id, playing])
  useEffect(() => {
    if (!controls || panel || goTo || !playing || state.paused || prompt) return
    const timer = setTimeout(() => setControls(false), Math.max(0, lastKey + CONTROLS_MS - Date.now()))
    return () => clearTimeout(timer)
  }, [controls, panel, goTo, playing, state.paused, prompt, lastKey])

  // The picture is on the plane while it plays, and held there while a change tunes.
  const picture = playing || state.holding
  useVideoSurface(!preview && picture)
  useEffect(() => (tuning || (playing && !state.paused) ? platform.holdScreenSaver() : undefined), [tuning, playing, state.paused])

  const show = (id: string) => { want.current = id }
  /** The controls, with focus on Pause: nothing is open over them. */
  const showControls = () => { setControls(true); setPanel((p) => (p === 'quality' ? undefined : p)); show('live/play') }
  // Focus goes as they leave the page.
  const hideControls = () => setControls(false)
  /** On now, with focus on Last channel (◀) or on the channel before or after the one playing (▲ ▼ and the channel keys). */
  const openOnNow = (where: 'last' | 'before' | 'after') => {
    const ids = favouritesFirst(onNowCards(state.channels, now)).cards.map((c) => c.channel.id)
    const id = onNowOpening(ids, channel?.id, !!lastChannel, where)
    setControls(false)
    setPanel('onNow')
    show(id === LAST_ENTRY ? 'onnow/last' : `onnow/${id ?? channel?.id}`)
  }
  const openGuide = () => {
    if (!listings) { openOnNow('last'); return }
    setControls(false)
    setPanel('guide')
  }
  const openNumber = () => { setPanel('number'); show('goto/watch') }
  // Its menu opens from its control, so the controls are under it.
  const openQuality = () => { setControls(true); setPanel('quality') }
  const closePanel = () => {
    const was = panel
    setPanel(undefined)
    if (was === 'number') live.clearNumber()
    if (changeFailed) show('problem/back-to')
    else if (controls) show(was === 'onNow' ? 'live/onnow' : was === 'quality' ? QUALITY_ID : was === 'guide' ? 'live/guide' : 'live/play')
    else (document.activeElement as HTMLElement | null)?.blur()
  }
  /** Changes channel: the new banner shows over the old picture, without the controls. */
  const change = (id: string) => { setPanel(undefined); setGoTo(false); setControls(false); void live.open(id) }
  const watch = (c: LiveChannel) => change(c.id)
  const closeGoTo = () => { setGoTo(false); show('live/goto') }
  const toGuide = () => nav.replace({ name: 'liveGuide', channelId: channel?.id })
  const leave = () => nav.back()
  const goBack = () => { if (changedFrom) change(changedFrom.id) }
  const toLast = () => { if (lastChannel) change(lastChannel.id); else showNote('There’s no last channel yet.', 'info') }
  const watchRecording = (id: string, title?: string) => nav.replace({ name: 'player', play: { kind: 'recording', id, startMs: 0, title } })
  const onNowProgramme = channel ? nowAndNext(channel, now).now : undefined

  // A problem or Still watching takes focus on its first button.
  const asking = changeFailed ? 'problem/back-to' : busyWhy ? 'problem/watch' : problem ? `problem/${problem.actions[0]?.id}` : prompt ? 'prompt/keep' : undefined
  useLayoutEffect(() => { if (asking) focus.focusId(asking) }, [focus, asking])
  // Focus goes where the last change asked, once it is drawn.
  useLayoutEffect(() => {
    const id = want.current
    if (id && focus.focusId(id)) want.current = undefined
  })

  const onKey = (i: KeyInput): boolean => {
    setLastKey(Date.now())
    live.noteInput()
    // The record panel is a modal of its own: it takes its keys first; what it leaves goes nowhere here.
    if (recording) return false
    const s = { panel, controls, terminal: !!problem, prompt, listings, changing: changing && !!changedFrom, changeFailed }
    if (i.action === 'back') {
      switch (liveBackAction(s)) {
        case 'leave': leave(); break
        case 'keepWatching': live.keepWatching(); showControls(); break
        case 'closePanel': closePanel(); break
        case 'hideControls': hideControls(); break
        case 'stay': case 'backTo': goBack(); break
      }
      return true
    }
    const action = liveKeyAction(i.action, s)
    switch (action) {
      case 'pass': {
        const k = panel === 'number' ? numberKey(i.action, i.digit) : undefined
        if (k) { live.typeDigit(k); return true }
        return false
      }
      case 'swallow': return true
      case 'controls': showControls(); return true
      case 'onNow': openOnNow('last'); return true
      // Inside On now the channel keys move through it, as ▲ ▼ do.
      case 'onNowBefore': if (panel === 'onNow') focus.move('up'); else openOnNow('before'); return true
      case 'onNowAfter': if (panel === 'onNow') focus.move('down'); else openOnNow('after'); return true
      case 'guide': if (problem && !changeFailed) toGuide(); else openGuide(); return true
      case 'closePanel': closePanel(); return true
      case 'quality': openQuality(); return true
      case 'number': {
        const k = numberKey(i.action, i.digit)
        if (!k) return true
        live.clearNumber()
        live.typeDigit(k)
        openNumber()
        return true
      }
      case 'lastChannel': if (!i.repeat) toLast(); return true
      // Pausing brings the controls up, with Go live.
      case 'togglePause': if (!state.paused && !controls && !panel) showControls(); live.togglePause(); return true
      case 'play': live.resume(); return true
      case 'pause': if (!controls && !panel) showControls(); live.pause(); return true
      case 'leave': leave(); return true
      case 'keepWatching': live.keepWatching(); showControls(); return true
    }
  }
  useKeys(onKey)

  // A remote that points: moving it is a press too, and brings up the controls.
  usePointerMove(() => {
    setLastKey(Date.now())
    live.noteInput()
    if (playing && !controls && !panel && !goTo && !problem && !prompt && !recording) showControls()
  })

  const act = (a: ProblemAction) => {
    switch (a) {
      case 'retry': case 'tuneAgain': return live.retry()
      case 'guide': case 'another': return toGuide()
      case 'lower': { const q = lowerQuality(state.quality); if (q) live.setQuality(q); return }
      case 'home': return nav.openSection({ name: 'home' })
      case 'watchRecording': {
        const id = state.failure?.recordingId
        if (id) watchRecording(id, state.failure?.recordingTitle)
        return
      }
      case 'keepWatching': return live.keepWatching()
      case 'stop': return leave()
    }
  }

  const record = () => { if (onNowProgramme) setRecording(true); else showNote('This channel has no listings to record from.', 'info') }
  const tone = placeholderTone(channel?.now?.title ?? channel?.name ?? '')
  // The preview has no picture to show: the board's stand-in. On the TV the page is clear over AVPlay's plane.
  const backdrop: CSSProperties | undefined = preview || !picture ? { '--ph-a': tone[0], '--ph-b': tone[1] } as CSSProperties : undefined
  // Still watching is asked over the whole picture; the guide comes back once it is answered.
  const guideOpen = panel === 'guide' && !problem && !prompt
  const showBanner = !!channel && !problem && !prompt && (banner || controls || changing) && panel !== 'onNow' && !guideOpen
  // Under Quality's menu they stay, stepped back.
  const controlsShown = playing && controls && (!panel || panel === 'quality') && !problem && !prompt
  useKeepFocus(controlsShown && !panel && !goTo && !recording ? 'live/play' : undefined)
  // It needs the top shade, over a bright picture, with the banner as with the controls.
  const clockShown = (showBanner || controlsShown) && !(changing && changedFrom)
  const number = state.number
  const typed = number ? matchWords(state.channels, number.digits, now) : undefined
  const note = state.paused && state.pauseLeftSeconds !== undefined ? `Paused. The tuner is given back in ${Math.floor(state.pauseLeftSeconds / 60)}:${String(state.pauseLeftSeconds % 60).padStart(2, '0')}.`
    : state.note ?? (state.session?.automatic && state.session.switchStatus && state.session.switchStatus !== 'ready' ? SWITCH_WORDS[state.session.switchStatus] : undefined)
  const onNowOpen = panel === 'onNow' && (!problem || changeFailed)

  if (problem && !problem.dialog && !changeFailed) return <div className="live-player live-player--problem lp">
    <ProblemPage problem={problem} channel={channel} channels={state.channels} current={channel?.id} admin={session.isAdmin} now={now} onAction={act} onWatch={watch}/>
  </div>
  const takeoverCancel = !!state.takeover?.canCancel
  return <div className={`live-player lp${backdrop && !guideOpen ? ' live-player--backdrop' : ''}${tuning && !state.holding ? ' live-player--tuning' : ''}`} style={backdrop}>
    {(changing || changeFailed) && !guideOpen && <div className="lp-dim" aria-hidden="true"/>}
    {(showBanner || controlsShown) && <Shade at="bottom" moves={controlsShown}/>}
    {(clockShown || controlsShown) && <Shade at="top" moves={controlsShown}/>}
    {tuning && !state.holding && !guideOpen && <Tuning number={channel?.number}/>}
    {changing && changedFrom && !guideOpen && panel !== 'onNow' && <StillShowing label={channelLabel(changedFrom)}/>}
    {clockShown && <TopClock now={now} withControls={controlsShown}/>}
    {note && !problem && !guideOpen && <div className="lp-toast" role="status">{note}</div>}
    {showBanner && !controlsShown && channel && <ChannelBanner channel={channel} state={state} now={now} listings={listings} tuning={tuning}
      stayOn={changing && changedFrom ? changedFrom.number : undefined}/>}
    {controlsShown && channel && <Controls state={state} channel={channel} now={now} listings={listings} canRecord={tv.canRecord && listings && !!onNowProgramme}
      takeoverCancel={takeoverCancel} quality={qualityShort(state.quality, state.autoStep)} qualityOpen={panel === 'quality'}
      onToggle={() => live.togglePause()} onLive={() => live.goLive()} onRecord={record}
      onCancelTakeover={() => { const id = state.takeover?.recordingId; live.dismissTakeover(); if (id) cancel.mutate(id) }}
      onOnNow={() => openOnNow('last')} onGuide={listings ? openGuide : undefined} onQuality={openQuality}
      onGoTo={platform.numberKeys ? undefined : () => setGoTo(true)} onBack={leave} note={controlsNoteHere(listings, lastChannel?.number)}/>}
    {guideOpen && <div className="lp-guide">
      <Guide over={{ onClose: closePanel, onChange: change }} playing={{ live, state, preview }} canRecord={tv.canRecord} channelId={channel?.id}/>
    </div>}
    {goTo && <GoToChannelDialog channels={state.channels} initial="" now={now} onWatch={watch} onClose={closeGoTo}/>}
    {onNowOpen && <OnNowPanel channels={state.channels} current={channel?.id} last={lastChannel} listings={listings} now={now} onWatch={watch} onClose={closePanel}/>}
    {panel === 'quality' && !problem && !prompt && <QualityMenu state={state} onPick={(q) => { live.setQuality(q); closePanel() }} onClose={closePanel} onKey={onKey}/>}
    {panel === 'number' && !problem && typed && number && <GoToChannelPanel digits={number.digits} text={typed.text} match={typed.match}
      onKey={(k) => live.typeDigit(k)} onCancel={closePanel} onWatch={() => { if (live.commitNumber()) { setPanel(undefined); setControls(false) } }}/>}
    {state.takeover && !problem && !controlsShown && <TakeoverBanner at={state.session?.takeoverAt} now={now} low={guideOpen} onDismiss={() => live.dismissTakeover()}/>}
    {recording && channel && onNowProgramme && <RecordPanel channel={channel} programme={onNowProgramme} onClose={() => { setRecording(false); show('live/record') }}
      onNote={(text) => showNote(text, 'check')} onWatchRecording={(id, title) => { setRecording(false); watchRecording(id, title) }}/>}
    {prompt && !problem && <StillWatching channel={channel} onKeep={() => { live.keepWatching(); showControls() }} onStop={leave}/>}
    {changeFailed && problem && changedFrom ? !onNowOpen && <ChangeFailedDialog problem={problem} back={channelLabel(changedFrom)} number={channel?.number}
      onBack={goBack} onOnNow={() => openOnNow('last')} onRetry={() => live.retry()}/>
      : busyWhy ? <BusyDialog why={busyWhy.why} what={busyWhy.what} watchTitle={busyWhy.watch.title} onWatch={() => watchRecording(busyWhy.watch.id, busyWhy.watch.title)}
        onRecordings={() => nav.replace({ name: 'recordings' })} onBack={leave}/>
        : problem?.dialog && <ProblemDialog problem={problem} onAction={act}/>}
  </div>
}
