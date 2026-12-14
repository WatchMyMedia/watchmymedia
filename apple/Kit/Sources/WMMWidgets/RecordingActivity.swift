import Foundation
import WMMTopShelf
#if canImport(ActivityKit) && os(iOS)
import ActivityKit
#endif

// A recording's Live Activity on iPhone: the Lock Screen and the Dynamic
// Island while a recording set on this phone runs. Its start and end are
// known when it is set, so it counts down by itself and needs no push and no
// updates: the system redraws it at the programme's end (its stale date) as
// "should have finished", and the app ends it, as Recorded or Didn't record,
// the next time it comes to the front. Like the widgets' snapshot it names
// no server address, image address, token or person: the app words every
// time here, and the link is one the app published.

/// What a recording's Live Activity knows from the start: the recording, the
/// programme's times worded as the app words them, and where a tap goes.
public struct RecordingActivity: Codable, Hashable, Sendable {
    /// The recording's id on its server, to find how it went.
    public var recordingID: String
    /// The server it records on, by its id, never its address.
    public var serverID: String
    /// Whose it is: ``TopShelfOwner/key``, so a sign-out can end it.
    public var owner: String
    public var title: String
    /// "7.1 Lakeside".
    public var channel: String
    /// The programme's start and end, which the bar and the countdown run between.
    public var startsAt: Date
    public var endsAt: Date
    /// "8:00 PM", "9:00 PM" and "8:00 to 9:00 PM", in the phone's clock.
    public var startTime: String
    public var endTime: String
    public var range: String
    /// Recordings, as a link the app published for ``serverID``.
    public var link: URL

    public init(recordingID: String, serverID: String, owner: String, title: String, channel: String,
                startsAt: Date, endsAt: Date, startTime: String, endTime: String, range: String, link: URL) {
        self.recordingID = recordingID; self.serverID = serverID; self.owner = owner
        self.title = title; self.channel = channel; self.startsAt = startsAt; self.endsAt = endsAt
        self.startTime = startTime; self.endTime = endTime; self.range = range; self.link = link
    }

    /// Where a tap goes: Recordings, when the link is one the app publishes.
    public var tapLink: URL? { TopShelfRules.isAppLink(link) ? link : nil }

    /// What changes once the app knows how it went.
    public struct ContentState: Codable, Hashable, Sendable {
        public enum Phase: String, Codable, Sendable {
            /// Still recording, or still to start (a scheduled activity).
            case recording
            case recorded
            /// Recorded with parts missing.
            case partial
            case failed
        }
        public var phase: Phase
        /// Worded by the app: why it didn't record ("The signal dropped"), or
        /// what a partly recorded one is missing ("Missing 9:00–9:28 PM:
        /// started late"); nil when the server didn't say.
        public var reason: String?
        public init(phase: Phase, reason: String? = nil) { self.phase = phase; self.reason = reason }
        public static let recording = ContentState(phase: .recording)
    }
}

#if canImport(ActivityKit) && os(iOS)
extension RecordingActivity: ActivityAttributes {}
#endif

/// What a recording's Live Activity says, on the Lock Screen and in the
/// Dynamic Island, for its state and whether it has gone stale (the
/// programme's end has passed and the app hasn't said how it went).
public struct RecordingActivityContent: Hashable, Sendable {
    /// Its colour and symbol.
    public enum Look: Hashable, Sendable {
        /// Red, the record symbol, the countdown and the bar.
        case recording
        /// Grey, a clock: past the end, how it went not yet known.
        case stale
        /// Orange, a warning.
        case failed
        /// Green, a tick.
        case recorded
    }

    public let look: Look
    /// The Lock Screen's heading: "Recording now", "Should have finished at 9:00 PM", "Didn’t record", "Recorded".
    public let head: String
    /// Under the title: "Ends 9:00 PM", "Open WatchMyMedia to see how it went.", "The signal dropped",
    /// "8:00 to 9:00 PM · in Recordings, ready to watch".
    public let line: String
    /// The expanded island's heading and line, which say staleness their own way.
    public let islandHead: String
    public let islandLine: String
    /// What VoiceOver reads for the whole activity.
    public let label: String

