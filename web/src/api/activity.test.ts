import { describe, expect, it } from 'vitest'
import { episodeLink, itemLink, type PlayItem } from './activity'

const episode: PlayItem = { type: 'episode', title: 'Double Shift', showTitle: 'Night Shift Diner', showId: 5, seasonNumber: 2, episodeNumber: 2, episodeId: 77 }

describe('activity links', () => {
  it('sends an episode’s line to its own page and its show’s name to the show', () => {
    expect(episodeLink(episode)).toEqual({ to: '/shows/$showId/seasons/$number/episodes/$episodeId', params: { showId: '5', number: '2', episodeId: '77' } })
    expect(itemLink(episode)).toEqual({ to: '/shows/$showId', params: { showId: '5' } })
  })

  it('keeps specials, season 0', () => {
    expect(episodeLink({ ...episode, seasonNumber: 0 })?.params.number).toBe('0')
  })

  it('has no episode page for a movie, an unmatched file or an episode it can’t place', () => {
    expect(episodeLink({ type: 'movie', movieId: 3 })).toBeNull()
    expect(episodeLink({ type: 'file' })).toBeNull()
    expect(episodeLink({ ...episode, episodeId: undefined })).toBeNull()
    expect(episodeLink({ ...episode, seasonNumber: undefined })).toBeNull()
  })
})
