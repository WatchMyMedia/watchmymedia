import AppKit
import ServiceManagement
import XCTest
@testable import WatchMyMedia

/// The login item and the service as macOS would keep them, recording what
/// the app asks of it.
@MainActor
final class FakeItems: BackgroundItems {
    var app: SMAppService.Status = .notRegistered
    var service: SMAppService.Status = .notRegistered
    /// Whether an administrator allowed the service already, so it runs
    /// as soon as it's registered.
    var allowed = true
    private(set) var calls: [String] = []

    func setApp(_ on: Bool) throws {
        calls.append(on ? "app on" : "app off")
        app = on ? .enabled : .notRegistered
    }

    func registerService() throws {
        calls.append("service on")
        service = allowed ? .enabled : .requiresApproval
        if !allowed { throw CocoaError(.userCancelled) }
    }

    func unregisterService() async throws {
        calls.append("service off")
        service = .notRegistered
    }

    func openLoginItems() { calls.append("login items") }

    func set(_ start: WorkerStart) {
        app = start.opensAtLogin ? .enabled : .notRegistered
        service = start.runsAsService ? .enabled : .notRegistered
    }
}

/// Settings › Starts: each choice, each change between them, and the
/// worker moving between the app and the system service with its key.
@MainActor
final class StartsTests: XCTestCase {
    private var session: URLSession!
    private var harness: WorkerHarness!
    private var items: FakeItems!
    private var servers: [FakeControlServer] = []
    private var asked: [Confirmation] = []
    private var answer = true

    override func setUp() async throws {
        _ = NSApplication.shared
        session = URLSession(configuration: .ephemeral)
        harness = try WorkerHarness(session: session)
        items = FakeItems()
        asked = []
        answer = true
    }

    override func tearDown() async throws {
        session.invalidateAndCancel()
        for server in servers { server.stop() }
        harness.remove()
    }

    private func fake(_ status: FakeStatus) async throws -> FakeControlServer {
        let server = try FakeControlServer(status: status)
        try await server.start()
        servers.append(server)
        return server
    }

    private func model(control: FakeControlServer? = nil) throws -> AppModel {
        try harness.app(role: .worker, control: control, items: items) { [unowned self] question in
            asked.append(question)
            return answer
        }
    }

    private func joined(name: String, maxPlays: Int = 0) -> FakeStatus {
        var status = FakeStatus()
        status.state = "joined"
        status.server = FakeStatus.Server()
        status.name = name
        status.maxPlays = maxPlays
        return status
    }

    private func finding(name: String) -> FakeStatus {
        var status = FakeStatus()
        status.state = "finding"
        status.name = name
        return status
    }

    private let robin = ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587")

    func testStartsIsWhatMacOSRegistered() {
        XCTAssertEqual(WorkerStart.from(app: .notRegistered, service: .notRegistered), .whenOpened)
        XCTAssertEqual(WorkerStart.from(app: .enabled, service: .notRegistered), .atLogin)
        XCTAssertEqual(WorkerStart.from(app: .enabled, service: .enabled), .beforeLogin)
        XCTAssertEqual(WorkerStart.from(app: .notRegistered, service: .requiresApproval), .beforeLogin,
                       "waiting to be allowed is still the choice made")
        XCTAssertEqual(WorkerStart.allCases.map { $0.title(person: "Robin") },
                       ["When I open WatchMyMedia", "When Robin logs in", "Before anyone logs in"])
        XCTAssertEqual(Confirmation.beforeLogin, Confirmation(title: "Run it before anyone logs in?",
            message: "It runs in the background as a system service, so it converts after a restart even when nobody logs in.\n\n"
                + "macOS then asks you to allow it in Login Items, with an administrator's password.\n\n"
                + "After a power cut, a Mac with FileVault still waits for its password at startup.",
            confirm: "Continue"))
    }

