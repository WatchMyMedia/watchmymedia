import Foundation
import Testing
@testable import WMMPlayback
import WMMModel

/// What a file's or a recording's player tells the server's log (``PlayerLog``), with its reports.
@MainActor
@Suite struct PlayerLogReportsTests {
    let h = Harness()
    private let fault = PlayerFault(code: "CoreMediaErrorDomain -12938", message: "HTTP 404: File Not Found")
    private let asks = ProgressReply(completed: false, wantsEvents: true)

    /// Plays `d` for 30 s with the server asking since the first report, and forgets what was reported.
    private func watch(_ d: PlaybackDecision = decision()) async {
        h.gateway.reply = { [asks] _ in asks }
        await h.start(d)
        await h.advance(30_000)
        h.gateway.reports = []
    }

    /// Each report's events, without those that had an empty list.
    private var told: [PlayerLogEvent] { h.gateway.reports.flatMap { $0.events ?? [] } }

    private func told(_ kind: PlayerLogEvent.Kind) -> [PlayerLogEvent] { told(kind, by: h) }

    private func told(_ kind: PlayerLogEvent.Kind, by h: Harness) -> [PlayerLogEvent] {
        h.gateway.reports.flatMap { $0.events ?? [] }.filter { $0.kind == kind }
    }

    /// The picture stands still for `ms`.
    private func wait(_ ms: Int) async {
        h.player.buffer()
        await h.run()
        await h.advance(ms)
        h.player.ready()
        await h.run()
    }

    /// Time passing while the server holds an answer back, where
    /// ``Harness/advance(_:)`` would wait for it; none lets what was just done be heard.
    private func held(_ ms: Int) async { await h.clock.advance(by: ms) { for _ in 0..<5 { await Task.yield() } } }

    /// What `act` asks the server for, held back until this is resumed.
    private func holdDecision(_ act: () -> Void) async -> CheckedContinuation<Void, Never>? {
        var hold: CheckedContinuation<Void, Never>?
        h.gateway.deciding = { _ in await withCheckedContinuation { hold = $0 } }
        act()
        for _ in 0..<100 where hold == nil { await Task.yield() }
        h.gateway.deciding = nil
        #expect(hold != nil)
        return hold
    }

    // MARK: - The reports

    @Test func whileNobodyAsksNothingIsSentAndNobodyListens() async {
        await h.start(decision())
        await h.advance(20_000)
        h.controller.seek(toMs: 10 * minute)
        await wait(3_000)
        h.controller.selectAudio(2)
        await h.advance(10_000)
        for _ in 0...maxRecoveries { h.player.fail(PlayerFailure(kind: .network, detail: "offline", fault: fault)); await h.run() }
        #expect(h.state.error != nil)
        h.controller.stop()
        await h.run()
        #expect(h.gateway.reports.count > 5)
        #expect(h.gateway.reports.allSatisfy { $0.events == nil })
        #expect(h.player.retriesAsked == 0)
    }

    @Test func onceAskedEveryReportHasAListAndTheFirstSaysHowItBegan() async {
        h.gateway.reply = { [asks] _ in asks }
        h.player.readyOnLoad = false
        h.gateway.answer = { _ in decision() }
        h.controller.start(PlayRequest(fileID: 1, title: "Harbor Lights"))
        await h.run()
        await h.advance(1_800)
        h.player.ready()
        await h.run()
        await h.advance(20_000)
        let events = h.gateway.reports.map(\.events)
        #expect(events.first == .some(nil), "the first can't know that it is asked")
        #expect(events.dropFirst().allSatisfy { $0 != nil })
        #expect(told == [PlayerLogEvent(.started, tookMs: 1_800)])
        #expect(events.last == .some([]))
    }

