// Viewings of made-up shows for the tests of the words around them. Nothing in
// the app imports this.

import type { Told } from '../lib/oneViewing'
import type { Viewing } from '../lib/viewings'

export const MIN = 60_000
export const now = new Date(2026, 11, 23, 18, 0)
export const at = (hour: number, minute = 0, day = 23) => new Date(2026, 11, day, hour, minute).toISOString()

let id = 0
/** A viewing of an episode of Harbour Lights by Sam, over with as it says. */
export function viewing(over: Partial<Omit<Viewing, 'item'>> & { season?: number; episode?: number; item?: Partial<Viewing['item']> } = {}): Viewing {
  const { season = 2, episode = 1, item, ...rest } = over
  id++
  return {
    id,
    groupId: id,
    groupCount: 1,
    groupStartedAt: rest.startedAt ?? at(15, 40),
    startedAt: at(15, 40),
    stoppedAt: at(16, 27),
    positionMs: 46 * MIN,
    durationMs: 47 * MIN,
    playedMs: 47 * MIN,
    pausedMs: 0,
    percent: 98,
    completed: true,
    endReason: 'ended',
    mode: 'direct',
    network: 'local',
    user: { id: 2, name: 'Sam' },
    device: { id: 1, name: 'Living Room TV' },
    item: { type: 'episode', title: 'Low Tide', showTitle: 'Harbour Lights', showId: 9, seasonNumber: season, episodeNumber: episode, ...item },
    ...rest,
  } as Viewing
}

/** A sitting’s stream, converted, from where it started. */
export const stream = (startPositionMs: number, over = {}) => ({ startPositionMs, bytesSent: 0, bufferingMs: 0, stream: { mode: 'transcode', quality: 'auto', reasons: ['bitrate 14 Mbps exceeds 8 Mbps'], step: '720', ...over } }) as unknown as Viewing['detail']

/** Paper Kites, stopped part-way in two sittings, away from home. */
const kites = { item: { title: 'Tailwind', showTitle: 'Paper Kites', showId: 4 }, season: 1, episode: 7, completed: false, durationMs: 44 * MIN, mode: 'transcode', network: 'remote', device: { name: 'Kitchen iPad' }, user: { id: 5, name: 'Leo' } } as const
export const sittings = [
  viewing({ ...kites, startedAt: at(16, 48), stoppedAt: at(16, 56), positionMs: 7.66 * MIN + 400, playedMs: 8 * MIN, endReason: 'closed', detail: stream(0) }),
  viewing({ ...kites, startedAt: at(17, 2), stoppedAt: at(17, 6), positionMs: 12 * MIN + 5_000, playedMs: 3 * MIN, endReason: 'stopped', detail: stream(7 * MIN + 35_000) }),
]
/** Those two as History lists them: one viewing. */
export const stopped = viewing({ ...kites, startedAt: at(17, 2), groupStartedAt: at(16, 48), stoppedAt: at(17, 6), positionMs: 12 * MIN + 5_000, playedMs: 11 * MIN, percent: 27.4, groupCount: 2 })

/** The two from before the server kept their middles: a start and a stop each, and no word on waits. */
export const before: Told = { items: sittings }

type Event = NonNullable<Told['events']>[number]
/** What the second sitting did, where the server kept it: a jump ahead, which it waited 14 s after. */
const jumped: Event[] = [
  { playId: sittings[1].id, kind: 'jump', at: at(17, 3), positionMs: 8 * MIN, toMs: 550_000 },
  { playId: sittings[1].id, kind: 'wait', at: at(17, 3), positionMs: 550_000, waitedMs: 14_000, afterJumpMs: 400, counted: true },
]
/** The same two with everything kept. */
export const told: Told = {
  items: [
    { ...sittings[0], waits: 0, waitedMs: 0, startupMs: 3_100 },
    { ...sittings[1], waits: 1, waitedMs: 14_000, startupMs: 1_200, trouble: true },
  ],
  waits: 1,
  waitedMs: 14_000,
  startupMs: 4_300,
  trouble: true,
  events: jumped,
}
/** One sitting with things that happened in it, in the order given; its waits are counted from them. */
export function one(events: Omit<Event, 'playId' | 'at'>[], over: Parameters<typeof viewing>[0] = {}): Told {
  const counted = events.filter((e) => e.kind === 'wait' && e.counted)
  const sum = { waits: counted.length, waitedMs: counted.reduce((n, e) => n + (e.waitedMs ?? 0), 0) }
  const sitting = viewing({ detail: stream(0), ...sum, ...over })
  return { items: [sitting], ...sum, events: events.map((e, i) => ({ playId: sitting.id, at: at(15, 41 + i), ...e })) }
}
