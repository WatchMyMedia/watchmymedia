import Foundation
import Sparkle
import XCTest
@testable import WatchMyMedia

/// The updater as Sparkle calls it: a worker takes its server's release,
/// says why it doesn't have it yet, and looks again until it does.
@MainActor
final class UpdaterTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var looks = 0
    private var sparkle: SPUUpdater!

    override func setUp() async throws {
        suite = "media.watchmy.tests.\(UUID().uuidString)"
        defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        looks = 0
        sparkle = SPUUpdater(hostBundle: .main, applicationBundle: .main,
                             userDriver: SPUStandardUserDriver(hostBundle: .main, delegate: nil), delegate: nil)
    }

    override func tearDown() async throws {
        defaults.removePersistentDomain(forName: suite)
    }

    private func updater(app: String = "3.3.0") -> Updater {
        Updater(defaults: defaults, app: app, wait: { _ in .milliseconds(20) }, look: { [unowned self] in looks += 1 })
    }

    /// An item as an appcast lists it, through Sparkle's dictionary
    /// initializer, called by name: its Swift name is deprecated.
    private func item(_ version: String) -> SUAppcastItem {
        let dictionary: NSDictionary = [
            "title": "WatchMyMedia \(version)",
            "enclosure": ["url": "https://updates.example.invalid/WatchMyMedia-\(version).zip",
                          "sparkle:version": "1", "sparkle:shortVersionString": version, "length": "1"],
        ]
        let made = (SUAppcastItem.self as AnyObject).perform(NSSelectorFromString("alloc"))!.takeUnretainedValue()
        return made.perform(NSSelectorFromString("initWithDictionary:"), with: dictionary)!.takeUnretainedValue() as! SUAppcastItem
    }

    /// An appcast of these releases. Its initializer isn't public, so the
    /// items are set as Sparkle's own parser would leave them.
    private func appcast(_ versions: [String]) -> SUAppcast {
        let appcast = (SUAppcast.self as NSObject.Type).init() as! SUAppcast
        appcast.setValue(versions.map(item), forKey: "items")
        return appcast
    }

    private var noUpdate: NSError { NSError(domain: SUSparkleErrorDomain, code: Int(SUError.noUpdateError.rawValue)) }

    func testAWorkerTakesItsServersReleaseAndLooksAgainUntilItHasIt() async throws {
        let updates = updater()
        let delegate: SPUUpdaterDelegate = updates
        updates.configure(worker: true, automatic: true)
        XCTAssertEqual(looks, 0, "nothing newer to look for")
        updates.serverRuns("3.3.1")
        XCTAssertEqual(looks, 1)
        XCTAssertEqual(updates.progress(toward: "3.3.1"), .looking("3.3.1"))

        // Not in the appcast yet: an empty pick, not the newest.
        let early = delegate.bestValidUpdate?(in: appcast(["3.3.2", "3.3.0"]), for: sparkle)
        XCTAssertNotNil(early, "a worker always picks")
        XCTAssertNotEqual(early?.displayVersionString, "3.3.2")
        XCTAssertEqual(updates.progress(toward: "3.3.1"), .held("3.3.1", .notOut))
        delegate.updater?(sparkle, didFinishUpdateCycleFor: .updatesInBackground, error: noUpdate)
        await eventually(5, "a look later") { self.looks == 2 }

        // Listed now: exactly that release, which installs.
        let picked = try XCTUnwrap(delegate.bestValidUpdate?(in: appcast(["3.3.2", "3.3.1"]), for: sparkle))
        XCTAssertEqual(picked.displayVersionString, "3.3.1")
        // On the updater itself: through the protocol, this throwing
        // optional method crashes Swift 6.4's code generation.
        try updates.updater(sparkle, shouldProceedWithUpdate: picked, updateCheck: .updatesInBackground)
        XCTAssertEqual(updates.progress(toward: "3.3.1"), .installing("3.3.1"))

        // Its download fails: said as failed, and tried again later.
        delegate.updater?(sparkle, failedToDownloadUpdate: picked, error: NSError(domain: NSURLErrorDomain, code: NSURLErrorTimedOut))
        XCTAssertEqual(updates.progress(toward: "3.3.1"), .held("3.3.1", .failed))
        delegate.updater?(sparkle, didFinishUpdateCycleFor: .updatesInBackground, error: NSError(domain: NSURLErrorDomain, code: NSURLErrorTimedOut))
        await eventually(5, "a try later") { self.looks == 3 }

        updates.configure(worker: true, automatic: false)
        XCTAssertEqual(updates.progress(toward: "3.3.1"), .held("3.3.1", .turnedOff))
        delegate.updater?(sparkle, didFinishUpdateCycleFor: .updatesInBackground, error: noUpdate)
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(looks, 3, "turned off, it doesn't look")

        // A server picks as Sparkle does.
        updates.configure(worker: false, automatic: true)
        XCTAssertNil(delegate.bestValidUpdate?(in: appcast(["3.3.2", "3.3.1"]), for: sparkle))
    }

    /// A version that isn't a release this app can install doesn't leave
    /// it looking forever.
    func testAVersionItCantReadIsntLookedFor() {
        let updates = updater()
        updates.configure(worker: true, automatic: true)
        updates.serverRuns("nightly")
        XCTAssertEqual(looks, 0)
        XCTAssertEqual(updates.progress(toward: "nightly"), .held("nightly", .unavailable))
        updates.serverRuns("3.2.9")
        XCTAssertEqual(updates.progress(toward: "3.2.9"), .held("3.2.9", .unavailable), "below the floor")
        XCTAssertEqual(looks, 0)
    }

    func testLookingAgainWaitsLongerUpToAnHour() {
        XCTAssertEqual((0...7).map(Updater.retryDelay(after:)),
                       [60, 120, 240, 480, 960, 1920, 3600, 3600].map { Duration.seconds($0) })
    }
}
