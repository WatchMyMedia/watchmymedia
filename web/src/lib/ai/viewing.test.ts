import { describe, expect, it } from 'vitest'
import { askCount, askRowWords, noneWords, offersAsk, unclearWords, withoutPart } from './ask'
import { appliedBar, beforeBar, changeWas, changeWhat, changeWhen, changeWho, checksBar, marksWords, noMatchLine, nothingToFind, proposalsBar, runLine, runningBar, targetNote, todayNote, undoneLine, undoneWords, verdictChips } from './matching'
import { explainedMadeBy, explainOffer, linesNote, logLine, playSpan, playTitle, stallBadge, stoppedWords, waitsWords } from './playLog'
import { lastWatchedLine, makingLine, recapFailed, recapMadeBy, recapStandsOut, upToCode, upToWords } from './recap'
import { askingLine, castLine, leadSentence, lessToGoOn, limitWords, madeFromWords, otherQuestions, personHow, sceneFailed, sceneHeading } from './scene'
import { askAnswer, changes, checks, estimate, matchRun, NOW, playLog, recap, sceneAnswer, status, tonightRow } from './standIns'
import { tonightMadeBy, tonightNote, tonightOffer } from './tonight'
import { failureCause, hasFeature, ownModelWords, providerName, providerWords } from './words'

// The words of the AI features' pages, held to the boards they were drawn to.

