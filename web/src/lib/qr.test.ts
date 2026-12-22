import { describe, expect, it } from 'vitest'
import { connectLink } from './connectLink'
import { qrPath } from './qr'

/** Whether the module at (x, y) is dark, read back from the path's rectangles. */
function dark(path: string, x: number, y: number) {
  return [...path.matchAll(/M(\d+) (\d+)h(\d+)v1h-\3z/g)].some(([, left, top, run]) => Number(top) === y && x >= Number(left) && x < Number(left) + Number(run))
}

describe('a link’s QR code', () => {
  it('has the three corner marks a camera looks for', () => {
    const qr = qrPath('https://tv.example.net/connect#name=Riley')!
    expect(qr.size).toBe(29)
    for (const [left, top] of [[0, 0], [qr.size - 7, 0], [0, qr.size - 7]]) {
      const ring = Array.from({ length: 7 }, (_, y) => Array.from({ length: 7 }, (_, x) => (dark(qr.path, left + x, top + y) ? '#' : '.')).join(''))
      expect(ring).toEqual(['#######', '#.....#', '#.###.#', '#.###.#', '#.###.#', '#.....#', '#######'])
    }
  })

  it('fits the longest name an account can have, and says when a text can’t', () => {
    expect(qrPath(connectLink('https://tv.example.net', '😀'.repeat(64)))).toBeDefined()
    expect(qrPath('x'.repeat(4000))).toBeUndefined()
  })
})