    /// Every change from one choice to another registers what the new one
    /// needs and nothing else. Before anyone logs in asks first; the menu
    /// bar app opens at login with it too, to show it.
    func testEachChangeRegistersWhatItNeeds() async throws {
        let expected: [(WorkerStart, WorkerStart, [String])] = [
            (.whenOpened, .atLogin, ["app on"]),
            (.atLogin, .whenOpened, ["app off"]),
            (.whenOpened, .beforeLogin, ["service on", "app on"]),
            (.atLogin, .beforeLogin, ["service on"]),
            (.beforeLogin, .atLogin, ["service off"]),
            (.beforeLogin, .whenOpened, ["service off", "app off"]),
        ]
        for (from, to, calls) in expected {
            harness.remove()
            harness = try WorkerHarness(session: session)
            items = FakeItems()
            items.set(from)
            asked = []
            let app = try model()
            await app.refreshStarts()
            XCTAssertEqual(app.starts, from)
            XCTAssertEqual(app.worker.runsAsService, from.runsAsService)
            await app.setStarts(to)
            XCTAssertEqual(items.calls, calls, "\(from) to \(to)")
            XCTAssertEqual(app.starts, to, "\(from) to \(to)")
            XCTAssertEqual(app.worker.runsAsService, to.runsAsService, "\(from) to \(to)")
            XCTAssertEqual(asked, to == .beforeLogin ? [.beforeLogin] : [], "\(from) to \(to)")
            XCTAssertNil(app.startsFailed)
        }
    }

    func testBeforeLoginCanBeCancelled() async throws {
        items.set(.atLogin)
        let app = try model()
        answer = false
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(asked, [.beforeLogin])
        XCTAssertEqual(items.calls, [])
        XCTAssertEqual(app.starts, .atLogin)
    }

