import { environmentManager, focusManager, QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { workersHubLookingQuery, WORKERS_LOOK_EVERY_MS } from '../api/workers'
import { activityCapacity, kindsLine, nowSentence } from './activityWords'
import {
  addStep, capacity, checkDraft, chooseStart, draftChanged, encoderNameWords, fileRequest, freeKeyName, gpuFault, hubStatus, joinedWords, keyLine, limitChoices, limitLine,
  machineActivityLine, makeKeyRefusal, noWorkersYet, readyWords, revokeWords, sameResults, startDraft, waitedWords, waitingReasons, workerChecks, workerLine, workerPagePoll,
  workerPill, workerProblemWords,
} from './workers'
import { caps, emptyHub, hub, key, noGpu, NOW, VERSION, worker } from './workersStandIns'

describe('the machines', () => {
  it('counts only machines that take plays, and every play converting', () => {
    const h = hub({ workers: [worker('node-a', { used: 2 }), worker('node-b', { state: 'paused', paused: true, used: 1 }), noGpu('node-c')] })
    expect(capacity(h)).toEqual({ limit: 2 + 3, used: 1 + 2 + 1, readyWorkers: 1 })
    expect(capacity({ ...h, server: { ...h.server, converts: false } }).limit).toBe(3)
  })

  it('has no workers yet until a worker is listed or a key is live', () => {
    expect(noWorkersYet(emptyHub())).toBe(true)
    expect(noWorkersYet(hub({ workers: [], keys: [key({ revoked: '2026-12-13T00:00:00Z' })] }))).toBe(true)
    expect(noWorkersYet(hub({ workers: [] }))).toBe(false)
  })

  it('says how things stand, and names the workers that take nothing', () => {
    const s = hubStatus(hub({ workers: [worker('node-a', { used: 1 }), worker('node-b', { state: 'paused', paused: true }), noGpu('node-c')] }))
    expect(s.tone).toBe('warn')
    expect(s.title).toBe('This server and 1 worker can convert 5 plays at once')
    expect(s.body).toBe('2 are converting now. node-b is paused and takes none. node-c can’t use its GPU yet.')
    expect(hubStatus(hub()).tone).toBe('ok')
  })

  it('with nothing able to convert, says what still works and offers the fix', () => {
    const h = hub({ placement: 'workers_only', server: { ...hub().server, converts: false, used: 0 }, workers: [worker('node-a', { state: 'not_answering', joined: false })] })
    const s = hubStatus(h)
    expect(s).toMatchObject({ tone: 'err', title: 'No machine can convert video right now', fix: 'Let this server convert too' })
    expect(s.body).toContain('Plays that don’t need it still work.')
    const set = hubStatus({ ...h, placementFromConfig: true })
    expect(set.fix).toBeUndefined()
    expect(set.body).toContain('configuration sets it to Workers only')
  })

  it('draws each state as a pill', () => {
    expect(workerPill({ state: 'ready' })).toEqual({ tone: 'ok', label: 'Ready' })
    expect(workerPill({ state: 'testing' })).toMatchObject({ label: 'Testing', busy: true })
    expect(workerPill({ state: 'no_gpu' }).label).toBe('Not used yet')
    expect(workerPill({ state: 'paused', safeToStop: false }).label).toBe('Paused')
    expect(workerPill({ state: 'paused', safeToStop: true }).label).toBe('Paused · safe to stop')
    expect(workerPill({ state: 'draining', safeToStop: true })).toEqual({ tone: 'ok', label: 'Safe to stop' })
    expect(workerPill({ state: 'not_answering' }).tone).toBe('warn')
  })

  it('gives each worker its own line', () => {
    const now = NOW.getTime()
    expect(workerLine(worker('node-a'), VERSION, now)).toBe('Quick Sync · 4K, HEVC, HDR')
    expect(workerLine(worker('node-a', { state: 'needs_update', version: '3.2.2' }), VERSION, now)).toBe('It runs 3.2.2 and this server runs 3.3.0. Update it to 3.3.0 and it takes plays again.')
    expect(workerLine(worker('node-a', { state: 'paused', used: 2 }), VERSION, now)).toContain('it finishes its 2 plays')
    expect(workerLine(worker('node-a', { state: 'not_answering', joined: false, lastSeen: '2026-12-18T19:00:00Z' }), VERSION, now)).toContain('If you stopped it yourself, there is nothing to fix.')
  })

  it('reads the failed hardware step, not the software one', () => {
    expect(gpuFault(noGpu('node-c'))).toBe('no render node in /dev/dri')
    expect(gpuFault(worker('node-a', { diagnostics: [{ encoder: 'qsv', stage: 'selection', ok: false, detail: 'requested backend is unavailable.' }] }))).toBe('requested backend is unavailable')
    expect(gpuFault(worker('node-a', { diagnostics: [{ encoder: 'libx264', stage: 'fixture', ok: false, detail: 'missing' }] }))).toBeUndefined()
  })

  it('reads a worker again on its page only while something is about to change', () => {
    expect(workerPagePoll(worker('node-a'))).toBe(false)
    expect(workerPagePoll(worker('node-a', { state: 'testing' }))).toBe(5000)
    expect(workerPagePoll(worker('node-a', { state: 'paused', used: 1, safeToStop: false }))).toBe(5000)
    expect(workerPagePoll(worker('node-a', { state: 'paused', safeToStop: true }))).toBe(false)
    expect(workerPagePoll(worker('node-a', { state: 'testing', joined: false }))).toBe(false)
  })

  it('offers limits past what it does now, and says what Automatic is', () => {
    expect(limitChoices({ automatic: 3, maxPlays: 0 })).toEqual([1, 2, 3, 4, 5, 6])
    expect(limitLine({ automatic: 3, maxPlays: 0 })).toBe('Automatic: 3, from its speed test.')
    expect(limitLine({ automatic: 3, maxPlays: 2 })).toBe('Set to 2. Automatic would be 3, from its speed test.')
  })
})

describe('keys', () => {
  it('says when a key was made and who joined with it', () => {
    expect(keyLine(key(), NOW)).toBe('Made 12 December · 2 workers joined with it')
    expect(keyLine(key({ configured: true, workers: 0 }), NOW)).toBe('Set in the server’s configuration · no worker has joined with it yet')
  })

  it('revoking says what stops, what changes and what stays, with the real counts', () => {
    const w = revokeWords(key({ plays: 1, limit: 6 }), hub())
    expect(w.title).toBe('Revoke the key Cluster?')
    expect(w.stops).toEqual(['node-a and node-b stop converting for this server. 1 play is converting on them now. Each moves to another machine if one can take it, and stops if none can.'])
    expect(w.changes).toEqual(['This server and its workers convert 8 plays at once. This server alone converts 2.'])
    expect(w.stays).toContain('Everything else on the Transcoding page.')
  })

  it('revoking the only way to convert says plays are turned away', () => {
    const h = hub({ server: { ...hub().server, converts: false } })
    expect(revokeWords(key(), h).changes[0]).toContain('Without them nothing converts video')
    expect(revokeWords(key({ joined: 0, plays: 0, limit: 0 }), hub({ workers: [] })).stops[0]).toBe('No machine is joined with it now, so nothing stops converting.')
  })

  it('names each problem the server returns, with the fix', () => {
    expect(workerProblemWords('worker-joined', 'node-a')).toContain('node-a is running, so it would join again with its key. Stop it first')
    expect(workerProblemWords('worker-key-configured')).toContain('WATCHMYMEDIA_WORKERS_KEY')
    expect(workerProblemWords('placement-configured')).toContain('workers.placement')
    expect(workerProblemWords('worker-address')).toContain('this server’s own addresses')
    expect(workerProblemWords('not-a-worker-problem')).toBeUndefined()
  })
})

describe('Add a worker', () => {
  it('opens no step past the first before the key is made, and Ready only once a worker is ready', () => {
    expect(addStep(undefined, false, 0).key).toBe('where')
    expect(addStep('start', false, 0).key).toBe('where')
    expect(addStep('ready', false, 0).key).toBe('where')
    expect(addStep('start', true, 0).key).toBe('start')
    expect(addStep('check', true, 0).key).toBe('check')
    expect(addStep('ready', true, 0).key).toBe('check')
    expect(addStep('ready', true, 1).key).toBe('ready')
  })

  it('starts a draft from the hub, naming the key so no other key has the name', () => {
    const d = startDraft(hub())
    expect(d).toMatchObject({ start: 'kubernetes', gpu: 'intel', server: 'http://192.0.2.10:27587', name: 'Cluster 2', named: false })
    expect(freeKeyName('Docker', [{ name: 'docker' }, { name: 'Docker 2' }])).toBe('Docker 3')
    expect(chooseStart(d, 'linux', []).name).toBe('Linux')
    expect(chooseStart({ ...d, name: 'Basement', named: true }, 'linux', []).name).toBe('Basement')
  })

  it('asks before leaving only once the draft changed', () => {
    const d = startDraft(hub())
    expect(draftChanged(d, d)).toBe(false)
    expect(draftChanged({ ...d, gpu: 'amd' }, d)).toBe(true)
    expect(draftChanged({ ...d, server: ' http://192.0.2.10:27587 ' }, d)).toBe(false)
    expect(draftChanged({ ...d, paths: { '/media/films': '/mnt/films' } }, d)).toBe(true)
  })

  it('checks the address and the name before asking the server', () => {
    const d = startDraft(hub())
    expect(checkDraft(d)).toEqual({})
    expect(checkDraft({ ...d, server: '' }).server).toContain('Give the address')
    expect(checkDraft({ ...d, server: '192.0.2.10:27587' }).server).toContain('http:// or https://')
    expect(checkDraft({ ...d, name: ' ' }).name).toContain('Give the key a name')
    expect(checkDraft({ ...d, name: 'x'.repeat(65) }).name).toBe('Keep the name to 64 characters or fewer.')
  })

  it('writes the request for how it starts, with paths only where the worker has a folder elsewhere', () => {
    const d = { ...startDraft(hub()), library: true, paths: { '/media/films': '/mnt/films', '/media/shows': '' } }
    expect(fileRequest(d, ['/media/films', '/media/shows'])).toEqual({ how: 'kubernetes', gpu: 'intel', server: 'http://192.0.2.10:27587', library: true, paths: [{ server: '/media/films', worker: '/mnt/films' }] })
    expect(fileRequest({ ...d, dri: true }, []).how).toBe('kubernetes-dri')
    expect(fileRequest({ ...d, dri: true, gpu: 'nvidia' }, []).how).toBe('kubernetes')
    expect(fileRequest({ ...d, start: 'docker', compose: true }, []).how).toBe('compose')
    expect(fileRequest({ ...d, start: 'linux' }, []).how).toBe('linux')
  })

  it('puts each refusal beside the field it is about', () => {
    expect(makeKeyRefusal('worker-address', '203.0.113.5 isn’t on your network.')).toEqual({ field: 'server', text: '203.0.113.5 isn’t on your network.' })
    expect(makeKeyRefusal('worker-address', '').text).toContain('a worker on the internet or a tailnet can’t join')
    expect(makeKeyRefusal(undefined, "a key's name is 1 to 64 characters").field).toBe('name')
    expect(makeKeyRefusal(undefined, 'something else').field).toBeNull()
  })

  it('after two minutes names the usual reasons with the command that shows each', () => {
    expect(waitedWords(30_000)).toBe('Under a minute so far.')
    expect(waitedWords(130_000)).toBe('2 minutes so far.')
    const kube = waitingReasons('kubernetes', 'http://192.0.2.10:27587')
    expect(kube.map((r) => r.command)).toEqual(['kubectl get pods -l app=watchmymedia-worker', 'kubectl logs ds/watchmymedia-worker', undefined])
    expect(waitingReasons('linux', 'x')[0].command).toBe('systemctl status watchmymedia-worker')
    expect(waitingReasons('docker', 'x')[1].command).toBe('docker logs watchmymedia-worker')
  })

  it('checks each worker: joined, its GPU and its speed', () => {
    const ok = workerChecks(worker('node-a'), 'Cluster', VERSION)
    expect(ok.map((c) => [c.state, c.title])).toEqual([['ok', 'Joined with the key Cluster'], ['ok', 'GPU works, through Quick Sync'], ['ok', 'Fast enough for 3 plays at once']])
    expect(ok[2].text).toBe('Its 4K test ran at 62 frames a second, about 2.6 times the speed a film plays.')
    expect(workerChecks(noGpu('node-c'), 'Cluster', VERSION).map((c) => c.state)).toEqual(['ok', 'warn', 'wait'])
    expect(workerChecks(noGpu('node-c', { state: 'ready', allowSoftware: true }), 'Cluster', VERSION)[1].title).toBe('Converts on its processor')
    expect(workerChecks(worker('node-d', { state: 'testing' }), 'Cluster', VERSION)[1].state).toBe('run')
    expect(workerChecks(worker('node-e', { state: 'needs_update', version: '3.2.2' }), 'Cluster', VERSION)[0]).toMatchObject({ state: 'warn' })
  })

  it('folds a worker whose results are the first one’s', () => {
    expect(sameResults(worker('node-a'), worker('node-b'))).toBe(true)
    expect(sameResults(worker('node-a'), worker('node-b', { capabilities: caps({ encoder: 'h264_vaapi' }) }))).toBe(false)
  })

  it('says how many joined and how they stand', () => {
    expect(joinedWords([worker('a'), worker('b'), noGpu('c')])).toEqual({ title: '3 workers joined', lede: 'Each one tests itself before it takes a play: its GPU and how fast it converts. Two are ready and one needs a fix.' })
    expect(joinedWords([worker('a')]).lede).toContain('It is ready.')
  })

  it('finishes with what changed and what happens next', () => {
    const w = readyWords({ ready: ['node-a', 'node-b'], waiting: [noGpu('node-c')], hub: hub(), keyName: 'Cluster', how: 'kubernetes', library: false })
    expect(w.title).toBe('node-a and node-b are converting for this server')
    expect(w.lede).toContain('node-c joined too, and waits until its GPU can be used.')
    expect(w.changed[0]).toBe('This server could convert 2 plays at once. With its workers it converts 8.')
    const more = readyWords({ ready: ['node-b'], waiting: [], hub: hub(), keyName: 'Cluster 2', how: 'linux', library: true })
    expect(more.changed[0]).toBe('This server and its other workers could convert 5 plays at once. Now they convert 8.')
    expect(w.next.find((n) => n.worker === 'node-c')?.text).toBe('To use node-c, fix its GPU and press Test again on its page.')
  })
})

describe('the check step’s poll', () => {
  // Tests run where the query library schedules no timers; here it is told it runs in a browser.
  beforeEach(() => {
    vi.useFakeTimers()
    environmentManager.setIsServer(() => false)
  })
  afterEach(() => {
    environmentManager.setIsServer(() => typeof window === 'undefined')
    focusManager.setFocused(undefined)
    vi.useRealTimers()
  })

  it('asks every few seconds while the step is on screen, and stops when it is left', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const asked = vi.fn(async () => hub())
    const observer = new QueryObserver(qc, { ...workersHubLookingQuery, queryFn: asked })
    // Drawing the step subscribes, as mounting it does.
    const leave = observer.subscribe(() => {})
    await vi.advanceTimersByTimeAsync(0)
    expect(asked).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(WORKERS_LOOK_EVERY_MS * 3)
    expect(asked).toHaveBeenCalledTimes(4)
    // Leaving the step unsubscribes: nothing more is asked.
    leave()
    await vi.advanceTimersByTimeAsync(WORKERS_LOOK_EVERY_MS * 5)
    expect(asked).toHaveBeenCalledTimes(4)
  })

  it('asks nothing while the tab is in the background', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const asked = vi.fn(async () => hub())
    const leave = new QueryObserver(qc, { ...workersHubLookingQuery, queryFn: asked }).subscribe(() => {})
    await vi.advanceTimersByTimeAsync(0)
    focusManager.setFocused(false)
    await vi.advanceTimersByTimeAsync(WORKERS_LOOK_EVERY_MS * 4)
    expect(asked).toHaveBeenCalledTimes(1)
    leave()
  })
})

