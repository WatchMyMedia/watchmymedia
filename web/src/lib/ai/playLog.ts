// A play's own log lines in Activity, for admins, and the words around asking
// a model about them: what is sent, what came back, and the lines it points to.

import type { AIStatus, PlayLog } from '../../api/ai'
import { areaWords } from '../logParts'
import { inWords } from '../wording'
import { providerWords, splitSends } from './words'

type Wait = PlayLog['waits'][number]
type Line = PlayLog['lines'][number]

/**
 * The waits worth calling a stall: half a second or more. The server also
 * lists the moment a player takes to start again after a jump, often 0.0 s,
 * which nobody watching would call one.
 */
function stalls(waits: readonly Wait[]): Wait[] {
  return waits.filter((w) => w.waitedMs >= 500)
}

/** What asking sends, said before a play's lines are read; with them the server says the same itself, and how many lines. */
const SENDS = { sends: 'this play’s record, the file’s format, the kind of device and its log lines', notSent: 'addresses, folder paths or the person’s name' }

/**
 * What asking about a play offers: its question, and what it sends. Before its
 * lines are read, `stalled` is what else is known of its waits.
 */
export function explainOffer(read: Pick<PlayLog, 'sends' | 'notSent' | 'waits'> | undefined, status: Pick<AIStatus, 'key'> | undefined, viewer: string | undefined, stalled = false): { title: string; body: string } {
  const log = read ?? SENDS
  const p = providerWords(status?.key?.providerName)
  const name = viewer ? `${viewer}’s name` : 'the person’s name'
  const sends = splitSends(log.sends)
  // What is never sent comes in notSent; a server from before it put that sentence after sends.
  const never = log.notSent ? `It never sends ${log.notSent}.` : sends.more ?? `Addresses, tokens, folder paths and ${name} are taken out first.`
  return {
    title: (read ? stalls(read.waits).length > 0 : stalled) ? 'Why did it stall?' : 'Why did it play like this?',
    body: `Asking sends ${sends.what} to ${p}. ${never}`,
  }
}

/** Under the explanation: what it was made from and which lines it marks. */
export function explainedMadeBy(linesIn: number, marked: number): { bold: string; rest: string } {
  const lines = `${linesIn.toLocaleString('en-US')} log line${linesIn === 1 ? '' : 's'}`
  const points = marked ? `The ${inWords(marked)} line${marked === 1 ? '' : 's'} it points to ${marked === 1 ? 'is' : 'are'} marked in the server’s log. ` : ''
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
  return `${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())} ${areaWords(l.area).padEnd(11)} ${l.text}`
}

/** Every line, for Download. */
export function logFile(lines: readonly Pick<Line, 'at' | 'area' | 'text'>[]): string {
  return lines.map(logLine).join('\n') + '\n'
}
