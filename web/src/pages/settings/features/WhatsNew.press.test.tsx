// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import recorded from '../../../lib/features.replies.json'
import { draw, fakeServer, press, settle } from '../../../testing/press'
import { WhatsNew } from './WhatsNew'

// What's new in this version: the notes the server carries, while they
// come, when they don't, and on a build that carries none.

const status = (currentNotes?: string) => ({ enabled: true, current: 'v3.5.2', development: false, install: 'binary', updateAvailable: false, ...(currentNotes === undefined ? {} : { currentNotes }) })

function server(updates: () => { status: number; body: unknown } | Promise<never>) {
  const s = fakeServer()
  s.on('GET', '/api/server', () => ({ status: 200, body: recorded.server }))
  s.on('GET', '/api/settings/updates', updates)
  return s
}

const article = () => document.querySelector('article')

describe('What’s new in this version', () => {
  it('draws the notes’ headings, lists, bold and emphasis, and links nothing it shouldn’t', async () => {
    server(() => ({ status: 200, body: status('### Added\n\n- **Where addresses are**, in *Watch history*.\n- A [guide](https://example.com/guide) and [a trap](javascript:void).') }))
    const d = await draw(<WhatsNew />, { path: '/settings/features/whats-new' })
    expect(d.words()).toContain('What’s new in 3.5.2')
    expect(article()!.querySelector('h3')!.textContent).toBe('Added')
    expect([...article()!.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['Where addresses are, in Watch history.', 'A guide and a trap.'])
    expect(article()!.querySelector('b')!.textContent).toBe('Where addresses are')
    expect(article()!.querySelector('em')!.textContent).toBe('Watch history')
    expect([...article()!.querySelectorAll('a')].map((a) => a.getAttribute('href'))).toEqual(['https://example.com/guide'])
  })

  it('keeps its shape while the notes come', async () => {
    server(() => new Promise<never>(() => {}))
    const d = await draw(<WhatsNew />, { path: '/settings/features/whats-new' })
    expect(article()).toBeNull()
    expect(d.words()).not.toContain('No notes for this build')
    expect(d.words()).not.toContain('Couldn’t load the notes')
  })

  it('says when the notes didn’t come, and tries again', async () => {
    let fail = true
    server(() => (fail ? { status: 500, body: { title: 'Internal Server Error', status: 500 } } : { status: 200, body: status('- Places for addresses.') }))
    const d = await draw(<WhatsNew />, { path: '/settings/features/whats-new' })
    expect(d.words()).toContain('Couldn’t load the notes')
    fail = false
    await press(d.button('Try again'))
    await settle()
    expect(article()!.textContent).toContain('Places for addresses.')
  })

  it('says a build that isn’t a release carries none, and links the earlier ones', async () => {
    server(() => ({ status: 200, body: status() }))
    const d = await draw(<WhatsNew />, { path: '/settings/features/whats-new' })
    expect(d.words()).toContain('No notes for this build')
    expect(d.button('Earlier versions, on GitHub').getAttribute('href')).toBe('https://github.com/WatchMyMedia/watchmymedia/releases')
    await press(d.button('Back to Setup & features'))
    expect(d.path()).toBe('/settings/features')
  })
})