describe('Fix matches', () => {
  it('says what a run would send and cost before it starts', () => {
    const w = beforeBar(estimate())
    expect(w.title).toBe('38 files have no match')
    expect(w.body).toContain('Find matches works through them in 9 groups and proposes a match for each, with its reason. You approve before anything changes.')
    expect(w.body).toContain('to Anthropic: roughly 60,000 to 90,000 tokens, about $0.40 to $0.60 on the server’s key. It never sends who watched what.')
    expect(w.body).not.toContain('leaves out')
    expect(w.button).toBe('Find matches for 38 files')
    expect(w.blocked).toBeUndefined()
    expect(beforeBar(estimate({ key: { ...estimate().key!, whose: 'own' } })).body).toContain('on your own key')
  })

  it('words an undo, its pill and the day’s note', () => {
    expect(undoneLine({ files: 1, marksMoved: 0, skipped: [] })).toBe('Undone: 1 file back as it was.')
    expect(undoneLine({ files: 3, marksMoved: 2, skipped: [] })).toBe('Undone: 3 files back as they were, with 2 watched marks.')
    const now = new Date(2026, 11, 12, 9)
    expect(undoneWords(new Date(2026, 11, 12, 1, 9).toISOString(), now)).toBe('Undone 1:09 AM')
    expect(undoneWords(new Date(2026, 11, 8, 12).toISOString(), now)).toBe('Undone 8 Dec')
    expect(todayNote(1, 0, 2)).toBe('one run, 2 files')
    expect(todayNote(1, 1, 3)).toBe('one run and 1 other change, 3 files')
    expect(todayNote(2, 3, 9)).toBe('2 runs and 3 other changes, 9 files')
    expect(todayNote(0, 3, 3)).toBe('3 files')
  })

  it('says what it leaves out because an admin’s own choice holds it', () => {
    expect(beforeBar(estimate({ held: 2 })).body).toMatch(/It never sends who watched what\. It leaves out 2 files an admin’s own choice keeps unmatched, as after an Undo: match them by hand\.$/)
    expect(beforeBar(estimate({ held: 1 })).body).toMatch(/It leaves out 1 file .*: match it by hand\.$/)
    // A key at its limit comes with no key: the provider is then named in lower case, inside the sentence.
    expect(beforeBar(estimate({ key: undefined })).body).toContain(' to the AI service: roughly ')
    expect(beforeBar(estimate({ files: 1, groups: 1 })).body).toMatch(/^Find matches works through it in 1 group and proposes a match for it, with its reason\./)
    // In place of the bar when the run would have nothing: held counts them, and a server without held gives files 0 alone.
    expect(nothingToFind(3, 2)).toBe('Find matches leaves out files an admin’s own choice keeps unmatched, as after an Undo, so it has none of these 2 files to work through. Match them below.')
    expect(nothingToFind(2)).toMatch(/none of these 2 files to work through\. Match them below\.$/)
    expect(nothingToFind(1)).toMatch(/none of this file to work through\. Match it below\.$/)
  })

  it('reads a server from before notSent, which put that sentence after what it sends', () => {
    const w = beforeBar(estimate({ notSent: undefined, sends: 'each group’s file names and TMDB’s candidates. It never sends who watched what.' }))
    expect(w.body).toContain('It sends each group’s file names and TMDB’s candidates to Anthropic: roughly 60,000 to 90,000 tokens, about $0.40 to $0.60 on the server’s key. It never sends who watched what.')
    expect(w.body).not.toContain('what. It never')
    expect(beforeBar(estimate({ notSent: undefined, sends: 'file names.' })).body).toMatch(/It sends file names to Anthropic: roughly .* on the server’s key\.$/)
  })

  it('counts the running group from one', () => {
    const w = runningBar(matchRun('running'))
    expect(w.title).toBe('Finding matches · group 4 of 9')
    expect(w.body).toBe('Reading Westward Signals, Season 4. Nothing changes while this runs, and you can leave the page: the proposals wait here.')
    expect(w.percent).toBe(33)
    expect(runningBar({ ...matchRun('running'), state: 'stopping' }).stopping).toBe(true)
  })

  it('sums the proposals and offers the ready ones', () => {
    const w = proposalsBar(matchRun('done'))
    expect(w.title).toBe('Proposals for 38 files in 9 groups')
    expect(w.parts.map((p) => p.text)).toEqual(['8 files ready', '6 need a look', '1 can’t be told'])
    expect(w.rest).toBe('Nothing has changed yet. Every applied match can be undone from Changes.')
    expect(w.apply).toBe('Apply all 8 that are ready')
    const after = proposalsBar(matchRun('done', { counts: { ...matchRun('done').counts, applied: 1, ready: 0, readyFiles: 0 } }))
    expect(after.apply).toBeUndefined()
    expect(after.rest).toBe('1 applied already; nothing else has changed. Every applied match can be undone from Changes.')
    expect(proposalsBar(matchRun('failed', { failure: { reason: 'provider', providerName: 'Anthropic' } })).failed).toContain('Anthropic didn’t answer.')
  })

  it('counts the open proposals of each verdict', () => {
    expect(verdictChips(matchRun('done').proposals).map((c) => `${c.label} ${c.n}`)).toEqual(['All 3', 'Ready 1', 'Needs a look 1', 'Can’t tell 1'])
  })

  it('says what a target is', () => {
    const [ready, look, unsure] = matchRun('done').proposals
    expect(targetNote(ready.to)).toBe('8 episodes, aired 2 March to 20 April')
    expect(targetNote(look.to)).toBe('“Relay”, aired 4 October, 52 min')
    expect(targetNote(unsure.to)).toBe('the model said it can’t tell')
  })

  it('says what Apply did and what is left', () => {
    const w = appliedBar({ files: 24, proposals: 5, marksFiles: 3, marksPeople: 2, remembered: ['New files in Harbor Lights/Season 04 will follow it.'], stillUnmatched: 14, failed: [] })
    expect(w.title).toBe('Matched 24 files in 5 groups')
    expect(w.body).toBe('Two people’s watched marks moved with 3 of the files. New files in Harbor Lights/Season 04 will follow it. 14 files are still unmatched.')
    expect(appliedBar({ files: 1, proposals: 1, marksFiles: 0, marksPeople: 0, remembered: [], stillUnmatched: 0, failed: [] }).body).toBe('Nothing is unmatched now.')
  })

  it('words Check matches and Changes', () => {
    const now = new Date(NOW)
    const w = checksBar(checks(), now)
    expect(w.title).toBe('12 matched files look wrong')
    expect(w.body).toContain('No AI is used to find them. “It’s right” keeps the match and stops it being listed.')
    expect(checksBar(checks({ total: 0, items: [] }), now).title).toBe('No matched file looks wrong')
    expect(checksBar(checks({ running: true }), now).when).toBe('Checking now…')

    const [run, hand, undone, scan] = changes().items
    expect(changeWho(run)).toBe('Robin · AI proposal')
    expect(changeWho(hand)).toBe('Robin · by hand')
    expect(changeWho(scan)).toBe('The server · a scan')
    expect(changeWhat(run)).toBe('Harbor Lights, Season 4 → Harbor Lights: Low Tide, Season 1')
    expect(changeWas(run)).toBe('8 files · were unmatched')
    expect(changeWas(hand)).toBe('1 file · was on Season 2, Episode 6')
    expect(marksWords(run.marksMoved)).toBe('2 moved')
    expect(marksWords(undone.marksMoved)).toBe('None')
    expect(changeWhen(new Date(2026, 11, 2, 9).toISOString(), new Date(2026, 11, 11, 20))).toBe('2 Dec')
    expect(changeWhen(new Date(2026, 11, 10, 9).toISOString(), new Date(2026, 11, 11, 20))).toBe('Yesterday')
    expect(runLine(changes().runs[0]).title).toMatch(/· Robin applied 5 proposals · 24 files$/)
    expect(runLine(changes().runs[0]).body).toBe('Proposed by AI on the server’s key. Watched marks moved with 3 files.')
  })

  it('says why Fix matches is missing while AI is on', () => {
    expect(noMatchLine(undefined)).toMatch(/^Fix matches needs a key/)
    expect(noMatchLine('feature-off')).toMatch(/^Fix matches is turned off/)
  })
})

