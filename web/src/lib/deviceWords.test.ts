import { describe, expect, it } from 'vitest'
import { deviceEntry, leo, played, sam } from '../testing/household'
import { asItIs, devicesInOrder, devicesLead, devicesOn, firstUsedWords, idleWords, lineKey, mainReason, mostlyConverts, noTroubleWords, splitDevices, usedWhen, usedWords } from './deviceWords'

const now = new Date(2026, 11, 23, 18, 0)
const at = (month: number, day: number, hour = 12, year = 2026) => new Date(year, month - 1, day, hour).toISOString()
const names = (list: readonly { device: { name: string } }[]) => list.map((e) => e.device.name)

const tv = deviceEntry(21, 'Living Room TV', sam, played(30, { troubled: 1, waitedMs: 14_000 }), { lastPlayedAt: at(12, 22) })
const ipad = deviceEntry(30, 'Kitchen iPad', leo, played(9, { original: 4, troubled: 5, waitedMs: 90_000 }), { lastPlayedAt: at(12, 23, 17) })
const phone = deviceEntry(22, 'Sam’s iPhone', sam, played(2, { troubled: 1, waitedMs: 20_000 }), { lastPlayedAt: at(12, 20) })
const laptop = deviceEntry(23, 'Old laptop', sam, played(0), { lastPlayedAt: at(8, 2) })
const box = deviceEntry(24, 'Den box', leo, played(0), { lastPlayedAt: at(10, 30) })

describe('the devices people play on', () => {
  it('sets aside those with nothing in the last 30 days, the latest first, but for one playing now', () => {
    const split = (on: number[]) => splitDevices([ipad, tv, laptop, box], (e) => devicesOn(e).some((id) => on.includes(id)))
    expect([names(split([]).used), names(split([]).idle)]).toEqual([['Kitchen iPad', 'Living Room TV'], ['Den box', 'Old laptop']])
    expect([names(split([23]).used), names(split([23]).idle)]).toEqual([['Kitchen iPad', 'Living Room TV', 'Old laptop'], ['Den box']])
  })

  it('orders them by use, by time, and by how many viewings waited and then how long', () => {
    const order = (by: 'last' | 'most' | 'trouble', on = 0) => names(devicesInOrder([tv, phone, ipad], by, (e) => e.device.id === on))
    expect(order('last')).toEqual(['Kitchen iPad', 'Living Room TV', 'Sam’s iPhone'])
    expect(order('last', 22)).toEqual(['Sam’s iPhone', 'Kitchen iPad', 'Living Room TV'])
    expect(order('most')).toEqual(['Living Room TV', 'Kitchen iPad', 'Sam’s iPhone'])
    expect(order('trouble')).toEqual(['Kitchen iPad', 'Sam’s iPhone', 'Living Room TV'])
  })

  it('knows a line of several browsers by whose and what kind they are, whichever was used last', () => {
    const [a, b] = [51, 52].map((id) => deviceEntry(id, 'Chrome on Android', leo, played(1), { device: { id, name: 'Chrome on Android', platform: 'Android' } }))
    expect(lineKey({ ...a, browsers: [a, b] })).toBe(lineKey({ ...b, browsers: [b, a] }))
    expect(lineKey(a)).not.toBe(lineKey(b))
    expect([devicesOn({ ...a, browsers: [a, b] }), devicesOn(tv)]).toEqual([[51, 52], [21]])
  })

  it('leads with how many played something, and how many convert most of it', () => {
    expect(devicesLead([tv, ipad, phone])).toBe('3 devices played something in the last 30 days. 1 converts most of what it plays.')
    expect(devicesLead([tv, ipad, ipad])).toBe('3 devices played something in the last 30 days. 2 convert most of what they play.')
    expect([devicesLead([tv]), devicesLead([ipad]), devicesLead([ipad, ipad]), devicesLead([])]).toEqual([
      '1 device played something in the last 30 days.',
      '1 device played something in the last 30 days. It converts most of what it plays.',
      '2 devices played something in the last 30 days. All of them convert most of what they play.',
      'No device has played anything in the last 30 days.',
    ])
  })

  it('says since when the rest weren’t used, and names the first of many', () => {
    expect(idleWords([box, laptop], now, 'en-US')).toEqual({ title: '2 devices not used since October', note: 'Den box and Old laptop' })
    expect(idleWords([{ ...laptop, lastPlayedAt: at(8, 2, 12, 2025) }], now, 'en-US')).toEqual({ title: '1 device not used since August 2025', note: 'Old laptop' })
    expect(idleWords([box, laptop, phone, tv], now, 'en-US').note).toBe('Den box, Old laptop, Sam’s iPhone and Living Room TV')
    expect(idleWords([box, laptop, phone, tv, ipad], now, 'en-US').note).toBe('Den box, Old laptop, Sam’s iPhone and 2 others')
  })

  it('says when one was used, with the time while it helps', () => {
    expect([at(12, 23, 17), at(12, 22), at(12, 19), at(12, 3)].map((iso) => usedWhen(iso, now, 'en-US'))).toEqual(['Today, 5:00 PM', 'Yesterday', 'Saturday', 'December 3'])
    expect([at(12, 23, 13), at(12, 20, 21), at(12, 3)].map((iso) => usedWords(iso, now, 'en-US'))).toEqual(['Used today at 1:00 PM', 'Used on Sunday at 9:00 PM', 'Used on December 3'])
    expect([at(10, 30), at(12, 22)].map((iso) => firstUsedWords(iso, now, 'en-US'))).toEqual(['first used October 30', 'first used yesterday'])
  })
})

describe('how a device’s plays went', () => {
  it('has a share of them as the file is only where it played something', () => {
    expect([played(19, { original: 6 }), played(4), played(0)].map(asItIs)).toEqual([32, 100, undefined])
    expect([played(4, { original: 1 }), played(4, { original: 2 }), played(0)].map(mostlyConverts)).toEqual([true, false, false])
  })

  it('doesn’t take waits that weren’t kept for none', () => {
    expect([played(4), played(4, { known: 0 }), played(4, { troubled: 1 }), played(0)].map(noTroubleWords)).toEqual(['None', 'Not kept', '', ''])
    // Waits kept of only some: none of those had trouble, which is not none of them all.
    expect([played(30, { known: 1 }), played(30, { known: 29 })].map(noTroubleWords)).toEqual(['None of the 1 kept', 'None of the 29 kept'])
  })

  it('names the reason behind most of what it plays, and no other', () => {
    const sound = { key: 'audio-format', count: 11 } as const
    expect(mainReason('Bedroom TV', [sound, { key: 'subtitles', count: 3 }], 13, 19)).toBe('Bedroom TV can’t play the sound’s format, which is why 11 of the 13 were converted.')
    expect(mainReason('Bedroom TV', [sound], 11, 19)).toBe('Bedroom TV can’t play the sound’s format, which is why all 11 were converted.')
    expect(mainReason('Bedroom TV', [{ key: 'resolution', count: 2 }], 2, 3)).toBe('The picture is bigger than Bedroom TV takes, which is why both were converted.')
    // Most of its conversions, but not of its plays; one alone; and a reason with no words of its own.
    expect(mainReason('Bedroom TV', [sound], 13, 22)).toBe('')
    expect(mainReason('Bedroom TV', [{ key: 'subtitles', count: 1 }], 1, 1)).toBe('')
    expect(mainReason('Bedroom TV', [{ key: 'other', count: 9 }], 9, 9)).toBe('')
  })
})
