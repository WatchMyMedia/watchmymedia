import { describe, expect, it } from 'vitest'
import { liveBackAction, liveKeyAction, numberKey, type LiveKeyState } from './liveRemote'
import { channelNumberHint, editChannelNumber, exactChannel } from '../../player'
import type { LiveChannel } from '../../../src/api/liveTV'

const hidden: LiveKeyState = { controls: false, terminal: false, prompt: false, listings: true }
const shown: LiveKeyState = { ...hidden, controls: true }

describe('the Live TV player’s remote', () => {
  it('opens On now on the channel before or after with ▲ ▼ and the channel keys, and never changes channel itself', () => {
    expect(liveKeyAction('up', hidden)).toBe('onNowBefore')
    expect(liveKeyAction('down', hidden)).toBe('onNowAfter')
    expect(liveKeyAction('channelDown', hidden)).toBe('onNowBefore')
    expect(liveKeyAction('channelUp', shown)).toBe('onNowAfter')
    expect(liveKeyAction('channelUp', { ...hidden, panel: 'quality' })).toBe('onNowAfter')
    expect(liveKeyAction('up', shown)).toBe('swallow')
    expect(liveKeyAction('down', shown)).toBe('swallow')
  })

  it('goes back to Last channel with PRE-CH', () => {
    expect(liveKeyAction('previousChannel', hidden)).toBe('lastChannel')
    expect(liveKeyAction('previousChannel', { ...hidden, panel: 'onNow' })).toBe('lastChannel')
  })

  it('opens On now with ◀, the guide with ▶ or Guide, and the controls with OK', () => {
    expect(liveKeyAction('left', hidden)).toBe('onNow')
    expect(liveKeyAction('right', hidden)).toBe('guide')
    expect(liveKeyAction('guide', hidden)).toBe('guide')
    expect(liveKeyAction('guide', shown)).toBe('guide')
    expect(liveKeyAction('ok', hidden)).toBe('controls')
    expect(liveKeyAction('ok', shown)).toBe('pass')
    expect(liveKeyAction('right', { ...hidden, panel: 'onNow' })).toBe('closePanel')
  })

  it('shows the controls with ▶ where there is no guide, and On now for Guide', () => {
    const plain = { ...hidden, listings: false }
    expect(liveKeyAction('right', plain)).toBe('controls')
    expect(liveKeyAction('guide', plain)).toBe('onNow')
  })

  it('leaves the guide over the picture its own keys, and closes it with Guide', () => {
    const guide = { ...hidden, panel: 'guide' as const }
    expect(liveKeyAction('up', guide)).toBe('pass')
    expect(liveKeyAction('channelUp', guide)).toBe('pass')
    expect(liveKeyAction('digit', guide)).toBe('pass')
    expect(liveKeyAction('previousChannel', guide)).toBe('pass')
    expect(liveKeyAction('guide', guide)).toBe('closePanel')
    expect(liveKeyAction('playPause', guide)).toBe('togglePause')
  })

  it('opens On now with ◀ ▲ ▼ and the guide with ▶ while a change tunes, and nothing with OK', () => {
    const changing = { ...hidden, changing: true }
    expect(liveKeyAction('left', changing)).toBe('onNow')
    expect(liveKeyAction('up', changing)).toBe('onNowBefore')
    expect(liveKeyAction('down', changing)).toBe('onNowAfter')
    expect(liveKeyAction('right', changing)).toBe('guide')
    expect(liveKeyAction('ok', changing)).toBe('swallow')
  })

  it('opens Go to channel with a digit, and leaves digits to it once open', () => {
    expect(liveKeyAction('digit', hidden)).toBe('number')
    expect(liveKeyAction('digit', { ...hidden, panel: 'number' })).toBe('pass')
    expect(numberKey('digit', 7)).toBe('7')
    expect(numberKey('minus')).toBe('.')
    expect(numberKey('ok')).toBeUndefined()
  })

  it('answers Still watching with any press, and lets moving reach its buttons', () => {
    const prompt = { ...hidden, prompt: true }
    expect(liveKeyAction('playPause', prompt)).toBe('keepWatching')
    expect(liveKeyAction('digit', prompt)).toBe('keepWatching')
    expect(liveKeyAction('left', prompt)).toBe('pass')
    expect(liveKeyAction('stop', prompt)).toBe('leave')
  })

  it('keeps only moving and choosing on a problem, and Guide anywhere', () => {
    const terminal = { ...hidden, terminal: true }
    expect(liveKeyAction('channelUp', terminal)).toBe('swallow')
    expect(liveKeyAction('ok', terminal)).toBe('pass')
    expect(liveKeyAction('guide', terminal)).toBe('guide')
  })

  it('lets On now work over a change that failed', () => {
    const failed = { ...hidden, terminal: true, changeFailed: true, panel: 'onNow' as const }
    expect(liveKeyAction('down', failed)).toBe('pass')
    expect(liveKeyAction('right', failed)).toBe('closePanel')
    expect(liveBackAction(failed)).toBe('closePanel')
  })

  it('walks Return back: the prompt, the panel, the controls, then leaves', () => {
    expect(liveBackAction({ ...hidden, prompt: true, panel: 'quality' })).toBe('keepWatching')
    expect(liveBackAction({ ...shown, panel: 'quality' })).toBe('closePanel')
    expect(liveBackAction({ ...hidden, panel: 'guide' })).toBe('closePanel')
    expect(liveBackAction(shown)).toBe('hideControls')
    expect(liveBackAction(hidden)).toBe('leave')
    expect(liveBackAction({ ...shown, terminal: true })).toBe('leave')
  })

  it('stays on the old channel while a change tunes, and goes back to it when the change fails', () => {
    expect(liveBackAction({ ...hidden, changing: true })).toBe('stay')
    expect(liveBackAction({ ...hidden, changing: true, panel: 'onNow' })).toBe('closePanel')
    expect(liveBackAction({ ...hidden, terminal: true, changeFailed: true })).toBe('backTo')
  })
})

describe('Go to channel', () => {
  const channels = [
    { id: 'a', number: '7.1', name: 'LKSD-HD', available: true },
    { id: 'b', number: '7.2', name: 'Driftwood', available: true },
    { id: 'c', number: '20.1', name: 'Cinema Vault', available: true },
  ] as LiveChannel[]
  it('tunes only an exact number, and says what is typed', () => {
    let typed = ''
    for (const k of ['2', '0', '.', '1']) typed = editChannelNumber(typed, k)
    expect(typed).toBe('20.1')
    expect(exactChannel(channels, typed)?.name).toBe('Cinema Vault')
    expect(exactChannel(channels, '7')).toBeUndefined()
    expect(channelNumberHint(channels, '7')).toBe('Keep entering the full channel number.')
    expect(channelNumberHint(channels, '9')).toBe('No channel 9. Check the number and try again.')
  })
})
