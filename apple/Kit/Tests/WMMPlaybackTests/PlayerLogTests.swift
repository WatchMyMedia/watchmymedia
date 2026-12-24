import Foundation
import Testing
@testable import WMMPlayback
import WMMModel

/// What a player tells the server's log: web/src/lib/play/playerEvents.test.ts,
/// and what AVPlayer says differently.
@MainActor
@Suite struct PlayerLogTests {
    let clock = TestClock()
    let picture = Picture()

    /// The player's own answers: where the picture is, and whether an error is up.
    @MainActor final class Picture {
        var at: Int? = 60_000
        var failed = false
    }

    /// A play whose server has just asked; its first picture was on long ago unless told otherwise.
    private func asked(first: FirstPicture? = nil) throws -> PlayerLog {
        try #require(PlayerLog.heard(nil, wanted: true, told: nil) { make(first: first) })
    }

    private func make(first: FirstPicture? = nil) -> PlayerLog {
        PlayerLog(clock: clock, first: first ?? FirstPicture(onAt: 0), position: { [picture] in picture.at }, failed: { [picture] in picture.failed })
    }

    private func pass(_ ms: Int) async { await clock.advance(by: ms) {} }

    private func told(_ log: PlayerLog, last: Bool = false) -> [PlayerLogEvent]? { log.take(last: last)?.events }

    private func pick(_ log: PlayerLog, _ quality: String) { log.quality(from: "Automatic", to: quality) }

    private let fault = PlayerFault(code: "CoreMediaErrorDomain -12938", message: "HTTP 404: File Not Found")

    // MARK: - When events are sent

    @Test func nothingIsMadeUntilAnAnswerAsks() {
        var made = 0
        let make = { made += 1; return self.make() }
        #expect(PlayerLog.heard(nil, wanted: false, told: nil, make: make) == nil)
        #expect(PlayerLog.heard(nil, wanted: nil, told: nil, make: make) == nil)
        #expect(made == 0)
        let log = PlayerLog.heard(nil, wanted: true, told: nil, make: make)
        #expect(log != nil)
        #expect(PlayerLog.heard(log, wanted: true, told: nil, make: make) === log)
        #expect(made == 1)
    }

    @Test func everyReportHasAListWhileAsked() throws {
        let log = try asked()
        #expect(told(log) == [])
        pick(log, "720p")
        #expect(told(log)?.count == 1)
        #expect(told(log) == [])
    }

    @Test func anAnswerThatNoLongerAsksLetsGoOfEverything() throws {
        let log = try asked()
        pick(log, "720p")
        #expect(PlayerLog.heard(log, wanted: false, told: nil) { make() } == nil)
        #expect(try told(asked()) == [])
    }

    @Test func aReportTakesTwentyTheOldestFirst() async throws {
        let log = try asked()
        for i in 1...45 { pick(log, "\(i)"); await pass(1_000) }
        let sent = (0..<4).map { _ in told(log) ?? [] }
        #expect(sent.map(\.count) == [20, 20, 5, 0])
        #expect(sent.flatMap { $0 }.map(\.to) == (1...45).map { "\($0)" })
    }

    @Test func sixtyAreHeldAndTheNewestIsLeftOut() throws {
        let log = try asked()
        for i in 1...90 { pick(log, "\(i)") }
        #expect((0..<5).flatMap { _ in told(log) ?? [] }.map(\.to) == (1...60).map { "\($0)" })
    }

    @Test func aFailedReportsEventsComeBackAndTheNextGoesWithout() async throws {
        let log = try asked()
        pick(log, "720p")
        await pass(2_000)
        let lost = log.take()
        pick(log, "480p")
        #expect(PlayerLog.heard(log, wanted: nil, told: lost) { make() } === log)
        #expect(log.take() == nil)
        // The plain report's answer asks again.
        #expect(PlayerLog.heard(log, wanted: true, told: nil) { make() } === log)
        await pass(3_000)
        let sent = told(log)
        #expect(sent?.map(\.to) == ["720p", "480p"])
        // How long ago is as of the report that brings them.
        #expect(sent?.map(\.agoMs) == [5_000, 3_000])
    }

