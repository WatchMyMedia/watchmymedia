import { describe, expect, it } from 'vitest'
import type { components } from '../../src/api/schema'
import { titleRatings, withLeads } from './ratings'

// The fakes' review scores (?fakes=ratings) cover every case the pages and
// Home's panel draw, worded as the server words them.

type ScreenRow = components['schemas']['ScreenRow']

const labels = (kind: 'movie' | 'show', tmdbId: number) => titleRatings(kind, tmdbId).map((r) => `${r.label} ${r.display}`)

describe('the fakes’ review scores', () => {
  it('give the pages five, four, IMDb’s alone and none', () => {
    expect(labels('movie', 50_101)).toHaveLength(5)
    expect(labels('movie', 50_102)).toEqual(['RT 92%', 'RT Audience 88%', 'IMDb 7.8', 'Metacritic 73'])
    expect(labels('movie', 50_103)).toEqual([expect.stringMatching(/^IMDb \d\.\d$/)])
    expect(labels('movie', 50_104)).toEqual([])
    expect(labels('show', 60_201)).toEqual(['RT 96%', 'RT Audience 91%', 'IMDb 8.4', 'Metacritic 81'])
  })

  it('word each score as the server does, and give shows no Letterboxd', () => {
    expect(titleRatings('movie', 50_101).map((r) => r.spoken.replace(/[\d.]+/, 'N'))).toEqual([
      'Rotten Tomatoes, N percent', 'Rotten Tomatoes audience, N percent', 'IMDb, N out of 10', 'Metacritic, N out of 100', 'Letterboxd, N out of 5',
    ])
    expect(titleRatings('movie', 50_102)[1]).toMatchObject({ name: 'Rotten Tomatoes audience', spoken: 'Rotten Tomatoes audience, 88 percent', score: 88 })
    for (let id = 60_000; id < 60_100; id++) expect(titleRatings('show', id).some((r) => r.source === 'letterboxd')).toBe(false)
  })

  it('lead a row’s titles with their first score, without its votes, and leave the rest alone', () => {
    const item = (id: number) => ({ kind: 'movie' as const, id, tmdbId: 50_000 + id, libraryId: 1, libraryType: 'movie', title: `T${id}`, overview: '', genres: [], hdr: false, addedAt: '', isNew: false, totalSize: 0, watched: false })
    const [row] = withLeads([{ id: 'r', style: 'poster', title: 'Recently added', items: [item(102), item(103), item(104)] } as ScreenRow])
    expect(row.items?.map((i) => i.leadRating?.label)).toEqual(['RT', 'IMDb', undefined])
    expect(row.items?.[0].leadRating).toEqual({ source: 'tomatoes', label: 'RT', name: 'Rotten Tomatoes', display: '92%', spoken: 'Rotten Tomatoes, 92 percent', score: 92 })
  })
})
