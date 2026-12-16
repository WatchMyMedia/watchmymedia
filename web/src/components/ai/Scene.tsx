import { useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useAuth } from '../../authContext'
import { sceneQuery, type SceneAnswer, type SceneAsk, type SceneQuestion } from '../../api/ai'
import {
  askingLine, at, castLine, leadSentence, lessToGoOn, limitWords, madeFromWords, otherQuestions, personHow, sceneFailed, sceneHeading,
  SCENE_QUESTIONS, SCENE_ROW_LABEL, SCENE_TYPE_PLACEHOLDER,
} from '../../lib/ai/scene'
import { afterClick, focusOpens, HOVER_OPEN_MS, LEAVE_FOLD_MS, leaveFolds, nudgeRight, onLift, panelKey, type OpenedBy } from '../../lib/ai/askPanel'
import { isAIUnavailable } from '../../lib/ai/words'
import { settingsHref } from '../../lib/settingsRoutes'
import { errorText, useMedia } from '../settings/hooks'
import { Icon, IconButton } from '../Icon'
import { PlayerSheet } from '../PlayerPanels'
import { playerButton } from '../playerStyles'
import { useNow } from '../useNow'
import { AISpark, MadeByAI } from './MadeBy'
import { Waiting } from './Waiting'

/** The field for a question in the person's own words, with its Ask button. In the icon's panel it is a stop of the panel's own, out of the Tab order. */
function TypeField({ onAsk, label, inPanel = false }: { onAsk: (text: string) => void; label: string; inPanel?: boolean }) {
  const [text, setText] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!text.trim()) return
    onAsk(text.trim())
    setText('')
  }
  const stop = inPanel ? -1 : undefined
  return (
    <form onSubmit={submit} className={`flex min-h-9 items-center rounded-full bg-ground pl-3.5 pr-1 ring-1 ring-inset ring-line-3 focus-within:ring-accent ${inPanel ? 'mb-0.5 w-full max-md:min-h-11' : ''}`}>
      <label className="min-w-0 flex-1">
        <span className="sr-only">{label}</span>
        <input type="text" tabIndex={stop} value={text} onChange={(e) => setText(e.target.value)} placeholder={SCENE_TYPE_PLACEHOLDER} className="w-full bg-transparent text-[13.5px] text-neutral-100 placeholder:text-neutral-400 focus:outline-none" />
      </label>
      <IconButton type="submit" tabIndex={stop} label="Ask" icon="arrow-right" size={16} tip="below-end" className={`grid size-7 place-items-center rounded-full text-neutral-100 hover:bg-white/14 ${inPanel ? 'max-md:size-9' : ''}`} />
    </form>
  )
}

const iconLook = (asked: boolean, open: boolean) =>
  `${playerButton} touch-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent ${
    asked ? 'bg-accent/16 ring-1 ring-inset ring-accent' : open ? 'bg-white/14' : ''
  }`

/**
 * The questions folded into one icon, the first of the player's round
 * buttons at the top right. It opens by itself: the pointer resting on it,
 * or keyboard focus arriving with Tab, shows its panel (its name, the
 * questions and the field), Down goes in, and a click or Enter asks. A
 * finger can press it, slide to a question and lift to ask, in one touch.
 * The player draws it only where a question can be asked, never greyed; it
 * is lit while an answer is open and stays folded after one. The rules are
 * `src/lib/ai/askPanel.ts`.
 */