    /// Until an administrator allows the service, the app opens Login
    /// Items and goes on converting itself; once allowed, the service
    /// takes over.
    func testTheServiceWaitsForAnAdministrator() async throws {
        let here = try await fake(joined(name: "Studio"))
        items.set(.atLogin)
        items.allowed = false
        let app = try model(control: here)
        harness.keys.key = "wmo_machine"
        app.worker.choose(robin)
        await eventually(10, "joined here") { app.worker.status?.state == .joined }

        await app.setStarts(.beforeLogin)
        XCTAssertEqual(items.calls, ["service on", "login items"])
        XCTAssertEqual(app.starts, .beforeLogin)
        XCTAssertTrue(app.serviceNeedsApproval)
        XCTAssertNil(app.startsFailed, "needing approval is not a failure")
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(app.worker.status?.state, .joined, "it converts here meanwhile")

        let service = try await fake(finding(name: "Mac"))
        try harness.runService(service)
        items.service = .enabled
        await app.refreshStarts()
        XCTAssertFalse(app.serviceNeedsApproval)
        XCTAssertTrue(app.worker.runsAsService)
        await eventually(10, "the service's program to follow Robin's server") {
            service.requests.contains(#"POST /api/control/server {"address":"http://192.0.2.10:27587","id":"srv-robin"}"#)
        }
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// The service takes over with the key, the identity and the settings
    /// the app's program had: in files only this user reads, the server
    /// sent once it answers, and the Keychain's copy gone once the key is
    /// proved.
    func testTheServiceTakesOverWithTheKeyAndSettings() async throws {
        let here = try await fake(joined(name: "Studio", maxPlays: 3))
        items.set(.atLogin)
        let app = try model(control: here)
        harness.keys.key = "wmo_machine"
        app.worker.choose(robin)
        await eventually(10, "joined here") { app.worker.status?.name == "Studio" }
        try Data(#"{"id":"srv-robin","key":"pinned"}"#.utf8).write(to: harness.folder.appendingPathComponent("server.json"))
        try Data("machine-1".utf8).write(to: harness.folder.appendingPathComponent("machine-id"))

        let service = try await fake(finding(name: "Mac"))
        try harness.runService(service)
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(items.calls, ["service on"])
        XCTAssertTrue(app.worker.runsAsService)
        XCTAssertEqual(app.worker.folder, harness.serviceFolder)
        XCTAssertEqual(app.worker.logURL, harness.root.appendingPathComponent("service.log"))

        let keyFile = WorkerKeyHandoff.keyFile(in: harness.serviceFolder)
        await eventually(10, "the key and the server to reach the service") {
            service.requests.contains(#"POST /api/control/server {"address":"http://192.0.2.10:27587","id":"srv-robin"}"#)
        }
        XCTAssertEqual(try String(contentsOf: keyFile, encoding: .utf8), "wmo_machine")
        // The server's pinned key and the machine's ID go with it, so it
        // joins as the same machine, approved.
        for (name, content) in [("key", "wmo_machine"), ("server.json", #"{"id":"srv-robin","key":"pinned"}"#), ("machine-id", "machine-1")] {
            let file = harness.serviceFolder.appendingPathComponent(name)
            XCTAssertEqual(try String(contentsOf: file, encoding: .utf8), content, name)
            XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: file.path)[.posixPermissions] as? Int, 0o600, name)
        }
        await eventually(10, "the settings the app's program had") {
            service.requests.contains(#"POST /api/control/settings {"maxPlays":3,"name":"Studio"}"#)
        }
        XCTAssertEqual(harness.keys.key, "wmo_machine", "kept until the service proves it")

        service.update { $0.state = "joined"; $0.server = FakeStatus.Server() }
        await eventually(10, "the Keychain's copy to go") { harness.keys.key == nil }
        XCTAssertTrue(app.worker.hasKey)
        XCTAssertTrue(FileManager.default.fileExists(atPath: keyFile.path))

        // Quitting leaves the service converting.
        XCTAssertFalse(QuitRule.asks(role: .worker, converting: 2, updating: false, loggingOut: false,
                                     service: app.worker.runsAsService))
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
        XCTAssertEqual(items.service, .enabled)
    }

    /// Back from the service, the key comes home to the Keychain with the
    /// server's pinned key and the machine's ID, and the app's program
    /// starts with them and the settings the service's had.
    func testBackFromTheServiceBringsTheKeyHome() async throws {
        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(joined(name: "Studio", maxPlays: 2))
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        try Data(#"{"id":"srv-robin","key":"pinned"}"#.utf8).write(to: harness.serviceFolder.appendingPathComponent("server.json"))
        try Data("machine-1".utf8).write(to: harness.serviceFolder.appendingPathComponent("machine-id"))
        try FileManager.default.createDirectory(at: harness.folder, withIntermediateDirectories: true)
        try Data(#"{"id":"srv-old"}"#.utf8).write(to: harness.folder.appendingPathComponent("server.json"))
        let app = try model(control: here)
        XCTAssertTrue(app.worker.runsAsService)
        XCTAssertTrue(app.worker.hasKey)
        app.worker.choose(robin)
        await eventually(10, "the service's status") { app.worker.status?.name == "Studio" }
        XCTAssertFalse(FileManager.default.fileExists(atPath: harness.environmentFile.path), "the app runs no program of its own")

        await app.setStarts(.atLogin)
        XCTAssertEqual(items.calls, ["service off"])
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(harness.keys.key, "wmo_machine")
        XCTAssertFalse(FileManager.default.fileExists(atPath: WorkerKeyHandoff.keyFile(in: harness.serviceFolder).path))
        for (name, content) in [("server.json", #"{"id":"srv-robin","key":"pinned"}"#), ("machine-id", "machine-1")] {
            XCTAssertEqual(try String(contentsOf: harness.folder.appendingPathComponent(name), encoding: .utf8), content,
                           "\(name) comes home too, over the one from before")
        }
        await eventually(10, "the app's program to follow Robin's server") {
            here.requests.contains(#"POST /api/control/server {"address":"http://192.0.2.10:27587","id":"srv-robin"}"#)
        }
        XCTAssertEqual(harness.environment()["WATCHMYMEDIA_WORKER_KEY"], "wmo_machine")
        XCTAssertEqual(harness.environment()["WATCHMYMEDIA_WORKER_NAME"], "Studio")
        await eventually(10, "the settings the service's program had") {
            here.requests.contains(#"POST /api/control/settings {"maxPlays":2,"name":"Studio"}"#)
        }
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Turned off in Login Items, the service stops; the app notices when
    /// it's next active and converts itself, with the key.
    func testTurnedOffInLoginItemsItConvertsHere() async throws {
        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(joined(name: "Studio"))
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "the service's status") { app.worker.status?.state == .joined }

        items.service = .requiresApproval
        await app.refreshStarts()
        XCTAssertEqual(app.starts, .beforeLogin)
        XCTAssertTrue(app.serviceNeedsApproval)
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(harness.keys.key, "wmo_machine")
        await eventually(10, "the app's program") { harness.environment()["WATCHMYMEDIA_WORKER_KEY"] == "wmo_machine" }
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Leaving while the service runs leaves it running, finding, for the
    /// next server; Use as a Server removes it and keeps the key.
    func testLeavingAndUsingAsAServerWithTheService() async throws {
        let service = try await fake(joined(name: "Studio"))
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        let app = try model()
        app.worker.choose(robin)
        await eventually(10, "the service's status") { app.worker.status?.state == .joined }

        await app.worker.leave()
        XCTAssertTrue(service.requests.contains("POST /api/control/leave {}"))
        XCTAssertTrue(app.worker.running, "the service goes on, finding")
        XCTAssertEqual(items.calls, [])
        await eventually(10, "finding") { app.worker.status?.state == .finding }

        try? FileManager.default.removeItem(at: WorkerKeyHandoff.keyFile(in: harness.serviceFolder))
        try WorkerKeyHandoff.write("wmo_other", to: harness.serviceFolder)
        app.useAsServer()
        XCTAssertEqual(asked.last?.title, "Use this Mac as a server?")
        await eventually(10, "the server") { app.role == .server }
        XCTAssertEqual(items.calls, ["service off"])
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(app.starts, .atLogin, "the server opens at login")
        XCTAssertEqual(harness.keys.key, "wmo_other", "kept for when this Mac helps again")
        await withCheckedContinuation { done in app.server.shutdown { done.resume() } }
    }

    /// Leave that couldn't tell the server says so on the next page.
    func testLeavingOfflineSaysSo() async throws {
        var joinedHere = joined(name: "Studio")
        joinedHere.state = "joined"
        let here = try await fake(joinedHere)
        here.leaveError = "left_offline"
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "joined") { app.worker.status?.state == .joined }
        app.leaveServer()
        await eventually(10, "the next server's page") { app.setup.step == .chooseServer }
        XCTAssertEqual(app.setup.leftOffline, LeftOffline(server: "Robin's server", url: URL(string: "http://192.0.2.10:27587")))
        app.setup.join(robin)
        XCTAssertNil(app.setup.leftOffline)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    func testTheKeyFileIsOnlyThisUsers() throws {
        let folder = harness.root.appendingPathComponent("keys")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try WorkerKeyHandoff.write("wmo_machine", to: folder)
        let file = WorkerKeyHandoff.keyFile(in: folder)
        XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: file.path)[.posixPermissions] as? Int, 0o600)
        XCTAssertThrowsError(try WorkerKeyHandoff.write("wmo_other", to: folder), "it never writes over a key")
        XCTAssertEqual(try String(contentsOf: file, encoding: .utf8), "wmo_machine")
    }

    /// The plist launchd runs, which names what the app follows.
    func testTheServicePlist() throws {
        let macos = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: macos.appendingPathComponent("LaunchDaemons/\(SystemBackgroundItems.servicePlist)"))
        let plist = try XCTUnwrap(try PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any])
        XCTAssertEqual((plist["Label"] as? String).map { $0 + ".plist" }, SystemBackgroundItems.servicePlist)
        XCTAssertEqual(plist["BundleProgram"] as? String, "Contents/Helpers/watchmymedia")
        XCTAssertEqual(plist["ProgramArguments"] as? [String], ["watchmymedia", "worker"])
        let env = try XCTUnwrap(plist["EnvironmentVariables"] as? [String: String])
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_DIR"], AppPaths.serviceWorkerData.path)
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_RUN_AS"], "owner", "never converts as root")
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_INSTALL"], "macos-app")
        XCTAssertNil(env["WATCHMYMEDIA_EXIT_ON_STDIN_EOF"], "launchd's stdin is /dev/null")
        XCTAssertEqual(plist["StandardOutPath"] as? String, AppPaths.serviceWorkerLog.path)
        XCTAssertEqual(plist["StandardErrorPath"] as? String, AppPaths.serviceWorkerLog.path)
        let info = try XCTUnwrap(try PropertyListSerialization.propertyList(
            from: Data(contentsOf: macos.appendingPathComponent("Info.plist")), format: nil) as? [String: Any])
        XCTAssertEqual(plist["AssociatedBundleIdentifiers"] as? [String], [try XCTUnwrap(info["CFBundleIdentifier"] as? String)])
    }
}
