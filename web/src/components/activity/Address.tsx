import { useState, type MouseEvent } from 'react'
import { createPortal } from 'react-dom'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { activityAddressQuery } from '../../api/activity'
import { ApiError } from '../../api/client'
import { inHistoryWords, newestOnly, onNetwork, seenWords, viewingsLast } from '../../lib/addressWords'
import { useActivityAdmin } from '../../pages/activity/shared'
import { Dialog } from '../Dialog'
import { useNow } from '../useNow'
import { Failed } from './Parts'
import { DeviceLink, PersonLink } from './links'
import { smallButton } from './styles'

/**
 * An address a play came from. To an admin it is a button, for who else
 * connected from it; anyone else reads it. `network` is what its page knows of
 * it, said until the server answers.
 */
export function Address({ ip, network }: { ip: string; network?: string }) {
  const admin = useActivityAdmin()
  const [open, setOpen] = useState(false)
  if (!admin) return ip
  return (
    <>
      <button
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={(e) => {
          // Safari leaves a pressed button without focus, and closing the panel gives it back to whatever had it.
          e.currentTarget.focus()
          setOpen(true)
        }}
        className="relative break-all text-left tabular-nums text-neutral-300 underline decoration-dotted underline-offset-[3px] before:absolute before:inset-x-0 before:-inset-y-1.5 before:content-[''] hover:text-accent aria-expanded:text-accent"
      >
        {ip}
      </button>
      {/* Over the page and not in the panel the address is in, some of which hold what is fixed inside them. */}
      {open && createPortal(<AddressPanel ip={ip} network={network} onClose={() => setOpen(false)} />, document.body)}
    </>
  )
}

/** An address: the kind of network it is on, when it was seen, and who connected from it. */
function AddressPanel({ ip, network, onClose }: { ip: string; network?: string; onClose: () => void }) {
  const address = useQuery(activityAddressQuery(ip))
  const now = new Date(useNow(60_000))
  // A play going on now is in the history once it ends, and until then its address may be in none.
  const none = address.error instanceof ApiError && address.error.status === 404
  const a = none ? undefined : address.data
  // A link in it leads off the page it lies over; one opened in another tab doesn't.
  const leaving = (e: MouseEvent) => {
    if (e.defaultPrevented) onClose()
  }
  const footer = a && (
    <div onClick={leaving} className="border-t border-line px-6 py-4">
      <Link to="/activity/history" search={{ q: a.ip }} className={smallButton}>
        {inHistoryWords(a.viewings)}
      </Link>
    </div>
  )
  return (
    <Dialog
      side="right"
      width="max-w-[26rem]"
      title={<span className="break-all tabular-nums">{ip}</span>}
      subtitle={[onNetwork(a?.network ?? network), a && seenWords(a.firstAt, a.lastAt, now)].filter(Boolean).join(' · ')}
      onClose={onClose}
      footer={footer}
    >
      <section aria-labelledby="h-connected" onClick={leaving} className="px-6 pb-5 pt-3">
        <h3 id="h-connected" className="text-xs font-semibold uppercase tracking-[.04em] text-dim">
          Who connected from it
        </h3>
        {address.isPending && <p className="mt-3 text-sm text-neutral-400">Loading…</p>}
        {none ? <p className="mt-3 text-sm text-neutral-300">No viewing in History came from this address.</p> : <Failed of={address} />}
        {a && (
          <ul className="mt-1.5 divide-y divide-line">
            {a.seen.map((s) => (
              <li key={`${s.user.id}/${s.user.name}/${s.device?.id}`} className="flex items-baseline gap-3 py-2.5">
                <span className="min-w-0 flex-1">
                  <PersonLink person={s.user} className="max-w-full text-sm font-semibold" />
                  <span className="block break-words pl-[34px] text-[12.5px] text-neutral-400">
                    <DeviceLink device={s.device} />
                  </span>
                </span>
                <span className="shrink-0 text-[13px] tabular-nums text-neutral-400">{viewingsLast(s, now)}</span>
              </li>
            ))}
          </ul>
        )}
        {a && newestOnly(a.seen) && <p className="mt-2 text-[13px] text-neutral-400">{newestOnly(a.seen)}</p>}
      </section>
    </Dialog>
  )
}
