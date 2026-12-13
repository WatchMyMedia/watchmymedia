import { useEffect, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useAuth } from '../../authContext'
import { sceneQuery, type SceneAnswer, type SceneAsk, type SceneQuestion } from '../../api/ai'
import {
  askingLine, at, castLine, leadSentence, lessToGoOn, limitWords, madeFromWords, otherQuestions, personHow, sceneFailed,
  SCENE_QUESTIONS, SCENE_ROW_LABEL, SCENE_TYPE_PLACEHOLDER,
} from '../../lib/ai/scene'
import { isAIUnavailable } from '../../lib/ai/words'
import { settingsHref } from '../../lib/settingsRoutes'
import { errorText } from '../settings/hooks'
import { Icon, IconButton } from '../Icon'
import { useNow } from '../useNow'
import { AISpark, MadeByAI } from './MadeBy'
import { Waiting } from './Waiting'

const pill = (on: boolean) =>
  `inline-flex min-h-9 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full px-3.5 text-[13.5px] font-medium ring-1 ring-inset backdrop-blur ${
    on ? 'bg-accent/20 text-accent ring-accent' : 'bg-ground/60 text-neutral-100 ring-white/20 hover:bg-white/14'
  }`

/** The field for a question in the person's own words, with its Ask button. */
function TypeField({ onAsk, label, className = '' }: { onAsk: (text: string) => void; label: string; className?: string }) {
  const [text, setText] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!text.trim()) return
    onAsk(text.trim())
    setText('')
  }
  return (
    <form onSubmit={submit} className={`flex min-h-9 items-center rounded-full bg-ground/60 pl-3.5 pr-1 ring-1 ring-inset ring-white/20 focus-within:ring-accent ${className}`}>
      <label className="min-w-0 flex-1">
        <span className="sr-only">{label}</span>
        <input type="text" value={text} onChange={(e) => setText(e.target.value)} placeholder={SCENE_TYPE_PLACEHOLDER} className="w-full bg-transparent text-[13.5px] text-neutral-100 placeholder:text-neutral-400 focus:outline-none" />
      </label>
      <IconButton type="submit" label="Ask" icon="arrow-right" size={16} tip="below-end" className="grid size-7 place-items-center rounded-full text-neutral-100 hover:bg-white/14" />
    </form>
  )
}

/**
 * The row of questions over the picture, under the player's title. The
 * player draws it only where a question can be asked; never greyed.
 */
export function SceneRow({ asked, onAsk }: { asked?: SceneQuestion; onAsk: (question: SceneQuestion, text?: string) => void }) {
  return (
    <div role="group" aria-label={SCENE_ROW_LABEL} data-player-keys="off" onClick={(e) => e.stopPropagation()} className="flex items-center gap-2 overflow-x-auto px-2 pb-1 [scrollbar-width:none] md:px-7">
      {SCENE_QUESTIONS.map((q, i) => (
        <button key={q.id} type="button" aria-pressed={asked === q.id} onClick={() => onAsk(q.id)} className={pill(asked === q.id)}>
          {i === 0 && <AISpark size={15} />}
          {q.words}
        </button>
      ))}
      <TypeField label="Ask something else about this moment" onAsk={(text) => onAsk('own', text)} className="w-[230px] shrink-0 max-md:hidden" />
    </div>
  )
}

