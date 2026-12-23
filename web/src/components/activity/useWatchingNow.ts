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
  deviceId?: number
}

/** What each person is watching now. */
export function useWatchingNow(): (userId: number) => WatchingNow | undefined {
  const { plays, sessions } = useLiveNow()
  return (userId) => {
    const play = plays.find((p) => p.user.id === userId)
    if (play)
      return { title: itemShort(play.item), live: false, link: itemLink(play.item) ?? undefined, where: [play.device.name && `on ${play.device.name}`, soFarWords(play.positionMs, play.durationMs)].filter(Boolean).join(', '), deviceId: play.device.id }
    const session = sessions.find((s) => s.userId === userId)
    if (!session) return undefined
    const { channel } = session
    return { title: [[channel.number, channel.name].filter(Boolean).join(' '), channel.now?.title].filter(Boolean).join(' · '), live: true, link: { to: '/live-tv/watch/$channelId', params: { channelId: channel.id } }, where: session.clientName && `on ${session.clientName}` }
  }
}
