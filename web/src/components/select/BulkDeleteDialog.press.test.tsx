// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import type { SelectedTitle } from '../../lib/bulk'
import { BulkDeleteDialog } from '../DeleteDialog'
import { draw, fakeServer, person, press, type } from '../../testing/press'

type Preview = components['schemas']['BulkDeletePreview']
type App = components['schemas']['BulkDeleteApp']

const movie = (id: number, title: string, year: number): SelectedTitle => ({ kind: 'movie', id, title, year, watched: false, partway: false })
const twelve = [
  ...['Borrowed Light', 'Cold Equator', 'Dead Reckoning Bay', 'Firebreak Station', 'Full Fathom Five', 'Glasshouse Rules', 'Hollow Mile', 'Ironwood', 'Kestrel Point'].map((t, i) => movie(i + 1, t, 2019)),
  movie(10, 'Low Orbit', 2026),
  movie(11, 'Lumen Drive', 1986),
  movie(12, 'Mirror Country', 2024),
]
const radarr: App = { connectionId: 1, connection: 'Radarr', kind: 'radarr', titles: 9, files: 9, size: 47.6 * 1024 ** 3, extra: 0, recycleBin: '/data/recycle', recycleDays: 7 }
const preview: Preview = {
  movies: 12, shows: 0, episodes: 0, recordings: 0, skipped: 0, files: 9, size: 47.6 * 1024 ** 3, apps: [radarr], recordedFiles: 0, recordedSize: 0, trailers: 0,
  otherEpisodes: [], keptFiles: 3, kept: twelve.slice(9).map((m) => ({ type: 'movie' as const, id: m.id, title: `${m.title} (${(m as { year: number }).year})` })),
  choices: { keep: false, exclude: false }, running: false, maxSelection: 500, selectedTitles: 12,
}
const run = { id: 'r1', state: 'running', by: 'Robin', startedAt: '', titles: 9, done: 0, movies: 9, shows: 0, episodes: 0, recordings: 0, files: 9, size: 0, failed: 0, kept: 3, items: [] }

function server() {
  const s = fakeServer()
  s.on('POST', '/api/delete/bulk/preview', () => ({ status: 200, body: preview }))
  s.on('POST', '/api/delete/bulk', () => ({ status: 202, body: run }))
  s.on('POST', '/api/auth/confirm', (req) => ((req.body as { password?: string }).password === 'stand-in-password' ? { status: 204 } : { status: 401, body: { type: 'about:blank', title: 'Unauthorized', status: 401 } }))
  return s
}

describe('deleting several', () => {
  it('names what stays, counts what goes, and asks the Radarr choices once for all', async () => {
    const s = server()
    const started = vi.fn()
    const d = await draw(() => <BulkDeleteDialog titles={twelve} onClose={() => {}} onStarted={started} />)
    expect(s.to('POST', '/api/delete/bulk/preview')[0].body).toEqual({ movies: twelve.map((m) => m.id) })
    const words = d.words()
    expect(words).toContain('Delete 9 movies?')
    expect(words).toContain('12 selected · 9 files · 48 GB')
    expect(words).toContain('3 of the 12 aren’t managed by Radarr or Sonarr, so they stay.')
    expect(words).toContain('Low Orbit (2026)')
    expect(words).toContain('Your watch history stays.')
    expect(words).not.toMatch(/Password for/)
    const exclude = [...document.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')].find((c) => c.closest('label')?.textContent?.includes('import lists'))!
    expect(exclude.checked).toBe(false)
    await press(exclude)
    await press(d.button('Delete 9 movies'))
    expect(s.to('POST', '/api/delete/bulk')[0].body).toEqual({ movies: twelve.map((m) => m.id), keep: false, exclude: true })
    expect(started).toHaveBeenCalledOnce()
  })

  it('away from home, asks for the password in the same dialog before it deletes', async () => {
    const s = server()
    const started = vi.fn()
    const d = await draw(() => <BulkDeleteDialog titles={twelve} onClose={() => {}} onStarted={started} />, { auth: person(true, { onAdminNetwork: false }) })
    expect(d.words()).toContain('You’re away from home, so WatchMyMedia checks it’s you before deleting.')
    expect(d.words()).toContain('Password for Robin')
    await type(d.input('Password for Robin'), 'not-it')
    await press(d.button('Delete 9 movies'))
    expect(d.words()).toContain('That password isn’t right. Try again.')
    expect(s.to('POST', '/api/delete/bulk')).toHaveLength(0)
    await type(d.input('Password for Robin'), 'stand-in-password')
    await press(d.button('Delete 9 movies'))
    expect(s.to('POST', '/api/delete/bulk')).toHaveLength(1)
    expect(started).toHaveBeenCalledOnce()
  })
})
