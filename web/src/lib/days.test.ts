import { describe, expect, it } from 'vitest'
import { dayHeading, dayName, spanWords, whenShort, whenWords } from './days'

const now = new Date(2026, 11, 23, 18, 0)
const at = (month: number, day: number, hour = 12, minute = 0, year = 2026) => new Date(year, month - 1, day, hour, minute).toISOString()

describe('days in words', () => {
  it('names a day by how near it is', () => {
    const name = (iso: string) => dayName(iso, now, 'en-US')
    expect([name(at(12, 23, 1)), name(at(12, 22, 23)), name(at(12, 20)), name(at(12, 17))]).toEqual(['Today', 'Yesterday', 'Sunday', 'Thursday'])
    expect([name(at(12, 16)), name(at(10, 30)), name(at(11, 20, 12, 0, 2025))]).toEqual(['December 16', 'October 30', 'November 20, 2025'])
  })

  it('heads a day with its date once it has only a weekday', () => {
    expect([at(12, 23), at(12, 22), at(12, 21), at(11, 20)].map((iso) => dayHeading(iso, now, 'en-US'))).toEqual(['Today', 'Yesterday', 'Monday, December 21', 'November 20'])
  })

  it('says when, with the time only while it still helps', () => {
    expect([at(12, 23, 17, 10), at(12, 21, 18, 20), at(10, 30, 9)].map((iso) => whenWords(iso, now, 'en-US'))).toEqual(['Today, 5:10 PM', 'Monday, 6:20 PM', 'October 30'])
    expect([at(12, 21, 21, 30), at(12, 2, 21, 30)].map((iso) => whenShort(iso, now, 'en-US'))).toEqual(['Mon, 9:30 PM', 'Dec 2, 9:30 PM'])
  })

  it('says from when to when', () => {
    expect(spanWords(at(12, 23, 16, 48), at(12, 23, 17, 6), now, 'en-US')).toBe('Today, 4:48 to 5:06 PM')
    expect(spanWords(at(12, 23, 16, 48), at(12, 23, 16, 48), now, 'en-US')).toBe('Today, 4:48 PM')
    expect(spanWords(at(12, 21, 23, 30), at(12, 22, 0, 20), now, 'en-US')).toBe('Mon, 11:30 PM to Yesterday, 12:20 AM')
  })
})
