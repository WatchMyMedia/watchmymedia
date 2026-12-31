import { describe, expect, it } from 'vitest'
import { IDLE, allSaved, leaveWords, listNames, runAfter, saveBar, saveDrafts, type DraftView, type Run } from './saveBar'

const name: DraftView = { name: 'Server name', dirty: true }
const address: DraftView = { name: 'Address for people away from home', dirty: true, guarded: true, saveLabel: 'Save address' }
const labels = (drafts: DraftView[], run: Run = IDLE) => saveBar(drafts, run)?.buttons.map((b) => b.label)

describe('The save bar: what it says in each state', () => {
  it('is not there while nothing differs from what is saved', () => {
    expect(saveBar([], IDLE)).toBeNull()
    expect(saveBar([{ ...name, dirty: false }], IDLE)).toBeNull()
    // A refusal whose draft was put back by hand has nothing left to say.
    expect(saveBar([{ ...name, dirty: false }], { status: 'failed', saved: [], failed: [{ name: 'Server name', why: 'No.' }] })).toBeNull()
  })

  it('names what is unsaved, and holds Discard and Save', () => {
    const bar = saveBar([name], IDLE)!
    expect(bar).toMatchObject({ tone: 'waiting', head: 'Unsaved changes', what: 'Server name', guarded: false, canSave: true })
    expect(bar.short).toBeUndefined()
    expect(bar.buttons).toEqual([{ act: 'discard', label: 'Discard' }, { act: 'save', label: 'Save', primary: true, disabled: false, guarded: false }])
    expect(bar.announce).toBe('Unsaved changes. Save and Discard are at the end of the page.')
  })

  it('lets the only open draft name its Save, and carries its lock', () => {
    const bar = saveBar([{ ...name, dirty: false }, address], IDLE)!
    expect(bar.what).toBe('Address for people away from home')
    expect(bar.buttons[1]).toMatchObject({ label: 'Save address', guarded: true })
    expect(bar.guarded).toBe(true)
  })

  it('is one bar for several drafts, in the page’s order, with a count for a phone', () => {
    const bar = saveBar([name, address], IDLE)!
    expect(bar.what).toBe('Server name and Address for people away from home')
    expect(bar.short).toBe('2 unsaved changes')
    // One draft's word for Save would be wrong for both.
    expect(bar.buttons[1]).toMatchObject({ label: 'Save', guarded: true })
    expect(saveBar([name, address, { name: 'Scores to show', dirty: true }], IDLE)!.what).toBe('Server name, Address for people away from home and Scores to show')
  })

  it('turns Save off with the reason while a field has a mistake', () => {
    const bar = saveBar([name, { ...address, invalid: 'Fix the address first.' }], IDLE)!
    expect(bar).toMatchObject({ tone: 'waiting', head: 'Unsaved changes', why: 'Fix the address first.', canSave: false })
    expect(bar.buttons[1]).toMatchObject({ label: 'Save', disabled: true })
    expect(bar.buttons[0].disabled).toBeUndefined()
    // A mistake outranks an earlier refusal: Try again would send it.
    expect(saveBar([{ ...name, invalid: 'Fix the name first.' }], { status: 'failed', saved: [], failed: [{ name: 'Server name', why: 'No.' }] })!.head).toBe('Unsaved changes')
  })

  it('says Saving… with the drafts’ names, and both buttons off', () => {
    const bar = saveBar([name], { status: 'saving', names: ['Server name'], saveLabel: 'Save address' })!
    expect(bar).toMatchObject({ head: 'Saving…', what: 'Server name', busy: true, canSave: false, announce: 'Saving…' })
    expect(bar.buttons).toEqual([{ act: 'discard', label: 'Discard', disabled: true }, { act: 'save', label: 'Save address', primary: true, busy: true, disabled: true }])
  })

  it('says Saved and what the change did, with no buttons', () => {
    const bar = saveBar([{ ...name, dirty: false }], { status: 'saved', said: 'The apps on your network see the new name within a minute.' })!
    expect(bar).toMatchObject({ tone: 'ok', head: 'Saved', what: 'The apps on your network see the new name within a minute.', buttons: [], canSave: false })
    expect(bar.announce).toBe('Saved. The apps on your network see the new name within a minute.')
    expect(saveBar([], { status: 'saved' })!.announce).toBe('Saved.')
  })

  it('holds Saved until Got it when the change did more than was asked', () => {
    expect(labels([], { status: 'saved', said: 'Subtitles now start when the audio isn’t in your languages.', read: true })).toEqual(['Got it'])
  })

  it('goes back to Unsaved changes the moment something changes after a save', () => {
    expect(saveBar([name], { status: 'saved', said: 'Done.' })!.head).toBe('Unsaved changes')
  })

  it('says Not saved and why, keeps the draft, and offers Discard and Try again', () => {
    const bar = saveBar([address], { status: 'failed', saved: [], failed: [{ name: address.name, why: 'The server didn’t answer.' }] })!
    expect(bar).toMatchObject({ tone: 'err', head: 'Not saved', what: 'The server didn’t answer.', guarded: true, canSave: true })
    expect(bar.announce).toBeUndefined()
    expect(bar.buttons).toEqual([{ act: 'discard', label: 'Discard' }, { act: 'retry', label: 'Try again', primary: true, guarded: true }])
  })

  it('says which saved and which didn’t when some of several were refused', () => {
    const bar = saveBar([{ ...name, dirty: false }, address], { status: 'failed', saved: ['Server name'], failed: [{ name: address.name, why: 'The server didn’t answer.' }] })!
    expect(bar.head).toBe('Saved Server name.')
    expect(bar.what).toBe('Address for people away from home wasn’t saved. The server didn’t answer.')
    expect(labels([{ ...name, dirty: false }, address], { status: 'failed', saved: ['Server name'], failed: [{ name: address.name, why: 'No.' }] })).toEqual(['Discard', 'Try again'])
  })

  it('names each of several refusals', () => {
    const run: Run = { status: 'failed', saved: [], failed: [{ name: 'Server name', why: 'Too long.' }, { name: address.name, why: 'The server didn’t answer.' }] }
    expect(saveBar([name, address], run)!.what).toBe('Server name wasn’t saved. Too long. Address for people away from home wasn’t saved. The server didn’t answer.')
  })

  it('makes a fix the bar’s buttons, neither of them the filled one', () => {
    const limit: DraftView = { name: 'Remote upload limit', dirty: true, guarded: true, problem: { why: 'Someone else changed this while you were here.', fixes: [{ label: 'Use the latest values' }, { label: 'Save mine anyway', guarded: true }] } }
    const bar = saveBar([limit], IDLE)!
    expect(bar).toMatchObject({ tone: 'err', head: 'Not saved', what: 'Someone else changed this while you were here.', guarded: true, canSave: false })
    expect(bar.buttons).toEqual([{ act: { fix: 0 }, label: 'Use the latest values', guarded: undefined }, { act: { fix: 1 }, label: 'Save mine anyway', guarded: true }])
    // With another draft open the fix can't stand for both.
    expect(labels([name, limit])).toEqual(['Discard', 'Try again'])
  })
})

