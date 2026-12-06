import { Key } from '../../ui/Keys'
import { Icon, Tip } from '../../ui/Icon'
import { useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import type { LiveChannel, LiveQuality } from '../../../src/api/liveTV'
import { nowAndNext, panelPicture, progress, timeRange } from '../../../src/lib/liveGuide'
import type { LivePlaybackState } from '../../player'
import { useKeys } from '../../app/hooks'
import { Button } from '../../ui/Button'
import { showNote } from '../../ui/notes'
import { Row } from '../../ui/Row'
import { placeholderTone } from '../../ui/tones'
import { VScroll } from '../../ui/VScroll'
import { ProgrammeArt } from './ChannelArt'
import { useNow } from './clock'
import type { LiveProblem, ProblemAction } from './liveProblems'
import { stillWatchingWords } from './liveProblems'
import { PROMPT_GRACE_S } from './liveRemote'
import { AT_LIVE_NOTE, favouritesFirst, liveBadge, nextWords, onNowLine, takeoverLine } from './livePlayerModel'
import { channelLabel, clockWords, leftWords, onNowCards, qualityOptions } from './liveWords'
import { OnNowCardButton } from './OnNowRow'

// The Live TV player's parts, drawn to the couch: the banner that leads
// with the programme, how long is left and what is next; the controls a
// press on OK brings up; On now from the left; Quality from the right; and
// the problems as dialogs over the picture or a page of their own.

const ms = (iso: string) => Date.parse(iso)

/** The channel's number in a white chip, as the guide draws it. */
export function ChannelChip({ number }: { number: string }) {
  return <span className="lp-chan">{number}</span>
}

/** Live in red, or where the picture is when it isn't (Paused, Behind live, Tuning with its spinner) in grey. */
function Badge({ state, tuning }: { state: Pick<LivePlaybackState, 'paused' | 'behind'>; tuning: boolean }) {
  const b = liveBadge({ tuning, paused: state.paused, behind: state.behind })
  return <span className={`lp-badge${b.live ? '' : ' lp-badge--grey'}`} role={tuning ? 'status' : undefined}>
    {tuning ? <span className="tv-spinner lp-badge__spin" aria-hidden="true"/> : <span className="lp-badge__dot"/>}{b.words}
  </span>
}

/** The clock, top right inside the safe area. */
export function TopClock({ now }: { now: number }) {
  return <p className="lp-clock" aria-hidden="true">{clockWords(now)}</p>
}

/**
 * The banner at the foot, on its own: the programme's picture, the channel,
 * the title (and New), how long is left with the programme's bar and its
 * times, what is next, and at the right the keys that work now. While a
 * change tunes over the old picture, Return stays on `stayOn`.
 */
export function ChannelBanner({ channel, state, now, listings, tuning, stayOn }: { channel: LiveChannel; state: LivePlaybackState; now: number; listings: boolean; tuning: boolean; stayOn?: string }) {
  const { now: on, next } = nowAndNext(channel, now)
  const named = listings && on ? on.title : channel.name
  const tone = placeholderTone(named)
  return <section className="lp-banner" role="status" aria-label={`Now on ${channel.number}`}>
    <div className="lp-banner__pic" style={{ '--ph-a': tone[0], '--ph-b': tone[1] } as CSSProperties}>
      {listings && on && panelPicture(on) ? <ProgrammeArt channel={channel} programme={on} size="banner" overlay={false}/> : <span className="lp-banner__plain">{named}</span>}
    </div>
    <div className="lp-banner__body">
      <div className="lp-banner__chan"><ChannelChip number={channel.number}/><span className="lp-banner__name">{channel.name}</span><Badge state={state} tuning={tuning}/></div>
      <div className="lp-banner__titleline">
        <h1 className="lp-banner__title">{listings && on ? on.title : channel.name}</h1>
        {listings && on?.new && <span className="tv-badge tv-badge--gold">New</span>}
      </div>
      {listings && on ? <>
        <div className="lp-banner__time">
          <b>{leftWords(ms(on.end), now)}</b>
          <span className="tv-bar lp-banner__bar" role="img" aria-label={`${Math.round(progress(on, now))}% through`}><i style={{ width: `${progress(on, now)}%` }}/></span>
          <span className="tv-muted">{timeRange(ms(on.start), ms(on.end), ' – ')}</span>
        </div>
        {nextWords(next) && <p className="lp-banner__next">{nextWords(next)}</p>}
      </> : <p className="lp-banner__next">No listings for this channel</p>}
    </div>
    <p className="lp-hints lp-banner__hints" aria-hidden="true">
      {stayOn ? <span><Key k="back"/>Stay on {stayOn}</span> : <>
        <span><Key k="left-up-down"/>On now</span>{listings && <span><Key k="right"/>Guide</span>}<span><Key k="ok"/>More</span>
      </>}
    </p>
  </section>
}

export type ControlsProps = {
  state: LivePlaybackState
  channel: LiveChannel
  now: number
  listings: boolean
  /** The programme on now can be recorded here: Record shows. */
  canRecord: boolean
  /** A recording takes this tuner soon, and this person may stop it: Don't record it shows. */
  takeoverCancel: boolean
  quality: string
  onToggle(): void
  onLive(): void
  onRecord(): void
  /** Go to channel's pad, on a remote without number keys. */
  onGoTo?(): void
  onCancelTakeover(): void
  onOnNow(): void
  /** The guide over the picture; none without listings. */
  onGuide?(): void
  onQuality(): void
  /** Back, for the pointer (LG): where the player was opened from. */
  onBack(): void
  /** What the keys do with the controls hidden. */
  note: string
}

/**
 * The controls, on OK: the channel and programme at the top left; at the
 * foot Live (or where the picture is), what is left and next over the
 * programme's bar, then Pause, Go live (dimmed while live), Record, and On
 * now, Guide and Quality; one line says what the keys do with them hidden.
 */
export function Controls(p: ControlsProps) {
  const { state, channel, now, listings } = p
  const { now: on, next } = nowAndNext(channel, now)
  const atLive = !state.behind && !state.paused
  const line = [channel.name, listings && on ? timeRange(ms(on.start), ms(on.end), ' – ') : undefined].filter(Boolean).join(' · ')
  return <>
    <header className="lp-head">
      <button type="button" className="lp-btn lp-btn--round lp-head__back tv-pointer-only" aria-label="Back" tabIndex={-1} onClick={p.onBack}><Icon name="chev-left"/><Tip place="below">Back</Tip></button>
      <ChannelChip number={channel.number}/>
      <div className="lp-head__text"><h1 className="lp-head__title">{listings && on ? on.title : channel.name}</h1>{line && <p className="lp-head__line">{line}</p>}</div>
    </header>
    <section className="lp-foot" aria-label="Live controls">
      <div className="lp-foot__line">
        <Badge state={state} tuning={false}/>
        {listings && on && <span className="lp-foot__left"><b>{leftWords(ms(on.end), now)}</b>{nextWords(next) && <span>{nextWords(next)}</span>}</span>}
      </div>
      <div className="lp-bar" role="img" aria-label={atLive ? 'At live' : 'Behind live'}>
        <i className="lp-bar__got" style={{ width: `${listings && on ? progress(on, now) : 100}%` }}/>
        <i className="lp-bar__knob" style={{ left: `${listings && on ? progress(on, now) : 100}%` }}/>
      </div>
      <div className="lp-row" data-group="live-controls">
        <button type="button" className="lp-btn lp-btn--big" data-focus="live/play" data-autofocus aria-label={state.paused ? 'Play' : 'Pause'} onClick={p.onToggle}>
          <Icon name={state.paused ? 'play' : 'pause'}/>
        </button>
        <button type="button" className="lp-btn" data-focus="live/golive" aria-disabled={atLive || undefined} onClick={atLive ? () => showNote(AT_LIVE_NOTE, 'info') : p.onLive}><Icon name="next"/>Go live</button>
        {p.canRecord && <button type="button" className="lp-btn" data-focus="live/record" onClick={p.onRecord}><span className="lp-dot"/>Record</button>}
        {p.takeoverCancel && <button type="button" className="lp-btn" data-focus="live/cancel" onClick={p.onCancelTakeover}>Don’t record it</button>}
        <span className="lp-row__fill"/>
        {p.onGoTo && <button type="button" className="lp-btn" data-focus="live/goto" onClick={p.onGoTo}><Icon name="keypad"/>Go to channel</button>}
        <button type="button" className="lp-btn" data-focus="live/onnow" onClick={p.onOnNow}><Icon name="list"/>On now</button>
        {p.onGuide && <button type="button" className="lp-btn" data-focus="live/guide" onClick={p.onGuide}><Icon name="guide"/>Guide</button>}
        <button type="button" className="lp-btn" data-focus="live/quality" onClick={p.onQuality}><Icon name="sliders"/>Quality<small>{p.quality}</small></button>
      </div>
      <p className="lp-note">{p.note}</p>
    </section>
  </>
}

/**
 * On now, from the left: Last channel first, then every channel with what
 * is on, favourites first. Moving tunes nothing; OK changes channel (on the
 * one being watched it only closes), and Right or Back closes.
 */
export function OnNowPanel({ channels, current, last, listings, now, onWatch, onClose }: {
  channels: readonly LiveChannel[]; current?: string; last?: LiveChannel; listings: boolean; now: number; onWatch(c: LiveChannel): void; onClose(): void
}) {
  const { cards, favourites } = favouritesFirst(onNowCards(channels, now))
  const [focused, setFocused] = useState<string>()
  const focusedChannel = focused === 'onnow/last' ? last : cards.find((c) => `onnow/${c.channel.id}` === focused)?.channel
  // On the channel being watched, OK closes the panel as ▶ and Back do.
  const closes = !focusedChannel || focusedChannel.id === current
  const lastOn = last && listings ? nowAndNext(last, now).now : undefined
  return <aside className="tv-panel tv-panel--left lp-onnow" aria-label={listings ? 'On now' : 'Channels'} onFocus={(e) => setFocused((e.target as HTMLElement).dataset?.focus)}>
    <div className="lp-onnow__head"><h2 className="tv-panel__title">{listings ? 'On now' : 'Channels'}</h2>{favourites && <p className="tv-panel__sub">Favourites first</p>}</div>
    <div className="tv-panel__body">
      <VScroll className="lp-onnow__list" pad={24}>
        {last && <button type="button" className="tv-option lp-crow lp-crow--last" data-focus="onnow/last" aria-label={`Last channel, ${channelLabel(last)}${lastOn ? `, ${lastOn.title}` : ''}`} onClick={() => onWatch(last)}>
          <span className="lp-crow__icon" aria-hidden="true"><Icon name="last-channel"/></span>
          <span className="lp-crow__text">
            <span className="lp-crow__title">Last channel</span>
            <span className="lp-crow__sub">{[channelLabel(last), lastOn?.title].filter(Boolean).join(' · ')}</span>
          </span>
        </button>}
        {cards.map((c) => {
          const on = c.channel.id === current
          const next = listings ? nowAndNext(c.channel, now).next : undefined
          return <button key={c.channel.id} type="button" className="tv-option lp-crow" data-focus={`onnow/${c.channel.id}`} data-autofocus={on || undefined} aria-current={on || undefined}
            aria-label={on ? `Watching ${channelLabel(c.channel)}` : c.label} onClick={() => { if (on) onClose(); else onWatch(c.channel) }}>
            <ChannelChip number={c.channel.number}/>
            <span className="lp-crow__text">
              <span className="lp-crow__title">{listings && c.programme ? c.title : c.channel.name}</span>
              <span className="lp-crow__sub">{listings ? onNowLine(c, next) : c.channel.name}</span>
              {listings && c.programme && <span className="tv-bar lp-crow__bar"><i style={{ width: `${Math.round(c.progress * 100)}%` }}/></span>}
            </span>
            {on && <span className="lp-crow__watching">Watching</span>}
          </button>
        })}
      </VScroll>
    </div>
    <p className="lp-hints tv-panel__foot" aria-hidden="true">{closes ? <span><Key k="ok"/><Key k="right"/><Key k="back"/>Close</span>
      : <><span><Key k="ok"/>Watch {focusedChannel.number}</span><span><Key k="right"/><Key k="back"/>Close</span></>}</p>
  </aside>
}

/** Quality, from the right: Automatic and the fixed steps, kept for this TV; a fixed one tunes again at live. */
export function QualityPanel({ state, onPick }: { state: LivePlaybackState; onPick(q: LiveQuality): void }) {
  return <aside className="tv-panel lp-quality" aria-label="Quality">
    <h2 className="tv-panel__title">Quality</h2>
    <p className="tv-panel__sub">Automatic follows your connection without stopping the picture. A fixed quality tunes {state.channel?.number ?? 'the channel'} again, at live.</p>
    <div className="tv-panel__body">
      {qualityOptions(state.qualities, state.autoStep).map((q) => <button key={q.id} type="button" role="menuitemradio" aria-checked={q.id === state.quality} className="tv-option" data-focus={`quality/${q.id}`}
        data-autofocus={q.id === state.quality || undefined} onClick={() => onPick(q.id)}>
        <span className={`tv-radio${q.id === state.quality ? ' tv-radio--on' : ''}`} aria-hidden="true"/>
        <span className="tv-option__text"><span className="tv-option__label">{q.label}</span>{q.detail && <span className="tv-option__detail">{q.detail}</span>}</span>
      </button>)}
    </div>
    <p className="lp-panel-foot tv-panel__foot">Your choice is kept for this TV. Other devices keep their own.</p>
  </aside>
}

/** A dialog over the picture: a title, why, what to do, and its buttons with the first focused. */
function LiveDialog({ title, why, what, children }: { title: string; why: ReactNode; what?: ReactNode; children: ReactNode }) {
  return <div className="lp-dialog-host">
    <section role="alertdialog" aria-label={title} className="tv-dialog lp-dialog">
      <h2 className="tv-dialog__title">{title}</h2>
      <p className="tv-lede">{why}</p>
      {what && <p className="tv-note">{what}</p>}
      <div className="tv-dialog__actions">{children}</div>
    </section>
  </div>
}

/** Still watching?, with the minute before the tuner is given back. Focus stays on Keep watching. */
export function StillWatching({ channel, onKeep, onStop }: { channel?: LiveChannel; onKeep(): void; onStop(): void }) {
  const [asked] = useState(() => Date.now())
  const now = useNow(1000)
  return <LiveDialog title={channel ? `Still watching ${channel.number}?` : 'Still watching?'} why="Nothing has been pressed for 4 hours."
    what={<>Live TV stops in <b>{stillWatchingWords(PROMPT_GRACE_S - (now - asked) / 1000)}</b> so the tuner is free for someone else.</>}>
    <Button id="prompt/keep" variant="primary" autoFocus onPress={onKeep}>Keep watching</Button><Button id="prompt/stop" onPress={onStop}>Stop</Button>
  </LiveDialog>
}

/** A problem as a dialog over the picture: the tuner was given back, or every tuner is busy. */
export function ProblemDialog({ problem, onAction }: { problem: LiveProblem; onAction(a: ProblemAction): void }) {
  return <LiveDialog title={problem.title} why={problem.body} what={problem.adminNote}>
    {problem.actions.map((a, i) => <Button key={a.id} id={`problem/${a.id}`} variant={i === 0 ? 'primary' : 'ghost'} autoFocus={i === 0} onPress={() => onAction(a.id)}>{a.label}</Button>)}
  </LiveDialog>
}

/**
 * A change that failed, over the last picture of the channel before: the
 * problem in its usual words, then the way back first (focused, and what
 * Return does), On now, and trying the new channel again.
 */
export function ChangeFailedDialog({ problem, back, number, onBack, onOnNow, onRetry }: { problem: LiveProblem; back: string; number?: string; onBack(): void; onOnNow(): void; onRetry(): void }) {
  return <LiveDialog title={problem.title} why={problem.body} what={problem.adminNote}>
    <Button id="problem/back-to" variant="primary" autoFocus onPress={onBack}>{`Back to ${back}`}</Button>
    <Button id="problem/onnow" onPress={onOnNow}>On now</Button>
    <Button id="problem/retry" onPress={onRetry}>{number ? `Try ${number} again` : 'Try again'}</Button>
  </LiveDialog>
}

/** "Still showing 4.1 NFLD": what the dimmed picture is while the new channel tunes. */
export function StillShowing({ label }: { label: string }) {
  return <p className="lp-still" aria-hidden="true">Still showing {label}</p>
}

/**
 * Every tuner is recording: what is recording and until when, when one is
 * free, and what can be watched meanwhile, from its start.
 */
export function BusyDialog({ why, what, watchTitle, onWatch, onRecordings, onBack }: { why: string; what: string; watchTitle: string; onWatch(): void; onRecordings(): void; onBack(): void }) {
  return <LiveDialog title="All tuners are in use" why={why} what={what}>
    <Button id="problem/watch" variant="primary" autoFocus onPress={onWatch}>{`Watch ${watchTitle}`}</Button>
    <Button id="problem/recordings" onPress={onRecordings}>Recordings</Button>
    <Button id="problem/back" onPress={onBack}>Go back</Button>
  </LiveDialog>
}

/** Why the channel can't play, what to do, and other channels on now where another may work. */
export function ProblemPage({ problem, channel, channels, current, admin, now, onAction, onWatch }: {
  problem: LiveProblem; channel?: LiveChannel; channels: readonly LiveChannel[]; current?: string; admin: boolean; now: number; onAction(a: ProblemAction): void; onWatch(c: LiveChannel): void
}) {
  const others = problem.others ? onNowCards(channels, now).filter((c) => c.channel.id !== current) : []
  return <div className={`lp-problem${others.length ? ' lp-problem--others' : ''}`}>
    {channel && <div className="lp-problem__chan"><ChannelChip number={channel.number}/><span>{channel.name}</span></div>}
    <section role="alert" aria-label={problem.title} className="lp-problem__body">
      <h1 className="tv-title">{problem.title}</h1>
      <p className="tv-lede">{problem.body}</p>
      {admin && problem.adminNote && <p className="tv-note">{problem.adminNote}</p>}
      <div className="tv-actions lp-problem__actions">{problem.actions.map((a, i) => <Button key={a.id} id={`problem/${a.id}`} variant={i === 0 ? 'primary' : 'ghost'} autoFocus={i === 0} onPress={() => onAction(a.id)}>{a.label}</Button>)}</div>
    </section>
    {others.length > 0 && <div className="lp-problem__others">
      <Row id="others" title="Other channels on now" variant="live" items={others} itemKey={(c) => c.channel.id}
        renderItem={(c, focusId) => <OnNowCardButton card={c} focusId={focusId} onPress={() => onWatch(c.channel)}/>}/>
    </div>}
  </div>
}

/**
 * A recording will take this tuner soon. It never takes focus: it says
 * when, and that OK has choices (the controls hold Don't record it, for
 * whoever set it and admins); Return dismisses it.
 */
export function TakeoverBanner({ at, now, low, onDismiss }: { at?: string; now: number; low?: boolean; onDismiss(): void }) {
  useKeys((i) => {
    if (i.action === 'back') { onDismiss(); return true }
    return false
  }, true, 'overlay')
  const line = takeoverLine(at, now)
  return <div className={`lp-takeover${low ? ' lp-takeover--low' : ''}`} role="status">
    <span className="lp-dot" aria-hidden="true"/>
    <span><b>{line.strong}</b> {line.soft}</span>
    <span className="lp-hints"><span><Key k="ok"/>Choices</span></span>
  </div>
}

/** "Tuning 7.1…" while the channel starts. */
export function Tuning({ number }: { number?: string }) {
  const [shown, setShown] = useState(false)
  // A quick tune passes without the spinner flashing.
  useEffect(() => { const t = setTimeout(() => setShown(true), 250); return () => clearTimeout(t) }, [])
  if (!shown) return null
  return <div className="lp-tuning" role="status"><span className="tv-spinner tv-spinner--big lp-tuning__spin" aria-hidden="true"/>Tuning {number ?? ''}…</div>
}
