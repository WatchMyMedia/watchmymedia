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
  stopReason,
} from './ratingsSettings'

type Source = components['schemas']['RatingSource']
type Overview = components['schemas']['RatingsOverview']

const now = Date.parse('2026-12-07T12:00:00Z')
const at = (minutes: number) => new Date(now + minutes * 60_000).toISOString()
/** A source as the server sends it: its example score worded in full, and a note where it doesn't score everything. */
const src = (source: string, label: string, name: string, display: string, spoken: string, titles: number, chosen = false, note?: string): Source =>
  ({ source, label, name, example: { source, label, name, display, spoken, score: 0 }, titles, chosen, ...(note ? { note } : {}) })
const sources: Source[] = [
  src('tomatoes', 'RT', 'Rotten Tomatoes', '92%', 'Rotten Tomatoes, 92 percent', 2984, true),
  src('popcorn', 'RT Audience', 'Rotten Tomatoes Audience', '88%', 'Rotten Tomatoes audience, 88 percent', 3021, true),
  src('imdb', 'IMDb', 'IMDb', '7.8', 'IMDb, 7.8 out of 10', 3206, true),
  src('metacritic', 'Metacritic', 'Metacritic', '73', 'Metacritic, 73 out of 100', 1874, true),
  src('letterboxd', 'Letterboxd', 'Letterboxd', '4.1', 'Letterboxd, 4.1 out of 5', 2611, false, 'films only'),
  src('trakt', 'Trakt', 'Trakt', '81%', 'Trakt, 81 percent', 0),
]
const overview = (over: Partial<Overview> = {}): Overview => ({ sources, titles: 3400, titlesWithScores: 3212, titlesMissing: 188, fetching: false, lastFetchAt: at(-12), lastFetchTitles: 4, nextFetchAt: at(120), nextFetchTitles: 21, requestsLeft: 912, requestsPerDay: 1000, ...over })
const keyed = { listsMdblistConfigured: true, ratingsEnabled: true }

describe('where review scores stand', () => {
  it('needs a key first, and the key MDBList accepts', () => {
    expect(ratingsState({ ratingsEnabled: true }, overview())).toBe('nokey')
    expect(ratingsState({ ...keyed, listsMdblistKeyRefused: true }, overview())).toBe('refused')
    expect(ratingsState(keyed, overview({ lastError: 'MDBList refused the key', lastErrorKind: 'refused' }))).toBe('refused')
  })

  it('is off until an admin turns it on', () => {
    expect(ratingsState({ listsMdblistConfigured: true }, overview())).toBe('off')
    expect(ratingsState({ ...keyed, ratingsEnabled: false }, overview())).toBe('off')
  })

  it('waits for MDBList once the day’s requests are spent, and says when a fetch failed', () => {
    expect(ratingsState(keyed, overview({ requestsLeft: 0, lastError: 'MDBList’s daily limit is used up', lastErrorKind: 'limit' }))).toBe('limit')
    expect(ratingsState(keyed, overview({ lastError: 'MDBList didn’t answer', lastErrorKind: 'unreachable' }))).toBe('failed')
    expect(ratingsState(keyed, overview({ lastError: 'MDBList answered with an error', lastErrorKind: 'other' }))).toBe('failed')
  })

  it('is fetching while the server says so, and on otherwise', () => {
    expect(ratingsState(keyed, overview({ fetching: true }))).toBe('fetching')
    expect(ratingsState(keyed, overview({ nextFetchAt: at(-5) }))).toBe('on')
    expect(ratingsState(keyed, overview())).toBe('on')
    expect(ratingsState(keyed, undefined)).toBe('on')
  })
})

