import { expect, it } from 'vitest'
import { hourRange, timeOfDay, timeRange } from './timeOfDay'

const at = (hour: number, minute = 0) => new Date(2026, 11, 23, hour, minute).getTime()

it('says a time, and drops AM or PM from the first of two that share it', () => {
  expect(timeOfDay(at(20, 45), 'en-US')).toBe('8:45 PM')
  expect(timeRange(at(20), at(21), '–', 'en-US')).toBe('8:00–9:00 PM')
  expect(timeRange(at(23, 30), at(24, 30), '–', 'en-US')).toBe('11:30 PM–12:30 AM')
  expect(hourRange(20, 22, ' to ', 'en-US')).toBe('8 to 10 PM')
  expect(hourRange(23, 1, ' to ', 'en-US')).toBe('11 PM to 1 AM')
})