/** The frame the answer is about, with each person's number where they are. */
function Frame({ answer, positionMs }: { answer?: SceneAnswer; positionMs: number }) {
  const ratio = answer?.frameWidth && answer.frameHeight ? `${answer.frameWidth} / ${answer.frameHeight}` : '16 / 9'
  return (
    <span role="img" aria-label={`The picture at ${at(positionMs)}`} className="relative block overflow-hidden rounded-[10px] bg-surface-2 ring-1 ring-inset ring-line-2" style={{ aspectRatio: ratio }}>
      {answer?.frame && <img src={answer.frame} alt="" className="absolute inset-0 h-full w-full object-cover" />}
      {answer?.people.map((p) =>
        p.box ? (
          <span key={p.number} aria-hidden="true">
            <i className="absolute rounded-[4px] ring-2 ring-accent" style={{ left: `${p.box.x * 100}%`, top: `${p.box.y * 100}%`, width: `${p.box.width * 100}%`, height: `${p.box.height * 100}%` }} />
            <b className="absolute grid size-6 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-accent text-[12px] font-bold text-ground" style={{ left: `${p.box.x * 100}%`, top: `${p.box.y * 100}%` }}>{p.number}</b>
          </span>
        ) : null,
      )}
      <span className="absolute bottom-2 right-2 rounded-md bg-black/70 px-1.5 py-0.5 text-[12px] tabular-nums text-neutral-100">{at(positionMs)}</span>
    </span>
  )
}

/**
 * The answer sheet: the question, the frame, then the answer, the people
 * in the shot, or why there is none. The picture stays paused until
 * Resume or Close.
 */
