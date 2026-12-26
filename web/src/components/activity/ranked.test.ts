import { expect, it } from 'vitest'
import type { StatItem } from '../../api/stats'
import { ranked } from './ranked'

const item = (over: Partial<StatItem>): StatItem => ({ title: 'Paper Kites', plays: 0, playedMs: 0, users: 1, lastAt: '2026-12-23T12:00:00Z', ...over })

it('measures each against the most of them, by time or by viewings', () => {
  const items = [item({ showId: 61, plays: 1, playedMs: 7_200_000 }), item({ title: 'Night Ferry', movieId: 52, plays: 4, playedMs: 1_800_000 })]
  expect(ranked(items, 'time').map((r) => [r.amount, r.share])).toEqual([['2 h', 1], ['30 min', 0.25]])
  expect(ranked(items, 'plays').map((r) => [r.amount, r.share])).toEqual([['1 viewing', 0.25], ['4 viewings', 1]])
})

it('measures by how many people watched, for a list ordered by that', () => {
  expect(ranked([item({ showId: 61, users: 6 }), item({ title: 'Night Ferry', movieId: 52, users: 1, playedMs: 90_000_000 })], 'people').map((r) => [r.amount, r.share])).toEqual([['6 people', 1], ['1 person', 1 / 6]])
})

it('draws no bar where none of them has any time yet', () => {
  expect(ranked([item({ showId: 61 }), item({ movieId: 52 })], 'time').map((r) => r.share)).toEqual([0, 0])
})

it('opens a title or a person, and leaves a device as it is', () => {
  const links = ranked([item({ showId: 61 }), item({ movieId: 52 }), item({ userId: 2 }), item({ deviceId: 21, userId: 2 })], 'time').map((r) => r.link?.to)
  expect(links).toEqual(['/shows/$showId', '/movies/$movieId', '/activity/users/$userId', undefined])
})
