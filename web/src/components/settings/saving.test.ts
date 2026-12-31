import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'
import { describe, expect, it } from 'vitest'

// Saving is drawn once for every Settings page: a page declares its draft
// with `useDraft` and the frame draws the bar, the leave check and the keys.
// These read the pages' source, so a page that goes back to drawing its own
// fails here rather than in someone's browser.

const SRC = join(import.meta.dirname, '..', '..')

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name)
    if (entry.isDirectory()) return sources(path)
    return /\.tsx?$/.test(entry.name) && !/\.test\.tsx?$/.test(entry.name) ? [path] : []
  })
}

const pages = sources(join(SRC, 'pages')).map((path) => ({ name: relative(SRC, path), text: readFileSync(path, 'utf8') }))
const named = (test: (text: string) => boolean) => pages.filter((p) => test(p.text)).map((p) => p.name)

describe('Saving in Settings is drawn once', () => {
  it('no page writes the bar’s words or draws a bar of its own', () => {
    expect(named((text) => text.includes('Unsaved changes'))).toEqual([])
    expect(named((text) => /<SaveBar\b|function SaveBar\b/.test(text))).toEqual([])
  })

  it('only the Settings layout mounts the bar', () => {
    expect(named((text) => text.includes('<SaveBarHost'))).toEqual(['pages/settings/SettingsLayout.tsx'])
  })

  it('a page that declares a draft leaves the leave check to the frame', () => {
    const drafts = pages.filter((p) => /\buseDraft\(/.test(p.text))
    expect(drafts.length).toBeGreaterThan(0)
    expect(drafts.filter((p) => /<LeaveCheck\b/.test(p.text)).map((p) => p.name)).toEqual([])
  })

  it('the toast rises by what the bar sets', () => {
    const rise = '--save-bar-rise'
    expect(readFileSync(join(SRC, 'components', 'Toast.tsx'), 'utf8')).toContain(rise)
    expect(readFileSync(join(SRC, 'components', 'settings', 'SaveBar.tsx'), 'utf8')).toContain(rise)
  })

  it('the window’s frame holds the bar’s place and none of its code', () => {
    const layout = readFileSync(join(SRC, 'Layout.tsx'), 'utf8')
    expect(layout).toContain('SAVE_BAR_SLOT')
    expect(layout).not.toMatch(/settings\/(SaveBar|drafts)'|lib\/saveBar'/)
  })
})
