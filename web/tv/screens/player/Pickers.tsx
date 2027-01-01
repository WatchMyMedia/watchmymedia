import { Icon } from '../../ui/Icon'
import { useLayoutEffect, useRef, useState, type FocusEvent, type ReactNode } from 'react'
import { nothingFocused } from '../../app/focus'
import { useFocus } from '../../app/hooks'
import type { KeyInput } from '../../app/keys'
import type { FilePlayback, FilePlaybackState } from '../../player'
import { Button } from '../../ui/Button'
import { Option, PanelLine, SidePanel } from '../../ui/Overlays'
import { VScroll } from '../../ui/VScroll'
import { ControlMenu, OverlayKeys } from './ControlMenu'
import { audioLine, qualityRows, qualitySentence, streamDetails, subtitleLine, subtitlePanel, type OnlineRow, type SubtitleChoices } from './labels'
import { useSlide } from './motion'
import { Slide } from './Slide'
import { PanelFoot, SoundRows, TimingRows } from './SoundPanel'
import { timingKey } from './soundWords'
import type { TimingView } from '../../../src/lib/play/subtitleTiming'

// What the player's controls open: Audio and subtitles, in one panel from
// the right; Quality, a menu over its own control, with Stream details in a
// panel at the side one press on. A choice applies at once and what it is in
// stays open; Return closes it, or from Find more subtitles and Stream
// details goes back to the row that opened it; focus goes back to the
// control. The choice in use has a gold tick, and focus when it opens.

export type Picker = 'tracks' | 'quality' | 'details'

/** Quality's last row, which Return from Stream details goes back to. */
export const DETAILS_ROW = 'quality/details'

/**
 * A panel's frame: the title, a line under it, the rows (scrolled as focus
 * moves), and what is at its foot. With `read`, what it holds is words to
 * read rather than rows (Stream details): they scroll in the panel's body,
 * and ▲ from the foot reaches them. `page` names a page opened inside it,
 * which comes in where the rows were; a panel opened from a menu comes in
 * less far (`how`).
 */
export function PlayerPanel({ title, sub, onClose, onKey, foot, children, wide, aside, read, page, how = 'panel' }: {
  title: string; sub?: ReactNode; onClose(): void; onKey(input: KeyInput): boolean; foot?: ReactNode; children: ReactNode; wide?: boolean
  /** Above the rows, outside their scroll (the Episodes panel's season tabs). */
  aside?: ReactNode
  read?: boolean
  /** The page shown, when it isn't the panel's first. */
  page?: 'online'
  how?: 'panel' | 'subPanel'
}) {
  const host = useRef<HTMLDivElement>(null)
  useSlide(host, how)
  return <SidePanel title={title} sub={sub} onClose={onClose} wide={wide} className="pl-panel" hostRef={host} hostClass="pc-clear"
    foot={foot && (typeof foot === 'string' ? <p className="pl-panel__foot">{foot}</p> : foot)}>
    <OverlayKeys onKey={onKey}/>
    {aside}
    {read ? children : <div className="pl-panel__pages"><Slide key={page} how={page && 'page'} className="pl-panel__list"><VScroll pad={24}>{children}</VScroll></Slide></div>}
  </SidePanel>
}

const Heading = ({ children }: { children: string }) => <h3 className="pl-panel__heading">{children}</h3>

type PickerState = Pick<FilePlaybackState, 'audio' | 'quality' | 'mode' | 'video' | 'stream' | 'sound'> & { subtitles: SubtitleChoices & { timing?: TimingView } }

export function PickerPanel({ picker, state, playback, onDetails, onClose, onKey }: {
  picker: Picker; state: PickerState; playback: FilePlayback
  /** Stream details, from Quality's last row. */
  onDetails(): void
  onClose(): void
  onKey(input: KeyInput): boolean
}) {
  if (picker === 'tracks') return <TracksPanel state={state} playback={playback} onClose={onClose} onKey={onKey}/>
  if (picker === 'details') return <DetailsPanel state={state} onClose={onClose} onKey={onKey}/>
  return <QualityMenu state={state} playback={playback} onDetails={onDetails} onClose={onClose} onKey={onKey}/>
}

/**
 * Audio and subtitles in one panel, named in words: "Surround sound", "With
 * sounds described"; from API level 35 with Sound under the audio and
 * Subtitle timing under the subtitles. The foot says the keys of the row
 * focused.
 */
