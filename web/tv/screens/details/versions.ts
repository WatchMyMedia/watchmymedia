import type { components } from '../../../src/api/schema'

// Which versions a title has and which one its page uses, the same for a
// movie and for an episode on one server: Play, Resume and Start over play
// it, and Audio and subtitles and File details describe it.

type MediaFile = components['schemas']['MediaFile']

/** The versions a title can play: its files on disk, the default first, as the server lists them. */
export function presentVersions<F extends Pick<MediaFile, 'status'>>(files: readonly F[]): F[] {
  return files.filter((f) => f.status === 'present')
}

/**
 * A title's versions, the one Resume plays (the version the saved position
 * is on, else the first) and the one chosen: the one picked in Choose a
 * version while it is still on disk, else Resume's.
 */
export function versionChoice<F extends Pick<MediaFile, 'id' | 'status'>>(files: readonly F[], savedFileId?: number, pickedId?: number): { versions: F[]; resume?: F; chosen?: F } {
  const versions = presentVersions(files)
  const resume = versions.find((v) => v.id === savedFileId) ?? versions[0]
  const chosen = versions.find((v) => v.id === pickedId) ?? resume
  return { versions, resume, chosen }
}
