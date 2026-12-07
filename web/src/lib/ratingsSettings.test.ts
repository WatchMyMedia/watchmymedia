import { describe, expect, it } from 'vitest'
import type { components } from '../api/schema'
import {
  chooseSource,
  coverageWords,
  inWords,
  keyDetail,
  moveSource,
  previewLine,
  ratingsBanner,
  ratingsState,
  ratingsStatus,
  sameOrder,
  savedOrder,
  sourceDetail,
  sourceRows,
  switchSaved,
} from './ratingsSettings'

type Source = components['schemas']['RatingSource']
type Overview = components['schemas']['RatingsOverview']

const now = Date.parse('2026-12-07T12:00:00Z')
const at = (minutes: number) => new Date(now + minutes * 60_000).toISOString()
const src = (source: string, label: string, name: string, example: string, titles: number, chosen = false): Source => ({ source, label, name, example, titles, chosen })
const sources: Source[] = [
  src('tomatoes', 'RT', 'Rotten Tomatoes', '92%', 2984, true),
  src('popcorn', 'RT Audience', 'Rotten Tomatoes audience', '88%', 3021, true),
  src('imdb', 'IMDb', 'IMDb', '7.8', 3206, true),
  src('metacritic', 'Metacritic', 'Metacritic', '73', 1874, true),
  src('letterboxd', 'Letterboxd', 'Letterboxd', '4.1', 2611),
  src('trakt', 'Trakt', 'Trakt', '81%', 0),
]
const overview = (over: Partial<Overview> = {}): Overview => ({ sources, titles: 3400, titlesWithScores: 3212, lastFetchAt: at(-12), nextFetchAt: at(120), requestsLeft: 912, ...over })
const keyed = { listsMdblistConfigured: true, ratingsEnabled: true }

describe('where review scores stand', () => {
  it('needs a key first, and the key MDBList accepts', () => {
    expect(ratingsState({ ratingsEnabled: true }, overview(), now)).toBe('nokey')
    expect(ratingsState({ ...keyed, listsMdblistKeyRefused: true }, overview(), now)).toBe('refused')
  })

  it('is off until an admin turns it on', () => {
    expect(ratingsState({ listsMdblistConfigured: true }, overview(), now)).toBe('off')
    expect(ratingsState({ ...keyed, ratingsEnabled: false }, overview(), now)).toBe('off')
  })

  it('waits for MDBList once the day’s requests are spent, and says when a fetch failed', () => {
    expect(ratingsState(keyed, overview({ requestsLeft: 0, lastError: 'MDBList’s daily limit is used up' }), now)).toBe('limit')
    expect(ratingsState(keyed, overview({ lastError: 'MDBList didn’t answer' }), now)).toBe('failed')
  })

  it('is fetching while titles are due, and on otherwise', () => {
    expect(ratingsState(keyed, overview({ nextFetchAt: at(0) }), now)).toBe('fetching')
    expect(ratingsState(keyed, overview(), now)).toBe('on')
    expect(ratingsState(keyed, overview({ nextFetchAt: undefined }), now)).toBe('on')
    expect(ratingsState(keyed, undefined, now)).toBe('on')
  })
})

