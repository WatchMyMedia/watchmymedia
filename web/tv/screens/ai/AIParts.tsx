import type { ReactNode } from 'react'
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
