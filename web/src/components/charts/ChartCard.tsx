import { useState, type ReactNode } from 'react'
import { Heading } from '../activity/Parts'

/**
 * A chart under its heading, with a note or a key beside it, and one press to
 * the same numbers as a table: every value, without hovering.
 */
export function ChartSection({ id, title, note, chart, table, dimmed = false, className = '' }: { id: string; title: string; note?: ReactNode; chart: ReactNode; table: ReactNode; dimmed?: boolean; className?: string }) {
  const [asTable, setAsTable] = useState(false)
  return (
    <section aria-labelledby={id} className={`min-w-0 ${className}`}>
      <Heading id={id} title={title} note={note}>
        <button type="button" onClick={() => setAsTable((t) => !t)} aria-pressed={asTable} className="more underline decoration-line-3 underline-offset-[3px]">
          {asTable ? 'See the chart' : 'See these as a table'}
        </button>
      </Heading>
      {/* Asking again keeps the last drawing, dimmed, so nothing jumps. */}
      <div className={`panel mt-3.5 p-[18px] transition-opacity ${dimmed ? 'opacity-50' : ''}`}>{asTable ? <div className="max-h-80 overflow-auto">{table}</div> : chart}</div>
    </section>
  )
}

/** A series' key: its colour and its name. */
export function Key({ color, children }: { color: string; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-[7px] text-[13px] text-neutral-300">
      <i aria-hidden="true" className="block size-3 rounded-[3px]" style={{ background: color }} />
      {children}
    </span>
  )
}

/** A plain table for a chart's data. */
export function DataTable({ head, rows }: { head: string[]; rows: (string | number)[][] }) {
  return (
    <table className="w-full text-sm">
      <thead className="sticky top-0 bg-surface">
        <tr className="text-left text-xs uppercase tracking-wider text-dim">
          {head.map((h, i) => (
            <th key={h} className={`py-1.5 pr-3 font-medium ${i > 0 ? 'text-right' : ''}`}>
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody className="divide-y divide-line tabular-nums">
        {rows.map((r) => (
          <tr key={String(r[0])}>
            {r.map((c, i) => (
              <td key={i} className={`py-1 pr-3 ${i > 0 ? 'text-right text-neutral-200' : 'text-neutral-300'}`}>
                {c}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  )
}
