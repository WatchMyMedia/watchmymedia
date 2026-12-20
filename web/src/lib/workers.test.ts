import { environmentManager, focusManager, QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { workersHubLookingQuery, WORKERS_LOOK_EVERY_MS } from '../api/workers'
import { activityCapacity, kindsLine, nowSentence } from './activityWords'
import {
  addStep, APP_ANSWER_MS, appDownload, approvedFor, approvedWords, grantInUseWords, grantKeptWords, grantReturn, grantStandsWords, requestOutcome, grantWords, notApprovedWords, signOutFailedWords, approveStepWords, approveWords, arrived, askedAgo, askedAtWords, askingFrom, askingTitle, capacity, checkDraft, chooseStart,
  codeFieldWords, dockerGpuOf, dockerLine, draftChanged, duplicateWords, joinsWithKey, encoderNameWords, fileRequest, freeKeyName, gpuFault, hubStatus, installWords, joinCode, joinedWords, joinPrintout, joinReadyWords,
  joinStep, keyLine, limitChoices, limitLine, machineActivityLine, MOST_PLAYS, machineKind, makeKeyRefusal, noWorkersYet, placeOf, readyWords, removedWords, removeMachineWords, requestGoneWords,
  nameLikeWords, notSeenSince, renameRefusal, requestRefusalWords, revokeWords, sameResults, seenIn, settingsNote, startDraft, stepsFor, systemWords, turnedAwayWords, typedCode, waitedWords, wrongCodeWords, waitingFor, waitingReasons, workerChecks,
  versionWords, foldStopped, foldedWords, workerLede, workerLine, workerPagePoll, workerPill, workerProblemWords, keptJoin, takePlaysWords, playsForWords, askingSlots, askingSlotWords, holdFor, holdLine, holdsListed, untilWords,
} from './workers'
import { caps, COMMANDS, emptyHub, hub, key, macRequest, macWorker, noGpu, NOW, RELEASE, request, VERSION, worker } from './workersStandIns'
import { APP_RETURN } from './joinCode'

// The content policy the server sends with every page when no sign-in check, Cast or YouTube is on; the server's tests hold it to what it serves.
const [servedPolicy = ''] = Object.values(import.meta.glob<string>('../../../server/internal/api/testdata/csp-default.txt', { query: '?raw', import: 'default', eager: true }))
// The choices of plays at once every app lists, and the most the server takes; the server's tests hold it to what it takes.
const [playsChoices = ''] = Object.values(import.meta.glob<string>('../../../server/internal/workers/testdata/plays-choices.json', { query: '?raw', import: 'default', eager: true }))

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
    // A machine approved and not joined yet is waiting, not a fault.
    const joining = hubStatus(hub({ workers: [worker('node-a'), worker('nas-box', { state: 'not_answering', joined: false, ownKey: true, capabilities: undefined })] }))
    expect(joining.tone).toBe('ok')
    expect(joining.body).toContain('nas-box is approved and hasn’t joined yet.')
    expect(joining.body).not.toContain('answering')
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
    // Approved and never joined is waiting, not a fault.
    expect(workerPill({ state: 'not_answering', ownKey: true })).toEqual({ tone: 'off', label: 'Not joined yet' })
    expect(workerPill({ state: 'not_answering', ownKey: true, capabilities: caps() }).label).toBe('Not answering')
  })

  it('keeps a worker with a key of its own, not seen for over a day, as Not seen since that day', () => {
    const now = NOW.getTime()
    const gone = worker('nas-box', { install: 'deb', ownKey: true, joined: false, state: 'not_answering', lastSeen: '2026-12-09T08:00:00Z' })
    expect(notSeenSince(gone, now)).toBe('9 December')
    expect(workerPill(gone, now)).toEqual({ tone: 'off', label: 'Not seen' })
    expect(workerLine(gone, VERSION, now)).toBe('Not seen since 9 December. If it’s gone for good, remove it, which revokes its key.')
    // Under a day, or on a shared key, it is only not answering.
    expect(notSeenSince({ ...gone, lastSeen: '2026-12-18T08:00:00Z' }, now)).toBe('')
    expect(notSeenSince({ ...gone, ownKey: false }, now)).toBe('')
    expect(notSeenSince({ ...gone, state: 'ready' }, now)).toBe('')
    // Approved and never joined is still waiting.
    expect(notSeenSince({ ...gone, capabilities: undefined }, now)).toBe('')
  })

  it('says when a second machine joined with a worker’s own key', () => {
    expect(duplicateWords(macWorker())).toBeNull()
    const twice = duplicateWords(macWorker({ duplicateFrom: '192.0.2.44' }))
    expect(twice?.title).toBe('Another machine is using Robin’s Mac mini’s key')
    expect(twice?.body).toContain('A second machine, at 192.0.2.44, joined with it and was refused.')
    expect(twice?.body).toContain('remove Robin’s Mac mini')
  })

  it('gives each worker its own line', () => {
    const now = NOW.getTime()
    expect(workerLine(worker('node-a'), VERSION, now)).toBe('Quick Sync · 4K, HEVC, HDR')
    // Its GPU, as this server's row names its own; none for its processor.
    expect(workerLine(macWorker({ system: { os: 'darwin', arch: 'arm64', gpu: 'Apple M4' } }), VERSION, now)).toBe('VideoToolbox on Apple M4 · 4K, HEVC, HDR · the WatchMyMedia app')
    expect(workerLine(noGpu('node-c', { state: 'ready', system: { os: 'linux', arch: 'amd64', gpu: 'Intel N100' } }), VERSION, now)).toBe('Software encoder · 1080p, HDR')
    expect(workerLine(worker('node-a', { state: 'paused', used: 2, system: { os: 'linux', arch: 'amd64', gpu: 'Intel N100' } }), VERSION, now)).toMatch(/^Quick Sync on Intel N100 · 4K, HEVC, HDR · Take new plays is off/)
    expect(workerLine(worker('node-a', { state: 'needs_update', version: '3.2.2' }), VERSION, now)).toBe('It runs 3.2.2 and this server runs 3.3.0. Update it to 3.3.0 and it takes plays again.')
    expect(workerLine(worker('node-a', { state: 'paused', used: 2 }), VERSION, now)).toContain('it finishes its 2 plays')
    expect(workerLine(worker('node-a', { state: 'not_answering', joined: false, lastSeen: '2026-12-18T19:00:00Z' }), VERSION, now)).toContain('If you stopped it yourself, there is nothing to fix.')
    expect(workerLine(worker('nas-box', { state: 'not_answering', joined: false, ownKey: true, capabilities: undefined }), VERSION, now)).toBe('Approved, and it hasn’t joined yet. It joins by itself once it’s running, and tests what it converts with.')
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

  it('offers the plays at once every app offers, from the server’s cases, and says what Automatic is', () => {
    const shared = JSON.parse(playsChoices) as { most: number; cases: { what: string; measured: number; current: number; choices: { value: number; label: string }[] }[] }
    expect(shared.cases.length).toBeGreaterThanOrEqual(5)
    expect(MOST_PLAYS).toBe(shared.most)
    for (const c of shared.cases) {
      const choices = limitChoices({ automatic: c.measured, maxPlays: c.current })
      expect(choices, c.what).toEqual(c.choices)
      // The current setting is always one of them, so the field shows it chosen.
      expect(choices.some((x) => x.value === c.current), c.what).toBe(true)
    }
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

describe('joining by approval', () => {
  it('reads a code from a link or what is typed, and refuses what can’t be one', () => {
    expect(joinCode('7kq2')).toBe('7KQ2')
    expect(joinCode(' 7K-Q2 ')).toBe('7KQ2')
    expect(joinCode('2e99')).toBe('2E99')
    // 0, O, 1 and I are never in a code.
    for (const bad of ['7KQO', '7KQ0', '1KQ2', 'IKQ2', '7KQ', '7KQ22', '', undefined, null]) expect(joinCode(bad)).toBeNull()
  })

  it('asks for the code where each kind of machine shows it', () => {
    expect(codeFieldWords(request())).toEqual({ label: 'Code nas-box shows', hint: 'In the terminal where you ran the command, or in its log. Letters and numbers, no 0, 1, I or O.' })
    expect(codeFieldWords(macRequest())).toEqual({ label: 'Code Robin’s Mac mini shows', hint: 'In the WatchMyMedia app on that Mac. Letters and numbers, no 0, 1, I or O.' })
    expect(codeFieldWords(macRequest({ name: 'Jo’s PC', install: 'windows-service', system: { os: 'windows', arch: 'amd64' } })).hint).toMatch(/^In the WatchMyMedia app on that PC\./)
    expect(codeFieldWords(request({ install: 'docker' })).hint).toBe('In the container’s log: docker logs -f watchmymedia-worker. Letters and numbers, no 0, 1, I or O.')
  })

  it('warns of a machine asking under a worker’s name', () => {
    expect(nameLikeWords('Den PC')).toBe('A worker is already called Den PC. If this is that machine set up again, remove the old one once this one joins; if not, check it’s one you started.')
  })

  it('checks a typed code before anything is sent', () => {
    expect(typedCode(' 7kq-2 ', request())).toEqual({ code: '7KQ2' })
    expect(typedCode('', request())).toEqual({ error: 'Type the code nas-box shows.' })
    expect(typedCode('7KQ', request())).toEqual({ error: 'A code is four characters. Letters and numbers, no 0, 1, I or O.' })
    expect(typedCode('7KQO', request())).toEqual({ error: 'A code is four characters. Letters and numbers, no 0, 1, I or O.' })
    // Only the server knows the machine's code: any code of the right shape is sent.
    expect(typedCode('4f7j', macRequest())).toEqual({ code: '4F7J' })
    expect(wrongCodeWords(request())).toBe('That’s not the code nas-box shows.')
  })

  it('tells each kind of machine apart, by how it was installed and else its system', () => {
    expect(machineKind('macos-app')).toBe('mac')
    expect(machineKind('windows-service')).toBe('pc')
    expect(machineKind('rpm')).toBe('linux')
    expect(machineKind('docker', 'linux')).toBe('docker')
    expect(machineKind('archive', 'darwin')).toBe('mac')
    expect(machineKind('archive', 'plan9')).toBe('other')
    expect(placeOf('windows-app')).toBe('windows')
    expect(placeOf('archive', 'linux')).toBe('linux')
    expect(placeOf(undefined)).toBeUndefined()
  })

  it('says what each machine is in a few words', () => {
    expect(systemWords(request().system, 'deb')).toBe('Linux · Intel N100')
    expect(systemWords(macRequest().system, 'macos-app')).toBe('Mac mini with M4')
    expect(systemWords({ os: 'windows', arch: 'amd64', gpu: 'NVIDIA GeForce RTX 4060' }, 'windows-app')).toBe('Windows · NVIDIA GeForce RTX 4060')
    expect(systemWords({ os: 'linux', arch: 'amd64', gpu: 'NVIDIA GeForce RTX 4060' }, 'docker')).toBe('Docker on Linux · NVIDIA GeForce RTX 4060')
    expect(systemWords({ os: 'linux', arch: 'arm64', model: 'Intel N100', gpu: 'intel n100' }, 'deb')).toBe('Linux · Intel N100')
    expect(systemWords(undefined)).toBe('')
  })

  it('says when it asked: how long ago on the list, the time where it is compared', () => {
    expect(askedAgo('2026-12-18T19:59:30Z', NOW.getTime())).toBe('asked just now')
    expect(askedAgo('2026-12-18T19:58:00Z', NOW.getTime())).toBe('asked 2 minutes ago')
    expect(askedAgo('2026-12-18T19:59:00Z', NOW.getTime())).toBe('asked 1 minute ago')
    expect(askedAtWords('2026-12-18T20:42:00Z', 'en-GB')).toMatch(/^asked at \d{1,2}:42/)
    expect(askedAtWords('not a time')).toBe('')
    expect(askingTitle(1)).toBe('1 machine is asking to help')
    expect(askingTitle(2)).toBe('2 machines are asking to help')
  })

  it('words the approval for the app on the machine, and for a machine started elsewhere', () => {
    const mac = approveWords(macRequest(), 'Lantern House', 'Robin', true)
    expect(mac.title).toBe('Let Robin’s Mac mini convert for Lantern House?')
    expect(mac.fine).toBe('Signed in as Robin, an admin. The Mac gets its own key; your password stays with the server.')
    const pc = approveWords(macRequest({ install: 'windows-app', system: { os: 'windows', arch: 'amd64' } }), undefined, undefined, true)
    expect(pc.title).toBe('Let Robin’s Mac mini convert for this server?')
    expect(pc.fine).toBe('The PC gets its own key; your password stays with the server.')
    const linux = approveWords(request(), 'Lantern House', 'Robin')
    expect(linux.title).toBe('Let nas-box convert for Lantern House?')
    expect(approvedWords(macRequest()).lede).toBe('The Mac moves on by itself. It tests what it converts with, about a minute, then takes plays.')
    // Opened by the app: a browser tab says it can be closed.
    expect(approvedWords(macRequest(), true).lede).toBe('The Mac moves on by itself. It tests what it converts with, about a minute, then takes plays. You can close this tab.')
    expect(approvedWords(request()).title).toBe('nas-box is approved')
    expect(approvedWords(request()).lede).toContain('Its page says how the test went.')
    expect(turnedAwayWords(request()).lede).toBe('It can’t ask again for a day. Nothing was made for it.')
  })

  it('says the app’s words by how a machine was installed, never by its name: “the den” on Linux is called by its name', () => {
    const den = request({ name: 'the den' })
    expect(approveWords(den, 'Lantern House', 'Robin', true).fine).toBe('Signed in as Robin, an admin. the den gets its own key; your password stays with the server.')
    expect(approveWords(den, 'Lantern House', 'Robin').fine).toBe('Signed in as Robin, an admin. the den gets its own key; your password stays with the server.')
    expect(approvedWords(den).lede).toBe('It tests what it converts with, about a minute, then takes plays. Its page says how the test went.')
    expect(codeFieldWords(den).hint).toMatch(/^In the terminal where you ran the command/)
    const joined = worker('the den', { ownKey: true, install: 'deb', joined: true, used: 1 })
    expect(joinReadyWords(joined, hub({ workers: [joined] })).changed).toContain('the den has a key of its own, kept on it. Removing it on its page revokes the key.')
    const removing = removeMachineWords(joined)
    expect(removing.detail).toBe('Its play moves to another machine and it stops at once. To bring it back, start it again and approve it when it asks.')
    expect(removing.stops).toEqual(['the den’s play: it moves to another machine if one can take it, and stops if none can.'])
    expect(removing.back).toBe('To bring it back, start it again and approve it when it asks.')
    // The app's own installs are the Mac and the PC, whatever they are called.
    expect(removeMachineWords(macWorker({ joined: true, used: 0 })).detail).toBe('Nothing is converting on it now, and it stops at once. The Mac says it was removed. To bring it back, set it up there and approve it again.')
  })

  it('hands the machine’s own app a grant to finish with, and finds the worker the request became', () => {
    expect(grantReturn('r2', 'g-1/2+3')).toBe('watchmymedia-worker://approved?request=r2&grant=g-1%2F2%2B3')
    // Firefox opens it in a frame, which the page's content policy has to allow.
    expect(servedPolicy).toContain('default-src')
    const frameSrc = servedPolicy.split(';').map((d) => d.trim().split(/\s+/)).find(([name]) => name === 'frame-src')?.slice(1) ?? []
    for (const url of [grantReturn('r2', 'g'), ...Object.values(APP_RETURN)]) expect(frameSrc).toContain(new URL(url).protocol)
    const mac = macRequest()
    expect(requestOutcome(mac, hub({ workers: [worker('node-a')], requests: [mac] }))).toEqual({ state: 'asking' })
    const joined = macWorker({ approvedAt: '2026-12-18T20:01:00Z', request: mac.id })
    expect(requestOutcome(mac, hub({ workers: [worker('node-a'), joined], requests: [] }))).toEqual({ state: 'approved', worker: joined })
    // Still listed while its worker is being made: asking, not gone.
    expect(requestOutcome(mac, hub({ workers: [worker('node-a'), joined], requests: [mac] }))).toEqual({ state: 'asking' })
    // The server numbered its name, as when another worker has it: still the one, by the request it came from.
    const numbered = macWorker({ name: 'Robin’s Mac mini 2', approvedAt: '2026-12-18T20:01:00Z', request: mac.id })
    expect(requestOutcome(mac, hub({ workers: [macWorker({ approvedAt: '2026-12-01T10:00:00Z' }), numbered], requests: [] }))).toEqual({ state: 'approved', worker: numbered })
    // Without the request's ID, nothing is taken for it: not its name, a numbered look-alike, nor one approved since it asked from its address.
    for (const w of [
      macWorker({ approvedAt: '2026-12-18T20:01:00Z' }),
      macWorker({ name: 'Robin’s Mac mini 2', approvedAt: '2026-12-18T20:01:00Z' }),
      worker('Den PC', { ownKey: true, approvedAt: '2026-12-18T20:01:00Z' }),
      macWorker({ approvedAt: '2026-12-18T20:01:00Z', request: 'r9' }),
    ]) {
      expect(requestOutcome(mac, hub({ workers: [w], requests: [] }))).toEqual({ state: 'gone' })
      expect(approvedFor(mac, [w])).toBeUndefined()
    }
    expect(approvedFor(mac, [macWorker({ approvedAt: '2026-12-01T10:00:00Z' }), joined])).toBe(joined)
    expect(approvedFor(mac, undefined)).toBeUndefined()
    expect(APP_ANSWER_MS).toBe(10_000)
  })

  it('waits for the machine’s own app without blaming the browser or the app', () => {
    const mac = grantWords(macRequest())
    expect(mac.finishing).toEqual({ title: 'Finishing on the Mac', lede: 'The WatchMyMedia app on the Mac finishes approving it. This page says when it has.', wait: 'Waiting for the WatchMyMedia app on the Mac' })
    // Where the person is, it never says.
    expect(mac.silent).toEqual({ title: 'Still waiting for the WatchMyMedia app on the Mac', lede: 'If your browser asked to open WatchMyMedia, allow it. Or type the code the Mac shows to approve it here.' })
    const pc = grantWords(macRequest({ install: 'windows-app', system: { os: 'windows', arch: 'amd64' } }))
    expect(pc.silent).toEqual({ title: 'Still waiting for the WatchMyMedia app on the PC', lede: 'If your browser asked to open WatchMyMedia, allow it. Or type the code the PC shows to approve it here.' })
  })

  it('none to take back while the app may be finishing: may still be approved, the app named by its machine', () => {
    expect(grantInUseWords(macRequest())).toEqual({
      title: 'Robin’s Mac mini may still be approved',
      lede: 'The WatchMyMedia app on the Mac may be finishing it, so it couldn’t be taken back. This page says how it ends.',
    })
    expect(grantInUseWords(macRequest({ install: 'windows-app', system: { os: 'windows', arch: 'amd64' } })).lede).toContain('app on the PC may be finishing')
  })

  it('leaving while a grant is out: says it may still be approved when taking it back failed, then how it stands', () => {
    expect(grantKeptWords(macRequest(), 'The server is busy.')).toEqual({
      title: 'Robin’s Mac mini may still be approved',
      lede: 'Taking back the approval didn’t work: the server is busy. The WatchMyMedia app on the Mac can still finish it within two minutes.',
    })
    expect(grantKeptWords(macRequest({ install: 'windows-app', system: { os: 'windows', arch: 'amd64' } }), 'WatchMyMedia stopped').lede).toContain('didn’t work: WatchMyMedia stopped. The WatchMyMedia app on the PC')
    expect(grantStandsWords(macRequest())).toBe('Robin’s Mac mini is still asking: not approved yet.')
  })

  it('says a failed sign-out, why, and that the sign-in ends by itself', () => {
    expect(signOutFailedWords('Robin', 'The server didn’t answer.')).toEqual({
      title: 'This browser is still signed in as Robin',
      body: 'Signing out didn’t work: the server didn’t answer. This sign-in ends by itself within 10 minutes.',
    })
    expect(signOutFailedWords(undefined, 'I/O error').title).toBe('This browser is still signed in')
    expect(signOutFailedWords(undefined, 'I/O error').body).toContain('didn’t work: I/O error.')
    // Someone who came signed in: their sign-in doesn't end by itself.
    expect(signOutFailedWords('Sam', 'the server didn’t answer', false).body).toBe('Signing out didn’t work: the server didn’t answer.')
  })

  it('never says “this Mac”, as the link may be opened anywhere: names the machine, and on the page its own app opened calls it the Mac', () => {
    expect(approveWords(macRequest(), 'Lantern House', 'Robin', true)).toMatchObject({
      title: 'Let Robin’s Mac mini convert for Lantern House?', fine: 'Signed in as Robin, an admin. The Mac gets its own key; your password stays with the server.', typed: '',
      only: 'Approving here lets in Robin’s Mac mini and no other: the WatchMyMedia app on it finishes the approval.',
    })
    expect(approveWords(macRequest({ install: 'windows-app', system: { os: 'windows', arch: 'amd64' } }), 'Lantern House', 'Robin', true).only).toBe('Approving here lets in Robin’s Mac mini and no other: the WatchMyMedia app on it finishes the approval.')
    expect(approveWords(macRequest(), 'Lantern House', 'Robin')).toMatchObject({
      title: 'Let Robin’s Mac mini convert for Lantern House?', fine: 'Signed in as Robin, an admin. Robin’s Mac mini gets its own key; your password stays with the server.',
      typed: 'Type the code Robin’s Mac mini shows to approve it. A link alone can’t approve a machine.', only: '',
    })
  })

  it('says, once Not now hands back to the app, that the request can still be approved on Transcoding', () => {
    expect(notApprovedWords(macRequest({ name: 'Robin’s Mac mini' }))).toEqual({
      title: 'Robin’s Mac mini wasn’t approved',
      lede: 'Its request stays on the Transcoding page for 10 minutes from when it asked, and can be approved there. If the WatchMyMedia app didn’t come back by itself, switch to it. You can close this tab.',
    })
    expect(notApprovedWords()).toEqual({ title: 'Nothing was approved', lede: 'If the WatchMyMedia app didn’t come back by itself, switch to it. You can close this tab.' })
  })

  it('says why a request can’t be answered', () => {
    expect(requestGoneWords(true).title).toBe('That machine is no longer asking')
    expect(requestGoneWords(false)).toEqual({ title: 'This link names no machine', body: 'The app that opened it names one. The machines asking now are on the Transcoding page.' })
    expect(requestRefusalWords(404, 'not found')).toContain('That request has gone')
    expect(requestRefusalWords(409, 'a worker called nas-box is already listed')).toBe('A worker called nas-box is already listed.')
    expect(requestRefusalWords(500, '')).toBe('Something went wrong, and nothing was changed. Try again.')
  })

  it('keeps today’s steps for a cluster, and gives a machine of its own Approve it in place of Check it', () => {
    expect(stepsFor('kubernetes').map((s) => s.key)).toEqual(['where', 'start', 'check', 'ready'])
    // Compose's containers share a key in their file, as a cluster's pods do.
    expect(stepsFor('compose').map((s) => s.key)).toEqual(['where', 'start', 'check', 'ready'])
    expect(joinsWithKey('compose')).toBe(true)
    expect(joinsWithKey('docker')).toBe(false)
    expect(stepsFor('mac').map((s) => s.label)).toEqual(['Where it runs', 'Start it', 'Approve it', 'Ready'])
    // Approving makes a key, so it is the step that asks for the password away from home.
    expect(stepsFor('linux').find((s) => s.guarded)?.key).toBe('approve')
  })

  it('opens Approve it only once a machine asked, and Ready only once one is approved', () => {
    const none = { chosen: false, asked: false, approved: false }
    expect(joinStep(undefined, none).key).toBe('where')
    expect(joinStep('start', none).key).toBe('where')
    expect(joinStep('start', { ...none, chosen: true }).key).toBe('start')
    expect(joinStep('approve', { ...none, chosen: true }).key).toBe('start')
    expect(joinStep('approve', { chosen: true, asked: true, approved: false }).key).toBe('approve')
    expect(joinStep('ready', { chosen: true, asked: true, approved: false }).key).toBe('approve')
    // Approved on the machine: no request was seen here, and Ready opens.
    expect(joinStep('ready', { chosen: true, asked: false, approved: true }).key).toBe('ready')
    expect(joinStep('where', { chosen: true, asked: true, approved: true }).key).toBe('where')
  })

  it('moves on only for what arrives after the step opened, of the kind chosen', () => {
    const before = hub({ requests: [request()] })
    const seen = seenIn(before)
    expect(arrived('linux', before, seen)).toEqual({})
    const pcAsks = hub({ requests: [request(), macRequest({ id: 'r3', install: 'windows-app', system: { os: 'windows', arch: 'amd64' } })] })
    expect(arrived('linux', pcAsks, seen)).toEqual({})
    expect(arrived('windows', pcAsks, seen).request?.id).toBe('r3')
    // A Mac approved on the Mac joins without a request ever showing here.
    const joined = hub({ requests: [request()], workers: [...before.workers, macWorker()] })
    expect(arrived('mac', joined, seen).worker?.name).toBe('Robin’s Mac mini')
    // Renamed while the step was open: the same machine, not a new one.
    expect(arrived('mac', hub({ workers: [...before.workers, macWorker()] }), seenIn(joined))).toEqual({})
    expect(arrived('mac', hub({ workers: [...before.workers, macWorker({ name: 'Study Mac' })] }), seenIn(joined))).toEqual({})
    // A worker that joined with a cluster's key isn't one approved on its machine.
    expect(arrived('linux', hub({ workers: [...before.workers, worker('node-z', { install: 'deb', system: { os: 'linux', arch: 'amd64' } })] }), seen)).toEqual({})
    expect(askingFrom('linux', [request({ id: 'a', askedAt: '2026-12-18T19:50:00Z' }), request({ id: 'b' })]).map((r) => r.id)).toEqual(['b', 'a'])
  })

  it('offers this server’s own version of the app, or the download page for a build that isn’t a release', () => {
    // A release says it runs v3.3.0, as it is stamped.
    expect(appDownload('mac', VERSION)).toEqual({ href: 'https://github.com/WatchMyMedia/watchmymedia/releases/download/v3.3.0/WatchMyMedia-3.3.0.dmg', release: true })
    expect(appDownload('windows', VERSION)).toEqual({ href: 'https://github.com/WatchMyMedia/watchmymedia/releases/download/v3.3.0/WatchMyMedia-3.3.0-x64-setup.exe', release: true })
    expect(appDownload('mac', '3.3.0').href).toBe(appDownload('mac', VERSION).href)
    // Only one v goes: anything else isn't a release.
    expect(appDownload('mac', 'vv3.3.0')).toEqual({ href: 'https://watchmy.media/download', release: false })
    expect(appDownload('mac', 'dev')).toEqual({ href: 'https://watchmy.media/download', release: false })
    expect(appDownload('mac', 'v3.3.0-12-gabc').release).toBe(false)
    // A pre-release links its own files, named as release.yml attaches them.
    expect(appDownload('mac', 'v3.3.0-beta.1')).toEqual({ href: 'https://github.com/WatchMyMedia/watchmymedia/releases/download/v3.3.0-beta.1/WatchMyMedia-3.3.0-beta.1.dmg', release: true })
    expect(appDownload('windows', 'v3.3.0-rc.2')).toEqual({ href: 'https://github.com/WatchMyMedia/watchmymedia/releases/download/v3.3.0-rc.2/WatchMyMedia-3.3.0-rc.2-x64-setup.exe', release: true })
    expect(appDownload('mac', 'v3.3.0-alpha').release).toBe(true)
    // A build after a pre-release's tag has none.
    expect(appDownload('mac', 'v3.3.0-beta.1-3-gabc1234').release).toBe(false)
    expect(appDownload('mac', 'v3.3.0-preview.1').release).toBe(false)
    expect(versionWords(VERSION)).toBe('3.3.0')
    expect(versionWords('v3.3.0-12-gabc')).toBe('3.3.0-12-gabc')
    expect(versionWords('dev')).toBe('dev')
    expect(versionWords('vintage')).toBe('vintage')
  })

  it('shows the server’s own docker line for the GPU chosen, building none', () => {
    expect(dockerLine(COMMANDS, 'dri')).toBe(COMMANDS.dockerGpu!.intel)
    expect(dockerLine(COMMANDS, 'dri')).toContain(' --device /dev/dri ')
    expect(dockerLine(COMMANDS, 'nvidia')).toBe(COMMANDS.dockerGpu!.nvidia)
    expect(dockerLine(COMMANDS, 'none')).toBe(COMMANDS.docker)
    // A server that sends only the processor's line gives that.
    expect(dockerLine({ docker: COMMANDS.docker }, 'nvidia')).toBe(COMMANDS.docker)
    // The three lines the worker program prints with its name and code, as it words them.
    expect(joinPrintout('Lantern House', 'http://192.0.2.10:27587/')).toEqual([
      'Found Lantern House at 192.0.2.10:27587',
      'Asking to join as <its name>. Code: <four characters>',
      'Approve it on Lantern House, in Settings > Transcoding',
    ])
    // A server that knows no address of its own on the network says only its name.
    expect(joinPrintout('Lantern House', '')[0]).toBe('Found Lantern House')
    expect(waitingFor('mac')).toBe('Waiting for a Mac to ask')
    expect(waitingFor('docker')).toBe('Waiting for a machine to ask')
  })

  it('titles step 3 for one machine or several', () => {
    const live = (r: ReturnType<typeof request>) => ({ request: r })
    expect(approveStepWords([live(request())]).title).toBe('Approve nas-box')
    expect(approveStepWords([live(request()), live(macRequest())]).title).toBe('2 machines asked')
    // One still asking and one that went: the list, counting both.
    expect(approveStepWords([live(request())], 2).title).toBe('2 machines asked')
    expect(approveStepWords([], 1)).toEqual({ title: 'No machine is asking now', lede: 'What became of each is below. A machine that asks again shows here; Back goes to Start it.' })
  })

  it('finishes a machine joined by approval with its own key, and how it updates', () => {
    const w = joinReadyWords(macWorker(), hub({ workers: [worker('node-a', { used: 1 }), worker('node-b'), macWorker()] }))
    expect(w.title).toBe('Robin’s Mac mini is converting for this server')
    expect(w.changed[0]).toBe('This server and its other workers could convert 8 plays at once. Now they convert 15.')
    expect(w.changed[2]).toBe('Robin’s Mac mini has a key of its own, kept on the Mac. Removing it on its page revokes the key.')
    expect(w.next[1]).toBe('It updates itself when this server does.')
    expect(joinReadyWords(worker('nas-box', { install: 'deb', ownKey: true }), hub()).next[1]).toBe('It updates with the system’s other packages.')
  })

  it('says how each kind of install updates and stops', () => {
    expect(installWords('macos-app').installedAs).toBe('The WatchMyMedia app for Mac')
    expect(installWords('windows-service').installedAs).toContain('Windows service')
    // The server's lines, which move it to this server's exact version.
    expect(installWords('deb', COMMANDS.update).update).toEqual({ text: 'It updates with the system’s other packages.', how: 'To move it to this server’s version, on its machine:', command: `sudo apt install watchmymedia-worker=${RELEASE}` })
    expect(installWords('rpm', COMMANDS.update).update.command).toBe(`sudo dnf install watchmymedia-worker-${RELEASE}`)
    expect(installWords('rpm').stop.command).toBe('sudo systemctl stop watchmymedia-worker')
    expect(installWords('deb').update.command).toBeUndefined()
    expect(installWords('docker', COMMANDS.update, 'nvidia').update.command).toBe(COMMANDS.update!.dockerGpu!.nvidia)
    expect(installWords('docker', COMMANDS.update, 'none').update.command).toBe(COMMANDS.update!.docker)
    expect(installWords('docker').update.command).toBeUndefined()
    // By the GPU the worker names, so one that can't open it is given it again; else by its test.
    expect(dockerGpuOf('NVIDIA', 'software')).toBe('nvidia')
    expect(dockerGpuOf('Intel')).toBe('dri')
    expect(dockerGpuOf(undefined, 'qsv')).toBe('dri')
    expect(dockerGpuOf(undefined, 'nvenc')).toBe('nvidia')
    expect(dockerGpuOf(undefined, 'software')).toBe('none')
    expect(installWords('docker').stop.command).toBe('docker stop watchmymedia-worker')
    expect(installWords(undefined).installedAs).toBe('')
    expect(settingsNote('macos-app')).toBe('The same settings as in WatchMyMedia’s Settings on the Mac. Change them here or there. Each saves when you change it.')
    expect(settingsNote('windows-app')).toContain('on the PC')
    expect(settingsNote('deb')).toBe('Each saves when you change it, and reaches the worker within a few seconds.')
  })

  it('says why a rename was refused, and that the name is as it was', () => {
    expect(renameRefusal(409, 'Study Mac', 'conflict')).toBe('Another worker is called Study Mac. Choose another name; this one is as it was.')
    expect(renameRefusal(422, 'x', 'name is too long')).toBe('Name is too long. The name is as it was.')
  })

  it('opens a worker’s page with what it is, when it joined and its version', () => {
    expect(workerLede(macWorker({ firstSeen: '2026-12-18T20:16:00Z' }), VERSION, NOW.getTime())).toBe('The WatchMyMedia app on a Mac · approved on 18 December · version 3.3.0')
    // Who approved it and when, from a server that says.
    expect(workerLede(macWorker({ firstSeen: '2026-12-17T09:00:00Z', approvedBy: 'Robin', approvedAt: '2026-12-18T20:16:00Z' }), VERSION, NOW.getTime())).toBe('The WatchMyMedia app on a Mac · approved by Robin on 18 December · version 3.3.0')
    expect(workerLede({ ...worker('node-a'), keyName: 'Cluster' }, VERSION, NOW.getTime())).toMatch(/^Worker · joined .* with the key Cluster · version /)
    // One that isn't answering isn't marked as behind, so the versions decide.
    expect(workerLede(macWorker({ state: 'not_answering', version: 'v3.2.0' }), VERSION, NOW.getTime())).toMatch(/version 3\.2\.0, and this server runs 3\.3\.0$/)
    expect(workerLede(macWorker({ version: RELEASE }), VERSION, NOW.getTime())).toMatch(/· version 3\.3\.0$/)
    expect(workerLede({ ...worker('node-a'), version: RELEASE }, VERSION, NOW.getTime())).toMatch(/version 3\.3\.0, the same as this server$/)
  })

  it('says removing a machine revokes its own key, and how to bring it back', () => {
    const w = removeMachineWords(macWorker({ used: 2 }))
    expect(w.detail).toBe('Its 2 plays move to another machine and it stops at once. The Mac says it was removed. To bring it back, set it up there and approve it again.')
    expect(w.lede).toBe('Its key is revoked at once, so it stops converting for this server.')
    const idle = removeMachineWords(worker('nas-box', { install: 'deb', ownKey: true, joined: false, state: 'not_answering' }))
    expect(idle.detail).toBe('Nothing is converting on it now. To bring it back, start it again and approve it when it asks.')
    // How to bring it back is said on its own, not filed under what stays.
    expect(w.stays).toEqual(['The other workers.'])
    expect(w.back).toBe('To bring it back, set it up on the Mac and approve it again.')
  })

  it('says on Transcoding what a removal did', () => {
    expect(removedWords(macWorker())).toEqual({ title: 'Robin’s Mac mini was removed', body: 'Its key is revoked, so it no longer converts for this server. To bring it back, set it up on the Mac and approve it again.' })
    expect(removedWords({ ...worker('node-a'), keyName: 'Cluster' })).toEqual({ title: 'node-a was removed', body: 'It left this list. If it starts again with the key Cluster, it joins again as new.' })
  })
})

describe('machines that asked, each kept in its place', () => {
  const at = new Date('2026-12-18T20:05:00')
  const hold = { id: 'r1', name: 'nas-box', machine: { os: 'linux', arch: 'amd64', model: 'Intel N100' }, address: '192.0.2.31', until: '2026-12-19T19:58:00' }

  it('keeps every machine seen in its place: asking, answered here, answered elsewhere, or gone', () => {
    const seen = [request(), macRequest(), request({ id: 'r3', name: 'garage-box', address: '192.0.2.40' }), request({ id: 'r4', name: 'den-box' })]
    const slots = askingSlots(seen, [seen[1]], { r1: { kind: 'turned-away' } }, {
      turnedAway: [hold],
      workers: [worker('garage-box 2', { ownKey: true, approvedBy: 'Sam', approvedAt: '2026-12-18T20:01:00Z', request: 'r3' }), worker('den-box', { ownKey: true, approvedAt: '2026-12-18T20:01:00Z' })],
    }, [], at.getTime())
    expect(slots.map((x) => x.state)).toEqual(['turned-away', 'asking', 'approved', 'gone'])
    expect(slots[0]).toMatchObject({ hold, here: true })
    // Named as the server numbered it, by the request it came from.
    expect(slots[2]).toMatchObject({ worker: 'garage-box 2', by: 'Sam', here: false })
    // A worker of its name that the server doesn't say came from it isn't it.
    expect(slots[3].state).toBe('gone')
    expect(askingSlots([request()], [], { r1: { kind: 'let-ask' } }, { turnedAway: [hold] }, [], at.getTime())[0].state).toBe('let-ask')
    expect(askingSlots([request()], [], { r1: { kind: 'approved', worker: 'nas-box 2' } })[0]).toMatchObject({ state: 'approved', worker: 'nas-box 2', here: true })
  })

  it('a hold listed this visit that is gone since, or whose time is up, was lifted: the machine can ask again', () => {
    const here = { r1: { kind: 'turned-away' } } as const
    // Turned away here, before the hub lists its hold: still turned away.
    expect(askingSlots([request()], [], here, { turnedAway: [] }, [], at.getTime())[0]).toMatchObject({ state: 'turned-away', here: true })
    // Listed, then lifted by another admin.
    expect(askingSlots([request()], [], here, { turnedAway: [] }, ['r1'], at.getTime())[0].state).toBe('let-ask')
    // Still listed, but its time is up.
    expect(askingSlots([request()], [], here, { turnedAway: [hold] }, ['r1'], Date.parse(hold.until) + 1)[0].state).toBe('let-ask')
    // Turned away elsewhere, then lifted.
    expect(askingSlots([request()], [], {}, { turnedAway: [hold] }, ['r1'], at.getTime())[0].state).toBe('turned-away')
    expect(askingSlots([request()], [], {}, { turnedAway: [] }, ['r1'], at.getTime())[0].state).toBe('let-ask')
  })

  it('keeps the newest five lines of machines that stopped asking, and folds the older ones into one where they were', () => {
    const gone = Array.from({ length: 8 }, (_, i) => ({ request: request({ id: `g${i}`, name: `box-${i}` }), state: 'gone' as const }))
    const kept = { request: request({ id: 'a1' }), state: 'approved' as const, worker: 'nas-box', here: true }
    const asking = { request: request({ id: 'q1' }), state: 'asking' as const }
    const out = foldStopped([gone[0], kept, ...gone.slice(1), asking])
    expect(out.map((x) => (x.state === 'folded' ? `folded ${x.count}` : x.request.id))).toEqual(['folded 3', 'a1', 'g3', 'g4', 'g5', 'g6', 'g7', 'q1'])
    expect(foldStopped(gone.slice(0, 5))).toHaveLength(5)
    expect(foldedWords(12)).toBe('12 more machines stopped asking.')
    expect(foldedWords(1)).toBe('1 more machine stopped asking.')
  })

  it('finds a hold by its request’s id', () => {
    expect(holdFor(request(), [hold])).toBe(hold)
    // Another request from the same machine and address left no hold of its own.
    expect(holdFor(request({ id: 'r9' }), [hold])).toBeUndefined()
  })

  it('says what became of each, with the address held and until when', () => {
    const r = request()
    expect(askingSlotWords({ request: r, state: 'turned-away', hold, here: true }, at, 'en-GB')).toEqual({
      tone: 'info', title: 'nas-box was turned away', body: 'Nothing was made for it. No machine at 192.0.2.31 can ask to help until tomorrow at 19:58.',
    })
    expect(askingSlotWords({ request: r, state: 'turned-away', here: true }, at).body).toBe('Nothing was made for it. No machine at 192.0.2.31 can ask to help for a day.')
    expect(askingSlotWords({ request: r, state: 'let-ask' }, at)).toEqual({
      tone: 'info', title: 'nas-box can ask again', body: 'Machines at 192.0.2.31 can ask to help again. If it doesn’t ask by itself, start it again.',
    })
    expect(askingSlotWords({ request: r, state: 'approved', worker: 'nas-box', here: true }, at).title).toBe('nas-box is approved')
    expect(askingSlotWords({ request: r, state: 'approved', worker: 'nas-box', by: 'Sam', here: false }, at).title).toBe('nas-box was approved by Sam')
    expect(askingSlotWords({ request: r, state: 'approved', worker: 'nas-box', here: false }, at).title).toBe('nas-box was approved')
    expect(askingSlotWords({ request: r, state: 'gone' }, at)).toEqual({
      tone: 'info', title: 'nas-box stopped asking', body: 'Its request ran out after 10 minutes, or someone else answered it. If the machine still shows a code, it has asked again.',
    })
  })

  it('says until when a hold lasts, by the day', () => {
    expect(untilWords('2026-12-18T23:15:00', at, 'en-GB')).toBe('until 23:15')
    expect(untilWords('2026-12-19T19:58:00', at, 'en-GB')).toBe('until tomorrow at 19:58')
    expect(untilWords('2026-12-21T08:00:00', at, 'en-GB')).toBe('until 21 December at 8:00')
    expect(untilWords('not a time', at)).toBe('for a day')
  })

  it('lists the holds that last and weren’t said in a line already', () => {
    const other = { ...hold, id: 'h2', name: 'garage-box', address: '192.0.2.40' }
    const over = { ...hold, id: 'h3', until: '2026-12-18T19:00:00' }
    const slots = askingSlots([request()], [], { r1: { kind: 'turned-away' } }, { turnedAway: [hold] }, [], at.getTime())
    expect(holdsListed([hold, other, over], slots, at.getTime())).toEqual([other])
    expect(holdLine(other, at, 'en-GB')).toEqual({ what: 'Linux · Intel N100', until: 'Can’t ask until tomorrow at 19:58' })
  })
})

describe('what Add a worker keeps for a reload', () => {
  it('keeps where it runs and what it saw, and starts afresh from anything else', () => {
    const k = { place: 'linux', seen: { requests: ['r1'], keys: [9] }, approved: null, dockerGpu: 'nvidia' }
    expect(keptJoin(JSON.stringify(k))).toEqual(k)
    expect(keptJoin(null)).toBeNull()
    expect(keptJoin('not json')).toBeNull()
    expect(keptJoin(JSON.stringify({ place: 'moon', seen: { requests: [1], keys: ['x'] }, approved: 3, dockerGpu: 'tpu' }))).toEqual({ place: null, seen: null, approved: null, dockerGpu: 'dri' })
    // A key is never among what is kept.
    expect(keptJoin(JSON.stringify({ ...k, key: 'wmw_x' }))).not.toHaveProperty('key')
  })
})

describe('the app’s worker page, as its own Settings says it', () => {
  it('says Take new plays briefly for the app, and fully for a service', () => {
    expect(takePlaysWords('macos-app')).toBe('Turn off to pause it. Plays already there finish first.')
    expect(takePlaysWords('deb')).toMatch(/^Turn this off before you shut the machine down\./)
  })

  it('says whom it converts for in one line', () => {
    const p = (user: string, device: string) => ({ user: { name: user }, device: { name: device } })
    expect(playsForWords([])).toBeNull()
    expect(playsForWords([p('Sam', 'the living room TV')])).toEqual({ title: '1 play', detail: 'For Sam on the living room TV.' })
    expect(playsForWords([p('Sam', 'the living room TV'), p('Jo', 'an iPad')])).toEqual({ title: '2 plays', detail: 'For Sam on the living room TV, and Jo on an iPad.' })
    expect(playsForWords([p('Sam', 'TV'), p('Jo', 'iPad'), p('Kit', '')])!.detail).toBe('For Sam on TV, Jo on iPad, and Kit on a device.')
  })

  it('names the app’s own test for its automatic limit', () => {
    expect(limitLine({ automatic: 7, maxPlays: 0, install: 'macos-app' })).toBe('Automatic: 7, from its own test.')
    expect(limitLine({ automatic: 3, maxPlays: 0, install: 'deb' })).toBe('Automatic: 3, from its speed test.')
  })
})
