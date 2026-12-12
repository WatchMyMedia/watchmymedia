// Fix matches on a library's Unmatched view, for admins: the bar over the
// list before, during and after a run, a proposal's lines, and the words
// of Check matches and Changes. Proposals are the AI's; the checks, the
// counts and every change are the server's own.

import type { AIStatusKey, FindMatchesEstimate, MatchApplied, MatchChange, MatchCheckList, MatchProposal, MatchRun, MatchRunSummary, MatchTarget, MatchUndo } from '../../api/ai'
import { clockWords, dayWords, dollars, failureCause, providerWords, roughDollars, splitSends, tokens } from './words'

const n = (x: number) => x.toLocaleString('en-US')
const files = (x: number) => `${n(x)} file${x === 1 ? '' : 's'}`
const groups = (x: number) => `${n(x)} group${x === 1 ? '' : 's'}`

/** Whose key a run uses, as the bar says it. */
export function whoseKey(key: Pick<AIStatusKey, 'whose'> | undefined): string {
  return key?.whose === 'own' ? 'your own key' : 'the server’s key'
}

/** The bar before a run: how many files, what it sends and roughly what it costs. */
export function beforeBar(e: FindMatchesEstimate): { title: string; body: string; button: string; blocked?: string } {
  const p = providerWords(e.key?.providerName)
  const sends = splitSends(e.sends)
  // What is never sent comes in notSent; a server from before it put that sentence after sends.
  const never = e.notSent ? `It never sends ${e.notSent}.` : sends.more
  const cost = e.costLowUsd !== undefined && e.costHighUsd !== undefined ? `, about ${roughDollars(e.costLowUsd)} to ${roughDollars(e.costHighUsd)}` : ''
  return {
    title: `${files(e.files)} ${e.files === 1 ? 'has' : 'have'} no match`,
    body: `Find matches works through ${e.files === 1 ? 'it' : 'them'} in ${groups(e.groups)} and proposes a match for ${e.files === 1 ? 'it' : 'each'}, with its reason. You approve before anything changes. It sends ${sends.what} to ${p}: roughly ${tokens(e.tokensLow)} to ${tokens(e.tokensHigh)} tokens${cost} on ${whoseKey(e.key)}.${never ? ` ${never}` : ''}${e.held ? ` ${heldWords(e.held)}` : ''}`,
    button: `Find matches for ${files(e.files)}`,
    blocked: e.failure ? failureCause(e.failure, 'match') : undefined,
  }
}

/** The unmatched files a run leaves out, which the estimate's held counts. */
function heldWords(held: number): string {
  return `It leaves out ${files(held)} an admin’s own choice keeps unmatched, as after an Undo: match ${held === 1 ? 'it' : 'them'} by hand.`
}

/**
 * Find matches leaves out files an admin's own choice keeps unmatched, as
 * after an Undo, so the list can hold files it has none of: say so in place
 * of the bar. held counts them; a server from before it gives only files 0.
 */
export function nothingToFind(unmatched: number, held?: number): string {
  const count = held || unmatched
  const these = count === 1 ? 'this file' : `these ${n(count)} files`
  return `Find matches leaves out files an admin’s own choice keeps unmatched, as after an Undo, so it has none of ${these} to work through. Match ${count === 1 ? 'it' : 'them'} below.`
}

/** The bar while a run works. */
export function runningBar(run: Pick<MatchRun, 'state' | 'groups' | 'groupsDone' | 'current'>): { title: string; body: string; meter: string; percent: number; stopping: boolean } {
  const at = Math.min(run.groups, run.groupsDone + 1)
  return {
    title: `Finding matches · group ${n(at)} of ${n(run.groups)}`,
    body: `${run.current ? `${run.current}. ` : ''}Nothing changes while this runs, and you can leave the page: the proposals wait here.`,
    meter: `${n(run.groupsDone)} of ${n(run.groups)} groups done`,
    percent: run.groups ? Math.round((run.groupsDone / run.groups) * 100) : 0,
    stopping: run.state === 'stopping',
  }
}

