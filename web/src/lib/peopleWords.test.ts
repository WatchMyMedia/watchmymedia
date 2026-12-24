import { describe, expect, it } from 'vitest'
import { foldedPeople, historyOffWords, idleDevicesWords, neverWords, peopleLead, sinceWords, sparkWords, splitDevices } from './peopleWords'

describe('People in words', () => {
  const person = (name: string, last?: string, recordHistory = true, last30Days?: { plays: number }) => ({ user: { id: name.length, name }, recordHistory, lastPlayed: last ? { stoppedAt: last } : undefined, last30Days }) as never as { user: { name: string }; recordHistory: boolean; lastPlayed?: { stoppedAt: string } }

  it('says how many watched lately and now', () => {
    const items = [person('Sam', '2026-12-23T10:00:00Z', true, { plays: 9 }), person('Leo', '2026-12-01T10:00:00Z', true, { plays: 1 }), person('Dana', '2026-10-01T10:00:00Z', true, { plays: 0 }), person('Ari')] as never[]
    const lead = (who: string[], of = items) => peopleLead(of, (u) => who.includes((u as { user: { name: string } }).user.name))
    expect(lead(['Sam'])).toBe('2 of 4 people watched in the last 30 days. 1 is watching now.')
    expect(lead([], items.slice(0, 2))).toBe('All 2 people watched in the last 30 days.')
    // Someone back after months, or never here before, is one more person than those who watched lately.
    expect(lead(['Dana'])).toBe('3 of 4 people watched in the last 30 days. 1 is watching now.')
    expect(lead(['Dana', 'Ari', 'Sam'])).toBe('All 4 people watched in the last 30 days. 3 are watching now.')
    // A server that says nothing of anyone's days isn't one on which nobody watched.
    const older = [person('Sam', '2026-12-23T10:00:00Z'), person('Leo', '2026-12-01T10:00:00Z')] as never[]
    expect([lead([], older), lead(['Leo'], older)]).toEqual(['', '1 is watching now.'])
  })

  it('folds those with nothing to show, apart from those whose history is off', () => {
    const items = [person('Sam', '2026-12-23T10:00:00Z'), person('Ari'), person('Finn', undefined, false), person('Gus', '2026-12-01T10:00:00Z', false), person('Bo')] as never[]
    const names = (list: unknown[]) => list.map((u) => (u as { user: { name: string } }).user.name)
    const folded = foldedPeople(items, (u) => (u as { user: { name: string } }).user.name === 'Bo')
    expect([names(folded.shown), names(folded.never), names(folded.off)]).toEqual([['Sam', 'Gus', 'Bo'], ['Ari'], ['Finn']])
    expect([neverWords(['Ari']), neverWords(['Ari', 'Bo'])]).toEqual(['Ari hasn’t watched anything yet', '2 people haven’t watched anything yet'])
    expect(historyOffWords(['Finn'])).toEqual({ title: 'History is off for Finn', note: 'nothing Finn watches is kept, so there is nothing to show here' })
    expect(historyOffWords(['Finn', 'Gus'])).toEqual({ title: 'History is off for Finn and Gus', note: 'nothing they watch is kept, so there is nothing to show here' })
  })
})

describe('a person', () => {
  const now = new Date(2026, 11, 23, 18, 0)
  const seen = (name: string, year: number, month: number, day: number) => ({ device: { name }, lastSeenAt: new Date(year, month, day).toISOString() })

  it('counts from the month they first played something', () => {
    expect(sinceWords(new Date(2026, 2, 9).toISOString(), now, 'en-US')).toBe('Since March')
    expect(sinceWords(new Date(2024, 2, 9).toISOString(), now, 'en-US')).toBe('Since March 2024')
    expect(sinceWords(undefined, now)).toBe('All time')
  })

  it('sets aside devices not used in 30 days, the latest first', () => {
    const tv = seen('Living Room TV', 2026, 11, 20)
    const phone = seen('Phone', 2026, 11, 23)
    const laptop = seen('Old laptop', 2026, 7, 2)
    const box = seen('Den box', 2026, 9, 30)
    const { used, idle } = splitDevices([tv, laptop, box, phone], now)
    expect(used).toEqual([phone, tv])
    expect(idle).toEqual([box, laptop])
    expect(idleDevicesWords(idle, now, 'en-US')).toEqual({ title: '2 devices not used since October', note: 'Den box and Old laptop' })
    expect(idleDevicesWords([seen('Old laptop', 2025, 7, 2)], now, 'en-US')).toEqual({ title: '1 device not used since August 2025', note: 'Old laptop' })
  })

  it('counts the 30 days as every period does, today and the 29 before it', () => {
    // Half past midnight on the first of them, and a quarter to it, which is still under 30 times 24 hours ago.
    const first = { device: { name: 'Phone' }, lastSeenAt: new Date(2026, 10, 24, 0, 30).toISOString() }
    const before = { device: { name: 'Old box' }, lastSeenAt: new Date(2026, 10, 23, 23, 45).toISOString() }
    expect(splitDevices([before, first], now)).toEqual({ used: [first], idle: [before] })
  })

  it('says a month of days for who can’t see its bars', () => {
    expect(sparkWords([0, 3_600_000, 0, 5_400_000])).toBe('Time watched each day for 4 days: something on 2 of them, 1 h 30 min at most')
    expect(sparkWords([0, 0])).toBe('Time watched each day for 2 days: nothing')
  })
})
