import { useEffect, useRef, useState } from 'react'
import Hls, { type ErrorData } from 'hls.js'
import type { LiveSession } from '../../api/liveTV'
import type { LiveTVController } from '../../lib/liveTVController'
import { liveEdge } from '../../lib/liveTV'
import { prefersNativeHls } from '../../lib/airplay'
import { failureRoute, observedRendition } from '../../lib/play/adaptive'
import { hlsFault, hlsRetried, videoFault } from '../../lib/play/playerEvents'
import { TransferMeter } from '../../lib/play/recovery'
import { StallMeter, bufferedAhead } from '../../lib/play/rules'
import { Icon } from '../Icon'

export type VideoState = { paused: boolean; behind: boolean; behindSeconds: number; bufferedSeconds: number; muted: boolean; volume: number; height?: number }

/**
 * One live session's picture. During a change of channel two play at once:
 * the channel being left on top (`shown`), and the new one behind it, muted,
 * until its first frame (`onPlaying`), when the two swap. Only the one shown
 * reports its state to the controls.
 */
export function LiveVideo({ session, controller, shown, volume, muted, onState, onPlaying, register }: {
  session: LiveSession
  controller: LiveTVController
  shown: boolean
  volume: number
  muted: boolean
  onState: (state: VideoState) => void
  onPlaying?: (id: string) => void
  register?: (id: string, element: HTMLVideoElement | null) => void
}) {
  const videoRef = useRef<HTMLVideoElement>(null)
  const [blocked, setBlocked] = useState(false)
  const sourceURL = session.automatic && session.directive?.url ? session.directive.url : session.url
  const switchGeneration = session.automatic ? session.directive?.generation : undefined
  const offered = session.directive ? session.directive.adaptive : session.adaptive
  const adaptiveRef = useRef(offered)
  useEffect(() => { adaptiveRef.current = offered }, [offered])
  const generationRef = useRef(switchGeneration)
  useEffect(() => { generationRef.current = switchGeneration }, [switchGeneration])
  // The level chosen here, kept for the next channel's picture.
  const volumeRef = useRef(volume)
  useEffect(() => {
    volumeRef.current = volume
    if (videoRef.current) videoRef.current.volume = volume
  }, [volume])
  // The picture behind stays silent until it shows.
  const mutedRef = useRef(muted || !shown)
  useEffect(() => {
    mutedRef.current = muted || !shown
    if (videoRef.current) videoRef.current.muted = mutedRef.current
  }, [muted, shown])
  const report = useRef<((state: VideoState) => void) | undefined>(undefined)
  const refresh = useRef<() => void>(() => undefined)
  useEffect(() => {
    report.current = shown ? onState : undefined
    if (shown) refresh.current()
  }, [shown, onState])
  const playingRef = useRef(onPlaying)
  useEffect(() => { playingRef.current = onPlaying }, [onPlaying])
  useEffect(() => {
    register?.(session.id, videoRef.current)
    return () => register?.(session.id, null)
  }, [register, session.id])

  useEffect(() => {
    const element = videoRef.current
    if (!element) return
    element.volume = volumeRef.current
    element.muted = mutedRef.current
    let active = true
    let hls: Hls | undefined
    const meter = new TransferMeter()
    let hasPlayed = false
    let waiting = false
    // Rebuffers for Automatic: Go live and a resume bring buffering of their own, which isn't one.
    const stalls = new StallMeter()
    let frameConfirmed = false
    let observed: ReturnType<typeof observedRendition>
    const firstFrame = () => {
      const generation = generationRef.current
      if (!active || frameConfirmed || !generation) return
      frameConfirmed = true
      controller.settleOutput(session.id, generation, false)
    }
    const measure = (state: 'playing' | 'paused' | 'buffering') => {
      const transfer = meter.read(performance.now())
      controller.reportPlayback(session.id, {
        state, ...observed, bufferedMs: Math.round(bufferedAhead(element.buffered, element.currentTime) * 1000),
        throughputBps: transfer?.throughputBps, throughputAgeMs: transfer?.throughputAgeMs, stalls: stalls.report(Date.now()).stalls,
      })
    }
    const describe = (): VideoState => {
      const end = element.seekable.length ? element.seekable.end(element.seekable.length - 1) : element.currentTime
      const start = element.seekable.length ? element.seekable.start(0) : end
      return { paused: element.paused, behind: end - element.currentTime > 7, behindSeconds: Math.max(0, liveEdge(start, end) - element.currentTime), bufferedSeconds: bufferedAhead(element.buffered, element.currentTime), muted: element.muted, volume: element.volume, height: observed?.renditionHeight }
    }
    refresh.current = () => report.current?.(describe())
    const update = () => {
      report.current?.(describe())
      measure(element.paused ? 'paused' : waiting ? 'buffering' : 'playing')
    }
    const play = () => {
      hasPlayed = true; waiting = false; stalls.playing(Date.now()); setBlocked(false); controller.setPaused(session.id, false); update()
      playingRef.current?.(session.id)
      if (generationRef.current && typeof element.requestVideoFrameCallback === 'function') element.requestVideoFrameCallback(firstFrame)
    }
    const pause = () => { stalls.paused(Date.now()); controller.setPaused(session.id, true); measure('paused'); update() }
    const stall = () => { stalls.waiting(Date.now()); waiting = true; measure('buffering') }
    const seeking = () => stalls.excuse()
    // HAVE_FUTURE_DATA: it landed in what is buffered.
    const seeked = () => { if (!element.paused && element.readyState >= 3) stalls.settled(Date.now()) }
    const frameFallback = () => { if (typeof element.requestVideoFrameCallback !== 'function' && hasPlayed && element.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) firstFrame() }
    let failurePending = false
    const failed = (data?: ErrorData) => {
      if (!active || failurePending) return
      failurePending = true
      const route = failureRoute(!!generationRef.current, !!adaptiveRef.current)
      // Until another stream comes the picture goes on with what it has, and the video says when that ends.
      controller.eventsOf(session.id)?.error(data ? hlsFault(data) : videoFault(element.error), route === 'fail' ? 'stopped' : 'retried')
      if (route === 'switch' && generationRef.current) { controller.settleOutput(session.id, generationRef.current, true); return }
      if (route === 'family') { controller.reportPlayback(session.id, { state: "buffering", adaptiveFailed: true }); void controller.poll(true); return }
      // A removed playlist can mean an admin stopped this viewer, or that this
      // is the channel being left, which the server ends once the new one is
      // read. Fetch the authoritative reason before turning a media error
      // into an encoder error; a session no longer the one picked is ignored.
      void controller.poll(false).then(() => {
        const current = controller.getSnapshot()
        if (active && current.session?.id === session.id && (current.phase === 'playing' || current.phase === 'tuning')) void controller.abandon(session.id, 'encoder_failed')
      })
    }
    const elementFailed = () => failed()
    const begin = () => { void element.play().catch((error: unknown) => { if (active && error instanceof DOMException && error.name === 'NotAllowedError') { setBlocked(true); controller.untimed(session.id); controller.setPaused(session.id, true) } }) }
    element.addEventListener('playing', play); element.addEventListener('pause', pause); element.addEventListener('waiting', stall); element.addEventListener('seeking', seeking); element.addEventListener('seeked', seeked); element.addEventListener('timeupdate', update); element.addEventListener('timeupdate', frameFallback); element.addEventListener('progress', update); element.addEventListener('volumechange', update); element.addEventListener('error', elementFailed)
    if (prefersNativeHls() && element.canPlayType('application/vnd.apple.mpegurl')) { element.src = sourceURL; element.addEventListener('loadedmetadata', begin, { once: true }) }
    else if (Hls.isSupported()) {
      hls = new Hls({ liveSyncDurationCount: 3, maxLiveSyncPlaybackRate: 1, maxBufferLength: 30, backBufferLength: 10 })
      hls.on(Hls.Events.ERROR, (_event, data) => {
        if (data.fatal) failed(data)
        else if (hls) hlsRetried(controller.eventsOf(session.id), hls, Hls.Events, data)
      })
      hls.on(Hls.Events.MANIFEST_PARSED, begin)
      const observe = () => {
        if (active && element.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) {
          const before = observed?.renditionHeight
          observed = observedRendition(adaptiveRef.current, element.videoHeight)
          controller.eventsOf(session.id)?.quality(before, observed?.renditionHeight)
          update()
        }
      }
      hls.on(Hls.Events.FRAG_CHANGED, observe)
      element.addEventListener('resize', observe)
      hls.on(Hls.Events.DESTROYING, () => element.removeEventListener('resize', observe))
      hls.on(Hls.Events.FRAG_LOADED, (_event, data) => {
        const stats = data.part?.stats ?? data.frag.stats
        if (data.frag.type === 'main' && data.frag.sn !== 'initSegment') meter.record(stats.loaded, stats.loading.first, stats.loading.end)
        measure(waiting ? 'buffering' : 'playing')
      })
      hls.loadSource(sourceURL); hls.attachMedia(element)
    } else if (element.canPlayType('application/vnd.apple.mpegurl')) { element.src = sourceURL; element.addEventListener('loadedmetadata', begin, { once: true }) }
    else void controller.stop('This browser cannot play live HLS video.')
    return () => {
      active = false
      refresh.current = () => undefined
      element.removeEventListener('playing', play); element.removeEventListener('pause', pause); element.removeEventListener('waiting', stall); element.removeEventListener('seeking', seeking); element.removeEventListener('seeked', seeked); element.removeEventListener('timeupdate', update); element.removeEventListener('timeupdate', frameFallback); element.removeEventListener('progress', update); element.removeEventListener('volumechange', update); element.removeEventListener('error', elementFailed); element.removeEventListener('loadedmetadata', begin)
      hls?.destroy(); element.pause(); element.removeAttribute('src'); element.load()
    }
  }, [session.id, sourceURL, controller])
  return <>
    <video ref={videoRef} playsInline disableRemotePlayback x-webkit-airplay="deny" aria-hidden={!shown || undefined}
      className={`absolute inset-0 h-full w-full object-contain ${shown ? 'z-[1]' : 'opacity-0'}`} aria-label={`${session.channel.number} ${session.channel.name} live broadcast`} />
    {blocked && shown && <div className="absolute inset-0 z-[2] grid place-items-center"><button type="button" onClick={() => { controller.noteInput(); void videoRef.current?.play().catch(() => setBlocked(true)) }} className="btn btn-primary btn-lg min-h-14 rounded-full px-8 text-lg"><Icon name="play" size={20} />Play channel</button></div>}
  </>
}