describe('A play’s log lines', () => {
  it('words the waits and the badge', () => {
    const l = playLog('lines')
    expect(stallBadge(l.waits)).toBe('Stalled twice')
    expect(stallBadge([])).toBeUndefined()
    expect(waitsWords(l.waits)).toBe('Two, of 9 s and 6 s, both after a jump to 23:10')
    expect(waitsWords([])).toBe('None')
    expect(waitsWords([{ positionMs: 60_000, waitedMs: 3_000 }])).toBe('One, of 3 s, at 1:00')
    // A player starting again after a jump isn't a stall.
    const restarts = [{ positionMs: 0, waitedMs: 40, afterSeekMs: 100_000 }, { positionMs: 103_000, waitedMs: 0, afterSeekMs: 165_000 }]
    expect(stallBadge(restarts)).toBeUndefined()
    expect(waitsWords(restarts)).toBe('None')
    expect(explainOffer({ ...l, waits: restarts }, status('server'), 'Casey').title).toBe('Why did it play like this?')
    expect(waitsWords([...restarts, { positionMs: 60_000, waitedMs: 3_000 }])).toBe('One, of 3 s, at 1:00')
    const at = (iso: string) => new Date(iso).toISOString().slice(11, 16)
    expect(playSpan('2026-12-12T06:14:05Z', '2026-12-12T06:14:39Z', new Date('2026-12-12T09:00:00Z'), at)).toMatch(/ at 06:14$/)
    expect(playSpan('2026-12-12T06:14:05Z', '2026-12-12T06:44:39Z', new Date('2026-12-12T09:00:00Z'), at)).toMatch(/ 06:14 to 06:44$/)
  })

  it('offers Explain this play with what it sends, and words its answer', () => {
    const o = explainOffer(playLog('lines'), status('server'), 'Casey')
    expect(o.title).toBe('Why did it stall?')
    expect(o.body).toBe('Explain this play sends this play’s record, the file’s format, what the TV said it can play and the 212 log lines to Anthropic. It never sends addresses, folder paths or the person’s name.')
    // A server from before notSent put its own sentence after what it sends, or none.
    const told = explainOffer({ ...playLog('lines'), notSent: undefined, sends: 'this play’s record and its 12 log lines. The person’s name is left out.' }, status('server'), 'Casey')
    expect(told.body).toBe('Explain this play sends this play’s record and its 12 log lines to Anthropic. The person’s name is left out.')
    const bare = explainOffer({ ...playLog('lines'), notSent: undefined }, status('server'), 'Casey')
    expect(bare.body).toMatch(/log lines to Anthropic\. Addresses, tokens, folder paths and Casey’s name are taken out first\.$/)
    const e = playLog('explained').explanation!
    expect(explainedMadeBy(e.linesIn, e.lines.length)).toEqual({ bold: 'Made by AI from this play’s record and 212 log lines.', rest: 'The two lines it points to are marked below. Kept with this play, so it is made once.' })
    expect(linesNote(11, 212)).toBe('11 of 212 shown · kept as long as Activity keeps the play')
  })

  it('lays out a log line and the play’s facts', () => {
    const line = logLine({ at: new Date(2026, 11, 11, 20, 19, 57).toISOString(), area: 'convert', text: 'run 2' })
    expect(line).toBe('20:19:57 convert     run 2')
    expect(playTitle({ type: 'episode', title: 'The Long Dark', showTitle: 'Harbor Lights', seasonNumber: 3, episodeNumber: 7 })).toBe('Harbor Lights · S3 E7 · The Long Dark')
    expect(stoppedWords(1_872_000, 3_132_000, false)).toBe('stopped at 31:12 of 52:12')
  })
})

