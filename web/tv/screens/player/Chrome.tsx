import type { ReactNode } from 'react'
import type { FilePlayback } from '../../player'
import { showNote } from '../../ui/notes'
import { PLAY_PAUSE_ID } from './keys'
import { recordingLabel, type PlayerKind } from './labels'
import { ScrubberRow, SeekHints, WallClock } from './Ticking'
import type { Heading } from './playerSession'
import { platform } from '../../platform/current'
import { Icon, Tip, type IconName } from '../../ui/Icon'
import type { SceneQuestion } from '../../../src/api/ai'
import { SceneIcon, SceneUpHint, type ScenePointer } from '../ai/Scene'

// The controls over the video, for files, recordings and trailer files:
// the title and its line at the top left, the clock at the top right; at
// the foot the time, what is left and when it ends over a bar that marks
// the intro and the credits, then Back 10, Pause and Forward 10, and the
// panels' buttons. Nothing technical is on it: how the stream plays is in
// Quality's Stream details. The bar reads the position itself; the rest
// redraws only on a change.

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
  /** An episode with a season to choose from. */
  episodes: boolean
  /** Audio and subtitles' detail ("English, off"), when there is a choice. */
  tracks?: string
  quality: string
  /** There is a next episode. */
  next: boolean
  /** The recording's line under the controls (its ad breaks). */
  foot?: string
  seeking: boolean
  scrubberFocused: boolean
  /**
   * The questions about the scene at the top (API level 44), folded into
   * their icon; whether they are out beside it, and whether one of them, or
   * the icon, has focus.
   */
  questions?: boolean
  questionsOut?: boolean
  questionFocused?: boolean
  iconFocused?: boolean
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
export function TitleBlock({ heading, paused, dim, recordingMs }: { heading: Heading; paused?: boolean; dim?: boolean; recordingMs?: number }) {
  const line = [heading.line, paused ? 'paused' : undefined].filter(Boolean).join(' · ')
  return <header className={`pl-title${dim ? ' pl-title--dim' : ''}`}>
    <div className="pl-title__text">
      <h1 className="pl-title__name">{heading.title}</h1>
      {line && <p className="pl-title__line">{line}</p>}
    </div>
    {recordingMs !== undefined && <span className="pl-rec" role="status"><span className="pl-dot"/>{recordingLabel(recordingMs)}</span>}
  </header>
}

/**
 * A transport button: round with a picture, the big Pause, or a pill with its
 * picture, its name and the choice it holds ("Quality Automatic"). A picture
 * alone shows its name above it while it has focus.
 */
function Control({ id, icon, iconAfter, text, detail, label, onPress, kind = 'pill', disabled, why, autoFocus, children }: {
  id: string; icon?: IconName; iconAfter?: IconName; text?: string; detail?: string; label?: string; onPress(): void
  /** Dimmed and still focusable; OK says `why`. */
  disabled?: boolean; why?: string
  kind?: 'pill' | 'round' | 'big'; autoFocus?: boolean; children?: ReactNode
}) {
  const press = disabled ? () => { if (why) showNote(why, 'info') } : onPress
  return <button type="button" data-focus={id} data-autofocus={autoFocus || undefined} aria-disabled={disabled || undefined} aria-label={label}
    className={`pl-btn pl-btn--${kind}`} onClick={press}>
    {icon && <Icon name={icon}/>}
    {children}{text}
    {detail && <small>{detail}</small>}
    {iconAfter && <Icon name={iconAfter}/>}
    {kind !== 'pill' && label && <Tip place={id === 'back10' ? 'above-start' : 'above'}>{label}</Tip>}
  </button>
}

/** How far a recording still recording can go: Forward 10 says so when it can't. */
const EDGE_WHY = 'That’s as far as it has recorded so far.'

export function PlayerChrome({ playback, model, actions }: { playback: FilePlayback; model: ChromeModel; actions: ChromeActions }) {
  return <>
    <div className="pl-shade pl-shade--top"/>
    <div className="pl-shade pl-shade--bottom"/>
    {platform.pointer && <button type="button" className="pl-back tv-pointer-only" aria-label="Back" tabIndex={-1} onClick={actions.back}><Icon name="arrow-left"/><Tip place="below">Back</Tip></button>}
    <TitleBlock heading={model.heading} recordingMs={model.recordingMs}/>
    <WallClock className="pl-clock"/>
    {model.questions && !model.seeking && <SceneIcon out={!!model.questionsOut} iconFocused={!!model.iconFocused} questionFocused={!!model.questionFocused}
      onAsk={actions.ask} onIcon={actions.openQuestions} pointer={actions.scenePointer}/>}
    <section className="pl-foot" aria-label="Playback">
      <ScrubberRow playback={playback} focused={model.scrubberFocused}/>
      {model.seeking ? <SeekHints playback={playback}/> : <>
        <div className="pl-row" data-group="transport">
          <Control id="back10" kind="round" icon="back10" label="Back 10 seconds" onPress={() => actions.step(-1)}/>
          <Control id={PLAY_PAUSE_ID} kind="big" icon={model.playing ? 'pause' : 'play'} label={model.playing ? 'Pause' : 'Play'} autoFocus onPress={actions.togglePause}/>
          <Control id="forward10" kind="round" icon="fwd10" label="Forward 10 seconds" disabled={model.atEdge} why={EDGE_WHY} onPress={() => actions.step(1)}/>
          {model.goToNow && <Control id="goToNow" icon="next" text="Go live" onPress={actions.goToNow}/>}
          <span className="pl-row__fill"/>
          {model.tracks && <Control id="tracks" icon="cc" text="Audio and subtitles" detail={model.tracks} onPress={() => actions.open('tracks')}/>}
          {model.episodes && <Control id="episodes" icon="episodes" text="Episodes" onPress={() => actions.open('episodes')}/>}
          <Control id="quality" icon="sliders" text="Quality" detail={model.quality} onPress={() => actions.open('quality')}/>
          {model.next && <Control id="next" icon="next" text="Next episode" onPress={actions.playNext}/>}
        </div>
        {model.foot && <p className="pl-footline">{model.foot}</p>}
        {model.questions && !model.questionsOut && <SceneUpHint/>}
      </>}
    </section>
  </>
}
