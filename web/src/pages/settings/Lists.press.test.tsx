// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { SaveBarHost } from '../../components/settings/SaveBar'
import { moveRow, placements, setHidden, type RowLayoutEntry } from '../../lib/rowLayout'
import { answerDialog, draw, fakeServer, press, saveBar } from '../../testing/press'
import { ListsSettings } from './Lists'

// Default rows pressed, against a stand-in server that keeps one order and
// refuses a list it no longer has.

const titles = (id: string, title: string, over: Partial<RowLayoutEntry> = {}): RowLayoutEntry => ({ id, title, kind: 'builtin', hidden: false, shown: true, style: 'poster', styles: ['poster', 'wide'], ...over })
const ROWS: RowLayoutEntry[] = [
  { id: 'continue', title: 'Continue watching', kind: 'builtin', hidden: false, shown: true, style: 'wide' },
  titles('recent', 'Recently added'),
  titles('list:12', 'Staff picks', { kind: 'list', listId: 12, owner: 'everyone' }),
]

async function page() {
  const s = fakeServer()
  let rows = ROWS
  let customized = false
  s.on('GET', '/api/settings', () => ({ status: 200, body: { tmdbConfigured: true } }))
  s.on('GET', '/api/libraries', () => ({ status: 200, body: { items: [{ id: 3, type: 'movie', name: 'Films' }] } }))
  s.on('GET', '/api/lists', () => ({ status: 200, body: { items: [] } }))
  s.on('GET', '/api/list-sources', () => ({ status: 200, body: { maxLists: 20 } }))
  s.on('GET', '/api/rows/defaults/{screen}', ({ params }) => ({ status: 200, body: { screen: params.screen, customized, rows } }))
  s.on('PUT', '/api/rows/defaults/{screen}', ({ params, body }) => {
    const sent = (body as { rows: { id: string; hidden: boolean; style?: string }[] }).rows
    const missing = sent.find((r) => !rows.some((x) => x.id === r.id))
    if (missing) return { status: 422, body: { title: 'Unprocessable Entity', status: 422, detail: `this screen has no row "${missing.id}"` } }
    rows = sent.map((r) => ({ ...rows.find((x) => x.id === r.id)!, ...r }))
    customized = true
    return { status: 200, body: { screen: params.screen, customized, rows } }
  })
  s.on('DELETE', '/api/rows/defaults/{screen}', ({ params }) => {
    rows = ROWS
    customized = false
    return { status: 200, body: { screen: params.screen, customized, rows } }
  })
  const d = await draw(<><ListsSettings /><SaveBarHost /></>, { path: '/settings/lists' })
  return {
    d, s,
    puts: () => s.to('PUT', '/api/rows/defaults/home').map((r) => r.body),
    deleteStaffPicks: () => { rows = rows.filter((r) => r.id !== 'list:12') },
  }
}

const said = (el: Element | null | undefined) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim()
const bar = () => said(saveBar())
const section = () => document.querySelector('[data-setting="default-rows"]')!
const heading = () => said(section().querySelector('h3'))
const order = () => [...section().querySelectorAll<HTMLElement>('[data-row]')].map((r) => r.dataset.row)
const screen = () => section().querySelector('select')!
const named = (name: string) => section().querySelector(`[aria-label="${name}"]`)!
/** The refusal under the rows; the bar's own is outside the section. */
/** What the page says under the rows about a refusal, and whether it is announced there as well as by the bar. */
const refusalBox = () => [...section().querySelectorAll('div')].find((el) => el.firstElementChild?.tagName === 'B' && said(el).startsWith('Couldn’t save'))
const refusal = () => said(refusalBox())
const alerts = () => document.querySelectorAll('[role="alert"]').length

const SAVED = 'People who follow the default rows see this order now, and each format is used by everyone who hasn’t chosen their own for that row.'