describe('listNames and the leave check’s words', () => {
  it('joins names as a sentence does', () => {
    expect([[], ['A'], ['A', 'B'], ['A', 'B', 'C']].map(listNames)).toEqual(['', 'A', 'A and B', 'A, B and C'])
  })

  it('asks by name', () => {
    expect(leaveWords(['Server name'])).toEqual({ title: 'Leave without saving?', body: 'Your changes to Server name aren’t saved.' })
    expect(leaveWords(['Server name', 'Address for people away from home']).body).toBe('Your changes to Server name and Address for people away from home aren’t saved.')
  })
})

describe('Saving several drafts', () => {
  const why = (error: unknown) => (error instanceof Error && error.message === 'cancelled' ? null : (error as Error).message)

  it('saves each in order and says what the one change did', async () => {
    const order: string[] = []
    const outcome = await saveDrafts([{ name: 'A', said: 'A is saved.' }], async (d) => { order.push(d.name) }, why)
    expect(order).toEqual(['A'])
    expect(allSaved(outcome)).toBe(true)
    expect(runAfter(outcome)).toEqual({ status: 'saved', said: 'A is saved.' })
  })

  it('names what was saved when several were', async () => {
    const order: string[] = []
    const outcome = await saveDrafts([{ name: 'A' }, { name: 'B' }], async (d) => { order.push(d.name) }, why)
    expect(order).toEqual(['A', 'B'])
    expect(runAfter(outcome)).toEqual({ status: 'saved', said: 'A and B.' })
  })

  it('takes what the save itself says over the draft’s sentence, and holds what is to be read', async () => {
    const outcome = await saveDrafts([{ name: 'A', said: 'Plain.' }, { name: 'B' }], async (d) => (d.name === 'A' ? { said: 'Subtitles now start.', read: true } : undefined), why)
    expect(runAfter(outcome)).toEqual({ status: 'saved', said: 'Subtitles now start.', read: true })
  })

  it('keeps a refused draft and still saves the rest', async () => {
    const order: string[] = []
    const outcome = await saveDrafts([{ name: 'A' }, { name: 'B' }, { name: 'C' }], async (d) => { order.push(d.name); if (d.name === 'B') throw new Error('The server didn’t answer.') }, why)
    expect(order).toEqual(['A', 'B', 'C'])
    expect(allSaved(outcome)).toBe(false)
    expect(runAfter(outcome)).toEqual({ status: 'failed', saved: ['A', 'C'], failed: [{ name: 'B', why: 'The server didn’t answer.' }] })
  })

  it('stops without a word when the password dialog is cancelled, and doesn’t open it again', async () => {
    const order: string[] = []
    const outcome = await saveDrafts([{ name: 'A' }, { name: 'B' }, { name: 'C' }], async (d) => { order.push(d.name); if (d.name === 'B') throw new Error('cancelled') }, why)
    expect(order).toEqual(['A', 'B'])
    expect(outcome).toEqual({ saved: [{ name: 'A', said: undefined, read: undefined }], failed: [], stopped: true })
    expect(allSaved(outcome)).toBe(false)
    expect(runAfter(outcome)).toEqual(IDLE)
  })

  it('stops when a draft sends nothing because its page shows a mistake', async () => {
    const outcome = await saveDrafts([{ name: 'A' }, { name: 'B' }], (d) => (d.name === 'A' ? false : undefined), why)
    expect(outcome).toEqual({ saved: [], failed: [], stopped: true })
    expect(runAfter(outcome)).toEqual(IDLE)
  })
})