describe('Questions while watching', () => {
  it('heads the sheet with the question', () => {
    expect(sceneHeading('who')).toBe('Who is in this scene?')
    expect(sceneHeading('own', ' Why is she angry? ')).toBe('Why is she angry?')
    expect(otherQuestions('who').map((q) => q.words)).toEqual(['What just happened?', 'What have I missed?'])
  })

  it('says what it waits on and what it was made from', () => {
    expect(askingLine(1_420_000)).toBe('Looking at this frame, the subtitles up to 23:40 and the cast. Paused while you wait.')
    expect(askingLine(1_420_000, false)).toBe('Reading the subtitles up to 23:40 and the cast. Paused while you wait.')
    expect(madeFromWords({ ...sceneAnswer('answer'), madeFrom: { picture: true, subtitles: 'file', summaries: 0, cast: true, lessToGoOn: false } })).toBe(
      'from this frame, the subtitles up to 23:40 and the cast list. Nothing after this moment was sent. It can be wrong.',
    )
    expect(lessToGoOn(sceneAnswer('unsure').madeFrom)?.title).toBe('Less to go on for this file')
    expect(lessToGoOn(sceneAnswer('answer').madeFrom)).toBeUndefined()
    expect(lessToGoOn({ ...sceneAnswer('answer').madeFrom, picture: false })?.title).toBe('Made without the picture')
    expect(lessToGoOn(sceneAnswer('unsure').madeFrom)?.body).toMatch(/^It has no subtitles to read as text/)
    expect(lessToGoOn({ ...sceneAnswer('unsure').madeFrom, pictureSubtitles: true })?.body).toMatch(/^Its subtitles are pictures, which can’t be read as text/)
    expect(lessToGoOn({ ...sceneAnswer('unsure').madeFrom, picture: false })?.body).toBe('The model in use reads no pictures, so this answer comes from the cast and earlier episode summaries only.')
  })

  it('words people, the cast, the limit and a failure', () => {
    expect(personHow({ description: 'The man by the door', how: 'Named in the subtitles at 22:51' })).toBe('The man by the door. Named in the subtitles at 22:51.')
    expect(castLine(sceneAnswer('unsure').cast)).toBe('Ines Calder as Maren Voss · Okon Bassey as Tobias Voss')
    expect(leadSentence('Two people are here. Nobody is named.')).toEqual({ lead: 'Two people are here.', rest: 'Nobody is named.' })
    const limit = limitWords({ reason: 'limit', until: '2027-01-01T12:00:00Z' }, new Date(NOW))
    expect(limit.title).toBe('Answers are paused until 1 January')
    expect(limit.body).toBe('You have used your share of this server’s key for December. Nothing was sent for this question.')
    expect(sceneFailed({ reason: 'provider', providerName: 'Anthropic' }, 1_420_000)).toBe('Anthropic didn’t reply in time. Your place is kept at 23:40.')
  })
})

