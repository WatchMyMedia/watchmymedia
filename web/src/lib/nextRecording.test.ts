import { describe, expect, it } from 'vitest'
import { nextRecording, setByWords } from './nextRecording'

const now = new Date(2026, 11, 20, 18, 0)
const at = (day: number, hour: number) => new Date(2026, 11, day, hour).toISOString()
const rec = (over: Partial<Parameters<typeof nextRecording>[0][number]> = {}) => ({ title: 'Valley Bake-Off', state: 'scheduled', start: at(20, 20), number: '4.1', channelName: 'KVLY', series: true, userName: 'Sam', ...over })

describe('What records next', () => {
  it('takes the soonest that will record', () => {
    const next = nextRecording([rec({ title: 'Later', start: at(21, 9) }), rec(), rec({ title: 'Clashing', state: 'conflict', start: at(20, 19) }), rec({ title: 'Under way', start: at(20, 17) })], now)
    expect(next).toMatchObject({ title: 'Valley Bake-Off', detail: '4.1 KVLY · a series, set by Sam' })
    expect(next?.when).toMatch(/^at 8:00/)
  })
  it('names another day', () => {
    expect(nextRecording([rec({ start: at(22, 20) })], now)?.when).toMatch(/^on Tuesday at 8:00/)
    expect(nextRecording([rec({ start: at(30, 20) })], now)?.when).toMatch(/^on December 30 at 8:00/)
    expect(nextRecording([], now)).toBeUndefined()
  })
  it('says whose it is', () => {
    expect(setByWords({ series: false, userName: 'Sam' })).toBe('set by Sam')
    expect(setByWords({ series: false, userName: '' })).toBe('')
  })
})
