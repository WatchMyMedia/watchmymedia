import { useEffect, useState } from 'react'
import { AISpark } from './MadeBy'

/** How long a wait runs before it says the model is still working. */
export const SLOW_AFTER_MS = 8_000

/** Said once a wait has run long. A small or busy model can take most of a minute. */
export const STILL_WORKING = 'Still working. Some models take up to a minute.'

/**
 * What the web shows while a model writes: lines where the answer will be,
 * with a light passing along them, a spark that breathes beside what is
 * being done, and, once the wait has run long, a line saying it is still
 * working, since a still screen reads as stuck. Under reduced motion
 * nothing moves and the words carry it.
 */
export function Waiting({ line, lines = [100, 92, 96, 60], startSlow = false, className = '' }: { line: string; lines?: readonly number[]; startSlow?: boolean; className?: string }) {
  const [slow, setSlow] = useState(startSlow)
  useEffect(() => {
    const t = setTimeout(() => setSlow(true), SLOW_AFTER_MS)
    return () => clearTimeout(t)
  }, [])
  return (
    <div aria-busy="true" className={`flex flex-col gap-2 ${className}`}>
      {lines.map((w, i) => (
        <span key={i} aria-hidden="true" className="ai-wait-line block h-3 rounded-md" style={{ width: `${w}%`, animationDelay: `${i * 120}ms` }} />
      ))}
      <p role="status" className="mt-1 flex items-start gap-2 text-[13px] text-neutral-400">
        <AISpark size={14} className="ai-wait-spark mt-[3px]" />
        <span>
          {line}
          {slow && <> {STILL_WORKING}</>}
        </span>
      </p>
    </div>
  )
}
