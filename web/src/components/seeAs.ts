import { useSyncExternalStore } from 'react'
import { useQuery } from '@tanstack/react-query'
import { userLimitsQuery } from '../api/limits'
import { usersQuery } from '../api/queries'
import { seeAsWhy } from '../lib/seeAs'

// Who this tab sees the app as: kept for the tab (sessionStorage) so a reload
// and every page after the first stay in See as, until Stop seeing as or an
// admin page ends it. The layout hands it to the API client (setViewAs), so
// every read the app sends then carries X-View-As.

const KEY = 'watchmymedia.seeAs'
let current = read()
const listeners = new Set<() => void>()

function read() {
  try {
    const n = Number(sessionStorage.getItem(KEY))
    return Number.isInteger(n) && n > 0 ? n : 0
  } catch {
    return 0
  }
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => { listeners.delete(l) }
}

/** The person this tab sees the app as, 0 for none. */
export function useSeeAs() {
  return useSyncExternalStore(subscribe, () => current, () => current)
}

export function seeingAs() {
  return current
}

/** Starts or stops seeing as a person (0 stops); returns whether it changed. */
export function setSeeAs(id: number) {
  if (id === current) return false
  current = id
  try {
    if (id) sessionStorage.setItem(KEY, String(id))
    else sessionStorage.removeItem(KEY)
  } catch {
    // storage blocked: See as lasts until this page is left
  }
  for (const l of listeners) l()
  return true
}

/** The person the tab sees the app as, by name, once the admin's list of people is read. */
export function useSeeAsPerson() {
  const id = useSeeAs()
  const users = useQuery({ ...usersQuery, enabled: id > 0 })
  const person = users.data?.items.find((u) => u.id === id)
  return { id, person, known: !users.isPending, missing: id > 0 && !!users.data && !person }
}

/** Why a card shows while seeing as someone, when it isn't the rating alone. */
export function useSeeAsWhy(item: { kind: string; tmdbId?: number; contentRating?: string }) {
  const id = useSeeAs()
  const limits = useQuery({ ...userLimitsQuery(id), enabled: id > 0, staleTime: 60_000 })
  return id ? seeAsWhy(limits.data?.limits, item) : null
}
