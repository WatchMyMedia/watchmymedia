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

    private override init() {
        super.init()
        guard Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil else { return }
        // Started once the app knows what the Mac does, so a worker's
        // Sparkle never asks to check.
        let c = SPUStandardUpdaterController(startingUpdater: false, updaterDelegate: self, userDriverDelegate: nil)
        controller = c
        observation = c.updater.observe(\.canCheckForUpdates, options: [.initial, .new]) { [weak self] updater, _ in
            let can = updater.canCheckForUpdates
            MainActor.assumeIsolated { self?.canCheck = can }
        }
    }

    /// For the tests: no Sparkle.
    init(worker: Bool) {
        self.worker = worker
        super.init()
    }

    var isAvailable: Bool { controller != nil && !worker }

    func check() {
        controller?.updater.checkForUpdates()
    }

    /// What the Mac does, and with it whether Sparkle may check.
    func configure(worker: Bool) {
        self.worker = worker
        controller?.startUpdater()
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
