// @vitest-environment happy-dom
import { QueryClient } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ago, answer, holdClock, leo, sam } from '../../testing/household'
import { answerDialog, dialog, draw, fakeServer, key, person, press } from '../../testing/press'
import { Address } from './Address'

const DAY = 24 * 60
const away = {
  ip: '203.0.113.48', network: 'remote', viewings: 12, firstAt: ago(10 * DAY), lastAt: ago(60),
  seen: [
    { user: leo, device: { id: 30, name: 'Kitchen iPad' }, viewings: 9, lastAt: ago(60) },
    { user: sam, device: { id: 21, name: 'Living Room TV' }, viewings: 2, lastAt: ago(9 * DAY) },
    // Someone whose account is gone, and their device with it.
    { user: { id: 0, name: 'Nia' }, viewings: 1, lastAt: ago(10 * DAY) },
  ],
}

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, { '/api/activity/addresses/{address}': away })
})
afterEach(() => vi.useRealTimers())

const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()

describe('An address', () => {
  it('opens who connected from it over the page, and asks only then', async () => {
    const p = await draw(<Address ip="203.0.113.48" network="remote" />)
    const button = p.button('203.0.113.48')
    expect([button.getAttribute('aria-haspopup'), button.getAttribute('aria-expanded')]).toEqual(['dialog', 'false'])
    expect(server.sent).toEqual([])
    await press(button)
    expect(server.sent.map((s) => s.path)).toEqual(['/api/activity/addresses/203.0.113.48'])
    expect(button.getAttribute('aria-expanded')).toBe('true')
    const d = dialog()!
    expect(said(document.getElementById(d.getAttribute('aria-labelledby')!))).toBe('203.0.113.48')
    expect(said(d)).toContain('Away from home · first seen December 13, last today')
    expect([...d.querySelectorAll('li')].map(said)).toEqual(['LLeoKitchen iPad9 viewings · today', 'SSamLiving Room TV2 viewings · Dec 14', 'NNia (deleted)An unknown device1 viewing · Dec 13'])
    expect([...d.querySelectorAll('a')].map((a) => a.getAttribute('href'))).toEqual(['/activity/users/3', '/activity/devices/30', '/activity/users/2', '/activity/devices/21', expect.stringContaining('/activity/history?')])
    // The server says nothing of where in the world it is, and nor does this.
    expect(said(d)).not.toMatch(/where|location|provider|map/i)
  })

  it('says a home address and a tailnet’s for what they are', async () => {
    for (const [network, words] of [['local', 'On your home network'], ['tailnet', 'Over your tailnet']]) {
      answer(server, { '/api/activity/addresses/{address}': { ...away, network } })
      const p = await draw(<Address ip="192.168.1.52" network={network} />)
      await press(p.button('192.168.1.52'))
      expect(said(dialog())).toContain(`${words} · first seen`)
    }
  })

  it('is used from the keyboard: focus goes in, stays in, and comes back to the address', async () => {
    // happy-dom lays nothing out, and the dialog leaves out what isn't drawn.
    const drawn = vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{}] as never)
    const p = await draw(<><button type="button">Before</button><Address ip="203.0.113.48" /></>)
    const button = p.button('203.0.113.48')
    for (const close of [() => key(document.activeElement!, 'Escape'), () => press(dialog()!.querySelector('[aria-label="Close"]')!)]) {
      button.focus()
      await press(button)
      expect(document.activeElement?.getAttribute('aria-label')).toBe('Close')
      // Tab from its last link comes round to its first, and back.
      const links = dialog()!.querySelectorAll('a')
      links[links.length - 1].focus()
      await key(document.activeElement!, 'Tab')
      expect(document.activeElement?.getAttribute('aria-label')).toBe('Close')
      await close()
      expect(dialog()).toBeNull()
      expect(document.activeElement).toBe(button)
      expect(button.getAttribute('aria-expanded')).toBe('false')
    }
    // Pressed in a browser that gives a pressed button no focus, it takes it all the same.
    p.button('Before').focus()
    await press(button)
    await key(document.activeElement!, 'Escape')
    expect(document.activeElement).toBe(button)
    drawn.mockRestore()
  })

  it('goes with the page as a link in it is followed', async () => {
    const p = await draw(<Address ip="203.0.113.48" />)
    await press(p.button('203.0.113.48'))
    await press(p.button('See its 12 viewings in History'))
    expect(p.router.state.location.pathname).toBe('/activity/history')
    // By the address itself, whole: a search would also find those that only start the same.
    expect(p.router.state.location.search).toEqual({ ip: '203.0.113.48' })
    expect(dialog()).toBeNull()
  })

  it('opens for one nothing in the history came from, with what its page knows', async () => {
    server.on('GET', '/api/activity/addresses/{address}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'other words' } }))
    // Draws with the app's own way of asking again, which would keep "Loading…" up for a second try.
    const asks = await draw(<Address ip="203.0.113.48" network="remote" />, { qc: new QueryClient() })
    await press(asks.button('203.0.113.48'))
    expect(said(dialog())).toContain('No viewing in History came from this address.')
    expect(server.to('GET', '/api/activity/addresses/203.0.113.48')).toHaveLength(1)
    await key(document.activeElement!, 'Escape')
    server.sent.length = 0
    const p = await draw(<Address ip="2001:db8::1" network="remote" />)
    await press(p.button('2001:db8::1'))
    expect(server.sent[0].path).toBe('/api/activity/addresses/2001%3Adb8%3A%3A1')
    expect(said(dialog())).toBe('2001:db8::1Away from homeCloseWho connected from itNo viewing in History came from this address.')
    expect(dialog()!.querySelector('a')).toBeNull()
  })

  it('offers another try where it couldn’t be read', async () => {
    server.on('GET', '/api/activity/addresses/{address}', () => ({ status: 500, body: { title: 'Error', status: 500, detail: 'broken' } }))
    const p = await draw(<Address ip="203.0.113.48" />)
    await press(p.button('203.0.113.48'))
    expect(said(dialog())).toContain('broken')
    answer(server, { '/api/activity/addresses/{address}': away })
    await answerDialog(/^Try again/)
    expect(said(dialog())).toContain('Kitchen iPad')
  })

  it('is words alone to a member', async () => {
    const p = await draw(<Address ip="192.0.2.7" network="local" />, { auth: person(false) })
    expect(p.words()).toBe('192.0.2.7')
    expect(p.maybeButton(/./)).toBeUndefined()
  })
})
