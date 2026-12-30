import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { putAwayOf, usePutAway } from '../../../api/features'
import { settingsQuery } from '../../../api/settings'
import { liveTVActivityQuery, liveTVGuideSettingsQuery, liveTVRecordingSettingsQuery, liveTVSettingsQuery, librariesQuery, serverQuery } from '../../../api/queries'
import type { LiveGuideSettings } from '../../../api/liveTV'
import { liveGuideStatus } from '../../../lib/liveTVSettingsRules'
import { clearDismissed, LIVE_TV_PUT_AWAY, liveTVPutAway, readDismissed, writeDismissed, type LiveGuideKey } from '../../../lib/liveTVSettings'
import { GUIDE_API_LEVEL } from '../../../lib/liveGuide'
import { RECORDING_API_LEVEL } from '../../../lib/liveRecordings'
import { settingsHref } from '../../../lib/settingsRoutes'

/** An address under Settings › Live TV. */
export const tvHref = (...segments: (string | undefined)[]) => settingsHref('live-tv', ...segments)

/** Every write refreshes navigation, setup and settings, including a failed lineup refresh. */
export function useLiveMutation<T, V>(mutationFn: (variables: V) => Promise<T>) {
  const client = useQueryClient()
  return useMutation({ mutationFn, onSettled: () => client.invalidateQueries({ queryKey: ['live-tv'] }) })
}

/** Saves the listings' settings and keeps the reply, so the next step reads them at once. */
export function useGuideMutation<V>(mutationFn: (variables: V) => Promise<LiveGuideSettings>) {
  const client = useQueryClient()
  return useMutation({
    mutationFn,
    onSuccess: (data) => client.setQueryData(liveTVGuideSettingsQuery.queryKey, data),
    onSettled: () => client.invalidateQueries({ queryKey: ['live-tv'] }),
  })
}

/** What the server can do: listings from API 13, recordings from API 19. */
export function useLiveLevels() {
  const server = useQuery(serverQuery)
  const level = server.data?.apiLevel ?? 0
  return { guide: level >= GUIDE_API_LEVEL, recordings: level >= RECORDING_API_LEVEL, pending: server.isPending }
}

/** The guide's settings, asked again every few seconds while a fetch runs. */
export function useGuideSettings(enabled = true) {
  return useQuery({ ...liveTVGuideSettingsQuery, enabled, refetchInterval: (query) => (liveGuideStatus(query.state.data?.status.state ?? '').busy ? 3000 : false) })
}

export function useLiveSettings() {
  return useQuery(liveTVSettingsQuery)
}

/** People watching and recordings running now (Activity, which admins already read). */
export function useLiveActivity() {
  const activity = useQuery(liveTVActivityQuery)
  return { sessions: activity.data?.items ?? [], recordings: activity.data?.recordings ?? [], query: activity }
}

export function useRecordingSettings(enabled = true) {
  return useQuery({ ...liveTVRecordingSettingsQuery, enabled })
}

export function useLibraries() {
  const libraries = useQuery(librariesQuery)
  const items = libraries.data?.items ?? []
  return { query: libraries, tv: items.filter((l) => l.type === 'tv'), movies: items.filter((l) => l.type === 'movie') }
}

// A one-step task ends with a banner on the page it returns to. The
// banner waits here for that page, which shows it once.
type Flash = { title: string; body?: string }
const flashes = new Map<string, Flash>()
export function setFlash(page: string, flash: Flash) { flashes.set(page, flash) }
export function peekFlash(page: string) { return flashes.get(page) ?? null }
export function clearFlash(page: string) { flashes.delete(page) }

/**
 * The guide's tasks put away with Not now: on the server, beside Setup &
 * features' basics, so every admin and browser agrees; in this browser on a
 * server that keeps no such record. What this browser put away before its
 * server kept a record goes to the server once, and is then forgotten
 * here. `failed` is a Not now the server didn't keep.
 */
export function useNotNow(): { dismissed: string[]; notNow: (key: LiveGuideKey) => void; failed: unknown } {
  const settings = useQuery(settingsQuery)
  const kept = putAwayOf(settings.data)
  const putAway = usePutAway()
  const carry = usePutAway()
  const [local, setLocal] = useState(readDismissed)
  const carried = useRef(false)
  const { mutate: carryOver } = carry
  useEffect(() => {
    if (!kept || carried.current || !local.length) return
    carried.current = true
    const forget = () => { clearDismissed(); setLocal([]) }
    const onServer = liveTVPutAway(kept)
    const missing = local.filter((k) => !onServer.includes(k))
    if (!missing.length) forget()
    else carryOver({ add: missing.map((k) => `${LIVE_TV_PUT_AWAY}${k}`) }, { onSuccess: forget })
  }, [kept, local, carryOver])
  if (kept) {
    // Shown at once; the server's answer follows. This browser's own list stays until the server has it.
    const pending = putAway.isPending ? liveTVPutAway(putAway.variables?.add ?? []) : []
    const dismissed = [...new Set([...liveTVPutAway(kept), ...pending, ...local])]
    return { dismissed, notNow: (key) => putAway.mutate({ add: [`${LIVE_TV_PUT_AWAY}${key}`] }), failed: putAway.isError ? putAway.error : null }
  }
  return { dismissed: local, notNow: (key) => { const next = [...local, key]; setLocal(next); writeDismissed(next) }, failed: null }
}
