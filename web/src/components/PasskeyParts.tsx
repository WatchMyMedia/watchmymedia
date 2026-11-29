import type { ReactNode } from 'react'
import { Message, Spinner } from './settings/Frame'

/** While the browser's own passkey window is open, which the page can't draw. */
export function BrowserWaiting({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <Message className={className} title={<span className="inline-flex items-center gap-2"><Spinner className="text-accent" />Waiting for your browser</span>}>
      {children}
    </Message>
  )
}
