import { describe, expect, it } from 'vitest'
import { ICONS, ICON_NAMES, iconMarkup } from './icons'

// Every idea the apps share, by the name each app asks for it with. The
// Android and Apple apps keep the same list of ideas.
const VOCABULARY = [
  'play', 'pause', 'back10', 'fwd10', 'next', 'prev', 'restart', 'volume', 'mute', 'cc', 'audio', 'episodes', 'full', 'unfull', 'pip', 'fill', 'cast', 'airplay', 'trailer',
  'home', 'film', 'tv', 'live', 'guide', 'search', 'download', 'bookmark', 'inbox', 'gear', 'person', 'server', 'arrow-left', 'chev-left', 'close', 'more', 'more-v', 'chev', 'arrow-right', 'chev-down', 'chev-up', 'external',
  'watched', 'check', 'undo', 'downloaded', 'record', 'stop', 'bell', 'bell-on', 'star', 'star-on', 'lock', 'warning', 'info', 'offline',
  'plus', 'pencil', 'trash', 'flag', 'refresh', 'sort', 'filter', 'grid', 'list', 'grip', 'arrow-up', 'arrow-down', 'eye', 'eye-off', 'copy', 'swap', 'folder', 'signout',
  'sliders', 'globe', 'rows', 'users', 'shield', 'phone', 'calendar', 'clock',
  'key-back', 'key-playpause', 'tri-up', 'tri-down', 'tri-left', 'tri-right', 'keypad', 'mic', 'backspace', 'space', 'shift', 'keyboard',
]

describe('the shared pictures', () => {
  it('draw every idea the apps share', () => {
    expect(VOCABULARY.filter((name) => !(name in ICONS))).toEqual([])
  })

  it('give each picture a drawing in a 24-unit box', () => {
    for (const name of ICON_NAMES) {
      const parts = ICONS[name]
      expect(parts.length, name).toBeGreaterThan(0)
      for (const p of parts) if ('d' in p) expect(p.d, name).toMatch(/^M[\d\s.,MmLlHhVvCcSsQqTtAaZz-]+$/)
    }
  })

  it('give no two ideas the same drawing, but Back on a remote and Mark unwatched', () => {
    const seen = new Map<string, string>()
    const same: string[] = []
    for (const name of ICON_NAMES) {
      const key = JSON.stringify(ICONS[name])
      const other = seen.get(key)
      if (other) same.push(`${other} ${name}`)
      else seen.set(key, name)
    }
    expect(same).toEqual(['undo key-back'])
  })

  it('write markup hidden from screen readers, or named', () => {
    expect(iconMarkup('close')).toBe('<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg>')
    expect(iconMarkup('play', { label: 'Play "it"', size: 20, className: 'big' })).toContain('width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="big" role="img" aria-label="Play &quot;it&quot;"><path d="M7.5 4.5v15l12-7.5z" fill="currentColor"/>')
    expect(iconMarkup('back10')).toContain('>10</text>')
  })
})
