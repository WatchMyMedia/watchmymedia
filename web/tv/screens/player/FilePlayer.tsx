import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState, type FocusEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { liveTVRecordingQuery, preferencesQuery } from '../../../src/api/queries'
import { fileOn, movieOn, seasonOn } from '../../session/sourceQueries'
import { meOn } from '../../session/viewer'
import type { Source } from '../../session/peerRegistry'
import { AUTO } from '../../../src/lib/quality'
import type { components } from '../../../src/api/schema'
import { useFocus, useKeys, useNav, useSession } from '../../app/hooks'
import { registerPlayerVoice } from '../../app/voice'
import type { KeyInput } from '../../app/keys'
import { useKeyUp } from '../../app/keyUp'
import { recordPlaybackError } from '../../app/playbackErrors'
import { platform } from '../../platform/current'
import type { PlayRequest } from '../../app/routes'
import { useVideoSurface } from '../../app/surface'
import type { FilePlaybackState, FileRequest, Player } from '../../player'
import { PlayerChrome, type ChromeActions, type ChromeModel, type Opener } from './Chrome'
import { EpisodesPanel } from './Episodes'
import { episodeContext, episodeFile, playableEpisodes, playingEpisode, previousEpisode } from './episodeList'
import { areaOf, backAction, HIDE_CONTROLS_MS, overlayOf, PLAY_PAUSE_ID, POINTER_FOLD_MS, questionBeside, questionId, RELEASE_AFTER_MS, routeKey, SCRUBBER_ID, SeekHold, seekKey, SKIP_ID, type Overlay } from './keys'
import { adBreaksWords, episodeLine, nextTitle, otherVersion, qualityDetail, recordingLine, shortCode, tracksDetail, type PlayerKind } from './labels'
import { DETAILS_ROW, PickerPanel, type Picker } from './Pickers'
import { AdminStop, NextCard, Note, PlayError, PROMPT_FOCUS, Spinner, Starting, StillWatching } from './PlayerOverlays'
import { playbackMedia, PlayerSession, type Heading } from './playerSession'
import { useRing } from './ring'
import { atRecordingEdge } from './scrubber'
import { useSelect } from './select'
import { Slide } from './Slide'
import { playerVoice } from './voice'
import { Cues, SkipButton } from './Ticking'
import './player.css'
import { usePointerMove } from '../../app/pointer'
import { sceneAskCount, type SceneAsk, type SceneQuestion } from '../../../src/api/ai'
import { SCENE_QUESTIONS } from '../../../src/lib/ai/scene'
import { ScenePanel, type ScenePointer } from '../ai/Scene'
import { useFeature } from '../ai/useAI'

type Episode = components['schemas']['Episode']

/** What the screen draws from, without the position and the countdowns, which only the small parts read. */
function modelOf(s: FilePlaybackState) {
  return {
    phase: s.phase, request: s.request, title: s.title, stream: s.stream, mode: s.mode, video: s.video,
    audio: s.audio, quality: s.quality, note: s.note, trickplay: s.trickplay, recording: s.recording,
    subtitles: { options: s.subtitles.options, selected: s.subtitles.selected, online: s.subtitles.online, timing: s.subtitles.timing },
    sound: s.sound,
    skipId: s.skip?.segmentId,
    next: s.next && { episode: s.next.episode, heading: s.next.heading },
    askStillWatching: s.askStillWatching, adminStop: s.adminStop, error: s.error, failure: s.failure, exited: s.exited,
    segments: s.segments, upNext: s.upNext,
    scrubbing: !!s.scrub, holding: !!s.scrub?.holding,
    writtenMinutes: s.recording?.now ? Math.floor(s.durationMs / 60_000) : undefined,
    durationMs: Math.floor(s.durationMs / 60_000) * 60_000,
  }
}

/** Quality's menu, a panel at the side, or the answer to a question about the scene. */
type Panel = Picker | 'episodes' | 'scene'

/** The focused element's id, read when a key comes (focus events can lag a hidden page). */
const focusedId = () => (document.activeElement as HTMLElement | null)?.dataset?.focus
/** The questions about the scene, in the order drawn. */
const QUESTION_IDS = SCENE_QUESTIONS.map((q) => questionId(q.id))
/** Focus is on the questions about the scene or their icon. */
const inQuestions = (id: string | undefined) => { const area = areaOf(id); return area === 'questions' || area === 'icon' }

