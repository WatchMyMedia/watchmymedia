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
import { questionId, SCENE_ICON_ID } from '../player/keys'
import { AIProblem, MadeBy, WaitingLine, WaitLines } from './AIParts'
import { nextQuestion, pausedAt, personWords, SCENE_FAILED_TITLE, SCENE_GONE, SCENE_HINTS, SCENE_WAIT_BACK } from './aiWords'
import { useAIRefused, useAIStatus } from './useAI'
import './ai.css'

/** LG's pointer over the icon and its questions: resting there brings them out, leaving starts their fold. */
export type ScenePointer = { enter(): void; leave(): void }

/**
 * The questions about the scene, drawn with the controls (API level 44),
 * folded into one icon under the title: the gold spark on a round button,
 * named "Ask about this moment". The icon is not a stop for the arrows: ▲
 * from the controls brings the three questions out beside it, with its
 * name, and lands on one; ◀ ▶ move along them, OK asks, and ▼ or Return
 * folds them. LG's pointer resting on the icon brings them out too, the
 * icon then widening to hold its name; a click on a question asks. While a
 * question has focus, the line under them says what the keys do (not while
 * the pointer shows).
 */
export function SceneIcon({ out, iconFocused, questionFocused, onAsk, onIcon, pointer }: {
  /** The questions are out beside the icon. */
  out: boolean
  /** LG's pointer rests on the icon, so it has focus. */
  iconFocused: boolean
  questionFocused: boolean
  onAsk(question: SceneQuestion): void
  /** OK or a click on the icon: to the first question. */
  onIcon(): void
  pointer?: ScenePointer
}) {
  const hover = pointer && { onPointerEnter: pointer.enter, onPointerMove: pointer.enter, onPointerLeave: pointer.leave }
  return <>
    <div className="ai-qrow" role="group" aria-label={SCENE_ROW_LABEL} {...hover}>
      <button type="button" data-focus={SCENE_ICON_ID} className={`pl-btn ai-icon${iconFocused ? '' : ' pl-btn--round'}`}
        aria-label={SCENE_ROW_LABEL} aria-expanded={out} onClick={onIcon}>
        <Icon name="ai"/>{iconFocused && SCENE_ROW_LABEL}
      </button>
      {out && !iconFocused && <span className="ai-qname" aria-hidden="true">{SCENE_ROW_LABEL}</span>}
      {out && SCENE_QUESTIONS.map((q) =>
        <button key={q.id} type="button" data-focus={questionId(q.id)} className="pl-btn ai-q" onClick={() => onAsk(q.id)}>{q.words}</button>)}
    </div>
    {out && questionFocused && <p className="ai-qhint" aria-hidden="true"><Hint keys="ok">{SCENE_HINTS.ask}</Hint><Hint keys={['down', 'back']}>{SCENE_HINTS.down}</Hint></p>}
  </>
}

/** Under the controls, while the questions are folded: ▲ brings them out. */
export function SceneUpHint() {
  return <p className="ai-uphint" aria-hidden="true"><Hint keys="up">{SCENE_HINTS.up}</Hint></p>
}

const rem = (px: number) => `${px / 16}rem`

/** The frame's width in the panel, in the boards' pixels: small, with the scene's words beside it. */
const FRAME_W = 300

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
function ReadArea({ children, version, busy }: { children: ReactNode; version: string; busy?: boolean }) {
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
    aria-label={long ? 'The answer. Up and down move it.' : undefined} aria-busy={busy || undefined} onWheel={onWheel}>{children}</div>
}

/**
 * The answer at the side, with the picture paused (API level 44): the
 * question, the frame small with the answer's words beside it, then for
 * who is there each person's story before what picks them out, or why
 * there is no answer, and the line saying what AI made it from. Resume has
 * focus; beside it the next question. One question at one moment is asked
 * once: the answer is kept for a while after the panel closes, so a redraw,
 * a reconnect or the same question again doesn't ask again. A failure says
 * so here, with Ask again.
 *
 * While it is asked, lines stand where the answer will be and the line
 * under them says what is read, and after a while that the model is still
 * working; Resume keeps focus, and Return stops waiting and plays on.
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
  // An answer costs a call: the shared options keep it for half an hour by
  // the file, the moment, the question and the try (sceneAskCount picks it).
  // A refusal stays as it came: drawn again, it isn't asked again.
  const reply = useQuery({ ...sceneQuery(fileId, ask, { episodeId, subtitleLanguage }), retryOnMount: false })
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

  // Beside the frame, the answer's words; under it, the rest.
  let top: ReactNode
  let body: ReactNode
  if (reply.isPending) {
    top = <WaitLines widths={[100, 92, 64]}/>
    body = <>
      <WaitLines widths={[46, 96, 88]}/>
      <WaitLines widths={[40, 94, 58]}/>
      <WaitingLine line={askingLine(ask.positionMs, pictures)}/>
    </>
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
    // Who is there: the scene first, then each person's story, and what
    // picks them out after it, smaller; they can see what people look like,
    // and ask because they don't know why this person is here now. An
    // answer that names no one still has its words.
    if (a.outcome === 'unsure') top = <p className="ai-top__text ai-panel__text--lines"><b>{lead.lead}</b> {lead.rest}</p>
    else if (a.text.trim()) top = <p className="ai-top__text ai-panel__text--lines">{a.text}</p>
    body = <>
      {who && a.people.map((p) => {
        const w = personWords(p)
        return <div key={p.number} className="ai-who">
          <b className="ai-n" aria-hidden="true">{p.number}</b>
          <div className="ai-who__text">
            <h4 className="ai-who__name">{w.name}{w.actor && <small> · {w.actor}</small>}</h4>
            {w.story && <p className="ai-who__story">{w.story}</p>}
            <p className={`ai-who__how${w.story ? '' : ' ai-who__how--alone'}`}>{w.how}</p>
          </div>
        </div>
      })}
      {less && <AIProblem warn title={less.title} body={less.body}/>}
      {a.outcome === 'unsure' && a.cast.length > 0 && <>
        <h3 className="ai-panel__head">{episodeId ? 'In this episode' : 'In this film'}</h3>
        <p className="ai-panel__text">{castLine(a.cast)}</p>
      </>}
    </>
  }

  // Return while it is asked stops waiting and plays on, as Resume does; the
  // answer is still kept for this moment if it comes. Once it has come,
  // Return closes it and leaves the picture paused.
  const waiting = reply.isPending
  // Bottom left over the paused picture, the moment the answer is about: the
  // server's frame can be a little before the position asked.
  return <><p className="ai-paused">{pausedAt(position)}</p><SidePanel title={sceneHeading(ask.question)} className="ai-scene" onClose={waiting ? onResume : onClose}>
    <PanelKeys onKey={onKey}/>
    <ReadArea version={`${reply.status}/${a?.outcome ?? ''}/${ask.n}`} busy={waiting}>
      {(frame || top) && <div className="ai-top">{frame && <Frame answer={a} positionMs={position}/>}{top}</div>}
      {body}
    </ReadArea>
    {answered && a && <MadeBy bold="Made by AI" rest={madeFromWords(a)}/>}
    <div className="ai-panel__actions">
      <Button id="answer/resume" variant="primary" icon="play" autoFocus onPress={onResume}>Resume</Button>
      {next && <Button id={`answer/${next.id}`} onPress={() => onAsk(next.id)}>{next.words}</Button>}
      {again && <Button id="answer/again" onPress={onAgain}>Ask again</Button>}
      {waiting && <p className="ai-panel__hint"><Hint keys="back">{SCENE_WAIT_BACK}</Hint></p>}
    </div>
  </SidePanel></>
}
