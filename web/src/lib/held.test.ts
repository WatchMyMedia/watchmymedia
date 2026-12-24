import { describe, expect, it } from 'vitest'
import { heldWords } from './held'

const GB = 2 ** 30
const words = (held: number, waiting?: number, on?: string) => heldWords({ held, bytes: held * GB, waiting }, 'download', { on, none: 'No downloads yet' })

describe('what devices hold', () => {
  it('says what is there, and apart from it what waits', () => {
    expect(words(4, 1)).toEqual(['4 downloads', '4.0 GB', '1 waiting'])
    expect(words(1)).toEqual(['1 download', '1.0 GB'])
    expect(words(3, 0, 'Kitchen iPad')).toEqual(['3 downloads', '3.0 GB on Kitchen iPad'])
  })

  it('calls nothing there that has still to come', () => {
    expect(words(0, 2, 'Kitchen iPad')).toEqual(['No downloads yet', '2 waiting'])
  })
})
