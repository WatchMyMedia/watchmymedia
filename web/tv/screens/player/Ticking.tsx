import { Key } from '../../ui/Keys'
import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { createPortal } from 'react-dom'
import { cueBlocks } from '../../../src/lib/play/cues'
import { clock } from '../../../src/lib/clock'
import { timeOfDay } from '../../../src/lib/liveGuide'
import { chapterAt, chapterStops, subtitlePx, type Chapter, type Cue, type FilePlayback, type FilePlaybackState } from '../../player'
import { platform } from '../../platform/current'
import { useCaptionScale } from '../../app/captionScale'
import { useNow } from '../live/clock'
import { Control, RingSpot } from './Control'
import { SCRUBBER_ID, SKIP_ID } from './keys'
import { CHAPTER_START, chapterPlayHint, elapsedWords, KEEP_HOLDING, positionText, timeWords } from './labels'
import { bands, chapterBand, chapterColumn, chapterMarks, percent, pointedMs, scrubberView } from './scrubber'
import { useSelect } from './select'
import { Slide } from './Slide'

// The parts of the player that move while it plays: the bar and the time
// over it, the clock, Skip's wash and the subtitles. Each reads only what it draws, so the engine's ticks
// redraw these and nothing else, and a press that changes neither the clock nor the bar redraws neither.

type Props = { playback: FilePlayback }

const NO_CHAPTERS: readonly Chapter[] = []

const progressOf = (s: FilePlaybackState) => ({
  positionMs: s.positionMs, durationMs: s.durationMs, timelineMs: s.timelineMs, bufferedMs: s.bufferedMs,
  scrub: s.scrub, hover: s.hover, recordingNow: !!s.recording?.now, segments: s.segments, chapters: s.chapters ?? NO_CHAPTERS,
})

/** The track's width before it is measured: 1728 px of the 1920 px page, inside the safe area. */
const TRACK_REM = 108

/** The time of day, top right, redrawn each minute. */
export const WallClock = memo(function WallClock() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setTimeout(() => setNow(Date.now()), 60_000 - now % 60_000 + 50)
    return () => clearTimeout(timer)
  }, [now])
  return <>{timeOfDay(now)}</>
})

/**
 * The bar and the line over it: the time at the left; what is left and
 * when it ends at the right (while seeking, what is left from there; a
 * recording still recording, how far it has got). The bar marks the intro
 * and the credits, a growing recording's unwritten part, each chapter's
 * start, and while seeking the picture and the time you would land on,
 * above the target, with the chapter there lit and named. LG's pointer
 * over the bar shows the same at the time under it, and a click plays
 * from there.
 */
