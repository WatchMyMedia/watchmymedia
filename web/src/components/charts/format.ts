import { dateFormat } from '../../lib/dateFormat'

// 1 January 2023 was a Sunday: day d of the week is 1 + d January.
export const weekday = (d: number, style: 'short' | 'long' = 'short') => dateFormat({ weekday: style }).format(new Date(2023, 0, 1 + d))

export const hourLabel = (h: number) => dateFormat({ hour: 'numeric' }).format(new Date(2000, 0, 1, h))

/** A day ("2026-12-01") or a month ("2026-12") the server counted by, said one way or the other. */
function bucketWords(b: string, day: Intl.DateTimeFormatOptions, month: Intl.DateTimeFormatOptions): string {
  const [y, m, d] = b.split('-').map(Number)
  return dateFormat(d ? day : month).format(new Date(y, m - 1, d ?? 1))
}

/** Under a column: "Dec 1", or a month and its year, "Dec 26". */
export const bucketTick = (b: string) => bucketWords(b, { day: 'numeric', month: 'short' }, { month: 'short', year: '2-digit' })
/** A column by its whole name: "Tue, December 1, 2026", or "December 2026". */
export const bucketTitle = (b: string) => bucketWords(b, { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' }, { month: 'long', year: 'numeric' })

/** 0, 950, 1.2K, 12K. */
export function compact(n: number): string {
  return n >= 1000 ? `${(n / 1000).toFixed(n >= 10_000 ? 0 : 1).replace(/\.0$/, '')}K` : String(Math.round(n * 10) / 10)
}

/** What a chart of time counts in: hours, or minutes where the most of any column (`most`, in ms) is within one. */
export const timeScale = (most: number): { per: number; unit: 'h' | 'min' } => (most > 3_600_000 ? { per: 3_600_000, unit: 'h' } : { per: 60_000, unit: 'min' })
