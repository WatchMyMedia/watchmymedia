import { describe, expect, it } from 'vitest'
import type { components } from '../../../src/api/schema'
import { presentVersions, versionChoice } from './versions'

type MediaFile = components['schemas']['MediaFile']

const v = (id: number, status: MediaFile['status'] = 'present') => ({ id, status })

describe('versions', () => {
  it('lists the files on disk, in the server’s order', () => {
    expect(presentVersions([v(1, 'missing'), v(5), v(3)]).map((f) => f.id)).toEqual([5, 3])
    expect(presentVersions([])).toEqual([])
  })

  it('chooses the saved position’s version, else the first', () => {
    const files = [v(1), v(2)]
    expect(versionChoice(files, 2)).toMatchObject({ resume: { id: 2 }, chosen: { id: 2 } })
    expect(versionChoice(files)).toMatchObject({ resume: { id: 1 }, chosen: { id: 1 } })
    // A saved position on a file no longer on disk resumes the first.
    expect(versionChoice([v(1), v(2, 'missing')], 2)).toMatchObject({ resume: { id: 1 }, chosen: { id: 1 } })
  })

  it('keeps the one picked while it is on disk, Resume’s otherwise', () => {
    const files = [v(1), v(2), v(3)]
    expect(versionChoice(files, 2, 3)).toMatchObject({ versions: [{ id: 1 }, { id: 2 }, { id: 3 }], resume: { id: 2 }, chosen: { id: 3 } })
    expect(versionChoice(files, 2, 9)).toMatchObject({ chosen: { id: 2 } })
    expect(versionChoice([v(1), v(3, 'missing')], undefined, 3)).toMatchObject({ chosen: { id: 1 } })
  })

  it('has nothing to choose without a file on disk', () => {
    expect(versionChoice([v(1, 'missing')], 1, 1)).toEqual({ versions: [], resume: undefined, chosen: undefined })
  })
})
