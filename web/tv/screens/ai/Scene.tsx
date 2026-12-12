import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type WheelEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { sceneQuery, type SceneAnswer, type SceneAsk, type SceneQuestion } from '../../../src/api/ai'
import { askingLine, at, castLine, leadSentence, lessToGoOn, limitWords, madeFromWords, SCENE_QUESTIONS, SCENE_ROW_LABEL, sceneFailed, sceneHeading } from '../../../src/lib/ai/scene'
import { isAIUnavailable } from '../../../src/lib/ai/words'
import { useFocus, useKeys, useMediaUrls } from '../../app/hooks'
import type { KeyInput } from '../../app/keys'
import { Button } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { Hint } from '../../ui/Keys'
import { SidePanel } from '../../ui/Overlays'
import { problemWords } from '../../ui/problemWords'
import { useNow } from '../live/clock'
import { questionId } from '../player/keys'
import { AIProblem, MadeBy } from './AIParts'
import { nextQuestion, pausedAt, personWords, SCENE_FAILED_TITLE, SCENE_GONE, SCENE_HINTS } from './aiWords'
import { useAIRefused, useAIStatus } from './useAI'
import './ai.css'

/**
 * The three questions over the picture, under the title, drawn with the
 * controls (API level 44): ▲ from the controls comes up to them, ◀ ▶ move
 * along, OK asks and ▼ goes back down. The pointer clicks one. While one
 * has focus, the line under them says so.
 */
export function SceneRow({ focused, onAsk }: { focused: boolean; onAsk(question: SceneQuestion): void }) {
  return <>
    <div className="ai-qrow" role="group" aria-label={SCENE_ROW_LABEL}>
      {SCENE_QUESTIONS.map((q, i) =>
        <button key={q.id} type="button" data-focus={questionId(q.id)} className="pl-btn ai-q" onClick={() => onAsk(q.id)}>{i === 0 && <Icon name="ai"/>}{q.words}</button>)}
    </div>
    {focused && <p className="ai-qhint" aria-hidden="true"><Hint keys="ok">{SCENE_HINTS.ask}</Hint><Hint keys="down">{SCENE_HINTS.down}</Hint></p>}
  </>
}

/** Under the controls, where the questions are: ▲ goes up to them. */
export function SceneUpHint() {
  return <p className="ai-uphint" aria-hidden="true"><Hint keys="up">{SCENE_HINTS.up}</Hint></p>
}

const rem = (px: number) => `${px / 16}rem`
/** How long an answer is kept once its panel closes: about as long as a pause lasts. */
const SCENE_KEPT_MS = 30 * 60_000

/** The frame's width in the panel, in the boards' pixels. */
const FRAME_W = 420

/** The frame the answer is about, with each person's number where they are; the time at its corner. */
function Frame({ answer, positionMs }: { answer?: SceneAnswer; positionMs: number }) {
  const { mediaUrl } = useMediaUrls()
  const w = answer?.frameWidth, h = answer?.frameHeight
  const height = w && h ? (FRAME_W * h) / w : (FRAME_W * 9) / 16
  const src = mediaUrl(answer?.frame)
  return <span className="ai-frame" role="img" aria-label={`The picture at ${at(positionMs)}`} style={{ height: rem(height) }}>
    {src && <img src={src} alt="" className="ai-frame__img"/>}
    {answer?.people.map((p) => p.box && <span key={p.number} aria-hidden="true">
      <i className="ai-frame__box" style={{ left: `${p.box.x * 100}%`, top: `${p.box.y * 100}%`, width: `${p.box.width * 100}%`, height: `${p.box.height * 100}%` }}/>
      <b className="ai-n ai-frame__n" style={{ left: `${p.box.x * 100}%`, top: `${p.box.y * 100}%` }}>{p.number}</b>
    </span>)}
    <span className="ai-frame__at">{at(positionMs)}</span>
  </span>
}

/** Keys inside the panel, before its own: the remote's Play resumes, as Resume does. */
function PanelKeys({ onKey }: { onKey(input: KeyInput): boolean }) {
  useKeys(onKey)
  return null
}

const READ_ID = 'answer/read'

/**
 * The answer's words, cut to the room the panel has. When they run past
 * it, the words become a stop above Resume: ▲ reaches them, ▲ ▼ move them
 * a few lines at a time, and ▼ at the end goes back down to Resume. The
 * pointer's wheel moves them too.
 */
