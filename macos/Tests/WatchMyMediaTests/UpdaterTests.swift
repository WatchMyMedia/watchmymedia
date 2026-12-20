import Foundation
import Sparkle
import XCTest
@testable import WatchMyMedia

/// Sparkle as it updates a server, and leaves a worker alone: a worker
/// follows its server's version, down too, through the bundle's installer.
@MainActor
final class UpdaterTests: XCTestCase {
    private var sparkle: SPUUpdater!

    override func setUp() async throws {
        sparkle = SPUUpdater(hostBundle: .main, applicationBundle: .main,
                             userDriver: SPUStandardUserDriver(hostBundle: .main, delegate: nil), delegate: nil)
    }

    /// As Sparkle asks, by its delegate's selectors: a name of our own
    /// would never be called.
    private func mayCheck(_ updater: Updater, _ check: SPUUpdateCheck) -> Bool {
        XCTAssertTrue(updater.responds(to: #selector(SPUUpdaterDelegate.updater(_:mayPerform:))))
        XCTAssertTrue(updater.responds(to: #selector(SPUUpdaterDelegate.updaterShouldPromptForPermissionToCheck(forUpdates:))))
        do {
            try updater.updater(sparkle, mayPerform: check)
            return true
        } catch {
            return false
        }
    }

    func testAWorkersSparkleChecksNothingAndAsksNothing() {
        let worker = Updater(worker: true)
        for check in [SPUUpdateCheck.updates, .updatesInBackground, .updateInformation] {
            XCTAssertFalse(mayCheck(worker, check), "a worker's version is its server's")
        }
        XCTAssertEqual(worker.updaterShouldPromptForPermissionToCheck(forUpdates: sparkle), false)
        XCTAssertFalse(worker.isAvailable, "no Check for Updates… for a worker")
    }

    /// An update Sparkle downloaded while the Mac was a server waits to
    /// install as the app quits; a worker stops it, by the label Sparkle
    /// gives its installer's job (as its own binary has it). A server
    /// leaves it be.
    func testAWorkerStopsAnUpdateWaitingForTheAppToQuit() throws {
        var stopped: [String] = []
        let updater = Updater(worker: false, bundleID: "media.watchmy.WatchMyMedia") { stopped.append($0) }
        updater.configure(worker: false)
        XCTAssertEqual(stopped, [])
        updater.configure(worker: true)
        XCTAssertEqual(stopped, ["media.watchmy.WatchMyMedia-sparkle-updater"])

        let sparkle = try Data(contentsOf: XCTUnwrap(Bundle(for: SPUUpdater.self).executableURL))
        XCTAssertNotNil(sparkle.range(of: Data(Updater.installerJob("%@").utf8)), "Sparkle's own label")
        XCTAssertEqual(Updater.launchctl.0.path, "/bin/launchctl")
        XCTAssertEqual(Updater.launchctl.1, "remove")

        // With Sparkle on, the app's own updater does it: it has no feed in
        // the tests, so its source says so.
        let source = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../Sources/WatchMyMedia/Updater.swift"), encoding: .utf8)
        XCTAssertTrue(source.contains("""
                controller = c
                installerJob = Self.installerJob(Bundle.main.bundleIdentifier ?? "")
                stopInstaller = Self.removeJob
        """))
    }

    func testAServersSparkleIsAsOnMain() {
        let server = Updater(worker: false)
        for check in [SPUUpdateCheck.updates, .updatesInBackground, .updateInformation] {
            XCTAssertTrue(mayCheck(server, check))
        }
        XCTAssertEqual(server.updaterShouldPromptForPermissionToCheck(forUpdates: sparkle), true)
        server.configure(worker: true)
        XCTAssertFalse(mayCheck(server, .updatesInBackground), "a server that becomes a worker")
        server.configure(worker: false)
        XCTAssertTrue(mayCheck(server, .updatesInBackground), "and a server again")
    }
}
