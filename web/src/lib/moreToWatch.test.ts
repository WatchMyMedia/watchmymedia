import { describe, expect, it } from 'vitest'
import { homeDrawable, spacedCode } from './moreToWatch'
import type { ScreenRow } from './screenRows'

const row = (over: Partial<ScreenRow>): ScreenRow => ({ id: 'r', style: 'poster', title: 'Row', ...over }) as ScreenRow

describe('what a TV’s Home keeps', () => {
  it('draws Live TV’s row only with a channel to show, and other rows as the web does', () => {
    expect(homeDrawable(row({ style: 'live' }), true)).toBe(true)
    expect(homeDrawable(row({ style: 'live' }), false)).toBe(false)
    expect(homeDrawable(row({ items: [] }), true)).toBe(false)
  })

  it('spaces an episode’s code and leaves other lines as they are', () => {
    expect(spacedCode('S03E07')).toBe('S03 E07')
    expect(spacedCode('Season 1')).toBe('Season 1')
    expect(spacedCode('')).toBeUndefined()
    expect(spacedCode(undefined)).toBeUndefined()
  })
})
