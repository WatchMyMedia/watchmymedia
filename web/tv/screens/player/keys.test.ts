import { describe, expect, it } from 'vitest'
import type { Action } from '../../app/keys'
import { areaOf, backAction, overlayOf, questionBeside, RELEASE_AFTER_MS, routeKey, SCENE_ICON_ID, SeekHold, seekKey, type KeyContext, type Overlay } from './keys'

const base = { adminStop: undefined, phase: 'playing' as const, askStillWatching: false, next: undefined }
const card = { episode: { fileId: 2, episodeId: 20, showId: 3, showTitle: 'Harbor Lights', seasonNumber: 3, episodeNumber: 8, title: 'Ebb' }, heading: 'S03 E08 · Ebb' }

describe('the overlay over the video', () => {
  it('puts an administrator’s stop or an error first, then Still watching, then a panel, then the Next card', () => {
    expect(overlayOf(base, false)).toBe('none')
    expect(overlayOf({ ...base, next: card }, false)).toBe('next')
    expect(overlayOf({ ...base, next: card }, true)).toBe('panel')
    expect(overlayOf({ ...base, next: card, askStillWatching: true }, true)).toBe('still')
    expect(overlayOf({ ...base, askStillWatching: true, phase: 'error' }, true)).toBe('message')
    expect(overlayOf({ ...base, adminStop: { message: 'Bedtime' } }, true)).toBe('message')
  })
})

