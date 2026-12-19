// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { QueryClient } from '@tanstack/react-query'
import { beforeEach, describe, expect, it } from 'vitest'
import { removeWorker, testWorker, updateWorker, workerQuery } from '../../../api/workers'
import { HrefLink } from '../../../components/settings/Frame'
import { parseSettingsPath, settingsHref } from '../../../lib/settingsRoutes'
import { draw, fakeServer, press } from '../../../testing/press'

// A worker's page pressed, against a stand-in server.

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  server = fakeServer()
})

// Names the server allows: it refuses a slash, "add", "requests" and a name of dots only, which a browser would read as a step up.
const NAMES = ['node.local', 'a..b', '..x', 'x.', '. .', 'nas box', ' lead', '50%', '%2F', '%41', 'a#b', 'a?b', 'a&b=c', 'a+b', 'é', 'Robin’s Mac mini', 'add-on', 'requests 2', '[1]', '~x']

describe('a worker’s name in its address', () => {
  it('its link opens its own page, whatever the name has in it', async () => {
    for (const name of NAMES) {
      const href = settingsHref('transcoding', 'workers', name)
      // As the browser reads it: no step up, nothing cut off as a fragment or a query.
      const url = new URL(href, 'http://wmm.test/')
      expect(url.pathname, name).toBe(href)
      expect(url.search + url.hash, name).toBe('')
      // As the app reads it, followed through the router.
      const page = await draw(<HrefLink href={href}>Open it</HrefLink>)
      await press(page.button('Open it'))
      expect(parseSettingsPath(page.path()), name).toMatchObject({ tab: 'transcoding', task: 'worker', params: { name } })
    }
  })

  it('a request about it names it and no other path', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    for (const name of NAMES) {
      server.sent.length = 0
      await qc.fetchQuery(workerQuery(name)).catch(() => undefined)
      await updateWorker(name, { paused: true }).catch(() => undefined)
      await testWorker(name).catch(() => undefined)
      await removeWorker(name).catch(() => undefined)
      expect(server.sent.map((s) => s.method), name).toEqual(['GET', 'PATCH', 'POST', 'DELETE'])
      for (const s of server.sent) {
        const parts = s.path.split('/')
        const tail = s.method === 'POST' ? parts.slice(-2) : parts.slice(-1)
        expect(parts.slice(0, 4), name).toEqual(['', 'api', 'settings', 'workers'])
        expect(decodeURIComponent(tail[0]), name).toBe(name)
        if (s.method === 'POST') expect(tail[1]).toBe('test')
        expect(parts.length, name).toBe(s.method === 'POST' ? 6 : 5)
      }
    }
  })

  it('a name of dots only is the one the server must refuse: a browser reads it as a step up', () => {
    for (const name of ['.', '..']) {
      expect(new URL(settingsHref('transcoding', 'workers', name), 'http://wmm.test/').pathname).not.toContain(`/workers/${name}`)
    }
  })
})
