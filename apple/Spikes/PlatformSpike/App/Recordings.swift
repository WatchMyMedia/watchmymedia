import ActivityKit
import Foundation

/// A recording's Live Activity: the end is known, so it counts down by itself.
/// Its stale date is the programme's end; the app ends it the next time it runs.
@MainActor
enum Recordings {
    static func start(in seconds: Double, length: Double) {
        let startsAt = Date.now.addingTimeInterval(seconds)
        let endsAt = startsAt.addingTimeInterval(length)
        let attributes = RecordingAttributes(title: "The Lighthouse Keeper", channel: "22.1 Cedar Sports", startsAt: startsAt)
        let content = ActivityContent(state: RecordingAttributes.ContentState(endsAt: endsAt, phase: "recording"), staleDate: endsAt)
        do {
            let activity: Activity<RecordingAttributes>
            if seconds > 0 {
                guard #available(iOS 26.0, *) else { Log.write("scheduling needs iOS 26"); return }
                let alert = AlertConfiguration(title: "Recording started", body: "The Lighthouse Keeper on 22.1", sound: .default)
                activity = try Activity.request(attributes: attributes, content: content, pushType: nil, style: .standard, alertConfiguration: alert, start: startsAt)
            } else {
                activity = try Activity.request(attributes: attributes, content: content, pushType: nil)
            }
            Log.write("recording activity \(activity.id) requested: state=\(activity.activityState) starts \(startsAt.formatted(date: .omitted, time: .standard)) ends \(endsAt.formatted(date: .omitted, time: .standard))")
            Task {
                for await state in activity.activityStateUpdates {
                    Log.write("recording activity \(activity.id.prefix(8)) state -> \(state)")
                }
            }
        } catch {
            Log.write("recording activity request failed: \(error)")
        }
    }

    static func list() {
        for a in Activity<RecordingAttributes>.activities {
            Log.write("recording activity \(a.id.prefix(8)): state=\(a.activityState) ends=\(a.content.state.endsAt.formatted(date: .omitted, time: .standard)) stale=\(a.content.staleDate?.formatted(date: .omitted, time: .standard) ?? "nil")")
        }
        for a in Activity<DownloadAttributes>.activities {
            Log.write("download activity \(a.id.prefix(8)): state=\(a.activityState) fraction=\(a.content.state.fraction)")
        }
    }

    /// What the app does when it next runs: a recording whose end has passed is
    /// ended with its final words. The real app would first ask the server how
    /// it went (finished or failed).
    static func endFinished() async {
        for a in Activity<RecordingAttributes>.activities where a.content.state.endsAt <= .now {
            let final = RecordingAttributes.ContentState(endsAt: a.content.state.endsAt, phase: "finished")
            await a.end(ActivityContent(state: final, staleDate: nil), dismissalPolicy: .default)
            Log.write("ended finished recording activity \(a.id.prefix(8)) (was \(a.activityState))")
        }
    }
}
