// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { features, playLog, status } from '../../lib/ai/standIns'
import { ago, answer, coast, converted, historyPage, holdClock, kites, MIN, sam, streamed, viewing } from '../../testing/household'
import { choose, dialog, draw, fakeServer, key, menuItems, openPanel, panel, person, plainHttp, press } from '../../testing/press'
import * as words from '../../lib/oneViewing'
import { Viewing } from './Viewing'

// Its words as they are, with a count kept of how often its list of what happened is made.
vi.mock('../../lib/oneViewing', async (real) => {
  const all = await real<typeof words>()
  return { ...all, happenings: vi.fn(all.happenings) }
})

const movie = { groupId: 9, item: coast, user: sam, durationMs: 118 * MIN, groupCount: 2 }
const sittings = [
  viewing({ ...movie, id: 8, startedAt: ago(330), stoppedAt: ago(276), positionMs: 50 * MIN, playedMs: 50 * MIN, pausedMs: 4 * MIN, mode: 'transcode', detail: streamed() }),
  viewing({ ...movie, id: 9, startedAt: ago(180), stoppedAt: ago(146), positionMs: 84 * MIN, playedMs: 34 * MIN, network: 'remote', device: { id: 22, name: 'Sam’s iPhone', product: 'WatchMyMedia for iOS', version: '3.4.0' }, detail: streamed(undefined, 50 * MIN) }),
]
const lines = (playId: number) => ({ playId, total: 2, waits: [], sends: 'its record', lines: [{ n: 1, at: ago(180), area: 'play', text: `start of ${playId}`, marked: false }, { n: 2, at: ago(146), area: 'play', text: 'stopped', marked: false }] })

let server: ReturnType<typeof fakeServer>
beforeEach(() => {
  holdClock()
  server = fakeServer()
  answer(server, {
    '/api/history/{groupId}': { items: sittings },
    '/api/history': historyPage([viewing({ ...movie, id: 9 }), viewing({ ...movie, id: 3, groupId: 3, groupCount: 1, startedAt: ago(60 * 24 * 20) })]),
    '/api/history/plays/{id}/log': (req: { params: { id: string } }) => lines(Number(req.params.id)),
  })
})
afterEach(() => vi.useRealTimers())

/** An admin on a server with AI on. */
const withAI = () => person(true, { user: { id: 1, name: 'Robin', isAdmin: true, ai: status('server', { features: features({}, true) }) } } as never)
const logs = () => server.sent.filter((s) => s.path.endsWith('/log'))

