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
    /// What macOS says when it doesn't take the app's login item.
    var appRefused: Error?

    func setApp(_ on: Bool) throws {
        calls.append(on ? "app on" : "app off")
        if let appRefused { throw appRefused }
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

    var bundle = URL(fileURLWithPath: "/Applications/WatchMyMedia.app")
    var serviceDefinition: Data? = Data("first".utf8)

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
            // This user chose it before.
            if from.runsAsService { harness.defaults.set("", forKey: AppModel.registeredKey) }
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

    /// A change macOS didn't take says what it still does, and macOS's
    /// reason.
    func testAChangeMacOSRefusedSaysWhatWasKept() async throws {
        struct Refused: LocalizedError { var errorDescription: String? { "Operation not permitted" } }
        items.set(.atLogin)
        items.appRefused = Refused()
        let app = try model()
        await app.refreshStarts()
        await app.setStarts(.whenOpened)
        XCTAssertEqual(app.starts, .atLogin)
        XCTAssertEqual(app.startsFailed,
            "Couldn't change when it starts, so it still starts when \(WorkerStart.person) logs in. macOS said: Operation not permitted.")
        XCTAssertEqual(AppModel.startsFailed(kept: .whenOpened, person: "Robin", macOS: "Not allowed."),
            "Couldn't change when it starts, so it still starts when you open WatchMyMedia. macOS said: Not allowed.")
        XCTAssertEqual(AppModel.startsFailed(kept: .beforeLogin, person: "Robin", macOS: "Not allowed"),
            "Couldn't change when it starts, so it still starts before anyone logs in. macOS said: Not allowed.")
    }

    /// Moving the program while it converts asks first, as Quit does, and
    /// says the plays move; a change that leaves the program where it is
    /// asks nothing.
    func testChangingStartsWhileConvertingAsksFirst() async throws {
        var converting = joined(name: "Studio")
        converting.plays = 2
        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(converting)
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "converting") { app.worker.plays == 2 }

        answer = false
        await app.setStarts(.atLogin)
        XCTAssertEqual(asked, [.startsWhileConverting(plays: 2)])
        XCTAssertEqual(Confirmation.startsWhileConverting(plays: 2), Confirmation(
            title: "Change when it starts while converting 2 plays?",
            message: "They move to another machine as this Mac switches. People watching may see a short pause.",
            confirm: "Change"))
        XCTAssertEqual(items.calls, [])
        XCTAssertEqual(harness.claims.requests, [], "nothing moved")
        XCTAssertTrue(app.worker.runsAsService)
        XCTAssertEqual(app.starts, .beforeLogin)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    func testBeforeLoginWhileConvertingSaysThePlaysMove() async throws {
        var converting = joined(name: "Mac")
        converting.plays = 1
        let here = try await fake(converting)
        items.set(.whenOpened)
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "converting") { app.worker.plays == 1 }

        await app.setStarts(.atLogin)
        XCTAssertEqual(asked, [], "the program stays where it is")
        answer = false
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(asked, [.beforeLogin(converting: 1)])
        XCTAssertTrue(Confirmation.beforeLogin(converting: 1).message.hasSuffix(
            "\n\nThe play it's converting moves to another machine as it switches. People watching may see a short pause."))
        XCTAssertEqual(Confirmation.beforeLogin(converting: 0), .beforeLogin)
        XCTAssertEqual(app.starts, .atLogin)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// The service would run the bundle's program before anyone logs in:
    /// one that fails its check is never registered, asked about or
    /// claimed, and its card says why.
    func testARefusedProgramIsNeverRegisteredAsTheService() async throws {
        items.set(.whenOpened)
        let here = try await fake(joined(name: "Mac"))
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "joined") { app.worker.status?.state == .joined }
        harness.check.refuse(harness.root.appendingPathComponent("watchmymedia"))
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(asked, [])
        XCTAssertFalse(items.calls.contains("service on"), "\(items.calls)")
        XCTAssertEqual(harness.claims.requests, [])
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertNil(app.startsFailed, "the card says why, not Starts")
        XCTAssertEqual(app.worker.programFault, .notOurs(puttingBack: false))
        XCTAssertEqual(app.workerSummary.title, "This copy of WatchMyMedia can't convert", "the menu")
        await eventually(10, "stopped") { !app.worker.running }
    }

    /// While the version before is put back, Quit asks nothing, though the
    /// status last said plays: they move, or the program has stopped.
    func testQuitAsksNothingWhilePuttingBack() async throws {
        var converting = joined(name: "Mac")
        converting.plays = 2
        let here = try await fake(converting)
        items.set(.whenOpened)
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "converting") { app.worker.plays == 2 }
        XCTAssertTrue(app.quitAsks)
        try harness.writeKeptProgram()
        harness.check.refuse(harness.root.appendingPathComponent("watchmymedia"))
        await app.setStarts(.beforeLogin)
        XCTAssertTrue(app.worker.puttingBack)
        XCTAssertEqual(harness.quits, 1)
        XCTAssertEqual(app.worker.plays, 2, "as the status last said")
        XCTAssertFalse(app.quitAsks)
    }

    /// Try Now with the service: the app can't start its program, so it
    /// asks it to follow its server again, which an unjoined program
    /// takes as trying now. The app's own program doesn't start.
    func testTryNowAsksTheServiceToTryAgain() async throws {
        var failing = finding(name: "Studio")
        failing.error = "unreachable"
        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(failing)
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "the service's status") { app.worker.status?.name == "Studio" }
        let follows = { service.requests.filter { $0.hasPrefix("POST /api/control/server") } }
        let before = follows().count

        app.worker.restart()
        await eventually(10, "asked to try again") { follows().count > before }
        XCTAssertEqual(follows().last, #"POST /api/control/server {"address":"http://192.0.2.10:27587","id":"srv-robin"}"#)
        XCTAssertTrue(app.worker.runsAsService)
        XCTAssertNil(app.worker.actionFailed)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Choosing one of two machines that announce the server this Mac
    /// follows sends its address, though its id is the one followed.
    func testChoosingOneOfTwoMachinesSendsItsAddress() async throws {
        var twins = joined(name: "Studio")
        twins.state = "finding"
        var copy = FakeStatus.Server()
        copy.address = "http://192.0.2.11:27587"
        twins.servers = [FakeStatus.Server(), copy]
        let here = try await fake(twins)
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "the two") { app.worker.status?.twins.count == 2 }
        let follows = { here.requests.filter { $0.hasPrefix("POST /api/control/server") } }
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server (2)", address: "http://192.0.2.11:27587"))
        await eventually(10, "the one chosen") {
            follows().last == #"POST /api/control/server {"address":"http://192.0.2.11:27587","id":"srv-robin"}"#
        }
        XCTAssertNil(harness.keys.key)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// VoiceOver hears the worker's state on the menu bar icon, as the
    /// menu's first line says it; a server's icon is the app's name.
    func testTheMenuBarIconSaysTheWorkersState() async throws {
        let here = try await fake(joined(name: "Studio"))
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "joined") { app.worker.status?.state == .joined }
        XCTAssertEqual(app.menuBarLabel, "WatchMyMedia, Ready to convert")
        here.update { $0.plays = 2 }
        await eventually(10, "converting") { app.worker.plays == 2 }
        XCTAssertEqual(app.menuBarLabel, "WatchMyMedia, Converting 2 plays")
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
        let server = try harness.app(role: .server, control: nil, items: items) { _ in true }
        XCTAssertEqual(server.menuBarLabel, "WatchMyMedia")
    }

    /// Leave counts as told only when the program says so.
    func testALeaveReplyWithNothingIsNotTold() async throws {
        let here = try await fake(joined(name: "Studio"))
        here.leaveSaysNothing = true
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "joined") { app.worker.status?.state == .joined }
        let told = await app.worker.leave()
        XCTAssertFalse(told, "a reply that says nothing isn't the server told")
    }

    /// A server that removed or turned this Mac away sends nothing until
    /// someone acts, so Keep awake doesn't hold the Mac up for it.
    func testKeepAwakeIsNotHeldForAServerThatTurnedThisMacAway() async throws {
        let here = try await fake(joined(name: "Studio"))
        let app = try model(control: here)
        app.worker.onPower = { true }
        app.worker.keepAwake = true
        app.worker.choose(robin)
        await eventually(10, "joined") { app.worker.status?.state == .joined }
        XCTAssertTrue(app.worker.wantsAwake)
        for state in ["removed", "turned_away"] {
            here.update { $0.state = state }
            await eventually(10, state) { app.worker.status?.state.rawValue == state }
            XCTAssertFalse(app.worker.wantsAwake, state)
        }
        here.update { $0.state = "joined" }
        await eventually(10, "joined again") { app.worker.status?.state == .joined }
        XCTAssertTrue(app.worker.wantsAwake)
        app.worker.keepAwake = false
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Plays at once offers what every app and the server's page offer,
    /// case by case as the server's file lists them.
    func testPlaysAtOnceOffersWhatEveryAppOffers() throws {
        struct Cases: Decodable {
            struct Case: Decodable {
                struct Choice: Decodable { var value: Int; var label: String }
                var what: String
                var measured: Int
                var current: Int
                var choices: [Choice]
            }
            var most: Int
            var cases: [Case]
        }
        let file = try JSONDecoder().decode(Cases.self, from: serverTestdata("plays-choices.json"))
        XCTAssertEqual(file.most, WorkerSettingsChange.maxPlaysRange.upperBound)
        XCTAssertFalse(file.cases.isEmpty)
        for test in file.cases {
            let choices = WorkerSettingsChange.playsChoices(measured: test.measured, current: test.current)
            XCTAssertEqual(choices, test.choices.map { WorkerSettingsChange.PlaysChoice(plays: $0.value, label: $0.label) }, test.what)
            XCTAssertTrue(choices.contains { $0.plays == test.current }, "\(test.what): the setting is one of them")
        }
        // Settings lists them, and nothing else.
        let settings = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/WatchMyMedia/SettingsWindow.swift"), encoding: .utf8)
        XCTAssertTrue(settings.contains("WorkerSettingsChange.playsChoices(measured: status?.measuredPlays ?? 0, current: status?.maxPlays ?? 0)"))
        XCTAssertTrue(settings.contains("Text(choice.label).tag(choice.plays)"))
        XCTAssertFalse(settings.contains("maxPlaysRange"))
    }

    /// Plays at once is what the server takes: automatic (0) to 16.
    func testPlaysAtOnceStayWithinWhatTheServerTakes() async throws {
        XCTAssertEqual(WorkerSettingsChange.maxPlaysRange, 0...16)
        let here = try await fake(joined(name: "Studio"))
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "joined") { app.worker.status?.state == .joined }
        app.worker.setMaxPlays(100)
        await eventually(10, "16") { here.requests.contains(#"POST /api/control/settings {"maxPlays":16}"#) }
        app.worker.setMaxPlays(-3)
        await eventually(10, "automatic") { here.requests.contains(#"POST /api/control/settings {"maxPlays":0}"#) }
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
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

        XCTAssertEqual(app.startsCaption,
                       "Before anyone logs in keeps it converting after a restart, with nobody logged in. macOS asks an administrator to allow it once.")
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(items.calls, ["service on", "login items"])
        XCTAssertEqual(app.starts, .beforeLogin)
        XCTAssertTrue(app.serviceNeedsApproval)
        // Waiting: the asking is the Waiting to be allowed row's.
        XCTAssertEqual(app.startsCaption, "Before anyone logs in keeps it converting after a restart, with nobody logged in.")
        XCTAssertNil(app.startsFailed, "needing approval is not a failure")
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(app.worker.status?.state, .joined, "it converts here meanwhile")

        let service = try await fake(finding(name: "Mac"))
        harness.claims.program = service
        items.service = .enabled
        await app.refreshStarts()
        XCTAssertFalse(app.serviceNeedsApproval)
        XCTAssertEqual(app.startsCaption, "Before anyone logs in keeps it converting after a restart, with nobody logged in.")
        XCTAssertEqual(harness.claims.requests, [.claim], "claimed once allowed")
        XCTAssertEqual(harness.service.ownerID(), getuid())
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
        var studio = joined(name: "Studio", maxPlays: 3)
        studio.autoUpdate = false
        let here = try await fake(studio)
        items.set(.atLogin)
        let app = try model(control: here)
        harness.keys.key = "wmo_machine"
        app.worker.choose(robin)
        await eventually(10, "joined here") { app.worker.status?.name == "Studio" }
        try Data(#"{"id":"srv-robin","key":"pinned"}"#.utf8).write(to: harness.folder.appendingPathComponent("server.json"))
        try Data("machine-1".utf8).write(to: harness.folder.appendingPathComponent("machine-id"))

        let service = try await fake(finding(name: "Mac"))
        harness.claims.program = service
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(items.calls, ["service on"])
        XCTAssertEqual(harness.claims.requests, [.claim])
        XCTAssertTrue(app.worker.runsAsService)
        XCTAssertEqual(app.worker.folder, harness.service.data)
        XCTAssertEqual(app.worker.logURL, harness.service.data.appendingPathComponent("worker.log"))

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
        await eventually(10, "the settings the app's program had, Update automatically off, and Keep awake, which the service holds itself") {
            service.requests.contains(#"POST /api/control/settings {"autoUpdate":false,"keepAwake":true,"maxPlays":3,"name":"Studio"}"#)
        }
        XCTAssertEqual(harness.keys.key, "wmo_machine", "kept until the service proves it")

        service.update { $0.state = "joined"; $0.server = FakeStatus.Server() }
        await eventually(10, "the Keychain's copy to go") { harness.keys.key == nil }
        app.worker.keepAwake = false
        await eventually(10, "Keep awake for the service") {
            service.requests.contains(#"POST /api/control/settings {"keepAwake":false}"#)
        }
        XCTAssertTrue(app.worker.hasKey)
        XCTAssertTrue(FileManager.default.fileExists(atPath: keyFile.path))

        // Quitting leaves the service converting.
        XCTAssertFalse(QuitRule.asks(role: .worker, converting: 2, updating: false, loggingOut: false,
                                     service: app.worker.runsAsService))
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
        XCTAssertEqual(items.service, .enabled)
    }

    /// A reply from the service's program that comes after the app has
    /// moved the worker home (here, to Keep awake, which the app sends on
    /// its first status) is the service's, not the program's that now
    /// runs: it neither takes the settings the app carries home, which
    /// then never reach its own program, nor shows as this Mac's status.
    func testALateReplyFromTheServiceIsLeftBehind() async throws {
        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(joined(name: "Studio", maxPlays: 2))
        service.settingsReplyDelay = 1
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "the service's status") { app.worker.status?.name == "Studio" }
        await eventually(10, "Keep awake sent to the service") {
            service.requests.contains(#"POST /api/control/settings {"keepAwake":true}"#)
        }
        XCTAssertEqual(service.settingsAnswered, 0, "its answer still to come")

        await app.setStarts(.atLogin)
        XCTAssertFalse(app.worker.runsAsService)
        await eventually(10, "the settings the service's program had, sent to the app's") {
            here.requests.contains(#"POST /api/control/settings {"maxPlays":2,"name":"Studio"}"#)
        }
        await eventually(10, "the service's late answer") { service.settingsAnswered == 1 }
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(app.worker.status?.state, .finding, "the app's own program's status, not the service's")
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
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
        XCTAssertEqual(harness.claims.requests, [.release], "released before it's removed")
        XCTAssertNil(harness.service.ownerID())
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
        await eventually(10, "the key on stdin") { self.harness.keyGiven() == "wmo_machine" }
        XCTAssertEqual(harness.environment()["WATCHMYMEDIA_WORKER_NAME"], "Studio")
        await eventually(10, "the settings the service's program had") {
            here.requests.contains(#"POST /api/control/settings {"maxPlays":2,"name":"Studio"}"#)
        }
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Leaving the service never destroys the only key: while the Keychain
    /// can't hold it, the service isn't released and keeps converting, and
    /// Settings says why.
    func testLeavingTheServiceKeepsTheOnlyKey() async throws {
        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(joined(name: "Studio"))
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        harness.keys.failSave = true
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "the service's status") { app.worker.status?.name == "Studio" }

        await app.setStarts(.atLogin)
        XCTAssertTrue(app.worker.runsAsService, "it stays the service")
        XCTAssertEqual(harness.claims.requests, [], "never released")
        XCTAssertFalse(items.calls.contains("service off"))
        XCTAssertEqual(try String(contentsOf: WorkerKeyHandoff.keyFile(in: harness.serviceFolder), encoding: .utf8), "wmo_machine")
        XCTAssertEqual(app.worker.actionFailed,
                       "Couldn't keep this Mac's key in the Keychain, so it goes on converting before anyone logs in.")
        XCTAssertEqual(app.starts, .beforeLogin)
        await eventually(10, "following the service again") { app.worker.answering }

        // Once the Keychain takes it, it moves.
        harness.keys.failSave = false
        await app.setStarts(.atLogin)
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(harness.keys.key, "wmo_machine")
        XCTAssertEqual(harness.claims.requests, [.release])
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// A service that never answers: after its grace the app reads Starts
    /// again, says the service didn't start, and converts here with the
    /// key. It tries the service again later, and goes back once it's up.
    func testAServiceThatNeverAnswersConvertsHere() async throws {
        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(joined(name: "Studio"))
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.claims.claim()
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        harness.serviceGrace = .milliseconds(500)
        harness.serviceRetry = .milliseconds(500)
        let app = try model(control: here)
        app.worker.choose(robin)
        await app.refreshStarts()
        XCTAssertTrue(app.worker.runsAsService)
        harness.claims.down = true
        await eventually(10, "converting here") { !app.worker.runsAsService && app.worker.status?.name == "Mac" }
        XCTAssertEqual(app.serviceNote?.title, "The background service didn't start")
        XCTAssertEqual(harness.keys.key, "wmo_machine", "the key came home")
        XCTAssertFalse(FileManager.default.fileExists(atPath: WorkerKeyHandoff.keyFile(in: harness.serviceFolder).path),
                       "the stopped service can't run on it too")
        await eventually(10, "the key on stdin") { self.harness.keyGiven() == "wmo_machine" }
        let tries = harness.claims.requests.count
        await eventually(10, "tried again") { self.harness.claims.requests.count > tries }
        XCTAssertFalse(app.worker.runsAsService, "still down: it stays here")

        harness.claims.down = false
        harness.claims.program = service
        await eventually(15, "back to the service") { app.worker.runsAsService && app.worker.answering }
        // It takes over the settings the app's program had, its name too.
        await eventually(10, "the settings carried over") {
            service.requests.contains(#"POST /api/control/settings {"keepAwake":true,"name":"Mac"}"#)
        }
        XCTAssertNil(app.serviceNote)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// The row says where to look, with Try Again first; Try Again tries
    /// the service at once, not when the wait ends.
    func testTryAgainBringsTheServiceBackAtOnce() async throws {
        XCTAssertEqual(AppModel.note(.notRunning, person: "Robin"), AppModel.StartsNote(
            title: "The background service didn't start",
            detail: "So it keeps converting while Robin is logged in. Try again, or check that WatchMyMedia is allowed in System Settings › General › Login Items.",
            fixes: [.tryAgain, .openLoginItems]))
        XCTAssertEqual([AppModel.StartsNote.Fix.tryAgain, .openLoginItems].map(\.label), ["Try Again", "Open Login Items…"])

        let here = try await fake(finding(name: "Mac"))
        let service = try await fake(joined(name: "Studio"))
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.claims.claim()
        try WorkerKeyHandoff.write("wmo_machine", to: harness.serviceFolder)
        harness.serviceGrace = .milliseconds(500)
        harness.serviceRetry = .seconds(3600)
        let app = try model(control: here)
        app.worker.choose(robin)
        await app.refreshStarts()
        harness.claims.down = true
        await eventually(10, "converting here") { !app.worker.runsAsService && app.worker.status?.name == "Mac" }
        XCTAssertEqual(app.serviceNote?.fixes, [.tryAgain, .openLoginItems])

        harness.claims.down = false
        harness.claims.program = service
        await app.act(.tryAgain)
        await eventually(15, "back to the service") { app.worker.runsAsService && app.worker.answering }
        XCTAssertNil(app.serviceNote)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Turned off in Login Items, the service stops; the app notices when
    /// it's next active and converts itself, with the key. The stopped
    /// service can't be asked to forget it, so its key file goes here.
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
        harness.claims.down = true
        await app.refreshStarts()
        XCTAssertEqual(app.starts, .beforeLogin)
        XCTAssertTrue(app.serviceNeedsApproval)
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(harness.keys.key, "wmo_machine")
        XCTAssertFalse(FileManager.default.fileExists(atPath: WorkerKeyHandoff.keyFile(in: harness.serviceFolder).path),
                       "two programs never run on one key")
        await eventually(10, "the app's program") { self.harness.keyGiven() == "wmo_machine" }
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Leaving with the service releases it, which removes its folder and
    /// key; the next server claims it again. Use as a Server brings the key
    /// home, releases the service and removes it.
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
        XCTAssertEqual(harness.claims.requests, [.release])
        XCTAssertNil(harness.service.ownerID())
        XCTAssertFalse(FileManager.default.fileExists(atPath: harness.serviceFolder.path), "its folder and key go")
        XCTAssertEqual(items.calls, [], "it stays, for the next server")
        XCTAssertNil(app.worker.chosen)

        app.worker.choose(robin)
        await eventually(10, "claimed again") { harness.claims.requests == [.release, .claim] }
        await eventually(10, "the service's status") { app.worker.status != nil }
        try WorkerKeyHandoff.write("wmo_other", to: harness.serviceFolder)
        app.useAsServer()
        XCTAssertEqual(asked.last?.title, "Use this Mac as a server?")
        await eventually(10, "the server") { app.role == .server }
        XCTAssertEqual(items.calls, ["service off"])
        XCTAssertEqual(harness.claims.requests, [.release, .claim, .release])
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
        XCTAssertEqual(app.setup.leftOffline, LeftOffline(server: "Robin's server"))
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

    /// The service's program on its processor, as before anyone logged in:
    /// with someone logged in, it tests again, once.
    func testTheServiceTestsAgainOnceSomeoneLogsIn() async throws {
        var processor = joined(name: "Studio")
        processor.gpu = nil
        let service = try await fake(processor)
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        let app = try model()
        app.worker.choose(robin)
        await eventually(10, "the retest") { service.requests.contains("POST /api/control/retest {}") }
        service.update { $0.state = "joined"; $0.gpu = nil }
        await eventually(10, "the next status") { app.worker.status?.state == .joined }
        XCTAssertEqual(service.requests.filter { $0.hasPrefix("POST /api/control/retest") }.count, 1)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Keep awake changed while the service's program didn't answer: its
    /// first status since the app opened says it's off (left out), so the
    /// app sends it once; and nothing when they agree.
    func testTheServiceAgreesOnKeepAwake() async throws {
        let service = try await fake(joined(name: "Studio"))
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(service)
        let app = try model()
        XCTAssertTrue(app.worker.keepAwake)
        app.worker.choose(robin)
        await eventually(10, "Keep awake sent") { service.current.keepAwake == true }
        service.update { $0.plays = 1 }
        await eventually(10, "the next status") { app.worker.status?.plays == 1 }
        XCTAssertEqual(service.requests.filter { $0.contains("keepAwake") }, [#"POST /api/control/settings {"keepAwake":true}"#])
        app.worker.keepAwake = false
        await eventually(10, "Keep awake off") { app.worker.status?.state == .joined && app.worker.status?.keepAwake == nil }
        XCTAssertEqual(service.requests.filter { $0.contains("keepAwake") }.count, 2)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Before anyone logged in, its encoder unusable: the row says whether
    /// it converts with its processor or waits for an admin to allow that.
    func testTheServicesProcessorNote() throws {
        func status(gpu: String?, error: String?) throws -> WorkerStatus {
            var fake = joined(name: "Studio")
            fake.gpu = gpu
            fake.error = error
            fake.encoder = "libx264"
            fake.measuredPlays = 2
            return try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: JSONEncoder().encode(fake))
        }
        XCTAssertNil(AppModel.processorNote(try status(gpu: "Apple M4", error: nil), server: "Robin's server"))
        XCTAssertNil(AppModel.processorNote(nil, server: "Robin's server"))
        XCTAssertEqual(AppModel.processorNote(try status(gpu: nil, error: nil), server: "Robin's server"), AppModel.StartsNote(
            title: "This Mac couldn't use its video encoder before anyone logged in",
            detail: "So it converts with its processor, up to 2 plays at once, and tests again when someone logs in."))
        XCTAssertEqual(AppModel.processorNote(try status(gpu: nil, error: "no_gpu"), server: "Robin's server")?.detail,
            "So it would convert with its processor once an admin allows that on Robin's server's Transcoding page. It tests again when someone logs in.")
    }

    /// Only an administrator may claim the service: it's removed again, and
    /// the worker goes on here.
    func testOnlyAnAdministratorClaimsTheService() async throws {
        let here = try await fake(joined(name: "Studio"))
        items.set(.atLogin)
        harness.claims.refuse = .notAdmin
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "joined here") { app.worker.status?.state == .joined }

        await app.setStarts(.beforeLogin)
        XCTAssertEqual(items.calls, ["service on", "service off"])
        XCTAssertEqual(harness.claims.requests, [.claim])
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(app.starts, .atLogin)
        XCTAssertEqual(app.serviceNote?.title, "Only an administrator of this Mac can run it before anyone logs in")
        XCTAssertNil(app.startsFailed)
        XCTAssertEqual(app.worker.status?.state, .joined)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// A service another user of this Mac claimed is theirs: this user's
    /// worker runs here, and Starts says whose it is.
    func testAServiceAnotherUserClaimedIsTheirs() async throws {
        let here = try await fake(joined(name: "Studio"))
        items.set(.beforeLogin)
        let stranger = uid_t(4_000_000)
        XCTAssertNil(getpwuid(stranger))
        try Data("\(stranger)\n".utf8).write(to: harness.service.owner)
        let app = try model(control: here)
        app.worker.choose(robin)
        await app.refreshStarts()
        XCTAssertEqual(app.starts, .atLogin, "their service isn't this user's choice")
        XCTAssertEqual(app.worker.serviceProblem, .taken(nil))
        XCTAssertEqual(app.serviceNote?.title, "Another user already runs it before anyone logs in")
        XCTAssertEqual(harness.claims.requests, [], "nothing to ask: it's theirs")
        XCTAssertFalse(app.worker.runsAsService)

        await app.setStarts(.atLogin)
        XCTAssertFalse(items.calls.contains("service off"), "never removed from under them")
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Before anyone logs in runs the bundle's helper as root, so only an
    /// app in /Applications offers it: not one on its disk image, in
    /// Downloads, or translocated.
    func testOnlyAnAppInApplicationsRunsBeforeLogin() async throws {
        XCTAssertTrue(WorkerStart.runsFromApplications(URL(fileURLWithPath: "/Applications/WatchMyMedia.app")))
        for elsewhere in ["/Volumes/WatchMyMedia/WatchMyMedia.app", "/Users/robin/Downloads/WatchMyMedia.app",
                          "/Users/robin/Applications/WatchMyMedia.app", "/Applications/Utilities/WatchMyMedia.app",
                          "/private/var/folders/x1/abc/T/AppTranslocation/1F2E/d/WatchMyMedia.app"] {
            XCTAssertFalse(WorkerStart.runsFromApplications(URL(fileURLWithPath: elsewhere)), elsewhere)
        }
        items.set(.atLogin)
        items.bundle = URL(fileURLWithPath: "/Volumes/WatchMyMedia/WatchMyMedia.app")
        let app = try model()
        XCTAssertFalse(app.canRunBeforeLogin)
        XCTAssertEqual(app.beforeLoginNote?.title, "Move WatchMyMedia to Applications to run it before anyone logs in")
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(asked, [])
        XCTAssertEqual(items.calls, [])
        XCTAssertEqual(app.starts, .atLogin)

        items.bundle = URL(fileURLWithPath: "/Applications/WatchMyMedia.app")
        XCTAssertNil(app.beforeLoginNote)
    }

    /// An update that changes the service's definition has it registered
    /// again, by the user who registered it, and only once.
    func testAnUpdatedDefinitionIsRegisteredAgain() async throws {
        items.set(.atLogin)
        let app = try model()
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(items.calls, ["service on"])
        await app.renewService()
        XCTAssertEqual(items.calls, ["service on"], "the same definition")

        items.serviceDefinition = Data("second".utf8)
        await app.renewService()
        XCTAssertEqual(items.calls, ["service on", "service off", "service on"])
        await app.renewService()
        XCTAssertEqual(items.calls.count, 3, "once")
        XCTAssertEqual(items.service, .enabled)

        // An update whose program fails its check: the definition isn't
        // taken, and the card says why. The service's program runs on, so
        // the app the installer kept isn't put back, and the app stays.
        try harness.writeKeptProgram()
        harness.check.refuse(harness.root.appendingPathComponent("watchmymedia"))
        items.serviceDefinition = Data("third".utf8)
        XCTAssertTrue(app.worker.runsAsService)
        await app.renewService()
        XCTAssertEqual(items.calls.count, 3, "\(items.calls)")
        XCTAssertEqual(app.worker.programFault, .notOurs(puttingBack: false))
        XCTAssertFalse(app.worker.puttingBack)
        XCTAssertEqual(harness.quits, 0)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// An unclaimed service another user registered stays when this user
    /// changes Starts or uses the Mac as a server; this user's goes.
    func testOnlyTheUserWhoRegisteredAnUnclaimedServiceRemovesIt() async throws {
        items.set(.beforeLogin)
        harness.claims.down = true
        let app = try model()
        await app.setStarts(.atLogin)
        XCTAssertFalse(items.calls.contains("service off"), "registered by someone else")
        await app.renewService()
        XCTAssertEqual(items.calls, [], "nor registered again")

        items = FakeItems()
        items.set(.atLogin)
        harness.claims.down = true
        let mine = try model()
        await mine.setStarts(.beforeLogin)
        XCTAssertEqual(items.calls, ["service on"])
        await mine.setStarts(.atLogin)
        XCTAssertEqual(items.calls, ["service on", "service off"])
    }

    /// An unclaimed service another user registered isn't claimed by this
    /// user's app just for reading Starts: only by the user who chose it.
    func testAnUnclaimedServiceIsClaimedOnlyByWhoChoseIt() async throws {
        items.set(.beforeLogin)
        let app = try model()
        await app.refreshStarts()
        XCTAssertEqual(harness.claims.requests, [], "registered by another user, and claimed by nobody")
        XCTAssertFalse(app.worker.runsAsService)
        XCTAssertEqual(app.starts, .atLogin, "not this user's choice")

        // This user registered it: reading Starts claims it.
        harness.defaults.set("", forKey: AppModel.registeredKey)
        await app.refreshStarts()
        XCTAssertEqual(harness.claims.requests, [.claim])
        XCTAssertEqual(app.starts, .beforeLogin)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Only an administrator is offered Before anyone logs in: anyone else
    /// isn't asked for an administrator's password only to be turned away.
    func testOnlyAnAdministratorIsOfferedTheService() async throws {
        XCTAssertTrue(isAdministrator(0), "root is in the admin group")
        XCTAssertFalse(isAdministrator(4_000_000), "nobody this Mac knows")
        XCTAssertFalse(isAdministrator(uid_t(bitPattern: -2)), "nobody")

        items.set(.atLogin)
        harness.admin = false
        let app = try model()
        XCTAssertFalse(app.canRunBeforeLogin)
        XCTAssertEqual(app.beforeLoginNote?.title, "Only an administrator of this Mac can run it before anyone logs in")
        await app.setStarts(.beforeLogin)
        XCTAssertEqual(asked, [])
        XCTAssertEqual(items.calls, [])
        XCTAssertEqual(app.starts, .atLogin)
    }

    /// A service this user registered that refuses them (they're no longer
    /// an administrator) is removed when the app next reads Starts, not
    /// left running as root, unclaimed.
    func testNotAdminWhenReadingStartsRemovesTheService() async throws {
        items.set(.beforeLogin)
        harness.defaults.set("registered", forKey: "serviceRegistered")
        harness.claims.refuse = .notAdmin
        let app = try model()
        await app.refreshStarts()
        XCTAssertEqual(items.calls, ["service off"])
        XCTAssertEqual(app.starts, .atLogin)
        XCTAssertEqual(app.serviceNote?.title, "Only an administrator of this Mac can run it before anyone logs in")
        XCTAssertFalse(app.worker.runsAsService)
    }

    /// The first time the Mac joins, the app opens at login, unless Starts
    /// or Open at login was chosen already; never again after that.
    func testJoiningOpensAtLoginOnce() async throws {
        let here = try await fake(joined(name: "Studio"))
        let app = try model(control: here)
        app.worker.choose(robin)
        await eventually(10, "opens at login") { self.items.calls == ["app on"] }
        XCTAssertEqual(app.starts, .atLogin)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }

        items = FakeItems()
        let again = try model(control: here)
        again.worker.start()
        await eventually(10, "joined") { again.worker.status?.state == .joined }
        XCTAssertEqual(items.calls, [], "chosen once already")
        await withCheckedContinuation { done in again.worker.stop { done.resume() } }
    }

    /// The setup window quits the app only when it was asked for on the
    /// first launch: one the system restored, closing itself, doesn't.
    /// Closed, it stops looking for servers.
    func testSetupClosedQuitsOnlyWhenItWasWanted() async throws {
        harness.remove()
        harness = try WorkerHarness(session: session)
        let app = try harness.app(role: nil, control: nil, items: items) { _ in true }
        app.setupClosed()
        XCTAssertEqual(harness.quits, 0, "restored, and closed unasked")
        var opened = 0
        app.showSetup()
        app.openSetupWindow = { opened += 1 }
        XCTAssertEqual(opened, 1, "asked for before there was a way to open it")
        app.setupClosed()
        XCTAssertEqual(harness.quits, 1)
        XCTAssertFalse(app.setupWanted)

        let worker = try model()
        worker.browser.start()
        XCTAssertTrue(worker.browser.isBrowsing)
        worker.showSetup()
        worker.setupClosed()
        XCTAssertEqual(harness.quits, 1, "a worker stays")
        XCTAssertFalse(worker.browser.isBrowsing)
    }

    /// The real socket: a line each way, waited for until it appears.
    func testTheClaimSocket() async throws {
        let socket = harness.root.appendingPathComponent("c.sock")
        let claims = SocketClaims(socket: socket, startWait: .seconds(10))
        Task.detached {
            try? await Task.sleep(for: .milliseconds(300))
            OneAnswerSocket.serve(at: socket.path, answer: "claimed")
        }
        let answer = try await claims.send(.claim)
        XCTAssertEqual(answer, .claimed)
        XCTAssertEqual(OneAnswerSocket.heard, "claim")

        let missing = SocketClaims(socket: harness.root.appendingPathComponent("none.sock"), startWait: .milliseconds(200))
        do {
            _ = try await missing.send(.release)
            XCTFail("no service, no answer")
        } catch {
            XCTAssertEqual(error as? SocketClaims.Failure, .notRunning)
        }
    }

    /// A service that closes the connection early: the app's write fails
    /// with EPIPE rather than a SIGPIPE that would end the app, and the
    /// exchange answers nothing it knows.
    func testAClaimPeerClosingEarlyEndsNothing() throws {
        let path = harness.root.appendingPathComponent("early.sock").path
        let listener = ClosingSocket.listen(at: path)
        defer { close(listener); unlink(path) }

        let client = try SocketClaims.makeSocket()
        defer { close(client) }
        var on: Int32 = 0
        var size = socklen_t(MemoryLayout<Int32>.size)
        XCTAssertEqual(getsockopt(client, SOL_SOCKET, SO_NOSIGPIPE, &on, &size), 0)
        XCTAssertEqual(on, 1)
        XCTAssertEqual(try SocketClaims.connect(client, to: path), 0)
        close(accept(listener, nil, nil))
        var byte: UInt8 = 0
        XCTAssertEqual(read(client, &byte, 1), 0, "the peer has gone")
        let line = Array("claim\n".utf8)
        XCTAssertEqual(write(client, line, line.count), -1)
        XCTAssertEqual(errno, EPIPE)

        Thread.detachNewThread { close(accept(listener, nil, nil)) }
        do {
            let answer = try SocketClaims.exchange("claim", at: path)
            XCTAssertEqual(answer, .unknown)
        } catch let SocketClaims.Failure.socket(code) {
            XCTAssertTrue([EPIPE, ECONNRESET].contains(code), "\(code)")
        }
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
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_DIR"], ServicePaths.system.root.path)
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_RUN_AS"], "owner", "never converts as root")
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_INSTALL"], "macos-app")
        XCTAssertNil(env["WATCHMYMEDIA_EXIT_ON_STDIN_EOF"], "launchd's stdin is /dev/null")
        // Restarted after a failure only, a minute apart at most often.
        XCTAssertEqual(plist["KeepAlive"] as? [String: Bool], ["SuccessfulExit": false])
        XCTAssertEqual(plist["ThrottleInterval"] as? Int, 60)
        // launchd waits out the 55 s drain before it kills the program.
        XCTAssertGreaterThan(try XCTUnwrap(plist["ExitTimeOut"] as? Int), 55)
        // The service's own lines go outside data/, where root opens
        // nothing, to a folder launchd doesn't have to make; the worker
        // writes and rotates its log in data/.
        XCTAssertEqual(plist["StandardOutPath"] as? String, ServicePaths.daemonLog.path)
        XCTAssertEqual(plist["StandardErrorPath"] as? String, ServicePaths.daemonLog.path)
        XCTAssertEqual(ServicePaths.daemonLog.deletingLastPathComponent().path, "/Library/Logs")
        // The service rotates it only while both go to the one file it
        // knows (claim.DaemonLog).
        XCTAssertEqual(ServicePaths.daemonLog.path, "/Library/Logs/WatchMyMedia Worker.log")
        XCTAssertFalse(ServicePaths.daemonLog.path.hasPrefix(ServicePaths.system.root.path))
        XCTAssertEqual(ServicePaths.system.data.path, "/Library/Application Support/WatchMyMedia Worker/data")
        XCTAssertEqual(ServicePaths.system.log.path, "/Library/Application Support/WatchMyMedia Worker/data/worker.log")
        let info = try XCTUnwrap(try PropertyListSerialization.propertyList(
            from: Data(contentsOf: macos.appendingPathComponent("Info.plist")), format: nil) as? [String: Any])
        XCTAssertEqual(plist["AssociatedBundleIdentifiers"] as? [String], [try XCTUnwrap(info["CFBundleIdentifier"] as? String)])
    }
}

/// A UNIX socket that takes one line and answers one, as the service does.
/// A service that closes the connection without reading the request.
enum ClosingSocket {
    static func listen(at path: String) -> Int32 {
        let listener = socket(AF_UNIX, SOCK_STREAM, 0)
        var address = sockaddr_un()
        address.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: Array(path.utf8)) }
        _ = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(listener, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        Darwin.listen(listener, 1)
        return listener
    }
}

enum OneAnswerSocket {
    nonisolated(unsafe) static var heard: String?

    static func serve(at path: String, answer: String) {
        let listener = socket(AF_UNIX, SOCK_STREAM, 0)
        var address = sockaddr_un()
        address.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: Array(path.utf8)) }
        _ = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(listener, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        listen(listener, 1)
        let connection = accept(listener, nil, nil)
        var line: [UInt8] = []
        var byte: UInt8 = 0
        while read(connection, &byte, 1) == 1, byte != UInt8(ascii: "\n") { line.append(byte) }
        heard = String(decoding: line, as: UTF8.self)
        let reply = Array((answer + "\n").utf8)
        _ = write(connection, reply, reply.count)
        close(connection)
        close(listener)
        unlink(path)
    }
}
