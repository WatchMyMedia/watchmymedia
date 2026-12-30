import type { KindCounts } from './bulk'
import { titlesWords } from './bulk'
import { bandInfo, nameCanHelp, type TitleRule, type TitleViewer } from './limits'
import { possessive } from './usersSettings'

// Who can watch these titles?, for admins: one person's row over several
// titles, worked out from who can watch each of them. A name wins over the
// rating, not over folders or quality, so what a choice does to each title
// follows from why it was shown or hidden before.

/** What is known of one title for one person. */
export type Seen = {
  canWatch: boolean
  reason: string
  rule?: 'allow' | 'hide'
  /** How the person's limits alone decide it, once known: read while no name was given. */
  limits?: { canWatch: boolean; reason: string }
}

export type Member = { userId: number; name: string; seen: Seen[] }

/** Whether nothing said by name changes it: a folder that is off, the quality, or no file at all. */
const outOfReach = (reason: string) => !nameCanHelp(reason)

function seenOf(v: Pick<TitleViewer, 'canWatch' | 'reason' | 'rule'>): Seen {
  const now = { canWatch: v.canWatch, reason: v.reason }
  return { ...now, rule: v.rule, limits: !v.rule || outOfReach(v.reason) ? now : undefined }
}

/** The people limits are for, each with every title's answer, in the titles' order. Admins always can watch. */
export function severalMembers(titles: readonly (readonly TitleViewer[])[]): Member[] {
  return (titles[0] ?? [])
    .filter((v) => !v.isAdmin)
    .flatMap((v) => {
      const seen = titles.flatMap((t) => t.filter((x) => x.userId === v.userId).map(seenOf))
      // Someone added while the titles were read has no answer for the first ones: they show when it opens again.
      return seen.length === titles.length ? [{ userId: v.userId, name: v.name, seen }] : []
    })
}

/**
 * A title after a choice was saved: undefined when only the server knows,
 * which is a title that goes back to following limits no one has read it
 * under. `limited`: the person has limits now.
 */
export function afterRule(was: Seen, rule: TitleRule, limited: boolean): Seen | undefined {
  if (outOfReach(was.reason)) return { ...was, rule: rule === 'follow' ? undefined : rule }
  if (rule === 'allow') return { ...was, canWatch: true, reason: 'allowedByName', rule }
  if (rule === 'hide') return { ...was, canWatch: false, reason: 'hiddenByName', rule }
  if (!limited) return seenOf({ canWatch: true, reason: 'noLimits' })
  if (!was.limits) return undefined
  return seenOf({ ...was.limits, reason: was.limits.reason === 'noLimits' ? 'withinLimits' : was.limits.reason })
}

/** The choice pressed for a person: the one every title has, or none when they differ. */
export function severalRule(seen: readonly Seen[]): TitleRule | undefined {
  const rules = new Set(seen.map((s) => s.rule ?? 'follow'))
  return rules.size === 1 ? [...rules][0] : undefined
}

export const watchable = (seen: readonly Seen[]) => seen.filter((s) => s.canWatch).length

/** The badge: "Can watch all 9", "Can watch 6 of 9", "Can’t watch any". */
export function canWatchWords(seen: readonly Seen[]): string {
  const n = seen.length
  const can = watchable(seen)
  if (n === 1) return can ? 'Can watch' : 'Can’t watch'
  if (can === n) return n === 2 ? 'Can watch both' : `Can watch all ${n}`
  return can === 0 ? (n === 2 ? 'Can’t watch either' : 'Can’t watch any') : `Can watch ${can} of ${n}`
}

const NUMBERS = ['two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine']
/** "both", "all nine", "all 12": the titles together. */
export const together = (n: number) => (n === 2 ? 'both' : `all ${NUMBERS[n - 2] ?? n}`)

/** Under the dialog's title. */
export function severalLede(n: number): string {
  return `${n > 1 ? `A choice here is made for ${together(n)} at once. ` : ''}Admins always can.`
}

/** The dialog's title: "Who can watch these 9 movies?", or the one title's name. */
export function severalTitle(counts: KindCounts, only?: string): string {
  return only ? `Who can watch ${only}?` : `Who can watch these ${titlesWords(counts)}?`
}