export const ScrubberRow = memo(function ScrubberRow({ playback, focused }: Props & { focused: boolean }) {
  const p = useSelect(playback, progressOf)
  const now = useNow(60_000)
  const track = useRef<HTMLDivElement>(null)
  const [trackRem, setTrackRem] = useState(TRACK_REM)
  useLayoutEffect(() => {
    const el = track.current
    const rem = parseFloat(getComputedStyle(document.documentElement).fontSize)
    if (el && el.offsetWidth > 0 && rem > 0) setTrackRem(el.offsetWidth / rem)
  }, [])
  // The bar goes with the controls: what the pointer was over goes with it.
  useEffect(() => () => playback.hoverAt(undefined), [playback])
  const view = scrubberView({ ...p, recording: { now: p.recordingNow } })
  const known = p.durationMs > 0
  const marks = bands(p.segments, p.durationMs, p.timelineMs || p.durationMs)
  const total = p.timelineMs || p.durationMs
  const words = timeWords({ ...p, targetMs: p.scrub?.targetMs }, now)
  const stops = useMemo(() => chapterStops(p.chapters), [p.chapters])
  // A seek with the remote comes first; else the pointer over the bar.
  const preview = p.scrub ?? p.hover
  const place = chapterAt(p.chapters, preview?.targetMs ?? p.positionMs, p.durationMs)
  const lit = preview && chapterBand(place, p.positionMs, total)
  const pct = (n: number) => `${n.toFixed(2)}%`
  const at = (e: ReactPointerEvent<HTMLDivElement> | ReactMouseEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect()
    return pointedMs(e.clientX - box.left, box.width, total, p.durationMs)
  }
  const pointing = platform.pointer && known ? {
    onPointerMove: (e: ReactPointerEvent<HTMLDivElement>) => playback.hoverAt(at(e)),
    onPointerLeave: () => playback.hoverAt(undefined),
    // Only the pointer's own click: one the app makes for OK (detail 0) has no place on the bar.
    onClick: (e: ReactMouseEvent<HTMLDivElement>) => { if (e.detail > 0) playback.seekTo(at(e)) },
  } : {}
  return <div className="pl-scrub">
    <div className="pl-scrub__line">
      <span className="pl-scrub__time">{known ? elapsedWords(p.positionMs) : ''}</span>
      {words && <span className="pl-scrub__left"><b>{words.strong}</b>{words.soft && <span>{words.soft}</span>}</span>}
    </div>
    <div ref={track} className={`pl-scrub__track${focused || view.seeking ? ' pl-scrub__track--on' : ''}`} tabIndex={-1} data-focus={SCRUBBER_ID} role="slider"
      aria-label="Position" aria-valuemin={0} aria-valuemax={Math.round(total / 1000)} aria-valuenow={Math.round(p.positionMs / 1000)}
      aria-valuetext={positionText(p.positionMs, total, place)} {...pointing}>
      {view.edge !== undefined && <>
        <span className="pl-scrub__written" style={{ width: pct(view.edge) }}/>
        <span className="pl-scrub__unwritten" style={{ left: pct(view.edge) }}/>
      </>}
      {marks.map((b) => <span key={b.key} className="pl-scrub__band" style={{ left: pct(b.left), width: pct(b.width) }}/>)}
      <span className="pl-scrub__played" style={{ width: pct(view.played) }}/>
      {view.gap && <span className="pl-scrub__gap" style={{ left: pct(view.gap.left), width: pct(view.gap.width) }}/>}
      {lit && <span className="pl-scrub__chapter" style={{ left: pct(lit.left), width: pct(lit.width) }}><b style={{ width: pct(lit.played) }}/></span>}
      {chapterMarks(stops, total).map((left) => <span key={left} className="pl-scrub__mark" style={{ left: pct(left) }}/>)}
      <span className="pl-scrub__thumb" style={{ left: pct(view.thumb) }}/>
      {p.scrub && <SeekPreview at={view.thumb} trackRem={trackRem} chapters={p.chapters.length > 0} name={place?.name} thumbnail={p.scrub.thumbnail} targetMs={p.scrub.targetMs}
        step={p.scrub.chapterStart ? CHAPTER_START : p.scrub.step} chapterStart={p.scrub.chapterStart}/>}
      {!p.scrub && p.hover && <SeekPreview at={percent(p.hover.targetMs, total)} trackRem={trackRem} chapters={p.chapters.length > 0} name={place?.name}
        thumbnail={p.hover.thumbnail} targetMs={p.hover.targetMs}/>}
    </div>
  </div>
})

/**
 * Above the target while seeking, or the pointer's time: the seek thumbnail
 * when the file has them, with a gold edge, and the time you would land on.
 * A file with chapters adds the chapter's name over the picture and, while
 * seeking, the step beside the time: "+30 s", or "Chapter start" in gold
 * where a held seek stopped.
 */
function SeekPreview({ at, trackRem, chapters, name, thumbnail: tile, targetMs, step, chapterStart }: {
  at: number; trackRem: number; chapters: boolean; name?: string
  thumbnail?: NonNullable<FilePlaybackState['scrub']>['thumbnail']; targetMs: number; step?: string; chapterStart?: boolean
}) {
  const column = chapters ? chapterColumn(at, trackRem) : undefined
  const style = (column
    ? { left: `${column.leftRem.toFixed(3)}rem`, alignItems: column.align === 'center' ? 'center' : `flex-${column.align}` }
    : { '--at': `${at.toFixed(2)}%` }) as CSSProperties
  return <Slide how="seek" className={`pl-seek${tile ? '' : ' pl-seek--bare'}${column ? ' pl-seek--chapters' : ''}`} style={style} aria-hidden="true">
    {column && name && <span className="pl-seek__chapter">{name}</span>}
    {tile && <div className="pl-seek__frame" style={{ '--tall': (tile.height / tile.width).toFixed(4), ...(tile.loaded ? tile.background : {}) } as CSSProperties}/>}
    {column
      ? <span className="pl-seek__line"><span className="pl-seek__when">{clock(targetMs)}</span>
        {step && <span className={`tv-tag pl-seek__step${chapterStart ? ' pl-seek__step--chapter' : ''}`}>{step}</span>}</span>
      : <span className="pl-seek__when">{clock(targetMs)}</span>}
  </Slide>
}

