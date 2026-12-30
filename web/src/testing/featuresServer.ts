import recorded from '../lib/features.replies.json'
import type { FeaturesSeen } from '../lib/featuresSeen'
import { fakeServer, person } from './press'

// Setup & features against a new server's replies, recorded from a throwaway
// server with nothing set up, with the account's record of what it has seen.

export const FEATURES_ROUTES: [string, keyof typeof recorded | 'updates' | 'me'][] = [
  ['/api/settings', 'settings'], ['/api/libraries', 'libraries'], ['/api/settings/live-tv', 'liveTV'],
  ['/api/settings/live-tv/guide', 'liveTVGuide'], ['/api/integrations', 'integrations'], ['/api/lists', 'lists'],
  ['/api/rating-sources', 'ratings'], ['/api/settings/ai', 'serverAI'], ['/api/integrations/plex/connections', 'plex'],
  ['/api/users', 'users'], ['/api/settings/workers', 'workers'], ['/api/server', 'server'],
  ['/api/settings/updates', 'updates'], ['/api/auth/me', 'me'],
]

/** The page's own replies, the page's writes, and an admin whose auth status carries `seen`. */
export function featuresServer(seen: FeaturesSeen | null = { page: 'v3.5.2', strip: 'v3.5.2' }) {
  const s = fakeServer()
  const replies: Record<string, unknown> = {
    ...structuredClone(recorded),
    updates: { enabled: true, current: 'v3.5.2', development: false, install: 'binary', updateAvailable: false, currentNotes: '### Added\n\n- Places for addresses.' },
    me: { id: 1, name: 'Robin', isAdmin: true, ...(seen ? { featuresSeen: seen } : {}) },
  }
  for (const [path, name] of FEATURES_ROUTES) s.on('GET', path, () => ({ status: 200, body: replies[name] }))
  s.on('POST', '/api/auth/me/features-seen', () => ({ status: 204 }))
  s.on('PUT', '/api/settings', ({ body }) => {
    const add = (body as { setupPutAway?: { add?: string[] } }).setupPutAway?.add ?? []
    const settings = replies.settings as { setupPutAway: string[] }
    settings.setupPutAway = [...settings.setupPutAway, ...add]
    return { status: 200, body: settings }
  })
  const auth = person(true, { user: replies.me as never })
  return { s, replies, auth }
}
