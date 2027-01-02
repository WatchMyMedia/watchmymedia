// @vitest-environment happy-dom
import { useState, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { choose, dialog, draw, fakeServer, held, key, press } from '../testing/press'
import { LiveRecordings } from '../pages/LiveRecordings'
import { ChangePosterDialog } from './ChangePosterDialog'
import { DeleteDialog } from './DeleteDialog'
import { FixMatchDialog } from './FixMatchDialog'
import { FolderPicker } from './FolderPicker'
import { ListMoreMenu } from './ListParts'
import { RemindControls } from './liveTV/LiveReminders'
import { FollowExplainer } from './NotifyMe'
import { RematchDialog } from './RematchDialog'
import { SegmentEditorDialog } from './SegmentEditorDialog'

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  server = fakeServer()
  server.on('GET', '/api/delete/preview', () => ({ status: 200, body: { files: [], size: 0, apps: [], otherEpisodes: [], keptFiles: 0, trailers: 0, choices: { keep: false, exclude: false } } }))
})
afterEach(() => { Reflect.deleteProperty(navigator, 'serviceWorker'); vi.unstubAllGlobals(); vi.restoreAllMocks() })

/** A page with one button, which opens this. */
function Opens({ children }: { children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false)
  return <main><button type="button" onClick={(e) => { e.currentTarget.focus(); setOpen(true) }}>Open it</button>{open && children(() => setOpen(false))}</main>
}

// Each has a frame of its own, not Dialog's.
const dialogs: [string, (close: () => void) => ReactNode][] = [
  ['Delete', (close) => <DeleteDialog item={{ type: 'movie', id: 1 }} name="Low Orbit" onClose={close} />],
  ['Fix match on a title', (close) => <RematchDialog kind="movie" current={{ id: 1, libraryId: 1, tmdbId: 101, title: 'Low Orbit', files: 1 }} onClose={close} />],
  ['Fix match on a file', (close) => <FixMatchDialog file={{ id: 1, relativePath: 'Low Orbit.mkv', parsed: { title: 'Low Orbit' } }} type="movie" onClose={close} />],
  ['Change poster', (close) => <ChangePosterDialog title="Low Orbit" targets={[{ kind: 'movie', id: 1, label: 'Movie' }]} onClose={close} />],
  ['Skip segments', (close) => <SegmentEditorDialog fileId={1} title="Low Orbit.mkv" onClose={close} />],
  ['Choose a folder', (close) => <FolderPicker onPick={() => {}} onClose={close} />],
  ['Notify me', (close) => <FollowExplainer show="Harbor Lights" onAnswer={close} />],
]

describe('The focus goes back to what opened', () => {
  it.each(dialogs)('%s', async (_, drawn) => {
    const p = await draw(<Opens>{drawn}</Opens>)
    const ways = [
      () => key(document.activeElement!, 'Escape'),
      () => press(dialog()!.closest('[data-above-page]')!),
      () => press([...dialog()!.querySelectorAll('button')].find((b) => /^(Close|Cancel|OK|Not now)$/.test(b.getAttribute('aria-label') ?? b.textContent))!),
    ]
    for (const close of ways) {
      await press(p.button('Open it'))
      // As a person who has gone into it.
      dialog()!.querySelector<HTMLElement>('input:not([disabled]), button:not([disabled])')?.focus()
      expect(dialog()!.contains(document.activeElement)).toBe(true)
      await close()
      expect(dialog()).toBeNull()
      expect(document.activeElement).toBe(p.button('Open it'))
    }
  })
})

describe('A dialog opened from a menu that goes as it opens', () => {
  it('gives the focus back to a list’s ⋯', async () => {
    const page = (close: () => void) => <DeleteDialog item={{ type: 'movie', id: 1 }} name="Low Orbit" onClose={close} />
    function Page() {
      const [asking, setAsking] = useState(false)
      return <><ListMoreMenu label="More for Road movies">{(close) => <button type="button" role="menuitem" onClick={() => { close(); setAsking(true) }}>Delete list…</button>}</ListMoreMenu>{asking && page(() => setAsking(false))}</>
    }
    await draw(<Page />)
    const more = document.querySelector<HTMLElement>('[aria-haspopup="menu"]')!
    await press(more)
    await choose('Delete list…')
    await key(document.activeElement!, 'Escape')
    expect(dialog()).toBeNull()
    expect(document.activeElement).toBe(more)
  })

  it('gives the focus back to a recording’s ⋯', async () => {
    const r = { id: 'r1', state: 'done', title: 'Harbor Lights', number: '7.1', channelName: 'LKSD', start: '2026-12-01T20:00:00Z', end: '2026-12-01T21:00:00Z', kind: 'movie', canDelete: true, canCancel: false }
    server.on('GET', '/api/server', () => ({ status: 200, body: { apiLevel: 54 } }))
    server.on('GET', '/api/live-tv/capabilities', () => ({ status: 200, body: { allowed: true, enabled: true, playback: true, guide: true, recording: true, canRecord: true, bufferSeconds: 60 } }))
    server.on('GET', '/api/live-tv/recordings', (req) => ({ status: 200, body: { items: req.query?.section === 'recorded' ? [r] : [], rules: [] } }))
    await draw(<LiveRecordings />)
    const more = document.querySelector<HTMLElement>('[aria-label^="More for Harbor Lights"]')!
    await press(more)
    await choose('Delete…')
    expect(dialog()!.contains(document.activeElement)).toBe(true)
    await key(document.activeElement!, 'Escape')
    expect(dialog()).toBeNull()
    expect(document.activeElement).toBe(more)
  })
})

describe('Remind me', () => {
  it('hands the focus on when it goes, after the question before it', async () => {
    vi.stubGlobal('Notification', { permission: 'default' })
    vi.stubGlobal('isSecureContext', true)
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: {} })
    const now = Date.parse('2026-12-01T20:00:00Z')
    const programme = { id: 'p1', title: 'Harbor Lights', start: '2026-12-01T22:00:00Z', end: '2026-12-01T23:00:00Z' }
    const reply = held()
    server.on('PUT', '/api/live-tv/reminders', async () => { await reply.wait; return { status: 200, body: {} } })
    function Page() {
      const [set, setSet] = useState(false)
      return <><button type="button" onClick={() => setSet(true)}>The list arrives</button><RemindControls programme={{ ...programme, reminder: set }} lead={5} now={now} /></>
    }
    const p = await draw(<Page />)
    p.button('Remind me').focus()
    await press(p.button('Remind me'))
    expect(document.activeElement).toBe(p.button('Continue'))
    await key(document.activeElement!, 'Escape')
    expect(dialog()).toBeNull()
    // Remind me is back, and off while the reminder is being set.
    expect((p.button('Remind me') as HTMLButtonElement).disabled).toBe(true)
    await reply.go()
    await press(p.button('The list arrives'))
    expect(document.activeElement?.textContent).toMatch(/^Reminder set/)
  })
})
