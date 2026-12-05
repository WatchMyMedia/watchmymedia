import { useLayoutEffect, useRef, type FocusEvent } from 'react'
import type { components } from '../../../src/api/schema'
import { useHold } from '../../app/hooks'
import { Button } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { requestSeasonLabel, seasonChoices, seasonHoldHint, seasonName } from './showLabels'
import { tabWords } from './titleWords'

type Season = components['schemas']['Season']

export type SeasonBarProps = {
  tabs: Season[]
  /** The chosen tab: it changes at once as focus reaches a tab. */
  chosen: number
  /** The season on screen, which the buttons act on: until the chosen tab's episodes are in, the one before. */
  shown: number
  showMissing: boolean
  /** "Next episode Thu, Nov 18", or with Show missing what is missing. */
  line?: string
  mark?: { label: string; watched: boolean }
  marking: boolean
  /** With Show missing on: the season's own actions. */
  actions?: { request: boolean; requested: boolean; search: boolean; monitor: boolean }
  searching: boolean
  /** Whether to start the screen's focus here: the episode on top has nothing to press. */
  start: boolean
  onTab(n: number): void
  /** Hold OK on a tab whose season offers something (`seasonChoices`): its choices. */
  onHold(n: number): void
  onMark(watched: boolean): void
  onRequest(): void
  onSearch(): void
  onMonitor(): void
  onShowMissing(on: boolean): void
}

/**
 * The season tabs (Specials last): the chosen one underlined in gold and
 * saying how much of it is watched, a tick on a season watched to the end,
 * the episodes on disk on the rest. Then, at the right, when the next
 * episode airs and Mark Season N watched, and with Show missing on the
 * season's Request, Search now and Monitor and the switch that turns it
 * off, all acting on the season on screen and naming it. ◀ ▶ go along the
 * bar in order and stop at its ends; focus on a tab changes the season at
 * once, so going to those buttons from an earlier tab shows the later
 * seasons on the way: Hold OK on a tab opens its season's choices instead,
 * and its `data-hold` says what Hold OK does there. A one-season show has a
 * plain heading in place of the tabs.
 */
export function SeasonBar(p: SeasonBarProps) {
  const track = useRef<HTMLDivElement>(null)
  const view = useRef<HTMLDivElement>(null)
  const shift = useRef(0)
  // Keeps a tab in view when there are more than fit beside the season's buttons: the
  // focused one, and the chosen one as it changes (Show missing adds tabs and buttons).
  const keepInView = (tab: HTMLElement | null | undefined) => {
    const t = track.current, v = view.current
    if (!tab || !t || !v) return
    const left = tab.offsetLeft, right = left + tab.offsetWidth
    let next = shift.current
    if (right - next > v.clientWidth) next = right - v.clientWidth
    else if (left < next) next = left
    next = Math.max(0, next)
    if (next === shift.current) return
    shift.current = next
    t.style.transform = `translateX(${-next}px)`
  }
  const onFocus = (e: FocusEvent) => keepInView((e.target as HTMLElement).closest<HTMLElement>('[role="tab"]'))
  const count = p.tabs.length
  const extras = [p.showMissing, !!p.mark, !!p.actions?.request, !!p.actions?.search, !!p.actions?.monitor].join()
  useLayoutEffect(() => keepInView(track.current?.querySelector<HTMLElement>('[aria-selected="true"]')), [p.chosen, count, extras])
  const one = p.tabs.length <= 1
  return <div className="dt-season-bar" data-row data-zone="seasons" role="group" aria-label="Seasons">
    {one
      ? <h2 className="dt-season-heading">{seasonName(p.chosen)}</h2>
      : <div ref={view} className="dt-tabs" role="tablist" aria-label="Seasons" onFocus={onFocus}>
        <div ref={track} className="dt-tabs__track">
          {p.tabs.map((t) => <SeasonTab key={t.number} tab={t} bar={p}/>)}
        </div>
      </div>}
    <span className="dt-season-bar__gap"/>
    {p.line && <span className="dt-season-line">{p.line}</span>}
    {p.mark && <span className="dt-small"><Button id="season/mark" icon="watched" busy={p.marking} autoFocus={p.start && one} onPress={() => p.onMark(p.mark!.watched)}>{p.mark.label}</Button></span>}
    {p.actions?.request && <span className="dt-small"><Button id="season/request" icon="plus" onPress={p.onRequest}>{requestSeasonLabel(p.shown)}</Button></span>}
    {p.actions?.requested && <span className="dt-season-line">Requested</span>}
    {p.actions?.search && <span className="dt-small"><Button id="season/search" busy={p.searching} onPress={p.onSearch}>{p.searching ? 'Sonarr is searching' : 'Search now'}</Button></span>}
    {p.actions?.monitor && <span className="dt-small"><Button id="season/monitor" onPress={p.onMonitor}>Monitor</Button></span>}
    {p.showMissing && <button type="button" role="switch" aria-checked="true" data-focus="season/missing" className="dt-switch" onClick={() => p.onShowMissing(false)}>
      <span className="dt-switch__knob" aria-hidden="true"/>Show missing
    </button>}
  </div>
}

/**
 * One season's tab: focus or OK chooses it. Hold OK opens its choices once
 * its season is on screen and offers something; until then Hold OK does
 * nothing here, since the choices would act on the season still on screen.
 */
function SeasonTab({ tab: t, bar: p }: { tab: Season; bar: SeasonBarProps }) {
  const ref = useRef<HTMLButtonElement>(null)
  const chosen = t.number === p.chosen
  const words = tabWords(t, chosen, p.showMissing)
  const offers = seasonChoices(p, t.number).length > 0
  useHold(ref, offers ? () => p.onHold(t.number) : undefined)
  // OK says nothing of its own (focus has chosen the season already); the hint is Hold OK's.
  return <button ref={ref} type="button" role="tab" aria-selected={chosen} data-focus={`tab/${t.number}`}
    data-autofocus={(p.start && chosen) || undefined} data-hint="" data-hold={seasonHoldHint(p, t.number)}
    aria-label={[seasonName(t.number), words.done ? 'watched' : words.count].filter(Boolean).join(', ')}
    className={`dt-tab${t.availableCount === 0 && !chosen ? ' dt-tab--none' : ''}`}
    onFocus={() => p.onTab(t.number)} onClick={() => p.onTab(t.number)}>
    {seasonName(t.number)}
    {words.done && <span className="dt-tab__done"><Icon name="check"/></span>}
    {words.count && <span className="dt-tab__count">{words.count}</span>}
  </button>
}
