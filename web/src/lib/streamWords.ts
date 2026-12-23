import type { components } from '../api/schema'
import { rateWords, waitWords } from './activityWords'
import { plural } from './format'
import { higherStep } from './play/recovery'
import { QUALITIES } from './quality'
import { timeOfDay } from './timeOfDay'

// A stream's numbers as label and value: its quality, what Automatic changed,
// and what the player measured. They sit one press away, in Stream details.

type LivePlay = components['schemas']['ActivityLivePlay']
type PlayAuto = components['schemas']['ActivityPlayAuto']

/** "720p · 4 Mbps" for a quality step, as the player's menu names it. */
function qualityLabel(id?: string): string {
  if (!id || id === 'original') return 'Original'
  return QUALITIES.find((q) => q.id === id)?.label ?? `${id}p`
}

/** A play's quality: a fixed step, or Automatic and the step it is at. */
export function streamQuality(quality: string | undefined, auto?: PlayAuto): string {
  if (quality !== 'auto') return qualityLabel(quality)
  return `Automatic · ${qualityLabel(auto?.step)}${auto?.floor ? ', the lowest, and still stalling' : ''}`
}

/** Automatic's confirmed changes and in-flight outcomes as detail rows. */
export function autoRows(auto?: PlayAuto): [string, string][] {
  if (!auto) return []
  return auto.switches.map((s) => {
    const at = timeOfDay(Date.parse(s.at))
    const step = `${qualityLabel(s.from)} → ${qualityLabel(s.to)} at ${at} (${s.reason})`
    if (!auto.on) return ['Automatic', `would have lowered ${step}`]
    const direction = higherStep(s.from, s.to) ? 'Raised' : 'Lowered'
    const status = s.outcome === 'proposed' ? 'Proposed' : s.outcome === 'failed' ? 'Failed' : s.outcome === 'canceled' ? 'Canceled' : direction
    return [status, step]
  })
}

/** What converts the picture, by its ffmpeg name: a play whose picture is sent as it is needs none, sound converted or not. */
export const encoderWords = (mode: string, encoder: string | undefined) => (mode === 'transcode' && encoder) || 'Not needed'

/** What the player measured: "Started in 3.1 s · 1 wait, 4 s", its link and Automatic's estimate of it. */
export function connectionRows(p: Pick<LivePlay, 'throughput' | 'stalls' | 'stallMs' | 'startupMs' | 'auto'>): [string, string][] {
  const { throughput = 0, stalls, stallMs = 0, startupMs = 0 } = p
  const estimate = p.auto?.estimate ?? 0
  const parts = [
    startupMs > 0 ? `started in ${waitWords(startupMs)}` : '',
    // Nothing said of waits isn't the same as none.
    stalls === undefined ? '' : stalls ? `${plural(stalls, 'wait')}, ${waitWords(stallMs)}` : 'no waits',
    throughput > 0 ? `${rateWords(throughput)} measured by the player` : '',
    estimate > 0 && estimate !== throughput ? `${rateWords(estimate)} estimated` : '',
  ].filter(Boolean)
  const line = parts.join(' · ')
  return line ? [['Connection', line.charAt(0).toUpperCase() + line.slice(1)]] : []
}
