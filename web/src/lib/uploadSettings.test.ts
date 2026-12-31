import { describe, expect, it } from 'vitest'
import { parseUploadMbps, uploadMbps } from './uploadSettings'

describe('remote upload setting', () => {
  it('accepts zero as unlimited and exact decimal Mbps', () => {
    expect(parseUploadMbps('0')).toBe(0)
    expect(parseUploadMbps(' 12.125 ')).toBe(12_125_000)
    expect(uploadMbps(12_125_000)).toBe('12.125')
  })
  it('accepts every number with up to three decimal places, whatever a float makes of it', () => {
    // 1.001 × 1,000,000 is 1000999.9999999999 in floating point.
    for (const [typed, bps] of [['1.001', 1_001_000], ['4.35', 4_350_000], ['8.2', 8_200_000], ['1000000', 1_000_000_000_000], ['0.001', 1_000]] as const) {
      expect(parseUploadMbps(typed)).toBe(bps)
    }
    for (let thousandths = 0; thousandths <= 20_000; thousandths++) {
      expect(parseUploadMbps((thousandths / 1000).toFixed(3))).toBe(thousandths * 1000)
    }
  })
  it('rejects invalid and out of range values before saving', () => {
    for (const value of ['', '-1', '1e3', '.5', '01', '1.2345', '1000001', 'Infinity']) {
      expect(parseUploadMbps(value)).toBeUndefined()
    }
  })
})
