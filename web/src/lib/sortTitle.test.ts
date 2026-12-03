import { describe, expect, it } from 'vitest'
import { listedUnder, ruleSortTitle, sortLetter, sortTitleHelp, sortTitleProblem, sortTitleSaved } from './sortTitle'

describe('sort titles', () => {
  it('leaves out a leading article only while the switch is on, as the server does', () => {
    expect(ruleSortTitle('The Night Desk', true)).toBe('Night Desk')
    expect(ruleSortTitle('the office', true)).toBe('office')
    expect(ruleSortTitle('A Quiet Harbor', true)).toBe('Quiet Harbor')
    expect(ruleSortTitle('An Empty Field', true)).toBe('Empty Field')
    expect(ruleSortTitle('Theodore', true)).toBe('Theodore')
    expect(ruleSortTitle('A.I.', true)).toBe('A.I.')
    expect(ruleSortTitle('The', true)).toBe('The')
    expect(ruleSortTitle('The Night Desk', false)).toBe('The Night Desk')
  })
  it('gives the A–Z letter, or # outside A to Z', () => {
    expect(sortLetter('Night Desk')).toBe('N')
    expect(sortLetter('the office')).toBe('T')
    expect(sortLetter('9 Songs')).toBe('#')
    expect(sortLetter('Élite')).toBe('#')
    expect(sortLetter('')).toBe('#')
  })
  it('says where the title is listed as the field changes', () => {
    expect(listedUnder('The Night Desk', '', true)).toEqual({ letter: 'N', why: 'by the title, without The' })
    expect(listedUnder('An Empty Field', '  ', true)).toEqual({ letter: 'E', why: 'by the title, without An' })
    expect(listedUnder('Northbound', '', true)).toEqual({ letter: 'N', why: 'by the title' })
    expect(listedUnder('The Night Desk', '', false)).toEqual({ letter: 'T', why: 'by the title' })
    expect(listedUnder('The Night Desk', ' The Night Desk', true)).toEqual({ letter: 'T', why: '' })
  })
  it('refuses what the server refuses', () => {
    expect(sortTitleProblem('The Night Desk')).toBeNull()
    expect(sortTitleProblem(`  ${'é'.repeat(200)}  `)).toBeNull()
    expect(sortTitleProblem('x'.repeat(201))).toBe('A sort title can be 200 characters at most.')
    expect(sortTitleProblem('The Night\nDesk')).toBe('A sort title can’t hold line breaks or other control characters.')
  })
  it('words the help and the toast', () => {
    expect(sortTitleHelp(true)).toContain('Libraries leave out The, A and An')
    expect(sortTitleHelp(false)).toBe('Leave it empty to sort by the title as it is written. Everyone on this server sees titles in this order.')
    expect(sortTitleSaved('The Night Desk', ' The Night Desk ')).toBe('The Night Desk is listed as “The Night Desk”, under T.')
    expect(sortTitleSaved('The Night Desk', '')).toBe('The Night Desk sorts by its title again.')
  })
})
