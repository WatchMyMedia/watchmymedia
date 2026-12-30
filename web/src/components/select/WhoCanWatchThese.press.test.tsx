// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { CONFIRM_PASSWORD_TYPE } from '../../api/withConfirm'
import type { SelectedTitle } from '../../lib/bulk'
import { draw, fakeServer, person, press, type } from '../../testing/press'
import { PasswordConfirmationHost } from '../ConfirmPasswordDialog'
import { WhoCanWatchThese } from './WhoCanWatchThese'

const movie = (id: number, o: Partial<Extract<SelectedTitle, { kind: 'movie' }>> = {}): SelectedTitle => ({ kind: 'movie', id, title: `Movie ${id}`, tmdbId: 100 + id, watched: false, partway: false, ...o })
const show: SelectedTitle = { kind: 'show', id: 8, title: 'Harbor Lights', tmdbId: 908, watched: false, partway: false }

type Viewer = { canWatch: boolean; reason: string; rule?: 'allow' | 'hide' }
/** A household where Alex has limits and Sam none; `alex` answers for a title. */
function household(alex: (kind: string, id: number) => Viewer) {
  const server = fakeServer()
  const items = (kind: string, id: number) => [
    { userId: 1, name: 'Robin', isAdmin: true, canWatch: true, reason: 'admin' },
    { userId: 3, name: 'Alex', isAdmin: false, ...alex(kind, id) },
    { userId: 4, name: 'Sam', isAdmin: false, canWatch: true, reason: 'noLimits' },
  ]
  server.on('GET', '/api/movies/{id}/viewers', (r) => ({ status: 200, body: { items: items('movie', Number(r.params.id)) } }))
  server.on('GET', '/api/shows/{id}/viewers', (r) => ({ status: 200, body: { items: items('show', Number(r.params.id)) } }))
  server.on('GET', '/api/users', () => ({ status: 200, body: { items: [{ id: 3, name: 'Alex', limits: { ratingBand: 'custom' } }] } }))
  server.on('PUT', '/api/users/{id}/limits/titles/bulk', () => ({ status: 200, body: { limits: {} } }))
  return server
}
const over = (ids: number[]) => (_: string, id: number): Viewer => (ids.includes(id) ? { canWatch: false, reason: 'rating' } : { canWatch: true, reason: 'withinLimits' })
const choices = (name: string) => [...document.querySelectorAll<HTMLButtonElement>(`[role="group"][aria-label$="for ${name}"] button`)]
const pressed = (name: string) => choices(name).filter((b) => b.getAttribute('aria-pressed') === 'true').map((b) => b.textContent)
const choice = (name: string, words: string) => choices(name).find((b) => b.textContent === words)!

