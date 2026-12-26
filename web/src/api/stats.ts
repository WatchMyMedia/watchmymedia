// What Stats and a person's page ask for. Apart from the rest of Activity's
// requests, which other pages use, so that only those two pages load it.

import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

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