export function SceneIcon({ asked, onAsk, onOpenChange }: {
  /** An answer is open. */
  asked: boolean
  onAsk: (question: SceneQuestion, text?: string) => void
  /** Told when the panel opens and folds, so the controls stay up while it is open. */
  onOpenChange?: (open: boolean) => void
}) {
  const [shown, setShown] = useState<{ by: OpenedBy } | null>(null)
  const open = shown !== null
  // The stop under a finger sliding from the icon.
  const [under, setUnder] = useState<string>()
  const wrap = useRef<HTMLDivElement>(null)
  const icon = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const openTimer = useRef(0)
  const foldTimer = useRef(0)
  const lastKey = useRef<{ key: string; at: number }>(undefined)
  const finger = useRef<{ opened: boolean } | null>(null)
  const skipClick = useRef(false)
  const quietFocus = useRef(false)
  const focusAfter = useRef<number | null>(null)
  const panelId = useId()

  const stopTimers = () => {
    window.clearTimeout(openTimer.current)
    window.clearTimeout(foldTimer.current)
  }
  const show = (by: OpenedBy) => {
    stopTimers()
    setShown({ by })
  }
  const fold = () => {
    stopTimers()
    setShown(null)
    setUnder(undefined)
  }
  // Focus put back on the icon never opens it.
  const focusIcon = () => {
    quietFocus.current = true
    icon.current?.focus({ preventScroll: true })
    quietFocus.current = false
  }
  const stops = () => Array.from(panel.current?.querySelectorAll<HTMLElement>('[data-ask-stop]') ?? [])
  const focusStop = (el?: HTMLElement) => (el?.querySelector<HTMLElement>('input') ?? el)?.focus({ preventScroll: true })
  const stopAt = (x: number, y: number) => {
    const el = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-ask-stop]')
    return el && panel.current?.contains(el) ? el.dataset.askStop : undefined
  }
  // Asking folds the panel; the answer gives focus back to the icon when it closes.
  const ask = (question: SceneQuestion, text?: string) => {
    focusIcon()
    fold()
    onAsk(question, text)
  }

  useEffect(() => {
    onOpenChange?.(open)
    return () => onOpenChange?.(false)
  }, [open, onOpenChange])

  useEffect(() => {
    const note = (e: KeyboardEvent) => {
      lastKey.current = { key: e.key, at: performance.now() }
    }
    window.addEventListener('keydown', note, true)
    return () => {
      window.removeEventListener('keydown', note, true)
      window.clearTimeout(openTimer.current)
      window.clearTimeout(foldTimer.current)
    }
  }, [])

  // A press anywhere else folds it.
  useEffect(() => {
    if (!open) return
    const away = (e: PointerEvent) => {
      if (wrap.current?.contains(e.target as Node)) return
      window.clearTimeout(openTimer.current)
      window.clearTimeout(foldTimer.current)
      setShown(null)
      setUnder(undefined)
    }
    window.addEventListener('pointerdown', away, true)
    return () => window.removeEventListener('pointerdown', away, true)
  }, [open])

  // Once drawn: kept inside the window, as it changes too, and focus where Down asked for it.
  useLayoutEffect(() => {
    const p = panel.current
    if (!open || !p) return
    const place = () => {
      p.style.translate = ''
      const nudge = nudgeRight(p.getBoundingClientRect().left)
      if (nudge) p.style.translate = `${nudge}px 0`
    }
    place()
    const to = focusAfter.current
    focusAfter.current = null
    if (to !== null) focusStop(stops()[to])
    window.addEventListener('resize', place)
    return () => window.removeEventListener('resize', place)
  }, [open])

  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    skipClick.current = false
    const t = e.target as HTMLElement
    const all = stops()
    const stop = t.closest<HTMLElement>('[data-ask-stop]')
    const at = t === icon.current || !stop ? 'icon' : all.indexOf(stop)
    // Tab leaves from the icon, so the next stop is Cast and the one before is Back.
    if (e.key === 'Tab') {
      if (t !== icon.current && panel.current?.contains(t)) focusIcon()
      return
    }
    if (!open) {
      if (t === icon.current && e.key === 'ArrowDown') {
        e.preventDefault()
        focusAfter.current = 0
        show('focus')
      }
      return
    }
    const to = panelKey(e.key, at, all.length)
    if (to === null) return
    e.preventDefault()
    if (to === 'fold') {
      if (t !== icon.current) focusIcon()
      fold()
    } else if (to === 'icon') focusIcon()
    else focusStop(all[to])
  }

  return (
    <div
      ref={wrap}
      className="relative"
      data-player-keys={open ? 'off' : undefined}
      onKeyDown={onKeyDown}
      onBlur={(e) => {
        if (open && !wrap.current?.contains(e.relatedTarget as Node | null)) fold()
      }}
      onPointerEnter={(e) => {
        if (e.pointerType === 'mouse') window.clearTimeout(foldTimer.current)
      }}
      onPointerLeave={(e) => {
        if (e.pointerType !== 'mouse' || !shown || !leaveFolds(shown.by, !!panel.current?.contains(document.activeElement))) return
        window.clearTimeout(foldTimer.current)
        foldTimer.current = window.setTimeout(fold, LEAVE_FOLD_MS)
      }}
    >
      <IconButton
        ref={icon}
        label={SCENE_ROW_LABEL}
        tip="below-end"
        aria-expanded={open}
        aria-controls={open ? panelId : undefined}
        className={iconLook(asked, open)}
        onFocus={() => {
          if (!quietFocus.current && !open && focusOpens(lastKey.current, performance.now())) show('focus')
        }}
        onClick={() => {
          if (skipClick.current) {
            skipClick.current = false
            return
          }
          const next = afterClick(open, shown?.by)
          if (next.open) show(next.openedBy ?? 'click')
          else fold()
        }}
        onPointerEnter={(e) => {
          if (e.pointerType !== 'mouse' || open) return
          window.clearTimeout(openTimer.current)
          openTimer.current = window.setTimeout(() => show('hover'), HOVER_OPEN_MS)
        }}
        onPointerLeave={(e) => {
          if (e.pointerType === 'mouse') window.clearTimeout(openTimer.current)
        }}
        onPointerDown={(e) => {
          skipClick.current = false
          if (e.pointerType === 'mouse') return
          // A finger: open now, and let it slide to a question and lift there.
          finger.current = { opened: !open }
          skipClick.current = true
          if (!open) show('press')
        }}
        onPointerMove={(e) => {
          if (finger.current) setUnder(stopAt(e.clientX, e.clientY))
        }}
        onPointerUp={(e) => {
          const f = finger.current
          finger.current = null
          if (!f) return
          setUnder(undefined)
          const onIcon = !!icon.current?.contains(document.elementFromPoint(e.clientX, e.clientY))
          const lift = onLift({ onIcon, openedByPress: f.opened, under: stopAt(e.clientX, e.clientY) })
          if (lift === 'fold') fold()
          else if (lift === 'field') focusStop(stops().at(-1))
          else if (lift !== 'stay') {
            const q = SCENE_QUESTIONS[lift.ask]
            if (q) ask(q.id)
          }
        }}
        onPointerCancel={() => {
          finger.current = null
          setUnder(undefined)
        }}
      >
        <AISpark size={22} />
      </IconButton>
      {open && (
        <div ref={panel} id={panelId} role="group" aria-label={SCENE_ROW_LABEL} tabIndex={-1} className="menu absolute right-0 top-[calc(100%+6px)] w-72 outline-none max-md:w-70">
          <div aria-hidden="true" className="menu-cap min-h-7">{SCENE_ROW_LABEL}</div>
          {SCENE_QUESTIONS.map((q, i) => (
            <button
              key={q.id}
              type="button"
              tabIndex={-1}
              data-ask-stop={i}
              onClick={() => ask(q.id)}
              className={`menu-item focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent max-md:min-h-11 ${under === String(i) ? 'bg-raise' : ''}`}
            >
              {q.words}
            </button>
          ))}
          <div aria-hidden="true" className="menu-sep" />
          <div data-ask-stop="field">
            <TypeField inPanel label="Ask something else about this moment" onAsk={(text) => ask('own', text)} />
          </div>
        </div>
      )}
    </div>
  )
}

