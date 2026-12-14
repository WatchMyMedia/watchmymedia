import ActivityKit
import Foundation
import WMMFeatures
import WMMModel
import WMMTopShelf
import WMMWidgets

/// A recording's Live Activity on iPhone (the widget extension draws it,
/// `Widgets/RecordingActivityWidget.swift`). A recording set on this phone
/// starts one: at once when it is recording, or, set ahead, when it begins
/// (iOS 26 and later; earlier, none). Its stale date is the programme's end,
/// and nothing pushes to it. On every return to the app the server is asked
/// how each is going, and a finished one is ended as Recorded or Didn't
/// record with the reason, one that won't happen is taken away, and those of
/// an account no longer signed in go. Stopping a recording here takes its
/// activity away at once. The rules are the Kit's (``RecordingActivityPlan``,
/// ``RecordingActivityOutcome``, ``RecordingActivityCheck``).
@MainActor
enum RecordingActivities {
    /// A recording set or stopped on this phone (``LiveRecordingsStore/onChange``).
    static func changed(_ change: LiveRecordingChange, services: AppServices) {
        switch change {
        case .set(let recording): start(recording, services: services)
        case .cancelled(let id):
            let ids = Set(Activity<RecordingActivity>.activities.filter { $0.attributes.recordingID == id }.map(\.id))
            Task { await takeAway(ids) }
        }
    }

    private static func start(_ recording: LiveRecording, services: AppServices) {
        guard ActivityAuthorizationInfo().areActivitiesEnabled, let owner = Widgets.owner(services),
              !Activity<RecordingActivity>.activities.contains(where: { $0.attributes.recordingID == recording.id && $0.attributes.serverID == owner.serverID }),
              let plan = RecordingActivityPlan(recording, serverID: owner.serverID, owner: owner, now: Date()) else { return }
        let content = ActivityContent(state: RecordingActivity.ContentState.recording, staleDate: plan.staleDate)
        do {
            switch plan.start {
            case .now:
                _ = try Activity.request(attributes: plan.activity, content: content, pushType: nil)
            case .at(let date):
                // A Live Activity that starts later, by itself, came with iOS 26.
                guard #available(iOS 26.0, *) else { return }
                let alert = AlertConfiguration(title: "\(RecordingActivityWords.alertTitle)",
                                               body: "\(RecordingActivityWords.alertBody(plan.activity))", sound: .default)
                _ = try Activity.request(attributes: plan.activity, content: content, pushType: nil,
                                         style: .standard, alertConfiguration: alert, start: date)
            }
        } catch {
            // Live Activities turned off for the app, or too many already: the recording is unaffected.
        }
    }

    /// On every return to the app (and each sign-in): takes away the
    /// activities of an account no longer signed in, then asks the server in
    /// use how its own are going and ends or takes away those it has news of.
    static func check(services: AppServices) async {
        let activities = Activity<RecordingActivity>.activities
        guard !activities.isEmpty else { return }
        let owner = Widgets.owner(services)
        let signedIn = Set(services.servers.saved.filter(\.signedIn).map(\.server.id))
        // Signed out of that server or removed it, or someone else signed in there.
        let others = activities.filter { activity in
            let a = activity.attributes
            return !signedIn.contains(a.serverID) || (a.serverID == owner?.serverID && a.owner != owner?.key)
        }
        await takeAway(Set(others.map(\.id)))
        guard let owner else { return }
        // Activity id to recording id, for the account in use.
        let own = Dictionary(activities.filter { $0.attributes.owner == owner.key }.map { ($0.id, $0.attributes.recordingID) },
                             uniquingKeysWith: { first, _ in first })
        let outcomes = await RecordingActivityCheck.outcomes(for: Set(own.values), repository: services.liveTV)
        // Another account came in while the server was asked: theirs is for the next check.
        guard Widgets.owner(services) == owner else { return }
        var finished: [String: RecordingActivity.ContentState] = [:]
        var gone: Set<String> = []
        for (activityID, recordingID) in own {
            switch outcomes[recordingID] {
            case .finished(let state)?: finished[activityID] = state
            case .gone?: gone.insert(activityID)
            case .going?, nil: break
            }
        }
        await finish(finished)
        await takeAway(gone)
    }

    /// Ends these activities with how they went; the words stay on the Lock Screen a while.
    private nonisolated static func finish(_ states: [String: RecordingActivity.ContentState]) async {
        for activity in Activity<RecordingActivity>.activities {
            guard let state = states[activity.id] else { continue }
            await activity.end(ActivityContent(state: state, staleDate: nil), dismissalPolicy: .default)
        }
    }

    /// Takes these activities away at once.
    private nonisolated static func takeAway(_ ids: Set<String>) async {
        guard !ids.isEmpty else { return }
        for activity in Activity<RecordingActivity>.activities where ids.contains(activity.id) {
            await activity.end(nil, dismissalPolicy: .immediate)
        }
    }
}
