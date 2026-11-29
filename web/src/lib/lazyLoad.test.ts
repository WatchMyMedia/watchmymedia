import { describe, expect, it, vi } from 'vitest'
import { lazyLoad } from './lazyLoad'

describe('code loaded on first use', () => {
  it('loads once, sharing a load in flight and keeping one that finished', async () => {
    const load = vi.fn(async () => ({ ready: true }))
    const get = lazyLoad(load)
    const [a, b] = await Promise.all([get(), get()])
    expect(a).toBe(b)
    expect(await get()).toBe(a)
    expect(load).toHaveBeenCalledOnce()
  })
  it('tries again after a load that failed, and the next one can work', async () => {
    const load = vi.fn<() => Promise<string>>()
      .mockRejectedValueOnce(new TypeError('Failed to fetch dynamically imported module'))
      .mockResolvedValueOnce('loaded')
    const get = lazyLoad(load)
    await expect(get()).rejects.toThrow(TypeError)
    await expect(get()).resolves.toBe('loaded')
    await expect(get()).resolves.toBe('loaded')
    expect(load).toHaveBeenCalledTimes(2)
  })
  it('shares a failed load with everyone who asked while it ran', async () => {
    let fail!: (e: Error) => void
    const load = vi.fn(() => new Promise<string>((_, reject) => { fail = reject }))
    const get = lazyLoad(load)
    const first = get()
    const second = get()
    fail(new TypeError('offline'))
    await expect(first).rejects.toThrow('offline')
    await expect(second).rejects.toThrow('offline')
    expect(load).toHaveBeenCalledOnce()
  })
})
