import { useSyncExternalStore } from 'react'
import { useQuery } from '@tanstack/react-query'
import { qualityById, saveQuality, savedQuality, type Quality } from '../../../src/lib/quality'
import { useSession } from '../../app/hooks'
import { qualityCap, withinCap } from '../../player'
import { currentSource } from '../../session/peerRegistry'
import { meOn } from '../../session/viewer'

// Settings › Playback › Default quality, kept on this TV by the web's own
// savedQuality and saveQuality (the player reads the same), with a listener
// so the group's line and the row change together. Its choices stop at the
// person's highest quality, as the player's Quality does.

const listeners = new Set<() => void>()
let version = 0

function subscribe(l: () => void) {
  listeners.add(l)
  return () => { listeners.delete(l) }
}

export function setDefaultQuality(q: Quality) {
  saveQuality(q)
  version++
  listeners.forEach((l) => l())
}

/**
 * The Default quality for a server at `apiLevel`: Automatic unless one was
 * chosen on this TV, and no higher than the person may play there. What was
 * saved stays as it is, for other servers and for when the limit goes.
 */
export function useDefaultQuality(apiLevel: number): Quality {
  useSyncExternalStore(subscribe, () => version)
  return qualityById(withinCap(savedQuality(apiLevel).id, useQualityCap()), apiLevel)
}

/** The highest quality the person may play on the current server, as a step (API level 38); undefined for any. */
export function useQualityCap(): string | undefined {
  const session = useSession()
  const me = useQuery(meOn(currentSource(session)))
  return qualityCap(me.data?.maxQuality)
}
