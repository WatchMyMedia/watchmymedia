import { describe, expect, it } from 'vitest'
import { inWords, inWordsFirst, listed, timesAlone, timesWords } from './wording'

describe('small pieces of a sentence', () => {
  it('lists names', () => {
    expect([listed([]), listed(['Ari']), listed(['Ari', 'Bo']), listed(['Ari', 'Bo', 'Cleo'])]).toEqual(['', 'Ari', 'Ari and Bo', 'Ari, Bo and Cleo'])
  })

  it('says a small count as a word', () => {
    expect([inWords(0), inWords(2), inWords(10), inWords(11), inWords(1200)]).toEqual(['no', 'two', 'ten', '11', '1,200'])
    expect([inWordsFirst(2), inWordsFirst(12)]).toEqual(['Two', '12'])
    expect([timesWords(1), timesWords(2), timesWords(3)]).toEqual(['once', 'twice', '3 times'])
    expect([0, 1, 2, 1200].map(timesAlone)).toEqual(['Never', 'Once', 'Twice', '1,200 times'])
  })
})