export function SceneAnswerBody({ fileId, ask, episodeId, subtitleLanguage, onAsk, onResume }: {
  fileId: number
  ask: SceneAsk
  episodeId?: number
  subtitleLanguage?: string
  /** again: Ask again, which asks anew even where an answer is kept. */
  onAsk: (question: SceneQuestion, text?: string, again?: boolean) => void
  onResume: () => void
}) {
  const auth = useAuth()
  const now = new Date(useNow(60_000))
  const reply = useQuery(sceneQuery(fileId, ask, { episodeId, subtitleLanguage }))
  const a = reply.data
  const failure = a?.outcome === 'failed' ? a.failure : undefined
  const unavailable = reply.isError && isAIUnavailable(reply.error)
  // Questions while watching went away for this person: the row goes with the next status.
  useEffect(() => {
    if (unavailable) void auth.refresh()
  }, [unavailable, auth])
  const answered = a && a.outcome !== 'failed'
  const position = a?.positionMs ?? ask.positionMs
  const again = () => onAsk(ask.question, ask.text, true)
  const less = a && answered ? lessToGoOn(a.madeFrom) : undefined
  // The frame is drawn while a picture may come, and kept only when one did.
  const pictures = auth.user?.ai?.key?.pictures !== false
  const frame = a ? !!a.frame : pictures

  return (
    <>
      {frame && <Frame answer={a} positionMs={position} />}
      {reply.isPending && <Waiting line={askingLine(ask.positionMs, pictures)} />}

      {a?.outcome === 'answer' && ask.question === 'who' && a.people.length > 0 && (
        <>
          {/* The story first: someone who asks who is there can see what they
              look like, and wants to know why they are in the scene. What picks
              each person out, and how the model knows them, come after and smaller. */}
          {a.text.trim() && <p className="whitespace-pre-line text-[14px] leading-[1.6] text-neutral-200">{a.text}</p>}
          {a.people.map((p) => (
            <div key={p.number} className="flex gap-3">
              <b aria-hidden="true" className="mt-0.5 grid size-6 shrink-0 place-items-center rounded-full bg-accent text-[12px] font-bold text-ground">{p.number}</b>
              <div className="min-w-0 text-[13.5px] leading-[1.55]">
                <h4 className="text-[15px] font-semibold">
                  {p.character ?? `Person ${p.number}`}
                  {p.actor && <small className="text-[13px] font-normal text-neutral-400"> · played by {p.actor}</small>}
                </h4>
                {p.story && <p className="mt-0.5 text-[14px] text-neutral-200">{p.story}</p>}
                <p className={p.story ? 'mt-1 text-[12.5px] text-neutral-400' : 'mt-0.5 text-neutral-400'}>{personHow(p)}</p>
              </div>
            </div>
          ))}
          {a.people.some((p) => p.alsoIn.length > 0 && p.personId) && (
            <>
              <h3 className="text-[13px] font-semibold uppercase tracking-[.06em] text-neutral-400">Also in your library</h3>
              <p className="text-[13.5px] leading-[1.7] text-neutral-300">
                {a.people.filter((p) => p.alsoIn.length > 0 && p.personId).map((p, i) => (
                  <span key={p.number}>
                    {i > 0 && <br />}
                    <Link to="/people/$personId" params={{ personId: String(p.personId) }} className="text-neutral-100 underline-offset-2 hover:underline">{p.actor}</Link>
                    {' · '}
                    {p.alsoIn.map((t) => t.title).join(', ')}
                  </span>
                ))}
              </p>
            </>
          )}
        </>
      )}
      {a?.outcome === 'answer' && !(ask.question === 'who' && a.people.length > 0) && <p className="whitespace-pre-line text-[14px] leading-[1.6] text-neutral-200">{a.text}</p>}

      {a?.outcome === 'unsure' && (
        <>
          <p className="text-[14px] leading-[1.6] text-neutral-300">
            <b className="font-semibold text-neutral-100">{leadSentence(a.text).lead}</b> {leadSentence(a.text).rest}
          </p>
        </>
      )}
      {less && (
        <div className="rounded-[10px] border border-orange-900 bg-orange-950/50 px-3.5 py-3 text-[13px] text-neutral-300">
          <b className="block font-semibold text-orange-300">{less.title}</b>
          {less.body}
        </div>
      )}
      {a?.outcome === 'unsure' && a.cast.length > 0 && (
        <>
          <h3 className="text-[13px] font-semibold uppercase tracking-[.06em] text-neutral-400">{episodeId ? 'In this episode' : 'In this film'}</h3>
          <p className="text-[13.5px] leading-[1.6] text-neutral-300">{castLine(a.cast)}</p>
        </>
      )}

      {failure?.reason === 'limit' && (
        <>
          <div className="rounded-[10px] border border-orange-900 bg-orange-950/50 px-3.5 py-3 text-[13px] text-neutral-300">
            <b className="block font-semibold text-orange-300">{limitWords(failure, now).title}</b>
            {limitWords(failure, now).body}
          </div>
          {failure.whose !== 'own' && (
            <>
              <p className="text-[13px] text-neutral-400">{limitWords(failure, now).own}</p>
              <div>
                <a href={settingsHref('ai', 'add')} className="btn btn-sm">Add your key</a>
              </div>
            </>
          )}
        </>
      )}
      {((failure && failure.reason !== 'limit') || (reply.isError && !unavailable) || unavailable) && (
        <div role="alert" className="rounded-[10px] border border-red-900 bg-red-950/60 px-3.5 py-3 text-[13px] text-neutral-300">
          <b className="block font-semibold text-red-300">Couldn’t get an answer</b>
          {sceneFailed(failure, position, reply.isError ? errorText(reply.error) : undefined)}
          {!unavailable && (
            <div className="mt-2.5">
              <button type="button" className="btn btn-sm" onClick={again}>Ask again</button>
            </div>
          )}
        </div>
      )}

      <div className="mt-auto flex flex-col gap-3 border-t border-line-2 pt-4">
        {answered && a && (
          <>
            <MadeByAI bold="Made by AI">{madeFromWords(a)}</MadeByAI>
            <div className="flex flex-wrap gap-2">
              {otherQuestions(ask.question).map((q) => (
                <button key={q.id} type="button" className="chip" onClick={() => onAsk(q.id)}>{q.words}</button>
              ))}
            </div>
            <TypeField label="Ask something else" onAsk={(text) => onAsk('own', text)} />
          </>
        )}
        <button type="button" className="btn btn-primary justify-center" onClick={onResume}>
          <Icon name="play" size={16} />
          Resume at {at(ask.positionMs)}
        </button>
      </div>
    </>
  )
}

