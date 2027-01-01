import { api, unwrap, type ApiClient } from './client'
import type { SubtitleTrack } from './playback'
import type { components } from './schema'
import type { TimingSaver, TimingTarget } from '../lib/play/subtitleTiming'

/** What the server says about a subtitle's timing, with the track as the caller's next play gets it. */
export type SubtitleCheck = components['schemas']['SubtitleCheck']

const ofTrack = (t: TimingTarget) => ({ path: { id: t.fileId, track: t.trackId }, query: t.v === undefined ? undefined : { v: t.v } })

/**
 * Saves a subtitle track's timing on the server (API level 35): the
 * person's own, or for an admin, everyone's; Reset removes the person's
 * own. Each names the version of the track it was set on, where its address
 * has one. The TV app passes its own client for another server.
 */
export function subtitleTimingSaver(client: () => ApiClient = () => api): TimingSaver {
  return {
    save: async (t, timingMs, everyone) => unwrap(await client().PUT('/api/files/{id}/subtitles/{track}/timing', {
      params: ofTrack(t),
      body: everyone ? { timingMs, everyone: true } : { timingMs },
    })),
    reset: async (t) => unwrap(await client().DELETE('/api/files/{id}/subtitles/{track}/timing', {
      params: ofTrack(t),
    })),
  }
}

/** An admin's Fix timing: checks a track against its file, and serves everyone a corrected copy when it is off (API level 54). */
export async function fixSubtitleTiming(fileId: number, trackId: string): Promise<SubtitleCheck> {
  return unwrap(await api.POST('/api/files/{id}/subtitles/{track}/sync', { params: { path: { id: fileId, track: trackId } } }))
}

/** An admin's Use original timing: serves everyone the track as it came (API level 54). */
export async function originalSubtitleTiming(fileId: number, trackId: string): Promise<SubtitleTrack> {
  return unwrap(await api.PUT('/api/files/{id}/subtitles/{track}/sync', { params: { path: { id: fileId, track: trackId } }, body: { use: 'original' } })).track
}
