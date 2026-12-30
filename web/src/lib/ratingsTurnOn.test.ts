import { describe, expect, it } from 'vitest'
import {
  chosenScores,
  fetchingLede,
  keyEnding,
  keyFromLists,
  keyLine,
  moveScore,
  resolveScoresStep,
  scoresChanged,
  scoresDraft,
  scoresKeyRefusal,
  scoresSteps,
  tickScore,
  turnOnScoresBody,
  type ScoresProgress,
} from './ratingsTurnOn'
import type { components } from '../api/schema'

type Source = components['schemas']['RatingSource']
const source = (key: string, chosen: boolean): Source => ({ source: key, label: key.toUpperCase(), name: key, chosen, titles: 0 }) as Source
const sources = [source('tomatoes', true), source('imdb', true), source('metacritic', false), source('letterboxd', false)]
const none: ScoresProgress = { key: 'none', fromLists: false, gotKey: false, turnedOn: false }

describe('the steps that turn review scores on', () => {
  it('start at getting a key, and open no step past the first not done', () => {
    expect(resolveScoresStep(undefined, none).key).toBe('get')
    expect(resolveScoresStep('choose', none).key).toBe('get')
    expect(resolveScoresStep('key', { ...none, gotKey: true }).key).toBe('key')
    expect(resolveScoresStep('choose', { ...none, gotKey: true }).key).toBe('key')
    expect(resolveScoresStep('choose', { ...none, key: 'saved' }).key).toBe('choose')
    expect(resolveScoresStep('on', { ...none, key: 'saved' }).key).toBe('choose')
    expect(resolveScoresStep('on', { ...none, key: 'saved', turnedOn: true }).key).toBe('on')
  })

  it('open Choose the scores when Lists already has the key, which is the same key', () => {
    const lists = { ...none, key: 'saved', fromLists: true } as const
    expect(resolveScoresStep(undefined, lists).key).toBe('choose')
    expect(resolveScoresStep('get', lists).key).toBe('choose')
    expect(resolveScoresStep('key', lists).key).toBe('choose')
    expect(scoresSteps(true).filter((s) => s.note === 'From Lists').map((s) => s.key)).toEqual(['get', 'key'])
    expect(scoresSteps(false).some((s) => s.note)).toBe(false)
  })

  it('count a key MDBList turned down as no key from Lists', () => {
    expect(keyFromLists({ listsMdblistConfigured: true })).toBe(true)
    expect(keyFromLists({ listsMdblistConfigured: true, listsMdblistKeyRefused: true })).toBe(false)
    expect(keyFromLists({})).toBe(false)
    expect(resolveScoresStep('choose', { ...none, key: 'refused' }).key).toBe('get')
  })
})

describe('choosing the scores', () => {
  it('starts with the ones chosen now, in their order, then the rest', () => {
    const d = scoresDraft({ ratingsSources: ['imdb', 'tomatoes'] }, sources)
    expect(d).toEqual({ order: ['imdb', 'tomatoes', 'metacritic', 'letterboxd'], on: ['imdb', 'tomatoes'] })
  })

  it('moves and ticks any of them, and sends the ticked ones in the list’s order with the switch', () => {
    let d = scoresDraft({ ratingsSources: ['tomatoes', 'imdb'] }, sources)
    d = tickScore(d, 'letterboxd', true)
    d = moveScore(d, 'letterboxd', -1)
    d = moveScore(d, 'letterboxd', -1)
    d = tickScore(d, 'tomatoes', false)
    expect(d.order).toEqual(['tomatoes', 'letterboxd', 'imdb', 'metacritic'])
    expect(chosenScores(d)).toEqual(['letterboxd', 'imdb'])
    expect(turnOnScoresBody(d)).toEqual({ ratingsEnabled: true, ratingsSources: ['letterboxd', 'imdb'] })
    // Ticking one twice keeps it once.
    expect(tickScore(d, 'imdb', true).on).toEqual(d.on)
  })
})

describe('what the steps say', () => {
  it('names the key by its last four characters, without the mark the server puts in front', () => {
    expect(keyEnding('…3f9a')).toBe('3f9a')
    expect(keyEnding('••••3f9a')).toBe('3f9a')
    expect(keyEnding(undefined)).toBeUndefined()
    expect(keyLine('…3f9a', true)).toBe('Lists already has an MDBList key, ending 3f9a, so there is no key to enter.')
    expect(keyLine('…3f9a', false)).toBe('MDBList key ending 3f9a is saved.')
    expect(keyLine(undefined, false)).toBe('The MDBList key is saved.')
    expect(scoresChanged('…3f9a', true, ['RT', 'IMDb'])).toEqual(['Uses the MDBList key Lists has, ending 3f9a', 'Scores to show: RT, IMDb', 'Fetching has started'])
    expect(scoresChanged(undefined, false, ['RT'])[0]).toBe('MDBList key saved')
  })

  it('says a refused key saved nothing and scores are still off', () => {
    const words = () => 'Something went wrong.'
    expect(scoresKeyRefusal({ status: 422 }, words)).toEqual({ title: 'MDBList didn’t accept this key', body: 'Nothing was saved, and review scores are still off. Copy the key again from Preferences › API at mdblist.com.' })
    expect(scoresKeyRefusal({ status: 503 }, words).title).toBe('Couldn’t reach MDBList, so the key wasn’t saved')
    expect(scoresKeyRefusal(new Error('x'), words)).toEqual({ title: 'The key wasn’t saved', body: 'Something went wrong. Review scores are still off.' })
  })

  it('counts the titles being fetched only when the server has', () => {
    expect(fetchingLede(3400)).toBe('Scores are being fetched for 3,400 titles.')
    expect(fetchingLede(1)).toBe('Scores are being fetched for 1 title.')
    expect(fetchingLede(0)).toBe('Scores are being fetched.')
    expect(fetchingLede(undefined)).toBe('Scores are being fetched.')
  })
})
