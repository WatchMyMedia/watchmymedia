import { useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState, type PointerEvent } from 'react'
import { formatDuration } from '../lib/format'
import { SheetLoader, fetchImage, previewLeft, tileAt, tileBackground, type Trickplay } from '../lib/trickplay'
import { chapterName, chapterNotches, seekText, type Chapter } from '../lib/play/chapters'
import type { SegmentMark } from '../lib/play/words'

/** Where the viewer is scrubbing to, in seconds, and whether they are dragging there or only hovering. */
export type ScrubPreview = { seconds: number; dragging: boolean }

type Props = {
  time: number
  duration: number
  bufferedEnd: number
  /** A growing recording has a faded, unseekable future after this point. */
  available?: number
  /** The decision's seek thumbnails, when the file has them. */
  trickplay: Trickplay | null
  controlsShown: boolean
  /** The intro, credits and the like, drawn on the bar with their names over it. */
  marks?: SegmentMark[]
  /** The file's chapters (API level 45): a notch where each starts, and its name while seeking. */
  chapters?: readonly Chapter[] | null
  onSeek: (seconds: number) => void
  onPreview: (preview: ScrubPreview | null) => void
}

const clock = (seconds: number) => formatDuration(seconds * 1000) || '0:00'

/**
 * The player's seek bar: a click or a drag seeks,
 * and while the pointer hovers or drags, the seek thumbnail for that time
 * sits above it with the time under it, kept within the bar.
 * Without thumbnails the time shows alone. A file's chapters put a dark
 * notch where each after the first starts, and a named chapter's name
 * between the thumbnail and the time. The picture is decorative; the
 * slider says the time, and the chapter's name when it has one.
 */