describe('what the page says', () => {
  it('banners a stop in the server’s words, and what comes next', () => {
    expect(ratingsBanner('limit', 'MDBList’s daily limit is used up; scores are fetched again after midnight UTC')).toEqual({
      tone: 'warn',
      title: 'MDBList’s daily limit is used up',
      body: 'Scores are fetched again after midnight UTC. Titles keep the scores they have; lists still refresh, from the requests set aside for them.',
    })
    expect(ratingsBanner('limit', 'MDBList requests left today are kept for lists; scores are fetched again at 15:04 UTC')?.body).toMatch(/^Scores are fetched again at 15:04 UTC\. /)
    expect(ratingsBanner('refused', 'MDBList refused the key')).toEqual({
      tone: 'err',
      title: 'MDBList refused the key',
      body: 'Titles keep the scores they have, and nothing is fetched until MDBList accepts a key. Replace the key to carry on.',
    })
    expect(ratingsBanner('refused')?.title).toBe('MDBList refused the key')
    expect(ratingsBanner('failed', 'Couldn’t reach MDBList; scores are fetched again later')?.body).toBe('Couldn’t reach MDBList. Scores are fetched again later. Titles keep the scores they have.')
    expect(ratingsBanner('on')).toBeNull()
    expect(ratingsBanner('off')).toBeNull()
  })

  it('splits the server’s reason into what happened and what comes next', () => {
    expect(stopReason('MDBList refused the key')).toEqual({ head: 'MDBList refused the key', rest: '' })
    expect(stopReason('MDBList asked for fewer requests; scores are fetched again shortly.')).toEqual({ head: 'MDBList asked for fewer requests', rest: 'scores are fetched again shortly' })
    expect(stopReason(undefined)).toEqual({ head: '', rest: '' })
  })

  it('says how fetching is going', () => {
    expect(ratingsStatus('on', overview(), now)).toEqual([
      { label: 'Titles with scores', value: '3,212 of 3,400 · MDBList has none for 188' },
      { label: 'Last fetch', value: '12 min ago, 4 titles' },
      { label: 'Next fetch', value: 'In 2 h, 21 titles due again' },
      { label: 'MDBList requests today', value: '912 of 1,000 left' },
    ])
    expect(ratingsStatus('fetching', overview({ fetching: true, titlesWithScores: 1240, lastFetchAt: at(0), nextFetchAt: at(0), requestsLeft: 981 }), now).map((r) => r.value)).toEqual([
      '1,240 of 3,400 so far',
      'Now',
      'Carries on until every title has been asked for',
      '981 of 1,000 left',
    ])
  })

  it('says when and why fetching stopped on the Last fetch line, and when it starts again', () => {
    const limit = ratingsStatus('limit', overview({ lastFetchAt: at(-300), nextFetchAt: at(7 * 60), requestsLeft: 0, lastError: 'MDBList’s daily limit is used up; scores are fetched again after midnight UTC', lastErrorKind: 'limit', lastErrorAt: at(-120) }), now)
    expect(limit.slice(1)).toEqual([
      { label: 'Last fetch', value: 'Stopped 2 h ago: MDBList’s daily limit is used up', tone: 'warn' },
      { label: 'Next fetch', value: 'In 7 h, 21 titles due again' },
      { label: 'MDBList requests today', value: '0 of 1,000 left' },
    ])
    const refused = ratingsStatus('refused', overview({ lastFetchAt: at(-300), lastError: 'MDBList refused the key', lastErrorKind: 'refused', lastErrorAt: at(-180) }), now)
    expect(refused.map((r) => r.value).slice(1)).toEqual(['Failed 3 h ago: MDBList refused the key', 'Once MDBList accepts a key', '—'])
    expect(refused[1].tone).toBe('err')
    // The key's setting can say refused before a fetch has failed: no time to give.
    expect(ratingsStatus('refused', overview({ lastFetchAt: at(-180) }), now)[1].value).toBe('Failed: MDBList refused the key')
    const failed = ratingsStatus('failed', overview({ lastFetchAt: at(-60), lastError: 'Couldn’t reach MDBList; scores are fetched again later', lastErrorKind: 'unreachable', lastErrorAt: at(-13) }), now)
    expect(failed[1]).toEqual({ label: 'Last fetch', value: 'Failed 13 min ago: Couldn’t reach MDBList', tone: 'warn' })
    expect(ratingsStatus('on', overview({ lastFetchAt: undefined }), now)[1].value).toBe('Not yet')
    expect(ratingsStatus('on', overview(), now)[1]).toEqual({ label: 'Last fetch', value: '12 min ago, 4 titles' })
  })

  it('leaves out what the server doesn’t say', () => {
    const bare = ratingsStatus('on', overview({ titlesMissing: 0, lastFetchTitles: undefined, nextFetchTitles: undefined, requestsPerDay: undefined }), now)
    expect(bare.map((r) => r.value)).toEqual(['3,212 of 3,400', '12 min ago', 'In 2 h', '912 left'])
    expect(ratingsStatus('on', overview({ titlesMissing: 1, lastFetchTitles: 1, nextFetchTitles: 1 }), now).map((r) => r.value).slice(0, 3)).toEqual([
      '3,212 of 3,400 · MDBList has none for 1',
      '12 min ago, 1 title',
      'In 2 h, 1 title due again',
    ])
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

  it('previews a movie page’s line in the chosen order, in the server’s words', () => {
    const line = previewLine(sourceRows(sources, ['imdb', 'tomatoes']).chosen)
    expect(line.map((r) => `${r.label} ${r.display}`)).toEqual(['IMDb 7.8', 'RT 92%'])
    expect(line.map((r) => r.spoken)).toEqual(['IMDb, 7.8 out of 10', 'Rotten Tomatoes, 92 percent'])
  })
})
