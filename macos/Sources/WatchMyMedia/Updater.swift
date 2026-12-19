import Foundation
import Observation
import Sparkle

/// When a worker installs a release by itself.
enum UpdatePolicy {
    /// Only the very release its server runs, a beta's included, and only
    /// with Update automatically on: a newer one would put it ahead of a
    /// server not yet updated, and leave it taking no plays.
    static func workerInstalls(_ release: String, serverVersion: String?, automatic: Bool) -> Bool {
        guard automatic, let serverVersion else { return false }
        return Versions.same(release, serverVersion)
    }

    /// Which of the releases offered a worker installs: its server's, when
    /// that is newer than this app. Sparkle would pick the newest.
    static func release(among offered: [String], serverVersion: String?, automatic: Bool,
                        app: String = Versions.app) -> Int? {
        guard let serverVersion, Versions.compare(serverVersion, app) == 1 else { return nil }
        return offered.firstIndex { workerInstalls($0, serverVersion: serverVersion, automatic: automatic) }
    }

    /// The appcast's channels a worker looks in: a server on a beta has it
    /// look among the betas too.
    static func channels(serverVersion: String?) -> Set<String> {
        serverVersion.map(Versions.isPreRelease) == true ? ["beta"] : []
    }
}

/// Sparkle's two choices, check and install in the background, which the
/// bundle leaves unset: a server keeps Sparkle's own question and its
/// person's answer. A worker has both follow Update automatically, and its
/// server's choices are kept, absent ones included, for when it is a
/// server again.
struct UpdateChoices {
    static let checks = "SUEnableAutomaticChecks"
    static let installs = "SUAutomaticallyUpdate"
    private static let kept = "serverUpdateChoices"
    let defaults: UserDefaults

    func worker(automatic: Bool) {
        if defaults.object(forKey: Self.kept) == nil {
            var kept: [String: Bool] = [:]
            for key in [Self.checks, Self.installs] {
                if let choice = defaults.object(forKey: key) as? Bool { kept[key] = choice }
            }
            defaults.set(kept, forKey: Self.kept)
        }
        defaults.set(automatic, forKey: Self.checks)
        defaults.set(automatic, forKey: Self.installs)
    }

    func server() {
        guard let kept = defaults.dictionary(forKey: Self.kept) as? [String: Bool] else { return }
        for key in [Self.checks, Self.installs] {
            if let choice = kept[key] { defaults.set(choice, forKey: key) } else { defaults.removeObject(forKey: key) }
        }
        defaults.removeObject(forKey: Self.kept)
    }
}

/// Where a worker is with the release its server runs, for the menu and
/// setup to say.
enum UpdateProgress: Equatable {
    /// Sparkle is getting and installing it.
    case installing(String)
    /// Sparkle is looking for it in the appcast.
    case looking(String)
    /// This Mac can't get it by itself: no appcast offers it, Update
    /// automatically is off, or the build has no appcast.
    case unavailable(String)
}

/// Sparkle, switched on only when the bundle carries a feed URL and public
/// key: build-app.sh writes SUFeedURL and SUPublicEDKey into Info.plist from
/// SPARKLE_FEED_URL and SPARKLE_PUBLIC_KEY. Without them the menu shows no
/// update item and nothing phones home.
///
/// A server checks and installs as its person chose: by default it checks
/// on Sparkle's schedule and asks before installing. A worker with Update
/// automatically on checks, and when its server runs a newer release,
/// installs exactly that one in the background without asking, never a
/// newer one.
@MainActor
@Observable
final class Updater: NSObject, SPUUpdaterDelegate {
    static let shared = Updater()

    private(set) var canCheck = false
    /// The release a worker is installing.
    private(set) var installing: String?
    /// The server's release, when the appcast last offered no item of it.
    private(set) var missing: String?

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
        let choices = UpdateChoices(defaults: defaults)
        if worker { choices.worker(automatic: automatic) } else { choices.server() }
        // Sparkle reads both from the defaults; its schedule starts again.
        updater.resetUpdateCycleAfterShortDelay()
    }

    /// The worker's server runs `version`: install that release, if Update
    /// automatically is on.
    func serverRuns(_ version: String) {
        if version != serverVersion { missing = nil }
        serverVersion = version
        guard worker, automatic, installing == nil, let updater = controller?.updater, !updater.sessionInProgress else { return }
        updater.checkForUpdatesInBackground()
    }

    /// Where this Mac is with `version`, the release its server runs.
    func progress(toward version: String) -> UpdateProgress {
        if let installing { return .installing(installing) }
        guard worker, automatic, controller != nil, missing != version else { return .unavailable(version) }
        return .looking(version)
    }

    // MARK: SPUUpdaterDelegate (Sparkle calls these on the main thread)

    /// A worker takes its server's release from the appcast, older than the
    /// newest or not, and nothing else; a server leaves the pick to Sparkle.
    nonisolated func bestValidUpdate(in appcast: SUAppcast, for updater: SPUUpdater) -> SUAppcastItem? {
        let items = appcast.items
        let offered = items.map(\.displayVersionString)
        let pick: Int?? = MainActor.assumeIsolated {
            guard worker else { return .none }
            return .some(UpdatePolicy.release(among: offered, serverVersion: serverVersion, automatic: automatic))
        }
        switch pick {
        case .none: return nil
        case .some(let index?): return items[index]
        case .some(nil):
            MainActor.assumeIsolated {
                if let serverVersion, Versions.compare(serverVersion, Versions.app) == 1 { missing = serverVersion }
            }
            return SUAppcastItem.empty()
        }
    }

    /// A worker whose server runs a beta looks among the betas too, for
    /// that very beta; otherwise only the default channel's releases.
    nonisolated func allowedChannels(for updater: SPUUpdater) -> Set<String> {
        MainActor.assumeIsolated { worker ? UpdatePolicy.channels(serverVersion: serverVersion) : [] }
    }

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
