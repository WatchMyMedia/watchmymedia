// A made-up server's log for tests of the page that shows it. Nothing in the
// app imports this.

import type { LogFound, LogLine, LogState } from '../lib/logWords'
import { ago } from './household'

export const thaw = { playId: 900, groupId: 88, person: 'Sam', deviceName: 'Sam’s iPhone', type: 'movie', title: 'The Long Thaw' } as const

let next = 1000
/** One line, an ordinary one of a play unless said otherwise. */
export function logLine(over: Partial<LogLine> = {}): LogLine {
  return { id: over.id ?? ++next, at: ago(1), level: 'info', part: 'playback', area: 'serve', source: 'server', text: 'sent as it is', ...over }
}

let things = 0
/** One thing found, a part of a video unless said otherwise. */
export function foundThing(over: Partial<LogFound> = {}): LogFound {
  return { id: over.id ?? ++things, kind: 'part-failed', severity: 'error', title: 'A part of the video could not be made', text: 'ffmpeg stopped with code 1', firstAt: ago(5), lastAt: ago(5), times: 1, lines: 38, ...over }
}

/** Detailed logging on since an hour ago for most of another, or off. */
export function logState(on: boolean, over: Partial<LogState> = {}): LogState {
  return {
    detailed: { on, parts: ['playback', 'live-tv'], lines: on ? 1284 : 0, found: 0, appsSending: 0, ...(on && { since: ago(18), until: ago(-42) }) },
    kept: { usualDays: 14, usualLines: 20000, detailedDays: 7, detailedLines: 100000 },
    ...over,
  }
}

export const macbook = { name: 'Robin’s MacBook', hint: 'k3fa', madeBy: 'Robin', madeAt: ago(10) }
