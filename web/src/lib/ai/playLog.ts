// A play's own log lines in Activity, for admins, and Explain this play's
// words: what it sends, what came back, and the lines it points to.

import type { AIStatus, PlayLog } from '../../api/ai'
import { clockWords as positionWords } from '../activityWords'
import { capital, providerWords, splitSends } from './words'

type Wait = PlayLog['waits'][number]
type Line = PlayLog['lines'][number]

const NUMBERS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten']

const seconds = (ms: number) => `${Math.round(ms / 1000)} s`

/**
 * The waits worth calling a stall: half a second or more. The server also
 * lists the moment a player takes to start again after a jump, often 0.0 s,
 * which nobody watching would call one.
 */
export function stalls(waits: readonly Wait[]): Wait[] {
  return waits.filter((w) => w.waitedMs >= 500)
}

/** "Stalled twice": the badge by the play's title, absent without stalls. */
export function stallBadge(all: readonly Wait[]): string | undefined {
  const waits = stalls(all)
  if (!waits.length) return undefined
  return waits.length === 1 ? 'Stalled once' : waits.length === 2 ? 'Stalled twice' : `Stalled ${waits.length} times`
}

/** "Two, of 9 s and 6 s, both after a jump to 23:10". */
export function waitsWords(all: readonly Wait[]): string {
  const waits = stalls(all)
  if (!waits.length) return 'None'
  const count = waits.length < NUMBERS.length ? NUMBERS[waits.length] : String(waits.length)
  const lengths = waits.map((w) => seconds(w.waitedMs))
  const of = lengths.length === 1 ? lengths[0] : `${lengths.slice(0, -1).join(', ')} and ${lengths.at(-1)}`
  const jumps = [...new Set(waits.map((w) => w.afterSeekMs))]
  let where: string
  if (jumps.length === 1 && jumps[0] !== undefined) where = `${waits.length === 1 ? '' : waits.length === 2 ? 'both ' : 'all '}after a jump to ${positionWords(jumps[0])}`
  else if (waits.length === 1) where = `at ${positionWords(waits[0].positionMs)}`
  else where = `at ${waits.map((w) => positionWords(w.positionMs)).join(', ')}`
  return `${count}, of ${of}, ${where}`
}

/** The bar that offers Explain this play: its question and what it sends. */
export function explainOffer(log: Pick<PlayLog, 'sends' | 'notSent' | 'waits'>, status: Pick<AIStatus, 'key'> | undefined, viewer: string | undefined): { title: string; body: string } {
  const p = providerWords(status?.key?.providerName)
  const name = viewer ? `${viewer}’s name` : 'the person’s name'
  const sends = splitSends(log.sends)
  // What is never sent comes in notSent; a server from before it put that sentence after sends.
  const never = log.notSent ? `It never sends ${log.notSent}.` : sends.more ?? `Addresses, tokens, folder paths and ${name} are taken out first.`
  return {
    title: stalls(log.waits).length ? 'Why did it stall?' : 'Why did it play like this?',
    body: `Explain this play sends ${sends.what} to ${p}. ${never}`,
  }
}

/** The explanation's heading. */
export function explainedTitle(log: Pick<PlayLog, 'waits'>): string {
  return stalls(log.waits).length ? 'Why it stalled' : 'What happened'
}

/** Under the explanation: what it was made from and which lines it marks. */
export function explainedMadeBy(linesIn: number, marked: number): { bold: string; rest: string } {
  const lines = `${linesIn.toLocaleString('en-US')} log line${linesIn === 1 ? '' : 's'}`
  const points = marked ? `The ${marked < NUMBERS.length ? NUMBERS[marked].toLowerCase() : marked} line${marked === 1 ? '' : 's'} it points to ${marked === 1 ? 'is' : 'are'} marked below. ` : ''
  return { bold: `Made by AI from this play’s record and ${lines}.`, rest: `${points}Kept with this play, so it is made once.` }
}

/** "11 of 212 shown · kept as long as Activity keeps the play". */
export function linesNote(shown: number, total: number): string {
  const kept = 'kept as long as Activity keeps the play'
  if (!total) return 'none kept for this play'
  return shown >= total ? `all ${total.toLocaleString('en-US')} shown · ${kept}` : `${shown.toLocaleString('en-US')} of ${total.toLocaleString('en-US')} shown · ${kept}`
}

const two = (n: number) => String(n).padStart(2, '0')

/** One line as the log shows it: "20:19:57 convert     run 2: first segment …". */
export function logLine(l: Pick<Line, 'at' | 'area' | 'text'>): string {
  const d = new Date(l.at)
  return `${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())} ${l.area.padEnd(11)} ${l.text}`
}

/** Every line, for Download. */
export function logFile(lines: readonly Pick<Line, 'at' | 'area' | 'text'>[]): string {
  return lines.map(logLine).join('\n') + '\n'
}

/** "today 8:02 PM to 8:33 PM", or "today at 8:02 PM" within the minute: a play's start and end, relative to now. */
export function playSpan(startedAt: string, stoppedAt: string, now: Date, time: (iso: string) => string): string {
  const a = new Date(startedAt)
  const same = (x: Date, y: Date) => x.getFullYear() === y.getFullYear() && x.getMonth() === y.getMonth() && x.getDate() === y.getDate()
  const yesterday = new Date(now.getTime() - 86_400_000)
  const day = same(a, now) ? 'today' : same(a, yesterday) ? 'yesterday' : a.toLocaleDateString('en-GB', { day: 'numeric', month: 'long' })
  const from = time(startedAt)
  const to = time(stoppedAt)
  return from === to ? `${day} at ${from}` : `${day} ${from} to ${to}`
}

/** "stopped at 31:12 of 52:12", or "watched to the end". */
export function stoppedWords(positionMs: number, durationMs: number, completed: boolean): string {
  if (completed) return 'watched to the end'
  return durationMs ? `stopped at ${positionWords(positionMs)} of ${positionWords(durationMs)}` : `stopped at ${positionWords(positionMs)}`
}

/** The play's title line: "Harbor Lights · S3 E7 · The Long Dark". */
export function playTitle(item: { type: string; title: string; showTitle?: string; seasonNumber?: number; episodeNumber?: number; year?: number }): string {
  if (item.type === 'episode' && item.showTitle) {
    const code = item.seasonNumber !== undefined && item.episodeNumber !== undefined ? `S${item.seasonNumber} E${item.episodeNumber}` : ''
    return [item.showTitle, code, item.title].filter(Boolean).join(' · ')
  }
  return item.year ? `${item.title} (${item.year})` : capital(item.title)
}
