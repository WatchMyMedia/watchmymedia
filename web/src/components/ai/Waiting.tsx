import { useEffect, useState } from 'react'
import { waitingLine, whenSlow } from '../../lib/ai/waiting'
import { AISpark } from './MadeBy'

/**
 * What the web shows while a model writes: lines where the answer will be,
 * with a light passing along them, a spark that breathes beside what is
 * being done, and, once the wait has run long, a line saying it is still
 * working, since a still screen reads as stuck. Under reduced motion
 * nothing moves and the words carry it. The words and when they change are
 * `lib/ai/waiting.ts`, which the Samsung and LG app shares.
 */
export function Waiting({ line, lines = [100, 92, 96, 60], startSlow = false, className = '' }: { line: string; lines?: readonly number[]; startSlow?: boolean; className?: string }) {
  const [slow, setSlow] = useState(startSlow)
  useEffect(() => whenSlow(() => setSlow(true)), [])
  return (
    <div aria-busy="true" className={`flex flex-col gap-2 ${className}`}>
      {lines.map((w, i) => (
        <span key={i} aria-hidden="true" className="ai-wait-line block h-3 rounded-md" style={{ width: `${w}%`, animationDelay: `${i * 120}ms` }} />
      ))}
      <p role="status" className="mt-1 flex items-start gap-2 text-[13px] text-neutral-400">
        <AISpark size={14} className="ai-wait-spark mt-[3px]" />
        <span>{waitingLine(line, slow)}</span>
      </p>
    </div>
  )
}
