import { describe, expect, it } from 'vitest'
import { fewAtATime } from './fewAtATime'

const later = () => new Promise((r) => setTimeout(r, 1))

describe('fewAtATime', () => {
  it('does all of them, never more at once than asked', async () => {
    let going = 0
    let most = 0
    const { done, error } = await fewAtATime([1, 2, 3, 4, 5, 6, 7], 3, async () => {
      most = Math.max(most, ++going)
      await later()
      going--
    })
    expect([...done].sort()).toEqual([1, 2, 3, 4, 5, 6, 7])
    expect([most, error]).toEqual([3, undefined])
  })

  it('starts no more once one fails, and keeps what was done', async () => {
    const tried: number[] = []
    const { done, error } = await fewAtATime([1, 2, 3, 4, 5, 6], 2, async (n) => {
      tried.push(n)
      await later()
      if (n === 3) throw new Error('The server is away')
    })
    expect(error?.message).toBe('The server is away')
    expect(done).toEqual([1, 2, 4])
    expect(tried).toEqual([1, 2, 3, 4])
  })
})
