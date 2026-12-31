import { useCallback, useEffect, useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { addWebPushSubscription, removeWebPushSubscription, webPushKey, webPushSubscriptionsQuery } from '../api/webPush'
import { notifyPermission, reminderWorker, requestNotify } from '../lib/browserNotices'
import {
  hostOf, ownerOfDevice, ownerOfHost, pushDevice, pushLabel, pushPlace, turnOffPush, turnOnPush, type PushBrowserParts, type PushDevice, type PushPlace,
  type PushServerParts, type PushTask, type WebPushSubscription,
} from '../lib/webPush'
import { newEpisodesChanged } from './newEpisodeHooks'

// Settings › You › Notifications' Even when WatchMyMedia is closed: this
// browser's subscription, the server's list of browsers, and the steps
// that turn it on and off here or remove another browser.

/** This browser, read once: the user agent and whether it was opened from the Home Screen. */
export function browserPushDevice(): PushDevice {
  if (typeof navigator === 'undefined') return { homeScreen: false }
  const homeScreen = (typeof window !== 'undefined' && window.matchMedia?.('(display-mode: standalone)').matches) || (navigator as { standalone?: boolean }).standalone === true
  return pushDevice(navigator.userAgent, navigator.maxTouchPoints ?? 0, homeScreen)
}

export function browserPushPlace(device: PushDevice): PushPlace {
  if (typeof window === 'undefined') return 'unsupported'
  const push = 'PushManager' in window && 'serviceWorker' in navigator && 'Notification' in window
  return pushPlace({ secure: window.isSecureContext, push, device })
}

const browserParts: PushBrowserParts = {
  permission: notifyPermission,
  ask: requestNotify,
  manager: async () => (await reminderWorker())?.pushManager,
}
const serverParts: PushServerParts = { key: webPushKey, add: addWebPushSubscription, remove: removeWebPushSubscription }

/** The browser's subscription, if it has one, read without registering the worker. */
async function subscriptionHost(): Promise<string | undefined> {
  const registration = await navigator.serviceWorker.getRegistration('/')
  const subscription = await registration?.pushManager?.getSubscription()
  return subscription ? hostOf(subscription.endpoint) : undefined
}

/** A removal's outcome, for the line under the list. */
export type Removal = { subscription: WebPushSubscription; ok: boolean }

/**
 * `enabled` is the server's level. On a plain http:// address the list
 * isn't asked for, as the page draws none there. `permission` is read
 * again by the page as it changes, and the browser's subscription with
 * it: blocking notifications ends a browser's subscriptions.
 */
export function useWebPush({ enabled, permission }: { enabled: boolean; permission: NotificationPermission | 'unsupported' }) {
  const qc = useQueryClient()
  const [device] = useState(browserPushDevice)
  const place = useMemo(() => browserPushPlace(device), [device])
  const list = useQuery({ ...webPushSubscriptionsQuery, enabled: enabled && place !== 'http' })
  const [here, setHere] = useState<{ read: boolean; host?: string }>({ read: false })
  const [task, setTask] = useState<PushTask>({ kind: 'idle' })
  const [removing, setRemoving] = useState<string>()
  const [removal, setRemoval] = useState<Removal>()
  const active = enabled && place === 'ok'

  useEffect(() => {
    if (!active) return
    let gone = false
    subscriptionHost().then((host) => { if (!gone) setHere({ read: true, host }) }, () => { if (!gone) setHere({ read: true }) })
    return () => { gone = true }
  }, [active, permission])

  const current = list.data?.find((s) => s.current)
  const known = here.read && list.isSuccess
  const on = known && !!here.host && !!current
  const owner = ownerOfHost(here.host) ?? ownerOfDevice(device)

  const forget = useCallback((id: string | undefined) => {
    qc.setQueryData(webPushSubscriptionsQuery.queryKey, (old) => old?.filter((s) => s.id !== id))
    void qc.invalidateQueries({ queryKey: webPushSubscriptionsQuery.queryKey })
  }, [qc])

  const turnOn = useCallback(async () => {
    setRemoval(undefined)
    setTask({ kind: 'idle' })
    const result = await turnOnPush(browserParts, serverParts, {
      label: pushLabel(device),
      asking: () => setTask({ kind: 'asking' }),
      turning: () => setTask({ kind: 'turning' }),
    })
    // The answer to the browser's prompt redraws what reads the permission.
    newEpisodesChanged()
    if (result.ok) {
      setHere({ read: true, host: result.host })
      qc.setQueryData(webPushSubscriptionsQuery.queryKey, (old) => [result.subscription, ...(old ?? []).filter((s) => s.id !== result.subscription.id && !s.current)])
      void qc.invalidateQueries({ queryKey: webPushSubscriptionsQuery.queryKey })
      setTask({ kind: 'idle' })
    } else if (result.why === 'failed') setTask({ kind: 'failed', why: result.failure })
    else setTask({ kind: result.why === 'refused' ? 'refused' : 'idle' })
  }, [device, qc])

  const turnOff = useCallback(async () => {
    setRemoval(undefined)
    setTask({ kind: 'turningOff' })
    const id = current?.id
    if (!(await turnOffPush(browserParts, serverParts, id))) {
      setTask({ kind: 'offFailed' })
      return
    }
    setHere({ read: true })
    forget(id)
    setTask({ kind: 'turnedOff' })
  }, [current?.id, forget])

  /** Remove in the list: this browser's own is turned off here too. */
  const remove = useCallback(async (s: WebPushSubscription) => {
    setRemoval(undefined)
    setRemoving(s.id)
    const ok = s.current
      ? await turnOffPush(browserParts, serverParts, s.id)
      : await removeWebPushSubscription(s.id).then(() => true, () => false)
    setRemoving(undefined)
    setRemoval({ subscription: s, ok })
    if (!ok) return
    if (s.current) {
      setHere({ read: true })
      setTask({ kind: 'idle' })
    }
    forget(s.id)
  }, [forget])

  return { device, place, list, known, on, owner, task, turnOn, turnOff, remove, removing, removal }
}
