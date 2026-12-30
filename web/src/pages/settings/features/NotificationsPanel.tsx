import { useEffect, useId, useRef, type ReactNode } from 'react'
import { Icon } from '../../../components/Icon'
import { Button } from '../../../components/settings/Frame'
import { useGo } from '../../../components/settings/hooks'
import { closedBrowserWords, NOTIFICATIONS_GUIDE } from '../../../lib/featuresPage'
import { fromFeatures } from '../../../lib/flowOrigin'

function Check({ ok, title, children, action }: { ok: boolean; title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <li className="flex gap-3">
      <span aria-hidden="true" className={`mt-0.5 grid size-6 shrink-0 place-items-center rounded-full border ${ok ? 'border-emerald-900 bg-emerald-950/60 text-emerald-300' : 'border-orange-900 text-warn'}`}>
        <Icon name={ok ? 'check' : 'warning'} size={14} strokeWidth={2.4} />
      </span>
      <div className="min-w-0">
        <b className={`block text-sm font-semibold ${ok ? 'text-neutral-100' : 'text-orange-200'}`}>{title}</b>
        <p className="text-[13.5px] text-neutral-400 [overflow-wrap:anywhere]">{children}</p>
        {action && <div className="mt-2">{action}</div>}
      </div>
    </li>
  )
}

/**
 * New episode notifications have nothing to turn on for the server: the
 * card says so, whether this address can reach a closed browser, and where
 * the owner's own switch is.
 */
export function NotificationsPanel({ outside, onClose }: { outside?: string; onClose: () => void }) {
  const go = useGo()
  const id = useId()
  // It opens in place of the button pressed: focus starts on it, so a screen reader reads it.
  const self = useRef<HTMLElement>(null)
  useEffect(() => { self.current?.focus() }, [])
  const closed = closedBrowserWords({
    origin: typeof window === 'undefined' ? '' : window.location.origin,
    secure: typeof window !== 'undefined' && window.isSecureContext,
    outside,
  })
  return (
    <section ref={self} tabIndex={-1} aria-labelledby={id} className="mt-3 rounded-lg border border-line-2 bg-ground/40 p-4 focus:outline-none">
      <h5 id={id} className="sr-only">How notifications work on this server</h5>
      <ul className="space-y-3">
        <Check ok title="Nothing to turn on for the server">Each person turns notifications on in their own Settings, in each browser and app.</Check>
        <Check ok title="In an open tab">A banner when a show someone follows gets a new episode.</Check>
        <Check
          ok={closed.ok}
          title={closed.title}
          action={!closed.ok && <Button small guarded onClick={() => go(fromFeatures('/settings/security/away'))}>Set up Away from home</Button>}
        >
          {closed.body}
        </Check>
        <Check ok title="On phones and tablets">Each app asks on its own device, the first time someone follows a show.</Check>
      </ul>
      <p className="mt-4 text-[13.5px] text-neutral-300">What to tell the others: open a show and choose <b className="font-semibold text-neutral-100">Notify me</b>.</p>
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <Button small variant="primary" className="w-full sm:w-auto" onClick={() => go('/settings/notifications')}>Turn on for me</Button>
        <a href={NOTIFICATIONS_GUIDE} target="_blank" rel="noreferrer" className="inline-flex min-h-[36px] items-center px-2 text-sm text-neutral-200 underline hover:text-neutral-100">How notifications work<span className="sr-only"> (opens in a new tab)</span></a>
        <Button small variant="quiet" onClick={onClose}>Close</Button>
      </div>
    </section>
  )
}