/** Open proposals left in a run. */
export function openProposals(run: Pick<MatchRun, 'proposals'>): MatchProposal[] {
  return run.proposals.filter((p) => p.state === 'open')
}

/** The bar over the proposals. */
export function proposalsBar(run: Pick<MatchRun, 'files' | 'groups' | 'counts' | 'state' | 'failure'>): { title: string; parts: { text: string; tone?: 'ready' | 'look' }[]; rest: string; apply?: string; failed?: string } {
  const c = run.counts
  const parts: { text: string; tone?: 'ready' | 'look' }[] = []
  if (c.readyFiles) parts.push({ text: `${files(c.readyFiles)} ready`, tone: 'ready' })
  if (c.lookFiles) parts.push({ text: `${n(c.lookFiles)} need${c.lookFiles === 1 ? 's' : ''} a look`, tone: 'look' })
  if (c.unsureFiles) parts.push({ text: `${n(c.unsureFiles)} can’t be told` })
  const rest = c.applied
    ? `${n(c.applied)} applied already; nothing else has changed. Every applied match can be undone from Changes.`
    : 'Nothing has changed yet. Every applied match can be undone from Changes.'
  return {
    title: `Proposals for ${files(run.files)} in ${groups(run.groups)}`,
    parts,
    rest,
    apply: c.readyFiles ? `Apply all ${n(c.readyFiles)} that are ready` : undefined,
    failed: run.state === 'failed' && run.failure ? `${failureCause(run.failure, 'match')} The proposals made before it stopped are below.` : undefined,
  }
}

export type VerdictFilter = 'all' | 'ready' | 'look' | 'unsure'

/** The chips over the proposals: each verdict with how many are open. */
export function verdictChips(open: readonly MatchProposal[]): { id: VerdictFilter; label: string; n: number }[] {
  const count = (v: string) => open.filter((p) => p.verdict === v).length
  return [
    { id: 'all', label: 'All', n: open.length },
    { id: 'ready', label: 'Ready', n: count('ready') },
    { id: 'look', label: 'Needs a look', n: count('look') },
    { id: 'unsure', label: 'Can’t tell', n: count('unsure') },
  ]
}

export const VERDICT_WORDS: Record<string, string> = { ready: 'Ready', look: 'Needs a look', unsure: 'Can’t tell' }

/** Under the proposals: what made them, what the checks are, and the run's use. */
export function proposalsMadeBy(run: Pick<MatchRun, 'tokens' | 'costUsd'>): { bold: string; rest: string; bold2: string; rest2: string } {
  const cost = run.costUsd !== undefined ? `, about ${dollars(run.costUsd)}` : ''
  return {
    bold: 'Proposed by AI',
    rest: 'from names, dates, lengths and TMDB’s lists.',
    bold2: 'The checks are the server’s own',
    rest2: `, run on every proposal: “Ready” means the first two pass, none fails and at least two of the rest pass. This run used ${tokens(run.tokens)} tokens${cost}.`,
  }
}

/** A YYYY-MM-DD air date at midday, so no time zone moves it to another day. */
const airDate = (day: string) => new Date(`${day.slice(0, 10)}T12:00:00`)

function aired(from?: string, to?: string): string {
  if (!from) return ''
  const a = airDate(from)
  if (!to || to === from) return `aired ${dayWords(a)}`
  const b = airDate(to)
  if (a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth()) return `aired ${a.getDate()} to ${dayWords(b)}`
  return `aired ${dayWords(a)} to ${dayWords(b)}`
}

