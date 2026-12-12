import { describe, expect, it } from 'vitest'
import { item } from '../../../src/lib/ai/standIns'
import { askItemFacts, askOffered, askOfferRows, askShown, chipWords, keepAsk, keptAsk } from './askState'

// Ask in Search: when the words typed are offered as Ask, when the answer
// shows in place of the results, and what the TV says around it.

const QUESTION = 'a funny movie under two hours that nobody here has seen'

describe('the offer', () => {
  it('offers Ask for words that read as a question, while the feature is the person’s', () => {
    expect(askOffered(true, QUESTION, {})).toBe(true)
    expect(askOffered(true, 'harbor', {})).toBe(false)
    expect(askOffered(false, QUESTION, {})).toBe(false)
  })

  it('stops offering once the words are asked or turned down, and offers again for other words', () => {
    expect(askOffered(true, QUESTION, { asked: QUESTION })).toBe(false)
    expect(askOffered(true, `${QUESTION} `, { dismissed: QUESTION })).toBe(false)
    expect(askOffered(true, `${QUESTION} at all`, { dismissed: QUESTION })).toBe(true)
  })

  it('says what Ask sends and to whom, and that typing sends nothing', () => {
    const rows = askOfferRows(` ${QUESTION} `, 'Anthropic')
    expect(rows.ask).toEqual({ title: `Ask: ${QUESTION}`, note: 'Answered from your library. Sends these words to Anthropic.' })
    expect(rows.titles).toEqual({ title: 'Search titles for these words', note: 'Typing sends nothing. Only Ask does.' })
  })
})

describe('the answer', () => {
  it('shows in place of the results while the box holds the words asked, and goes with a keystroke', () => {
    expect(askShown(true, QUESTION, { asked: QUESTION })).toBe(true)
    expect(askShown(true, `${QUESTION}s`, { asked: QUESTION })).toBe(false)
    // The feature went: the plain results come back.
    expect(askShown(false, QUESTION, { asked: QUESTION })).toBe(false)
  })

  it('stays when its own call failed and took Ask away, to say why', () => {
    expect(askShown(false, QUESTION, { asked: QUESTION }, true)).toBe(true)
    expect(askShown(false, `${QUESTION}s`, { asked: QUESTION }, true)).toBe(false)
  })

  it('is kept with its Search, so coming back from a title asks nothing again', () => {
    keepAsk('search-1', { asked: QUESTION })
    expect(keptAsk('search-1')).toEqual({ asked: QUESTION })
    expect(keptAsk('search-2')).toEqual({})
  })

  it('names each filter and how to take it off, and each title’s year and length', () => {
    expect(chipWords({ label: 'Genre', value: 'Comedy' })).toEqual({ label: 'Genre', value: 'Comedy', spoken: 'Take off: Genre Comedy' })
    expect(chipWords({ label: '', value: 'Unwatched' }).spoken).toBe('Take off: Unwatched')
    expect(askItemFacts(item(1, 'The Lighthouse Keeper’s Cat', { year: 1994, runtimeMin: 88 }))).toBe('1994 · 1 h 28 min')
    expect(askItemFacts(item(2, 'Ninety Fathoms', { kind: 'show', year: 2004, seasonCount: 3 }))).toBe('2004 · 3 seasons')
    expect(askItemFacts(item(3, 'Cold Harbor Road'))).toBe('')
  })
})