describe('who can watch several titles', () => {
  it('says how many each member can watch and why, and saves a choice for all of them in one call', async () => {
    const server = household(over([2, 8]))
    const p = await draw(<WhoCanWatchThese titles={[movie(1), movie(2), show]} onClose={vi.fn()} />)
    expect(p.words()).toContain('Who can watch these 3 titles?')
    expect(p.words()).toContain('A choice here is made for all three at once. Admins always can.')
    expect(p.words()).not.toContain('Robin')
    expect(p.words()).toContain('AlexCan watch 1 of 3')
    expect(p.words()).toContain('2 are above Alex’s rating')
    expect(pressed('Alex')).toEqual(['Follow Alex’s limits'])
    // Someone with no limits has only those to start: hiding would be the first.
    expect(choices('Sam').map((b) => b.textContent)).toEqual(['No limits', 'Always hide'])

    await press(choice('Alex', 'Always allow'))
    const puts = server.to('PUT', '/api/users/3/limits/titles/bulk')
    expect(puts.map((s) => s.body)).toEqual([{ titles: [{ type: 'movie', tmdbId: 101, rule: 'allow' }, { type: 'movie', tmdbId: 102, rule: 'allow' }, { type: 'show', tmdbId: 908, rule: 'allow' }] }])
    expect(p.words()).toContain('AlexCan watch all 3')
    expect(p.words()).toContain('Saved. You allowed all 3 by name; they are on Alex’s Home and in search now.')
    expect(pressed('Alex')).toEqual(['Always allow'])
    // What it read before it opened is enough: nothing is asked again, even going back.
    const reads = server.sent.filter((s) => s.path.endsWith('/viewers')).length
    await press(choice('Alex', 'Follow Alex’s limits'))
    expect(server.to('PUT', '/api/users/3/limits/titles/bulk')[1].body).toMatchObject({ titles: [{ rule: 'clear' }, { rule: 'clear' }, { rule: 'clear' }] })
    expect(p.words()).toContain('Alex’s limits decide, and Alex can watch 1 of 3.')
    expect(server.sent.filter((s) => s.path.endsWith('/viewers'))).toHaveLength(reads)
  })

  it('presses nothing when titles differ, and asks the server again only about those it alone knows', async () => {
    let followed = false
    const server = household((_, id) => (id === 1 && !followed ? { canWatch: true, reason: 'allowedByName', rule: 'allow' } : { canWatch: id !== 1, reason: id === 1 ? 'rating' : 'withinLimits' }))
    server.on('PUT', '/api/users/{id}/limits/titles/bulk', () => {
      followed = true
      return { status: 200, body: { limits: {} } }
    })
    const p = await draw(<WhoCanWatchThese titles={[movie(1), movie(2)]} onClose={vi.fn()} />)
    expect(pressed('Alex')).toEqual([])
    expect(p.words()).toContain('Mixed: 1 always allowed, 1 follows Alex’s limits. A choice here replaces both.')
    await press(choice('Alex', 'Follow Alex’s limits'))
    expect(server.to('GET', '/api/movies/1/viewers')).toHaveLength(2)
    expect(server.to('GET', '/api/movies/2/viewers')).toHaveLength(1)
    expect(p.words()).toContain('AlexCan watch 1 of 2')
  })

  it('leaves out what can’t be named, and says how many', async () => {
    const server = household(over([]))
    const p = await draw(<WhoCanWatchThese titles={[movie(1), movie(2), movie(3, { tmdbId: undefined })]} onClose={vi.fn()} />)
    expect(p.words()).toContain('1 of the 3 selected isn’t here')
    expect(server.to('GET', '/api/movies/3/viewers')).toHaveLength(0)
  })

  it('asks for the password away from home, then saves the choice made', async () => {
    const server = household(over([]))
    let confirmed = false
    server.on('PUT', '/api/users/{id}/limits/titles/bulk', () => (confirmed ? { status: 200, body: { limits: {} } } : { status: 403, body: { type: CONFIRM_PASSWORD_TYPE, title: 'Forbidden', status: 403 } }))
    server.on('POST', '/api/auth/confirm', () => {
      confirmed = true
      return { status: 200, body: { confirmedUntil: new Date(Date.now() + 600_000).toISOString() } }
    })
    const p = await draw(
      <>
        <WhoCanWatchThese titles={[movie(1), movie(2)]} onClose={vi.fn()} />
        <PasswordConfirmationHost name="Robin" passkeysHere={0} />
      </>,
      { auth: person(true, { onAdminNetwork: false }) },
    )
    expect(p.words()).toContain('Away from home, the first change asks for your password.')
    await press(choice('Alex', 'Always hide'))
    expect(p.words()).toContain('change what this person can watch')
    await type(document.querySelector<HTMLInputElement>('input[type="password"]')!, 'stand-in-password')
    await press(document.querySelector('dialog button[type="submit"], [role="dialog"] button[type="submit"]')!)
    expect(server.to('PUT', '/api/users/3/limits/titles/bulk')).toHaveLength(2)
    expect(p.words()).toContain('Saved. You hid both by name')
  })

  it('says when it wasn’t saved, and leaves the choice as it was', async () => {
    const server = household(over([]))
    server.on('PUT', '/api/users/{id}/limits/titles/bulk', () => ({ status: 409, body: { type: 'https://watchmy.media/problems/limits-changed', title: 'Conflict', status: 409, detail: 'Someone changed them.' } }))
    const p = await draw(<WhoCanWatchThese titles={[movie(1), movie(2)]} onClose={vi.fn()} />)
    await press(choice('Alex', 'Always hide'))
    expect(pressed('Alex')).toEqual(['Follow Alex’s limits'])
    expect(p.words()).toContain('Your choice wasn’t saved. Try again to make it over theirs.')
    server.on('PUT', '/api/users/{id}/limits/titles/bulk', () => ({ status: 200, body: { limits: {} } }))
    await press(p.button('Try again'))
    expect(pressed('Alex')).toEqual(['Always hide'])
  })
})