/** The line under a proposal's target: how many episodes and when they aired, or the episode's title, date and length. */
export function targetNote(t: MatchTarget | undefined): string {
  if (!t) return 'the model said it can’t tell'
  if (t.kind === 'season') return [t.episodeCount !== undefined ? `${n(t.episodeCount)} episode${t.episodeCount === 1 ? '' : 's'}` : '', aired(t.airedFrom, t.airedTo)].filter(Boolean).join(', ')
  if (t.kind === 'episodes' && t.episodeTitle) return [`“${t.episodeTitle}”`, aired(t.airedFrom), t.runtimeMin ? `${t.runtimeMin} min` : ''].filter(Boolean).join(', ')
  if (t.kind === 'movie') return [t.year ? String(t.year) : '', t.runtimeMin ? `${t.runtimeMin} min` : ''].filter(Boolean).join(' · ')
  return aired(t.airedFrom, t.airedTo)
}

/** The bar after Apply: what moved, what is remembered, and what is left. */
export function appliedBar(a: Pick<MatchApplied, 'files' | 'proposals' | 'marksFiles' | 'marksPeople' | 'remembered' | 'stillUnmatched' | 'failed'>): { title: string; body: string; failed: string[] } {
  const people = a.marksPeople === 1 ? 'One person’s' : `${a.marksPeople < 11 ? ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten'][a.marksPeople] : n(a.marksPeople)} people’s`
  const marks = a.marksFiles ? `${people} watched marks moved with ${n(a.marksFiles)} of the files.` : ''
  const left = a.stillUnmatched ? `${files(a.stillUnmatched)} ${a.stillUnmatched === 1 ? 'is' : 'are'} still unmatched.` : 'Nothing is unmatched now.'
  return {
    title: `Matched ${files(a.files)} in ${groups(a.proposals)}`,
    body: [marks, ...a.remembered, left].filter(Boolean).join(' '),
    failed: a.failed,
  }
}

/** Check matches' bar. */
export function checksBar(c: Pick<MatchCheckList, 'total' | 'running' | 'checkedAt'>, now: Date): { title: string; body: string; when: string } {
  const when = c.running ? 'Checking now…' : c.checkedAt ? `Checked ${sameDay(new Date(c.checkedAt), now) ? `today at ${clockWords(new Date(c.checkedAt))}` : `on ${dayWords(c.checkedAt)}`}.` : 'Not checked yet.'
  if (!c.total)
    return { title: 'No matched file looks wrong', body: 'The server compared each matched file’s name, date and length with the episode it is on, and none fails. No AI is used to find them.', when }
  return {
    title: `${n(c.total)} matched file${c.total === 1 ? ' looks' : 's look'} wrong`,
    body: 'The server compared each matched file’s name, date and length with the episode it is on. These fail at least one of the three. No AI is used to find them. “It’s right” keeps the match and stops it being listed.',
    when,
  }
}

function sameDay(a: Date, b: Date) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate()
}

/** Changes: "Today", "Yesterday" or "Earlier", for grouping. */
export function changeDayGroup(iso: string, now: Date): 'Today' | 'Earlier' {
  return sameDay(new Date(iso), now) ? 'Today' : 'Earlier'
}

/** "8 Dec": a date in a table's row. */
export function shortDay(iso: string): string {
  return new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })
}

/** When, in a Changes row: the time today, Yesterday, else the date. */
export function changeWhen(iso: string, now: Date): string {
  const at = new Date(iso)
  if (sameDay(at, now)) return clockWords(at)
  if (sameDay(at, new Date(now.getTime() - 86_400_000))) return 'Yesterday'
  return shortDay(iso)
}

/** A row's pill once undone: "Undone 1:09 AM" today, "Undone 8 Dec" before. */
export function undoneWords(iso: string, now: Date): string {
  const at = new Date(iso)
  return `Undone ${sameDay(at, now) ? clockWords(at) : shortDay(iso)}`
}

