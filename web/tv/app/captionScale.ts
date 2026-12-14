import { useSyncExternalStore } from 'react'
import { platform } from '../platform/current'

/**
 * The TV's own caption size against the app's Normal (`captionScale` on the
 * platform; 1 where the TV doesn't say), redrawn when the TV's setting
 * changes, as it can while the app is open behind the TV's own menu.
 */
export function useCaptionScale(): number {
  return useSyncExternalStore(platform.onCaptionScaleChange, platform.captionScale)
}
