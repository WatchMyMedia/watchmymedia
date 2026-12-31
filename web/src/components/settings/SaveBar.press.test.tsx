// @vitest-environment happy-dom
import { act, useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ConfirmationCancelled } from '../../api/withConfirm'
import { dialog, draw, pass, person, press, saveBar, settle, type, type Drawn, isOff } from '../../testing/press'
import { Changed, SaveBarHost, SavedLine } from './SaveBar'
import { saveOnEnter, useDraft, type DraftFix } from './drafts'
import { SAVE_BAR_SLOT } from './saveBarSlot'

// A page of two drafts, as General has, with saves the test answers.
let sent: string[]
let refuse: Record<string, unknown>

function Typed({ label, guarded, saveLabel, saved, read, fixes }: { label: string; guarded?: boolean; saveLabel?: string; saved?: string; read?: boolean; fixes?: (save: () => Promise<void>) => DraftFix[] }) {
  const [kept, setKept] = useState('den')
  const [text, setText] = useState<string | null>(null)
  const [stale, setStale] = useState(false)
  const value = text ?? kept
  const dirty = text !== null && text !== kept
  const send = async (force = false) => {
    sent.push(`${label}=${value}`)
    await Promise.resolve()
    if (refuse[label] === 'stale' && !force) { setStale(true); throw new Error('Someone else changed this while you were here.') }
    if (refuse[label] && refuse[label] !== 'stale') throw refuse[label]
    setKept(value); setText(null); setStale(false)
  }
  const draft = useDraft({
    name: label, dirty, guarded, saveLabel, saved,
    invalid: value === 'bad' && 'Fix the name first.',
    save: async () => { if (value === 'slip') return false; await send(); return read ? { said: 'Subtitles now start.', read: true } : undefined },
    discard: () => { setText(null); setStale(false) },
    problem: stale && fixes ? { why: 'Someone else changed this while you were here.', fixes: fixes(() => send(true)) } : null,
  })
  return (
    <div>
      <label>{label}<input value={value} onChange={(e) => setText(e.target.value)} onKeyDown={saveOnEnter} /></label>
      <Changed when={dirty} />
      <SavedLine draft={draft} />
    </div>
  )
}

const NAME = 'Server name'
const ADDRESS = 'Address'
const page = (props: Partial<Parameters<typeof Typed>[0]> = {}, auth = person(true)) => draw(
  <>
    <Typed label={NAME} saved="The apps see the new name within a minute." {...props} />
    <Typed label={ADDRESS} guarded saveLabel="Save address" />
    <SaveBarHost />
  </>,
  { path: '/settings/general', auth },
)
const bar = saveBar
/** The bar's words as they are read, one piece after another. */
const barWords = () => {
  const el = bar()
  const out: string[] = []
  if (!el) return ''
  const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
  while (walk.nextNode()) {
    const text = (walk.currentNode.textContent ?? '').trim()
    if (text) out.push(text)
  }
  return out.join(' ')
}
const goTo = async (d: Drawn, href: string) => { await act(async () => { void d.router.navigate({ href }) }); await settle() }
const keyS = async (init: KeyboardEventInit) => {
  const e = new KeyboardEvent('keydown', { key: 's', bubbles: true, cancelable: true, ...init })
  await act(async () => { window.dispatchEvent(e) })
  await settle()
  return e.defaultPrevented
}

beforeEach(() => { sent = []; refuse = {} })
afterEach(() => { vi.useRealTimers() })