    @Test func aPlayPausedBeforeItsFirstPictureIsntTimed() async {
        h.gateway.reply = { [asks] _ in asks }
        h.player.autoFrame = false
        await h.start(decision())
        h.controller.pause()
        await h.run()
        await h.advance(60_000)
        h.controller.play()
        h.player.firstFrame()
        await h.run()
        await h.advance(20_000)
        #expect(told(.started).isEmpty)
    }

    /// They read the message for a minute and tried again: the first picture didn't take that long.
    @Test func aPlayThatFailedBeforeItsFirstPictureIsntTimed() async {
        h.gateway.reply = { [asks] _ in asks }
        h.player.autoFrame = false
        await h.start(decision())
        h.player.fail(PlayerFailure(kind: .other, detail: "gone", fault: fault))
        await h.run()
        #expect(h.state.status == .error)
        await h.advance(60_000)
        h.controller.play()
        await h.run()
        h.player.firstFrame()
        await h.run()
        await h.advance(20_000)
        #expect(h.state.status == .playing)
        #expect(h.gateway.reports.last?.events != nil)
        #expect(told(.started).isEmpty)
    }

    @Test func anAnswerThatNoLongerAsksEndsIt() async {
        await watch()
        #expect(h.player.retries != nil)
        h.gateway.reply = { _ in ProgressReply(completed: false) }
        await h.advance(10_000)
        #expect(h.gateway.reports.map(\.events) == [[]])
        #expect(h.player.retries == nil)
        h.controller.selectAudio(2)
        await h.advance(10_000)
        #expect(h.gateway.reports.last.map { $0.events == nil } == true)
    }

    /// Reports pile up behind one that waits for the server, each replacing the one before.
    @Test func aReplacedReportLosesNoEvents() async {
        await watch()
        h.gateway.holdReports = true
        await held(10_000)
        #expect(h.gateway.reports.count == 1)
        h.controller.seek(toMs: 10 * minute)
        await held(10_000)
        h.controller.seek(toMs: 20 * minute)
        await held(12_000)
        h.gateway.releaseReports()
        await h.run()
        // The one at the first seek was replaced: what it would have told goes with the one that took its place.
        #expect(h.gateway.reports.count < 4)
        #expect(told(.jumped).map(\.toMs) == [10 * minute, 20 * minute])
        // As of when it was sent, and not of when it was due.
        #expect(told(.jumped).map(\.agoMs) == [22_000, 12_000])
    }

    @Test func aFailedReportsEventsGoLaterAndTheNextGoesWithout() async {
        await watch()
        h.player.retries?(fault)
        h.gateway.reply = { _ in throw APIError(status: 422, message: "Unprocessable") }
        await h.advance(10_000)
        h.gateway.reply = { [asks] _ in asks }
        await h.advance(20_000)
        #expect(h.gateway.reports.map { $0.events?.map(\.kind) } == [[.error], nil, [.error]])
        #expect(told.map(\.agoMs) == [10_000, 30_000])
    }

    @Test func thePlaysLastReportTakesWhatIsLeftAndEndsAWait() async {
        await watch()
        h.player.buffer()
        await h.run()
        await h.advance(4_000)
        h.gateway.reports = []
        h.controller.stop()
        await h.run()
        #expect(h.gateway.reports.map(\.state) == [.stopped])
        #expect(told == [PlayerLogEvent(.waited, tookMs: 4_000, positionMs: 30_000)])
        #expect(h.player.retries == nil)
    }

    @Test func thePlaysLastReportTakesAJumpMadeTheMomentBefore() async {
        await watch()
        h.controller.seek(toMs: 10 * minute)
        await h.run()
        h.controller.stop()
        await h.run()
        #expect(told.map { [$0.positionMs, $0.toMs] } == [[30_000, 10 * minute]])
    }

    /// The wait ended when the play did, however long its last report took to go.
    @Test func aLastReportThatWaitsItsTurnSaysWhenTheWaitEnded() async {
        await watch()
        h.gateway.holdReports = true
        h.player.bufferAheadMs = 0
        h.player.buffer()
        for _ in 0..<5 { await Task.yield() }
        await held(30_000)
        h.controller.stop()
        await held(9_000)
        h.gateway.releaseReports()
        await h.run()
        #expect(told(.waited).map { [$0.tookMs, $0.agoMs] } == [[30_000, 9_000]])
    }