function TracksPanel({ state, playback, onClose, onKey }: { state: PickerState; playback: FilePlayback; onClose(): void; onKey(input: KeyInput): boolean }) {
  const focus = useFocus()
  const [online, setOnline] = useState(false)
  const [focused, setFocused] = useState<string>()
  const onFocus = (e: FocusEvent) => setFocused((e.target as HTMLElement).dataset.focus)
  const panel = subtitlePanel(state.subtitles)
  // A subtitle downloaded goes from the results to a row of its own: focus goes with it.
  const got = online ? state.subtitles.online?.results.find((r) => r.trackId && `online/${r.id}` === focused)?.trackId : undefined
  useLayoutEffect(() => { if (got && nothingFocused()) focus.focusId(`subtitles/${got}`, focus.scope('modal')) })
  // One panel with two pages: focus goes with the page.
  const open = () => { setOnline(true); queueMicrotask(() => focus.focusFirst(focus.scope('modal'))) }
  const back = () => { setOnline(false); queueMicrotask(() => focus.focusId('tracks/more', focus.scope('modal'))) }
  if (online && panel.online) {
    const o = panel.online
    return <PlayerPanel page="online" title="Find more subtitles" sub="From OpenSubtitles, in your languages" onClose={back} onKey={onKey} foot={o.credit}>
      <div role="radiogroup" className="pl-panel__rows" onFocus={onFocus}>
        {o.downloaded.map((r, i) => <Option key={r.id} id={`subtitles/${r.id}`} label={r.label} detail={r.detail} checked={r.checked} mark="tick" autoFocus={i === 0 && !r.checked}
          onPress={() => playback.selectSubtitle(r.id)}/>)}
        {o.results.map((r, i) => <OnlineResult key={r.id} row={r} autoFocus={!o.downloaded.length && i === 0} onPress={() => playback.downloadSubtitle(r.id)}/>)}
        {o.note && <p className="pl-panel__credit">{o.note}</p>}
      </div>
    </PlayerPanel>
  }
  const audio = state.audio.options
  const subtitles = state.subtitles.options.filter((s) => s.source !== 'opensubtitles' || s.id === state.subtitles.selected)
  const timing = state.subtitles.timing
  const keys = (input: KeyInput) => timingKey(input.action, playback) || onKey(input)
  return <PlayerPanel title="Audio and subtitles" onClose={onClose} onKey={keys}
    foot={<PanelFoot focused={focused} timingFailed={timing?.status === 'failed'}/>}>
    <div className="pl-panel__focus" onFocus={onFocus}>
    {audio.length > 0 && <>
      <Heading>Audio</Heading>
      <div role="radiogroup" className="pl-panel__rows">
        {audio.map((a, i) => <Option key={a.index} id={`audio/${a.index}`} label={a.label} detail={audioLine(a)} checked={a.index === (state.audio.selected ?? audio[0].index)} mark="tick"
          autoFocus={state.audio.selected === undefined && i === 0} onPress={() => playback.selectAudio(a.index)}/>)}
      </div>
    </>}
    {state.sound && <SoundRows sound={state.sound} playback={playback}/>}
    <Heading>Subtitles</Heading>
    <div role="radiogroup" className="pl-panel__rows">
      <Option id="subtitles/off" label="Off" checked={state.subtitles.selected === undefined} mark="tick" onPress={() => playback.selectSubtitle(undefined)}/>
      {subtitles.map((s) => <Option key={s.id} id={`subtitles/${s.id}`} label={s.label} detail={subtitleLine(s)} checked={s.id === state.subtitles.selected} mark="tick" onPress={() => playback.selectSubtitle(s.id)}/>)}
      {panel.online && <Option id="tracks/more" label="Find more subtitles" next onPress={open}/>}
    </div>
    {timing && <TimingRows timing={timing} playback={playback}/>}
    </div>
  </PlayerPanel>
}

/** An OpenSubtitles result: OK downloads it and turns it on. */
function OnlineResult({ row, onPress, autoFocus }: { row: OnlineRow; onPress(): void; autoFocus?: boolean }) {
  return <button type="button" role="menuitem" data-focus={`online/${row.id}`} data-autofocus={autoFocus || undefined} aria-disabled={row.state === 'off' || undefined}
    aria-label={`${row.label}${row.detail ? `, ${row.detail}` : ''}${row.state === 'get' ? ', download and turn on' : row.state === 'busy' ? ', downloading' : ''}`}
    className="tv-option" onClick={row.state === 'get' ? onPress : undefined}>
    <span className="tv-option__text"><span className="tv-option__label">{row.label}</span>{row.detail && <span className="tv-option__detail">{row.detail}</span>}</span>
    {row.state === 'get' && <span className="tv-option__end"><Icon name="download"/></span>}
    {row.state === 'busy' && <span className="tv-option__end">Downloading…</span>}
  </button>
}

/**
 * Quality's menu, over its control: the choices in words, and Stream details
 * last, for whoever looks after the server. A choice applies at once and the
 * menu stays open. The choice is kept for this TV; other devices keep their
 * own.
 */
function QualityMenu({ state, playback, onDetails, onClose, onKey }: { state: PickerState; playback: FilePlayback; onDetails(): void; onClose(): void; onKey(input: KeyInput): boolean }) {
  return <ControlMenu title="Quality" of="quality" onClose={onClose} onKey={onKey} foot="Your choice is kept for this TV. Other devices keep their own.">
    {qualityRows(state.quality).map((q) => <Option key={q.id} id={`quality/${q.id}`} label={q.label} detail={q.detail} checked={q.checked} mark="tick" onPress={() => playback.setQuality(q.id)}/>)}
    <PanelLine/>
    <Option id={DETAILS_ROW} label="Stream details" detail="The numbers, for whoever looks after the server" next onPress={onDetails}/>
  </ControlMenu>
}

/** Stream details, at the side: a sentence saying what plays now, then the numbers. Return goes back to Quality's menu. */
function DetailsPanel({ state, onClose, onKey }: { state: PickerState; onClose(): void; onKey(input: KeyInput): boolean }) {
  return <PlayerPanel how="subPanel" title="Stream details" sub={qualitySentence(state)} onClose={onClose} onKey={onKey} read
    foot={<Button id="details/back" autoFocus onPress={onClose}>Back to Quality</Button>}>
    <dl className="pl-facts">
      {streamDetails(state).map((r) => <div key={r.label} className="pl-facts__row"><dt>{r.label}</dt><dd>{r.value}</dd></div>)}
    </dl>
  </PlayerPanel>
}
