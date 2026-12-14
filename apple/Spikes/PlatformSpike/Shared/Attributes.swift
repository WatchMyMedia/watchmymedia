import ActivityKit
import Foundation

/// A recording started from the phone: its start and end are known, so the
/// activity counts down by itself and needs no updates.
struct RecordingAttributes: ActivityAttributes {
    struct ContentState: Codable, Hashable {
        var endsAt: Date
        /// recording, finished or failed: only the app sets the last two, when it next runs.
        var phase: String
    }
    var title: String
    var channel: String
    var startsAt: Date
}

/// A download: progress comes only from the app, whenever it runs.
struct DownloadAttributes: ActivityAttributes {
    struct ContentState: Codable, Hashable {
        var fraction: Double
        var updatedAt: Date
        var done: Bool
    }
    var title: String
}
