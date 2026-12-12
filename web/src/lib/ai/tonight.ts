// Tonight on Home: the row's line, the offer to turn it on and what it
// sends, and the line saying the picks are made by AI.

import type { AIStatus, TonightRow } from '../../api/ai'
import { dayWords, providerWords } from './words'

const DAY = 24 * 60 * 60 * 1000

/** "2026-12-11" as a local date, so the day never moves with the time zone. */
function localDay(day: string): Date {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(y, (m ?? 1) - 1, d ?? 1)
}

function sameDay(a: Date, b: Date) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate()
}

/** "picked today", "picked yesterday", "picked on 9 December". */
function pickedWords(iso: string | undefined, now: Date): string {
  if (!iso) return ''
  const at = new Date(iso)
  if (sameDay(at, now)) return 'picked today'
  if (sameDay(at, new Date(now.getTime() - DAY))) return 'picked yesterday'
  return `picked on ${dayWords(iso)}`
}

/** Beside the heading: "for Friday evening · picked today", or why today's are missing. */
export function tonightNote(t: Pick<TonightRow, 'state' | 'day' | 'evening' | 'pickedAt' | 'failure'>, now: Date): string {
  if (t.state === 'offer') return 'not turned on'
  if (t.state === 'stale') {
    const day = t.day ? localDay(t.day) : undefined
    const whose = day && sameDay(day, new Date(now.getTime() - DAY)) ? 'yesterday’s picks' : day ? `the picks for ${day.toLocaleDateString('en-GB', { weekday: 'long' })}` : 'the last picks'
    const again = t.failure?.reason === 'limit' && t.failure.until ? `will be tried again on ${dayWords(t.failure.until)}` : 'will be tried again tomorrow'
    return `${whose} · today’s couldn’t be made, and ${again}`
  }
  const weekday = t.day ? localDay(t.day).toLocaleDateString('en-GB', { weekday: 'long' }) : ''
  const forWhen = weekday ? `for ${weekday}${t.evening ? ' evening' : ''}` : ''
  return [forWhen, pickedWords(t.pickedAt, now)].filter(Boolean).join(' · ')
}

/** How much a day's picks send, as the server says; an older server says nothing. */
type Sends = Pick<TonightRow, 'sendsTitles' | 'sendsFinished'>

/** "up to 150 titles you could watch": the most the shortlist holds. */
function titlesWords(t: Sends | undefined): string {
  return t?.sendsTitles ? `up to ${t.sendsTitles} titles you could watch` : 'titles you could watch'
}

/** "the last 30 you finished", or with no number, what was finished lately. */
function finishedWords(t: Sends | undefined): string {
  return t?.sendsFinished ? `the last ${t.sendsFinished} you finished` : 'what you finished lately'
}

/** Under the picks. */
export function tonightMadeBy(t: Sends | undefined): { bold: string; rest: string } {
  return { bold: `Picked by AI from ${titlesWords(t)}`, rest: `and ${finishedWords(t)}. The reasons are its own words.` }
}

/** The offer to turn Tonight on: what it sends, and to whom, on whose key. */
export function tonightOffer(status: Pick<AIStatus, 'key' | 'admin'> | undefined, t?: Sends): { title: string; body: string } {
  const p = providerWords(status?.key?.providerName)
  const whose = status?.key?.whose === 'own' ? 'on your own key' : status?.admin ? `on ${status.admin}’s key` : 'on the server’s key'
  return {
    title: 'Get picks for tonight, with a reason for each',
    body: `Once a day, on a day you open Home. It sends ${titlesWords(t)} and ${finishedWords(t)} to ${p}, ${whose}. Never your name.`,
  }
}

export const WORTH_ASKING = {
  title: 'Worth asking for',
  note: 'not in your library · looked up on TMDB',
  foot: 'A model knows nothing released after it was trained, so these lean older than TMDB’s own lists.',
}