    /// The ask can come in the answer before a play's last report.
    @Test func aStoppedPlayStillHearsTheAskForItsLastReport() async {
        h.gateway.reply = { [asks] _ in asks }
        h.gateway.holdReports = true
        h.gateway.answer = { _ in decision() }
        h.controller.start(PlayRequest(fileID: 1, title: "Harbor Lights"))
        for _ in 0..<50 { await Task.yield() }
        #expect(h.gateway.reports.count == 1)
        h.controller.stop()
        h.gateway.releaseReports()
        await h.run()
        #expect(h.gateway.reports.map(\.state).last == .stopped)
        #expect(h.gateway.reports.last?.events != nil)
        #expect(h.player.retriesAsked == 0, "nothing plays any more")
    }

    @Test func anotherPlayBeginsWithNobodyAsking() async {
        await watch()
        h.gateway.reply = { _ in ProgressReply(completed: false) }
        h.controller.start(PlayRequest(fileID: 2, title: "Squall Line"))
        await h.run()
        let events = h.gateway.reports.filter { $0.fileID == 2 }.map(\.events)
        #expect(!events.isEmpty)
        #expect(events.allSatisfy { $0 == nil })
        #expect(h.player.retries == nil)
    }

    /// A play's last report behind one the server holds, and the next play's first behind that: each brings its own.
    @Test func anotherPlaysReportTakesNoneOfThisOnes() async {
        await watch()
        h.gateway.holdReports = true
        await held(10_000)
        h.controller.selectQuality(.hd)
        await held(500)
        h.controller.start(PlayRequest(fileID: 2, title: "Squall Line"))
        await held(12_000)
        h.gateway.releaseReports()
        await h.run()
        #expect(h.gateway.reports.filter { $0.fileID == 1 }.flatMap { $0.events ?? [] }.map(\.kind) == [.quality])
        #expect(h.gateway.reports.first { $0.fileID == 2 }.map { $0.events == nil } == true)
    }

    @Test func aRecordingsReportsBringThemToo() async {
        h.gateway.reply = { [asks] _ in asks }
        await h.start(PlayRequest(fileID: 0, title: "Evening News", recordingID: "r1"), decision())
        await h.advance(10_000)
        #expect(h.gateway.reports.last?.recordingID == "r1")
        #expect(h.gateway.reports.last?.events != nil)
    }

    // MARK: - What it tells

    @Test func aJumpSaysFromWhereToWhereAndTheWaitThatItIsForThat() async {
        await watch()
        h.controller.seek(toMs: 10 * minute)
        await wait(2_500)
        await h.advance(10_000)
        #expect(told(.jumped).map { [$0.positionMs, $0.toMs] } == [[30_000, 10 * minute]])
        #expect(told(.waited).map(\.tookMs) == [2_500])
        #expect(told(.waited).first?.positionMs == 10 * minute)
        #expect(told(.waited).first?.afterJump == true)
    }

    @Test func aSeekTheSystemsPlayerMakesIsAJump() async {
        await watch()
        h.controller.noteSeek(playerMs: 10 * minute)
        h.player.jump(toMs: 10 * minute)
        await h.run()
        await h.advance(10_000)
        #expect(told(.jumped).map { [$0.positionMs, $0.toMs] } == [[30_000, 10 * minute]])
    }

    @Test func aSkippedIntroIsAJump() async {
        await watch(decision(segments: [Segment(kind: .intro, startMs: 25_000, endMs: 90_000)]))
        h.controller.skip()
        await h.run()
        await h.advance(10_000)
        #expect(told(.jumped).map { [$0.positionMs, $0.toMs] } == [[30_000, 90_000]])
    }

