// What Stats, a title's page in it and a person's page ask for. Apart from the
// rest of Activity's requests, which other pages use, so that only those pages
// load it.

import { infiniteQueryOptions, keepPreviousData, queryOptions } from '@tanstack/react-query'
import { csvAddress } from './activity'
import { api, unwrap } from './client'
import type { components, operations } from './schema'

export type StatItem = components['schemas']['ActivityStatItem']
export type Cards = components['schemas']['ActivityCards']

type By = 'plays' | 'time'
export type Series = components['schemas']['ActivitySeries'] & { by: By }
/** How plays went, with the days they were asked for, as the last ones stay drawn too. */
export type Playback = components['schemas']['ActivityPlaybackStats'] & { period: number }
/** Which plays: of so many days, of one person or everyone, of one library or all. */
export type Which = { days: number; user?: number; library?: number }

/** As many of each as the server ranks: titles, people and devices. */
export const RANKED = 5

/** A chart's numbers with what they count, as the last ones stay drawn while others are asked for. */
const counting = <T extends object>(by: By, numbers: T) => ({ ...numbers, by })

/**
 * The statistics cards; conversions adds why plays were converted, and compare the same totals for the period before,
 * which only Stats shows. Neither page draws the most streams at once or the newest viewings, so the server isn't
 * asked to find them.
 */
export const cardsQuery = (p: Which & { by: By; conversions?: boolean; compare?: boolean }) =>
  queryOptions({
    queryKey: ['activity', 'cards', p],
    queryFn: async () => unwrap(await api.GET('/api/stats/cards', { params: { query: { ...p, peak: false, recent: false } } })),
    placeholderData: keepPreviousData,
  })

export const seriesQuery = (p: Which & { by: By; split: 'type' | 'mode'; bucket: 'day' | 'month' }) =>
  queryOptions({
    queryKey: ['activity', 'series', p],
    queryFn: async () => counting(p.by, unwrap(await api.GET('/api/stats/series', { params: { query: p } }))),
    placeholderData: keepPreviousData,
  })

export const heatmapQuery = (p: Which & { by: By }) =>
  queryOptions({
    queryKey: ['activity', 'heatmap', p],
    queryFn: async () => counting(p.by, unwrap(await api.GET('/api/stats/heatmap', { params: { query: p } }))),
    placeholderData: keepPreviousData,
  })

/** How plays went: how soon they started, which had trouble and where, and for an admin reading everyone's, how busy the server was. */
export const playbackQuery = (p: Which) =>
  queryOptions({
    queryKey: ['activity', 'playback', p],
    queryFn: async (): Promise<Playback> => ({ ...unwrap(await api.GET('/api/stats/playback', { params: { query: p } })), period: p.days }),
    placeholderData: keepPreviousData,
  })

/** What was watched live, with the days it was asked for. The server keeps a total for each channel and day, and nobody's name. */
export type LiveStats = components['schemas']['StatsLiveTVOutputBody'] & { period: number }

export const liveStatsQuery = (days: number) =>
  queryOptions({
    queryKey: ['activity', 'live-tv', days],
    queryFn: async (): Promise<LiveStats> => ({ ...unwrap(await api.GET('/api/stats/live-tv', { params: { query: { days } } })), period: days }),
    placeholderData: keepPreviousData,
  })

type TitlesQuery = NonNullable<operations['listStatsTitles']['parameters']['query']>
/** Which of the library's titles, and their order: the same for the list, its pages and its CSV. The period and the order are always said. */
export type TitlesAsked = Omit<TitlesQuery, 'cursor' | 'limit'> & { days: number; sort: TitleSort; order: 'asc' | 'desc' }
export type TitleFilter = NonNullable<TitlesQuery['filter']>
export type TitleSort = NonNullable<TitlesQuery['sort']>
/** A page of the list, with what it was asked for, as the last ones stay drawn too. */
export type TitleList = components['schemas']['ActivityTitleList'] & { asked: TitlesAsked }
export type TitleLine = components['schemas']['ActivityTitleLine']
export type TitleDetail = components['schemas']['ActivityTitleDetail']
export type TitleKind = TitleLine['kind']

/** The library's movies and shows with what was watched of each, a page at a time (admins). A search typed on drops the one under way. */
export const titlesQuery = (asked: TitlesAsked) =>
  infiniteQueryOptions({
    queryKey: ['activity', 'titles', asked],
    queryFn: async ({ pageParam, signal }): Promise<TitleList> => ({ ...unwrap(await api.GET('/api/stats/titles', { params: { query: { ...asked, cursor: pageParam || undefined } }, signal })), asked }),
    initialPageParam: '',
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
  })

/** Where the same titles in the same order are downloaded as CSV. */
export const titlesCSV = (asked: TitlesAsked): string => csvAddress('/api/stats/titles.csv', asked)

/** One movie or show: who watched it, how it played and its files (admins). */
export const titleQuery = (kind: TitleKind, id: number) =>
  queryOptions({
    queryKey: ['activity', 'title', kind, id],
    queryFn: async () => unwrap(await api.GET('/api/stats/titles/{kind}/{id}', { params: { path: { kind, id } } })),
  })
