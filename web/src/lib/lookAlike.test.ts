import { describe, expect, it } from 'vitest'
import { CONFUSABLES, CONFUSABLES_SOURCE } from './confusables'
import { nameLike, skeleton } from './lookAlike'

const named = (...names: string[]) => names.map((name) => ({ name }))
// The generator, which names the version and the source's SHA-256.
const [generator = ''] = Object.values(import.meta.glob<string>('../../scripts/confusables.mjs', { query: '?raw', import: 'default', eager: true }))
const sha256 = async (s: string) => [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(s)))].map((b) => b.toString(16).padStart(2, '0')).join('')

describe('names that look alike', () => {
  it('is the table the generator wrote, from Unicode’s confusables data at the version the generator names', async () => {
    expect(generator).toContain(`const VERSION = '${CONFUSABLES_SOURCE.version}'`)
    expect(generator).toContain(`const SHA256 = '${CONFUSABLES_SOURCE.sha256}'`)
    expect(CONFUSABLES_SOURCE.url).toBe(`https://www.unicode.org/Public/${CONFUSABLES_SOURCE.version}/security/confusables.txt`)
    // Every entry as written: one changed by hand, or the table cut short, fails here.
    expect(await sha256(CONFUSABLES)).toBe(CONFUSABLES_SOURCE.table)
    expect(CONFUSABLES.split(',')).toHaveLength(6712)
  })

  it('finds a worker’s name, or the server’s number after it', () => {
    const workers = named('Den PC', 'node-a')
    expect(nameLike('Den PC 2', workers)).toBe('Den PC')
    expect(nameLike('den pc', workers)).toBe('Den PC')
    expect(nameLike('den-pc', workers)).toBe('Den PC')
    for (const name of ['Den PC!', 'Den/PC', 'Den:PC', 'Den·PC', 'Den PC (2)', 'Den PC #2', 'Den PC-2']) expect(nameLike(name, workers), name).toBe('Den PC')
    expect(nameLike('Den PC Two', workers)).toBeUndefined()
    expect(nameLike('Den PCs', workers)).toBeUndefined()
    expect(nameLike('nas-box', workers)).toBeUndefined()
  })

  it('finds one spelled otherwise that is drawn the same', () => {
    const workers = named('Garage PC', 'Den PC', 'Hall', 'Bill', 'Lab', 'Mini', 'office', 'Robin’s Mac mini')
    const cases: [string, string][] = [
      ['Gаrаgе РС', 'Cyrillic а, е, Р and С'],
      ['Garage ΡC', 'Greek capital rho'],
      ['Ｇａｒａｇｅ ＰＣ', 'full-width letters'],
      ['Ga\u0301rage PC', 'an accent'],
      ['Gar\u200bage PC', 'a zero-width space'],
      ['Gaгage PC', 'Cyrillic г, drawn as r'],
      ['Gɑrɑge PC', 'Latin alpha ɑ'],
      ['Garage PϹ', 'Greek lunate sigma, drawn as C'],
      ['Ꮐarage PC', 'Cherokee Ꮐ'],
      ['Garage ᏢC', 'Cherokee Ꮲ'],
      ['Dеn PC', 'Cyrillic е'],
      ['offιce', 'Greek iota'],
      ['ⲟffice', 'Coptic o'],
      ['0ffice', '0 for O'],
      ['HaIl', 'capital I for l'],
      ['Ha11', '1 for l'],
      ['Bi||', 'bars for l'],
      ['LaЬ', 'Cyrillic capital soft sign, drawn as b'],
      ['Mını', 'dotless ı'],
      ['Ⅿⅰnⅰ', 'Roman numerals'],
      ['oﬀice', 'a ligature'],
      ['𝐌𝐢𝐧𝐢', 'mathematical bold'],
      ['Robin’s Mac rnini', 'rn for m'],
      ['offlce', 'l for i'],
      ['Robin’s Mac mlnl', 'l for i, twice'],
    ]
    for (const [name, what] of cases) expect(nameLike(name, workers), `${name}: ${what}`).toBeDefined()
    expect(skeleton('Garage PC')).toBe(skeleton('gаrаgе-рс'))
    expect(skeleton('σ')).toBe(skeleton('o'))
  })

  it('tells apart what Unicode doesn’t draw alike, and never warns of 5 against S', () => {
    const workers = named('nass', 'Den PC', 'Lab', 'Mini', 'nas-box')
    expect(nameLike('nas5', workers)).toBeUndefined()
    expect(nameLike('nas-bot', workers)).toBeUndefined()
    // Unicode draws Cyrillic п as Greek π, and small ь as Latin ƅ: not as n and b.
    expect(skeleton('п')).toBe(skeleton('π'))
    expect(nameLike('Dеп PC', workers)).toBeUndefined()
    expect(nameLike('Laь', workers)).toBeUndefined()
  })

  it('reads the pairs drawn as one letter only in the case they look alike in', () => {
    expect(nameLike('Clare', named('Dare'))).toBeUndefined()
    expect(nameLike('Dare', named('Clare'))).toBeUndefined()
    expect(nameLike('clare', named('dare'))).toBe('dare')
    expect(nameLike('cIare', named('dare'))).toBe('dare')
    expect(nameLike('VVorkshop', named('Workshop'))).toBe('Workshop')
  })

  it('finds a name of punctuation alone only as itself', () => {
    expect(nameLike('???', named('!!!'))).toBeUndefined()
    expect(nameLike('!!!', named('!!!'))).toBe('!!!')
    expect(nameLike('Den PC', named('!!!'))).toBeUndefined()
    expect(nameLike('!!!', named('Den PC'))).toBeUndefined()
  })
})
