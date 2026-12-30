import { describe, expect, it } from 'vitest'
import { noteBlocks, noteHref, noteText } from './releaseNotes'

// What's new in this version draws the notes' headings, paragraphs, lists and
// links, and nothing else: no HTML ever reaches the page as HTML.

describe('noteBlocks', () => {
  it('reads a changelog section: a paragraph, a bold heading and a list with lines carried on', () => {
    const md = [
      'Activity now says how well plays went.',
      'It is all in the web app.',
      '',
      '**Where addresses are**',
      '',
      '- Activity can say roughly where an address is,',
      '  the town and the provider.',
      '- Turning it on fetches two databases by [DB-IP](https://db-ip.example.com) from',
      '  `downloads.example.com`.',
      '',
      '### Fixed',
      '1. The guide no longer ends a day early.',
    ].join('\n')
    expect(noteBlocks(md)).toEqual([
      { kind: 'paragraph', text: [{ text: 'Activity now says how well plays went. It is all in the web app.' }] },
      { kind: 'heading', text: [{ text: 'Where addresses are' }] },
      {
        kind: 'list',
        ordered: false,
        items: [
          [{ text: 'Activity can say roughly where an address is, the town and the provider.' }],
          [{ text: 'Turning it on fetches two databases by ' }, { text: 'DB-IP', href: 'https://db-ip.example.com' }, { text: ' from downloads.example.com.' }],
        ],
      },
      { kind: 'heading', text: [{ text: 'Fixed' }] },
      { kind: 'list', ordered: true, items: [[{ text: 'The guide no longer ends a day early.' }]] },
    ])
  })

  it('keeps bold as bold within a line', () => {
    expect(noteText('**Tablo tuners.** Antenna channels')).toEqual([{ text: 'Tablo tuners.', strong: true }, { text: ' Antenna channels' }])
  })

  it('keeps emphasis as emphasis, and a lone asterisk as one', () => {
    expect(noteText('Opens *Setup & features* first')).toEqual([{ text: 'Opens ' }, { text: 'Setup & features', em: true }, { text: ' first' }])
    expect(noteText('**Bold and *both***')).toEqual([{ text: 'Bold and ', strong: true }, { text: 'both', strong: true, em: true }])
    expect(noteText('[*Guide*](https://example.com/g) and `*code*`')).toEqual([{ text: 'Guide', href: 'https://example.com/g' }, { text: ' and *code*' }])
    expect(noteText('5 * 3 * 2, and a star*')).toEqual([{ text: '5 * 3 * 2, and a star*' }])
    expect(noteText('\\*not emphasis\\*')).toEqual([{ text: '*not emphasis*' }])
  })

  it('draws HTML as its words', () => {
    expect(noteBlocks('<img src=x onerror=alert(1)> and <b>bold</b>')).toEqual([{ kind: 'paragraph', text: [{ text: '<img src=x onerror=alert(1)> and <b>bold</b>' }] }])
  })

  it('is empty for empty notes', () => {
    expect(noteBlocks('')).toEqual([])
    expect(noteBlocks('\n\n')).toEqual([])
  })
})

describe('noteHref', () => {
  it('keeps web links and opens a path in the repository on GitHub', () => {
    expect(noteHref('https://watchmy.media/guide/')).toBe('https://watchmy.media/guide/')
    expect(noteHref('docs/remote-access.md')).toBe('https://github.com/WatchMyMedia/watchmymedia/blob/main/docs/remote-access.md')
  })

  it('makes no link of another scheme', () => {
    expect(noteHref('javascript:alert(1)')).toBeUndefined()
    expect(noteHref('data:text/html,hi')).toBeUndefined()
    expect(noteHref('//example.com')).toBeUndefined()
    expect(noteText('[click](javascript:void)')).toEqual([{ text: 'click' }])
  })
})
