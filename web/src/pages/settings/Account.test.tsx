import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { renderToStaticMarkup } from 'react-dom/server'
import { beforeEach, describe, expect, it } from 'vitest'
import { sessionsQuery } from '../../api/account'
import type { components } from '../../api/schema'
import { AuthContext, type AuthContextValue } from '../../authContext'
import { AccountSettings } from './Account'

// What Settings › Account & devices draws for each signed-in device, from a
// list already in the cache: Sign out on every row, and Remove restore key
// on a phone whose app keeps a key here. Nothing is fetched.

type Session = components['schemas']['Session']

const session = (over: Partial<Session>): Session => ({
  id: 's1', kind: 'device', name: 'Living room TV', product: 'WatchMyMedia for Google TV', version: '1.4.3', createdAt: '2026-01-01T00:00:00Z',
  lastSeenAt: '2026-01-02T00:00:00Z', expiresAt: '2027-01-01T00:00:00Z', lastIp: '192.0.2.40', current: false, userId: 1, userName: 'Robin', ...over,
})
const browser = session({ id: 's-browser', kind: 'browser', name: 'Firefox on macOS', product: undefined, version: undefined, current: true })
const tv = session({ id: 's-tv' })
const phone = session({ id: 's-phone', name: 'Pixel 9', product: 'WatchMyMedia for Android', version: '1.5.0', restoreKey: true })

let qc: QueryClient
beforeEach(() => {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
})

const robin = { status: 'ready', user: { id: 1, name: 'Robin', isAdmin: false } } as AuthContextValue

async function draw(items: Session[]): Promise<string> {
  qc.setQueryData(sessionsQuery(false).queryKey, { items } as never)
  const router = createRouter({ routeTree: createRootRoute({ component: AccountSettings }), history: createMemoryHistory({ initialEntries: ['/settings/account'] }) })
  await router.load()
  return renderToStaticMarkup(
    <AuthContext.Provider value={robin}>
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AuthContext.Provider>,
  )
}

const text = (html: string) => html.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim()
/** The words of the row that names the device. */
const row = (html: string, name: string) => text(html).split(/(?=Firefox on macOS|Living room TV|Pixel 9)/).find((r) => r.startsWith(name)) ?? ''

describe('signed-in devices', () => {
  it('offers Remove restore key only on the phone that keeps one, beside its Sign out', async () => {
    const html = await draw([browser, tv, phone])
    expect(html.match(/Remove restore key…/g)).toHaveLength(1)
    expect(row(html, 'Pixel 9')).toContain('Remove restore key… Sign out…')
    expect(row(html, 'Living room TV')).not.toContain('restore key')
    expect(row(html, 'Firefox on macOS')).not.toContain('restore key')
    expect(html.match(/Sign out…/g)).toHaveLength(3)
  })

  it('offers none for a server that doesn’t say which devices keep one', async () => {
    const html = await draw([browser, session({ ...phone, restoreKey: undefined })])
    expect(html).not.toContain('restore key')
  })
})