    @Test func aWaitTheAskFindsUnderWayIsntTold() async {
        await h.start(decision())
        await h.advance(20_000)
        // The report that says the picture waits is the one whose answer asks.
        h.gateway.reply = { [asks] _ in asks }
        h.player.bufferAheadMs = 0
        h.player.buffer()
        await h.run()
        #expect(h.player.retries != nil)
        // The player says so again: still the wait from before.
        await h.advance(2_000)
        h.player.buffer()
        await h.run()
        await h.advance(8_000)
        h.player.ready()
        await h.run()
        await h.advance(20_000)
        #expect(told(.waited).isEmpty)
    }

    @Test func aPauseIsNoWait() async {
        await watch()
        h.controller.pause()
        await h.run()
        h.player.buffer()
        await h.run()
        await h.advance(40_000)
        // Nor is the stream loading again under it.
        h.player.readyOnLoad = false
        h.controller.selectQuality(.hd)
        await h.run()
        await h.advance(5_000)
        h.player.ready()
        h.controller.play()
        await h.run()
        await h.advance(10_000)
        #expect(told.map(\.kind) == [.quality])
    }

    @Test func aPauseEndsAWait() async {
        await watch()
        h.player.buffer()
        await h.run()
        await h.advance(2_000)
        h.controller.pause()
        await h.run()
        await h.advance(5_000)
        h.player.ready()
        h.controller.play()
        await h.run()
        await h.advance(10_000)
        #expect(told.map { [$0.tookMs, $0.positionMs] } == [[2_000, 30_000]])
    }

    /// The server takes its time over the stream the app loads again, and nobody is watching until they press Play.
    @Test func loadingAgainUnderAPauseIsNoWaitUntilTheyPlayAgain() async {
        for plays in [false, true] {
            await watch()
            h.controller.pause()
            await h.run()
            let answer = await holdDecision { h.player.fail(PlayerFailure(kind: .network, detail: "offline", fault: fault)) }
            await held(5_000)
            #expect(h.state.status == .buffering)
            if plays {
                h.controller.play()
                await held(0)
                await held(9_000)
            }
            answer?.resume()
            await h.run()
            h.controller.play()
            await h.run()
            await h.advance(10_000)
            #expect(told(.error).count == 1)
            #expect(told(.waited).map(\.tookMs) == (plays ? [9_000] : []))
        }
    }

    @Test func aPauseWhileTheAppLoadsAgainEndsTheWaitAndPlayingBeginsAnother() async {
        await watch()
        let answer = await holdDecision { h.player.fail(PlayerFailure(kind: .network, detail: "offline", fault: fault)) }
        await held(2_000)
        h.controller.pause()
        await held(0)
        await held(60_000)
        h.controller.play()
        await held(0)
        await held(3_000)
        answer?.resume()
        await h.run()
        await h.advance(10_000)
        #expect(told(.waited).map(\.tookMs) == [2_000, 3_000])
        #expect(told(.error).count == 1)
    }

    /// Outside what an event session has, a jump needs another stream: under a pause that is nobody's wait until they play.
    @Test func playingBeforeTheStreamAJumpNeedsHasComeBeginsItsWait() async {
        await watch(decision(vod: false))
        h.gateway.answer = { decision(sessionID: "s2", vod: false, startMs: $0.startMs ?? 0) }
        h.controller.pause()
        await h.run()
        let answer = await holdDecision { h.controller.seek(toMs: 20 * minute) }
        await held(2_000)
        h.controller.play()
        await held(0)
        await held(6_000)
        answer?.resume()
        await h.run()
        await h.advance(10_000)
        #expect(told(.waited).map(\.tookMs) == [6_000])
        #expect(told(.waited).first?.positionMs == 20 * minute)
        #expect(told(.waited).first?.afterJump == true)
    }

