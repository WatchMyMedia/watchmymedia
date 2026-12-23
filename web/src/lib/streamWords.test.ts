import { describe, expect, it } from 'vitest'
import { autoRows, connectionRows, encoderWords, streamQuality } from './streamWords'

type Auto = NonNullable<Parameters<typeof autoRows>[0]>

describe('A stream’s numbers', () => {
  it('labels a recovered quality only after its change is applied', () => {
    const sw = { at: '2026-11-08T12:00:00Z', from: '720', to: 'original', reason: 'connection recovered', server: false }
    const auto: Auto = { on: true, step: '720', floor: false, switches: [{ ...sw, generation: 3, outcome: 'proposed' }] }
    const status = (outcome: 'applied' | 'failed') => autoRows({ ...auto, switches: [{ ...sw, generation: 3, outcome }] })[0][0]
    expect(autoRows(auto)[0][0]).toBe('Proposed')
    expect(status('applied')).toBe('Raised')
    expect(status('failed')).toBe('Failed')
    expect(autoRows()).toEqual([])
  })

  it('names an encoder only where the picture was converted', () => {
    expect([encoderWords('transcode', 'h264_qsv'), encoderWords('audio', 'copy'), encoderWords('direct', undefined), encoderWords('transcode', undefined)]).toEqual(['h264_qsv', 'Not needed', 'Not needed', 'Not needed'])
  })

  it('names the quality, fixed or Automatic’s', () => {
    expect(streamQuality(undefined)).toBe('Original')
    expect(streamQuality('auto', { on: true, step: 'original', floor: false, switches: [] })).toBe('Automatic · Original')
  })

  it('says what the player measured, and nothing of waits where it said nothing', () => {
    expect(connectionRows({ startupMs: 3100, stalls: 1, stallMs: 4000 })).toEqual([['Connection', 'Started in 3.1 s · 1 wait, 4 s']])
    expect(connectionRows({ startupMs: 700, stalls: 0, throughput: 22_000_000 })).toEqual([['Connection', 'Started in 0.7 s · no waits · 22 Mb/s measured by the player']])
    expect(connectionRows({ throughput: 22_000_000 })).toEqual([['Connection', '22 Mb/s measured by the player']])
    expect(connectionRows({})).toEqual([])
  })
})