describe('the remote', () => {
  const at = (overlay: Overlay, o: Partial<KeyContext> = {}): KeyContext => ({ overlay, controls: true, area: 'scrubber', hasNext: false, hasPrevious: false, ...o })
  const kind = (action: Action, c: KeyContext) => routeKey(action, c).kind

  it('seeks with ◀ ▶ and ⏪ ⏩, except that ◀ ▶ move along the button row', () => {
    expect(routeKey('left', at('none'))).toEqual({ kind: 'seek', direction: -1 })
    expect(routeKey('right', at('none', { controls: false, area: 'root' }))).toEqual({ kind: 'seek', direction: 1 })
    expect(routeKey('right', at('none', { area: 'skip' }))).toEqual({ kind: 'seek', direction: 1 })
    expect(kind('left', at('none', { area: 'buttons' }))).toBe('pass')
    expect(routeKey('rewind', at('none', { area: 'buttons' }))).toEqual({ kind: 'seek', direction: -1 })
    expect(routeKey('fastForward', at('next'))).toEqual({ kind: 'seek', direction: 1 })
    expect(kind('left', at('next'))).toBe('pass')
    expect(kind('rewind', at('panel'))).toBe('swallow')
  })

  it('shows the controls with ▲ ▼ while they are hidden; showing, ▲ ▼ stop in the row and ▼ from the bar goes to it', () => {
    expect(kind('up', at('none', { controls: false, area: 'root' }))).toBe('show')
    expect(kind('down', at('none', { controls: false, area: 'skip' }))).toBe('show')
    expect(kind('down', at('none'))).toBe('toControls')
    expect(kind('up', at('none'))).toBe('swallow')
    expect(kind('up', at('none', { area: 'buttons' }))).toBe('swallow')
    expect(kind('down', at('none', { area: 'buttons' }))).toBe('swallow')
    expect(kind('down', at('none', { area: 'skip' }))).toBe('pass')
    expect(kind('up', at('next'))).toBe('pass')
  })

  it('plays or pauses with OK unless a control has focus, and with Play/Pause under the card and a panel', () => {
    expect(kind('ok', at('none', { controls: false, area: 'root' }))).toBe('toggle')
    expect(kind('ok', at('none'))).toBe('toggle')
    expect(kind('ok', at('none', { area: 'buttons' }))).toBe('pass')
    expect(kind('ok', at('none', { area: 'skip' }))).toBe('pass')
    expect(kind('ok', at('next'))).toBe('pass')
    expect(kind('playPause', at('panel'))).toBe('toggle')
    expect(kind('playPause', at('next'))).toBe('toggle')
    expect(kind('play', at('none'))).toBe('play')
    expect(kind('pause', at('none'))).toBe('pause')
  })

  it('answers Still watching with Play/Pause, and leaves with Stop; an administrator’s stop keeps only its button', () => {
    expect(kind('playPause', at('still'))).toBe('keepWatching')
    expect(kind('right', at('still'))).toBe('pass')
    expect(kind('fastForward', at('still'))).toBe('swallow')
    expect(kind('stop', at('still'))).toBe('leave')
    expect(kind('ok', at('message'))).toBe('pass')
    expect(kind('playPause', at('message'))).toBe('swallow')
    expect(kind('stop', at('message'))).toBe('leave')
  })

  it('plays the next or previous episode only where there is one, and keeps channel and number keys', () => {
    expect(kind('next', at('none', { hasNext: true }))).toBe('next')
    expect(kind('next', at('next', { hasNext: true }))).toBe('next')
    expect(kind('next', at('none'))).toBe('swallow')
    expect(kind('next', at('panel', { hasNext: true }))).toBe('swallow')
    expect(kind('previous', at('none', { hasPrevious: true }))).toBe('previous')
    expect(kind('previous', at('none'))).toBe('swallow')
    expect(kind('stop', at('none'))).toBe('leave')
    expect(kind('info', at('none', { controls: false }))).toBe('show')
    for (const action of ['channelUp', 'digit', 'guide', 'minus'] as Action[]) expect(kind(action, at('none'))).toBe('swallow')
  })

  it('tells where focus is from its id', () => {
    expect(areaOf(undefined)).toBe('root')
    expect(areaOf('skip')).toBe('skip')
    expect(areaOf('scrubber')).toBe('scrubber')
    expect(areaOf('audio')).toBe('buttons')
    expect(areaOf('back')).toBe('buttons')
    expect(areaOf('scene/who')).toBe('questions')
    expect(areaOf(SCENE_ICON_ID)).toBe('icon')
  })

  it('brings the questions about the scene out of their icon from the controls, along them, and folds them back', () => {
    const q = { questions: true }
    // ▲ from the bar, the buttons or Skip brings them out and lands on one; the icon is never a stop.
    expect(routeKey('up', at('none', { area: 'buttons', ...q }))).toEqual({ kind: 'toQuestions' })
    expect(routeKey('up', at('none', { area: 'scrubber', ...q }))).toEqual({ kind: 'toQuestions' })
    expect(routeKey('up', at('none', { area: 'skip', ...q }))).toEqual({ kind: 'toQuestions' })
    // Without them, ▲ stays where it is, as before; from Skip it moves by position.
    expect(kind('up', at('none', { area: 'buttons' }))).toBe('swallow')
    expect(kind('up', at('none', { area: 'scrubber' }))).toBe('swallow')
    expect(kind('up', at('none', { area: 'skip' }))).toBe('pass')
    // Out: ◀ ▶ move along them in order, OK asks, ▼ folds them, ▲ stops.
    expect(routeKey('left', at('none', { area: 'questions', ...q }))).toEqual({ kind: 'along', direction: -1 })
    expect(routeKey('right', at('none', { area: 'questions', ...q }))).toEqual({ kind: 'along', direction: 1 })
    expect(kind('ok', at('none', { area: 'questions', ...q }))).toBe('pass')
    expect(kind('down', at('none', { area: 'questions', ...q }))).toBe('toControls')
    expect(kind('up', at('none', { area: 'questions', ...q }))).toBe('swallow')
    // ⏪ ⏩ still seek from there, and with the controls hidden ▲ only brings them back.
    expect(routeKey('rewind', at('none', { area: 'questions', ...q }))).toEqual({ kind: 'seek', direction: -1 })
    expect(kind('up', at('none', { controls: false, area: 'root', ...q }))).toBe('show')
    // The answer open over the video keeps the arrows for itself.
    expect(kind('up', at('panel', { area: 'questions', ...q }))).toBe('pass')
  })

  it('from the icon, where LG’s pointer left focus: any arrow but ▼ goes to the first question, ▼ folds, OK presses it', () => {
    const q = { questions: true, area: 'icon' as const }
    for (const action of ['up', 'left', 'right'] as const) expect(routeKey(action, at('none', q))).toEqual({ kind: 'toQuestions', first: true })
    expect(kind('down', at('none', q))).toBe('toControls')
    expect(kind('ok', at('none', q))).toBe('pass')
    expect(backAction('none', true, false, 'icon')).toBe('fold')
  })

  it('moves along the questions in order and stops at either end, never reaching the icon', () => {
    const ids = ['scene/who', 'scene/happened', 'scene/missed']
    expect(questionBeside(ids, 'scene/who', 1)).toBe('scene/happened')
    expect(questionBeside(ids, 'scene/missed', -1)).toBe('scene/happened')
    expect(questionBeside(ids, 'scene/who', -1)).toBeUndefined()
    expect(questionBeside(ids, 'scene/missed', 1)).toBeUndefined()
    expect(questionBeside(ids, SCENE_ICON_ID, 1)).toBeUndefined()
    expect(questionBeside(ids, undefined, 1)).toBeUndefined()
  })

  it('folds the questions on Return from one, back to the controls; Return from a button still hides the controls', () => {
    expect(backAction('none', true, false, 'questions')).toBe('fold')
    expect(backAction('none', true, false, 'buttons')).toBe('hideControls')
    expect(backAction('none', true, false)).toBe('hideControls')
    expect(backAction('panel', true, false, 'questions')).toBe('closePanel')
    expect(backAction('none', true, true, 'questions')).toBe('cancelScrub')
  })
})