const seekOf = (s: FilePlaybackState) => ({
  positionMs: s.positionMs, targetMs: s.scrub?.targetMs, holding: !!s.scrub?.holding,
  chapterStart: !!s.scrub?.chapterStart, chapters: s.chapters ?? NO_CHAPTERS, durationMs: s.durationMs,
})

/**
 * While seeking, between the time and what is left: what OK and Return do,
 * and that holding goes faster; the controls stay under the bar, stepped
 * back. Where a held seek stopped at a chapter's start, OK plays from its
 * start, and holding on goes on.
 */
export function SeekHints({ playback }: Props) {
  const p = useSelect(playback, seekOf)
  if (p.chapterStart && p.targetMs !== undefined) {
    const name = chapterAt(p.chapters, p.targetMs, p.durationMs)?.name
    return <p className="pl-hints" aria-hidden="true">
      <span className="pl-hints__chapter"><Key k="ok"/><span>{chapterPlayHint(name)}</span></span>
      <span><Key k="back"/>Stay at {clock(p.positionMs)}</span>
      {p.holding && <span>{KEEP_HOLDING}</span>}
    </p>
  }
  return <p className="pl-hints" aria-hidden="true">
    {p.targetMs !== undefined && <span><Key k="ok"/>Play from {clock(p.targetMs)}</span>}
    <span><Key k="back"/>Stay at {clock(p.positionMs)}</span>
    <span>Hold an arrow to go faster</span>
  </p>
}

const skipOf = (s: FilePlaybackState) => s.skip

/** Skip Intro, Recap, Credits or Ad: it takes focus when it comes; in auto-delay a wash runs across it for 3 s. */
export function SkipButton({ playback }: Props) {
  const skip = useSelect(playback, skipOf)
  if (!skip) return null
  return <Slide how="skip" className="pl-skip">
    <Control id={SKIP_ID} main end icon="skip" name={skip.label} onPress={() => playback.skip()}>
      {skip.progress !== undefined && <span className="pc-wash" aria-hidden="true"><i style={{ transform: `scaleX(${skip.progress.toFixed(3)})` }}/></span>}
    </Control>
    <RingSpot/>
  </Slide>
}

const cuesOf = (s: FilePlaybackState) => ({ cues: s.subtitles.cues, size: s.subtitles.size })

/**
 * The subtitles showing, at the person's size (scaled from the TV's own
 * caption size where it gives one), inside the safe area; raised
 * above the controls or the card when they show. With Audio and subtitles
 * open they stay in sight beside the panel, over its dim, so a timing
 * change shows as it is pressed.
 */
export function Cues({ playback, raised, beside }: Props & { raised: boolean; beside?: boolean }) {
  const { cues, size } = useSelect(playback, cuesOf)
  const scale = useCaptionScale()
  if (!cues.length) return null
  const style = { fontSize: `${subtitlePx(size, scale) / 16}rem` }
  const { top, bottom } = cueBlocks(cues)
  const side = beside ? ' pl-cues--beside' : ''
  const blocks = <>
    {top.length > 0 && <CueBlock cues={top} className={`pl-cues pl-cues--top${side}`} style={style}/>}
    {bottom.length > 0 && <CueBlock cues={bottom} className={`pl-cues${raised ? ' pl-cues--raised' : ''}${side}`} style={style}/>}
  </>
  return beside ? createPortal(blocks, document.getElementById('root') ?? document.body) : blocks
}

function CueBlock({ cues, className, style }: { cues: readonly Cue[]; className: string; style: CSSProperties }) {
  return <div className={className} style={style} aria-live="off">
    {cues.map((c) => <p key={c.id} className="pl-cue">{c.lines.map((line, i) => <span key={i} className="pl-cue__line">{line}</span>)}</p>)}
  </div>
}
