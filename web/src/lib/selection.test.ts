import { describe, expect, it } from 'vitest'
import cases from './selection.cases.json'
import {
  MAX_SELECTION,
  allPicked,
  canSelect,
  countWords,
  extendTo,
  isSelectAllKey,
  keepListed,
  nothingPicked,
  pressAction,
  pressRow,
  rowPicked,
  selectAll,
  seasonsWords,
  tick,
  type Picked,
} from './selection'

type Step = { tick?: string; range?: string; all?: boolean; list?: string[] }
type Case = {
  name: string
  listed?: string[]
  listedCount?: number
  steps: Step[]
  picked?: string[]
  anchor?: string
  pickedCount?: number
  firstPicked?: string
  lastPicked?: string
  full?: boolean
}

describe('a selection of several titles', () => {
  for (const c of cases.cases as Case[]) {
    it(c.name, () => {
      let listed = c.listed ?? Array.from({ length: c.listedCount ?? 0 }, (_, i) => `t${i}`)
      let sel: Picked<string> = nothingPicked()
      for (const s of c.steps) {
        if (s.tick !== undefined) sel = tick(sel, s.tick)
        if (s.range !== undefined) sel = extendTo(sel, s.range, listed)
        if (s.all) sel = selectAll(sel, listed)
        if (s.list) {
          listed = s.list
          sel = keepListed(sel, listed)
        }
      }
      if (c.picked) expect(sel.keys).toEqual(c.picked)
      if (c.pickedCount !== undefined) expect(sel.keys.length).toBe(c.pickedCount)
      if (c.firstPicked) expect(sel.keys[0]).toBe(c.firstPicked)
      if (c.lastPicked) expect(sel.keys[sel.keys.length - 1]).toBe(c.lastPicked)
      if ('anchor' in c) expect(sel.anchor).toBe(c.anchor)
      if (c.full !== undefined) expect(sel.full).toBe(c.full)
    })
  }

  it('holds 500 at most', () => {
    expect(MAX_SELECTION).toBe(500)
  })

  it('keeps itself when nothing left the list, so a page can check on every load', () => {
    const sel = tick(tick(nothingPicked<number>(), 1), 2)
    expect(keepListed(sel, [1, 2, 3])).toBe(sel)
  })

  it('says Select all has nothing left once every title listed is picked, or it is full', () => {
    const sel = selectAll(nothingPicked<string>(), ['a', 'b'])
    expect(allPicked(sel, ['a', 'b'])).toBe(true)
    expect(allPicked(sel, ['a', 'b', 'c'])).toBe(false)
    const full = selectAll(nothingPicked<number>(), Array.from({ length: 600 }, (_, i) => i))
    expect(allPicked(full, Array.from({ length: 600 }, (_, i) => i))).toBe(true)
  })

  it('ignores a range to a title the page doesn’t list', () => {
    const sel = tick(nothingPicked<string>(), 'a')
    expect(extendTo(sel, 'z', ['a', 'b'])).toBe(sel)
  })
})

describe('the words and keys of selecting', () => {
  it('counts what is selected', () => {
    expect(countWords(3)).toBe('3 selected')
    expect(countWords(1200)).toBe('1,200 selected')
    expect(seasonsWords(2)).toBe('in 2 seasons')
    expect(seasonsWords(1)).toBe('')
  })

  it('takes the range with Shift, and ticks one without', () => {
    expect(pressAction({ shiftKey: true })).toBe('range')
    expect(pressAction({ shiftKey: false })).toBe('tick')
  })

  it('knows Select all’s keys on a Mac and elsewhere', () => {
    const k = { key: 'a', metaKey: false, ctrlKey: false, altKey: false, shiftKey: false }
    expect(isSelectAllKey({ ...k, metaKey: true })).toBe(true)
    expect(isSelectAllKey({ ...k, ctrlKey: true })).toBe(true)
    expect(isSelectAllKey({ ...k, key: 'A', ctrlKey: true })).toBe(true)
    expect(isSelectAllKey(k)).toBe(false)
    expect(isSelectAllKey({ ...k, ctrlKey: true, shiftKey: true })).toBe(false)
  })

  it('is offered only by a server at API level 52 or above', () => {
    expect(canSelect(undefined)).toBe(false)
    expect(canSelect(51)).toBe(false)
    expect(canSelect(52)).toBe(true)
  })
})

describe('a row that stands for several', () => {
  // A day's history: a movie, a run of three episodes folded into one row, two more movies.
  const listed = ['m1', 'e1', 'e2', 'e3', 'm2', 'm3']
  const run = ['e1', 'e2', 'e3']

  it('ticks the whole run, and clears it once all of it is ticked', () => {
    let sel = pressRow(nothingPicked<string>(), run, listed, 'tick')
    expect(sel.keys).toEqual(run)
    expect(sel.anchor).toBe('e1')
    expect(rowPicked(sel, run)).toBe(true)
    sel = pressRow(sel, run, listed, 'tick')
    expect(sel.keys).toEqual([])
    expect(rowPicked(sel, run)).toBe(false)
  })

  it('takes a run that grew after it was ticked as part ticked, and a press then takes the rest', () => {
    let sel = pressRow(nothingPicked<string>(), ['e1', 'e2'], listed, 'tick')
    expect(rowPicked(sel, run)).toBe('mixed')
    sel = pressRow(sel, run, listed, 'tick')
    expect(sel.keys).toEqual(['e1', 'e2', 'e3'])
  })

  it('with Shift takes from the anchor to the run’s far side, down or up', () => {
    const down = pressRow(tick(nothingPicked<string>(), 'm1'), run, listed, 'range')
    expect(down.keys).toEqual(['m1', 'e1', 'e2', 'e3'])
    const up = pressRow(tick(nothingPicked<string>(), 'm3'), run, listed, 'range')
    expect(up.keys).toEqual(['m3', 'm2', 'e3', 'e2', 'e1'])
    expect(up.anchor).toBe('m3')
  })

  it('with Shift and nothing ticked yet, ticks the run', () => {
    expect(pressRow(nothingPicked<string>(), run, listed, 'range').keys).toEqual(run)
  })
})
