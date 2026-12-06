import { createContext, useContext, useSyncExternalStore } from 'react'
import type { LiveChannel, LiveProgramme } from '../../api/liveTV'

/**
 * What the app's own bars show while Live TV draws the picture: none over
 * the whole picture, and the tab bar alone at phone width with the picture
 * pinned at the top. Live TV sets it; the shell reads it.
 */
export type LiveChrome = { top: boolean; foot: boolean }
const shown: LiveChrome = { top: true, foot: true }
let chrome = shown
const listeners = new Set<() => void>()
export function setLiveChrome(next: LiveChrome | undefined) {
  const value = next ?? shown
  if (value.top === chrome.top && value.foot === chrome.foot) return
  chrome = value.top && value.foot ? shown : value
  listeners.forEach((listener) => listener())
}
export function useLiveChrome(): LiveChrome {
  return useSyncExternalStore((change) => { listeners.add(change); return () => { listeners.delete(change) } }, () => chrome)
}

/** What the guide needs from the channel playing while it is open. */
export type LiveGuideLink = {
  /** The channel playing or tuning, if any; the guide marks it Watching. */
  watching?: LiveChannel
  /** What is on it now. */
  programme?: LiveProgramme
  /** The picture lies over the top of the guide's side panel. */
  docked: boolean
  /** The picture is pinned above the guide at phone width, with its own On now and Guide switch. */
  pinned: boolean
  /** Tells the picture the guide drew again, so it can follow its place. */
  moved: () => void
  /** Back to the whole picture of the channel playing. */
  fullPicture: () => void
}
export const LiveGuideContext = createContext<LiveGuideLink | undefined>(undefined)
/** Takes the place in the guide's side panel the picture lies over. */
export const LiveSlotContext = createContext<((element: HTMLElement | null) => void) | undefined>(undefined)
export const useLiveGuide = () => useContext(LiveGuideContext)
/** Links from the guide to a channel carry this, so the picture's Guide button can go Back to it. */
export const fromGuide = { liveFrom: 'guide' } as const