const are = (n: number) => (n === 1 ? 'is' : 'are')

/** Why some of the titles are hidden from a person, by what hides them: "3 are above Alex’s rating, Older kids." */
function hiddenBecause(name: string, seen: readonly Seen[], limits?: { band?: string; maxQuality?: string }): string {
  const n = (reason: string) => seen.filter((s) => !s.canWatch && s.reason === reason).length
  const band = limits?.band && limits.band !== 'custom' ? bandInfo(limits.band)?.name : undefined
  const parts: string[] = []
  if (n('rating')) parts.push(`${n('rating')} ${are(n('rating'))} above ${possessive(name)} rating${band ? `, ${band}` : ''}`)
  if (n('unrated')) parts.push(`${n('unrated')} ${n('unrated') === 1 ? 'has' : 'have'} no rating`)
  if (n('folders')) parts.push(`${n('folders')} ${are(n('folders'))} in a folder that’s off for ${name}`)
  if (n('quality')) parts.push(`${n('quality')} ${are(n('quality'))} above ${possessive(name)} quality${limits?.maxQuality ? `, ${limits.maxQuality}` : ''}`)
  if (n('notInLibrary')) parts.push(`${n('notInLibrary')} ${n('notInLibrary') === 1 ? 'has' : 'have'} no file on the server now`)
  return parts.length ? `${parts.join('; ')}.` : ''
}

/** The line under a person's name: why they can or can't watch, or what is said by name already. */
export function severalReason(name: string, seen: readonly Seen[], limits?: { band?: string; maxQuality?: string }): string {
  const n = seen.length
  const rule = severalRule(seen)
  if (rule === undefined) {
    const by = (r: Seen['rule']) => seen.filter((s) => s.rule === r).length
    const [allowed, hidden, follow] = [by('allow'), by('hide'), by(undefined)]
    const parts = [allowed ? `${allowed} always allowed` : '', hidden ? `${hidden} always hidden` : '', follow ? `${follow} ${follow === 1 ? 'follows' : 'follow'} ${possessive(name)} limits` : ''].filter(Boolean)
    return `Mixed: ${parts.join(', ')}. A choice here replaces ${parts.length === 2 ? 'both' : 'all three'}.`
  }
  const what = n === 1 ? 'it' : n === 2 ? 'both' : `all ${n}`
  const held = seen.filter((s) => outOfReach(s.reason))
  if (rule === 'allow') return `You allowed ${what} by name.${held.length ? ` ${hiddenBecause(name, held, limits)}` : ''}`
  if (rule === 'hide') return `You hid ${what} by name.`
  if (seen.every((s) => s.reason === 'noLimits')) return `${name} has no limits. Hiding ${n === 1 ? 'this' : 'these'} would be ${possessive(name)} first.`
  return hiddenBecause(name, seen, limits) || `Within ${possessive(name)} limits.`
}

/** What saving a choice did, in the person's row. */
export function severalSavedWords(name: string, rule: TitleRule, seen: readonly Seen[]): string {
  const n = seen.length
  const can = watchable(seen)
  const what = n === 1 ? 'it' : n === 2 ? 'both' : `all ${n}`
  const they = (k: number) => (k === 1 ? 'it is' : 'they are')
  if (rule === 'hide') return `You hid ${what} by name; ${they(n)} gone from ${possessive(name)} Home and search now.`
  if (rule === 'allow') {
    if (can === n) return `You allowed ${what} by name; ${they(n)} on ${possessive(name)} Home and in search now.`
    const why = hiddenBecause(name, seen).replace(/\.$/, '')
    return `You allowed ${what} by name${can ? `; ${can} ${are(can)} on ${possessive(name)} Home and in search now` : ''}. Still hidden: ${why}.`
  }
  const decide = `${possessive(name)} limits decide`
  if (can === n) return `${decide}, and ${name} can watch ${what}.`
  return can === 0 ? `${decide}, and ${name} can’t watch ${n === 1 ? 'it' : 'any of them'}.` : `${decide}, and ${name} can watch ${can} of ${n}.`
}