describe('what the page says', () => {
  it('banners a stop and its reason', () => {
    expect(ratingsBanner('limit')?.title).toBe('MDBList’s daily limit is used up')
    expect(ratingsBanner('refused')).toMatchObject({ tone: 'err', title: 'MDBList refused the key' })
    expect(ratingsBanner('failed', 'MDBList didn’t answer')?.body).toBe('MDBList didn’t answer. Titles keep the scores they have.')
    expect(ratingsBanner('on')).toBeNull()
    expect(ratingsBanner('off')).toBeNull()
  })

  it('says how fetching is going', () => {
    expect(ratingsStatus('on', overview(), now)).toEqual([
      { label: 'Titles with scores', value: '3,212 of 3,400' },
      { label: 'Last fetch', value: '12 min ago' },
      { label: 'Next fetch', value: 'In 2 h' },
      { label: 'MDBList requests today', value: '912 left' },
    ])
    expect(ratingsStatus('fetching', overview({ titlesWithScores: 1240, lastFetchAt: at(0), nextFetchAt: at(0), requestsLeft: 981 }), now).map((r) => r.value)).toEqual([
      '1,240 of 3,400 so far',
      'Now',
      'Carries on until every title has been asked for',
      '981 left',
    ])
  })

  it('says why fetching stopped and when it starts again', () => {
    const limit = ratingsStatus('limit', overview({ lastFetchAt: at(-120), requestsLeft: 0 }), now)
    expect(limit[1]).toEqual({ label: 'Last fetch', value: 'Stopped 2 h ago: MDBList’s daily limit is used up', tone: 'warn' })
    expect(limit[2].value).toBe('After midnight UTC')
    expect(limit[3].value).toBe('0 left')
    const refused = ratingsStatus('refused', overview({ lastFetchAt: at(-180) }), now)
    expect(refused.map((r) => r.value).slice(1)).toEqual(['Failed 3 h ago: MDBList refused the key', 'Once MDBList accepts a key', '—'])
    expect(ratingsStatus('on', overview({ lastFetchAt: undefined }), now)[1].value).toBe('Not yet')
  })

  it('words a time ahead', () => {
    expect(inWords(at(0), now)).toBe('Now')
    expect(inWords(at(25), now)).toBe('In 25 min')
    expect(inWords(at(24 * 60), now)).toBe('Tomorrow')
    expect(inWords(at(3 * 24 * 60), now)).toBe('In 3 days')
  })

  it('counts each source’s titles', () => {
    expect(coverageWords(2984, false)).toBe('2,984 titles')
    expect(coverageWords(1, false)).toBe('1 title')
    expect(coverageWords(1074, true)).toBe('1,074 titles so far')
    expect(coverageWords(0, true)).toBe('Not fetched yet')
  })

  it('names what a short label stands for, and what a source scores', () => {
    expect(sourceDetail(sources[0])).toBe('Rotten Tomatoes')
    expect(sourceDetail(sources[2])).toBe('')
    expect(sourceDetail(sources[4])).toBe('Letterboxd · films only')
  })

  it('says what the key is shared with', () => {
    expect(keyDetail('none', 0)).toBe('Shared with Lists. The server checks a key with MDBList before saving it.')
    expect(keyDetail('saved', 3)).toBe('Shared with Lists, which fetches 3 lists with it. Checked with MDBList before it was saved.')
    expect(keyDetail('saved', 1)).toBe('Shared with Lists, which fetches 1 list with it. Checked with MDBList before it was saved.')
    expect(keyDetail('saved', 0)).toBe('Shared with Lists. Checked with MDBList before it was saved.')
  })

  it('says what the switch did', () => {
    expect(switchSaved(true)).toBe('Scores arrive over the next hour, titles people open first.')
    expect(switchSaved(false)).toBe('Pages show TMDB’s score again. The scores fetched so far are kept.')
  })
})

describe('the scores to show, a draft until Save', () => {
  const saved = ['tomatoes', 'popcorn', 'imdb', 'metacritic']

  it('starts from Settings’ order, else the sources the server marks chosen', () => {
    expect(savedOrder({ ratingsSources: ['imdb', 'tomatoes'] }, sources)).toEqual(['imdb', 'tomatoes'])
    expect(savedOrder({}, sources)).toEqual(saved)
  })

  it('lists the chosen in order, then the rest, leaving out what the server doesn’t know', () => {
    const { chosen, others } = sourceRows(sources, ['imdb', 'gone', 'tomatoes'])
    expect(chosen.map((s) => s.source)).toEqual(['imdb', 'tomatoes'])
    expect(others.map((s) => s.source)).toEqual(['popcorn', 'metacritic', 'letterboxd', 'trakt'])
  })

  it('moves a source one place, and not past either end', () => {
    expect(moveSource(saved, 'imdb', -1)).toEqual(['tomatoes', 'imdb', 'popcorn', 'metacritic'])
    expect(moveSource(saved, 'tomatoes', -1)).toEqual(saved)
    expect(moveSource(saved, 'metacritic', 1)).toEqual(saved)
  })

  it('adds a ticked source at the end and keeps the last one chosen', () => {
    expect(chooseSource(saved, 'letterboxd', true)).toEqual([...saved, 'letterboxd'])
    expect(chooseSource(saved, 'imdb', true)).toEqual(saved)
    expect(chooseSource(saved, 'popcorn', false)).toEqual(['tomatoes', 'imdb', 'metacritic'])
    expect(chooseSource(['imdb'], 'imdb', false)).toEqual(['imdb'])
  })

  it('knows when the draft is back to what was saved', () => {
    expect(sameOrder(moveSource(moveSource(saved, 'imdb', -1), 'imdb', 1), saved)).toBe(true)
    expect(sameOrder(['imdb', 'tomatoes'], ['tomatoes', 'imdb'])).toBe(false)
  })

  it('previews a movie page’s line in the chosen order', () => {
    expect(previewLine(sourceRows(sources, ['imdb', 'tomatoes']).chosen).map((r) => `${r.label} ${r.display}`)).toEqual(['IMDb 7.8', 'RT 92%'])
  })
})
