import Foundation
import Observation
import Sparkle

/// Sparkle, switched on only when the bundle carries a feed URL and public
/// key: build-app.sh writes SUFeedURL and SUPublicEDKey into Info.plist from
/// SPARKLE_FEED_URL and SPARKLE_PUBLIC_KEY. Without them the menu shows no
/// update item and nothing phones home.
///
/// It updates a server, which checks and installs as its person chose: by
/// default Sparkle asks. A worker follows its server's version, down as
/// well as up, which Sparkle never does: there the bundle's installer
/// (WorkerInstaller) moves it, and Sparkle checks nothing, asks nothing
/// and keeps the server's choices for when it is a server again.
@MainActor
@Observable
final class Updater: NSObject, SPUUpdaterDelegate {
    static let shared = Updater()

    private(set) var canCheck = false
    /// Whether the Mac is a worker, which Sparkle leaves alone.
    private(set) var worker = false

    @ObservationIgnored private var controller: SPUStandardUpdaterController?
    @ObservationIgnored private var observation: NSKeyValueObservation?
    /// Stops Sparkle's waiting installer, by its launchd job's label.
    @ObservationIgnored private var stopInstaller: ((String) -> Void)?
    @ObservationIgnored private var installerJob = ""

    private override init() {
        super.init()
        guard Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil else { return }
        // Started once the app knows what the Mac does, so a worker's
        // Sparkle never asks to check.
        let c = SPUStandardUpdaterController(startingUpdater: false, updaterDelegate: self, userDriverDelegate: nil)
        controller = c
        installerJob = Self.installerJob(Bundle.main.bundleIdentifier ?? "")
        stopInstaller = Self.removeJob
        observation = c.updater.observe(\.canCheckForUpdates, options: [.initial, .new]) { [weak self] updater, _ in
            let can = updater.canCheckForUpdates
            MainActor.assumeIsolated { self?.canCheck = can }
        }
    }

    /// For the tests: no Sparkle, and what stops its installer.
    init(worker: Bool, bundleID: String = "", stopInstaller: ((String) -> Void)? = nil) {
        self.worker = worker
        self.stopInstaller = stopInstaller
        installerJob = Self.installerJob(bundleID)
        super.init()
    }

    var isAvailable: Bool { controller != nil && !worker }

    func check() {
        controller?.updater.checkForUpdates()
    }

    /// What the Mac does, and with it whether Sparkle may check.
    func configure(worker: Bool) {
        self.worker = worker
        if worker { stopInstaller?(installerJob) }
        controller?.startUpdater()
    }

    /// Sparkle's installer for an update it downloaded waits, as a launchd
    /// job of this user's, for the app to quit, and installs the update
    /// then; nothing in Sparkle's API takes it back. Sparkle stops an
    /// earlier installer by removing that job, by this label, and so does
    /// a worker, whose version is its server's: a server's update would
    /// otherwise install as the app quits, and a worker started before
    /// anyone logs in would wait for a login to move back.
    static func installerJob(_ bundleID: String) -> String { "\(bundleID)-sparkle-updater" }

    /// `launchctl remove`, as Sparkle's SMJobRemove: the job and its
    /// process go, and a job that isn't there is no error worth telling.
    static let launchctl = (URL(fileURLWithPath: "/bin/launchctl"), "remove")

    private static func removeJob(_ label: String) {
        let process = Process()
        process.executableURL = launchctl.0
        process.arguments = [launchctl.1, label]
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        do { try process.run() } catch { NSLog("updates: stopping Sparkle's installer: %@", error.localizedDescription) }
    }

    /// Why Sparkle may not check now: a worker's version is its server's.
    func refusal() -> NSError? {
        guard worker else { return nil }
        return NSError(domain: "media.watchmy.WatchMyMedia", code: 1, userInfo: [
            NSLocalizedDescriptionKey: "This Mac is a worker: it moves to its server's version by itself.",
        ])
    }

    // MARK: SPUUpdaterDelegate (Sparkle calls these on the main thread)

    nonisolated func updater(_ updater: SPUUpdater, mayPerform updateCheck: SPUUpdateCheck) throws {
        if let refusal = MainActor.assumeIsolated({ refusal() }) { throw refusal }
    }

    nonisolated func updaterShouldPromptForPermissionToCheck(forUpdates updater: SPUUpdater) -> Bool {
        MainActor.assumeIsolated { !worker }
    }
}
