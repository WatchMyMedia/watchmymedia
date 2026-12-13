import { afterEach, describe, expect, it, vi } from 'vitest'
import { SLOW_AFTER_MS, STILL_WORKING, waitingLine, whenSlow } from './waiting'

describe('a wait on a model', () => {
  afterEach(() => { vi.useRealTimers() })

  it('says what is being done, and that it is still working once the wait has run long', () => {
    expect(waitingLine('Reading your question…', false)).toBe('Reading your question…')
    expect(waitingLine('Reading your question…', true)).toBe('Reading your question… Still working. Some models take up to a minute.')
    expect(STILL_WORKING).toBe('Still working. Some models take up to a minute.')
  })

  it('turns slow after eight seconds, and not once stopped', () => {
    vi.useFakeTimers()
    const slow = vi.fn()
    whenSlow(slow)
    vi.advanceTimersByTime(SLOW_AFTER_MS - 1)
    expect(slow).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(slow).toHaveBeenCalledOnce()
    expect(SLOW_AFTER_MS).toBe(8_000)

    const stopped = vi.fn()
    whenSlow(stopped)()
    vi.advanceTimersByTime(SLOW_AFTER_MS * 2)
    expect(stopped).not.toHaveBeenCalled()
  })
})
