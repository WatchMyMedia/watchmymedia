import { drawable, type ScreenRow } from './screenRows'

// What the Samsung and LG TV app's Home keeps from More to watch, the strip of
// one card from each row that it no longer draws: which rows Home draws, and
// how a TV writes an episode's code. The Android TV and Apple TV apps' own
// pick is held to the cases in moreToWatch.cases.json beside this file.

/**
 * Whether a TV's Home draws a row: what the web draws, and Live TV's row
 * when the TV has a channel to show in it (the web skips that one).
 */
export function homeDrawable(row: ScreenRow, live: boolean): boolean {
  return row.style === 'live' ? live : drawable(row)
}

/** "S03E07" as the TVs write it, "S03 E07"; other lines ("Season 1", "Complete series") as they are. */
export function spacedCode(code: string | undefined): string | undefined {
  const m = code ? /^S(\d+)E(\d+)$/.exec(code) : null
  return m ? `S${m[1]} E${m[2]}` : code || undefined
}