const waiting = (phase: FilePlaybackState['phase']) => phase === 'loading' || phase === 'buffering'

/** The time a key came, for telling a held seek from a quick press (read in the key handlers, never while drawing). */
const keyTime = () => performance.now()

/**
 * Files, recordings and trailer files over the engine's
 * FilePlayback. One play per screen: it starts when the
 * screen opens and stops when it goes, and the page is see-through over the
 * video while it shows.
 */
export function FilePlayer({ play, request, player, source }: { play: PlayRequest; request: FileRequest; player: Player; source: Source }) {
  const session = useSession()
  const nav = useNav()
  const focus = useFocus()
  // Another server's copy plays from that server, through its own client: its progress is kept there.
  const [ps] = useState(() => new PlayerSession(session, player, source))
  const [hold] = useState(() => new SeekHold())
  const playback = ps.controller
  const m = useSelect(playback, modelOf)

  const [controls, setControls] = useState(true)
  const [panel, setPanel] = useState<Panel>()
  const [serial, setSerial] = useState(0)
  const [focusId, setFocusId] = useState<string>()
  const [shown, setShown] = useState(m.request)
  // Whether this play has got going: until then the screen says where it starts, with Cancel.
  const [started, setStarted] = useState<FileRequest>()
  const leaving = useRef(false)
  const wanted = useRef<string>(undefined)
  // The question asked about the scene, while its answer is open; the control ▲ left for the questions.
  const [scene, setScene] = useState<SceneAsk>()
  const leftFor = useRef<string>(undefined)
  // The questions are out of their icon: ▲ brought them, or LG's pointer rests on them ('in') or has just
  // left them ('leaving', for POINTER_FOLD_MS). While the pointer holds them out, focus may be elsewhere.
  const [questionsOut, setQuestionsOut] = useState(false)
  const pointerAt = useRef<'in' | 'leaving'>(undefined)
  const foldTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const quietTimer = useRef<ReturnType<typeof setTimeout>>(undefined)

  // The person's skip, autoplay and subtitle settings; the play starts without waiting for them.
  const preferences = useQuery(preferencesQuery)
  useEffect(() => { ps.setPreferences(preferences.data) }, [ps, preferences.data])
  // The person's highest quality on the play's server, where Quality stops (API level 38).
  const me = useQuery(meOn(source))
  useEffect(() => { ps.setMaxQuality(me.data?.maxQuality) }, [ps, me.data])

  useEffect(() => {
    ps.start(play, request)
    return () => { clearTimeout(quietTimer.current); clearTimeout(foldTimer.current); ps.release() }
  }, [ps, play, request])

  // Hidden (Home, another app): report it closed and let the decoder go; back, paused where it was.
  useEffect(() => {
    const onVisibility = () => { if (document.hidden) playback.suspend(); else playback.restore() }
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  }, [playback])

  useVideoSurface()
  useRing()
  const busy = m.phase === 'playing' || waiting(m.phase)
  useEffect(() => busy ? platform.holdScreenSaver() : undefined, [busy])

  // The play moved on (the next episode, or one from the Episodes panel): the controls show, and a panel closes.
  if (m.request !== shown) {
    setShown(m.request)
    setControls(true)
    setPanel(undefined)
    setQuestionsOut(false)
  }
  if (m.request && started !== m.request && (m.phase === 'playing' || m.phase === 'paused' || m.phase === 'ended' || m.phase === 'error')) setStarted(m.request)
  const starting = !!m.request && started !== m.request && waiting(m.phase)

  // What the file is: an episode's show and season (the Episodes panel, Previous), a trailer's movie, a recording's channel.
  const fileId = m.request?.kind === 'file' ? m.request.fileId : undefined
  const qc = useQueryClient()
  const file = useQuery({ ...fileOn(source, fileId ?? 0), enabled: fileId !== undefined })
  const context = fileId !== undefined ? episodeContext(file.data) : undefined
  const season = useQuery({ ...seasonOn(source, context?.showId ?? 0, context?.season ?? 0), enabled: !!context })
  const episodes = playableEpisodes(season.data?.episodes)
  const previous = previousEpisode(episodes, fileId)
  const movie = useQuery({ ...movieOn(source, play.kind === 'trailer' ? play.movieId : 0), enabled: play.kind === 'trailer' })
  // When a file can't play: its movie's other versions, to offer one that may.
  const failedMovie = useQuery({ ...movieOn(source, file.data?.movieId ?? 0), enabled: !!file.data?.movieId && m.phase === 'error' })
  const recording = useQuery({ ...liveTVRecordingQuery(play.kind === 'recording' ? play.id : ''), enabled: play.kind === 'recording' })

  const kind: PlayerKind = m.request?.kind === 'recording' ? 'recording' : m.request?.kind === 'trailer' ? 'trailer' : context ? 'episode' : 'file'
  const heading = headingFor(ps.heading(m), kind, {
    episode: context && playingEpisode(episodes, fileId), context,
    movieTitle: movie.data?.title, recording: recording.data,
  })

  const panelOpen = panel === 'episodes' ? !!context && fileId !== undefined : panel === 'scene' ? !!scene && fileId !== undefined : !!panel
  // Questions about the scene (API level 44): a file or an episode from this server, when the server says they are the person's.
  const sceneOn = useFeature('scene') && !source.peer && fileId !== undefined && (kind === 'episode' || kind === 'file')
  // Each failure the player gives up on goes in the TV's list (Settings › About), as facts only.
  const recordFailure = useEffectEvent((failure: NonNullable<FilePlaybackState['failure']>) => recordPlaybackError({ media: playbackMedia(kind), ...failure }))
  useEffect(() => { if (m.failure) recordFailure(m.failure) }, [m.failure])

  const overlay: Overlay = overlayOf(m, panelOpen)
  // An answer is read on its own; under Quality's menu and the other panels the controls stay, stepped back.
  const overControls = overlay === 'panel' && panel !== 'scene' ? panel : undefined
  const chromeVisible = controls && !starting && (overlay === 'none' || !!overControls)
  // The controls are what the keys work: nothing is over them.
  const controlsOn = chromeVisible && overlay === 'none'
  const skipShown = !!m.skipId && overlay === 'none' && !(m.scrubbing && m.trickplay)

  const leave = () => {
    if (leaving.current) return
    leaving.current = true
    void ps.stop()
    nav.back()
  }
  // The play ended by itself (the end, a trailer's end, a skip to the end): back to where it was opened.
  const ended = useEffectEvent(leave)
  useEffect(() => { if (m.exited && !m.adminStop) ended() }, [m.exited, m.adminStop])

  const showControls = (to = PLAY_PAUSE_ID) => {
    if (!controls) wanted.current = focusedId() === SKIP_ID && skipShown ? SKIP_ID : to
    setControls(true)
  }
  /** The pointer's hold on the questions ends: a key took over, or they went. */
  const letPointerGo = () => {
    clearTimeout(foldTimer.current)
    pointerAt.current = undefined
  }
  const hideControls = () => {
    setControls(false)
    // The questions fold with the controls: they show again folded.
    letPointerGo()
    setQuestionsOut(false)
    if (skipShown) wanted.current = SKIP_ID
  }
  /** The questions come out of their icon and focus lands on one: from the controls the one asked last, from the icon the first. */
  const openQuestions = (first: boolean) => {
    const from = focusedId()
    if (!inQuestions(from)) leftFor.current = from
    const id = questionId(first ? 'who' : scene?.question ?? 'who')
    setQuestionsOut(true)
    // Already out (from the icon): there now. Else once they are drawn.
    if (!focus.focusId(id)) wanted.current = id
  }
  /** The questions fold into their icon; focus that was on them goes back to the control ▲ left, else Play/Pause. */
  const foldQuestions = () => {
    letPointerGo()
    setQuestionsOut(false)
    if (inQuestions(focusedId()) && (!leftFor.current || !focus.focusId(leftFor.current))) focus.focusId(PLAY_PAUSE_ID)
  }
  // LG's pointer resting on the icon or its questions brings them out; a second after it leaves them, they fold.
  const scenePointer: ScenePointer | undefined = platform.pointer ? {
    enter: () => {
      if (pointerAt.current === 'in') return
      clearTimeout(foldTimer.current)
      pointerAt.current = 'in'
      if (questionsOut) return
      const from = focusedId()
      if (!inQuestions(from)) leftFor.current = from
      setQuestionsOut(true)
    },
    leave: () => {
      clearTimeout(foldTimer.current)
      pointerAt.current = 'leaving'
      foldTimer.current = setTimeout(() => { if (pointerAt.current === 'leaving') foldQuestions() }, POINTER_FOLD_MS)
    },
  } : undefined
  const hideLater = useEffectEvent(hideControls)
  const autoHide = controlsOn && m.phase === 'playing' && !m.holding
  useEffect(() => {
    if (!autoHide) return
    const timer = setTimeout(hideLater, HIDE_CONTROLS_MS)
    return () => clearTimeout(timer)
  }, [autoHide, serial])

  // Focus: what a key asked for, once drawn; an overlay's first button when it comes; Skip when it appears.
  // Never while the screen first draws: the shell gives it its focus memory after its children's effects,
  // so a focus now would be written into the screen below's memory. The shell's own restore focuses Play/Pause.
  const mounted = useRef(false)
  useEffect(() => { mounted.current = true }, [])
  useLayoutEffect(() => {
    if (!mounted.current) return
    const id = wanted.current
    if (!id) return
    wanted.current = undefined
    focus.focusId(id)
  })
  useLayoutEffect(() => {
    if (!mounted.current) return
    if (overlay === 'next') focus.focusId('next/play')
    else if (overlay === 'still' || overlay === 'message') focus.focusId(PROMPT_FOCUS)
  }, [overlay, focus])
  // While it starts, Cancel holds focus; once it plays, Play/Pause.
  // (Not as the screen first draws: the shell's own restore finds Cancel then, by its autofocus.)
  useLayoutEffect(() => {
    if (!mounted.current) return
    if (starting) focus.focusId(STARTING_ID)
    else if (controlsOn && focusedId() === undefined) focus.focusId(PLAY_PAUSE_ID)
  }, [starting, focus]) // eslint-disable-line react-hooks/exhaustive-deps
  // Skip takes focus as a segment's button comes, not each time it shows again after a seek.
  useLayoutEffect(() => {
    if (mounted.current && m.skipId !== undefined && skipShown) focus.focusId(SKIP_ID)
  }, [m.skipId, focus]) // eslint-disable-line react-hooks/exhaustive-deps
  // Focus never rests on nothing while there is something to hold it: Skip, else Play/Pause.
  useLayoutEffect(() => {
    if (!mounted.current || (document.activeElement !== document.body && document.activeElement !== null)) return
    if (skipShown) focus.focusId(SKIP_ID)
    else if (controlsOn) focus.focusId(PLAY_PAUSE_ID)
  }, [skipShown, controlsOn, focus])
  useLayoutEffect(() => { if (mounted.current && m.request) focus.focusId(PLAY_PAUSE_ID) }, [m.request, focus])

  const commit = () => { clearTimeout(quietTimer.current); playback.commitScrub() }
  useKeyUp((action) => { if (hold.up(action)) commit() })

  /**
   * Return closed a panel: focus goes back to the control that opened it (the
   * answer's, to its question, out again, still paused); Stream details goes
   * back to Quality's menu, on its row there.
   */
  const closePanel = () => {
    if (panel === 'details') { wanted.current = DETAILS_ROW; setPanel('quality'); return }
    if (panel && controls) wanted.current = panel === 'scene' ? scene && questionId(scene.question) : panel
    if (panel === 'scene' && controls) setQuestionsOut(true)
    setPanel(undefined)
  }

  /** A question about the scene: the picture pauses where it is and the answer opens at the side. */
  const askScene = (question: SceneQuestion, again = false) => {
    if (fileId === undefined) return
    const s = playback.snapshot()
    if (s.scrub) { hold.cancel(); playback.cancelScrub() }
    playback.pause()
    // Another question from the open answer is about the same moment.
    const positionMs = scene && panel === 'scene' ? scene.positionMs : playback.snapshot().positionMs
    // An answer kept for this question at this moment is shown, not asked for again; Ask again asks anew.
    setScene({ question, positionMs, n: sceneAskCount(qc, fileId, { question, positionMs }, again) })
    setPanel('scene')
    // Asking folds them; Return from the answer brings them out again on its question.
    letPointerGo()
    setQuestionsOut(false)
  }
  /** Resume: the answer closes, the picture plays on and the controls go. */
  const resumeScene = () => {
    setPanel(undefined)
    playback.resume()
    hideControls()
  }

  const playEpisode = (e: Episode, showTitle: string, number: number) => {
    const id = episodeFile(e)
    if (id === undefined) return
    setPanel(undefined)
    wanted.current = PLAY_PAUSE_ID
    ps.playEpisode(id, { title: showTitle || heading.title, line: episodeLine(number, e.number, e.title) })
  }

  const onKey = (input: KeyInput): boolean => {
    playback.noteInput()
    // A key hides LG's pointer, and with it what the pointer showed over the bar, and the questions it held
    // out: kept out only while focus is on them.
    playback.hoverAt(undefined)
    if (pointerAt.current) {
      letPointerGo()
      if (!inQuestions(focusedId())) setQuestionsOut(false)
    }
    setSerial((n) => n + 1)
    const s = playback.snapshot()
    const over = overlayOf(s, panelOpen)
    // Starting: Return or Stop cancels and leaves; OK presses Cancel; nothing else does anything yet.
    if (starting && over === 'none') {
      if (input.action === 'back' || input.action === 'stop') { leave(); return true }
      return input.action !== 'ok'
    }
    if (input.action === 'back') {
      switch (backAction(over, controls, hold.holding || !!s.scrub?.holding, areaOf(focusedId()))) {
        case 'leave': leave(); break
        case 'fold': foldQuestions(); break
        case 'keepWatching': playback.keepWatching(); break
        case 'watchCredits': playback.watchCredits(); setControls(false); break
        case 'cancelScrub': hold.cancel(); playback.cancelScrub(); break
        case 'hideControls': hideControls(); break
        case 'closePanel': closePanel(); break
      }
      return true
    }
    const area = areaOf(focusedId())
    const action = routeKey(input.action, { overlay: over, controls, area, hasNext: !!s.upNext, hasPrevious: !!previous, questions: sceneOn && !s.scrub })
    switch (action.kind) {
      case 'pass': return false
      case 'swallow': return true
      case 'show': showControls(); return true
      case 'toControls':
        // From the questions or their icon, they fold, back to the control ▲ left; from the bar, Play/Pause.
        if (inQuestions(focusedId())) foldQuestions()
        else focus.focusId(PLAY_PAUSE_ID)
        return true
      case 'toQuestions':
        openQuestions(!!action.first)
        return true
      case 'along': {
        const id = questionBeside(QUESTION_IDS, focusedId(), action.direction)
        if (id) focus.focusId(id)
        return true
      }
      case 'seek': {
        const key = seekKey(input.action)
        if (!key) return true
        if (hold.down(key, action.direction, keyTime()) === 'begin') playback.beginScrub(action.direction)
        else playback.scrubStep(action.direction)
        clearTimeout(quietTimer.current)
        quietTimer.current = setTimeout(() => { if (hold.quiet(keyTime())) commit() }, RELEASE_AFTER_MS + 50)
        if (over === 'none' && area !== 'scrubber') wanted.current = SCRUBBER_ID
        setControls(true)
        return true
      }
      case 'toggle':
        // While seeking, OK plays from the target.
        if (s.scrub) { hold.cancel(); commit(); return true }
        playback.togglePause()
        if (over === 'none') showControls()
        return true
      case 'play': playback.resume(); return true
      case 'pause':
        playback.pause()
        if (over === 'none') showControls()
        return true
      case 'next': playback.playNext(); return true
      case 'previous': if (previous) playEpisode(previous, season.data?.show.title ?? '', context?.season ?? 0); return true
      case 'keepWatching': playback.keepWatching(); return true
      case 'leave': leave(); return true
    }
  }
  useKeys(onKey, overlay !== 'panel')
  // Voice commands (Bixby) do what the remote's keys and the player's controls do, as the player is now.
  const voiceNow = useEffectEvent(() => {
    const s = playback.snapshot()
    return playerVoice({
      playback, state: s, overlay: overlayOf(s, panelOpen), starting,
      previous: () => { if (!previous) return false; playEpisode(previous, season.data?.show.title ?? '', context?.season ?? 0); return true },
      showControls: () => { playback.noteInput(); setSerial((n) => n + 1); showControls() },
      languages: ps.subtitleLanguages(),
    })
  })
  useEffect(() => registerPlayerVoice(() => voiceNow()), [])
  // A remote that points: moving it is a press too, and brings up the controls.
  usePointerMove(() => {
    playback.noteInput()
    setSerial((n) => n + 1)
    if (!starting && overlayOf(playback.snapshot(), panelOpen) === 'none') showControls()
  })

  const actions: ChromeActions = {
    back: leave,
    // A press and release, as ◀ ▶ are: quick presses add up to one seek.
    step: (direction) => { playback.beginScrub(direction); playback.commitScrub() },
    togglePause: () => playback.togglePause(),
    goToNow: () => { playback.goToNow(); wanted.current = SCRUBBER_ID },
    open: (opener: Opener) => setPanel(opener),
    playNext: () => playback.playNext(),
    ask: askScene,
    openQuestions: () => openQuestions(true),
    scenePointer,
  }
  const model: ChromeModel = {
    kind, heading,
    playing: m.phase === 'playing' || waiting(m.phase),
    recordingMs: m.writtenMinutes === undefined ? undefined : m.writtenMinutes * 60_000,
    goToNow: !!m.recording?.goToNow, atEdge: atRecordingEdge(m.recording),
    episodes: context && season.data ? `Season ${context.season}` : undefined,
    tracks: m.audio.options.length || m.subtitles.options.length || m.subtitles.online?.available ? tracksDetail(m.audio, m.subtitles) : undefined,
    quality: qualityDetail(m.quality),
    next: m.upNext && nextTitle(m.upNext),
    foot: kind === 'recording' ? adBreaksWords(m.segments, !!m.recording?.now) : undefined,
    seeking: m.scrubbing, scrubberFocused: focusId === SCRUBBER_ID,
    questions: sceneOn, questionsOut,
    questionFocused: areaOf(focusId) === 'questions',
    open: overControls, titleOnly: !chromeVisible, paused: !!overControls && m.phase === 'paused', moves: !!started,
  }
  const onFocus = (e: FocusEvent) => {
    const id = (e.target as HTMLElement).dataset.focus
    setFocusId(id)
    // Focus that leaves the questions (Skip coming, a seek to the bar) folds them, unless the pointer holds them out.
    if (questionsOut && !pointerAt.current && !inQuestions(id)) setQuestionsOut(false)
  }
  const onBlur = () => setFocusId(undefined)
  const retry = () => { if (m.stream) playback.resume(); else if (m.request) void playback.play(m.request) }
  const backTo = kind === 'trailer' ? 'Back to the movie' : 'Go back'
  // Another version of what failed: the movie's other files, or the episode's.
  const playingEp = context ? playingEpisode(episodes, fileId) : undefined
  const other = fileId === undefined || kind === 'trailer' ? undefined
    : otherVersion(kind === 'episode' ? playingEp?.files : failedMovie.data?.files, fileId)
  const playOther = () => { if (other) ps.playVersion(other.fileId, heading, playback.snapshot().positionMs) }
  // The line at the foot while the credits roll: the show and the episode, short.
  const creditsWhat = context ? [shortCode(context.season, context.episode), playingEp?.title].filter(Boolean).join(' · ') : heading.line

  /** Keys while a panel is open: the viewer is there, and Play/Pause works under it. */
  const onPanelKey = (input: KeyInput): boolean => {
    playback.noteInput()
    const action = routeKey(input.action, { overlay: 'panel', controls, area: 'root', hasNext: false, hasPrevious: false })
    if (action.kind === 'toggle') { playback.togglePause(); return true }
    if (action.kind === 'play') { playback.resume(); return true }
    if (action.kind === 'pause') { playback.pause(); return true }
    if (action.kind === 'leave') { leave(); return true }
    return action.kind === 'swallow'
  }
  /** Keys while the answer is open: the remote's Play resumes, as Resume does; Pause keeps it paused. */
  const onSceneKey = (input: KeyInput): boolean => {
    if (input.action === 'playPause' || input.action === 'play') { playback.noteInput(); resumeScene(); return true }
    return onPanelKey(input)
  }
  // The subtitles showing, whose language the answer reads first.
  const subtitleLanguage = m.subtitles.options.find((o) => o.id === m.subtitles.selected)?.language

  return <div className="pl" onFocus={onFocus} onBlur={onBlur}>
    <Cues playback={playback} raised={chromeVisible || overlay === 'next'} beside={overlay === 'panel' && panel === 'tracks'}/>
    {(chromeVisible || overlay === 'panel' || overlay === 'still' || overlay === 'message' || starting) && <PlayerChrome playback={playback} model={model} actions={actions}/>}
    {overlay === 'panel' && !overControls && <Slide how="dim" className="pc-dim pc-dim--deep" aria-hidden="true"/>}
    {skipShown && <SkipButton playback={playback}/>}
    {controlsOn && kind === 'recording' && model.atEdge && !skipShown && <div className="pl-atnow" role="status"><span className="pl-dot pl-dot--live"/>At now. More plays as it records.</div>}
    {overlay === 'next' && m.next && <NextCard playback={playback} episode={m.next.episode} title={heading.title} line={creditsWhat}/>}
    {starting && overlay === 'none' && <Starting startMs={m.request && 'startMs' in m.request ? m.request.startMs : undefined} durationMs={m.durationMs} recording={kind === 'recording' && !!m.recording?.starting} onCancel={leave}/>}
    {!starting && waiting(m.phase) && overlay !== 'message' && overlay !== 'still' && <Spinner automatic={m.quality.id === AUTO}/>}
    {m.note && (overlay === 'none' || overlay === 'next') && <Note text={m.note}/>}
    {overlay === 'still' && <StillWatching title={m.upNext?.showTitle ?? heading.title} onKeep={() => playback.keepWatching()} onStop={leave}/>}
    {overlay === 'message' && (m.adminStop
      ? <AdminStop message={m.adminStop.message} onOk={leave}/>
      : <PlayError message={m.error ?? 'Playback couldn’t start. Try again.'} other={other?.label} backLabel={backTo} onOther={playOther} onRetry={retry} onBack={leave}/>)}
    {overlay === 'panel' && panel === 'episodes' && context && fileId !== undefined &&
      <EpisodesPanel playback={playback} context={context} fileId={fileId} onPlay={playEpisode} onClose={closePanel} onKey={onPanelKey}/>}
    {overlay === 'panel' && panel === 'scene' && scene && fileId !== undefined &&
      <ScenePanel fileId={fileId} ask={scene} episodeId={playingEp?.id} subtitleLanguage={subtitleLanguage}
        onAsk={askScene} onAgain={() => askScene(scene.question, true)} onResume={resumeScene} onClose={closePanel} onKey={onSceneKey}/>}
    {overControls && overControls !== 'episodes' &&
      <PickerPanel picker={overControls} state={m} playback={playback} onDetails={() => setPanel('details')} onClose={closePanel} onKey={onPanelKey}/>}
  </div>
}

/** The id of Cancel while a play starts. */
const STARTING_ID = 'starting/cancel'

/** The heading, with what the route didn't say filled in from the library: an episode's line in words, a trailer's movie, a recording's channel and times. */
function headingFor(h: Heading, kind: PlayerKind, o: {
  episode?: Episode; context?: { season: number; episode: number }; movieTitle?: string
  recording?: components['schemas']['LiveTVRecording']
}): Heading {
  if (kind === 'trailer') return o.movieTitle && o.movieTitle !== h.title ? { title: h.title, line: o.movieTitle } : h
  if (kind === 'recording') return o.recording ? { title: h.title, line: recordingLine(o.recording) } : h
  if (kind === 'episode' && o.context) return { title: h.title, line: episodeLine(o.context.season, o.context.episode, o.episode?.title ?? '') }
  return h
}