    @Test func theEndOfTheTitleEndsAWait() async {
        let h = Harness(preferences: PlaybackPreferences(autoplayNext: false))
        h.gateway.reply = { [asks] _ in asks }
        await h.start(decision(upNextMs: 49 * minute, next: nextEpisode))
        await h.advance(20_000)
        h.player.buffer()
        await h.run()
        await h.advance(2_000)
        h.player.end()
        await h.run()
        #expect(h.state.status == .ended)
        await h.advance(30_000)
        #expect(told(.waited, by: h).map(\.tookMs) == [2_000])
        await h.release()
    }

    /// Waiting on nothing it is fetching, the player is given up on in the end: nobody waits behind the message.
    @Test func givingUpOnAStuckPlayerEndsTheWait() async {
        await watch()
        h.player.buffer()
        await h.run()
        await h.advance(2 * (stuckMs + 500))
        h.player.buffer()
        await h.run()
        await h.advance(stuckMs + 500)
        #expect(h.state.error == stuckMessage)
        await h.advance(60_000)
        h.controller.stop()
        await h.run()
        #expect(told(.waited).count == 2)
        #expect(told(.waited).last?.tookMs.map { $0 <= stuckMs + 500 } == true)
        #expect(told(.error).isEmpty, "no error of the player's")
    }

    @Test func anErrorBehindTheMessageOfAnotherIsntTold() async {
        await watch()
        h.player.fail(PlayerFailure(kind: .other, detail: "gone", fault: fault))
        await h.run()
        #expect(h.state.error != nil)
        h.player.retries?(PlayerFault(code: "CoreMediaErrorDomain -16849"))
        h.controller.stop()
        await h.run()
        #expect(told(.error).map(\.code) == [fault.code])
    }

    @Test func videoTheDeviceCantDecodeIsAnErrorTheAppLoadsAgainAfter() async {
        await watch(decision(copiedVideoCodec: "hevc10"))
        h.gateway.answer = { _ in decision(sessionID: "s2", mode: .transcode) }
        h.player.readyOnLoad = false
        h.player.fail(PlayerFailure(kind: .decoder, detail: "refused", fault: fault))
        await h.run()
        await h.advance(1_500)
        h.player.ready()
        await h.run()
        await h.advance(10_000)
        #expect(h.state.error == nil)
        #expect(told(.error).map(\.code) == [fault.code])
        #expect(told(.waited).map(\.tookMs) == [1_500])
    }

    @Test func anErrorThePlayerTriesAgainAfterIsToldOnceAndAsGotPastOnlyOnceItIs() async {
        await watch()
        for _ in 0..<4 { h.player.retries?(fault); await h.advance(2_000) }
        await h.advance(2_000)
        #expect(told == [PlayerLogEvent(.error, agoMs: 10_000, positionMs: 30_000, code: fault.code, message: fault.message)])
        h.gateway.reports = []
        // The same again; this time the picture stops for it.
        h.player.buffer()
        await h.run()
        await h.advance(3_000)
        h.player.retries?(fault)
        h.player.retries?(PlayerFault(code: "CoreMediaErrorDomain -16849", message: "HTTP 503"))
        await h.advance(1_000)
        h.player.ready()
        await h.run()
        await h.advance(10_000)
        #expect(told(.error).map(\.code) == ["CoreMediaErrorDomain -16849"])
        #expect(told(.error).first?.recovered == true)
    }

    @Test func whileTheAppLoadsAgainItWaitsAndTheErrorItStopsOnEndsThat() async {
        await watch()
        h.player.readyOnLoad = false
        let failure = PlayerFailure(kind: .network, detail: "offline", fault: fault)
        h.player.fail(failure)
        await h.run()
        await h.advance(3_000)
        h.player.ready()
        await h.run()
        await h.advance(10_000)
        // Told at once, with the report that says the picture waits: whether it was got past wasn't known.
        #expect(told(.error).map(\.recovered) == [nil])
        #expect(told(.waited).map(\.tookMs) == [3_000])
        h.gateway.reports = []
        h.player.fail(failure)
        await h.run()
        await h.advance(4_000)
        h.player.fail(failure)
        await h.run()
        #expect(h.state.error != nil)
        await h.advance(120_000)
        h.controller.stop()
        await h.run()
        #expect(told(.waited).map(\.tookMs) == [4_000])
        #expect(told(.error).map(\.recovered) == [nil, false])
    }

