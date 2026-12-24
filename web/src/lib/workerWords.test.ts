import { describe, expect, it } from 'vitest'
import { convertsWith, encoderNameWords, takesNoneWords } from './workerWords'

describe('A machine that converts, in words', () => {
  it('says why it takes no plays, for every state in which it takes none', () => {
    const states = ['paused', 'no_gpu', 'needs_update', 'testing', 'draining', 'not_answering'] as const
    for (const state of states) expect(takesNoneWords(state), state).toMatch(/^(Takes no|Finishes the plays it has|Isn’t connected)/)
    expect(takesNoneWords('ready')).toBe('')
  })

  it('names what it converts with, by what it has or by the encoder it ran', () => {
    expect([convertsWith({ hwaccel: 'videotoolbox' }), convertsWith({ hwaccel: 'software' }), convertsWith(undefined)]).toEqual(['VideoToolbox', 'Software encoder', ''])
    expect([encoderNameWords('hevc_qsv'), encoderNameWords('libx264'), encoderNameWords('something'), encoderNameWords(undefined)]).toEqual(['Quick Sync', 'Software encoder', 'something', ''])
  })
})
