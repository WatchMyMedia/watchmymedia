// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SelectedTitle } from '../../lib/bulk'
import { flushToast } from '../../lib/toast'
import { choose, draw, fakeServer, menuItems, press } from '../../testing/press'
import { ToastHost } from '../Toast'
import { TitleActions } from './TitleActions'

const movie = (id: number, o: Partial<Extract<SelectedTitle, { kind: 'movie' }>> = {}): SelectedTitle => ({ kind: 'movie', id, title: `Movie ${id}`, tmdbId: 100 + id, watched: false, partway: false, ...o })
const show = (id: number, o: Partial<Extract<SelectedTitle, { kind: 'show' }>> = {}): SelectedTitle => ({ kind: 'show', id, title: `Show ${id}`, tmdbId: 900 + id, watched: false, partway: false, ...o })

afterEach(() => flushToast())

function bar(titles: SelectedTitle[], canDelete = false) {
  const ended = vi.fn()
  const deleting = vi.fn()
  const page = () => (
    <>
      <TitleActions titles={titles} canDelete={canDelete} onEnd={ended} onDelete={deleting} />
      <ToastHost />
    </>
  )
  return { page, ended, deleting }
}

describe('the bar’s actions', () => {
  it('offers what applies to at least one title ticked, and Delete… only to admins', async () => {
    fakeServer()
    const mixed = [movie(1, { watched: true }), show(2), movie(3, { partway: true })]
    const member = await draw(bar(mixed).page)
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
    expect(menuItems()).toEqual(['Delete…'])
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
})
