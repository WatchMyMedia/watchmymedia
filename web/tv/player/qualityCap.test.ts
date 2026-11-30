import { describe, expect, it } from 'vitest'
import { AUTO, QUALITIES } from '../../src/lib/quality'
import { qualitiesWithin, qualityCap, withinCap } from './qualityCap'

const ids = (cap: string | undefined) => qualitiesWithin(QUALITIES, cap).map((q) => q.id)

describe('the person’s highest quality', () => {
  it('reads the server’s words as the step the pickers stop at', () => {
    expect(qualityCap('4K')).toBe('2160')
    expect(qualityCap('1080p')).toBe('1080')
    expect(qualityCap('720p')).toBe('720')
    expect(qualityCap('SD')).toBe('480')
  })

  it('is no cap when there is none, or one this app doesn’t know (the server caps the play anyway)', () => {
    expect(qualityCap(undefined)).toBeUndefined()
    expect(qualityCap(null)).toBeUndefined()
    expect(qualityCap('8K')).toBeUndefined()
  })

  it('offers nothing above it, keeping Automatic, Original and every step below', () => {
    expect(ids(undefined)).toEqual([AUTO, 'original', '2160', '1080', '720', '480', '360'])
    expect(ids('2160')).toEqual([AUTO, 'original', '2160', '1080', '720', '480', '360'])
    expect(ids('1080')).toEqual([AUTO, 'original', '1080', '720', '480', '360'])
    expect(ids('720')).toEqual([AUTO, 'original', '720', '480', '360'])
    expect(ids('480')).toEqual([AUTO, 'original', '480', '360'])
  })

  it('takes a saved step above it as the cap, and leaves the rest as they are', () => {
    expect(withinCap('2160', '1080')).toBe('1080')
    expect(withinCap('1080', '480')).toBe('480')
    expect(withinCap('720', '1080')).toBe('720')
    expect(withinCap(AUTO, '480')).toBe(AUTO)
    expect(withinCap('original', '480')).toBe('original')
    expect(withinCap('2160', undefined)).toBe('2160')
  })
})
