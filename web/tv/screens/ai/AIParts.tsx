import { useEffect, useState, type ReactNode } from 'react'
import { waitingLine, whenSlow } from '../../../src/lib/ai/waiting'
import { Icon } from '../../ui/Icon'
import './ai.css'

/** "Made by AI …": the spark, the bold first sentence, and the rest. */
export function MadeBy({ bold, rest }: { bold: string; rest?: string }) {
  return <p className="ai-by"><Icon name="ai"/><span><b>{bold}</b>{rest ? ` ${rest}` : ''}</span></p>
}

/** A gold eyebrow with the spark. */
export function AIEyebrow({ children }: { children: ReactNode }) {
  return <p className="ai-eyebrow"><Icon name="ai"/>{children}</p>
}

/** A failure drawn where the answer would be: its title and why, in the server's and the web's words. */
export function AIProblem({ title, body, warn, children }: { title: string; body?: string; warn?: boolean; children?: ReactNode }) {
  return <div className={`ai-problem${warn ? ' ai-problem--warn' : ''}`} role="alert">
    <p className="ai-problem__title">{title}</p>
    {body && <p className="ai-problem__body">{body}</p>}
    {children}
  </div>
}

/**
 * Lines where the answer will be, each as wide as the share given, with a
 * light passing along them, each line a little after the one above. They
 * say nothing to a screen reader: `WaitingLine` does.
 */
export function WaitLines({ widths, className }: { widths: readonly number[]; className?: string }) {
  return <div className={`ai-wait${className ? ` ${className}` : ''}`} aria-hidden="true">
    {widths.map((w, i) => <i key={i} style={{ width: `${w}%` }}/>)}
  </div>
}

/**
 * What is being read, with the spark breathing beside it; once the wait has
 * run long (`startSlow` draws it so at once), it adds that the model is
 * still working, since a still screen for most of a minute reads as stuck.
 */
export function WaitingLine({ line, startSlow = false }: { line: string; startSlow?: boolean }) {
  const [slow, setSlow] = useState(startSlow)
  useEffect(() => whenSlow(() => setSlow(true)), [])
  return <p className="ai-doing" role="status"><Icon name="ai"/><span>{waitingLine(line, slow)}</span></p>
}

/**
 * A wait on a model, the same wherever this app waits on one: lines where
 * the answer will be, then what is being read. Under reduced motion
 * nothing moves; the lines and the words stay.
 */
export function Waiting({ line, lines, startSlow, className }: { line: string; lines: readonly number[]; startSlow?: boolean; className?: string }) {
  return <div className={`ai-waiting${className ? ` ${className}` : ''}`} aria-busy="true">
    <WaitLines widths={lines}/>
    <WaitingLine line={line} startSlow={startSlow}/>
  </div>
}
