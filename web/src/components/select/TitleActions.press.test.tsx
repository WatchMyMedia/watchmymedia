// @vitest-environment happy-dom
import type { ComponentProps } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SelectedTitle } from '../../lib/bulk'
import { flushToast } from '../../lib/toast'
import { answerDialog, choose, dialog, draw, fakeServer, menuItems, person, press } from '../../testing/press'
import { ToastHost } from '../Toast'
import { TitleActions } from './TitleActions'

type Extra = Pick<ComponentProps<typeof TitleActions>, 'watchlist' | 'sonarr'>

const movie = (id: number, o: Partial<Extract<SelectedTitle, { kind: 'movie' }>> = {}): SelectedTitle => ({ kind: 'movie', id, title: `Movie ${id}`, tmdbId: 100 + id, watched: false, partway: false, ...o })
const show = (id: number, o: Partial<Extract<SelectedTitle, { kind: 'show' }>> = {}): SelectedTitle => ({ kind: 'show', id, title: `Show ${id}`, tmdbId: 900 + id, watched: false, partway: false, ...o })

afterEach(() => flushToast())

function bar(titles: SelectedTitle[], canDelete = false, extra: Extra = {}) {
  const ended = vi.fn()
  const deleting = vi.fn()
  const page = () => (
    <>
      <TitleActions titles={titles} canDelete={canDelete} onEnd={ended} onDelete={deleting} {...extra} />
      <ToastHost />
    </>
  )
  return { page, ended, deleting }
}

