import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { placesInUseQuery } from '../../api/places'
import { PLACES_CREDIT, type PlacesSource } from '../../lib/addressWords'
import { useActivityAdmin } from '../../pages/activity/shared'
import { quietLink } from './styles'

/** The credit a place's database asks for, wherever its places are shown, under anything else said of them. */
export function PlacesCredit({ source, className = '', children }: { source: PlacesSource; className?: string; children?: ReactNode }) {
  const { before, link, href, after } = PLACES_CREDIT[source]
  return (
    <p className={`text-xs leading-relaxed text-dim ${className}`}>
      {children}
      <span className="block">
        {before}
        <a href={href} target="_blank" rel="noreferrer" className={quietLink}>{link}</a>
        {after}
      </span>
    </p>
  )
}

/**
 * The same credit at the foot of a page with a town on any of its `rows`.
 * Whose databases they are is asked only once a row has a town: a server that
 * looks nothing up sends none, and is asked nothing more.
 */
export function TownsCredit({ rows }: { rows: readonly { near?: string }[] }) {
  const admin = useActivityAdmin()
  const owed = admin && rows.some((r) => r.near)
  const { data } = useQuery({ ...placesInUseQuery, enabled: owed })
  return owed && data?.lookup === 'ready' && data.source ? <PlacesCredit source={data.source} className="mt-7" /> : null
}