describe('Ask the library', () => {
  it('offers Ask from three typed words', () => {
    expect(offersAsk('harbor')).toBe(false)
    expect(offersAsk('a funny movie')).toBe(true)
    expect(askRowWords('a funny movie', 'Anthropic').note).toContain('Anthropic')
  })

  it('counts, widens and explains', () => {
    expect(askCount(askAnswer('results'))).toBe('2 movies')
    expect(askCount(askAnswer('none'))).toBe('nothing fits')
    expect(askCount(askAnswer('unclear'))).toBe('not understood')
    expect(noneWords(askAnswer('none')).offers).toEqual([{ part: 'length', label: 'Any length · 7 movies' }])
    expect(withoutPart({ kind: 'movie', genres: ['Comedy'], runtimeMax: 120 }, 'length')).toEqual({ kind: 'movie', genres: ['Comedy'] })
    expect(unclearWords(undefined).title.length).toBeGreaterThan(0)
    expect(unclearWords(undefined).body).toBe('It couldn’t tell what to look for, so these are plain title matches for your words. Nothing else changed.')
    // The server's words come whole, however many sentences they are.
    expect(unclearWords({ reason: 'provider', providerName: 'your own model', detail: 'Your own model is busy. Try again in a moment.' }).body).toBe('This server’s own model is busy. Try again in a moment. These are plain title matches for your words. Nothing else changed.')
    expect(unclearWords({ reason: 'key-refused', providerName: 'Anthropic', whose: 'server' }).body).toBe('Anthropic refused the key in use. These are plain title matches for your words. Nothing else changed.')
  })
})

describe('Recap', () => {
  it('stands out after two weeks away and says where it is up to', () => {
    const r = recap('none')
    expect(recapStandsOut(r, NOW.getTime())).toBe(true)
    expect(recapStandsOut({ ...r, lastWatchedAt: '2026-12-08T21:00:00Z' }, NOW.getTime())).toBe(false)
    expect(lastWatchedLine(r, NOW.getTime())).toBe('You last watched this show 3 weeks ago.')
    expect(upToWords(r.upTo)).toBe('up to Season 3, Episode 6')
    expect(upToCode(r.upTo)).toBe('S3 E6')
    expect(makingLine(6)).toContain('6')
    expect(makingLine(1)).toBe('Reading 1 episode summary. Made once, the first time anyone asks at this episode.')
    expect(recapMadeBy(r.upTo).bold).toBe('Made by AI from what the server has of the show up to S3 E6.')
    expect(recapMadeBy(r.upTo).rest).toContain('Nothing after your place was sent.')
    expect(recapFailed(recap('failed').failure).title).toBe('Couldn’t make the recap')
  })
})