    /// The countdown, the bar and its times show only while recording.
    public var countsDown: Bool { look == .recording }

    public init(_ activity: RecordingActivity, _ state: RecordingActivity.ContentState, isStale: Bool) {
        let a = activity
        switch state.phase {
        case .recording where isStale:
            look = .stale
            head = RecordingActivityWords.shouldHaveFinished(a.endTime)
            line = RecordingActivityWords.seeHowItWent
            islandHead = RecordingActivityWords.recording
            islandLine = "\(head). \(line)"
            label = RecordingActivityWords.staleLabel(a.title, end: a.endTime)
        case .recording:
            look = .recording
            head = RecordingActivityWords.recordingNow
            line = RecordingActivityWords.ends(a.endTime)
            islandHead = head
            islandLine = line
            label = RecordingActivityWords.recordingLabel(a.title, channel: a.channel, end: a.endTime)
        case .failed:
            look = .failed
            head = RecordingActivityWords.didntRecord
            line = state.reason ?? a.range
            islandHead = head
            islandLine = line
            label = RecordingActivityWords.failedLabel(a.title, reason: state.reason)
        case .recorded, .partial:
            look = .recorded
            let partly = state.phase == .partial
            head = partly ? RecordingActivityWords.partlyRecorded : RecordingActivityWords.recorded
            // A part missing is said in place of the programme's times,
            // which would read as though all of it was recorded.
            let missing = partly ? state.reason : nil
            line = missing.map(RecordingActivityWords.inRecordings) ?? RecordingActivityWords.ready(a.range)
            islandHead = head
            islandLine = line
            label = missing.map { RecordingActivityWords.partlyLabel(a.title, missing: $0) }
                ?? RecordingActivityWords.recordedLabel(a.title, range: a.range, partly: partly)
        }
    }
}

/// A recording's Live Activity's words; the times and the reason come worded from the app.
public enum RecordingActivityWords {
    public static let recordingNow = "Recording now"
    public static let recording = "Recording"
    public static let didntRecord = "Didn’t record"
    public static let recorded = "Recorded"
    public static let partlyRecorded = "Partly recorded"
    public static let seeHowItWent = "Open WatchMyMedia to see how it went."
    /// Beside the countdown.
    public static let left = "left"
    /// The compact island's end once the programme's end has passed.
    public static let ended = "Ended"

    static func ends(_ time: String) -> String { "Ends \(time)" }
    static func shouldHaveFinished(_ time: String) -> String { "Should have finished at \(time)" }
    static func ready(_ range: String) -> String { "\(range) · in Recordings, ready to watch" }
    static func inRecordings(_ missing: String) -> String { "\(missing) · in Recordings" }

    static func recordingLabel(_ title: String, channel: String, end: String) -> String {
        "Recording now: \(title) on \(channel), ends at \(end)"
    }
    static func staleLabel(_ title: String, end: String) -> String {
        "\(title) should have finished recording at \(end). \(seeHowItWent)"
    }
    static func failedLabel(_ title: String, reason: String?) -> String {
        guard let reason, let first = reason.first else { return "\(title) didn’t record" }
        return "\(title) didn’t record: \(first.lowercased())\(reason.dropFirst())"
    }
    static func partlyLabel(_ title: String, missing: String) -> String {
        "\(title) partly recorded. \(missing). Ready to watch in Recordings"
    }
    static func recordedLabel(_ title: String, range: String, partly: Bool) -> String {
        "\(title) \(partly ? "partly recorded" : "recorded"), \(range), ready to watch in Recordings"
    }

    /// The alert when a recording set ahead starts: "Recording now", "The Night Market on 7.1 Lakeside".
    public static let alertTitle = recordingNow
    public static func alertBody(_ activity: RecordingActivity) -> String { "\(activity.title) on \(activity.channel)" }
}