/** The frame the answer is about, with each person's number where they are. */
function Frame({ answer, positionMs }: { answer?: SceneAnswer; positionMs: number }) {
  const ratio = answer?.frameWidth && answer.frameHeight ? `${answer.frameWidth} / ${answer.frameHeight}` : '16 / 9'
  return (
    <span role="img" aria-label={`The picture at ${at(positionMs)}`} className="relative block shrink-0 overflow-hidden rounded-[10px] bg-surface-2 ring-1 ring-inset ring-line-2" style={{ aspectRatio: ratio }}>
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
 * Resume or Close. The answer scrolls under the question, and what to do
 * next stays at the foot however long it is: the other questions, the
 * field and Resume, with the made-by line over them from md up and at the
 * end of the answer below it.
 */
export function SceneAnswerSheet({ fileId, ask, episodeId, subtitleLanguage, onAsk, onResume }: {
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

  // What it was made from goes under the answer at phone width, where the
  // sheet is short and the words need the room; beside the picture it sits
  // over the next questions. One line, placed by the width.
  const wide = useMedia('(min-width: 768px)')
  const madeBy = answered && a ? <MadeByAI bold="Made by AI">{madeFromWords(a)}</MadeByAI> : null

  const footer = (
    <div className="flex flex-col gap-3 border-t border-line-2 pt-4">
      {answered && a && (
        <>
          {wide && madeBy}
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
  )

  return (
    <PlayerSheet title={sceneHeading(ask.question, ask.text)} closeLabel="Close and resume" onClose={onResume} footer={footer} bodyKey={`${ask.question}/${ask.n}/${ask.text ?? ''}`}>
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
      {!wide && madeBy}
    </PlayerSheet>
  )
}