describe('Settings › Lists: Default rows', () => {
  it('shows nothing until a change, then names the draft, marks the heading and holds the screen; Discard puts it back', async () => {
    const { d, puts } = await page()
    expect(bar()).toBe('')
    expect(heading()).toBe('Default rows')
    expect(screen().disabled).toBe(false)
    expect(d.words()).not.toContain('Save or discard the changes to this screen first.')

    await press(named('Move Recently added up'))
    expect(order()).toEqual(['recent', 'continue', 'list:12'])
    expect(bar()).toBe('Unsaved changes Default rowsDiscardSave')
    expect(section().contains(document.querySelector('[role="region"]'))).toBe(false)
    expect(heading()).toBe('Default rows Changed')
    expect(screen().disabled).toBe(true)
    expect(d.words()).toContain('Save or discard the changes to this screen first.')

    await press(d.button('Discard'))
    expect(order()).toEqual(['continue', 'recent', 'list:12'])
    expect(bar()).toBe('')
    expect(heading()).toBe('Default rows')
    expect(screen().disabled).toBe(false)
    expect(puts()).toEqual([])
  })

  it('saves the order, what is hidden and the formats, and says so in the bar and under the rows until the next change', async () => {
    const { d, puts } = await page()
    await press(named('Move Recently added up'))
    await press(named('Hide Staff picks'))
    await press(d.button('Save'))
    expect(puts()).toEqual([{ rows: placements(setHidden(moveRow(ROWS, 1, -1), 'list:12', true), { styles: true }) }])
    expect(bar()).toBe(`Saved ${SAVED}`)
    expect(said(section())).toContain(`Saved. ${SAVED}`)
    expect(heading()).toBe('Default rows')
    expect(screen().disabled).toBe(false)

    await press(named('Show Staff picks'))
    expect(bar()).toBe('Unsaved changes Default rowsDiscardSave')
    expect(said(section())).not.toContain('Saved.')
  })

  it('says why a save was refused in the bar alone, and keeps the draft to try again', async () => {
    const { d, s, puts } = await page()
    await press(named('Move Recently added up'))
    let busy = true
    s.on('PUT', '/api/rows/defaults/{screen}', ({ params }) => busy
      ? { status: 500, body: { title: 'Internal Server Error', status: 500, detail: 'the database is busy' } }
      : { status: 200, body: { screen: params.screen, customized: true, rows: moveRow(ROWS, 1, -1) } })
    await press(d.button('Save'))
    expect(bar()).toBe('Not saved The database is busy.DiscardTry again')
    expect(refusal()).toBe('')
    expect(order()).toEqual(['recent', 'continue', 'list:12'])
    expect(heading()).toBe('Default rows Changed')
    busy = false
    await press(d.button('Try again'))
    expect(puts()).toHaveLength(2)
    expect(bar()).toBe(`Saved ${SAVED}`)
  })

  it('takes a list deleted meanwhile out of the draft, says so in full under the rows, and Try again saves the rest', async () => {
    const { d, puts, deleteStaffPicks } = await page()
    await press(named('Move Recently added up'))
    deleteStaffPicks()
    await press(d.button('Save'))
    expect(bar()).toBe('Not saved “Staff picks” no longer exists.DiscardTry again')
    expect(refusal()).toBe('Couldn’t save: “Staff picks” no longer existsThat list was deleted while you were here. It’s been taken out of the draft. Choose Try again.')
    // Announced once, by the bar, and the focus isn't taken from where it was.
    expect(alerts()).toBe(1)
    expect(document.activeElement).not.toBe(refusalBox())
    expect(order()).toEqual(['recent', 'continue'])
    expect(screen().disabled).toBe(true)

    await press(d.button('Try again'))
    expect(puts().at(-1)).toEqual({ rows: placements(moveRow(ROWS.slice(0, 2), 1, -1), { styles: true }) })
    expect(bar()).toBe(`Saved ${SAVED}`)
    expect(refusal()).toBe('')
  })

  it('has nothing left to try when the deleted list was the only change', async () => {
    const { d, deleteStaffPicks } = await page()
    await press(named('Hide Staff picks'))
    deleteStaffPicks()
    await press(d.button('Save'))
    expect(order()).toEqual(['continue', 'recent'])
    expect(bar()).toBe('')
    expect(refusal()).toMatch(/It’s been taken out of the draft\.$/)
    // With no bar left to say it, the page's message is the alert, and takes the focus.
    expect(refusalBox()!.getAttribute('role')).toBe('alert')
    expect(document.activeElement).toBe(refusalBox())
    expect(heading()).toBe('Default rows')
    expect(screen().disabled).toBe(false)
  })

  it('goes back to the built-in rows, and says that in place of Saved', async () => {
    const { d } = await page()
    await press(named('Move Recently added up'))
    await press(d.button('Save'))
    expect(bar()).toBe(`Saved ${SAVED}`)
    await press(d.button('Back to built-in…'))
    await answerDialog(/^Use built-in rows/)
    expect(order()).toEqual(['continue', 'recent', 'list:12'])
    expect(said(section())).toContain('Back to the built-in order and formats, with the household’s lists after it.')
    expect(said(section())).not.toContain('Saved.')
    // The bar doesn't go on saying the order that was just replaced is saved.
    expect(bar()).toBe('')
  })
})
