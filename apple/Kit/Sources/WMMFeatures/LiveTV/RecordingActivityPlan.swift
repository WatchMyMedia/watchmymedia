import Foundation
import WMMModel
import WMMTopShelf
import WMMWidgets

/// When a recording's Live Activity starts.
public enum RecordingActivityStart: Hashable, Sendable {
    /// At once: it is recording, or about to.
    case now
    /// When the recording begins (its start less the padding before), for one
    /// set ahead. iOS shows it then by itself, the app not running.
    case at(Date)
}

/// The Live Activity for a recording set on this phone: what it shows from
/// the start and when it starts. Nil for a recording that won't run (a
/// clash, one skipped or cancelled) or whose programme has ended. Its stale
/// date is the programme's end.
public struct RecordingActivityPlan: Hashable, Sendable {
    public var activity: RecordingActivity
    public var start: RecordingActivityStart
    public var staleDate: Date { activity.endsAt }

    public init?(_ recording: LiveRecording, serverID: String, owner: TopShelfOwner, now: Date, clock: LiveClock = .device) {
        guard [.recording, .scheduled].contains(recording.state), recording.end > now else { return nil }
        let begins = recording.start.addingTimeInterval(-Double(recording.padBefore) * 60)
        start = recording.state == .recording || begins <= now ? .now : .at(begins)
        activity = RecordingActivity(
            recordingID: recording.id, serverID: serverID, owner: owner.key, title: recording.title,
            channel: [recording.number, recording.channelName].filter { !$0.isEmpty }.joined(separator: " "),
            startsAt: recording.start, endsAt: recording.end,
            startTime: clock.time(recording.start), endTime: clock.time(recording.end),
            range: liveRangeInWords(recording.start, recording.end, clock: clock),
            link: DeepLink.liveRecordings.url(publishedFor: serverID, source: RecordingActivityPlan.linkSource))
    }

    /// The `source` of the link a tap opens.
    public static let linkSource = "live-activity"
}

/// "8:00 to 9:00 PM", "11:30 PM to 12:30 AM" or "20:00 to 21:00": ``LiveClock/range(_:_:)`` with words for its dash.
public func liveRangeInWords(_ start: Date, _ end: Date, clock: LiveClock = .device) -> String {
    clock.range(start, end).replacingOccurrences(of: "–", with: " to ")
}

/// What the app does with a recording's Live Activity once it has asked the
/// server how the recording is going.
public enum RecordingActivityOutcome: Hashable, Sendable {
    /// Still recording or still to record: leave it.
    case going
    /// Finished: end it with these words, which stay on the Lock Screen a while.
    case finished(RecordingActivity.ContentState)
    /// Cancelled, deleted, a clash or skipped: take it away at once.
    case gone

    /// The outcome for a recording as the server lists it. A partly
    /// recorded one names what is missing, as Recordings does: "Missing
    /// 9:00–9:28 PM: started late", or how many parts when there are several.
    public init(_ recording: LiveRecording, clock: LiveClock = .device) {
        switch recording.state {
        // A state this app doesn't know yet may still be recording.
        case .recording, .scheduled, .unknown: self = .going
        case .done: self = .finished(.init(phase: .recorded))
        case .partial:
            let missing: String? = switch recording.gaps.count {
            case 0: nil
            case 1: liveRecordingGapLine(recording.gaps[0], clock: clock)
            case let n: "Missing \(n) parts"
            }
            self = .finished(.init(phase: .partial, reason: missing))
        case .failed: self = .finished(.init(phase: .failed, reason: liveRecordingReason(recording.reason, finished: true)))
        case .conflict, .skipped, .cancelled, .gone, .deleted: self = .gone
        }
    }
}

/// Asks the server in use how each recording with a Live Activity is going.
@MainActor
public enum RecordingActivityCheck {
    /// The sections a recording can be in, and the pages read of each.
    static let sections: [LiveRecordingSection] = [.now, .upcoming, .conflicts, .recorded]
    static let pageLimit = 5

    /// The outcome for each of `ids` the server answered about. One the
    /// server lists nowhere, when every list was read to its end, is gone
    /// (cancelled, deleted or skipped); none is said for one that may be on
    /// a page not read, or when a list couldn't be had.
    public static func outcomes(for ids: Set<String>, repository: any LiveTVRepository,
                                clock: LiveClock = .device) async -> [String: RecordingActivityOutcome] {
        guard !ids.isEmpty else { return [:] }
        var found: [String: RecordingActivityOutcome] = [:]
        var complete = true
        for section in sections {
            var cursor: String?
            var pages = 0
            repeat {
                guard !Task.isCancelled, let page = try? await repository.recordings(section: section, cursor: cursor) else {
                    complete = false
                    break
                }
                for recording in page.items where ids.contains(recording.id) { found[recording.id] = RecordingActivityOutcome(recording, clock: clock) }
                cursor = page.nextCursor
                pages += 1
            } while cursor != nil && pages < pageLimit && found.count < ids.count
            if cursor != nil && found.count < ids.count { complete = false }
            if found.count == ids.count { break }
        }
        if complete { for id in ids where found[id] == nil { found[id] = .gone } }
        return found
    }
}
