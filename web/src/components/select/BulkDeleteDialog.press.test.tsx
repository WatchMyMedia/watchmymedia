// @vitest-environment happy-dom
import { focusManager } from '@tanstack/react-query'
import { act } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import type { SelectedTitle } from '../../lib/bulk'
import { BulkDeleteDialog } from '../DeleteDialog'
import { draw, fakeServer, person, press, settle, type } from '../../testing/press'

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
  choices: { keep: false, exclude: false }, running: false, maxSelection: 500, selectedTitles: 12, check: 'check-1',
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
    expect(s.to('POST', '/api/delete/bulk')[0].body).toEqual({ movies: twelve.map((m) => m.id), check: 'check-1', keep: false, exclude: true })
    expect(started).toHaveBeenCalledOnce()
  })

  it('leaves out what an app that didn’t answer holds, says why in plain words, and counts only what goes', async () => {
    const s = server()
    const three = twelve.slice(0, 3)
    const two: App = { connectionId: 2, connection: 'Radarr Two', kind: 'radarr', titles: 0, files: 0, size: 0, extra: 0, unreachable: 2, error: 'it didn’t answer' }
    s.on('POST', '/api/delete/bulk/preview', () => ({
      status: 200,
      body: { ...preview, movies: 3, files: 1, size: 4.5 * 1024 ** 3, keptFiles: 0, kept: [], apps: [{ ...radarr, titles: 1, files: 1, size: 4.5 * 1024 ** 3 }, two], seerr: 'Seerr', selectedTitles: 1,
        leftOut: three.slice(1).map((m) => ({ type: 'movie' as const, id: m.id, title: m.title })) },
    }))
    const started = vi.fn()
    const d = await draw(() => <BulkDeleteDialog titles={three} onClose={() => {}} onStarted={started} />)
    const words = d.words()
    expect(words).toContain('Delete 1 movie?')
    expect(words).toContain('3 selected · 1 file · 4.5 GB')
    expect(words).toContain('Radarr Two can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay.')
    expect(words).toContain('The 2 left out')
    expect(words).toContain('Cold Equator')
    expect(words).toContain('Seerr is told too, so it stops showing it as available and it can be requested again.')
    expect(words).toContain('Don’t add it again from import lists')
    expect(words).not.toMatch(/http|127\.0\.0\.1|deadline|Couldn’t reach/)
    await press(d.button('Delete 1 movie'))
    // The server leaves out what its preview did: the selection goes as ticked, with the check of what was shown.
    expect(s.to('POST', '/api/delete/bulk')[0].body).toEqual({ movies: three.map((m) => m.id), check: 'check-1', keep: false, exclude: false })
    expect(started).toHaveBeenCalledOnce()
  })

  it('says nothing can be deleted, and offers only OK, when no app manages any', async () => {
    const s = server()
    const two = twelve.slice(10)
    s.on('POST', '/api/delete/bulk/preview', () => ({ status: 200, body: { ...preview, movies: 2, files: 0, size: 0, apps: [], kept: preview.kept.slice(1), selectedTitles: 0 } }))
    const d = await draw(() => <BulkDeleteDialog titles={two} onClose={() => {}} onStarted={() => {}} />)
    expect(d.words()).toContain('Can’t delete these 2 movies')
    expect(d.words()).not.toContain('Delete 2 movies?')
    expect(d.words()).toContain('None of them are managed by Radarr or Sonarr, so WatchMyMedia can’t delete them.')
    expect(() => d.button(/^Delete/)).toThrow()
    d.button('OK')
  })

  it('says nothing can be deleted while the only app holding them doesn’t answer', async () => {
    const s = server()
    const two = twelve.slice(0, 2)
    const down: App = { connectionId: 2, connection: 'Radarr Two', kind: 'radarr', titles: 0, files: 0, size: 0, extra: 0, unreachable: 2, error: 'it didn’t answer' }
    s.on('POST', '/api/delete/bulk/preview', () => ({
      status: 200,
      body: { ...preview, movies: 2, files: 0, size: 0, keptFiles: 0, kept: [], apps: [down], selectedTitles: 0, leftOut: two.map((m) => ({ type: 'movie' as const, id: m.id, title: m.title })) },
    }))
    const d = await draw(() => <BulkDeleteDialog titles={two} onClose={() => {}} onStarted={() => {}} />)
    expect(d.words()).toContain('Can’t delete these 2 movies')
    expect(d.words()).toContain('Radarr Two can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay.')
    expect(() => d.button(/^Delete/)).toThrow()
    expect(s.to('POST', '/api/delete/bulk')).toHaveLength(0)
  })

  it('checks again when the server has no record of the check it showed', async () => {
    const s = server()
    s.on('POST', '/api/delete/bulk', () => ({ status: 428, body: { type: 'https://watchmy.media/problems/delete-unchecked', title: 'Precondition Required', status: 428, detail: 'These need checking again before they’re deleted. Close this and try again.' } }))
    const started = vi.fn()
    const d = await draw(() => <BulkDeleteDialog titles={twelve} onClose={() => {}} onStarted={started} />)
    await press(d.button('Delete 9 movies'))
    expect(s.to('POST', '/api/delete/bulk/preview')).toHaveLength(2)
    expect(d.words()).toContain('These were checked again, as the server had no record of the last check. Look it over, then delete.')
    expect(started).not.toHaveBeenCalled()
  })

  it('keeps to the check it shows: Delete is off while it checks again, then sends the new one', async () => {
    const s = server()
    let answer: (() => void) | undefined
    let asked = 0
    s.on('POST', '/api/delete/bulk/preview', async () => {
      asked++
      if (asked === 1) return { status: 200, body: preview }
      await new Promise<void>((r) => (answer = r))
      return { status: 200, body: { ...preview, check: 'check-2' } }
    })
    const d = await draw(() => <BulkDeleteDialog titles={twelve} onClose={() => {}} onStarted={() => {}} />)
    // The window comes back to the front: the dialog asks again.
    await act(async () => {
      focusManager.setFocused(false)
      focusManager.setFocused(true)
    })
    await settle()
    expect(asked).toBe(2)
    expect((d.button('Delete 9 movies') as HTMLButtonElement).disabled).toBe(true)
    await act(async () => answer!())
    await settle()
    expect((d.button('Delete 9 movies') as HTMLButtonElement).disabled).toBe(false)
    await press(d.button('Delete 9 movies'))
    expect(s.to('POST', '/api/delete/bulk')[0].body).toMatchObject({ check: 'check-2' })
    focusManager.setFocused(undefined)
  })

  it('checks again when the server says nothing would go', async () => {
    const s = server()
    s.on('POST', '/api/delete/bulk', () => ({ status: 422, body: { type: 'https://watchmy.media/problems/delete-nothing', title: 'Unprocessable Entity', status: 422, detail: 'None of these can be deleted now, so nothing was started.' } }))
    const started = vi.fn()
    const d = await draw(() => <BulkDeleteDialog titles={twelve} onClose={() => {}} onStarted={started} />)
    await press(d.button('Delete 9 movies'))
    expect(s.to('POST', '/api/delete/bulk/preview')).toHaveLength(2)
    expect(d.words()).toContain('None of these can be deleted now, so nothing was started.')
    expect(started).not.toHaveBeenCalled()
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
