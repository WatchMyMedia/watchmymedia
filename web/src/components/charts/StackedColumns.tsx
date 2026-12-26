import { useEffect, useRef, useState } from 'react'
import { AXIS, GRID, MUTED } from './palette'
import { compact } from './format'

export type ColumnSeries = { key: string; label: string; color: string; values: number[] }

/** A clean step for about four gridlines: 1, 2 or 5 times a power of ten, and never a part of one but of an hour. */
function niceStep(max: number, parts: boolean): number {
  if (max <= 0) return 1
  const raw = parts ? max / 4 : Math.max(1, max / 4)
  const p = 10 ** Math.floor(Math.log10(raw))
  for (const m of [1, 2, 5]) if (raw <= m * p) return m * p
  return 10 * p
}

/**
 * Columns over time, stacked by series (or one series alone). Thin marks with
 * a 4px rounded data-end and a 2px surface gap between stacked segments; the
 * band under the pointer (or the arrow keys, once focused) shows every
 * series' value in a tooltip, and the tallest column is named above it. A
 * finger has no hover, so its tap shows the tooltip, which then holds the way
 * to what the column opens. Where there is no column there is nothing to open.
 */
export function StackedColumns({
  buckets,
  tick,
  title,
  series,
  unit,
  format,
  height = 180,
  label,
  opens,
}: {
  buckets: string[]
  /** Short axis label for a bucket. */
  tick: (b: string) => string
  /** Full name of a bucket, for the tooltip. */
  title: (b: string) => string
  series: ColumnSeries[]
  /** What the values are of, for the axis; a count needs none. */
  unit?: 'h' | 'min'
  format: (v: number) => string
  height?: number
  /** Name for screen readers. */
  label: string
  /** What a press on a column goes to, or Enter on the one being read, and what a tap's tooltip calls that. */
  opens?: { says: string; go: (bucket: string) => void }
}) {
  // The box is measured once it exists, and again whenever it changes size:
  // drawn at a guess first, the chart would otherwise keep that width.
  const [box, setBox] = useState<HTMLDivElement | null>(null)
  const [width, setWidth] = useState(640)
  const [active, setActive] = useState<number | null>(null)
  // The column a finger last tapped, kept until it taps somewhere else.
  const [tapped, setTapped] = useState(false)
  const finger = useRef(false)
  const read = (i: number | null, byFinger = false) => {
    setActive(i)
    setTapped(byFinger)
  }
  useEffect(() => {
    if (!box || !tapped) return
    const elsewhere = (e: PointerEvent) => {
      if (box.contains(e.target as Node)) return
      setActive(null)
      setTapped(false)
    }
    document.addEventListener('pointerdown', elsewhere)
    return () => document.removeEventListener('pointerdown', elsewhere)
  }, [box, tapped])
  useEffect(() => {
    if (!box) return
    const measure = (w: number) => setWidth(Math.max(200, Math.floor(w)))
    measure(box.clientWidth)
    const ro = new ResizeObserver(([e]) => measure(e.contentRect.width))
    ro.observe(box)
    return () => ro.disconnect()
  }, [box])

  const n = buckets.length
  const totals = buckets.map((_, i) => series.reduce((s, x) => s + (x.values[i] ?? 0), 0))
  const max = Math.max(0, ...totals)
  const step = niceStep(max, unit === 'h')
  const top = Math.max(step, Math.ceil(max / step) * step)
  const ticks: number[] = []
  for (let v = 0; v <= top + step / 2; v += step) ticks.push(v)

  const m = { l: 44, r: 8, t: 18, b: 24 }
  const plotW = width - m.l - m.r
  const plotH = height
  const band = n ? plotW / n : plotW
  const colW = Math.min(24, Math.max(1, Math.min(band * 0.72, band - 2)))
  const y = (v: number) => m.t + plotH - (v / top) * plotH
  const every = Math.max(1, Math.ceil(64 / band))
  const single = series.length === 1
  const peak = max > 0 ? totals.indexOf(max) : -1

  const open = (i: number) => (opens && totals[i] > 0 ? { says: opens.says, go: () => opens.go(buckets[i]) } : undefined)

  const move = (d: number) => read(Math.min(n - 1, Math.max(0, (active ?? n - 1) + d)))

  return (
    <div
      ref={setBox}
      className="relative outline-none focus-visible:ring-2 focus-visible:ring-accent"
      tabIndex={0}
      role="group"
      aria-label={`${label}. Use the left and right arrow keys to read each column${opens ? ', and Enter to open it' : ''}.`}
      onFocus={() => setActive((a) => a ?? n - 1)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) read(null)
      }}
      onKeyDown={(e) => {
        const d = { ArrowLeft: -1, ArrowRight: 1, Home: -n, End: n }[e.key]
        if (d) {
          e.preventDefault()
          move(d)
        } else if (e.key === 'Enter' && active !== null && e.target === e.currentTarget) open(active)?.go()
      }}
      onPointerDown={(e) => {
        finger.current = e.pointerType === 'touch'
      }}
      // A finger lifted leaves too, which isn't the end of reading.
      onPointerLeave={(e) => {
        if (e.pointerType !== 'touch') read(null)
      }}
    >
      <svg width={width} height={m.t + plotH + m.b} className="block" aria-hidden="true">
        {ticks.map((v) => (
          <g key={v}>
            <line x1={m.l} x2={width - m.r} y1={y(v)} y2={y(v)} stroke={v === 0 ? AXIS : GRID} strokeWidth={1} shapeRendering="crispEdges" />
            <text x={m.l - 8} y={y(v)} dy="0.32em" textAnchor="end" fontSize={11} fill={MUTED} className="tabular-nums">
              {unit ? `${compact(v)} ${unit}` : compact(v)}
            </text>
          </g>
        ))}
        {active !== null && <rect x={m.l + active * band} y={m.t} width={band} height={plotH} fill="white" opacity={0.05} />}
        {buckets.map((b, i) => {
          const x = m.l + i * band + (band - colW) / 2
          let base = 0
          const segs: React.ReactNode[] = []
          const last = series.map((s) => (s.values[i] ?? 0) > 0).lastIndexOf(true)
          series.forEach((s, k) => {
            const v = s.values[i] ?? 0
            if (v <= 0) return
            const y0 = y(base)
            const y1 = y(base + v)
            // The gap is cut from the segment above, so stacks keep their height.
            const bottom = base > 0 ? y0 - 2 : y0
            base += v
            const h = bottom - y1
            if (h < 0.5) return
            if (k === last) {
              const r = Math.min(4, colW / 2, h)
              segs.push(
                <path
                  key={s.key}
                  d={`M${x},${bottom} L${x},${y1 + r} Q${x},${y1} ${x + r},${y1} L${x + colW - r},${y1} Q${x + colW},${y1} ${x + colW},${y1 + r} L${x + colW},${bottom} Z`}
                  fill={s.color}
                />,
              )
            } else segs.push(<rect key={s.key} x={x} y={y1} width={colW} height={h} fill={s.color} />)
          })
          const show = (n - 1 - i) % every === 0
          return (
            <g key={b}>
              {segs}
              {i === peak && (
                <text x={x + colW / 2} y={y(max) - 5} textAnchor={band * i < 60 ? 'start' : band * (n - i) < 60 ? 'end' : 'middle'} fontSize={11.5} fontWeight={600} fill="#f5f5f5">
                    {`${tick(b)} · ${format(max)}`}
                </text>
              )}
              {show && (
                <text
                  x={i === 0 && every > 1 ? m.l : i === n - 1 && n > 1 ? width - m.r : x + colW / 2}
                  y={m.t + plotH + 16}
                  textAnchor={i === 0 && every > 1 ? 'start' : i === n - 1 && n > 1 ? 'end' : 'middle'}
                  fontSize={11}
                  fill={MUTED}
                >
                  {tick(b)}
                </text>
              )}
              <rect x={m.l + i * band} y={m.t} width={band} height={plotH + m.b} fill="transparent" onPointerMove={(e) => e.pointerType !== 'touch' && read(i)} onClick={() => (finger.current ? read(i, true) : open(i)?.go())} className={open(i) ? 'cursor-pointer' : ''} />
            </g>
          )
        })}
      </svg>
      {active !== null && n > 0 && (
        <Tooltip
          left={m.l + (active + 0.5) * band}
          width={width}
          title={title(buckets[active])}
          rows={series.map((s) => ({ color: s.color, label: s.label, value: format(s.values[active] ?? 0) }))}
          total={single ? undefined : format(totals[active])}
          open={tapped ? open(active) : undefined}
        />
      )}
    </div>
  )
}

