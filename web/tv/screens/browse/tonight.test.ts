import { describe, expect, it } from 'vitest'
import { NOW, tonightRow } from '../../../src/lib/ai/standIns'
import { cardPanel } from './cardPanel'
import { focusedTop, homeItems, itemOfFocus, rowGroup } from './homePages'
import { rowCards, rowHeading, type RowContext } from './rowCards'
import { item, libraries, row } from './testData'

// Tonight on Home (API level 44): the picks as one of the person's rows,
// each card's words its reason, and the offer to turn it on where the row
// will be. Every title and reason is made up.

const ctx = (over: Partial<RowContext> = {}): RowContext => ({ libraries, channels: [], listings: false, now: NOW.getTime(), ...over })
const REASON = 'A short sea story, like the two you finished this week.'
const picks = (state: 'on' | 'stale' = 'on') => row({
  id: 'list:12', style: 'wide', title: 'Tonight', listId: 12, tonight: tonightRow(state),
  items: [item({ id: 7, title: 'The Quiet Shoal', year: 1987, runtimeMin: 104, contentRating: 'PG', reason: REASON, backdropPath: '/shoal.jpg' })],
})
const offer = row({ id: 'tonight', style: 'offer', title: 'Tonight', items: undefined, tonight: tonightRow('offer') })
const shows = row({ id: 'recentlyAddedShows', title: 'Recently added · TV Shows', items: [item({ kind: 'show' })] })

describe('Tonight’s picks', () => {
  it('give each card the reason it was picked as its words', () => {
    const [card] = rowCards(picks(), ctx())
    expect(card).toMatchObject({ variant: 'wide', title: 'The Quiet Shoal', subtitle: REASON })
    // A list row that isn't Tonight keeps its usual words.
    expect(rowCards(row({ items: [item({ year: 1987, reason: REASON })] }), ctx())[0].subtitle).not.toBe(REASON)
  })

  it('say over a focused pick that AI picked it, what it is, and why', () => {
    const r = picks()
    expect(cardPanel(r, rowCards(r, ctx()), 0, ctx())).toMatchObject({
      kicker: 'Tonight · picked for you by AI', ai: true, title: 'The Quiet Shoal', facts: ['1987', 'Movie', '1 h 44 min', 'PG'], overview: REASON,
    })
  })

  it('say beside the row’s name which evening they are for, or that they are yesterday’s', () => {
    expect(rowHeading(picks(), false, undefined, NOW)).toEqual(['Tonight', 'for Friday evening · from what you could watch and what you finished'])
    expect(rowHeading(picks('stale'), false, undefined, NOW)[1]).toMatch(/^yesterday’s picks · today’s couldn’t be made, and will be tried again tomorrow$/)
  })
})

describe('Tonight’s offer', () => {
  it('takes the row’s place on Home only while Tonight is the person’s to turn on', () => {
    expect(homeItems([offer, shows], false, true).map((i) => [i.kind, i.key])).toEqual([['tonight', 'row-tonight'], ['row', 'row-recentlyAddedShows'], ['end', 'end']])
    // With AI off for the person, or a server that doesn't offer it, Home is as it was.
    expect(homeItems([offer, shows]).map((i) => i.key)).toEqual(['row-recentlyAddedShows', 'end'])
  })

  it('keeps its place as focus moves, with its words above it as a card’s are', () => {
    const items = homeItems([shows, offer], false, true)
    expect(itemOfFocus(items, `${rowGroup(offer)}/on`)).toBe('row-tonight')
    expect(itemOfFocus(items, `${rowGroup(offer)}/off`)).toBe('row-tonight')
    expect(focusedTop(items[1])).toBe(600)
  })
})