describe('the bar’s actions', () => {
  it('offers what applies to at least one title ticked, and Delete… only to admins', async () => {
    fakeServer()
    const mixed = [movie(1, { watched: true }), show(2), movie(3, { partway: true })]
    const member = await draw(bar(mixed).page, { auth: person(false) })
    expect(member.maybeButton('Mark watched')).toBeDefined()
    expect(member.maybeButton(/Add to watchlist/)).toBeDefined()
    expect(member.maybeButton('Remove from Continue watching')).toBeDefined()
    expect(member.maybeButton(/^More/)).toBeUndefined()

    const watched = await draw(bar([movie(1, { watched: true }), show(2, { watched: true })]).page)
    expect(watched.maybeButton('Mark unwatched')).toBeDefined()
    expect(watched.maybeButton('Remove from Continue watching')).toBeUndefined()

    const b = bar(mixed, true)
    const admin = await draw(b.page)
    await press(admin.button(/^More/))
    expect(menuItems()).toEqual(['Who can watch…', 'Delete…'])
    await choose('Delete…')
    expect(b.deleting).toHaveBeenCalled()
  })

  it('marks them watched in one change, says how many it applied to, and Undo puts them back', async () => {
    const server = fakeServer()
    server.on('POST', '/api/watch/bulk', () => ({ status: 200, body: { movies: 1, shows: 1, episodes: 9, changed: 10, skipped: 1, undo: 'u1', undoUntil: new Date(Date.now() + 60_000).toISOString() } }))
    server.on('POST', '/api/watch/bulk/undo', () => ({ status: 200, body: { restored: 10, kept: 0 } }))
    const b = bar([movie(1), show(2), movie(3, { tmdbId: undefined })])
    const p = await draw(b.page)
    await press(p.button('Mark watched'))
    expect(server.to('POST', '/api/watch/bulk')[0].body).toEqual({ action: 'watched', movies: [1, 3], shows: [2] })
    expect(b.ended).toHaveBeenCalled()
    expect(p.words()).toContain('2 of 3 titles marked watched')
    await press(p.button('Undo'))
    expect(server.to('POST', '/api/watch/bulk/undo')[0].body).toEqual({ undo: 'u1' })
    expect(p.words()).not.toContain('marked watched')
  })

  it('says what stayed when some changed since, and when it is too late to undo', async () => {
    const server = fakeServer()
    server.on('POST', '/api/watch/bulk', () => ({ status: 200, body: { movies: 2, shows: 0, episodes: 0, changed: 2, skipped: 0, undo: 'u2' } }))
    server.on('POST', '/api/watch/bulk/undo', () => ({ status: 200, body: { restored: 1, kept: 1 } }))
    const p = await draw(bar([movie(1, { partway: true }), movie(3, { partway: true })]).page)
    await press(p.button('Remove from Continue watching'))
    expect(server.to('POST', '/api/watch/bulk')[0].body).toEqual({ action: 'hide', movies: [1, 3] })
    expect(p.words()).toContain('2 movies taken off Continue watching')
    await press(p.button('Undo'))
    expect(p.words()).toContain('Put back 1. 1 changed since, so it stays as it is.')

    server.on('POST', '/api/watch/bulk/undo', () => ({ status: 410, body: { type: 'https://watchmy.media/problems/undo-expired', title: 'Gone', status: 410 } }))
    await press(p.button('Remove from Continue watching'))
    await press(p.button('Undo'))
    expect(p.words()).toContain('It’s too late to undo that.')
  })

  it('saves them to the watchlist chosen, with Undo', async () => {
    const server = fakeServer()
    server.on('GET', '/api/me/watchlists', () => ({ status: 200, body: { items: [{ id: 4, name: 'Weekend', titles: 2 }], max: 20, maxTitles: 500 } }))
    server.on('POST', '/api/me/watchlists/{id}/titles/bulk', () => ({ status: 200, body: { watchlist: { id: 4, name: 'Weekend' }, changed: 2, already: 0, didNotFit: 0, undo: 'w1' } }))
    server.on('POST', '/api/me/watchlists/titles/undo', () => ({ status: 200, body: { restored: 2, kept: 0 } }))
    const p = await draw(bar([movie(1), show(2)]).page)
    await press(p.button(/Add to watchlist/))
    await choose(/^Weekend/)
    expect(server.to('POST', '/api/me/watchlists/4/titles/bulk')[0].body).toMatchObject({ action: 'add' })
    expect(p.words()).toContain('2 saved to Weekend')
    await press(p.button('Undo'))
    expect(server.to('POST', '/api/me/watchlists/titles/undo')[0].body).toEqual({ undo: 'w1' })
  })

  it('takes them off the watchlist whose page this is, and Undo puts them back', async () => {
    const server = fakeServer()
    server.on('GET', '/api/me/watchlists', () => ({ status: 200, body: { items: [{ id: 5, name: 'Weekend', titles: 9 }, { id: 4, name: 'Later', titles: 2 }], max: 20, maxTitles: 500 } }))
    server.on('POST', '/api/me/watchlists/{id}/titles/bulk', () => ({ status: 200, body: { watchlist: { id: 5, name: 'Weekend' }, changed: 2, already: 0, didNotFit: 0, skipped: 0, undo: 'w2' } }))
    server.on('POST', '/api/me/watchlists/titles/undo', () => ({ status: 200, body: { restored: 2, kept: 0 } }))
    const b = bar([movie(0, { tmdbId: 77, missing: true }), show(2)], false, { watchlist: { id: 5, name: 'Weekend' } })
    const p = await draw(b.page, { auth: person(false) })
    // Another watchlist can take them; this one isn't offered.
    await press(p.button(/Add to watchlist/))
    expect(menuItems().join()).toContain('Later')
    expect(menuItems().join()).not.toContain('Weekend')
    await press(p.button('Remove from Weekend'))
    expect(server.to('POST', '/api/me/watchlists/5/titles/bulk')[0].body).toEqual({ action: 'remove', titles: [{ mediaType: 'movie', tmdbId: 77, title: 'Movie 0' }, { mediaType: 'tv', tmdbId: 902, title: 'Show 2' }] })
    expect(b.ended).toHaveBeenCalled()
    expect(p.words()).toContain('2 removed from Weekend')
    await press(p.button('Undo'))
    expect(server.to('POST', '/api/me/watchlists/titles/undo')[0].body).toEqual({ undo: 'w2' })
  })

  it('offers no other watchlist on a watchlist’s page when there is none', async () => {
    const server = fakeServer()
    server.on('GET', '/api/me/watchlists', () => ({ status: 200, body: { items: [{ id: 5, name: 'Weekend', titles: 9 }], max: 20, maxTitles: 500 } }))
    const p = await draw(bar([movie(1, { partway: true })], false, { watchlist: { id: 5, name: 'Weekend' } }).page, { auth: person(false) })
    expect(p.maybeButton('Remove from Weekend')).toBeDefined()
    expect(p.maybeButton(/Add to watchlist/)).toBeUndefined()
    // Remove from Continue watching is in More there, so the bar keeps to four actions.
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Remove from Continue watching'])
  })
})