    @Test func theServerRefusingTheStreamAgainStopsPlaybackOnTheErrorItWasFor() async {
        await watch()
        h.gateway.answer = { _ in throw APIError(status: 503, message: "Busy.") }
        h.player.fail(PlayerFailure(kind: .network, detail: "offline", fault: fault))
        await h.run()
        #expect(h.state.error == "Busy.")
        h.controller.stop()
        await h.run()
        // A report may have told it as one tried again before the refusal came.
        #expect(Set(told(.error).map(\.code)) == [fault.code])
        #expect(told(.error).filter { $0.recovered == false }.count == 1)
        #expect(told(.error).last?.recovered == false)
    }

    @Test func aPickedQualityIsToldInTheMenusNames() async {
        await watch()
        h.controller.selectQuality(.hd)
        await h.run()
        await h.advance(10_000)
        #expect(told(.quality) == [PlayerLogEvent(.quality, from: "Original", to: "720p", why: "picked in the player")])
    }

    /// Automatic, 15 s in, on a server that asks from the first report and
    /// changes to `step` with the first one from 20 s on: from there no new
    /// stream shows a picture until a test says so.
    private func automatic(to step: StreamQuality, generation: Int64? = 9, message: String? = nil, answer: @escaping (DecisionRequest) throws -> PlaybackDecision) async -> Harness {
        let level = generation == nil ? 3 : 24
        let h = Harness(quality: .auto, servers: TestServers(baseURL: url("http://srv"), local: nil, apiLevel: level), level: level)
        var stepped = false
        h.gateway.reply = { r in
            guard !stepped, r.positionMs >= 20_000 else { return ProgressReply(completed: false, wantsEvents: true) }
            stepped = true
            return ProgressReply(completed: false, lowerTo: step, lowerMessage: message, switchGeneration: generation, wantsEvents: true)
        }
        await h.start(PlayRequest(fileID: 1, startMs: 0, title: "Harbor Lights"), answer: answer)
        h.player.autoFrame = false
        await h.advance(15_000)
        return h
    }

    private func qualities(_ h: Harness) -> [[String?]] { told(.quality, by: h).map { [$0.from, $0.to, $0.why] } }

    @Test func automaticsStepIsToldWithTheServersWordsAndGoingBackWithWhy() async {
        let h = await automatic(to: .hd, message: "Lowered to 720p for your connection.") { decision(autoStep: $0.switchGeneration == nil ? .original : .hd) }
        await h.advance(10_000)
        h.player.fail(PlayerFailure(kind: .decoder, detail: "refused", fault: fault))
        await h.run()
        await h.advance(20_000)
        #expect(qualities(h) == [["Original", "720p", "Lowered to 720p for your connection."], ["720p", "Original", "the new stream failed"]])
        #expect(told(.error, by: h).map(\.code) == [fault.code])
        await h.release()
    }

    /// Before the switches a report acknowledges: the step comes with no number.
    @Test func anOlderServersStepIsToldWithWhyToo() async {
        let h = await automatic(to: .hd, generation: nil) { decision(autoStep: $0.startMs == 0 ? .original : .hd) }
        await h.advance(20_000)
        #expect(qualities(h) == [["Original", "720p", "Lowered to 720p for your connection."]])
        await h.release()
    }

