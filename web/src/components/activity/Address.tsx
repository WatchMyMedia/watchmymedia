import { createContext, useContext, useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { activityAddressQuery } from '../../api/activity'
import { useAddressPlace } from '../../api/places'
import { inHistoryWords, newestOnly, NO_ADDRESS, NO_ADDRESS_WHY, onNetwork, PROXY_ADDRESSES_GUIDE, seenWords, viewingsLast } from '../../lib/addressWords'
import { useActivityAdmin } from '../../pages/activity/shared'
import { Dialog } from '../Dialog'
import { OpensElsewhere } from '../Icon'
import { useNow } from '../useNow'
import { AddressPlace, PanelPart } from './AddressPlace'
import { Failed } from './Parts'
import { PlacesCredit } from './PlacesCredit'
import { DeviceLink, PersonLink } from './links'
import { quietLink, smallButton } from './styles'

/**
 * An address a play came from. To an admin it is a button, for who else
 * connected from it; anyone else reads it. `network` is what its page knows of
 * it, said until the server answers.
 */
export function Address({ ip, network }: { ip: string; network?: string }) {
  const admin = useActivityAdmin()
  const held = useContext(Held)
  const [own, setOwn] = useState(false)
  if (!admin) return ip
  const open = held ? held.ip === ip : own
  return (
    <>
      <button
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={(e) => {
          // Safari leaves a pressed button without focus, and closing the panel gives it back to whatever had it.
          e.currentTarget.focus()
          if (held) held.open(ip, network)
          else setOwn(true)
        }}
        className="relative break-all text-left tabular-nums text-neutral-300 underline decoration-dotted underline-offset-[3px] before:absolute before:inset-x-0 before:-inset-y-1.5 before:content-[''] hover:text-accent aria-expanded:text-accent"
      >
        {ip}
      </button>
      {/* Over the page and not in the panel the address is in, some of which hold what is fixed inside them. */}
      {own && createPortal(<AddressPanel ip={ip} network={network} onClose={() => setOwn(false)} />, document.body)}
    </>
  )
}

/**
 * Where an admin would read a play's address and the server never learned
 * one. A play from away has none only when a proxy brought it and the server
 * couldn't tell who for, so that is said, with the way to what to do. Whose
 * proxy it was isn't known here, so nothing says it was the admin's.
 */
export function NoAddress({ network }: { network?: string }) {
  if (network !== 'remote') return NO_ADDRESS
  return (
    <>
      {NO_ADDRESS}. {NO_ADDRESS_WHY}{' '}
      <a href={PROXY_ADDRESSES_GUIDE} target="_blank" rel="noreferrer" className={quietLink}>
        What to do
        <OpensElsewhere />
      </a>
    </>
  )
}

const Held = createContext<{ ip?: string; open: (ip: string, network?: string) => void } | null>(null)

/**
 * Holds the panel of the addresses inside it, for a list whose rows go by
 * themselves: a play that ends takes its row with it, and the panel an admin
 * is reading must not go too. Its address's button may be gone when it
 * closes, and focus then goes to `back`.
 */
export function AddressesHeld({ back, children }: { back: () => void; children: ReactNode }) {
  const [shown, setShown] = useState<{ ip: string; network?: string }>()
  const lost = useRef(back)
  useEffect(() => {
    lost.current = back
  }, [back])
  // After the panel has given focus back: to nothing, if the button went.
  useEffect(() => {
    if (!shown && document.activeElement === document.body) lost.current()
  }, [shown])
  return (
    <Held value={{ ip: shown?.ip, open: (ip, network) => setShown({ ip, network }) }}>
      {children}
      {shown && createPortal(<AddressPanel ip={shown.ip} network={shown.network} onClose={() => setShown(undefined)} />, document.body)}
    </Held>
  )
}

/** An address: the kind of network it is on, when it was seen, roughly where it is and whose network that is, and who connected from it. */
function AddressPanel({ ip, network, onClose }: { ip: string; network?: string; onClose: () => void }) {
  const address = useQuery(activityAddressQuery(ip))
  const place = useAddressPlace(ip)
  const now = new Date(useNow(60_000))
  // A play going on now is in the history once it ends, and until then its address may be in none.
  const none = address.data === null
  const a = address.data ?? undefined
  // A link in it leads off the page it lies over; one opened in another tab doesn't.
  const leaving = (e: MouseEvent) => {
    if (e.defaultPrevented) onClose()
  }
  const known = a?.network ?? network
  // Whoever has the server's own address may be anywhere: the panel says what it is instead.
  const where = place.data?.own ? '' : onNetwork({ network: known })
  const credit = place.data?.place && place.data.source
  const footer = (a || credit) && (
    <div onClick={leaving} className="space-y-3 border-t border-line px-6 py-4">
      {a && (
        <Link to="/activity/history" search={{ ip: a.ip }} className={smallButton}>
          {inHistoryWords(a.viewings)}
        </Link>
      )}
      {credit && <PlacesCredit source={credit}>Looked up on this server. The address was sent nowhere.</PlacesCredit>}
    </div>
  )
  return (
    <Dialog
      side="right"
      width="max-w-[26rem]"
      title={<span className="break-all tabular-nums">{ip}</span>}
      subtitle={[where, a && seenWords(a.firstAt, a.lastAt, now)].filter(Boolean).join(' · ')}
      onClose={onClose}
      footer={footer}
    >
      <div onClick={leaving}>
        <AddressPlace of={place} network={known} now={now} />
        <PanelPart title="Who connected from it">
          {address.isPending && <p className="mt-3 text-sm text-neutral-400">Loading…</p>}
          {none && <p className="mt-3 text-sm text-neutral-300">No viewing in History came from this address.</p>}
          <Failed of={address} />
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
        </PanelPart>
      </div>
    </Dialog>
  )
}
