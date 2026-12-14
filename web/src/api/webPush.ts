import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { NewWebPushSubscription, WebPushSubscription } from '../lib/webPush'

// Web Push for new episodes (API level 45): the server's key, and the
// browsers the signed-in person has it on in. Key: ['webPush',
// 'subscriptions'] for the list.

export const webPushSubscriptionsQuery = queryOptions({
  queryKey: ['webPush', 'subscriptions'],
  queryFn: async () => unwrap(await api.GET('/api/web-push/subscriptions')).subscriptions,
})

/** The server's public key, base64url: what a browser subscribes with. */
export async function webPushKey(): Promise<string> {
  return unwrap(await api.GET('/api/web-push/key')).publicKey
}

export async function addWebPushSubscription(body: NewWebPushSubscription): Promise<WebPushSubscription> {
  return unwrap(await api.POST('/api/web-push/subscriptions', { body }))
}

/** Gone already counts as removed. */
export async function removeWebPushSubscription(id: string): Promise<void> {
  unwrap(await api.DELETE('/api/web-push/subscriptions/{id}', { params: { path: { id } } }))
}
