import { Key } from '../../ui/Keys'
import { Icon } from '../../ui/Icon'
import { useEffect, useState, type CSSProperties } from 'react'
import type { LiveChannel, LiveQuality } from '../../../src/api/liveTV'
import { nowAndNext, panelPicture, progress, timeRange } from '../../../src/lib/liveGuide'
import type { LivePlaybackState } from '../../player'
import { useKeys } from '../../app/hooks'
import type { KeyInput } from '../../app/keys'
import { platform } from '../../platform/current'
import { Button } from '../../ui/Button'
import { Option } from '../../ui/Overlays'
import { Row } from '../../ui/Row'
import { placeholderTone } from '../../ui/tones'
import { VScroll } from '../../ui/VScroll'
import { Control, PointerBack, RingSpot } from '../player/Control'
import { ControlMenu } from '../player/ControlMenu'
import { Prompt } from '../player/Prompt'
import { Slide } from '../player/Slide'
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
// press on OK brings up, drawn as the library player's are; On now from the
// left; Quality's menu over its control; and the problems as dialogs over
// the picture or a page of their own.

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

/** The clock, top right inside the safe area. It comes and goes `withControls`, or is there with the banner. */
export function TopClock({ now, withControls }: { now: number; withControls: boolean }) {
  return <Slide as="p" how={withControls ? 'clock' : undefined} className="lp-clock" aria-hidden="true">{clockWords(now)}</Slide>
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

/** Quality's focus id, which its menu opens from and goes back to. */
export const QUALITY_ID = 'live/quality'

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
  /** Quality's menu is open over them: the rest steps back. */
  qualityOpen: boolean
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
 * programme's bar, then Pause, Go live with where the picture is (dimmed
 * while live), Record with until when, and On now, Guide and Quality; one
 * line says what the keys do with them hidden.
 */
export function Controls(p: ControlsProps) {
  const { state, channel, now, listings } = p
  const { now: on, next } = nowAndNext(channel, now)
  const atLive = !state.behind && !state.paused
  const line = [channel.name, listings && on ? timeRange(ms(on.start), ms(on.end), ' – ') : undefined].filter(Boolean).join(' · ')
  return <>
    <Slide as="header" how="title" className="lp-head">
      {platform.pointer && <PointerBack onPress={p.onBack}/>}
      <ChannelChip number={channel.number}/>
      <div className="lp-head__text"><h1 className="lp-head__title">{listings && on ? on.title : channel.name}</h1>{line && <p className="lp-head__line">{line}</p>}</div>
    </Slide>
    <Slide as="section" how="foot" className={`lp-foot${p.qualityOpen ? ' lp-foot--back' : ''}`} aria-label="Live controls">
      <div className="lp-foot__line">
        <Badge state={state} tuning={false}/>
        {listings && on && <span className="lp-foot__left"><b>{leftWords(ms(on.end), now)}</b>{nextWords(next) && <span>{nextWords(next)}</span>}</span>}
      </div>
      <div className="lp-bar" role="img" aria-label={atLive ? 'At live' : 'Behind live'}>
        <i className="lp-bar__got" style={{ width: `${listings && on ? progress(on, now) : 100}%` }}/>
        <i className="lp-bar__knob" style={{ left: `${listings && on ? progress(on, now) : 100}%` }}/>
      </div>
      <div className={`pc-row${p.qualityOpen ? ' pc-row--back' : ''}`} data-group="live-controls" data-row data-wheel-rows>
        <Control id="live/play" look="disc" main icon={state.paused ? 'play' : 'pause'} label={state.paused ? 'Play' : 'Pause'} autoFocus onPress={p.onToggle}/>
        <Control id="live/golive" icon="next" name="Go live" value={atLive ? 'You’re live' : liveBadge({ tuning: false, paused: state.paused, behind: state.behind }).words}
          disabled={atLive} why={AT_LIVE_NOTE} onPress={p.onLive}/>
        {p.canRecord && <Control id="live/record" icon="record" name="Record" value={on ? `Until ${clockWords(ms(on.end))}` : undefined} onPress={p.onRecord}/>}
        {p.takeoverCancel && <Control id="live/cancel" name="Don’t record it" onPress={p.onCancelTakeover}/>}
        <span className="pc-row__fill"/>
        {p.onGoTo && <Control id="live/goto" icon="keypad" name="Go to channel" onPress={p.onGoTo}/>}
        <Control id="live/onnow" icon="list" name="On now" onPress={p.onOnNow}/>
        {p.onGuide && <Control id="live/guide" icon="guide" name="Guide" onPress={p.onGuide}/>}
        <Control id={QUALITY_ID} icon="sliders" name="Quality" value={p.quality} open={p.qualityOpen} onPress={p.onQuality}/>
        <RingSpot/>
      </div>
      <p className="lp-note">{p.note}</p>
    </Slide>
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
  return <Slide as="aside" how="panelLeft" className="tv-panel tv-panel--left lp-onnow" aria-label={listings ? 'On now' : 'Channels'} onFocus={(e) => setFocused((e.target as HTMLElement).dataset?.focus)}>
    <div className="lp-onnow__head"><h2 className="tv-panel__title">{listings ? 'On now' : 'Channels'}</h2>{favourites && <p className="tv-panel__sub">Favorites first</p>}</div>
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
  </Slide>
}