function ReadArea({ children, version }: { children: ReactNode; version: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const focus = useFocus()
  const [long, setLong] = useState(false)
  useLayoutEffect(() => {
    const el = ref.current
    if (el) setLong(el.scrollHeight > el.clientHeight + 1)
  }, [version])
  const move = (by: number) => {
    const el = ref.current
    if (!el) return false
    const end = el.scrollHeight - el.clientHeight
    if ((by < 0 && el.scrollTop <= 0) || (by > 0 && el.scrollTop >= end - 1)) return false
    el.scrollTop = Math.max(0, Math.min(end, el.scrollTop + by))
    return true
  }
  useKeys((input: KeyInput) => {
    const el = ref.current
    if (!long || !el || document.activeElement !== el) return false
    const step = Math.round(el.clientHeight * 0.6)
    if (input.action === 'up') { move(-step); return true }
    // At the end, Down goes to Resume, whatever is nearest below.
    if (input.action === 'down') return move(step) || focus.focusId('answer/resume')
    return false
  })
  const onWheel = (e: WheelEvent) => { move(e.deltaY) }
  return <div ref={ref} className={`ai-read${long ? ' ai-read--long' : ''}`} data-focus={long ? READ_ID : undefined} tabIndex={long ? -1 : undefined}
    aria-label={long ? 'The answer. Up and down move it.' : undefined} onWheel={onWheel}>{children}</div>
}

/**
 * The answer at the side, with the picture paused (API level 44): the
 * question, the frame, then the people in the shot, the answer, or why
 * there is none, and the line saying what AI made it from. Resume has
 * focus; beside it the next question. One question at one moment is asked
 * once: the answer is kept for a while after the panel closes, so a redraw,
 * a reconnect or the same question again doesn't ask again. A failure says
 * so here, with Ask again.
 */
export function ScenePanel({ fileId, ask, episodeId, subtitleLanguage, onAsk, onAgain, onResume, onClose, onKey }: {
  fileId: number
  ask: SceneAsk
  episodeId?: number
  subtitleLanguage?: string
  onAsk(question: SceneQuestion): void
  onAgain(): void
  onResume(): void
  onClose(): void
  onKey(input: KeyInput): boolean
}) {
  const status = useAIStatus()
  const refused = useAIRefused()
  const now = new Date(useNow())
  // An answer costs a call. Its key is the file, the moment, the question and
  // Ask again's count, so the same question at the same paused moment, asked
  // again after Return, shows the answer kept here rather than asking again
  // (the shared options drop it once nothing reads it). A refusal stays as it
  // came: drawn again, it isn't asked again.
  const reply = useQuery({ ...sceneQuery(fileId, ask, { episodeId, subtitleLanguage }), gcTime: SCENE_KEPT_MS, retryOnMount: false })
  const focus = useFocus()
  // Ask again goes once the answer comes: focus moves to Resume, not out of the panel.
  useEffect(() => {
    if (!document.activeElement || document.activeElement === document.body) focus.focusId('answer/resume')
  })
  const a = reply.data
  const gone = reply.isError && isAIUnavailable(reply.error)
  useEffect(() => { if (reply.isError) refused(reply.error) }, [reply.isError, reply.error, refused])

  const failure = a?.outcome === 'failed' ? a.failure : undefined
  const answered = !!a && a.outcome !== 'failed'
  const position = a?.positionMs ?? ask.positionMs
  // The frame is drawn while a picture may come, and kept only when one did.
  const pictures = status?.key?.pictures !== false
  const frame = a ? !!a.frame : pictures && !reply.isError
  const less = a && answered ? lessToGoOn(a.madeFrom) : undefined
  const who = a?.outcome === 'answer' && ask.question === 'who' && a.people.length > 0
  const next = answered ? nextQuestion(ask.question) : undefined
  const again = !gone && (reply.isError || (failure && failure.reason !== 'limit'))

  let body
  if (reply.isPending) {
    body = <p className="ai-panel__wait" role="status"><span className="tv-spinner" aria-hidden="true"/>{askingLine(ask.positionMs, pictures)}</p>
  } else if (reply.isError) {
    body = <AIProblem title={SCENE_FAILED_TITLE} body={gone ? SCENE_GONE : sceneFailed(undefined, position, problemWords(reply.error).body)}/>
  } else if (failure?.reason === 'limit') {
    const w = limitWords(failure, now)
    body = <>
      <AIProblem warn title={w.title} body={w.body}/>
      {failure.whose !== 'own' && <p className="ai-panel__text ai-panel__text--quiet">{w.own}</p>}
    </>
  } else if (failure || !a) {
    body = <AIProblem title={SCENE_FAILED_TITLE} body={sceneFailed(failure, position)}/>
  } else {
    const lead = leadSentence(a.text)
    body = <>
      {who && a.people.map((p) => {
        const w = personWords(p)
        return <div key={p.number} className="ai-who">
          <b className="ai-n" aria-hidden="true">{p.number}</b>
          <div className="ai-who__text">
            <h4 className="ai-who__name">{w.name}{w.actor && <small> · {w.actor}</small>}</h4>
            <p className="ai-who__about">{w.about}</p>
          </div>
        </div>
      })}
      {/* Who is answered by its people; a who answer that names none still has its words. */}
      {a.outcome === 'answer' && (!who || a.people.length === 0) && <p className="ai-panel__text ai-panel__text--lines">{a.text}</p>}
      {a.outcome === 'unsure' && <p className="ai-panel__text ai-panel__text--lines"><b>{lead.lead}</b> {lead.rest}</p>}
      {less && <AIProblem warn title={less.title} body={less.body}/>}
      {a.outcome === 'unsure' && a.cast.length > 0 && <>
        <h3 className="ai-panel__head">{episodeId ? 'In this episode' : 'In this film'}</h3>
        <p className="ai-panel__text">{castLine(a.cast)}</p>
      </>}
    </>
  }

  // Bottom left over the paused picture, the moment the answer is about: the
  // server's frame can be a little before the position asked.
  return <><p className="ai-paused">{pausedAt(position)}</p><SidePanel title={sceneHeading(ask.question)} className="ai-scene" onClose={onClose}>
    <PanelKeys onKey={onKey}/>
    {frame && <Frame answer={a} positionMs={position}/>}
    <ReadArea version={`${reply.status}/${a?.outcome ?? ''}/${ask.n}`}>{body}</ReadArea>
    {answered && a && <MadeBy bold="Made by AI" rest={madeFromWords(a)}/>}
    <div className="ai-panel__actions">
      <Button id="answer/resume" variant="primary" icon="play" autoFocus onPress={onResume}>Resume</Button>
      {next && <Button id={`answer/${next.id}`} onPress={() => onAsk(next.id)}>{next.words}</Button>}
      {again && <Button id="answer/again" onPress={onAgain}>Ask again</Button>}
    </div>
  </SidePanel></>
}