    @Test func whatComesBackIsInTheOrderItHappened() async throws {
        let log = try asked()
        var lost: [PlayerLog.Told?] = []
        for i in 1...3 { pick(log, "\(i)"); await pass(1_000); lost.append(log.take()) }
        pick(log, "4")
        for i in [0, 2, 1] { _ = PlayerLog.heard(log, wanted: nil, told: lost[i]) { make() } }
        _ = PlayerLog.heard(log, wanted: true, told: nil) { make() }
        #expect(told(log)?.map(\.to) == ["1", "2", "3", "4"])
    }

    @Test func noMoreThanSixtyAreHeldWhenAReportsComeBack() async throws {
        let log = try asked()
        for i in 1...60 { pick(log, "\(i)") }
        let lost = log.take()
        await pass(1_000)
        for i in 61...80 { pick(log, "\(i)") }
        _ = PlayerLog.heard(log, wanted: nil, told: lost) { make() }
        _ = PlayerLog.heard(log, wanted: true, told: nil) { make() }
        #expect((0..<5).flatMap { _ in told(log) ?? [] }.map(\.to) == (1...60).map { "\($0)" })
    }

    @Test func theChannelThatFollowsBringsTheAskAndNothingElse() throws {
        let log = try asked()
        pick(log, "720p")
        #expect(told(log.next(first: FirstPicture(askedAt: 0))) == [])
        // Not known to be asked still: the next goes without, too.
        _ = PlayerLog.heard(log, wanted: nil, told: nil) { make() }
        #expect(log.next(first: FirstPicture(askedAt: 0)).take() == nil)
    }

    // MARK: - Started

    @Test func startedSaysHowLongTheFirstPictureTookOnce() async throws {
        var first = FirstPicture(askedAt: 0)
        let log = try asked(first: first)
        log.waiting()
        await pass(3_100)
        first.came(at: clock.elapsedMs)
        log.started(first)
        log.started(first)
        log.playing()
        await pass(200)
        #expect(told(log) == [PlayerLogEvent(.started, agoMs: 200, tookMs: 3_100)])
    }

    @Test func startedIsToldWhenTheAskComesJustAfterButNotLongAfter() async throws {
        var first = FirstPicture(askedAt: 0)
        await pass(2_400)
        first.came(at: clock.elapsedMs)
        await pass(14_999)
        #expect(try told(asked(first: first)) == [PlayerLogEvent(.started, agoMs: 14_999, tookMs: 2_400)])
        await pass(1)
        #expect(try told(asked(first: first)) == [])
    }

    @Test func aFirstPictureThatWaitedForSomebodyIsntTimed() async throws {
        var first = FirstPicture(askedAt: 0)
        first.waitedForSomebody()
        let log = try asked(first: first)
        await pass(60_000)
        first.came(at: clock.elapsedMs)
        log.started(first)
        #expect(told(log) == [])
        // Nor is one that was on before: Stay goes back to it.
        #expect(try told(asked(first: FirstPicture(onAt: clock.elapsedMs))) == [])
    }

    // MARK: - Waited

    @Test func aWaitIsToldOnceItEndsAndNotUnderHalfASecond() async throws {
        let log = try asked()
        log.waiting()
        await pass(499)
        log.playing()
        log.waiting()
        picture.at = 61_000
        await pass(300)
        log.waiting() // Still the same one.
        await pass(700)
        #expect(told(log) == [])
        log.playing()
        await pass(50)
        #expect(told(log) == [PlayerLogEvent(.waited, agoMs: 50, tookMs: 1_000, positionMs: 60_000)])
    }

    @Test func noWaitBeginsBeforeTheFirstPicture() async throws {
        let log = try asked(first: FirstPicture(askedAt: 0))
        log.waiting()
        await pass(5_000)
        #expect(told(log, last: true) == [])
    }

    @Test func aWaitAfterAJumpSaysSoUntilThePictureHasMoved() async throws {
        let log = try asked()
        log.jumped(from: 60_000, to: 90_000)
        await pass(100)
        // AVPlayer says where it left until the seek is done.
        log.waiting()
        await pass(2_000)
        picture.at = 90_000
        log.playing()
        await pass(1_000)
        picture.at = 91_000
        log.waiting()
        await pass(800)
        log.playing()
        #expect(told(log)?.filter { $0.kind == .waited }.map { [$0.tookMs, $0.positionMs, $0.afterJump == true ? 1 : 0] } == [[2_000, 90_000, 1], [800, 91_000, 0]])
    }