/** Beside Today: "one run, 2 files", "one run and 1 other change, 3 files", or "3 files" with no run. */
export function todayNote(runs: number, others: number, files: number): string {
  const count = `${files.toLocaleString('en-US')} file${files === 1 ? '' : 's'}`
  if (!runs) return count
  const run = runs === 1 ? 'one run' : `${runs} runs`
  return `${others ? `${run} and ${others} other change${others === 1 ? '' : 's'}` : run}, ${count}`
}

/** After an undo: "Undone: 1 file back as it was, with 2 watched marks." and what couldn't be. */
export function undoneLine(r: Pick<MatchUndo, 'files' | 'marksMoved' | 'skipped'>): string {
  const files = `${r.files.toLocaleString('en-US')} file${r.files === 1 ? '' : 's'} back as ${r.files === 1 ? 'it was' : 'they were'}`
  const marks = r.marksMoved ? `, with ${r.marksMoved} watched mark${r.marksMoved === 1 ? '' : 's'}` : ''
  const skipped = r.skipped.length ? ` ${r.skipped.length} couldn’t be: ${r.skipped.map((c) => `${c.subject}${c.undoBlocked ? ` (${c.undoBlocked})` : ''}`).join('; ')}.` : ''
  return `Undone: ${files}${marks}.${skipped}`
}

/** A run's line starts with its time today, else its day. */
function runWhen(iso: string): string {
  const at = new Date(iso)
  return sameDay(at, new Date()) ? clockWords(at) : shortDay(iso)
}

/** Who made a change, as Changes lists it. */
export function changeWho(c: Pick<MatchChange, 'by'>): string {
  switch (c.by.kind) {
    case 'hand':
      return `${c.by.name || 'Someone'} · by hand`
    case 'proposal':
      return `${c.by.name || 'Someone'} · AI proposal`
    case 'scan':
      return 'The server · a scan'
    case 'rule':
      return 'The server · a remembered match'
    case 'undo':
      return `${c.by.name || 'Someone'} · undo`
    default:
      return c.by.name || 'The server'
  }
}

/** "Harbor Lights, Season 4 → Harbor Lights: Low Tide, Season 1". */
export function changeWhat(c: Pick<MatchChange, 'subject' | 'after'>): string {
  return `${c.subject} → ${c.after.words}`
}

/** "8 files · was unmatched". */
export function changeWas(c: Pick<MatchChange, 'files' | 'before'>): string {
  const was = c.before.kind === 'unmatched' ? 'unmatched' : `on ${c.before.words}`
  return `${files(c.files)} · ${c.files === 1 ? 'was' : 'were'} ${was}`
}

export function marksWords(moved: number): string {
  return moved ? `${n(moved)} moved` : 'None'
}

/** A run's line in Changes: when, who and how much. */
export function runLine(r: Pick<MatchRunSummary, 'appliedAt' | 'by' | 'proposals' | 'files' | 'whose' | 'marksFiles'>): { title: string; body: string } {
  return {
    title: `${runWhen(r.appliedAt)} · ${r.by} applied ${n(r.proposals)} proposal${r.proposals === 1 ? '' : 's'} · ${files(r.files)}`,
    body: `Proposed by AI on ${r.whose === 'own' ? `${r.by}’s own key` : 'the server’s key'}.${r.marksFiles ? ` Watched marks moved with ${files(r.marksFiles)}.` : ''}`,
  }
}

/** Fix matches isn't there for this admin, but AI is on: why, and where to change it. */
export function noMatchLine(reason: string | undefined): string {
  switch (reason) {
    case 'feature-off':
      return 'Fix matches is turned off for this server. Turn it on in Settings › Server › AI. Changes, Undo and Check matches work without it.'
    case 'key-refused':
      return 'The key Fix matches uses was refused. Replace it in Settings › Server › AI or Settings › You › AI. Changes, Undo and Check matches work without it.'
    default:
      return 'Fix matches needs a key: add the server’s in Settings › Server › AI, or your own in Settings › You › AI. Changes, Undo and Check matches work without it.'
  }
}
