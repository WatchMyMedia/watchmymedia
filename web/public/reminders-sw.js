// WatchMyMedia's Live TV reminders and
// new-episode notices. An open WatchMyMedia tab
// shows each through this worker (ServiceWorkerRegistration.showNotification
// works where new Notification() doesn't, such as Android Chrome); choosing
// one opens its channel, its show's page or Home, in a tab already open when
// there is one (the page's listener takes only those paths). The worker
// handles no fetches, so nothing of the app is cached or served from it.
//
// From API level 45 the server also pushes new episodes to a browser that
// turned that on in Settings, with no tab open (Web Push). The push carries
// the notice's words, the page to open and the tag an open tab gives the
// same show's notice, so one replaces the other.

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  // Only a path on this server: the page put it there. "//host" and "/\host"
  // start with a slash but resolve to another site, so the origin is checked.
  let asked
  try { asked = new URL(event.notification.data?.path, self.location.origin) } catch { /* not a URL */ }
  const path = typeof event.notification.data?.path === 'string' && asked?.origin === self.location.origin ? asked.pathname + asked.search : '/live-tv'
  const url = new URL(path, self.location.origin).href
  event.waitUntil((async () => {
    const tabs = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
    const tab = tabs.find((c) => new URL(c.url).origin === self.location.origin)
    if (tab) {
      await tab.focus()
      tab.postMessage({ type: 'wmm.open', path })
      return
    }
    await self.clients.openWindow(url)
  })())
})

// A push: { type, title, body?, path, tag }, all strings. A type this worker
// doesn't know is left alone, as the server asks.
self.addEventListener('push', (event) => {
  let message
  try { message = event.data?.json() } catch { /* not JSON */ }
  if (!message || message.type !== 'new-episodes' || typeof message.title !== 'string') return
  const text = (value, otherwise) => (typeof value === 'string' ? value : otherwise)
  event.waitUntil(self.registration.showNotification(message.title, {
    body: text(message.body, ''),
    tag: text(message.tag, 'new-episodes'),
    icon: '/icon-192.png',
    data: { path: text(message.path, '/') },
  }))
})

// The browser replaced its subscription (Firefox does when its push service
// asks): give the server the new one with this browser's own sign-in, which
// the request carries in its cookie. Signed out, the server refuses it and
// nothing more comes, as after turning it off.
self.addEventListener('pushsubscriptionchange', (event) => {
  event.waitUntil((async () => {
    const key = event.oldSubscription?.options?.applicationServerKey
    const subscription = event.newSubscription ?? (key ? await self.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key }) : null)
    if (!subscription) return
    await fetch('/api/web-push/subscriptions', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(subscription.toJSON()),
    })
  })().catch(() => { /* the next visit to Settings shows it off */ }))
})