describe('an admin’s actions', () => {
  const episode = (id: number, season: number, number: number, o: Partial<Extract<SelectedTitle, { kind: 'episode' }>> = {}): SelectedTitle => ({ kind: 'episode', id, showId: 7, season, number, title: `Episode ${number}`, watched: false, partway: false, ...o })
  const sonarr = { showId: 7, app: 'Sonarr' }

  it('has Sonarr search for the episodes ticked, one call a season', async () => {
    const server = fakeServer()
    server.on('POST', '/api/shows/{id}/search', () => ({ status: 202 }))
    const b = bar([episode(1, 2, 4, { missing: true }), episode(2, 1, 3, { missing: true }), episode(3, 2, 1), episode(4, 2, 9, { missing: true, unaired: true })], true, { sonarr })
    const p = await draw(b.page)
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Search now', 'Monitor', 'Delete…'])
    await choose('Search now')
    expect(server.to('POST', '/api/shows/7/search').map((s) => s.body)).toEqual([{ season: 1, episodes: [3] }, { season: 2, episodes: [1, 4] }])
    expect(b.ended).toHaveBeenCalled()
    expect(p.words()).toContain('Sonarr is searching for 3 of 4 episodes')
  })

  it('monitors and unmonitors them, and keeps what is ticked when Sonarr refuses', async () => {
    const server = fakeServer()
    const b = bar([episode(1, 1, 1, { missing: true, monitored: true }), episode(2, 2, 1, { missing: true, monitored: true })], true, { sonarr })
    const p = await draw(b.page)
    server.on('POST', '/api/shows/{id}/monitor', () => ({ status: 502, body: { title: 'Bad Gateway', status: 502, detail: 'Sonarr didn’t answer.' } }))
    await press(p.button(/^More/))
    // Nothing in the library is ticked, so there is nothing to delete.
    expect(menuItems()).toEqual(['Search now', 'Unmonitor'])
    await choose('Unmonitor')
    expect(p.words()).toContain('Season 1 and Season 2 weren’t changed: Sonarr didn’t answer.')
    expect(b.ended).not.toHaveBeenCalled()
    expect(server.to('POST', '/api/shows/7/monitor')).toHaveLength(1)
    server.on('POST', '/api/shows/{id}/monitor', () => ({ status: 204 }))
    await press(p.button(/^More/))
    await choose('Unmonitor')
    expect(server.to('POST', '/api/shows/7/monitor').slice(1).map((s) => s.body)).toEqual([{ season: 1, episodes: [1], monitored: false }, { season: 2, episodes: [1], monitored: false }])
    expect(b.ended).toHaveBeenCalled()
    expect(p.words()).toContain('Sonarr no longer monitors 2 episodes')
  })

  it('fetches scores again only on a server with scores turned on, 100 at most', async () => {
    const server = fakeServer()
    server.on('GET', '/api/settings', () => ({ status: 200, body: { ratingsEnabled: false } }))
    const many = Array.from({ length: 130 }, (_, i) => movie(i + 1))
    const off = await draw(bar(many).page)
    await press(off.button(/^More/))
    expect(menuItems()).toEqual(['Who can watch…'])

    server.on('GET', '/api/settings', () => ({ status: 200, body: { ratingsEnabled: true } }))
    server.on('POST', '/api/movies/{id}/ratings/refresh', () => ({ status: 202 }))
    const b = bar(many)
    const on = await draw(b.page)
    await press(on.button(/^More/))
    expect(menuItems()[1]).toContain('The first 100 of 130')
    await choose(/^Fetch scores again/)
    expect(server.sent.filter((s) => s.path.endsWith('/ratings/refresh'))).toHaveLength(100)
    expect(b.ended).toHaveBeenCalled()
    expect(on.words()).toContain('Fetching scores for the first 100 of 130 titles again.')
  })

  it('opens Who can watch… over the selection, which stays', async () => {
    const server = fakeServer()
    server.on('GET', '/api/movies/{id}/viewers', () => ({ status: 200, body: { items: [{ userId: 3, name: 'Alex', isAdmin: false, canWatch: true, reason: 'withinLimits' }] } }))
    server.on('GET', '/api/users', () => ({ status: 200, body: { items: [] } }))
    const b = bar([movie(1), movie(2)])
    const p = await draw(b.page)
    await press(p.button(/^More/))
    await choose('Who can watch…')
    expect(dialog()!.textContent).toContain('Who can watch these 2 movies?')
    // Beside the page, not in the bar, whose layer is below the app's header.
    expect(dialog()!.closest('body > *')!.contains(p.button(/^More/))).toBe(false)
    await answerDialog(/^Done/)
    expect(dialog()).toBeNull()
    expect(b.ended).not.toHaveBeenCalled()
  })
})
