import { useLayoutEffect, useRef, type CSSProperties } from 'react'
import { nowAndNext, progress } from '../../../src/lib/liveGuide'
import { useVideoSurface } from '../../app/surface'
import type { LivePlayback, LivePlaybackState } from '../../player'
import { Icon } from '../../ui/Icon'
import { placeholderTone } from '../../ui/tones'
import { pictureLine } from './guideModel'
import { liveBadge } from './livePlayerModel'
import { channelLabel } from './liveWords'

/**
 * The channel being watched, in the guide's corner: the player's own
 * picture, moved there (AVPlay's display rectangle on Samsung, the video
 * element on LG), so it keeps playing and keeps its sound. The page is
 * see-through only in this frame: its shadow is the guide's ground. Under
 * it, the label says what is playing. In the preview, which has no picture,
 * a stand-in fills the frame.
 */
export function GuidePicture({ live, state, preview, now, listings }: { live: LivePlayback; state: LivePlaybackState; preview: boolean; now: number; listings: boolean }) {
  const frame = useRef<HTMLDivElement>(null)
  const channel = state.channel
  const playing = state.phase === 'playing'
  const tuning = state.phase === 'loading' || state.phase === 'tuning'
  const shown = playing || state.holding
  useVideoSurface(!preview && shown)

  // The picture goes where the frame is drawn, and back over the screen when the guide goes.
  useLayoutEffect(() => {
    const el = frame.current
    if (!el) return
    const place = () => {
      const r = el.getBoundingClientRect()
      const w = window.innerWidth || 1, h = window.innerHeight || 1
      live.place({ left: r.left / w, top: r.top / h, width: r.width / w, height: r.height / h })
    }
    place()
    window.addEventListener('resize', place)
    return () => { window.removeEventListener('resize', place); live.place() }
  }, [live])

  if (!channel) return null
  const on = listings ? nowAndNext(channel, now).now : undefined
  const line = pictureLine(on, now)
  const badge = liveBadge({ tuning, paused: state.paused, behind: state.behind })
  const tone = placeholderTone(on?.title ?? channel.name)
  const stand = preview || !shown ? { '--ph-a': tone[0], '--ph-b': tone[1] } as CSSProperties : undefined
  const failed = state.phase === 'ended' || state.phase === 'error' ? state.failure?.title : undefined
  return <aside className="live-pic" aria-label={`Playing: ${channelLabel(channel)}${on ? `, ${on.title}` : ''}. Full screen`}>
    <div ref={frame} className={`live-pic__frame${stand ? ' live-pic__frame--stand' : ''}`} style={stand}>
      {failed ? <span className="live-pic__words">{failed}</span>
        : tuning && !state.holding ? <span className="live-pic__words"><span className="tv-spinner" aria-hidden="true"/>Tuning</span>
          : <span className={`lp-badge live-pic__badge${badge.live ? '' : ' lp-badge--grey'}`}><span className="lp-badge__dot"/>{badge.words}</span>}
      {on && <span className="live-pic__bar" role="img" aria-label={`${Math.round(progress(on, now))}% through`}><i style={{ width: `${progress(on, now)}%` }}/></span>}
    </div>
    <p className="live-pic__label">
      <Icon name="playing" className="live-pic__icon"/>
      <span className="live-pic__text"><b>{channelLabel(channel)}</b>{line && <span> · {line}</span>}</span>
    </p>
  </aside>
}
