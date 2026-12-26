import type { LivePlay } from '../../api/activity'
import { itemLink, itemShort } from '../../lib/titles'
import { soFarWords } from '../../lib/activityWords'
import { useLiveNow } from './useLiveNow'

/** What someone is watching now: a title and how far in, or a channel. */
export type WatchingNow = {
  title: string
  live: boolean
  /** Its page: the title's, or the channel. */
  link?: NonNullable<ReturnType<typeof itemLink>> | { to: '/live-tv/watch/$channelId'; params: { channelId: string } }
  /** "on Living Room TV, 18 of 48 min in". */
  where: string
}

const playing = (p: LivePlay): WatchingNow => ({ title: itemShort(p.item), live: false, link: itemLink(p.item) ?? undefined, where: [p.device.name && `on ${p.device.name}`, soFarWords(p.positionMs, p.durationMs)].filter(Boolean).join(', ') })

/** What each person is watching now. */
export function useWatchingNow(): (userId: number) => WatchingNow | undefined {
  const { plays, sessions } = useLiveNow()
  return (userId) => {
    const play = plays.find((p) => p.user.id === userId)
    if (play) return playing(play)
    const session = sessions.find((s) => s.userId === userId)
    if (!session) return undefined
    const { channel } = session
    return { title: [[channel.number, channel.name].filter(Boolean).join(' '), channel.now?.title].filter(Boolean).join(' · '), live: true, link: { to: '/live-tv/watch/$channelId', params: { channelId: channel.id } }, where: session.clientName && `on ${session.clientName}` }
  }
}

/** What is playing now on any of these devices, from the library: a channel says only its player's name. */
export function useWatchingOn(): (devices: readonly number[]) => WatchingNow | undefined {
  const { plays } = useLiveNow()
  return (devices) => {
    const play = plays.find((p) => p.device.id !== undefined && devices.includes(p.device.id))
    return play && playing(play)
  }
}
