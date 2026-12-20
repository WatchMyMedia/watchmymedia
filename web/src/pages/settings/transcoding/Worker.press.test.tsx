// @vitest-environment happy-dom
// @vitest-environment-options {"url":"http://wmm.test/"}
import { QueryClient } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { beforeEach, describe, expect, it } from 'vitest'
import { removeWorker, testWorker, updateWorker, workerQuery } from '../../../api/workers'
import { HrefLink } from '../../../components/settings/Frame'
import { parseSettingsPath, settingsHref } from '../../../lib/settingsRoutes'
import { detail, hub, macWorker, VERSION, worker } from '../../../lib/workersStandIns'
import { registerPasswordPrompt } from '../../../api/withConfirm'
import { draw, fakeServer, key, person, press, settle, type } from '../../../testing/press'
import { WorkerPage } from './Worker'
import { TranscodingHub } from './Hub'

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

describe('what it can do', () => {
  it('says when it was tested on the 24-hour clock, as the rest of the page says times', async () => {
    const at = new Date()
    at.setHours(20, 17, 0, 0)
    const w = macWorker({ capabilities: { ...macWorker().capabilities!, detected: at.toISOString() } })
    server.on('GET', '/api/settings/workers/{name}', () => ({ status: 200, body: detail('Robin’s Mac mini', w) }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
    const d = await draw(<WorkerPage name="Robin’s Mac mini" />, { path: settingsHref('transcoding', 'workers', 'Robin’s Mac mini') })
    await settle()
    const tested = [...document.querySelectorAll('dt')].find((x) => x.textContent === 'Tested')
    expect(tested?.nextElementSibling?.textContent).toBe('today 20:17')
    expect(d.words()).not.toContain('8:17 PM')
  })

  it('offers Automatic with what it measured, then 1 to 16, as every app does', async () => {
    server.on('GET', '/api/settings/workers/{name}', () => ({ status: 200, body: detail('Robin’s Mac mini', macWorker({ maxPlays: 3 })) }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
    await draw(<WorkerPage name="Robin’s Mac mini" />, { path: settingsHref('transcoding', 'workers', 'Robin’s Mac mini') })
    await settle()
    const select = document.querySelector<HTMLSelectElement>('select')!
    expect([...select.options].map((o) => o.textContent)).toEqual(['Automatic (7)', ...Array.from({ length: 16 }, (_, i) => String(i + 1))])
    expect(select.value).toBe('3')
  })
})

describe('renaming a worker', () => {
  function named() {
    let name = 'Robin’s Mac mini'
    server.on('GET', '/api/settings/workers/{name}', ({ params }) => (params.name === name ? { status: 200, body: detail(name, { ...macWorker(), name }) } : { status: 404, body: { title: 'Not Found', status: 404 } }))
    server.on('PATCH', '/api/settings/workers/{name}', ({ body }) => {
      name = (body as { name: string }).name
      return { status: 200, body: detail(name, { ...macWorker(), name }) }
    })
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
  }
  function Page() {
    const path = useRouterState({ select: (s) => s.location.pathname })
    const page = parseSettingsPath(path)
    return page?.params?.name ? <WorkerPage name={page.params.name} /> : null
  }

  it('Cancel and Escape hand focus back to Rename', async () => {
    named()
    const d = await draw(<Page />, { path: settingsHref('transcoding', 'workers', 'Robin’s Mac mini') })
    await press(d.button('Rename'))
    await press(d.button('Cancel'))
    expect(document.activeElement).toBe(d.button('Rename'))
    await press(d.button('Rename'))
    await key(d.input('Rename Robin’s Mac mini'), 'Escape')
    expect(document.activeElement).toBe(d.button('Rename'))
  })

  it('the page at its new name says what changed, and Rename has focus again', async () => {
    named()
    const d = await draw(<Page />, { path: settingsHref('transcoding', 'workers', 'Robin’s Mac mini') })
    await press(d.button('Rename'))
    await type(d.input('Rename Robin’s Mac mini'), 'Study Mac')
    await press(d.button('Save'))
    await settle()
    expect(parseSettingsPath(d.path())?.params).toEqual({ name: 'Study Mac' })
    expect(document.querySelector('[role=status]')?.textContent).toBe('Renamed from Robin’s Mac mini. It goes by this name from now on.')
    expect(document.activeElement).toBe(d.button('Rename'))
  })
})

describe('removing a worker', () => {
  function Pages() {
    const path = useRouterState({ select: (s) => s.location.pathname })
    const page = parseSettingsPath(path)
    return page?.params?.name ? <WorkerPage name={page.params.name} /> : <TranscodingHub />
  }

  it('says how to bring it back apart from what stays, and Transcoding says what was removed', async () => {
    server.on('GET', '/api/settings/workers/{name}', () => ({ status: 200, body: detail('Robin’s Mac mini', macWorker({ used: 0 })) }))
    server.on('DELETE', '/api/settings/workers/{name}', () => ({ status: 204 }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
    // Transcoding itself, as it is once the worker has gone.
    server.on('GET', '/api/settings', () => ({ status: 200, body: { hwaccel: 'auto', capabilities: hub().server.capabilities, hardwareDiagnostics: [] } }))
    server.on('GET', '/api/settings/workers', () => ({ status: 200, body: hub({ workers: [worker('node-a')] }) }))
    const d = await draw(<Pages />, { path: settingsHref('transcoding', 'workers', 'Robin’s Mac mini') })
    await press(d.button('Remove…'))
    const dialog = document.querySelector('[role=dialog]')!
    // Under Stays, only what stays; how to bring it back is said on its own.
    const kept = [...dialog.querySelectorAll('div')].find((x) => x.firstElementChild?.textContent === 'Stays')!
    expect([...kept.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['The other workers.'])
    expect(dialog.textContent).toContain('To bring it back, set it up on the Mac and approve it again.')
    await press(d.button('Remove'))
    expect(server.to('DELETE', `/api/settings/workers/${encodeURIComponent('Robin’s Mac mini')}`)).toHaveLength(1)
    expect(d.path()).toBe('/settings/transcoding')
    expect(d.words()).toContain('Robin’s Mac mini was removed')
    expect(d.words()).toContain('Its key is revoked, so it no longer converts for this server. To bring it back, set it up on the Mac and approve it again.')
    expect(document.activeElement?.textContent).toContain('Robin’s Mac mini was removed')
  })
})

describe('removing a worker away from home', () => {
  it('Remove carries the lock, and the password step comes before the removal', async () => {
    let confirmed = false
    server.on('GET', '/api/settings/workers/{name}', () => ({ status: 200, body: detail('Robin’s Mac mini', macWorker({ used: 0 })) }))
    server.on('DELETE', '/api/settings/workers/{name}', () => (confirmed ? { status: 204 } : { status: 403, body: { type: 'https://watchmy.media/problems/confirm-password', title: 'Forbidden', status: 403 } }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
    const asked: string[] = []
    const stop = registerPasswordPrompt(async (action) => { asked.push(action); confirmed = true })
    try {
      const d = await draw(<WorkerPage name="Robin’s Mac mini" />, { auth: person(true, { onAdminNetwork: false }), path: settingsHref('transcoding', 'workers', 'Robin’s Mac mini') })
      expect(d.button(/^Remove…/).textContent).toBe('Remove… (asks for your password)')
      await press(d.button(/^Remove…/))
      const remove = [...document.querySelectorAll('[role=dialog] button')].find((b) => b.textContent?.startsWith('Remove ('))
      expect(remove?.textContent).toBe('Remove (asks for your password)')
      await press(remove as HTMLButtonElement)
      expect(asked).toEqual(['remove a worker'])
      expect(server.to('DELETE', `/api/settings/workers/${encodeURIComponent('Robin’s Mac mini')}`)).toHaveLength(2)
      expect(d.path()).toBe('/settings/transcoding')
    } finally {
      stop()
    }
  })
})

describe('a worker’s name as its page says it', () => {
  // A name that reverses what follows it, as a machine may call itself: set apart, it can't turn the sentence round.
  const NAME = 'nas\u202Ebox'
  const bdis = () => [...document.querySelectorAll('bdi')].map((b) => b.textContent)

  it('is set apart in the banner, the rows and Remove’s dialog, and breaks anywhere', async () => {
    server.on('GET', '/api/settings/workers/{name}', () => ({ status: 200, body: detail(NAME, { ownKey: true, state: 'needs_update', duplicateFrom: undefined }) }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
    const d = await draw(<WorkerPage name={NAME} />, { path: settingsHref('transcoding', 'workers', NAME) })
    const banner = [...document.querySelectorAll('b, strong, p, div')].find((x) => x.textContent === `${NAME} needs an update`)!
    expect(banner.querySelector('bdi')?.textContent).toBe(NAME)
    expect(banner.querySelector('bdi')?.className).toContain('[overflow-wrap:anywhere]')
    await press(d.button('Remove…'))
    const dialog = document.querySelector('[role=dialog]')!
    expect(dialog.querySelector('h2 bdi, h3 bdi')?.textContent).toBe(NAME)
    expect(bdis().filter((t) => t === NAME).length).toBeGreaterThanOrEqual(4)
  })

  it('the second-machine banner’s Remove… carries the lock away from home', async () => {
    server.on('GET', '/api/settings/workers/{name}', () => ({ status: 200, body: detail(NAME, { ownKey: true, duplicateFrom: '192.0.2.77' }) }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
    const d = await draw(<WorkerPage name={NAME} />, { auth: person(true, { onAdminNetwork: false }), path: settingsHref('transcoding', 'workers', NAME) })
    expect(d.words()).toContain(`Another machine is using ${NAME}’s key`)
    const removes = [...document.querySelectorAll('button')].filter((b) => b.textContent?.startsWith('Remove…'))
    expect(removes.map((b) => b.textContent)).toEqual(['Remove… (asks for your password)', 'Remove… (asks for your password)'])
    expect(bdis()).toContain(NAME)
  })

  it('the not-seen banner’s Remove… carries the lock away from home too, as every Remove… does', async () => {
    server.on('GET', '/api/settings/workers/{name}', () => ({ status: 200, body: detail(NAME, { ownKey: true, state: 'not_answering', joined: false, lastSeen: '2026-12-09T18:00:00Z' }) }))
    server.on('GET', '/api/server', () => ({ status: 200, body: { name: 'Lantern House', version: VERSION } }))
    const d = await draw(<WorkerPage name={NAME} />, { auth: person(true, { onAdminNetwork: false }), path: settingsHref('transcoding', 'workers', NAME) })
    expect(d.words()).toContain(`${NAME} hasn’t been seen since 9 December`)
    const removes = [...document.querySelectorAll('button')].filter((b) => b.textContent?.startsWith('Remove…'))
    expect(removes.map((b) => b.textContent)).toEqual(['Remove… (asks for your password)', 'Remove… (asks for your password)'])
  })
})