describe('The save bar, from a page that only declares its drafts', () => {
  it('is not there until something changes, then names it, and Discard puts it back', async () => {
    const d = await page()
    expect(bar()).toBeNull()
    expect(d.words()).not.toContain('Changed')
    await type(d.input(NAME), 'attic')
    expect(barWords()).toBe('Unsaved changes Server name Discard Save')
    expect(d.words()).toContain('Changed')
    expect(document.querySelector('[role="status"]')!.textContent).toBe('Unsaved changes. Save and Discard are at the end of the page.')
    await press(d.button('Discard'))
    expect(bar()).toBeNull()
    expect(d.input(NAME).value).toBe('den')
    expect(sent).toEqual([])
  })

  it('goes when a change is undone by hand', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await type(d.input(NAME), 'den')
    expect(bar()).toBeNull()
  })

  it('says Saved and what the change did, in the bar and beside the field, then goes', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const d = await page()
    await type(d.input(NAME), 'attic')
    await press(d.button('Save'))
    expect(sent).toEqual(['Server name=attic'])
    expect(barWords()).toBe('Saved The apps see the new name within a minute.')
    expect(bar()!.querySelectorAll('button')).toHaveLength(0)
    expect(d.words()).toContain('Saved. The apps see the new name within a minute.')
    expect(d.words()).not.toContain('Changed')
    await pass(4000)
    expect(bar()).not.toBeNull()
    await pass(1500)
    expect(bar()).toBeNull()
    // The line beside the field stays until the field is changed again.
    expect(d.words()).toContain('Saved. The apps see the new name within a minute.')
    await type(d.input(NAME), 'loft')
    expect(d.words()).not.toContain('Saved.')
  })

  it('ends Saved at once on the next change', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await press(d.button('Save'))
    await type(d.input(ADDRESS), 'tv.example.net')
    expect(barWords()).toBe('Unsaved changes Address Discard Save address')
  })

  it('is one bar for two drafts, and saves them in the page’s order', async () => {
    const d = await page()
    await type(d.input(ADDRESS), 'tv.example.net')
    await type(d.input(NAME), 'attic')
    expect(document.querySelectorAll('[role="region"]')).toHaveLength(1)
    expect(barWords()).toBe('Unsaved changes 2 unsaved changes Server name and Address Discard Save')
    await press(d.button('Save'))
    expect(sent).toEqual(['Server name=attic', 'Address=tv.example.net'])
    expect(barWords()).toBe('Saved Server name and Address.')
  })

  it('keeps a refused draft, says which saved and which didn’t, and tries again', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await type(d.input(ADDRESS), 'tv.example.net')
    refuse[ADDRESS] = new TypeError('Failed to fetch')
    await press(d.button('Save'))
    expect(barWords()).toBe('Saved Server name. Address wasn’t saved. The server didn’t answer, so nothing was changed. Check the connection and try again. Discard Try again')
    expect(bar()!.querySelector('[role="alert"]')).not.toBeNull()
    expect(d.input(ADDRESS).value).toBe('tv.example.net')
    refuse = {}
    await press(d.button('Try again'))
    expect(sent).toEqual(['Server name=attic', 'Address=tv.example.net', 'Address=tv.example.net'])
    expect(barWords()).toBe('Saved')
  })

  it('says nothing when the password dialog is canceled, and keeps the draft', async () => {
    const d = await page()
    await type(d.input(ADDRESS), 'tv.example.net')
    refuse[ADDRESS] = new ConfirmationCancelled()
    await press(d.button('Save address'))
    expect(barWords()).toBe('Unsaved changes Address Discard Save address')
  })

  it('turns Save off with the reason while a field has a mistake', async () => {
    const d = await page()
    await type(d.input(NAME), 'bad')
    expect(barWords()).toBe('Unsaved changes Server name Fix the name first. Discard Save')
    expect(isOff(d.button('Save'))).toBe(true)
    await press(d.button('Save'))
    expect(sent).toEqual([])
  })

  it('stays as it is when a draft sends nothing because its page shows the mistake', async () => {
    const d = await page()
    await type(d.input(NAME), 'slip')
    await press(d.button('Save'))
    expect(sent).toEqual([])
    expect(barWords()).toBe('Unsaved changes Server name Discard Save')
  })

  it('holds what a save did beyond what was asked until Got it', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const d = await page({ read: true })
    await type(d.input(NAME), 'attic')
    await press(d.button('Save'))
    expect(barWords()).toBe('Saved Subtitles now start. Got it')
    await pass(8000)
    expect(bar()).not.toBeNull()
    await press(d.button('Got it'))
    expect(bar()).toBeNull()
  })

  it('makes a fix the bar’s buttons: drop the draft, or save it anyway', async () => {
    const fixes = (save: () => Promise<void>): DraftFix[] => [{ label: 'Use the latest values', discard: true }, { label: 'Save mine anyway', guarded: true, save }]
    const d = await page({ fixes })
    await type(d.input(NAME), 'attic')
    refuse[NAME] = 'stale'
    await press(d.button('Save'))
    expect(barWords()).toBe('Not saved Someone else changed this while you were here. Use the latest values Save mine anyway')
    await press(d.button('Save mine anyway'))
    expect(sent).toEqual(['Server name=attic', 'Server name=attic'])
    expect(barWords()).toBe('Saved The apps see the new name within a minute.')

    await type(d.input(NAME), 'loft')
    await press(d.button('Save'))
    await press(d.button('Use the latest values'))
    expect(bar()).toBeNull()
    expect(d.input(NAME).value).toBe('attic')
  })

  it('carries the lock and says why, away from home, on a draft that asks for the password', async () => {
    const d = await page({}, person(true, { onAdminNetwork: false }))
    await type(d.input(NAME), 'attic')
    expect(barWords()).toBe('Unsaved changes Server name Discard Save')
    await type(d.input(ADDRESS), 'tv.example.net')
    expect(barWords()).toContain('Away from home, this asks for your password.')
    expect(d.button(/^Save \(asks for your password\)$/)).toBeDefined()
  })
})

