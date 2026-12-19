import Foundation
import Observation
import Sparkle

/// When a worker installs a release by itself.
enum UpdatePolicy {
    /// Only the release its server runs, and only with Update automatically
    /// on: a newer one would put it ahead of a server not yet updated, and
    /// leave it taking no plays.
    static func workerInstalls(_ release: String, serverVersion: String?, automatic: Bool) -> Bool {
        guard automatic, let serverVersion else { return false }
        return Versions.compare(release, serverVersion) == 0
    }
}

/// Sparkle, switched on only when the bundle carries a feed URL and public
/// key: build-app.sh writes SUFeedURL and SUPublicEDKey into Info.plist from
/// SPARKLE_FEED_URL and SPARKLE_PUBLIC_KEY. Without them the menu shows no
/// update item and nothing phones home.
///
/// A server checks on Sparkle's schedule and asks before installing. A
/// worker doesn't check by itself: when its server runs a newer release,
/// it looks, and installs that release in the background without asking
/// when it is the newest one.
@MainActor
@Observable
final class Updater: NSObject, SPUUpdaterDelegate {
    static let shared = Updater()

    private(set) var canCheck = false
    /// The release a worker is installing.
    private(set) var installing: String?

    @ObservationIgnored private var controller: SPUStandardUpdaterController?
    @ObservationIgnored private var observation: NSKeyValueObservation?
    @ObservationIgnored private var worker = false
    @ObservationIgnored private var automatic = false
    @ObservationIgnored private var serverVersion: String?
    @ObservationIgnored private let defaults = UserDefaults.standard

    private override init() {
        super.init()
        guard Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil else { return }
        let c = SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: self, userDriverDelegate: nil)
        controller = c
        observation = c.updater.observe(\.canCheckForUpdates, options: [.initial, .new]) { [weak self] updater, _ in
            let can = updater.canCheckForUpdates
            MainActor.assumeIsolated { self?.canCheck = can }
        }
    }

    var isAvailable: Bool { controller != nil }

    func check() {
        controller?.updater.checkForUpdates()
    }

    /// A worker's updates follow its server; a server's are Sparkle's own,
    /// as the person chose them, which a worker keeps for when the Mac is a
    /// server again.
    func configure(worker: Bool, automatic: Bool) {
        self.worker = worker
        self.automatic = automatic
        guard let updater = controller?.updater else { return }
        let kept = "serverChecksForUpdates"
        if worker {
            // Only a server's choice is ever on here: a worker turns it off.
            if updater.automaticallyChecksForUpdates { defaults.set(true, forKey: kept) }
            updater.automaticallyChecksForUpdates = false
            updater.automaticallyDownloadsUpdates = automatic
        } else if defaults.object(forKey: kept) != nil {
            updater.automaticallyChecksForUpdates = defaults.bool(forKey: kept)
            updater.automaticallyDownloadsUpdates = false
            defaults.removeObject(forKey: kept)
        }
    }

    /// The worker's server runs `version`: install it, if it is the newest
    /// release and Update automatically is on.
    func serverRuns(_ version: String) {
        serverVersion = version
        guard worker, automatic, installing == nil, let updater = controller?.updater, !updater.sessionInProgress else { return }
        updater.checkForUpdatesInBackground()
    }

    // MARK: SPUUpdaterDelegate (Sparkle calls these on the main thread)

    nonisolated func updater(_ updater: SPUUpdater, shouldProceedWithUpdate updateItem: SUAppcastItem,
                             updateCheck: SPUUpdateCheck) throws {
        let release = updateItem.displayVersionString
        try MainActor.assumeIsolated {
            guard worker, updateCheck == .updatesInBackground else { return }
            guard UpdatePolicy.workerInstalls(release, serverVersion: serverVersion, automatic: automatic) else {
                throw NSError(domain: "media.watchmy.WatchMyMedia", code: 1, userInfo: [
                    NSLocalizedDescriptionKey: "The newest release isn't the one this Mac's server runs.",
                ])
            }
            installing = release
        }
    }

    nonisolated func updater(_ updater: SPUUpdater, willInstallUpdateOnQuit item: SUAppcastItem,
                             immediateInstallationBlock immediateInstallHandler: @escaping () -> Void) -> Bool {
        MainActor.assumeIsolated {
            guard worker, installing != nil else { return false }
            // A worker installs now and opens again, rather than waiting for
            // a quit that a Mac in a cupboard never sees.
            immediateInstallHandler()
            return true
        }
    }

    nonisolated func updater(_ updater: SPUUpdater, didAbortWithError error: Error) {
        MainActor.assumeIsolated { installing = nil }
    }
}
