// Questions while watching: the row over the picture, what the answer
// sheet says while it waits, and the lines around an answer. Answers are
// the AI's; what was sent is the server's own account.

import type { AIFailure, SceneAnswer, SceneQuestion } from '../../api/ai'
import { clockWords } from '../activityWords'
import { dayWords, failureCause, monthWords } from './words'

export const SCENE_QUESTIONS: { id: Exclude<SceneQuestion, 'own'>; words: string }[] = [
  { id: 'who', words: 'Who is in this scene?' },
  { id: 'happened', words: 'What just happened?' },
  { id: 'missed', words: 'What have I missed?' },
]

export const SCENE_ROW_LABEL = 'Ask about this moment'
export const SCENE_TYPE_PLACEHOLDER = 'Ask something else…'

/** The sheet's heading: the question as asked. */
export function sceneHeading(question: SceneQuestion, text?: string): string {
  if (question === 'own') return text?.trim() || 'Your question'
  return SCENE_QUESTIONS.find((q) => q.id === question)?.words ?? 'Your question'
}

/** A position as the player shows it: "23:40", "1:02:05". */
export const at = (ms: number) => clockWords(ms)

/** While it waits for the answer; a model that reads no pictures isn't sent the frame. */
export function askingLine(positionMs: number, pictures = true): string {
  return `${pictures ? 'Looking at this frame, the subtitles' : 'Reading the subtitles'} up to ${at(positionMs)} and the cast. Paused while you wait.`
}

/** "from this frame, the subtitles up to 23:40 and the cast list. Nothing after this moment was sent. It can be wrong." */
export function madeFromWords(a: Pick<SceneAnswer, 'madeFrom' | 'positionMs'>): string {
  const m = a.madeFrom
  const parts: string[] = []
  if (m.picture) parts.push('this frame')
  if (m.subtitles !== 'none') parts.push(`the subtitles up to ${at(a.positionMs)}`)
  if (m.summaries) parts.push(m.summaries === 1 ? 'the last episode’s summary' : `${m.summaries} earlier episodes’ summaries`)
  if (m.cast) parts.push('the cast list')
  const from = parts.length > 1 ? `${parts.slice(0, -1).join(', ')} and ${parts.at(-1)}` : parts[0] ?? 'what the server knows of the title'
  return `from ${from}. Nothing after this moment was sent. It can be wrong.`
}

/** The note when the answer had less to go on, or none when it had all it asks for. */
export function lessToGoOn(m: SceneAnswer['madeFrom']): { title: string; body: string } | undefined {
  if (!m.picture)
    return {
      title: 'Made without the picture',
      body: `The model in use reads no pictures, so this answer comes from ${m.subtitles === 'none' ? '' : 'the subtitles, '}the cast and earlier episode summaries only.`,
    }
  if (m.lessToGoOn || m.subtitles === 'none')
    return {
      title: 'Less to go on for this file',
      body: m.pictureSubtitles
        ? 'Its subtitles are pictures, which can’t be read as text, so this answer comes from the frame and earlier episode summaries only.'
        : 'It has no subtitles to read as text, so this answer comes from the frame and earlier episode summaries only.',
    }
  return undefined
}

/** "Ines Calder as Maren Voss · Okon Bassey as Tobias Voss". */
export function castLine(cast: SceneAnswer['cast']): string {
  return cast.map((c) => `${c.actor} as ${c.character}`).join(' · ')
}

/** An answer's text split so its first sentence can lead in bold. */
export function leadSentence(text: string): { lead: string; rest: string } {
  const m = /^(.+?[.!?])(\s+)([\s\S]*)$/.exec(text.trim())
  return m ? { lead: m[1], rest: m[3] } : { lead: text.trim(), rest: '' }
}

/** A person's lines: who they are in the shot and how it knows. */
export function personHow(p: { description: string; how?: string }): string {
  const d = p.description.trim().replace(/[.]$/, '')
  return p.how ? `${d}. ${p.how.trim().replace(/[.]?$/, '.')}` : `${d}.`
}

/** When answers wait for the limit: the heading and what to do. */
export function limitWords(f: AIFailure, now: Date): { title: string; body: string; own: string } {
  const until = f.until ? new Date(f.until) : undefined
  return {
    title: until ? `Answers are paused until ${dayWords(until)}` : 'Answers are paused for now',
    body: `You have used your share of this server’s key for ${monthWords(now)}. Nothing was sent for this question.`,
    own: 'With a key of your own there is no share to run out. Add one in Settings › You › AI, on the web or your phone.',
  }
}

/** When no answer came. */
export function sceneFailed(f: AIFailure | undefined, positionMs: number, error?: string): string {
  const cause = f ? failureCause(f, 'answer') : error ? error.replace(/\.?$/, '.') : 'Something went wrong.'
  return `${cause} Your place is kept at ${at(positionMs)}.`
}

/** The other questions, offered under an answer. */
export function otherQuestions(asked: SceneQuestion): { id: Exclude<SceneQuestion, 'own'>; words: string }[] {
  return SCENE_QUESTIONS.filter((q) => q.id !== asked).slice(0, 2)
}