function Tooltip({ left, width, title, rows, total, open }: { left: number; width: number; title: string; rows: { color: string; label: string; value: string }[]; total?: string; open?: { says: string; go: () => void } }) {
  const flip = left > width - 180
  return (
    <div
      className="pointer-events-none absolute top-1 z-10 min-w-36 rounded-md border border-line-2 bg-ground/95 px-3 py-2 text-xs shadow-xl"
      style={flip ? { right: width - left + 12 } : { left: left + 12 }}
      role="status"
    >
      <p className="mb-1 text-neutral-400">{title}</p>
      {rows.map((r) => (
        <p key={r.label} className="flex items-center gap-2">
          <span className="inline-block h-0.5 w-3 rounded" style={{ background: r.color }} />
          <span className="font-semibold tabular-nums text-neutral-100">{r.value}</span>
          <span className="text-neutral-400">{r.label}</span>
        </p>
      ))}
      {total && (
        <p className="mt-1 border-t border-line-2 pt-1 text-neutral-400">
          <span className="font-semibold tabular-nums text-neutral-100">{total}</span> in all
        </p>
      )}
      {open && (
        // Focus stays on the chart, or the tooltip would close before the tap lands.
        <button type="button" onMouseDown={(e) => e.preventDefault()} onClick={open.go} className="pointer-events-auto mt-1 inline-flex min-h-11 items-center text-[13px] font-medium text-neutral-100 underline underline-offset-[3px]">
          {open.says}
        </button>
      )}
    </div>
  )
}