    @Test func aWaitThatQuickPressesGoOnThroughIsForWhereTheyWentInTheEnd() async throws {
        let log = try asked()
        for (from, to) in [(60_000, 70_000), (70_000, 80_000), (80_000, 90_000)] {
            log.jumped(from: from, to: to)
            log.waiting()
            await pass(300)
        }
        await pass(1_700)
        picture.at = 90_000
        log.playing()
        #expect(told(log)?.last == PlayerLogEvent(.waited, tookMs: 2_600, positionMs: 90_000, afterJump: true))
        // One that began by itself is told where that was.
        await pass(1_000)
        picture.at = 91_000
        log.waiting()
        await pass(700)
        log.jumped(from: 91_000, to: 40_000)
        await pass(700)
        picture.at = 40_000
        log.playing()
        #expect(told(log)?.last == PlayerLogEvent(.waited, tookMs: 1_400, positionMs: 91_000))
    }

    /// Just after `seek`, AVPlayer still says it plays, where it was: that isn't getting there.
    @Test func sayingItPlaysBeforeItGetsThereIsntMoving() async throws {
        let log = try asked()
        log.playing()
        log.jumped(from: 60_000, to: 90_000)
        for at in [60_000, 60_080] {
            picture.at = at
            log.playing()
            await pass(80)
        }
        // Where it went, and standing there.
        picture.at = 90_000
        log.playing()
        log.waiting()
        await pass(1_500)
        log.playing()
        #expect(told(log)?.last == PlayerLogEvent(.waited, tookMs: 1_500, positionMs: 90_000, afterJump: true))
        // Back the way it came, past where it went to: also where it left.
        log.jumped(from: 91_000, to: 40_000)
        picture.at = 91_000
        log.playing()
        await pass(200)
        log.waiting()
        await pass(700)
        log.playing()
        #expect(told(log)?.last?.afterJump == true)
    }

    @Test func thePictureMovingOnFromWhereAJumpWentEndsIt() async throws {
        let log = try asked()
        log.playing()
        log.jumped(from: 60_000, to: 90_000)
        await pass(500)
        picture.at = 90_400
        log.playing()
        await pass(1_000)
        picture.at = 91_400
        log.waiting()
        await pass(900)
        log.playing()
        #expect(told(log)?.last == PlayerLogEvent(.waited, tookMs: 900, positionMs: 91_400))
    }

    /// A tenth of a second past where it went, and no less, is moving there; so is a place a second past where it can have got to.
    @Test func thePictureMovesThereOnceItIsPastWhereTheJumpWent() async throws {
        for (at, after) in [(90_100, true), (90_101, nil), (91_199, nil), (91_200, true)] as [(Int, Bool?)] {
            let log = try asked()
            picture.at = 60_000
            log.jumped(from: 60_000, to: 90_000)
            await pass(200)
            picture.at = at
            log.playing()
            await pass(1_000)
            log.waiting()
            await pass(700)
            #expect(told(log, last: true)?.last?.afterJump == after, "at \(at)")
        }
    }

    /// A player that never says it got there is taken at its word in the end.
    @Test func tenSecondsAfterAJumpThePictureMovesWhereverThePlayerSaysItIs() async throws {
        for (ms, errors) in [(9_999, 1), (10_000, 2)] {
            let log = try asked()
            log.jumped(from: 60_000, to: 90_000)
            log.error(fault, .retried)
            await pass(ms)
            log.playing()
            // The picture moved since, so it is another.
            log.error(fault, .retried)
            #expect(told(log)?.filter { $0.kind == .error }.count == errors)
        }
    }

    @Test func aJumpExplainsAWaitThatBeginsWithinTenSeconds() async throws {
        for (ms, after) in [(9_999, true), (10_000, nil)] as [(Int, Bool?)] {
            let log = try asked()
            log.jumped(from: 60_000, to: 90_000)
            await pass(ms)
            log.waiting()
            await pass(700)
            #expect(told(log, last: true)?.last?.afterJump == after)
        }
    }

