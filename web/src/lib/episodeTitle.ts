// TMDB names an episode "Episode 3" until it has a title of its own. A line
// that already gives the number would then say it twice ("Season 3 ·
// Episode 3 · Episode 3"), so lines that put a title beside its number take
// it from here.
const NUMBERED = /^episode\s+0*(\d+)$/i

/**
 * The episode's own title: '' when it has none, or when it only says
 * "Episode N" for its own number. "Episode 27" on S2 E3 stays, as it says
 * something the number doesn't.
 */
export function ownTitle(title: string | null | undefined, number: number | null | undefined): string {
  const t = (title ?? '').trim()
  const m = NUMBERED.exec(t)
  return m && number != null && Number(m[1]) === number ? '' : t
}
