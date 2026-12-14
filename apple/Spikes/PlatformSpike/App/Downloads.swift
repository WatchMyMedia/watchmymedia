import ActivityKit
import AVFoundation
import BackgroundTasks
import UIKit

/// An HLS download through a background AVAssetDownloadURLSession, as the app's
/// SystemDownloadEngine makes, with a Live Activity the app updates whenever it
/// hears of progress, and optionally a continued-processing task that keeps the
/// app running (and shows the system's own progress) until the download ends.
final class Downloads: NSObject, AVAssetDownloadDelegate, @unchecked Sendable {
    static let shared = Downloads()
    static let sessionID = "media.watchmy.spike.app.downloads"
    var backgroundCompletion: (() -> Void)?
    private var session: AVAssetDownloadURLSession?
    @MainActor private var activity: Activity<DownloadAttributes>?
    @MainActor private var lastUpdate = Date.distantPast
    @MainActor private var continuedTask: AnyObject?
    @MainActor private var callbacks = 0

    func reconnect(identifier: String) {
        guard identifier == Self.sessionID, session == nil else { return }
        let config = URLSessionConfiguration.background(withIdentifier: Self.sessionID)
        session = AVAssetDownloadURLSession(configuration: config, assetDownloadDelegate: self, delegateQueue: .main)
    }

    @MainActor func start(continued: Bool) {
        guard let string = Experiments.shared.value(after: "-downloadURL"), let url = URL(string: string) else {
            Log.write("no -downloadURL"); return
        }
        reconnect(identifier: Self.sessionID)
        let config = AVAssetDownloadConfiguration(asset: AVURLAsset(url: url), title: "Harbor Lights")
        let task = session!.makeAssetDownloadTask(downloadConfiguration: config)
        task.resume()
        Log.write("download task \(task.taskIdentifier) resumed (continued=\(continued))")
        // The didLoad delegate callback came late and seldom (iOS 27.2
        // simulator), so sample the task's progress every 2 s, as the app's
        // engine does. It read 0 for a whole HLS download there; check a device.
        // A suspended app's sampling stops with it.
        Task { @MainActor in
            while task.state == .running {
                try? await Task.sleep(for: .seconds(2))
                self.progress(task.progress.fractionCompleted)
            }
        }
        do {
            let content = ActivityContent(state: DownloadAttributes.ContentState(fraction: 0, updatedAt: .now, done: false), staleDate: nil)
            activity = try Activity.request(attributes: DownloadAttributes(title: "Harbor Lights"), content: content, pushType: nil)
            Log.write("download activity requested")
        } catch {
            Log.write("download activity request failed: \(error)")
        }
        if continued { submitContinued() }
    }

    @MainActor private func submitContinued() {
        guard #available(iOS 26.0, *) else { return }
        let id = "media.watchmy.spike.app.download.\(UUID().uuidString.prefix(8))"
        BGTaskScheduler.shared.register(forTaskWithIdentifier: id, using: .main) { task in
            MainActor.assumeIsolated {
                guard let task = task as? BGContinuedProcessingTask else { return }
                Log.write("continued task started: \(task.identifier)")
                task.progress.totalUnitCount = 1000
                task.expirationHandler = {
                    Log.write("continued task EXPIRED at \(task.progress.completedUnitCount)/1000")
                }
                self.continuedTask = task
            }
        }
        let request = BGContinuedProcessingTaskRequest(identifier: id, title: "Downloading Harbor Lights", subtitle: "Starting")
        request.strategy = .fail
        do {
            try BGTaskScheduler.shared.submit(request)
            Log.write("continued task submitted \(id)")
        } catch {
            Log.write("continued task submit failed: \(error)")
        }
    }

    @MainActor private func progress(_ fraction: Double, done: Bool = false) {
        callbacks += 1
        let remaining = UIApplication.shared.backgroundTimeRemaining
        Log.write(String(format: "progress %.1f%% (sample %d, backgroundTimeRemaining %@)", fraction * 100, callbacks,
                         remaining > 1e6 ? "unlimited" : String(format: "%.0fs", remaining)))
        if #available(iOS 26.0, *), let task = continuedTask as? BGContinuedProcessingTask {
            task.progress.completedUnitCount = Int64(fraction * 1000)
            task.updateTitle("Downloading Harbor Lights", subtitle: "\(Int(fraction * 100))% downloaded")
            if done { task.setTaskCompleted(success: true); Log.write("continued task completed"); continuedTask = nil }
        }
        guard let current = activity, done || Date.now.timeIntervalSince(lastUpdate) >= 2 else { return }
        lastUpdate = .now
        let state = DownloadAttributes.ContentState(fraction: fraction, updatedAt: .now, done: done)
        // Activity isn't Sendable; ActivityKit's own calls are safe from any context.
        nonisolated(unsafe) let activity = current
        Task {
            if done {
                await activity.end(ActivityContent(state: state, staleDate: nil), dismissalPolicy: .default)
            } else {
                await activity.update(ActivityContent(state: state, staleDate: nil))
            }
        }
    }

    func urlSession(_ session: URLSession, assetDownloadTask: AVAssetDownloadTask, didLoad timeRange: CMTimeRange,
                    totalTimeRangesLoaded loadedTimeRanges: [NSValue], timeRangeExpectedToLoad: CMTimeRange) {
        let loaded = loadedTimeRanges.reduce(0.0) { $0 + $1.timeRangeValue.duration.seconds }
        let fraction = min(1, loaded / max(1, timeRangeExpectedToLoad.duration.seconds))
        MainActor.assumeIsolated { Log.write(String(format: "didLoad %.1f%%", fraction * 100)) }
    }

    func urlSession(_ session: URLSession, assetDownloadTask: AVAssetDownloadTask, willDownloadTo location: URL) {
        Log.write("will download to \(location.lastPathComponent)")
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        MainActor.assumeIsolated {
            Log.write("download complete, error=\(error.map { "\($0)" } ?? "none")")
            progress(1, done: error == nil)
        }
    }

    func urlSessionDidFinishEvents(forBackgroundURLSession session: URLSession) {
        MainActor.assumeIsolated {
            Log.write("urlSessionDidFinishEvents")
            backgroundCompletion?()
            backgroundCompletion = nil
        }
    }
}
