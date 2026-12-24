// What Stats and a person's page ask for. Apart from the rest of Activity's
// requests, which other pages use, so that only those two pages load it.

import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type StatItem = components['schemas']['ActivityStatItem']
export type Cards = components['schemas']['ActivityCards']

type By = 'plays' | 'time'
export type Series = components['schemas']['ActivitySeries'] & { by: By }
type StatsParams = { days: number; by: By; user?: number }

/** As many of each as the server ranks: titles, people and devices. */
export const RANKED = 5

/** A chart's numbers with what they count, as the last ones stay drawn while others are asked for. */
const counting = <T extends object>(by: By, numbers: T) => ({ ...numbers, by })

/** The statistics cards; conversions adds why plays were converted, and compare the same totals for the period before, which only Stats shows. */
export const cardsQuery = (p: StatsParams & { conversions?: boolean; compare?: boolean }) =>
  queryOptions({
    queryKey: ['activity', 'cards', p],
    queryFn: async () => unwrap(await api.GET('/api/stats/cards', { params: { query: p } })),
    placeholderData: keepPreviousData,
  })

export const seriesQuery = (p: StatsParams & { split: 'type' | 'mode'; bucket: 'day' | 'month' }) =>
  queryOptions({
    queryKey: ['activity', 'series', p],
    queryFn: async () => counting(p.by, unwrap(await api.GET('/api/stats/series', { params: { query: { days: p.days, by: p.by, split: p.split, bucket: p.bucket, user: p.user } } }))),
    placeholderData: keepPreviousData,
  })

export const heatmapQuery = (p: { days: number; by: By; user?: number }) =>
  queryOptions({
    queryKey: ['activity', 'heatmap', p],
    queryFn: async () => counting(p.by, unwrap(await api.GET('/api/stats/heatmap', { params: { query: p } }))),
    placeholderData: keepPreviousData,
  })
