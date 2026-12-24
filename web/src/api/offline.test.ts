import { expect, it } from 'vitest'
import { downloadsPoll } from './offline'

it('asks often only while something is being sent', () => {
  expect(downloadsPoll(1)).toBeLessThan(downloadsPoll(0))
})