describe('presses to ask each question', () => {
  // The remote as the player answers it, from Play/Pause: what each key does to where focus is,
  // until OK on a question asks it. The questions start folded into their icon.
  const IDS = ['scene/who', 'scene/happened', 'scene/missed']
  function presses(keys: readonly Action[], start: { controls: boolean; focus: string; asked?: string }) {
    let { controls, focus } = start
    let out = false
    for (const [n, key] of keys.entries()) {
      const area = controls ? areaOf(focus) : 'root'
      const action = routeKey(key, { overlay: 'none', controls, area, hasNext: false, hasPrevious: false, questions: true })
      switch (action.kind) {
        case 'show': controls = true; break
        case 'toQuestions': out = true; focus = action.first ? IDS[0] : start.asked ?? IDS[0]; break
        case 'along': focus = questionBeside(IDS, focus, action.direction) ?? focus; break
        case 'toControls': out = false; focus = 'playPause'; break
        case 'pass': if (key === 'ok' && out && IDS.includes(focus)) return { asked: focus, presses: n + 1 }; break
      }
    }
    return { asked: undefined, presses: keys.length }
  }
  const showing = { controls: true, focus: 'playPause' }
  const hidden = { controls: false, focus: 'playPause' }

  it('costs what the row of three did, with the controls showing: 2, 3 and 4', () => {
    expect(presses(['up', 'ok'], showing)).toEqual({ asked: 'scene/who', presses: 2 })
    expect(presses(['up', 'right', 'ok'], showing)).toEqual({ asked: 'scene/happened', presses: 3 })
    expect(presses(['up', 'right', 'right', 'ok'], showing)).toEqual({ asked: 'scene/missed', presses: 4 })
  })

  it('and one more each with the controls hidden, the first ▲ bringing them back: 3, 4 and 5', () => {
    expect(presses(['up', 'up', 'ok'], hidden)).toEqual({ asked: 'scene/who', presses: 3 })
    expect(presses(['up', 'up', 'right', 'ok'], hidden)).toEqual({ asked: 'scene/happened', presses: 4 })
    expect(presses(['up', 'up', 'right', 'right', 'ok'], hidden)).toEqual({ asked: 'scene/missed', presses: 5 })
  })

  it('lands on the question asked last, so asking it again is ▲ and OK', () => {
    expect(presses(['up', 'ok'], { ...showing, asked: 'scene/missed' })).toEqual({ asked: 'scene/missed', presses: 2 })
  })

  it('never stops on the icon: ◀ on the first question stays, ▶ on the last stays', () => {
    expect(presses(['up', 'left', 'ok'], showing)).toEqual({ asked: 'scene/who', presses: 3 })
    expect(presses(['up', 'right', 'right', 'right', 'ok'], showing)).toEqual({ asked: 'scene/missed', presses: 5 })
  })
})

describe('Return', () => {
  it('closes what is open, then hides the controls, then leaves', () => {
    expect(backAction('message', true, false)).toBe('leave')
    expect(backAction('still', true, false)).toBe('keepWatching')
    expect(backAction('panel', true, false)).toBe('closePanel')
    expect(backAction('next', false, false)).toBe('watchCredits')
    expect(backAction('none', true, false)).toBe('hideControls')
    expect(backAction('none', false, false)).toBe('leave')
  })

  it('drops a seek still being held instead', () => {
    expect(backAction('none', true, true)).toBe('cancelScrub')
    expect(backAction('next', false, true)).toBe('cancelScrub')
  })
})

describe('a held seek key', () => {
  it('begins on the first press, steps while held however the TV marks repeats, and applies when it comes up', () => {
    const hold = new SeekHold()
    expect(hold.down('right', 1, 0)).toBe('begin')
    expect(hold.down('right', 1, 50)).toBe('step')
    expect(hold.holding).toBe(true)
    expect(hold.up('left')).toBe(false)
    expect(hold.up('right')).toBe(true)
    expect(hold.holding).toBe(false)
    expect(hold.up('right')).toBe(false)
    expect(hold.down('right', 1, 100)).toBe('begin')
  })

  it('begins again for the other way or another key, and ends on a blur', () => {
    const hold = new SeekHold()
    hold.down('right', 1, 0)
    expect(hold.down('left', -1, 10)).toBe('begin')
    expect(hold.down('rewind', -1, 20)).toBe('begin')
    expect(hold.up(undefined)).toBe(true)
  })

  it('counts as let go after a quiet spell when no keyup comes, and Return drops it', () => {
    const hold = new SeekHold()
    hold.down('fastForward', 1, 0)
    expect(hold.quiet(RELEASE_AFTER_MS - 1)).toBe(false)
    expect(hold.quiet(RELEASE_AFTER_MS)).toBe(true)
    expect(hold.quiet(RELEASE_AFTER_MS * 2)).toBe(false)
    hold.down('left', -1, 0)
    hold.cancel()
    expect(hold.up('left')).toBe(false)
  })

  it('knows the seek keys', () => {
    expect(['left', 'right', 'rewind', 'fastForward', 'up', 'ok'].map((a) => seekKey(a as Action))).toEqual(['left', 'right', 'rewind', 'fastForward', undefined, undefined])
  })
})
