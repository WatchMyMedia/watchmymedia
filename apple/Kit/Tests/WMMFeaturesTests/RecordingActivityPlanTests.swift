import Foundation
import Testing
import WMMFakes
import WMMModel
import WMMTopShelf
import WMMWidgets
@testable import WMMFeatures

@Suite @MainActor struct RecordingActivityPlanTests {
    private let start = Date(timeIntervalSince1970: 1_800_000_000)
    private let owner = TopShelfOwner(serverID: "srv-1", userID: 7)
    private let clock: LiveClock = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "America/New_York")!
        return LiveClock(locale: Locale(identifier: "en_US"), calendar: calendar)
    }()

    private func recording(_ id: String = "r1", state: LiveRecordingState, startsIn minutes: Double = 0, length: Double = 60,
                           padBefore: Int = 1, reason: String? = nil) -> LiveRecording {
        let begins = start.addingTimeInterval(minutes * 60)
        return LiveRecording(id: id, channelID: "ch-7.1", number: "7.1", channelName: "Lakeside", programmeID: "p-\(id)",
                             title: "The Night Market", start: begins, end: begins.addingTimeInterval(length * 60),
                             state: state, reason: reason, padBefore: padBefore)
    }

    @Test func aRecordingRunningNowStartsAtOnceAndGoesStaleAtTheProgrammesEnd() throws {
        let r = recording(state: .recording, startsIn: -22)
        let plan = try #require(RecordingActivityPlan(r, serverID: "srv-1", owner: owner, now: start, clock: clock))
        #expect(plan.start == .now)
        #expect(plan.staleDate == r.end)
        let a = plan.activity
        #expect(a.recordingID == "r1" && a.serverID == "srv-1" && a.owner == owner.key)
        #expect(a.title == "The Night Market" && a.channel == "7.1 Lakeside")
        #expect(a.startsAt == r.start && a.endsAt == r.end)
    }

    @Test func itsTimesAreWordedInThePhonesClock() throws {
        // 1_800_000_000 is 2027-01-15 08:00 UTC, 3:00 AM in New York; the
        // formatter puts a narrow no-break space before AM.
        let plan = try #require(RecordingActivityPlan(recording(state: .recording), serverID: "srv-1", owner: owner, now: start, clock: clock))
        #expect(plan.activity.startTime == "3:00\u{202F}AM")
        #expect(plan.activity.endTime == "4:00\u{202F}AM")
        #expect(plan.activity.range == "3:00 to 4:00\u{202F}AM")
    }

    @Test func aRecordingSetAheadStartsWhenItBeginsRecording() throws {
        let plan = try #require(RecordingActivityPlan(recording(state: .scheduled, startsIn: 90, padBefore: 2), serverID: "srv-1", owner: owner, now: start, clock: clock))
        #expect(plan.start == .at(start.addingTimeInterval(88 * 60)))
        // Within its padding it starts at once.
        let soon = try #require(RecordingActivityPlan(recording(state: .scheduled, startsIn: 1, padBefore: 2), serverID: "srv-1", owner: owner, now: start, clock: clock))
        #expect(soon.start == .now)
    }

    @Test func noActivityForARecordingThatWontRunOrHasEnded() {
        for state in [LiveRecordingState.conflict, .skipped, .cancelled, .gone, .failed, .done, .partial, .deleted, .unknown] {
            #expect(RecordingActivityPlan(recording(state: state), serverID: "srv-1", owner: owner, now: start, clock: clock) == nil)
        }
        #expect(RecordingActivityPlan(recording(state: .recording, startsIn: -61), serverID: "srv-1", owner: owner, now: start, clock: clock) == nil)
    }

    @Test func aTapOpensRecordingsOnlyForItsServerAndNamesNoAddress() throws {
        let plan = try #require(RecordingActivityPlan(recording(state: .recording), serverID: "srv-1", owner: owner, now: start, clock: clock))
        let link = plan.activity.link
        #expect(link.scheme == "watchmymedia")
        #expect(DeepLink.opening(link, signedInServer: "srv-1") == .liveRecordings)
        #expect(DeepLink.opening(link, signedInServer: "srv-2") == nil)
        #expect(link.absoluteString.contains("source=live-activity"))
        #expect(plan.activity.tapLink == link)
        let encoded = String(decoding: try JSONEncoder().encode(plan.activity), as: UTF8.self)
        for leak in ["http", "192.168", "localhost", "token"] { #expect(!encoded.contains(leak)) }
    }

    @Test func anOutcomeFollowsTheRecordingsState() {
        #expect(RecordingActivityOutcome(recording(state: .recording)) == .going)
        #expect(RecordingActivityOutcome(recording(state: .scheduled)) == .going)
        #expect(RecordingActivityOutcome(recording(state: .unknown)) == .going)
        #expect(RecordingActivityOutcome(recording(state: .done)) == .finished(.init(phase: .recorded)))
        #expect(RecordingActivityOutcome(recording(state: .partial)) == .finished(.init(phase: .partial)))
        // A partly recorded one names what is missing, as Recordings does.
        var late = recording(state: .partial)
        late.gaps = [LiveRecordingGap(start: late.start, end: late.start.addingTimeInterval(28 * 60), reason: "started_late")]
        #expect(RecordingActivityOutcome(late, clock: clock) == .finished(.init(phase: .partial, reason: "Missing 3:00–3:28\u{202F}AM: started late")))
        late.gaps.append(LiveRecordingGap(start: late.end.addingTimeInterval(-60), end: late.end, reason: "signal_lost"))
        #expect(RecordingActivityOutcome(late, clock: clock) == .finished(.init(phase: .partial, reason: "Missing 2 parts")))
        #expect(RecordingActivityOutcome(recording(state: .failed, reason: "signal_lost")) == .finished(.init(phase: .failed, reason: "The signal dropped")))
        #expect(RecordingActivityOutcome(recording(state: .failed, reason: "tuners_busy")) == .finished(.init(phase: .failed, reason: "The tuners were busy")))
        // A reason this app doesn't know is left out, as everywhere else.
        #expect(RecordingActivityOutcome(recording(state: .failed, reason: "new_code")) == .finished(.init(phase: .failed)))
        for state in [LiveRecordingState.conflict, .skipped, .cancelled, .gone, .deleted] {
            #expect(RecordingActivityOutcome(recording(state: state)) == .gone)
        }
    }

    private func repository(_ items: [LiveRecording]) async throws -> FakeLiveTVRepository {
        FakeLatency.duration = .zero
        let repository = FakeLiveTVRepository()
        repository.offered = .init(enabled: true, allowed: true, playback: true, guide: true, recording: true, canRecord: true)
        try await repository.refresh()
        repository.recordingItems = items
        return repository
    }

    @Test func theCheckFindsEachRecordingInItsSection() async throws {
        let repo = try await repository([
            recording("now", state: .recording), recording("later", state: .scheduled, startsIn: 120),
            recording("clash", state: .conflict), recording("done", state: .done, startsIn: -90),
            recording("failed", state: .failed, startsIn: -90, reason: "disk_full"),
        ])
        let outcomes = await RecordingActivityCheck.outcomes(for: ["now", "later", "clash", "done", "failed", "cancelled"], repository: repo)
        #expect(outcomes["now"] == .going)
        #expect(outcomes["later"] == .going)
        #expect(outcomes["clash"] == .gone)
        #expect(outcomes["done"] == .finished(.init(phase: .recorded)))
        #expect(outcomes["failed"] == .finished(.init(phase: .failed, reason: "Not enough free space")))
        // Listed nowhere, with every list read: cancelled or deleted.
        #expect(outcomes["cancelled"] == .gone)
    }

    @Test func theCheckReadsLaterPagesButSaysNothingOfOneItCouldntSee() async throws {
        let many = (0..<30).map { recording("u\($0)", state: .scheduled, startsIn: 60 + Double($0) * 60) }
        let repo = try await repository(many)
        // The fakes list 20 a page: the 26th is on the second.
        #expect(await RecordingActivityCheck.outcomes(for: ["u25"], repository: repo)["u25"] == .going)
        // A list that can't be had leaves the rest unsaid, never gone.
        repo.recordingFailure = "The server is busy."
        let outcomes = await RecordingActivityCheck.outcomes(for: ["u25", "missing"], repository: repo)
        #expect(outcomes["missing"] == nil)
    }

    @Test func theCheckAsksNothingWithNoActivities() async throws {
        let repo = try await repository([])
        repo.recordingFailure = "Not asked."
        #expect(await RecordingActivityCheck.outcomes(for: [], repository: repo).isEmpty)
        #expect(repo.recordingFailure == "Not asked.")
    }
}