    @Test func goingBackForAnotherSoundIsNoFailure() async {
        let h = await automatic(to: .hd) { decision(sessionID: $0.switchGeneration == nil ? "s1" : "s2", autoStep: $0.switchGeneration == nil ? .original : .hd) }
        await h.advance(10_000)
        // The new stream hasn't shown a picture yet.
        h.controller.selectAudio(2)
        await h.run()
        await h.advance(10_000)
        #expect(qualities(h) == [["Original", "720p", "Lowered to 720p for your connection."], ["720p", "Original", nil]])
        await h.release()
    }

    /// A reason is the step's it was for: refused, that step took it with it.
    @Test func aStepTheServerRefusedLeavesNoReasonBehind() async {
        let h = await automatic(to: .sd) { r in
            if r.switchGeneration != nil { throw APIError(status: 503, message: "Busy.") }
            return decision(autoStep: r.audioIndex == 2 ? .original : .hd)
        }
        await h.advance(10_000)
        #expect(h.state.autoStep == .hd)
        h.controller.selectAudio(2)
        await h.run()
        await h.advance(10_000)
        #expect(qualities(h) == [["720p", "Original", nil]])
        await h.release()
    }

    @Test func aStepAnotherPickOvertakesLeavesNoReasonBehind() async {
        for generation in [9, nil] as [Int64?] {
            let h = await automatic(to: .sd, generation: generation) { decision(autoStep: $0.audioIndex == 2 ? .original : .hd) }
            var hold: CheckedContinuation<Void, Never>?
            h.gateway.deciding = { _ in await withCheckedContinuation { hold = $0 } }
            await h.clock.advance(by: 6_000) { for _ in 0..<5 { await Task.yield() } }
            h.gateway.deciding = nil
            #expect(hold != nil)
            h.controller.selectAudio(2)
            hold?.resume()
            await h.run()
            await h.advance(10_000)
            #expect(qualities(h) == [["720p", "Original", nil]])
            await h.release()
        }
    }

    /// What played as the ask came is known at once, so a change made the moment after is one.
    @Test func aTrackChangedRightAfterTheAskIsAChange() async {
        await h.start(decision(subtitles: [textSub("s3")]))
        await h.advance(5_000)
        h.gateway.reply = { [asks] _ in asks }
        h.gateway.holdReports = true
        await held(10_000)
        h.gateway.releaseReports()
        for _ in 0..<50 { await Task.yield() }
        #expect(h.player.retries != nil)
        h.controller.selectSubtitle("s3")
        await h.run()
        await h.advance(20_000)
        #expect(told(.track).map(\.to) == ["Sub s3"])
    }

    @Test func tracksAreToldAsTheMenusSayThem() async {
        await watch(decision(subtitles: [textSub("s3")]))
        h.gateway.answer = { decision(subtitles: [textSub("s3")], selectedAudio: $0.audioIndex) }
        h.controller.selectAudio(2)
        h.controller.selectSubtitle("s3")
        await h.run()
        await h.advance(10_000)
        h.controller.selectSubtitle(nil)
        await h.run()
        await h.advance(10_000)
        #expect(told(.track).map { [$0.track?.rawValue, $0.to] } == [["sound", "English · AAC Stereo · Commentary"], ["subtitles", "Sub s3"], ["subtitles", "off"]])
    }

    @Test func subtitlesAreToldWithTheirFormatAndNotAsOffWhileNoStreamListsThem() async {
        var sub = textSub("s3")
        sub.option.format = "SRT"
        await watch(decision(subtitles: [sub]))
        h.controller.selectSubtitle("s3")
        await h.run()
        await h.advance(10_000)
        #expect(told(.track).map(\.to) == ["Sub s3 · SRT"])
        // The next stream doesn't list them.
        h.gateway.answer = { decision(selectedAudio: $0.audioIndex) }
        h.controller.selectAudio(2)
        await h.run()
        await h.advance(10_000)
        #expect(h.state.selectedSubtitle == "s3")
        #expect(told(.track).map(\.to) == ["Sub s3 · SRT", "English · AAC Stereo · Commentary"])
    }
}
