// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { SaveBarHost } from '../../components/settings/SaveBar'
import { orderSave } from '../../lib/ratingsActions'
import { draw, fakeServer, held, press, saveBar } from '../../testing/press'
import { RatingsSettings } from './Ratings'

// Scores to show pressed, against a stand-in server that keeps the order it
// is sent.

const source = (key: string, label: string, chosen: boolean) => ({ source: key, label, name: label, example: { source: key, label, name: label, display: '80%', spoken: `${label}, 80 percent`, score: 80 }, chosen, titles: 120 })
const sources = [source('tomatoes', 'RT', true), source('imdb', 'IMDb', true), source('letterboxd', 'Letterboxd', false)]

async function page() {
  const s = fakeServer()
  let state = { listsMdblistConfigured: true, listsMdblistKeyHint: '…3f9a', ratingsEnabled: true, ratingsSources: ['tomatoes', 'imdb'] }
  s.on('GET', '/api/settings', () => ({ status: 200, body: state }))
  s.on('GET', '/api/lists', () => ({ status: 200, body: { items: [] } }))
  s.on('GET', '/api/rating-sources', () => ({ status: 200, body: { sources, titles: 3400, titlesWithScores: 3212, titlesMissing: 188, fetching: false, requestsLeft: 912, requestsPerDay: 1000 } }))
  s.on('PUT', '/api/settings', ({ body }) => {
    state = { ...state, ...(body as Partial<typeof state>) }
    return { status: 200, body: state }
  })
  const d = await draw(<><RatingsSettings /><SaveBarHost /></>, { path: '/settings/ratings' })
  return { d, s, puts: () => s.to('PUT', '/api/settings').map((r) => r.body) }
}

const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const bar = () => said(saveBar())
const section = () => document.querySelector('[data-setting="ratings-sources"]')!
const heading = () => said(section().querySelector('h3'))
const rows = () => [...section().querySelectorAll('[data-source]')].map((r) => r.getAttribute('data-source'))
const box = (key: string) => section().querySelector<HTMLInputElement>(`[data-source="${key}"] input`)!

describe('Settings › Ratings: Scores to show', () => {
  it('shows nothing until a change, then names the draft and marks the heading; Discard puts it back', async () => {
    const { d, puts } = await page()
    expect(bar()).toBe('')
    expect(heading()).toBe('Scores to show, in this order')
    await press(box('letterboxd'))
    expect(bar()).toBe('Unsaved changes Scores to showDiscardSave')
    expect(section().contains(document.querySelector('[role="region"]'))).toBe(false)
    expect(heading()).toBe('Scores to show, in this order Changed')
    await press(d.button('Discard'))
    expect(box('letterboxd').checked).toBe(false)
    expect(bar()).toBe('')
    expect(heading()).toBe('Scores to show, in this order')
    expect(puts()).toEqual([])
  })

  it('saves the ticks and the order, and says so in the bar and under the scores until the next change', async () => {
    const { d, puts } = await page()
    await press(box('letterboxd'))
    await press(d.button('Move IMDb up'))
    await press(d.button('Save'))
    const kept = orderSave(['imdb', 'tomatoes', 'letterboxd'])
    expect(puts()).toEqual([kept.body])
    expect(rows()).toEqual(['imdb', 'tomatoes', 'letterboxd'])
    expect(bar()).toBe(`Saved ${kept.saved}`)
    expect(said(section())).toContain(`Saved. ${kept.saved}`)
    expect(heading()).toBe('Scores to show, in this order')

    await press(box('tomatoes'))
    expect(bar()).toBe('Unsaved changes Scores to showDiscardSave')
    expect(said(section())).not.toContain('Saved.')
  })

  it('says why a save was refused, and keeps the draft to try again', async () => {
    const { d, s, puts } = await page()
    await press(d.button('Move IMDb up'))
    let busy = true
    s.on('PUT', '/api/settings', ({ body }) => busy
      ? { status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'the database is busy' } }
      : { status: 200, body: { listsMdblistConfigured: true, ratingsEnabled: true, ...(body as object) } })
    await press(d.button('Save'))
    expect(bar()).toBe('Not saved The database is busy.DiscardTry again')
    expect(rows().slice(0, 2)).toEqual(['imdb', 'tomatoes'])
    expect(heading()).toBe('Scores to show, in this order Changed')
    busy = false
    await press(d.button('Try again'))
    const kept = orderSave(['imdb', 'tomatoes'])
    expect(puts()).toEqual([kept.body, kept.body])
    expect(bar()).toBe(`Saved ${kept.saved}`)
  })

  it('holds the ticks and the arrows still while it saves, so nothing changed meanwhile is dropped', async () => {
    const { d, s } = await page()
    await press(d.button('Move IMDb up'))
    const reply = held()
    s.on('PUT', '/api/settings', async ({ body }) => {
      await reply.wait
      return { status: 200, body: { listsMdblistConfigured: true, ratingsEnabled: true, ...(body as object) } }
    })
    await press(d.button('Save'))
    expect(bar()).toContain('Saving…')
    expect([box('imdb'), box('tomatoes'), box('letterboxd')].map((b) => b.disabled)).toEqual([true, true, true])
    expect([...section().querySelectorAll<HTMLButtonElement>('[data-dir]')].every((b) => b.disabled)).toBe(true)
    await reply.go()
    expect(bar()).toBe(`Saved ${orderSave(['imdb', 'tomatoes']).saved}`)
    expect(box('letterboxd').disabled).toBe(false)
    expect([...section().querySelectorAll<HTMLButtonElement>('[data-dir]')].some((b) => !b.disabled)).toBe(true)
  })
})
