import Foundation
import Testing
import WMMWidgets

@Suite struct RecordingActivityContentTests {
    private let activity = RecordingActivity(
        recordingID: "r1", serverID: "srv-1", owner: "owner", title: "The Night Market", channel: "7.1 Lakeside",
        startsAt: Date(timeIntervalSince1970: 1_800_000_000), endsAt: Date(timeIntervalSince1970: 1_800_003_600),
        startTime: "8:00 PM", endTime: "9:00 PM", range: "8:00 to 9:00 PM",
        link: URL(string: "watchmymedia://live-tv/recordings?source=live-activity&server=srv-1")!)

    @Test func whileRecordingItCountsDownToTheEnd() {
        let c = RecordingActivityContent(activity, .recording, isStale: false)
        #expect(c.look == .recording && c.countsDown)
        #expect(c.head == "Recording now")
        #expect(c.line == "Ends 9:00 PM")
        #expect(c.islandHead == "Recording now" && c.islandLine == "Ends 9:00 PM")
        #expect(c.label == "Recording now: The Night Market on 7.1 Lakeside, ends at 9:00 PM")
    }

    @Test func pastItsEndUntilTheAppSaysHowItWent() {
        let c = RecordingActivityContent(activity, .recording, isStale: true)
        #expect(c.look == .stale && !c.countsDown)
        #expect(c.head == "Should have finished at 9:00 PM")
        #expect(c.line == "Open WatchMyMedia to see how it went.")
        #expect(c.islandHead == "Recording")
        #expect(c.islandLine == "Should have finished at 9:00 PM. Open WatchMyMedia to see how it went.")
        #expect(c.label == "The Night Market should have finished recording at 9:00 PM. Open WatchMyMedia to see how it went.")
    }

    @Test func didntRecordWithTheReason() {
        let c = RecordingActivityContent(activity, .init(phase: .failed, reason: "The signal dropped"), isStale: false)
        #expect(c.look == .failed && !c.countsDown)
        #expect(c.head == "Didn’t record")
        #expect(c.line == "The signal dropped")
        #expect(c.label == "The Night Market didn’t record: the signal dropped")
        // Without a reason the line is the programme's times.
        let bare = RecordingActivityContent(activity, .init(phase: .failed), isStale: false)
        #expect(bare.line == "8:00 to 9:00 PM")
        #expect(bare.label == "The Night Market didn’t record")
    }

    @Test func recordedAndReadyInRecordings() {
        let c = RecordingActivityContent(activity, .init(phase: .recorded), isStale: false)
        #expect(c.look == .recorded && !c.countsDown)
        #expect(c.head == "Recorded")
        #expect(c.line == "8:00 to 9:00 PM · in Recordings, ready to watch")
        #expect(c.label == "The Night Market recorded, 8:00 to 9:00 PM, ready to watch in Recordings")
        let partly = RecordingActivityContent(activity, .init(phase: .partial), isStale: false)
        #expect(partly.head == "Partly recorded")
        #expect(partly.label == "The Night Market partly recorded, 8:00 to 9:00 PM, ready to watch in Recordings")
        // With the part missing named, the programme's times would claim too much.
        let late = RecordingActivityContent(activity, .init(phase: .partial, reason: "Missing 8:00–8:28 PM: started late"), isStale: false)
        #expect(late.line == "Missing 8:00–8:28 PM: started late · in Recordings")
        #expect(late.islandLine == late.line)
        #expect(late.label == "The Night Market partly recorded. Missing 8:00–8:28 PM: started late. Ready to watch in Recordings")
    }

    @Test func anEndedActivityIsNeverStale() {
        // The app ends a finished one with no stale date; its words are the outcome's.
        #expect(RecordingActivityContent(activity, .init(phase: .recorded), isStale: true).look == .recorded)
        #expect(RecordingActivityContent(activity, .init(phase: .failed), isStale: true).look == .failed)
    }

    @Test func aTapOpensOnlyALinkTheAppPublished() {
        #expect(activity.tapLink == activity.link)
        var other = activity
        other.link = URL(string: "https://example.com/recordings")!
        #expect(other.tapLink == nil)
    }

    @Test func itsFactsAndStateSurviveTheSystemsCopy() throws {
        let facts = try JSONDecoder().decode(RecordingActivity.self, from: JSONEncoder().encode(activity))
        #expect(facts == activity)
        let state = RecordingActivity.ContentState(phase: .failed, reason: "Not enough free space")
        #expect(try JSONDecoder().decode(RecordingActivity.ContentState.self, from: JSONEncoder().encode(state)) == state)
    }

    @Test func theAlertAtAScheduledStart() {
        #expect(RecordingActivityWords.alertTitle == "Recording now")
        #expect(RecordingActivityWords.alertBody(activity) == "The Night Market on 7.1 Lakeside")
    }
}
