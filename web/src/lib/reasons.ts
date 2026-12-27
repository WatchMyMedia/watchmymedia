import type { Reason } from '../api/activity'

/** Why a viewing was converted, in words: a line of Stats, and the filter it opens History with. */
export const REASONS: Record<Reason, string> = {
  'video-format': 'The device can’t play the video’s format',
  resolution: 'The picture is bigger than the device takes',
  bitrate: 'More data than the device takes',
  smaller: 'Sent smaller, chosen or for the connection',
  'audio-format': 'The device can’t play the sound’s format',
  'audio-channels': 'More sound channels than the device takes',
  'audio-track': 'Another sound track was chosen',
  container: 'The device can’t open the file type',
  subtitles: 'Subtitles drawn into the picture',
  'sound-settings': 'Boost dialogue or Reduce loud sounds',
  other: 'Another reason',
}

/** Whether a reason is one with words, and so one History can be narrowed by. */
export const isReason = (reason: string): reason is Reason => Object.hasOwn(REASONS, reason)

/** Why a device's viewings are converted, as the start of a sentence. */
export const WHY: Record<Exclude<Reason, 'other'>, (device: string) => string> = {
  'video-format': (d) => `${d} can’t play the video’s format`,
  resolution: (d) => `The picture is bigger than ${d} takes`,
  bitrate: (d) => `The files need more data than ${d} takes`,
  smaller: () => 'A smaller picture was chosen, or the connection needed one',
  'audio-format': (d) => `${d} can’t play the sound’s format`,
  'audio-channels': (d) => `The sound has more channels than ${d} takes`,
  'audio-track': () => 'Another sound track was chosen',
  container: (d) => `${d} can’t open the file type`,
  subtitles: () => 'Subtitles were drawn into the picture',
  'sound-settings': () => 'Boost dialogue or Reduce loud sounds was on',
}