describe('Keys', () => {
  it('saves on Enter in a one-line field', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await act(async () => { d.input(NAME).dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })) })
    await settle()
    expect(sent).toEqual(['Server name=attic'])
  })

  it('saves on Ctrl+S or ⌘S while the bar is showing, and leaves the key to the browser otherwise', async () => {
    const d = await page()
    expect(await keyS({ ctrlKey: true })).toBe(false)
    await type(d.input(NAME), 'attic')
    expect(await keyS({ ctrlKey: true, shiftKey: true })).toBe(false)
    expect(await keyS({ metaKey: true })).toBe(true)
    expect(sent).toEqual(['Server name=attic'])
    await type(d.input(NAME), 'bad')
    expect(await keyS({ ctrlKey: true })).toBe(false)
  })
})

describe('Leaving a page with a draft', () => {
  it('asks by name, and Keep editing stays', async () => {
    const d = await page()
    await goTo(d, '/settings/lists')
    expect(d.path()).toBe('/settings/lists')
    await goTo(d, '/settings/general')
    await type(d.input(NAME), 'attic')
    await type(d.input(ADDRESS), 'tv.example.net')
    await goTo(d, '/settings/lists')
    expect(d.path()).toBe('/settings/general')
    expect(dialog()!.textContent).toContain('Leave without saving?')
    expect(dialog()!.textContent).toContain('Your changes to Server name and Address aren’t saved.')
    await press(d.button('Keep editing'))
    expect(dialog()).toBeNull()
    expect(d.path()).toBe('/settings/general')
    expect(d.input(NAME).value).toBe('attic')
  })

  it('leaves without saving when asked to', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await goTo(d, '/settings/lists')
    await press(d.button('Leave without saving'))
    expect(d.path()).toBe('/settings/lists')
    expect(sent).toEqual([])
  })

  it('saves and leaves', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await goTo(d, '/settings/lists')
    await press(d.button('Save and leave'))
    expect(sent).toEqual(['Server name=attic'])
    expect(d.path()).toBe('/settings/lists')
  })

  it('stays when a save is refused, and the bar says why', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    refuse[NAME] = new Error('That name is taken')
    await goTo(d, '/settings/lists')
    await press(d.button('Save and leave'))
    expect(d.path()).toBe('/settings/general')
    expect(dialog()).toBeNull()
    expect(barWords()).toBe('Not saved That name is taken. Discard Try again')
  })
})

describe('Where the bar is drawn', () => {
  it('is in the window’s place for it, even when that place and Settings are drawn together', async () => {
    // As on a direct load, or on leaving a task for its page: the frame's stack is new in the same drawing.
    const d = await draw(
      <>
        <Typed label={NAME} />
        <SaveBarHost />
        <footer><div id={SAVE_BAR_SLOT} /></footer>
      </>,
      { path: '/settings/general' },
    )
    await type(d.input(NAME), 'attic')
    expect(document.getElementById(SAVE_BAR_SLOT)!.contains(bar())).toBe(true)
  })

  it('is drawn in place where a page is drawn alone', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    expect(bar()).not.toBeNull()
    expect(document.getElementById(SAVE_BAR_SLOT)).toBeNull()
  })
})

describe('Where the focus goes', () => {
  /** Reaches a button of the bar from the field, as Tab does. */
  const tabTo = async (from: HTMLElement, to: HTMLElement) => {
    await act(async () => { from.focus(); to.focus() })
    await settle()
  }

  it('stays on the button through a save that is refused, which is Try again by then', async () => {
    refuse[NAME] = new Error('The server said no.')
    const d = await page()
    await type(d.input(NAME), 'attic')
    const save = d.button('Save')
    await tabTo(d.input(NAME), save)
    await press(save)
    expect(barWords()).toBe('Not saved The server said no. Discard Try again')
    expect(document.activeElement).toBe(d.button('Try again'))
  })

  it('returns to where it came from when Saved takes the buttons away', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await tabTo(d.input(NAME), d.button('Save'))
    await press(d.button('Save'))
    expect(barWords()).toBe('Saved The apps see the new name within a minute.')
    expect(document.activeElement).toBe(d.input(NAME))
  })

  it('returns to where it came from when Discard takes the bar away', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    await tabTo(d.input(NAME), d.button('Discard'))
    await press(d.button('Discard'))
    expect(bar()).toBeNull()
    expect(document.activeElement).toBe(d.input(NAME))
  })

  it('brings nothing back after a press of the pointer, which on a phone would open the keyboard again', async () => {
    const d = await page()
    await type(d.input(NAME), 'attic')
    const save = d.button('Save')
    await act(async () => {
      d.input(NAME).focus()
      save.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true }))
      save.focus()
    })
    await press(save)
    expect(barWords()).toBe('Saved The apps see the new name within a minute.')
    expect(document.activeElement).not.toBe(d.input(NAME))
  })

})
