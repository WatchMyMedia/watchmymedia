import { Icon } from '../../ui/Icon'
import { memo, type CSSProperties } from 'react'
import type { LiveGuideChannel, LiveProgramme } from '../../../src/api/liveTV'
import { HOUR, isOn, layoutCells, programmeLabel, shortDayTime } from '../../../src/lib/liveGuide'
import { markLook, recordingMarkLabel } from '../../../src/lib/liveRecordings'
import { GUIDE_HOURS, cellLine, slotGivesWay, targetId } from './guideModel'

/** The red dot of what will record or is recording, ringed for a series (in a cell the dot stands alone); an orange ring when it won't. */
function Mark({ p, canRecord }: { p: LiveProgramme; canRecord: boolean }) {
  const look = canRecord ? markLook(p.recording) : undefined
  if (!look) return p.reminder ? <Icon name="bell" className="live-cell__bell"/> : null
  return <span className={`live-mark live-mark--${look === 'rec' ? 'dot' : look}`} aria-hidden="true"/>
}

export type GuideRowProps = {
  row: LiveGuideChannel
  /** Its place among the rows drawn, top first. */
  index: number
  start: number
  /** The minute now, so the row redraws on the minute and not on every focus move. */
  now: number
  favourite: boolean
  canRecord: boolean
  /** The cell the screen's focus starts on (fixed once the guide first draws). */
  autofocus?: string
  /** The channel playing in the guide's corner: marked by its name, and Watching in what is on now. */
  watching?: boolean
}

/**
 * One channel across the two hours: its number and name (not a focus
 * stop), then its programmes sized by the time they cover. Drawn again
 * only when its listings, the window, the minute or its star change: focus
 * shows by :focus alone.
 */
export const GuideRow = memo(function GuideRow({ row, index, start, now, favourite, canRecord, autofocus, watching }: GuideRowProps) {
  const end = start + GUIDE_HOURS * HOUR
  const style = { '--row': index } as CSSProperties
  const channel = <div className="live-chc">
    <span className="live-chan">{row.number}</span>
    <span className="live-chc__text"><b>{row.name}</b>{(favourite || !row.available) && <span>{row.available ? 'Favourite' : 'Not available'}</span>}</span>
    {watching && <span className="live-chc__playing" role="img" aria-label="Playing now"><Icon name="playing"/></span>}
  </div>
  if (!row.available) return <div className="live-grow live-grow--off" style={style}>
    {channel}
    <div className="live-track"><span className="live-cell live-cell--off" style={{ left: 0, width: 'calc(100% - .375rem)' }}><span className="live-cell__title">Unavailable</span><span className="live-cell__sub">Not in the tuner’s last channel list</span></span></div>
  </div>
  return <div className="live-grow" style={style}>
    {channel}
    <div className="live-track">
      {!row.listings ? <button type="button" className="live-cell" style={{ left: 0, width: 'calc(100% - .375rem)' }} data-focus={targetId({ kind: 'none', channelId: row.id })} data-autofocus={autofocus === targetId({ kind: 'none', channelId: row.id }) || undefined} aria-label={watching ? `Watching ${row.number} ${row.name}, no listings` : `No listings, ${row.number} ${row.name} plays live`}>
        <span className="live-cell__title">No listings</span><span className="live-cell__sub">{watching && <b className="live-cell__watching">Watching</b>}It still plays</span>
      </button> : layoutCells(row.programmes, start, end).map((cell) => {
        const place: CSSProperties = { left: `${cell.left}%`, width: `calc(${cell.width}% - .375rem)` }
        if (cell.kind === 'gap') {
          return <span key={`gap-${cell.start}`} className="live-cell live-cell--end" style={place}>
            {cell.listingsEnd !== undefined && <span className="live-cell__sub">No listings after {shortDayTime(cell.listingsEnd, now)}</span>}
          </span>
        }
        const p = cell.programme
        const id = targetId({ kind: 'programme', channelId: row.id, programmeId: p.id })
        const here = watching && isOn(p, now)
        return <button key={p.id} type="button" className={`live-cell${isOn(p, now) ? ' live-cell--now' : ''}`} style={place} data-focus={id} data-autofocus={autofocus === id || undefined}
          aria-label={`${here ? 'Watching, ' : ''}${programmeLabel(p)}${canRecord ? recordingMarkLabel(p.recording) : ''}${p.reminder ? ', reminder set' : ''}`}>
          <span className="live-cell__title">{p.title}</span>
          <span className="live-cell__sub">{here && <b className="live-cell__watching">Watching</b>}<Mark p={p} canRecord={canRecord}/><span>{cellLine(p, start)}</span></span>
        </button>
      })}
    </div>
  </div>
})

/** The time across the top: the evening, then four half hours, and Now where it falls, with the clock when the picture has the corner it sits in. */
export const GuideHeader = memo(function GuideHeader({ day, slots, now, clock }: { day: string; slots: string[]; now?: number; clock?: string }) {
  return <div className="live-ghead" aria-hidden="true">
    <span className="live-ghead__day">{day}</span>
    {/* The clock's longer label takes the place of a half hour it would run into. */}
    {slots.map((s, i) => clock && slotGivesWay(i / slots.length, now) ? null
      : <span key={s} className="live-ghead__slot" style={{ left: `calc(var(--live-chc-w) + var(--live-track-w) * ${i / slots.length})` }}>{s}</span>)}
    {now !== undefined && <span className="live-ghead__now" style={{ left: `calc(var(--live-chc-w) + var(--live-track-w) * ${now.toFixed(4)} + .75rem)` }}>{clock ? `Now · ${clock}` : 'Now'}</span>}
  </div>
})