/** Quality's menu, over its control: Automatic and the fixed steps, kept for this TV. A choice closes it, as a fixed one tunes again at live. */
export function QualityMenu({ state, onPick, onClose, onKey }: { state: LivePlaybackState; onPick(q: LiveQuality): void; onClose(): void; onKey(input: KeyInput): boolean }) {
  return <ControlMenu title="Quality" of={QUALITY_ID} onClose={onClose} onKey={onKey} foot="Your choice is kept for this TV. Other devices keep their own."
    sub={`Automatic follows your connection without stopping the picture. A fixed quality tunes ${state.channel?.number ?? 'the channel'} again, at live.`}>
    {qualityOptions(state.qualities, state.autoStep).map((q) => <Option key={q.id} id={`quality/${q.id}`} label={q.label} detail={q.detail} checked={q.id === state.quality} mark="tick" onPress={() => onPick(q.id)}/>)}
  </ControlMenu>
}

/** Still watching?, with the minute before the tuner is given back. Focus stays on Keep watching. */
export function StillWatching({ channel, onKeep, onStop }: { channel?: LiveChannel; onKeep(): void; onStop(): void }) {
  const [asked] = useState(() => Date.now())
  const now = useNow(1000)
  return <Prompt title={channel ? `Still watching ${channel.number}?` : 'Still watching?'} why="Nothing has been pressed for 4 hours."
    what={<>Live TV stops in <b>{stillWatchingWords(PROMPT_GRACE_S - (now - asked) / 1000)}</b> so the tuner is free for someone else.</>}
    actions={[{ id: 'prompt/keep', label: 'Keep watching', onPress: onKeep }, { id: 'prompt/stop', label: 'Stop', onPress: onStop }]}/>
}

/** A problem as a dialog over the picture: the tuner was given back, or every tuner is busy. */
export function ProblemDialog({ problem, onAction }: { problem: LiveProblem; onAction(a: ProblemAction): void }) {
  return <Prompt title={problem.title} why={problem.body} what={problem.adminNote}
    actions={problem.actions.map((a) => ({ id: `problem/${a.id}`, label: a.label, onPress: () => onAction(a.id) }))}/>
}

/**
 * A change that failed, over the last picture of the channel before: the
 * problem in its usual words, then the way back first (focused, and what
 * Return does), On now, and trying the new channel again.
 */
export function ChangeFailedDialog({ problem, back, number, onBack, onOnNow, onRetry }: { problem: LiveProblem; back: string; number?: string; onBack(): void; onOnNow(): void; onRetry(): void }) {
  return <Prompt title={problem.title} why={problem.body} what={problem.adminNote} actions={[
    { id: 'problem/back-to', label: `Back to ${back}`, onPress: onBack },
    { id: 'problem/onnow', label: 'On now', onPress: onOnNow },
    { id: 'problem/retry', label: number ? `Try ${number} again` : 'Try again', onPress: onRetry },
  ]}/>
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
  return <Prompt title="All tuners are in use" why={why} what={what} actions={[
    { id: 'problem/watch', label: `Watch ${watchTitle}`, onPress: onWatch },
    { id: 'problem/recordings', label: 'Recordings', onPress: onRecordings },
    { id: 'problem/back', label: 'Go back', onPress: onBack },
  ]}/>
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