    @Test func aWaitEndsWhenPlaybackStopsOnAnErrorAndNoneBeginsUnderOne() async throws {
        let log = try asked()
        log.waiting()
        await pass(2_000)
        log.error(fault, .stopped)
        picture.failed = true
        await pass(1_000)
        log.waiting()
        await pass(300_000)
        #expect(told(log, last: true)?.map(\.tookMs) == [2_000, nil])
        // Asked for again.
        picture.failed = false
        log.waiting()
        await pass(900)
        log.playing()
        #expect(told(log)?.map(\.tookMs) == [900])
    }

    @Test func aWaitEndsAtAPauseAndAtThePlaysLastReport() async throws {
        let log = try asked()
        log.waiting()
        await pass(700)
        log.paused()
        log.waiting()
        await pass(600)
        #expect(told(log, last: true)?.map(\.tookMs) == [700, 600])
    }

    /// A pause and playing on leave nothing of the pause: a wait begins by itself again.
    @Test func playingAgainIsNoPauseAnyMore() async throws {
        let log = try asked()
        log.paused()
        log.playing()
        log.error(fault, .reloaded)
        await pass(2_000)
        log.playing()
        #expect(told(log)?.map(\.tookMs) == [nil, 2_000])
    }

    // MARK: - Jumped

    @Test func pressesUnderASecondApartAreOneJump() async throws {
        for (ms, jumps) in [(999, 1), (1_000, 2)] {
            let log = try asked()
            log.jumped(from: 60_000, to: 70_000)
            await pass(ms)
            log.jumped(from: 70_000, to: 80_000)
            #expect(told(log, last: true)?.count == jumps, "\(ms) ms apart")
        }
    }

    @Test func quickPressesAreOneJumpAndOneThatGoesNowhereIsNone() async throws {
        let log = try asked()
        log.jumped(from: 60_000, to: 60_400)
        await pass(5_000)
        for (from, to) in [(60_000, 70_000), (60_000, 80_000), (80_000, 90_000)] {
            log.jumped(from: from, to: to)
            await pass(300)
        }
        await pass(4_700)
        log.jumped(from: 95_000, to: 20_000)
        await pass(1_000)
        #expect(told(log) == [PlayerLogEvent(.jumped, agoMs: 6_000, positionMs: 60_000, toMs: 90_000), PlayerLogEvent(.jumped, agoMs: 1_000, positionMs: 95_000, toMs: 20_000)])
    }

    @Test func aJumpJustMadeWaitsForTheNextReportUnlessThatWasTheLast() async throws {
        let log = try asked()
        pick(log, "720p")
        log.jumped(from: 60_000, to: 70_000)
        // A seek is reported at once.
        #expect(told(log)?.map(\.kind) == [.quality])
        await pass(300)
        log.jumped(from: 70_000, to: 80_000)
        #expect(told(log) == [])
        await pass(1_000)
        #expect(told(log) == [PlayerLogEvent(.jumped, agoMs: 1_000, positionMs: 60_000, toMs: 80_000)])
        log.jumped(from: 80_000, to: 90_000)
        #expect(told(log, last: true) == [PlayerLogEvent(.jumped, positionMs: 80_000, toMs: 90_000)])
    }

    @Test func aChannelOnlyGoesBackToLiveAndHasNoPlaces() async throws {
        picture.at = nil
        let log = try asked()
        log.jumped()
        log.jumped()
        // Before it waits for live, it goes on saying it plays.
        await pass(400)
        log.playing()
        log.waiting()
        await pass(1_500)
        log.playing()
        #expect(told(log) == [PlayerLogEvent(.jumped, agoMs: 1_900), PlayerLogEvent(.waited, tookMs: 1_500, afterJump: true)])
    }

    // MARK: - Quality and tracks

