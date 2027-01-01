import { useLayoutEffect, useRef } from 'react'
import type { FilePlayback } from '../../player'
import { PLAY_PAUSE_ID } from './keys'
import { recordingLabel, type PlayerKind } from './labels'
import { ScrubberRow, SeekHints, WallClock } from './Ticking'
import type { Heading } from './playerSession'
import { platform } from '../../platform/current'
import type { SceneQuestion } from '../../../src/api/ai'
import { SceneIcon, SceneUpHint, type ScenePointer } from '../ai/Scene'
import { Control, PointerBack, RingSpot } from './Control'
import { onceDrawn } from './drawn'
import type { SlideName } from './motion'
import { boxOf, pagePixel } from './ring'
import { Shade, Slide } from './Slide'

// The controls over the video, for files, recordings and trailer files:
// the title and its line at the top left, the clock at the top right; at
// the foot the time, what is left and when it ends over a bar that marks
// the intro and the credits, then Back 10, Pause and Forward 10, and the
// panels' controls, each with its name and what it is set to. Nothing
// technical is on it: how the stream plays is in Quality's Stream details.
// The bar reads the position itself; the rest redraws only on a change.

export type Opener = 'episodes' | 'tracks' | 'quality'

export type ChromeModel = {
  kind: PlayerKind
  heading: Heading
  playing: boolean
  /** A recording still recording: the red label, written so far. */
  recordingMs?: number
  goToNow: boolean
  /** At a growing recording's edge: forward can't go further. */
  atEdge: boolean
  /** The season to choose an episode from ("Season 3"), for an episode. */
  episodes?: string
  /** Audio and subtitles' detail ("English, off"), when there is a choice. */
  tracks?: string
  quality: string
  /** The next episode's name, when there is one. */
  next?: string
  /** The recording's line under the controls (its ad breaks). */
  foot?: string
  seeking: boolean
  scrubberFocused: boolean
  /**
   * The questions about the scene at the top (API level 44), folded into
   * their icon; whether they are out beside it, and whether one of them has
   * focus.
   */
  questions?: boolean
  questionsOut?: boolean
  questionFocused?: boolean
  /** What is open over the controls: Quality's menu, a panel at the side, or Quality's Stream details there. */
  open?: Opener | 'details'
  /** Under a prompt, an answer or the starting view: the title alone. */
  titleOnly?: boolean
  /** The title's line says it is paused, while a panel is over the picture. */
  paused?: boolean
  /** This player's first play has begun: from then on the controls slide. Until it has, nothing moves over it. */
  moves: boolean
}

export type ChromeActions = {
  back(): void
  step(direction: 1 | -1): void
  togglePause(): void
  goToNow(): void
  open(opener: Opener): void
  playNext(): void
  /** A question about the scene: the picture pauses and the answer opens at the side. */
  ask(question: SceneQuestion): void
  /** OK or a click on the questions' icon: they come out with focus on the first. */
  openQuestions(): void
  /** LG's pointer over the icon and its questions. */
  scenePointer?: ScenePointer
}

/** The title and the line under it, top left; a recording still recording says so beside it. */
function TitleBlock({ heading, paused, recordingMs, how }: { heading: Heading; paused?: boolean; recordingMs?: number; how?: SlideName }) {
  const line = [heading.line, paused ? 'paused' : undefined].filter(Boolean).join(' · ')
  return <Slide as="header" how={how} className="pl-title">
    <div className="pl-title__text">
      <h1 className="pl-title__name">{heading.title}</h1>
      {line && <p className="pl-title__line">{line}</p>}
    </div>
    {recordingMs !== undefined && <span className="pl-rec" role="status"><span className="pl-dot"/>{recordingLabel(recordingMs)}</span>}
  </Slide>
}

/** How far a recording still recording can go: Forward 10 says so when it can't. */
const EDGE_WHY = 'That’s as far as it has recorded so far.'

/** The side panels' widths in rem: Stream details' and Audio and subtitles', and the Episodes panel's (tokens.css). */
const PANEL_REM = { tracks: 47.5, details: 47.5, episodes: 60 }

/**
 * Beside a panel the bar and the controls step back with the picture, and a
 * control the panel would cut in half isn't drawn. Both are marked as the
 * panel's first frame is drawn, so what it covers has nothing to fade.
 * `words` are what the row's controls say, which is what moves them.
 */
