import { trackTicks, trackWords, type Part } from '../../lib/oneViewing'

/**
 * A title's length as a bar, filled where it was watched, with a mark where it
 * waited, and five times under it. A stretch watched only in part is faint, with
 * its start and its stop marked. Said aloud as a sentence.
 */
export function WatchedTrack({ parts, waitsAtMs = [], durationMs, tall = false }: { parts: readonly Part[]; waitsAtMs?: readonly number[]; durationMs: number; tall?: boolean }) {
  if (durationMs <= 0) return null
  const at = (ms: number) => `${Math.max(0, Math.min(100, (ms / durationMs) * 100))}%`
  return (
    <>
      <div role="img" aria-label={trackWords(parts, waitsAtMs)} className={`relative rounded bg-line-2 ${tall ? 'h-[18px]' : 'h-3.5'}`}>
        {parts.map((p, i) => (
          <span key={i} className={`absolute inset-y-0 min-w-0.5 rounded-[3px] ${p.playedMs === undefined ? 'bg-accent' : 'border-x-2 border-accent bg-accent/20'}`} style={{ left: at(p.fromMs), width: at(p.toMs - p.fromMs) }} />
        ))}
        {waitsAtMs.map((ms, i) => (
          <span key={i} className="absolute -inset-y-1 w-[3px] rounded-sm bg-warn" style={{ left: at(ms) }} />
        ))}
      </div>
      <div aria-hidden="true" className="mt-1.5 flex justify-between text-xs tabular-nums text-dim">
        {trackTicks(durationMs).map((t, i) => (
          <span key={i}>{t}</span>
        ))}
      </div>
    </>
  )
}
