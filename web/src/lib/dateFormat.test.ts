import { afterEach, describe, expect, it, vi } from 'vitest'
import { dateFormat } from './dateFormat'
import { dayName } from './days'
import { timeOfDay } from './timeOfDay'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.restoreAllMocks()
})

describe('dateFormat', () => {
  it('makes one formatter for each locale and way of saying a date', () => {
    expect(dateFormat({ hour: 'numeric' }, 'en-US')).toBe(dateFormat({ hour: 'numeric' }, 'en-US'))
    expect(dateFormat({ hour: 'numeric' }, 'en-US')).not.toBe(dateFormat({ hour: 'numeric' }, 'fr-FR'))
    expect(dateFormat({ hour: 'numeric' }, 'en-US')).not.toBe(dateFormat({ hour: 'numeric', minute: '2-digit' }, 'en-US'))
  })

  it('says a list of times and days with the ones already made', () => {
    const at = new Date(2026, 11, 20, 15, 40)
    const say = () => [timeOfDay(at.getTime(), 'en-GB'), dayName(at.toISOString(), new Date(2026, 11, 23), 'en-GB')]
    expect(say()).toEqual(['15:40', 'Sunday'])
    const making = vi.spyOn(Intl, 'DateTimeFormat')
    for (let i = 0; i < 50; i++) say()
    expect(making).not.toHaveBeenCalled()
  })

  it('says the time where the page is now', () => {
    const noon = Date.UTC(2026, 11, 23, 12)
    vi.stubEnv('TZ', 'UTC')
    expect(timeOfDay(noon, 'en-GB')).toBe('12:00')
    vi.stubEnv('TZ', 'America/New_York')
    expect(timeOfDay(noon, 'en-GB')).toBe('7:00')
  })
})