function useBeside(row: { current: HTMLElement | null }, panel: keyof typeof PANEL_REM | undefined, words: string) {
  useLayoutEffect(() => {
    const controls = row.current, foot = controls?.parentElement
    if (!panel || !controls || !foot) return
    let open = true, cut: HTMLElement[] = []
    onceDrawn(() => {
      if (!open) return
      const edge = window.innerWidth - PANEL_REM[panel] * 16 * pagePixel() - boxOf(controls).x
      cut = [...controls.querySelectorAll<HTMLElement>('.pc')].filter((c) => c.offsetLeft + c.offsetWidth > edge)
      return () => {
        foot.setAttribute('data-beside', '')
        for (const c of cut) c.setAttribute('data-cut', '')
      }
    })
    return () => {
      open = false
      foot.removeAttribute('data-beside')
      for (const c of cut) c.removeAttribute('data-cut')
    }
  }, [row, panel, words])
}

export function PlayerChrome({ playback, model, actions }: { playback: FilePlayback; model: ChromeModel; actions: ChromeActions }) {
  const { open, titleOnly, seeking } = model
  const row = useRef<HTMLDivElement>(null)
  useBeside(row, open === 'quality' ? undefined : open, [model.tracks, model.episodes, model.quality, model.next, model.goToNow].join())
  const how = (name: SlideName) => (model.moves ? name : undefined)
  const sidePanel = !!open && open !== 'quality'
  // Stream details comes from Quality's menu, which had them step back already.
  const behindMenu = open === 'quality' || open === 'details'
  // Everything keeps its place among its siblings, so the title and its shade stay as the rest comes and goes.
  return <>
    <Shade at="top" moves={model.moves}/>
    {!titleOnly && <Shade at="bottom" moves={model.moves}/>}
    {sidePanel && <Slide how="dim" className="pc-dim" aria-hidden="true"/>}
    {!titleOnly && platform.pointer && <Slide how={how('back')} className="pl-back"><PointerBack onPress={actions.back}/></Slide>}
    <TitleBlock heading={model.heading} recordingMs={titleOnly ? undefined : model.recordingMs} paused={model.paused} how={how('title')}/>
    {!titleOnly && <>
      <Slide as="span" how={how('clock')} className="pl-clock"><WallClock/></Slide>
      {model.questions && !seeking && <SceneIcon out={!!model.questionsOut} questionFocused={!!model.questionFocused} back={sidePanel}
        onAsk={actions.ask} onIcon={actions.openQuestions} pointer={actions.scenePointer}/>}
      <Slide as="section" how={how('foot')} className={`pl-foot${behindMenu ? ' pl-foot--back' : ''}`} aria-label="Playback">
        {seeking && <SeekHints playback={playback}/>}
        <ScrubberRow playback={playback} focused={model.scrubberFocused}/>
        <div ref={row} className={`pc-row${behindMenu || seeking ? ' pc-row--back' : ''}`} data-group="transport" data-row data-wheel-rows inert={seeking && model.scrubberFocused}>
          <Control id="back10" look="coin" icon="back10" label="Back 10 seconds" tip onPress={() => actions.step(-1)}/>
          <Control id={PLAY_PAUSE_ID} look="disc" main icon={model.playing ? 'pause' : 'play'} label={model.playing ? 'Pause' : 'Play'} autoFocus onPress={actions.togglePause}/>
          <Control id="forward10" look="coin" icon="fwd10" label="Forward 10 seconds" tip disabled={model.atEdge} why={EDGE_WHY} onPress={() => actions.step(1)}/>
          {model.goToNow && <Control id="goToNow" icon="next" name="Go live" onPress={actions.goToNow}/>}
          <span className="pc-row__fill"/>
          {model.tracks && <Control id="tracks" icon="cc" name="Audio and subtitles" value={model.tracks} open={open === 'tracks'} onPress={() => actions.open('tracks')}/>}
          {model.episodes && <Control id="episodes" icon="episodes" name="Episodes" value={model.episodes} open={open === 'episodes'} onPress={() => actions.open('episodes')}/>}
          <Control id="quality" icon="sliders" name="Quality" value={model.quality} open={open === 'quality' || open === 'details'} onPress={() => actions.open('quality')}/>
          {model.next && <Control id="next" icon="next" end name="Next episode" value={model.next} onPress={actions.playNext}/>}
          <RingSpot/>
        </div>
        {model.foot && <p className="pl-footline">{model.foot}</p>}
        {model.questions && <SceneUpHint off={!!model.questionsOut || seeking || !!open}/>}
      </Slide>
    </>}
  </>
}