export function Scrubber({ time, duration, bufferedEnd, available, trickplay, controlsShown, marks = [], chapters, onSeek, onPreview }: Props) {
  const barRef = useRef<HTMLDivElement>(null)
  const previewRef = useRef<HTMLDivElement>(null)
  const dragging = useRef(false)
  const [point, setPoint] = useState<{ fraction: number; dragging: boolean } | null>(null)
  // A sheet arriving draws its tile.
  const [, sheetCame] = useReducer((n: number) => n + 1, 0)
  const loader = useMemo(() => (trickplay ? new SheetLoader(trickplay, fetchImage, sheetCame) : null), [trickplay])

  // The sheet under the playhead, fetched when the controls show, so the
  // first tile of a scrub is there when it starts.
  const playheadSheet = trickplay ? tileAt(trickplay, time * 1000).sheet : -1
  useEffect(() => {
    if (controlsShown) loader?.want(playheadSheet)
  }, [controlsShown, loader, playheadSheet])

  const at = point ? point.fraction * duration : 0
  const tile = trickplay && point ? tileAt(trickplay, at * 1000) : null
  const notches = useMemo(() => chapterNotches(chapters, duration), [chapters, duration])
  const pointName = point ? chapterName(chapters, at) : undefined

  // The preview follows the pointer: placed after layout, once its width is known.
  useLayoutEffect(() => {
    const bar = barRef.current
    const preview = previewRef.current
    if (!bar || !preview || !point) return
    preview.style.left = `${previewLeft(point.fraction * bar.clientWidth, preview.offsetWidth, bar.clientWidth)}px`
  })

  const limit = Math.min(duration, available ?? duration)
  const maxFraction = duration > 0 ? limit / duration : 0
  const fractionAt = (e: PointerEvent<HTMLDivElement>) => {
    const r = barRef.current?.getBoundingClientRect()
    return r && r.width > 0 ? Math.min(Math.max((e.clientX - r.left) / r.width, 0), maxFraction) : 0
  }
  const show = (fraction: number, drag: boolean) => {
    if (trickplay) loader?.want(tileAt(trickplay, fraction * duration * 1000).sheet)
    setPoint({ fraction, dragging: drag })
    onPreview({ seconds: fraction * duration, dragging: drag })
  }
  // A scrub starts: fetch the sheets around here, and give failed ones another go.
  const start = (fraction: number) => {
    if (trickplay) loader?.scrubFrom(tileAt(trickplay, fraction * duration * 1000))
  }
  const end = () => {
    dragging.current = false
    setPoint(null)
    onPreview(null)
  }

  const played = point?.dragging ? point.fraction * 100 : duration ? (time / duration) * 100 : 0
  const said = point?.dragging ? at : time
  const buffered = duration ? (bufferedEnd / duration) * 100 : 0

  return (
    <div
      ref={barRef}
      role="slider"
      tabIndex={0}
      aria-label="Seek"
      aria-valuemin={0}
      aria-valuemax={Math.round(limit)}
      aria-valuenow={Math.round(Math.min(limit, said))}
      aria-valuetext={seekText(clock(said), clock(duration), chapterName(chapters, said))}
      // A growing recording's slider also answers Up, Down, Home and End, within
      // what is written. Left and Right stay with the player's own keys, as for
      // any file, and the key goes on to the player, which keeps the controls up.
      onKeyDown={available === undefined ? undefined : (e) => {
        let target: number
        switch (e.key) { case 'ArrowDown': target = time - 10; break; case 'ArrowUp': target = time + 10; break; case 'Home': target = 0; break; case 'End': target = limit; break; default: return }
        e.preventDefault(); onSeek(Math.max(0, Math.min(target, limit)))
      }}
      className={`relative -my-2 cursor-pointer touch-none rounded py-2 focus-visible:outline-2 ${marks.length ? 'mt-1' : ''}`}
      onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => {
        if (!duration || e.button !== 0) return
        e.currentTarget.setPointerCapture(e.pointerId)
        dragging.current = true
        const f = fractionAt(e)
        if (!point) start(f)
        show(f, true)
      }}
      onPointerMove={(e) => {
        if (!duration || (!dragging.current && e.pointerType === 'touch')) return
        const f = fractionAt(e)
        if (!point) start(f)
        show(f, dragging.current)
      }}
      onPointerUp={(e) => {
        if (!dragging.current) return
        dragging.current = false
        const f = fractionAt(e)
        onSeek(f * duration)
        // A mouse is still over the bar; a finger has gone.
        if (e.pointerType === 'touch') end()
        else show(f, false)
      }}
      onPointerCancel={end}
      onPointerLeave={() => {
        if (!dragging.current) end()
      }}
    >
      <div className={`relative h-1.5 w-full rounded ${available === undefined ? 'bg-white/22' : 'bg-white/5'}`}>
        {available !== undefined && <div className="absolute inset-y-0 left-0 rounded bg-white/20" style={{ width: `${maxFraction * 100}%` }} />}
        <div className="absolute inset-y-0 left-0 rounded bg-white/30" style={{ width: `${buffered}%` }} />
        {marks.map((m) => (
          <span key={m.id} role="img" aria-label={m.spoken} className="absolute inset-y-0 bg-blue-300/90 first:rounded-l" style={{ left: `${m.left}%`, width: `${m.width}%` }} />
        ))}
        <div className="absolute inset-y-0 left-0 rounded bg-accent" style={{ width: `${played}%` }} />
        {notches.map((n) => (
          <span key={n.id} aria-hidden="true" className="absolute -top-0.5 -ml-[1.5px] h-2.5 w-[3px] bg-black" style={{ left: `${n.left}%` }} />
        ))}
        {!point &&
          marks.map((m) => (
            <span
              key={`${m.id}-label`}
              aria-hidden="true"
              className={`pointer-events-none absolute -top-[18px] whitespace-nowrap text-[11px] font-semibold text-neutral-300 ${m.left + m.width > 92 ? 'right-0' : ''}`}
              style={m.left + m.width > 92 ? undefined : { left: `${m.left}%` }}
            >
              {m.label}
            </span>
          ))}
        {point && !point.dragging && <div className="absolute -inset-y-1 -ml-px w-0.5 rounded-sm bg-white" style={{ left: `${point.fraction * 100}%` }} />}
        {/* At phone width the knob grows under a finger dragging it. */}
        <div className={`absolute top-1/2 -ml-[7px] -mt-[7px] size-[14px] rounded-full bg-accent ring-4 ring-accent/30 transition-opacity ${point?.dragging ? 'max-sm:-ml-2.5 max-sm:-mt-2.5 max-sm:size-5' : ''} ${point || controlsShown ? 'opacity-100' : 'opacity-0'}`} style={{ left: `${played}%` }} />
        {point && (
          <div ref={previewRef} className="pointer-events-none absolute bottom-5 left-0 flex flex-col items-center gap-1.5" aria-hidden="true">
            {trickplay && tile && (
              <div className="rounded-[10px] bg-neutral-100/90 p-0.5 shadow-2xl shadow-black/60">
                <div
                  className="w-44 rounded-lg bg-black bg-no-repeat sm:w-64"
                  style={{ aspectRatio: `${trickplay.width} / ${trickplay.height}`, ...(loader?.loaded(tile.sheet) ? tileBackground(trickplay, tile) : {}) }}
                />
              </div>
            )}
            {pointName && (
              <span className="block max-w-44 truncate rounded-md bg-black/70 px-2 text-[13px] leading-5 font-semibold text-neutral-100 sm:max-w-64 sm:px-[9px] sm:text-[13.5px]">{pointName}</span>
            )}
            <span className="flex h-6 items-center rounded-md bg-black/70 px-2 text-[13px] font-bold tabular-nums text-neutral-100">{clock(at)}</span>
          </div>
        )}
      </div>
    </div>
  )
}
