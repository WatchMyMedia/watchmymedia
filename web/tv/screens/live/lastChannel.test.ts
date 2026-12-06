import { describe, expect, it } from 'vitest'
import { afterPlaying, channelScope, keepPlayed, lastChannelFor, readKept } from './lastChannel'

function memory(): Pick<Storage, 'getItem' | 'setItem'> {
  const kept = new Map<string, string>()
  return { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => { kept.set(k, v) } }
}

describe('Last channel', () => {
  it('is the channel that played before the one on now, and swaps back and forth', () => {
    let kept = afterPlaying({}, '7.1')
    expect(lastChannelFor(kept, '7.1')).toBeUndefined()
    kept = afterPlaying(kept, '4.1')
    expect(lastChannelFor(kept, '4.1')).toBe('7.1')
    kept = afterPlaying(kept, '7.1')
    expect(lastChannelFor(kept, '7.1')).toBe('4.1')
    expect(afterPlaying(kept, '7.1')).toBe(kept)
  })

  it('is the channel watched last when nothing is on, and never the one on now', () => {
    const kept = { current: '4.1', previous: '7.1' }
    expect(lastChannelFor(kept)).toBe('4.1')
    expect(lastChannelFor(kept, '9.1')).toBe('4.1')
    expect(lastChannelFor({ current: '4.1', previous: '4.1' }, '4.1')).toBeUndefined()
    expect(lastChannelFor({})).toBeUndefined()
  })

  it('is kept on this TV for each person on each server', () => {
    const storage = memory()
    const sam = channelScope('lakeside', 1), robin = channelScope('lakeside', 2)
    keepPlayed(storage, sam, 'c7')
    keepPlayed(storage, sam, 'c4')
    keepPlayed(storage, robin, 'c2')
    expect(readKept(storage, sam)).toEqual({ current: 'c4', previous: 'c7' })
    expect(readKept(storage, robin)).toEqual({ current: 'c2', previous: undefined })
    expect(readKept({ getItem: () => '{not json' }, channelScope('harbor', 1))).toEqual({})
  })

  it('is kept until the app closes where the TV’s storage can’t be written', () => {
    const scope = channelScope('no-storage', 1)
    const refusing = { getItem: () => null, setItem: () => { throw new Error('full') } }
    keepPlayed(refusing, scope, 'c1')
    expect(keepPlayed(refusing, scope, 'c2')).toEqual({ current: 'c2', previous: 'c1' })
    expect(readKept(refusing, scope)).toEqual({ current: 'c2', previous: 'c1' })
  })
})