describe('Activity with workers', () => {
  const t = { sessions: 1, max: 2, encoder: 'libx264', serverTakesPlays: true, workers: [{ name: 'node-a', state: 'ready' as const, encoder: 'h264_qsv', hwaccel: 'qsv', limit: 3, used: 2 }, { name: 'node-b', state: 'paused' as const, encoder: 'h264_qsv', hwaccel: 'qsv', limit: 3, used: 1 }] }

  it('counts each machine’s share, leaving out a paused worker’s', () => {
    expect(activityCapacity(t)).toEqual({ used: 4, limit: 5 })
    expect(activityCapacity({ ...t, serverTakesPlays: false })).toEqual({ used: 4, limit: 3 })
  })

  it('says the server and its workers are keeping up, and which conversions are on workers', () => {
    const play = (id: number) => ({ user: { id, name: `Viewer ${id}` }, state: 'playing', stream: { mode: 'transcode' }, transcode: { speed: 2.4 } })
    const plays = [play(1), play(2)] as never
    expect(nowSentence({ plays, live: [], transcoder: t }).headline).toContain('The server and its workers are keeping up.')
    expect(nowSentence({ plays, live: [], transcoder: { ...t, sessions: 2 } }).headline).toContain('Every machine’s converting share is in use.')
    expect(kindsLine(['video', 'video', 'original'], 2)).toBe('1 playing the original · 2 being converted, all on workers')
    expect(kindsLine(['video', 'video'], 1)).toBe('2 being converted, 1 on workers')
  })

  it('gives each machine its line', () => {
    expect(machineActivityLine({ state: 'ready', encoder: 'h264_qsv', hwaccel: 'qsv' }, ['Harbor Nine', 'The Long Orbit'])).toBe('Quick Sync · Harbor Nine, The Long Orbit')
    expect(machineActivityLine({ state: 'paused', encoder: 'h264_qsv' }, [])).toBe('Takes no plays until you turn it back on')
    expect(machineActivityLine({ state: 'no_gpu', encoder: 'libx264' }, [])).toBe('Takes no plays until its GPU can be used')
    expect(encoderNameWords('h264_videotoolbox')).toBe('VideoToolbox')
    expect(encoderNameWords('libx264')).toBe('Software encoder')
  })
})
