import { describe, expect, it } from 'vitest'
import { episodeLink, itemLink, itemSaid, itemShort, itemWords } from './titles'

const lights = { type: 'episode', showTitle: 'Harbour Lights', seasonNumber: 2, episodeNumber: 4 }
const kites = { type: 'episode', title: 'Tailwind', showTitle: 'Paper Kites', seasonNumber: 1, episodeNumber: 7 }

describe('titles', () => {
  it('words an episode, a movie and a file', () => {
    expect(itemWords({ ...lights, title: 'The Crossing' })).toEqual({ title: 'Harbour Lights', subtitle: 'S2 E4 · The Crossing' })
    expect(itemWords({ ...lights, title: 'Episode 4' }).subtitle).toBe('S2 E4')
    expect(itemWords({ type: 'movie', title: 'Copper Canyon', year: 2019 })).toEqual({ title: 'Copper Canyon', subtitle: '2019 · Movie' })
    expect(itemWords({ type: 'movie', title: 'Copper Canyon' }).subtitle).toBe('Movie')
    expect(itemWords({ type: 'file', title: 'clip.mkv' }).subtitle).toBe('Not matched')
    expect([itemShort(kites), itemShort({ type: 'movie', title: 'Copper Canyon', year: 2019 })]).toEqual(['Paper Kites, S1 E7', 'Copper Canyon'])
  })

  it('says one whole, for a button about it', () => {
    expect(itemSaid({ ...kites, title: 'Tailwind' })).toBe('Paper Kites, S1 E7 · Tailwind')
    expect(itemSaid({ type: 'movie', title: 'Copper Canyon' })).toBe('Copper Canyon, Movie')
  })
})

const linked = { type: 'episode', title: 'Double Shift', showTitle: 'Night Shift Diner', showId: 5, seasonNumber: 2, episodeNumber: 2, episodeId: 77 }

describe('links to titles', () => {
  it('sends an episode’s line to its own page and its show’s name to the show', () => {
    expect(episodeLink(linked)).toEqual({ to: '/shows/$showId/seasons/$number/episodes/$episodeId', params: { showId: '5', number: '2', episodeId: '77' } })
    expect(itemLink(linked)).toEqual({ to: '/shows/$showId', params: { showId: '5' } })
  })

  it('keeps specials, season 0', () => {
    expect(episodeLink({ ...linked, seasonNumber: 0 })?.params.number).toBe('0')
  })

  it('has no episode page for a movie, an unmatched file or an episode it can’t place', () => {
    expect(episodeLink({ type: 'movie', movieId: 3 })).toBeNull()
    expect(episodeLink({ type: 'file' })).toBeNull()
    expect(episodeLink({ ...linked, episodeId: undefined })).toBeNull()
    expect(episodeLink({ ...linked, seasonNumber: undefined })).toBeNull()
  })
})