describe('Tonight', () => {
  it('notes the day, a stale day and the offer', () => {
    // Days are the person's own: drawn here in this machine's time zone.
    const now = new Date(2026, 11, 11, 20)
    expect(tonightNote(tonightRow('on', { pickedAt: new Date(2026, 11, 11, 17).toISOString() }), now)).toBe('for Friday evening · picked today')
    expect(tonightNote(tonightRow('stale', { pickedAt: new Date(2026, 11, 10, 17).toISOString() }), now)).toBe('yesterday’s picks · today’s couldn’t be made, and will be tried again tomorrow')
    expect(tonightNote(tonightRow('offer'), now)).toBe('not turned on')
    expect(tonightOffer(status('server')).body).toContain('on Robin’s key')
    expect(tonightOffer(status('own')).body).toContain('on your own key')
  })

  it('says how much it sends from the server’s numbers, and no number when it gives none', () => {
    const sends = tonightRow('offer')
    expect(tonightOffer(status('server'), sends).body).toContain('It sends up to 150 titles you could watch and the last 30 you finished to Anthropic')
    expect(tonightMadeBy(tonightRow('on', { sendsTitles: 120, sendsFinished: 20 }))).toEqual({
      bold: 'Picked by AI from up to 120 titles you could watch',
      rest: 'and the last 20 you finished. The reasons are its own words.',
    })
    const older = tonightRow('on', { sendsTitles: undefined, sendsFinished: undefined })
    expect(tonightOffer(status('server'), older).body).toContain('It sends titles you could watch and what you finished lately to')
    expect(tonightMadeBy(older).bold).toBe('Picked by AI from titles you could watch')
    expect(`${tonightMadeBy(older).bold} ${tonightMadeBy(older).rest}`).not.toMatch(/\d/)
  })
})

describe('Features and failures', () => {
  it('shows an entry point only when the server says so', () => {
    expect(hasFeature(undefined, 'ask')).toBe(false)
    expect(hasFeature(status('server'), 'ask')).toBe(true)
    expect(hasFeature(status('off'), 'ask')).toBe(false)
    expect(failureCause({ reason: 'provider', providerName: 'Anthropic' }, 'explain')).toBe('Anthropic didn’t answer.')
  })

  it('says what the server says went wrong, as a sentence, and starts a sentence with a capital', () => {
    // The server's detail is whole sentences, and is shown as it comes.
    expect(failureCause({ reason: 'provider', providerName: 'your own model', detail: 'Your own model didn\'t answer in time.' }, 'answer')).toBe('This server’s own model didn\'t answer in time.')
    // A server from before that sent phrases and lower-case names.
    expect(failureCause({ reason: 'provider', providerName: 'your own model', detail: 'the answer came back without what was asked for' }, 'answer')).toBe('The answer came back without what was asked for.')
    expect(failureCause({ reason: 'provider', providerName: 'your own model', detail: 'your own model didn’t answer in time.' }, 'answer')).toBe('This server’s own model didn’t answer in time.')
    expect(failureCause({ reason: 'provider', providerName: 'your own model' }, 'answer')).toBe('This server’s own model didn’t reply in time.')
    expect(failureCause({ reason: 'declined', providerName: 'your own model' }, 'ask')).toBe('This server’s own model declined to answer this.')
  })

  it('names a model at an address this server’s own, never the viewer’s, from older and newer servers alike', () => {
    // Only the server's key goes to an address in OpenAI's format.
    for (const name of ['your own model', 'this server\'s own model', 'this server’s own model']) {
      expect(providerWords(name)).toBe('this server’s own model')
      expect(providerName('compatible', name)).toBe('this server’s own model')
      expect(askRowWords('films set at sea', name).note).toBe('From your library. Sends these words to this server’s own model.')
      expect(failureCause({ reason: 'key-refused', providerName: name, whose: 'server' }, 'ask')).toBe('This server’s own model refused the key in use.')
    }
    expect(providerName('compatible')).toBe('this server’s own model')
    expect(failureCause({ reason: 'provider', providerName: 'this server\'s own model', detail: 'This server\'s own model is busy. Try again in a moment.' }, 'ask')).toBe('This server’s own model is busy. Try again in a moment.')
    expect(failureCause({ reason: 'provider', providerName: 'your own model', detail: 'The server couldn\'t reach your own model.' }, 'ask')).toBe('The server couldn\'t reach this server’s own model.')
    // Other providers' names are left as they are.
    expect(providerWords('Anthropic')).toBe('Anthropic')
    expect(ownModelWords('Your key works.')).toBe('Your key works.')
  })
})
