import { useId, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { placesSettingQuery, type useAddressPlace } from '../../api/places'
import { useUpdateSettings } from '../../api/settings'
import { visibleConfirmationError } from '../../api/withConfirm'
import { FAILED_WORDS, fetchingWords, NO_PLACE, offWords, OWN_ADDRESS, placeOnMap, PLACES_CREDIT, PLACES_SETTING_AT, REGISTERED, roughlyWhere, UNAVAILABLE, type Place, type PlacesSource } from '../../lib/addressWords'
import { adminAwayWording } from '../../lib/adminAway'
import { useActivityManage } from '../../pages/activity/shared'
import { useSettingsAccess } from '../../pages/settings/shared'
import { OpensElsewhere } from '../Icon'
import { errorText } from '../settings/hooks'
import { Spinner } from '../settings/Frame'
import { useTakesFocus } from './focus'
import { Failed } from './Parts'
import { quietLink, smallButton } from './styles'

const small = 'text-[13px] leading-relaxed text-neutral-400'
const said = 'text-sm leading-relaxed text-neutral-300'

/** A part of an address's panel, under its small heading. */
export function PanelPart({ title, children }: { title: string; children: ReactNode }) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="px-6 pb-5 pt-3">
      <h3 id={id} className="text-xs font-semibold uppercase tracking-[.04em] text-dim">
        {title}
      </h3>
      {children}
    </section>
  )
}

/**
 * Roughly where an address away from home is and whose network it is on, or
 * why the server can't say. One at home or on the tailnet has no place, and
 * the panel's own line says where it is; the server's own address says what it
 * is a sign of. `network` is what the page knows until the server answers.
 */
export function AddressPlace({ of, network, now }: { of: ReturnType<typeof useAddressPlace>; network?: string; now: Date }) {
  const p = of.data
  // Turned on from here, the button goes with the press; what comes after it, the place itself in the end, has the focus.
  const [turnedOn, setTurnedOn] = useState(false)
  const box = useTakesFocus<HTMLDivElement>(turnedOn && p?.lookup !== 'off')
  if (p?.own) return <PanelPart title="This server’s own address"><p className={`mt-3 ${said}`}>{OWN_ADDRESS}</p></PanelPart>
  if ((p?.network ?? network) !== 'remote') return null
  return (
    <>
      <PanelPart title="Roughly where">
        {of.isPending && <p className="mt-3 text-sm text-neutral-400">Loading…</p>}
        <Failed of={of} />
        <div ref={box} tabIndex={-1} className="outline-none">
          {p && (p.lookup === 'ready' ? <Where place={p.place} now={now} /> : <NotYet lookup={p.lookup} asking={of.isFetching} onTurnedOn={() => setTurnedOn(true)} />)}
        </div>
      </PanelPart>
      {p?.place?.provider && (
        <PanelPart title="The network">
          <p className="mt-2 break-words text-[15px] font-semibold">{p.place.provider}</p>
          <p className={`mt-0.5 ${small}`}>The name this address is registered to.</p>
        </PanelPart>
      )}
    </>
  )
}

function Where({ place = {}, now }: { place?: Place; now: Date }) {
  const known = roughlyWhere(place, now)
  const map = placeOnMap(place)
  if (!known) return <p role="status" className={`mt-3 ${said}`}>{NO_PLACE}</p>
  return (
    <>
      <p role="status" className="mt-2 break-words text-[17px] font-semibold">{known.where}</p>
      {known.more && <p className="mt-0.5 text-sm tabular-nums text-neutral-300">{known.more}</p>}
      <p className={`mt-1.5 ${small}`}>{REGISTERED}</p>
      {map && (
        <p className="mt-2.5 text-[13.5px]">
          <a href={map.href} target="_blank" rel="noreferrer" className={quietLink}>
            {map.label}
            <OpensElsewhere />
          </a>
        </p>
      )}
    </>
  )
}

/** The server has nothing to look the address up in: the lookup is off, its databases are on their way, or they couldn't be fetched. */
function NotYet({ lookup, asking, onTurnedOn }: { lookup: 'off' | 'fetching' | 'failed'; asking: boolean; onTurnedOn: () => void }) {
  const manage = useActivityManage()
  const { adminLimit } = useSettingsAccess()
  // Whether it can be turned on, and what that fetches: read only by whoever may, and only where it is said.
  const setting = useQuery({ ...placesSettingQuery, enabled: manage && lookup !== 'failed' })
  const update = useUpdateSettings()
  if (setting.isLoading) return <p className="mt-3 text-sm text-neutral-400">Loading…</p>
  const { available = true, source } = setting.data ?? {}
  const off = lookup === 'off'
  const words = off ? (available ? offWords(source) : UNAVAILABLE) : lookup === 'fetching' ? fetchingWords(source) : FAILED_WORDS
  // Turned on, and the panel is about to say so.
  const turning = update.isPending || (update.isSuccess && asking)
  const refused = update.isError && visibleConfirmationError(update.error)
  return (
    <div className="mt-3">
      <p role="status" className={said}>
        {lookup === 'fetching' && <Spinner className="mr-2 align-[-2px]" />}
        {words}
      </p>
      {!manage && lookup !== 'fetching' && (
        <p className={`mt-2 ${small}`}>
          {off ? PLACES_SETTING_AT : 'Settings › Watch history says why.'} {adminLimit && adminAwayWording(adminLimit).long}
        </p>
      )}
      {manage && (
        <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-[13.5px]">
          {off && available && (
            <button type="button" disabled={turning} onClick={() => update.mutate({ placesEnabled: true }, { onSuccess: onTurnedOn })} className={`${smallButton} btn-primary`}>
              {turning ? 'Turning on…' : 'Turn on'}
            </button>
          )}
          <Link to="/settings/history" hash="places" className={quietLink}>
            {lookup === 'failed' ? 'See why in Settings' : 'More in Settings'}
          </Link>
        </div>
      )}
      {refused && <p role="alert" className="mt-2 text-sm text-red-400">{errorText(update.error)}</p>}
    </div>
  )
}

/** The credit a place's database asks for, wherever its places are shown. */
export function PlacesCredit({ source }: { source: PlacesSource }) {
  const { before, link, href, after } = PLACES_CREDIT[source]
  return (
    <p className="text-xs leading-relaxed text-dim">
      Looked up on this server. The address was sent nowhere.
      <span className="block">
        {before}
        <a href={href} target="_blank" rel="noreferrer" className={quietLink}>{link}</a>
        {after}
      </span>
    </p>
  )
}
