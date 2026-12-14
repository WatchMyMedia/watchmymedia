import { describe, expect, it, vi } from 'vitest'
import { TvCaptions, type CaptionsWindow } from './captions'

/** A Samsung window whose TvInfo answers `value()` for the Caption key, and keeps the listener it is given. */
function tv(value: () => unknown, more: Record<string, unknown> = {}) {
  let listener: ((key: number) => void) | undefined
  const getMenuValue = vi.fn((key: number) => key === 0 ? value() : undefined)
  const w = { webapis: { tvinfo: {
    TvInfoMenuKey: { CAPTION_ONOFF_KEY: 0 },
    TvInfoMenuValue: { CAPTION_OFF: 0, CAPTION_ON: 1 },
    getMenuValue,
    addCaptionChangeListener: (_key: number, l: (key: number) => void) => { listener = l; return 1 },
    setMenuValue: vi.fn(),
    ...more,
  } } } as CaptionsWindow
  return { w, getMenuValue, change: () => listener?.(0), setMenuValue: (w.webapis!.tvinfo as unknown as { setMenuValue: ReturnType<typeof vi.fn> }).setMenuValue }
}

describe('the Samsung TV’s Caption setting', () => {
  it('reads on and off, and again when the TV says it changed, without writing it', () => {
    let value = 1
    const t = tv(() => value)
    const captions = new TvCaptions(t.w)
    expect(captions.on).toBeUndefined()
    captions.start()
    captions.start()
    expect(captions.on).toBe(true)
    value = 0
    t.change()
    expect(captions.on).toBe(false)
    expect(t.getMenuValue).toHaveBeenCalledTimes(2)
    expect(t.setMenuValue).not.toHaveBeenCalled()
  })

  it('has no say where the TV can’t say', () => {
    const odd = new TvCaptions(tv(() => 7).w)
    odd.start()
    expect(odd.on).toBeUndefined()
    const throws = new TvCaptions(tv(() => { throw new Error('SecurityError') }).w)
    throws.start()
    expect(throws.on).toBeUndefined()
    const none = new TvCaptions({})
    none.start()
    expect(none.on).toBeUndefined()
  })

  it('keeps what it read when listening is refused, and takes Samsung’s numbers where the TV leaves them out', () => {
    const t = tv(() => 1, { addCaptionChangeListener: () => { throw new Error('NotSupportedError') }, TvInfoMenuKey: undefined, TvInfoMenuValue: undefined })
    const captions = new TvCaptions(t.w)
    captions.start()
    expect(captions.on).toBe(true)
    expect(t.getMenuValue).toHaveBeenCalledWith(0)
  })
})
