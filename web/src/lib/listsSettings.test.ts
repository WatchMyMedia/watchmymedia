import { describe, expect, it } from 'vitest'
import { mdblistKeyState, mdblistSaveError, missingRow, missingRowId } from './listsSettings'

const words = (e: unknown) => (e instanceof Error ? `${e.message}.` : 'Something went wrong.')
const refusal = (status: number, message: string) => Object.assign(new Error(message), { status })

describe('default rows', () => {
  it('reads the row a refusal names', () => {
    expect(missingRowId('this screen has no row "list:12"')).toBe('list:12')
    expect(missingRowId('row "list:12" is placed twice')).toBeUndefined()
  })

  it('names a deleted list for the save bar and under the rows', () => {
    const rows = [{ id: 'continue', title: 'Continue watching' }, { id: 'list:12', title: 'Staff picks' }]
    expect(missingRow(refusal(422, 'this screen has no row "list:12"'), rows)).toEqual({
      why: '“Staff picks” no longer exists.',
      title: 'Couldn’t save: “Staff picks” no longer exists',
      body: 'That list was deleted while you were here. It’s been taken out of the draft.',
    })
    expect(missingRow(refusal(422, 'this screen has no row "list:12"'), [])?.why).toBe('“a row” no longer exists.')
  })

  it('leaves any other refusal to the save bar', () => {
    expect(missingRow(refusal(500, 'database is locked'), [])).toBeNull()
    expect(missingRow(refusal(422, 'row "list:12" is placed twice'), [])).toBeNull()
    expect(missingRow(new TypeError('Failed to fetch'), [])).toBeNull()
  })
})

describe('the MDBList key', () => {
  it('is refused only when the server says MDBList turned it down', () => {
    expect(mdblistKeyState({})).toBe('none')
    expect(mdblistKeyState({ listsMdblistKeyRefused: true })).toBe('none')
    expect(mdblistKeyState({ listsMdblistConfigured: true })).toBe('saved')
    expect(mdblistKeyState({ listsMdblistConfigured: true, listsMdblistKeyRefused: false })).toBe('saved')
    expect(mdblistKeyState({ listsMdblistConfigured: true, listsMdblistKeyRefused: true })).toBe('refused')
  })

  it('words MDBList’s refusals', () => {
    expect(mdblistSaveError(refusal(422, 'MDBList rejected the key'), words).title).toBe('MDBList didn’t accept this key')
    expect(mdblistSaveError(refusal(503, 'timeout'), words).title).toBe('Couldn’t reach MDBList, so the key wasn’t saved')
  })
})
