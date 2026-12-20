import { describe, expect, it } from 'vitest'
import { statedParts } from './stated'

describe('what a machine stated, in the page’s sentences', () => {
  it('is set apart wherever it is quoted, the longest first', () => {
    expect(statedParts('Let nas-box convert for Lantern House?', ['nas-box'])).toEqual([
      { text: 'Let ', stated: false }, { text: 'nas-box', stated: true }, { text: ' convert for Lantern House?', stated: false },
    ])
    expect(statedParts('Den PC 2 is like Den PC', ['Den PC', 'Den PC 2']).filter((p) => p.stated).map((p) => p.text)).toEqual(['Den PC 2', 'Den PC'])
    // A name with signs a pattern would read is quoted as it is.
    expect(statedParts('That’s not the code a+b (1) shows.', ['a+b (1)'])[1]).toEqual({ text: 'a+b (1)', stated: true })
    expect(statedParts('Nothing quoted', [undefined, ''])).toEqual([{ text: 'Nothing quoted', stated: false }])
  })
})
