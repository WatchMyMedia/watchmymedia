import type { ReactNode } from 'react'
import { Icon } from '../Icon'

/**
 * The line that says something was made by AI: the gold sparkle, then its
 * words, the first part bold. Every answer, recap, reading and proposal
 * carries one.
 */
export function MadeByAI({ bold, children, className = '' }: { bold?: ReactNode; children?: ReactNode; className?: string }) {
  return (
    <span className={`inline-flex items-start gap-[7px] text-[12.5px] leading-[1.45] text-neutral-400 ${className}`}>
      <Icon name="ai" size={14} className="mt-0.5 shrink-0 text-accent" />
      <span>
        {bold && <b className="font-semibold text-neutral-300">{bold}</b>}
        {bold && children ? ' ' : null}
        {children}
      </span>
    </span>
  )
}

/** The sparkle alone, beside words that already say AI: a button, a row of questions. */
export function AISpark({ size = 16, className = '' }: { size?: number; className?: string }) {
  return <Icon name="ai" size={size} className={`shrink-0 text-accent ${className}`} />
}
