import { useEffect, useRef } from 'react'
import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from './client'
import { invalidateActivity } from './eventInvalidation'
import { settingsQuery } from './settings'

// Roughly where an address is, which the server looks up in databases on its
// own disk, and the setting that has it fetch them. Turning it on or off and
// a MaxMind key are saved as any setting is (useUpdateSettings), which reads
// Activity again: its rows say a town only while the lookup is on.

/** How often to ask again while the server is fetching the databases, which takes it a minute or a few. */
export const WHILE_FETCHING_MS = 4_000

/** Roughly where an address is, and whose network it is on (admins). Asked as its panel opens, and again while the databases are on their way. */
export const addressPlaceQuery = (address: string) =>
  queryOptions({
    queryKey: ['activity', 'addresses', address, 'place'],
    queryFn: async () => unwrap(await api.GET('/api/activity/addresses/{address}/place', { params: { path: { address } } })),
    // It costs the server a look at its own disk, and an answer from before the setting changed is no answer.
    staleTime: 0,
    refetchInterval: (q) => (q.state.data?.lookup === 'fetching' ? WHILE_FETCHING_MS : false),
  })

export function useAddressPlace(address: string) {
  const qc = useQueryClient()
  const place = useQuery(addressPlaceQuery(address))
  const lookup = place.data?.lookup
  const was = useRef(lookup)
  useEffect(() => {
    // The page the panel lies over can say a town beside its addresses now too.
    if (was.current === 'fetching' && lookup === 'ready') invalidateActivity(qc)
    was.current = lookup
  }, [lookup, qc])
  return place
}

/**
 * Whether addresses are looked up now, and in whose databases (admins): whose
 * credit a page that says a town owes. Under Activity's own key, so it is read
 * again with the page's rows, as the lookup is turned on or off or its
 * databases come in.
 */
export const placesInUseQuery = queryOptions({
  queryKey: ['activity', 'places'],
  queryFn: async () => unwrap(await api.GET('/api/activity/places')),
})

/** The lookup as Settings has it, for whoever may open server settings; undefined on a server without one. */
export const placesSettingQuery = queryOptions({ ...settingsQuery, select: (s) => s.places })

/** Has the server ask for newer databases now. It answers at once, and the setting says how it went. */
export function useFetchPlaces() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => unwrap(await api.POST('/api/settings/places/fetch')),
    onSuccess: (places) => qc.setQueryData(settingsQuery.queryKey, (s) => s && { ...s, places }),
  })
}
