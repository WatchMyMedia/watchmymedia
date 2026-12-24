import type { operations } from '../api/schema'

// The parts of the server's log and the areas in them, by name. They are apart
// from the log's other words because more than its page reads them: the address
// is checked against the parts, and a viewing's page has a play's own lines.

export type LogPart = NonNullable<NonNullable<operations['listLogLines']['parameters']['query']>['part']>

/** What each part is called, in the order they are offered. A part the server gains fails the build until it is named here. */
export const PART_NAMES: Record<LogPart, string> = {
  everything: 'Everything',
  playback: 'Playback',
  'live-tv': 'Live TV',
  library: 'Library',
  'sign-in': 'Signing in',
  workers: 'Workers',
}

/** What in the server wrote a line, as a log's narrow column has it: a jump by the word a viewing's timeline has for it. */
export const areaWords = (area: string) => (area === 'seek' ? 'jump' : area.replaceAll('-', ' '))
