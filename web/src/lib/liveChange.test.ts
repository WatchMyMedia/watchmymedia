import { describe, expect, it } from 'vitest'
import type { LiveChannel, LiveProgramme } from '../api/liveTV'
import { afterPick, arrive, changeFailure, goToChannel, onNowLine, onNowOrder, pictureKey } from './liveChange'

const at = (time: string) => Date.parse(`2026-12-07T${time}:00`)
const programme = (title: string, start: string, end: string): LiveProgramme =>
  ({ id: title, title, start: new Date(at(start)).toISOString(), end: new Date(at(end)).toISOString() }) as LiveProgramme
const channel = (id: string, number: string, over: Partial<LiveChannel> = {}): LiveChannel =>
  ({ id, number, name: `Channel ${number}`, sourceId: 'source', available: true, enabled: true, ...over })

describe('arriving at a Live TV address', () => {
  it('tunes a channel reached by a link or a pick', () => {
    expect(arrive({ channel: '7.1', how: 'PUSH', playing: '4.1' })).toEqual({ tune: '7.1' })
    expect(arrive({ channel: '7.1', how: 'REPLACE', playing: '4.1' })).toEqual({ tune: '7.1' })
    expect(arrive({ channel: '7.1', how: 'FIRST' })).toEqual({ tune: '7.1' })
  })
  it('shows the channel playing when Back or Forward reaches another channel’s address', () => {
    expect(arrive({ channel: '7.1', how: 'BACK', playing: '4.1' })).toEqual({ address: '4.1' })
    expect(arrive({ channel: '7.1', how: 'FORWARD', playing: '4.1' })).toEqual({ address: '4.1' })
    // With nothing playing, the address is the channel to watch.
    expect(arrive({ channel: '7.1', how: 'BACK' })).toEqual({ tune: '7.1' })
  })
  it('does nothing for the guide or the channel already playing', () => {
    expect(arrive({ how: 'PUSH', playing: '4.1' })).toEqual({})
    expect(arrive({ channel: '4.1', how: 'PUSH', playing: '4.1' })).toEqual({})
  })
})

describe('Last channel', () => {
  it('becomes the channel left, and picking it swaps the two', () => {
    let kept = afterPick({}, '4.1')
    expect(kept).toEqual({ current: '4.1', last: undefined })
    kept = afterPick(kept, '7.1')
    expect(kept).toEqual({ current: '7.1', last: '4.1' })
    kept = afterPick(kept, '4.1')
    expect(kept).toEqual({ current: '4.1', last: '7.1' })
    expect(afterPick(kept, '4.1')).toBe(kept)
  })
  it('is remembered after leaving: the next channel watched makes the last one Last', () => {
    expect(afterPick({ current: '7.1', last: '4.1' }, '2.1')).toEqual({ current: '2.1', last: '7.1' })
  })
})

describe('On now', () => {
  const now = at('20:12')
  it('says the time left and what is next', () => {
    const c = channel('a', '2.1', { now: programme('Inspector Vane', '20:00', '21:00'), next: programme('Night Ferry', '21:00', '23:00') })
    expect(onNowLine(c, now)).toMatch(/^48 min left · then Night Ferry at 9:00/)
    expect(onNowLine(channel('b', '2.2', { next: programme('Overnight', '20:30', '23:00') }), now)).toMatch(/^No listings now · then Overnight at 8:30/)
    expect(onNowLine(channel('c', '2.3'), now)).toBe('No listings. It still plays')
    expect(onNowLine(channel('d', '2.4', { available: false }), now)).toBe('Not in the tuner’s latest lineup')
    expect(onNowLine(channel('e', '2.5'), now, false)).toBe('Live')
  })
  it('lists favourites first, each group in channel order', () => {
    const list = [channel('a', '2.1'), channel('b', '4.1', { favourite: true }), channel('c', '7.1'), channel('d', '9.1', { favourite: true })]
    expect(onNowOrder(list).map((c) => c.number)).toEqual(['4.1', '9.1', '2.1', '7.1'])
  })
})

describe('Go to channel', () => {
  const list = [channel('a', '2.1'), channel('b', '7.1'), channel('c', '17.1'), channel('d', '9.1', { available: false })]
  it('goes to the number typed exactly, else the first channel that matches and plays', () => {
    expect(goToChannel(list, '7.1')?.id).toBe('b')
    expect(goToChannel(list, '17')?.id).toBe('c')
    expect(goToChannel(list, '9.1')).toBeUndefined()
    expect(goToChannel(list, ' ')).toBeUndefined()
  })
})

describe('a failed change', () => {
  it('names the channel it was going to', () => {
    expect(changeFailure('no_signal', '7.1')).toEqual({ title: 'No signal on 7.1', detail: 'The tuner couldn’t pick up this channel.' })
    expect(changeFailure('tuners_busy', '7.1').title).toBe('All tuners are in use')
    expect(changeFailure('recording', '7.1').detail).not.toMatch(/from the start/)
  })
})

describe('the picture’s keys', () => {
  it('opens On now with O and the arrows, and never steps to the next channel', () => {
    expect(['o', 'O'].map(pictureKey)).toEqual(['onNow', 'onNow'])
    expect(['ArrowUp', 'PageUp', 'ArrowDown', 'PageDown'].map(pictureKey)).toEqual(['before', 'before', 'after', 'after'])
    expect(['g', 'l', '7', 'x'].map(pictureKey)).toEqual(['guide', 'last', 'digit', undefined])
  })
})
