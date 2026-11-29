import type { ReactNode } from 'react'
import { HTTPS_GUIDE } from '../lib/passkeys'
import { Message, Spinner } from './settings/Frame'

/** While the browser's own passkey window is open, which the page can't draw. */
export function BrowserWaiting({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <Message className={className} title={<span className="inline-flex items-center gap-2"><Spinner className="text-accent" />Waiting for your browser</span>}>
      {children}
    </Message>
  )
}

/** Why passkeys can't be used here, with the guide to an https address when the address is why. */
export function CantUseHere({ why }: { why: { body: string; guide: boolean } }) {
  return (
    <>
      {why.body}
      {why.guide && <> <a href={HTTPS_GUIDE} target="_blank" rel="noreferrer">How to give the server an https address<span className="sr-only"> (opens in a new tab)</span></a></>}
    </>
  )
}
