import { describe, expect, it } from 'vitest'
import { titleLabel, titleMarks } from './titleMarks'
import { countClass } from '../../ui/cardCount'
import { titleCard } from '../details/relatedCards'
import { item } from './testData'

describe('a title’s marks on the TV', () => {
  const show = (left: number | undefined, of: number) => item({ kind: 'show', title: 'Hollow Pines', episodeCount: of, unwatchedCount: left, watched: left === 0 })

  it.each<[string, number | undefined, number, { count?: number; progress?: number; done: boolean; spoken?: string }]>([
    ['not started, 8 of 8 left', 8, 8, { count: 8, progress: undefined, done: false, spoken: '8 episodes left' }],
    ['started, 4 of 10 left', 4, 10, { count: 4, progress: 0.6, done: false, spoken: '4 episodes left' }],
    ['nearly done, 1 of 16 left: no count, the bar', 1, 16, { count: undefined, progress: 15 / 16, done: false, spoken: '1 episode left' }],
    ['a show of one episode, not seen', 1, 1, { count: undefined, progress: undefined, done: false, spoken: '1 episode left' }],
    ['every episode watched: the tick', 0, 24, { count: undefined, progress: undefined, done: true, spoken: 'watched' }],
    ['a long one, 142 of 210 left', 142, 210, { count: 142, progress: 68 / 210, done: false, spoken: '142 episodes left' }],
  ])('marks a show %s', (_, left, of, marks) => {
    expect(titleMarks(show(left, of))).toEqual(marks)
  })

  it('marks a movie with its bar while part watched and its tick once watched, never a count', () => {
    expect(titleMarks(item({ progress: 0.4 }))).toEqual({ progress: 0.4, done: false, spoken: undefined })
    expect(titleMarks(item({ watched: true }))).toEqual({ progress: undefined, done: true, spoken: 'watched' })
    expect(titleMarks(item({}))).toEqual({ progress: undefined, done: false, spoken: undefined })
  })

  it('marks nothing on a show from a server that sends no counts, beyond its tick', () => {
    expect(titleMarks(item({ kind: 'show', episodeCount: 10 }))).toEqual({ done: false, spoken: undefined })
    expect(titleMarks(item({ kind: 'show', episodeCount: 10, watched: true }))).toEqual({ done: true, spoken: 'watched' })
  })

  it('says New on no movie or show card in More like this', () => {
    expect(titleCard(item({ isNew: true }))).not.toHaveProperty('badges')
    expect(titleCard(item({ kind: 'show', id: 7, isNew: true, episodeCount: 10, unwatchedCount: 4 }))).toMatchObject({ count: 4, progress: 0.6, label: 'Glass Orchard, 4 episodes left' })
  })

  it('puts the count left of LG’s More button on the card under the pointer', () => {
    expect(countClass(false)).toBe('tv-card__count')
    expect(countClass(true)).toBe('tv-card__count tv-card__count--more')
  })
})

describe('what a screen reader hears for a title’s card', () => {
  it('says what is left once, whether the line under the poster says it or not', () => {
    const show = titleMarks({ kind: 'show', unwatchedCount: 4, episodeCount: 10 })
    // The libraries' grid: its line already says how many are left.
    expect(titleLabel('Northfield Prep', '4 left to watch', show)).toBe('Northfield Prep, 4 left to watch')
    expect(titleLabel('Northfield Prep', '3 left · next Friday', show)).toBe('Northfield Prep, 3 left · next Friday')
    // A line that doesn't: the count is said after it.
    expect(titleLabel('Northfield Prep', '2019 · 24 episodes', show)).toBe('Northfield Prep, 2019 · 24 episodes, 4 episodes left')
    expect(titleLabel('Northfield Prep', undefined, show)).toBe('Northfield Prep, 4 episodes left')
  })

  it('says watched once', () => {
    const all = titleMarks({ kind: 'show', unwatchedCount: 0, episodeCount: 10 })
    expect(titleLabel('Northfield Prep', 'All watched', all)).toBe('Northfield Prep, All watched')
    expect(titleLabel('Low Water', '2024 · 1 h 52 min', titleMarks({ kind: 'movie', watched: true }))).toBe('Low Water, 2024 · 1 h 52 min, watched')
  })
})