    @Test func aQualityIsToldWithWhyAndOnlyWhenItChanged() throws {
        let log = try asked()
        log.quality(from: "Automatic", to: "720p", why: PlayerLog.picked)
        log.quality(from: "Original", to: "4K", why: "Raised to 4K for your connection.")
        log.quality(from: "480p", to: "720p")
        log.quality(from: "720p", to: "720p")
        log.quality(from: nil, to: "720p")
        log.quality(from: "720p", to: nil)
        #expect(told(log) == [
            PlayerLogEvent(.quality, from: "Automatic", to: "720p", why: "picked in the player"),
            PlayerLogEvent(.quality, from: "Original", to: "4K", why: "Raised to 4K for your connection."),
            PlayerLogEvent(.quality, from: "480p", to: "720p"),
        ])
    }

    @Test func aTrackIsToldWhenItChangesAndNotWhatThePlayBeganWith() throws {
        let log = try asked()
        log.track(.sound, now: "English · AAC Stereo")
        log.track(.subtitles, now: "off")
        #expect(told(log) == [])
        log.track(.sound, now: "Spanish · AAC Stereo")
        log.track(.sound, now: "Spanish · AAC Stereo")
        // Not known yet: not a change to nothing.
        log.track(.subtitles, now: nil)
        log.track(.subtitles, now: "")
        log.track(.subtitles, now: "English · SRT")
        log.track(.subtitles, now: "off")
        #expect(told(log) == [
            PlayerLogEvent(.track, to: "Spanish · AAC Stereo", track: .sound),
            PlayerLogEvent(.track, to: "English · SRT", track: .subtitles),
            PlayerLogEvent(.track, to: "off", track: .subtitles),
        ])
    }

    @Test func aTrackChosenBeforeTheFirstPictureIsWhatThePlayBeganWith() throws {
        let log = try asked(first: FirstPicture(askedAt: 0))
        log.track(.sound, now: "English · AAC Stereo")
        log.track(.sound, now: "Spanish · AAC Stereo")
        log.started(FirstPicture(onAt: clock.elapsedMs))
        #expect(told(log) == [])
        log.track(.sound, now: "English · AAC Stereo")
        #expect(told(log)?.map(\.to) == ["English · AAC Stereo"])
    }

    // MARK: - Errors

    @Test func anErrorIsThePlayersCodeAndWordsAndWhere() throws {
        let log = try asked()
        log.error(fault, .stopped)
        #expect(told(log) == [PlayerLogEvent(.error, positionMs: 60_000, code: "CoreMediaErrorDomain -12938", message: "HTTP 404: File Not Found", recovered: false)])
    }

    /// AVPlayer says where it left until a seek lands: up to ten seconds after a jump that is where it went.
    @Test func anErrorAfterAJumpIsWhereThatWent() async throws {
        for (from, to) in [(60_000, 90_000), (60_000, 20_000)] {
            for (ms, at) in [(200, to), (9_999, to), (10_000, from)] {
                let log = try asked()
                picture.at = from
                log.jumped(from: from, to: to)
                log.paused()
                await pass(ms)
                log.error(fault, .stopped)
                #expect(told(log)?.last?.positionMs == at, "\(ms) ms after \(from) to \(to)")
            }
        }
        // Once it got there, where it is.
        let log = try asked()
        picture.at = 60_000
        log.jumped(from: 60_000, to: 90_000)
        await pass(3_000)
        picture.at = 92_400
        log.error(fault, .stopped)
        #expect(told(log)?.last?.positionMs == 92_400)
    }

    /// The wait stays where it began by itself, and the error is of where they went meanwhile.
    @Test func anErrorAfterAJumpMadeDuringAWaitIsWhereThatWent() async throws {
        let log = try asked()
        log.playing()
        log.waiting()
        await pass(3_000)
        log.jumped(from: 60_000, to: 200_000)
        await pass(2_000)
        log.error(fault, .stopped)
        #expect(told(log)?.map(\.positionMs) == [60_000, 60_000, 200_000])
        #expect(told(log) == [])
    }

    /// For as long as the picture waits for a jump, that is where an error is: it can be half a minute before the player gives up.
    @Test func anErrorThatEndsALongWaitForAJumpIsWhereThatWent() async throws {
        let log = try asked()
        picture.at = 14_600
        log.jumped(from: 14_600, to: 200_000)
        await pass(100)
        log.waiting()
        await pass(12_000)
        log.error(fault, .retried)
        await pass(18_000)
        log.error(fault, .stopped)
        #expect(told(log) == [
            PlayerLogEvent(.jumped, agoMs: 30_100, positionMs: 14_600, toMs: 200_000),
            PlayerLogEvent(.waited, tookMs: 30_000, positionMs: 200_000, afterJump: true),
            PlayerLogEvent(.error, positionMs: 200_000, code: fault.code, message: fault.message, recovered: false),
        ])
    }

    @Test func anErrorTriedAgainIsToldOnceWithoutRecovered() async throws {
        let log = try asked()
        log.playing()
        for _ in 0..<18 { log.error(fault, .retried); await pass(1_000) }
        #expect(told(log) == [PlayerLogEvent(.error, agoMs: 18_000, positionMs: 60_000, code: fault.code, message: fault.message)])
        log.error(fault, .retried)
        // Playing on with what it has says nothing of it.
        log.playing()
        log.error(fault, .retried)
        #expect(told(log) == [])
    }

    @Test func thePictureMovingAgainIsWhatGetsPastAnError() async throws {
        let log = try asked()
        log.playing()
        log.error(fault, .retried)
        log.waiting()
        await pass(2_000)
        log.playing()
        #expect(told(log)?.map(\.recovered) == [true, nil])
        // From here it is a new one.
        log.error(fault, .retried)
        #expect(told(log)?.map(\.recovered) == [nil])
    }

    @Test func aPauseAndPlayingOnSaysNothingOfAnErrorThePictureNeverStoodStillFor() async throws {
        let log = try asked()
        log.playing()
        log.error(fault, .retried)
        log.paused()
        await pass(2_000)
        log.playing()
        #expect(told(log)?.map(\.recovered) == [nil])
    }

    /// A pause ends what is known of such an error: the same one after it is a line of its own, and so is stopping on that.
    @Test func afterAPauseTheSameErrorIsAnother() async throws {
        for sent in [false, true] {
            let log = try asked()
            log.playing()
            log.error(fault, .retried)
            log.paused()
            await pass(2_000)
            log.playing()
            log.error(fault, .retried)
            let before = sent ? told(log) : nil
            #expect(before?.map(\.recovered) == (sent ? [nil, nil] : nil))
            await pass(1_000)
            log.error(fault, .stopped)
            #expect(told(log)?.map(\.recovered) == (sent ? [false] : [nil, false]))
        }
    }

    /// Got past, an error is over: what playback stops on later isn't that one.
    @Test func givingUpLaterIsntTheErrorThatWasGotPast() async throws {
        let log = try asked()
        log.error(fault, .reloaded)
        await pass(2_000)
        log.playing()
        await pass(60_000)
        log.waiting()
        await pass(1_000)
        log.gaveUp()
        #expect(told(log)?.map(\.kind) == [.error, .waited, .waited])
    }

    @Test func gotPastAfterItsReportFailedAnErrorSaysSoWithTheNext() async throws {
        let log = try asked()
        log.error(fault, .retried)
        log.waiting()
        let lost = log.take()
        await pass(400)
        log.playing()
        _ = PlayerLog.heard(log, wanted: nil, told: lost) { make() }
        _ = PlayerLog.heard(log, wanted: true, told: nil) { make() }
        #expect(told(log)?.map(\.recovered) == [true])
    }

    @Test func jumpingAwayFromAnErrorIsntGettingPastIt() async throws {
        let log = try asked()
        log.error(fault, .retried)
        log.waiting()
        await pass(2_000)
        log.jumped(from: 60_000, to: 5_000)
        await pass(100)
        log.playing()
        #expect(told(log, last: true)?.map(\.recovered) == [nil, nil, nil])
        // Where it went, the same error is another.
        log.error(fault, .retried)
        log.jumped(from: 5_000, to: 90_000)
        log.error(fault, .retried)
        #expect(told(log, last: true)?.map(\.kind) == [.error, .jumped, .error])
    }

    /// The picture waits for where the jump went, and moves with what the player had there: that says nothing of a load it tries again.
    @Test func aWaitForAJumpProvesNothingOfAnError() async throws {
        let log = try asked()
        log.playing()
        log.jumped(from: 60_000, to: 90_000)
        log.waiting()
        log.error(fault, .retried)
        await pass(2_000)
        picture.at = 90_000
        log.playing()
        #expect(told(log, last: true)?.map(\.recovered) == [nil, nil, nil])
        // The same one from here is a new one, and a wait of its own proves it again.
        log.error(fault, .retried)
        log.waiting()
        await pass(2_000)
        log.playing()
        #expect(told(log)?.map(\.recovered) == [true, nil])
    }

    /// Which plays, however it came to stand still.
    @Test func aStreamLoadedAgainIsGotPastAfterAJumpAndAPauseToo() async throws {
        for jumps in [false, true] {
            let log = try asked()
            log.playing()
            if jumps { log.jumped(from: 60_000, to: 90_000) } else { log.paused() }
            log.error(fault, .reloaded)
            await pass(2_000)
            picture.at = 90_000
            log.playing()
            let errors = told(log, last: true)?.filter { $0.kind == .error }
            #expect(errors?.map(\.recovered) == [true])
        }
    }

    @Test func whileTheAppLoadsTheStreamAgainThePictureWaitsAndThenItIsGotPast() async throws {
        let log = try asked()
        log.playing()
        log.error(fault, .reloaded)
        await pass(4_000)
        log.playing()
        #expect(told(log) == [
            PlayerLogEvent(.error, agoMs: 4_000, positionMs: 60_000, code: fault.code, message: fault.message, recovered: true),
            PlayerLogEvent(.waited, tookMs: 4_000, positionMs: 60_000),
        ])
    }

    @Test func loadingAgainUnderAPauseIsNoWait() async throws {
        let log = try asked()
        log.playing()
        log.paused()
        log.error(fault, .reloaded)
        await pass(3_000)
        log.paused()
        #expect(told(log)?.map(\.kind) == [.error])
        log.waiting()
        await pass(1_000)
        log.playing()
        #expect(told(log)?.map(\.tookMs) == [1_000])
    }

    @Test func theFirstPictureGetsPastAnErrorBeforeIt() async throws {
        var first = FirstPicture(askedAt: 0)
        let log = try asked(first: first)
        log.error(fault, .reloaded)
        await pass(1_000)
        first.came(at: clock.elapsedMs)
        log.started(first)
        #expect(told(log)?.map(\.recovered) == [true, nil])
    }

    @Test func anErrorPlaybackStopsOnInTheEndIsToldAsThatOnceUnlessItWasSentBefore() async throws {
        let log = try asked()
        log.error(fault, .retried)
        await pass(9_000)
        log.error(fault, .stopped)
        #expect(told(log)?.map { [$0.recovered == false ? 0 : 1, $0.agoMs] } == [[0, 0]])
        log.error(fault, .reloaded)
        #expect(told(log)?.map(\.recovered) == [nil])
        log.error(fault, .stopped)
        #expect(told(log)?.map(\.recovered) == [false])
    }

    @Test func theAppGivingUpStopsPlaybackOnTheErrorItWasLoadingAgainFor() async throws {
        let log = try asked()
        log.error(PlayerFault(code: "another"), .retried)
        log.error(fault, .reloaded)
        await pass(3_000)
        log.gaveUp()
        let all = told(log)
        #expect(all?.map(\.kind) == [.error, .waited, .error])
        #expect(all?.map(\.recovered) == [nil, nil, false])
        #expect(all?.last?.code == fault.code)
        // Once is enough, and with nothing being loaded again it was no player's error.
        log.gaveUp()
        #expect(told(log) == [])
    }

    @Test func longWordsAreCutBetweenWords() throws {
        let log = try asked()
        let words = String(repeating: "word ", count: 98)
        log.error(PlayerFault(code: "x", message: words + "https://films.example/a/" + String(repeating: "b", count: 400)), .stopped)
        log.error(PlayerFault(code: String(repeating: "y", count: 300), message: String(repeating: "z", count: 900)), .stopped)
        let sent = told(log)
        #expect(sent?.first?.message == String(words.dropLast()))
        #expect(sent?.last.map { [$0.code?.count, $0.message?.count] } == [100, 500])
    }
}