describe('A viewing', () => {
  it('says how it went, where it was watched and in what sittings', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).toContain('Activity›History›The Glass Coast')
    expect(p.words()).toContain('Sam got to 1 h 24 min of 1 h 58 min in 2 sittings and stopped there. The video was converted: Living Room TV can’t play HEVC video.')
    expect(p.words()).toContain('Watched1 h 24 minof 1 h 58 min')
    expect(p.words()).toContain('Got to1:24:0071% of the movie')
    const table = document.querySelector('table')!
    expect([...table.querySelectorAll('th')].map((h) => h.textContent)).toEqual(['Started', 'Watched', 'Part', 'Paused', 'How it played', 'How it ended'])
    expect(table.querySelectorAll('tbody tr')).toHaveLength(2)
    expect(table.textContent).toContain('0:00 to 50:00')
    expect(table.textContent).toContain('4 min')
    // Nothing here says how its player waited, so nothing says it didn't.
    expect(p.words()).not.toMatch(/waited|Trouble/i)
  })

  it('is a page of the section as its head names it: the household’s to an admin, their own to a member', async () => {
    const start = () => document.querySelector('nav[aria-label="You are here"] a')?.textContent
    await draw(<Viewing groupId={9} />)
    expect(start()).toBe('Activity')
    await draw(<Viewing groupId={9} />, { auth: person(false) })
    expect(start()).toBe('Your activity')
  })

  it('says what a viewing from before is missing, not that nothing happened', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).toContain('This viewing is from before the server kept jumps and waits, so all it knows is where it started and stopped.')
    expect(p.words()).not.toContain('Never')
  })

  describe('where its middle was kept', () => {
    const wait = { playId: 9, kind: 'wait', at: ago(170), positionMs: 60 * MIN, waitedMs: 14_000, afterJumpMs: 300, counted: true }
    const events = [
      { playId: 8, kind: 'switch', at: ago(300), positionMs: 20 * MIN, waitedMs: 2_400 },
      { playId: 9, kind: 'jump', at: ago(170), positionMs: 55 * MIN, toMs: 60 * MIN },
      wait,
    ]
    const kept = { items: [{ ...sittings[0], waits: 0, waitedMs: 0, startupMs: 3_100 }, { ...sittings[1], waits: 1, waitedMs: 14_000, startupMs: 900, trouble: true }], waits: 1, waitedMs: 14_000, startupMs: 4_000, trouble: true, events }

    it('tells how it went in its sentence, its figures, its track, its lines and its sittings', async () => {
      answer(server, { '/api/history/{groupId}': kept })
      const p = await draw(<Viewing groupId={9} />, { auth: person(false) })
      expect(p.words()).toContain('It waited once, for 14 s, right after a jump ahead.')
      expect(p.words()).toContain('Started in3.1 sto the first picture')
      expect(p.words()).toContain('WaitedOnce14 s, right after a jump ahead')
      expect(document.querySelector('[role="img"]')!.getAttribute('aria-label')).toBe('Watched from the start to 55:00, then from 1:00:00 to 1:24:00. One wait at 1:00:00.')
      const lines = [...document.querySelectorAll('ol li')].map((li) => li.textContent)
      expect(lines.map((l) => l!.replace(/^\d+:\d+ [AP]M/, ''))).toEqual([
        'Started from the beginning · the picture came up in 3.1 s',
        'Changed the sound, subtitles or quality · the picture was back in 2.4 s',
        'Stopped at 50:00',
        'Came back at 50:00 · where it stopped',
        'Jumped ahead to 1:00:00',
        'Waited 14 s · right after the jump',
        'Stopped at 1:24:00',
      ])
      const column = [...document.querySelectorAll('thead th')].findIndex((h) => h.textContent === 'Trouble')
      expect([...document.querySelectorAll('tbody tr')].map((r) => r.children[column].textContent)).toEqual(['None', 'Waited 14 s'])
      expect(p.words()).not.toContain('from before the server kept')
    })

    it('says which sitting is from before, and nothing of the viewing’s waits as a whole', async () => {
      answer(server, { '/api/history/{groupId}': { items: [sittings[0], kept.items[1]], events: events.slice(1) } })
      const p = await draw(<Viewing groupId={9} />)
      expect(p.words()).toContain('One of its sittings is from before the server kept jumps and waits')
      expect(p.words()).toContain('Not kept')
      expect(p.words()).toContain('Waited 14 s')
      expect(p.words()).not.toMatch(/It waited|Never/)
    })

    it('lists the first of many, and all of them when asked', async () => {
      const many = Array.from({ length: 20 }, (_, i) => ({ playId: 8, kind: 'jump', at: ago(320 - i), positionMs: i * MIN, toMs: (i + 1) * MIN }))
      answer(server, { '/api/history/{groupId}': { ...kept, events: many } })
      const p = await draw(<Viewing groupId={9} />)
      expect(document.querySelectorAll('ol li')).toHaveLength(12)
      const made = vi.mocked(words.happenings).mock.calls.length
      p.button('Show all 24').focus()
      await press(p.button('Show all 24'))
      expect(document.querySelectorAll('ol li')).toHaveLength(24)
      // Its button is gone, so the first of the rest has focus.
      expect(document.activeElement).toBe(document.querySelectorAll('ol li')[12])
      // The same list, not made again to show more of it.
      expect(vi.mocked(words.happenings).mock.calls).toHaveLength(made)
      expect(p.maybeButton(/^Show all/)).toBeUndefined()
    })

    it('says under its lines when more happened than was kept, and nothing when it is all there', async () => {
      const words = 'Only the first 2 events of a sitting were kept, so the last of its jumps, waits and changes aren’t here.'
      answer(server, { '/api/history/{groupId}': { ...kept, waits: 600, eventsCut: true } })
      const p = await draw(<Viewing groupId={9} />)
      expect(p.words()).toContain('Waited600 times')
      expect(p.words()).toContain(words)
      answer(server, { '/api/history/{groupId}': kept })
      expect((await draw(<Viewing groupId={9} />)).words()).not.toContain('events of')
    })

    it('says each line’s day where the viewing ran past midnight, and only there', async () => {
      const late = { ...sittings[0], startedAt: ago(20 * 60), stoppedAt: ago(17 * 60), waits: 0, waitedMs: 0 }
      const times = async (items: object[]) => {
        answer(server, { '/api/history/{groupId}': { items, waits: 0, waitedMs: 0, events: [{ playId: 8, kind: 'switch', at: ago(19 * 60), positionMs: 20 * MIN }] } })
        await draw(<Viewing groupId={9} />)
        return [...document.querySelectorAll('ol li > span:first-child')].map((s) => s.textContent)
      }
      expect(await times([late])).toEqual(['Yesterday, 10:00 PM', 'Yesterday, 11:00 PM', 'Today, 1:00 AM'])
      expect(await times([{ ...late, stoppedAt: ago(18.5 * 60) }])).toEqual(['10:00 PM', '11:00 PM', '11:30 PM'])
    })

    it('leaves the player’s own count of its waits out of the stream’s numbers, where the page has told of them', async () => {
      const buffered = { ...sittings[1], detail: { ...streamed(), bufferingMs: 9_000 } }
      const told = async (reply: object) => {
        answer(server, { '/api/history/{groupId}': reply })
        const p = await draw(<Viewing groupId={9} />)
        await openPanel(/^Stream details/)
        return p.words()
      }
      const known = await told({ items: [{ ...buffered, waits: 0, waitedMs: 0 }], waits: 0, waitedMs: 0, events: [] })
      expect(known).toContain('Neverfor the picture')
      expect(known).not.toContain('Waiting for the picture')
      // From before the waits were kept it is all there is.
      expect(await told({ items: [buffered] })).toContain('Waiting for the picture9 s')
    })

    it('asks why it stalled only where it did, whatever its player buffered', async () => {
      const asks = async (over: object) => {
        answer(server, { '/api/history/{groupId}': { ...kept, ...over } })
        return !!(await draw(<Viewing groupId={9} />, { auth: withAI() })).maybeButton('Why did it stall?')
      }
      expect(await asks({})).toBe(true)
      expect(await asks({ items: [{ ...sittings[1], waits: 0, waitedMs: 0, detail: { ...streamed(), bufferingMs: 9_000 } }], waits: 0, waitedMs: 0, trouble: undefined, events: [] })).toBe(false)
    })
  })

  it('keeps the numbers and the server’s lines a press away, and asks for lines only then', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).not.toContain('In the file')
    expect(logs()).toEqual([])
    await openPanel(/^Stream details/)
    expect(p.words()).toContain('In the file')
    expect(p.words()).toContain('192.0.2.7')
    await openPanel(/log for this viewing/)
    expect(server.to('GET', '/api/history/plays/9/log')).toHaveLength(1)
    expect(p.words()).toContain('start of 9')
    // The other sitting has lines of its own.
    await press(document.querySelector('[role="group"][aria-label="Sitting"] button')!)
    expect(p.words()).toContain('start of 8')
  })

  it('says near which town it was watched, at its head and in its details, where the server does', async () => {
    answer(server, { '/api/history/{groupId}': { items: sittings.map((s) => ({ ...s, network: 'remote', near: 'Leeds' })) } })
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).toContain('Sam’s iPhone · Away · near Leeds · Today, 12:30 to 3:34 PM')
    await openPanel(/^Stream details/)
    expect(p.words()).toContain('NetworkAway · near Leeds')
  })

  it('tells an admin why a viewing from away has no address, and a member nothing', async () => {
    const through = (network: string) => answer(server, { '/api/history/{groupId}': { items: sittings.map((s) => ({ ...s, network, ip: undefined })) } })
    through('remote')
    const p = await draw(<Viewing groupId={9} />)
    await openPanel(/^Stream details/)
    expect(p.words()).toContain('AddressNot known. It came through a proxy the server couldn’t take an address from. What to do')
    expect(document.querySelector('a[href$="#viewers-addresses-behind-a-proxy"]')?.textContent).toContain('What to do')
    const member = await draw(<Viewing groupId={9} />, { auth: person(false) })
    await openPanel(/^Stream details/)
    expect(member.words()).not.toContain('Address')
    // Only a play from away is short of one for that reason.
    through('local')
    const home = await draw(<Viewing groupId={9} />)
    await openPanel(/^Stream details/)
    expect(home.words()).toContain('AddressNot known')
    expect(home.words()).not.toContain('came through a proxy')
  })

  it('opens an admin its device and its address, and shows a member both as words', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(document.querySelector('header a[href^="/activity/devices/"]')?.getAttribute('href')).toBe('/activity/devices/22')
    expect(p.words()).toContain('SSamSam’s iPhone · Away from home · Today, 12:30 to 3:34 PM')
    // Its other viewing was on another device.
    expect(document.querySelector('aside a[href="/activity/devices/21"]')?.textContent).toBe('Living Room TV')
    await openPanel(/^Stream details/)
    await press(p.button('192.0.2.7'))
    expect(server.to('GET', '/api/activity/addresses/192.0.2.7')).toHaveLength(1)
    // The sentence tells of the sitting that was converted, which was at home.
    expect(dialog()?.textContent).toContain('On your home network')
    await key(document.activeElement!, 'Escape')
    expect(document.activeElement).toBe(p.button('192.0.2.7'))
    const member = await draw(<Viewing groupId={9} />, { auth: person(false) })
    await openPanel(/^Stream details/)
    expect(member.words()).toContain('Address192.0.2.7')
    expect(member.maybeButton('192.0.2.7')).toBeUndefined()
    expect(document.querySelector('a[href^="/activity/devices/"]')).toBeNull()
  })

  it('has a jump in the server’s lines by the word it has for one above them', async () => {
    const told = lines(9)
    answer(server, { '/api/history/plays/{id}/log': { ...told, lines: [{ ...told.lines[0], area: 'seek', text: 'to 1:00:00' }] } })
    await draw(<Viewing groupId={9} />)
    await openPanel(/log for this viewing/)
    expect(document.querySelector('pre')!.textContent).toMatch(/^\S+ jump +to 1:00:00$/)
  })

  it('has a link to itself, from its menu, and says whether it was copied', async () => {
    const browser = plainHttp()
    const p = await draw(<Viewing groupId={9} playId={8} />, { path: '/activity/history/9/8' })
    const copies = async () => {
      await press(p.button('More'))
      await choose('Copy a link to this viewing')
      return document.querySelector('[role="status"]')!.textContent
    }
    expect(await copies()).toBe('Link copied')
    expect(browser.copied).toEqual([`${location.origin}/activity/history/9`])
    browser.allowed = false
    expect(await copies()).toBe('Couldn’t copy the link')
  })

  it('hands focus to the lines once all of them are shown', async () => {
    answer(server, { '/api/history/plays/{id}/log': { ...lines(9), total: 400 } })
    const p = await draw(<Viewing groupId={9} />)
    await openPanel(/log for this viewing/)
    p.button('Show all').focus()
    await press(p.button('Show all'))
    expect(p.maybeButton('Show all')).toBeUndefined()
    expect(document.activeElement).toBe(document.querySelector('pre'))
  })

  it('opens at a sitting’s lines from an address that names it', async () => {
    const p = await draw(<Viewing groupId={9} playId={8} />)
    expect(panel(/log for this viewing/)!.open).toBe(true)
    expect(p.words()).toContain('start of 8')
    expect(server.to('GET', '/api/history/plays/9/log')).toHaveLength(0)
  })

  it('an admin at home can delete it, last in the menu, after a question', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.button('Open the movie').getAttribute('href')).toBe('/movies/51')
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Sam’s activity', 'Every viewing of this movie', 'Copy a link to this viewing', 'Delete this viewing…'])
    await choose('Delete this viewing…')
    expect(dialog()).not.toBeNull()
    expect(server.to('DELETE', '/api/history')).toHaveLength(0)
  })

  it('is told to the person whose viewing it is, without the server’s lines or a way to delete it', async () => {
    const p = await draw(<Viewing groupId={9} />, { auth: person(false) })
    expect(p.words()).toContain('You got to 1 h 24 min of 1 h 58 min in 2 sittings')
    expect(panel(/^Stream details/)).toBeDefined()
    expect(panel(/log for this viewing/)).toBeUndefined()
    expect(p.words()).not.toContain('Ask about this viewing')
    await press(p.button(/^More/))
    expect(menuItems()).toEqual(['Every viewing of this movie', 'Copy a link to this viewing'])
    expect(logs()).toEqual([])
    expect(server.to('GET', '/api/history')[0].query).not.toHaveProperty('user')
  })

  it('tells of one sitting in its sentence and in Stream details, and says which', async () => {
    // Converted in the first sitting, and sent as it is in the second.
    const asIs = { ...converted, mode: 'direct', reasons: [], stream: { ...converted.source, videoDecision: 'copy', audioDecision: 'copy' } }
    answer(server, { '/api/history/{groupId}': { items: [sittings[0], { ...sittings[1], mode: 'direct', detail: streamed(asIs as never, 50 * MIN) }] } })
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).toContain('The video was converted: Living Room TV can’t play HEVC video.')
    expect(panel(/^Stream details/)!.querySelector('summary')!.textContent).toContain('the sitting at 12:30 PM')
    await openPanel(/^Stream details/)
    expect(p.words()).toContain('Encoderh264_videotoolbox')
    // One sitting needs no telling apart.
    answer(server, { '/api/history/{groupId}': { items: [sittings[1]] } })
    await draw(<Viewing groupId={9} />)
    expect(panel(/^Stream details/)!.querySelector('summary')!.textContent).not.toContain('sitting')
  })

  it('names no encoder where only the sound was converted', async () => {
    answer(server, { '/api/history/{groupId}': { items: [{ ...sittings[1], mode: 'audio', detail: streamed({ ...converted, mode: 'audio', encoder: 'copy' }) }] } })
    const p = await draw(<Viewing groupId={9} />)
    await openPanel(/^Stream details/)
    expect(p.words()).toContain('EncoderNot needed')
  })

  it('draws what was jumped over apart from what was watched', async () => {
    answer(server, { '/api/history/{groupId}': { items: [viewing({ ...movie, id: 9, groupCount: 1, positionMs: 100 * MIN, playedMs: 3 * MIN, detail: streamed() })] } })
    const p = await draw(<Viewing groupId={9} />)
    expect(document.querySelector('[role="img"]')!.getAttribute('aria-label')).toBe('Started from the beginning and stopped at 1:40:00, with 3 min watched.')
    expect(p.words()).toContain('Watched in part')
  })

  describe('asking about it, where AI is on', () => {
    it('offers it without reading its lines, and reads them once it is pressed', async () => {
      const p = await draw(<Viewing groupId={9} />, { auth: withAI() })
      expect(p.words()).toContain('Ask about this viewing')
      expect(p.words()).toContain('Asking sends this play’s record, the file’s format, the kind of device and its log lines to Anthropic. It never sends addresses, folder paths or the person’s name.')
      expect(logs()).toEqual([])
      const told = playLog('lines', { playId: 9 })
      answer(server, { '/api/history/plays/{id}/log': told })
      const { explanation } = playLog('explained')
      server.on('POST', '/api/history/plays/{id}/explain', () => ({ status: 200, body: { explanation } }))
      await press(p.button('Why did it play like this?'))
      expect(logs()[0].path).toBe('/api/history/plays/9/log')
      expect(server.to('POST', '/api/history/plays/9/explain')).toHaveLength(1)
      expect(p.words()).toContain(explanation!.summary)
    })

    it('shows an answer already kept, and doesn’t ask for another', async () => {
      const kept = playLog('explained', { playId: 9 })
      answer(server, { '/api/history/plays/{id}/log': kept })
      const p = await draw(<Viewing groupId={9} />, { auth: withAI() })
      await press(p.button('Why did it play like this?'))
      expect(p.words()).toContain(kept.explanation!.summary)
      expect(server.sent.filter((s) => s.method === 'POST')).toEqual([])
    })

    it('sends nothing where no lines were kept, and says so', async () => {
      answer(server, { '/api/history/plays/{id}/log': { ...lines(9), total: 0, lines: [] } })
      const p = await draw(<Viewing groupId={9} />, { auth: withAI() })
      await press(p.button('Why did it play like this?'))
      expect(p.words()).toContain('there is nothing to answer from. Nothing was sent.')
      expect(server.sent.filter((s) => s.method === 'POST')).toEqual([])
    })

    it('asks why it stalled where it is known to have', async () => {
      answer(server, { '/api/history/{groupId}': { items: [{ ...sittings[1], detail: { ...streamed(), bufferingMs: 9_000 } }] } })
      expect((await draw(<Viewing groupId={9} />, { auth: withAI() })).maybeButton('Why did it stall?')).toBeDefined()
    })
  })

  it('leads their other viewings of it with when and how they went, not with its title again', async () => {
    const day = 60 * 24
    const one = viewing({ item: kites(4), id: 9, groupId: 9 })
    answer(server, {
      '/api/history/{groupId}': { items: [one] },
      '/api/history': historyPage([one, viewing({ item: kites(3), id: 3, startedAt: ago(20 * day) })]),
    })
    await draw(<Viewing groupId={9} />)
    const row = document.querySelector('aside li')!
    expect(row.textContent).toMatch(/^Dec 3, 6:00 PMFinished.*S1 E3 · Part 3 · Living Room TV/)
    expect(row.textContent).not.toContain('Paper Kites')
  })

  it('lists their other viewings of it, and not this one', async () => {
    const p = await draw(<Viewing groupId={9} />)
    expect(p.words()).toContain('Sam and this movie')
    expect([...document.querySelectorAll('aside a[href^="/activity/history/"]')].map((a) => a.getAttribute('href'))).toEqual(['/activity/history/3'])
  })

  it('says when it isn’t there', async () => {
    // By the status, whatever the server's words for it are.
    server.on('GET', '/api/history/{groupId}', () => ({ status: 404, body: { title: 'Not Found', status: 404, detail: 'some other words' } }))
    const p = await draw(<Viewing groupId={77} />)
    expect(p.words()).toContain('This viewing isn’t in History. It may have been deleted.')
    expect(p.maybeButton('Try again')).toBeUndefined()
    // An address that names none asks for none.
    server.sent.length = 0
    expect((await draw(<Viewing groupId={undefined} />)).words()).toContain('This viewing isn’t in History.')
    expect(server.sent).toEqual([])
  })
})
