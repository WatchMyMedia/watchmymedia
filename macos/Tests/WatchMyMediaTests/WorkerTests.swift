import AppKit
import Foundation
import Security
import XCTest
@testable import WatchMyMedia

/// The status every side decodes, and the key's way into the Keychain.
@MainActor
final class WorkerTests: XCTestCase {
    private var session: URLSession!
    private var servers: [FakeControlServer] = []
    private var harness: WorkerHarness!

    override func setUp() async throws {
        session = URLSession(configuration: .ephemeral)
        harness = try WorkerHarness(session: session)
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

    // MARK: The status

    /// The golden files the server's tests write and the Windows app
    /// decodes too, read from the repository rather than copied: one with
    /// every field, one with only those the program always sends.
    private func golden(_ name: String) throws -> WorkerStatus {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("server/internal/workers/testdata/\(name)")
        let data = try XCTUnwrap(try? Data(contentsOf: file), "\(file.path) is missing")
        return try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: data)
    }

    func testGoldenStatusDecodes() throws {
        let status = try golden("control-status.json")
        XCTAssertNotEqual(status.state, .unknown)
        XCTAssertNotNil(status.server?.id)
        XCTAssertNotNil(status.server?.name)
        XCTAssertNotNil(status.server?.version)
        XCTAssertNotNil(status.code)
        XCTAssertNotNil(status.expiresAt)
        XCTAssertNotNil(status.encoder)
        XCTAssertNotNil(status.gpu)
        XCTAssertNotNil(status.error)
        XCTAssertNotEqual(status.error, .unknown)
        XCTAssertNotNil(status.update)
        XCTAssertFalse(status.name.isEmpty)
        XCTAssertNotNil(status.retryAt)
        XCTAssertNotNil(status.duplicateFrom)
        XCTAssertNotNil(status.keepAwake)
        XCTAssertEqual(status.servers?.count, 2)
        XCTAssertNotNil(status.servers?.first?.id)
    }

    /// The program leaves keepAwake out when it's off: that agrees with off.
    func testKeepAwakeLeftOutIsOff() throws {
        let status = try golden("control-status-minimal.json")
        XCTAssertNil(WorkerSettingsChange(keepAwake: false).differing(from: status))
        XCTAssertEqual(WorkerSettingsChange(keepAwake: true).differing(from: status), WorkerSettingsChange(keepAwake: true))
    }

    func testMinimalGoldenStatusDecodes() throws {
        let status = try golden("control-status-minimal.json")
        XCTAssertNotEqual(status.state, .unknown)
        XCTAssertNil(status.code)
        XCTAssertNil(status.expiresAt)
        XCTAssertNil(status.encoder)
        XCTAssertNil(status.gpu)
        XCTAssertNil(status.error)
        XCTAssertNil(status.update)
        XCTAssertNil(status.retryAt)
        XCTAssertNil(status.duplicateFrom)
        XCTAssertNil(status.keepAwake)
    }

    /// What the program doesn't know yet it leaves out.
    func testStatusWithFieldsLeftOutDecodes() throws {
        let json = #"{"rev":1,"state":"asking","server":{"address":"http://192.0.2.10:27587"},"plays":0,"maxPlays":0,"measuredPlays":0,"paused":false,"name":"m"}"#
        let status = try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: Data(json.utf8))
        XCTAssertNil(status.encoder)
        XCTAssertEqual(status.server, WorkerStatus.Server(id: nil, name: nil, address: "http://192.0.2.10:27587", version: nil))
        XCTAssertNil(status.gpu)
        XCTAssertNil(status.error)
        // A server picked from the network is still known by its address
        // until the program has heard its id.
        XCTAssertTrue(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587")
            .matches(try XCTUnwrap(status.server)))
    }

    func testStatusFromANewerProgramStillDecodes() throws {
        let json = #"{"rev":9,"state":"dreaming","plays":0,"maxPlays":0,"measuredPlays":3,"paused":false,"name":"m","encoder":"libx264","error":"cosmic_rays","extra":true}"#
        let status = try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: Data(json.utf8))
        XCTAssertEqual(status.state, .unknown)
        XCTAssertEqual(status.error, .unknown)
        XCTAssertNil(status.server)
        XCTAssertEqual(status.limit, 3)
    }

    // MARK: The key

    func testKeyFileMovesIntoTheStore() throws {
        try FileManager.default.createDirectory(at: harness.folder, withIntermediateDirectories: true)
        let file = WorkerKeyHandoff.keyFile(in: harness.folder)
        try Data("wmmk_machine\n".utf8).write(to: file)
        XCTAssertTrue(try WorkerKeyHandoff.adopt(from: harness.folder, into: harness.keys))
        XCTAssertEqual(harness.keys.key, "wmmk_machine")
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        // Nothing to move the second time.
        XCTAssertFalse(try WorkerKeyHandoff.adopt(from: harness.folder, into: harness.keys))
    }

    func testKeyFileStaysWhenTheStoreRefuses() throws {
        try FileManager.default.createDirectory(at: harness.folder, withIntermediateDirectories: true)
        let file = WorkerKeyHandoff.keyFile(in: harness.folder)
        try Data("wmmk_machine".utf8).write(to: file)
        harness.keys.failSave = true
        XCTAssertThrowsError(try WorkerKeyHandoff.adopt(from: harness.folder, into: harness.keys))
        XCTAssertTrue(FileManager.default.fileExists(atPath: file.path), "the key would be lost")
    }

    /// The key is a login keychain item with exactly these attributes: no
    /// access of its own, so the default trusts only this app, and never
    /// the data protection keychain, which a Developer ID build can't use.
    func testTheKeyIsKeptInTheLoginKeychainForThisAppOnly() {
        let keys = KeychainWorkerKeys(service: "service", account: "account")
        let add = keys.addition("wmo_machine")
        XCTAssertEqual(Set(add.keys), Set([kSecClass, kSecAttrService, kSecAttrAccount, kSecUseDataProtectionKeychain,
                                           kSecValueData, kSecAttrLabel, kSecAttrDescription].map { $0 as String }))
        XCTAssertEqual(add[kSecClass as String] as? String, kSecClassGenericPassword as String)
        XCTAssertEqual(add[kSecUseDataProtectionKeychain as String] as? Bool, false)
        XCTAssertNil(add[kSecAttrAccess as String], "the default access trusts only this app")
        XCTAssertEqual(add[kSecAttrService as String] as? String, "service")
        XCTAssertEqual(add[kSecAttrAccount as String] as? String, "account")
        XCTAssertEqual(add[kSecValueData as String] as? Data, Data("wmo_machine".utf8))
        XCTAssertEqual(add[kSecAttrLabel as String] as? String, "WatchMyMedia worker key")
        XCTAssertEqual(keys.query[kSecUseDataProtectionKeychain as String] as? Bool, false, "read and removed there too")
        XCTAssertEqual(KeychainWorkerKeys().service, "media.watchmy.WatchMyMedia.worker")
    }

    /// The real Keychain, under a service of the test's own.
    func testKeychainRoundTrip() throws {
        let keys = KeychainWorkerKeys(service: "media.watchmy.WatchMyMedia.tests.\(UUID().uuidString)")
        do {
            try keys.save("first")
        } catch let failure as KeychainWorkerKeys.Failure where failure.status == errSecInteractionNotAllowed || failure.status == errSecNotAvailable {
            throw XCTSkip("no Keychain to write to here (\(failure.status))")
        }
        defer { try? keys.delete() }
        XCTAssertEqual(try keys.read(), "first")
        var q = keys.query
        q[kSecReturnAttributes as String] = true
        var found: CFTypeRef?
        XCTAssertEqual(SecItemCopyMatching(q as CFDictionary, &found), errSecSuccess, "in the login keychain")
        XCTAssertEqual((found as? [String: Any])?[kSecAttrLabel as String] as? String, "WatchMyMedia worker key")
        try keys.save("second")
        XCTAssertEqual(try keys.read(), "second")
        try keys.delete()
        XCTAssertNil(try keys.read())
        try keys.delete()
    }

    /// The program makes its key when it asks. Once it joins the chosen
    /// server, not while it tests, the app moves the key to the Keychain
    /// and passes it back on the next start, and that start doesn't ask the
    /// server it already follows again.
    func testApprovedKeyIsHandedBackOnTheNextStart() async throws {
        var waiting = FakeStatus()
        waiting.state = "waiting"
        waiting.code = "4F7K"
        waiting.server = FakeStatus.Server()
        let server = try await fake(waiting)
        try harness.writeProgram(control: server)
        try FileManager.default.createDirectory(at: harness.folder, withIntermediateDirectories: true)
        let keyFile = WorkerKeyHandoff.keyFile(in: harness.folder)
        try Data("wmmk_machine".utf8).write(to: keyFile)
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "the waiting status") { worker.status?.code == "4F7K" }

        let env = harness.environment()
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_INSTALL"], "macos-app")
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_DIR"], harness.folder.path)
        XCTAssertEqual(env["WATCHMYMEDIA_EXIT_ON_STDIN_EOF"], "1")
        XCTAssertNil(env["WATCHMYMEDIA_WORKER_KEY"])
        XCTAssertEqual(env["WATCHMYMEDIA_WORKER_KEY_STDIN"], "1")
        await eventually(10, "the program read its stdin") { FileManager.default.fileExists(atPath: self.harness.stdinKeyFile.path) }
        XCTAssertNil(harness.keyGiven(), "no key yet: an empty first line")
        XCTAssertNil(env["WATCHMYMEDIA_WORKER_SERVER"], "a server found on the network is followed by its id")
        // Already following the chosen server: no request to follow it again.
        XCTAssertFalse(server.requests.contains { $0.hasPrefix("POST /api/control/server") })
        // Not approved yet: the key stays the program's.
        XCTAssertNil(harness.keys.key)
        XCTAssertTrue(FileManager.default.fileExists(atPath: keyFile.path))

        server.update { $0.state = "testing"; $0.code = nil }
        await eventually(10, "testing") { worker.status?.state == .testing }
        XCTAssertNil(harness.keys.key, "testing proves nothing yet")
        XCTAssertTrue(FileManager.default.fileExists(atPath: keyFile.path))

        // Joined, but still to the server followed before: not proof.
        server.update { $0.state = "joined"; $0.server?.id = "srv-old" }
        await eventually(10, "the old server's status") { worker.status?.server?.id == "srv-old" }
        XCTAssertNil(harness.keys.key)

        server.update { $0.state = "joined"; $0.server?.id = "srv-robin" }
        await eventually(10, "the key to move") { harness.keys.key == "wmmk_machine" }
        XCTAssertFalse(FileManager.default.fileExists(atPath: keyFile.path))
        XCTAssertTrue(worker.hasKey)

        await withCheckedContinuation { done in worker.stop { done.resume() } }
        try FileManager.default.removeItem(at: harness.environmentFile)
        let follows = { server.requests.filter { $0.hasPrefix("POST /api/control/server") }.count }
        let before = follows()
        server.update { $0.state = "joined" }
        worker.start()
        await eventually(10, "the program to start again") { worker.status?.state == .joined }
        await eventually(10, "the key on stdin") { self.harness.keyGiven() == "wmmk_machine" }
        XCTAssertNil(harness.environment()["WATCHMYMEDIA_WORKER_KEY"], "never in the environment, which ps eww shows")
        XCTAssertEqual(follows(), before, "asking again would forget the key")
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// Choosing another server leaves the one it followed, whose key then
    /// no longer works.
    func testAnotherServerForgetsTheKey() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmmk_machine"
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "joined") { worker.status?.state == .joined }
        XCTAssertEqual(harness.keys.key, "wmmk_machine", "the same server keeps it")
        worker.choose(ChosenServer(id: "srv-sam", name: "Sam's server", address: "http://192.0.2.20:27587"))
        await eventually(10, "the follow request") {
            server.requests.contains(#"POST /api/control/server {"address":"http://192.0.2.20:27587","id":"srv-sam"}"#)
        }
        XCTAssertNil(harness.keys.key)
        XCTAssertFalse(worker.hasKey)
        XCTAssertEqual(worker.chosen?.id, "srv-sam")
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// Servers are told apart by their id: an address alone may be the same
    /// server, and the key is kept until the program finds out.
    func testOnlyAnotherIdForgetsTheKey() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "joined") { worker.status?.state == .joined }
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://robin.local:27587"))
        XCTAssertEqual(harness.keys.key, "wmo_machine", "the same id at another address")
        worker.choose(ChosenServer(id: nil, name: "192.0.2.30", address: "http://192.0.2.30:27587"))
        XCTAssertEqual(harness.keys.key, "wmo_machine", "an address alone")
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// The key is forgotten only when the person asks again after a
    /// removal, whatever the removal says.
    func testOnlyAskingAgainForgetsTheKey() async throws {
        var removed = FakeStatus()
        removed.state = "removed"
        removed.error = "server_changed"
        removed.server = FakeStatus.Server()
        let server = try await fake(removed)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "the fault") { worker.status?.error == .serverChanged }
        XCTAssertEqual(harness.keys.key, "wmo_machine", "kept until asked again")
        await worker.askAgain()
        XCTAssertNil(harness.keys.key)
        XCTAssertTrue(server.requests.contains("POST /api/control/ask-again {}"))

        harness.keys.key = "wmo_machine"
        server.update { $0.state = "removed"; $0.error = "from_a_newer_program" }
        await eventually(10, "the unknown fault") { worker.status?.error == .unknown }
        XCTAssertEqual(harness.keys.key, "wmo_machine", "a reason this app doesn't know revokes nothing")
        server.update { $0.state = "removed"; $0.error = nil }
        await eventually(10, "removed") { worker.status?.state == .removed && worker.status?.error == nil }
        XCTAssertEqual(harness.keys.key, "wmo_machine", "a removal alone revokes nothing here")
        await worker.askAgain()
        XCTAssertNil(harness.keys.key)
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// Its approval in use on another machine: Join as a New Machine has
    /// the program make a new key and machine id and ask again, and the
    /// old key goes.
    func testJoinAsANewMachine() async throws {
        var duplicate = FakeStatus()
        duplicate.state = "unreachable"
        duplicate.error = "duplicate"
        duplicate.duplicateFrom = "192.0.2.40"
        duplicate.server = FakeStatus.Server()
        let server = try await fake(duplicate)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "the fault") { worker.status?.duplicateFrom == "192.0.2.40" }
        XCTAssertEqual(SetupFault.afterJoining(worker.status), .duplicate(from: "192.0.2.40"))
        XCTAssertEqual(harness.keys.key, "wmo_machine")
        await worker.joinAsNewMachine()
        XCTAssertNil(harness.keys.key)
        XCTAssertTrue(server.requests.contains(#"POST /api/control/ask-again {"newMachine":true}"#))
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// Joined, paused or needing an update, with the chosen server's id.
    func testWhatProvesAKey() {
        let robin = ChosenServer(id: "srv-robin", name: "Robin's server", address: nil)
        func status(_ state: WorkerStatus.State, id: String?) -> WorkerStatus {
            WorkerStatus(rev: 1, state: state, server: WorkerStatus.Server(id: id, name: nil, address: "http://192.0.2.10:27587", version: nil),
                         code: nil, expiresAt: nil, plays: 0, maxPlays: 0, measuredPlays: 0, paused: false,
                         name: "Mac", encoder: nil, gpu: nil, error: nil, update: nil)
        }
        for state in [WorkerStatus.State.joined, .paused, .needsUpdate] {
            XCTAssertTrue(WorkerController.provesKey(status(state, id: "srv-robin"), chosen: robin), "\(state)")
        }
        XCTAssertFalse(WorkerController.provesKey(status(.testing, id: "srv-robin"), chosen: robin))
        XCTAssertFalse(WorkerController.provesKey(status(.waiting, id: "srv-robin"), chosen: robin))
        XCTAssertFalse(WorkerController.provesKey(status(.joined, id: "srv-old"), chosen: robin))
        XCTAssertFalse(WorkerController.provesKey(status(.joined, id: nil), chosen: robin))
        XCTAssertFalse(WorkerController.provesKey(status(.joined, id: "srv-robin"), chosen: nil))
    }

    /// A folder made after the watch began is watched from then on.
    @MainActor
    func testFolderWatchOpensTheFolderOnceItExists() async throws {
        let folder = harness.root.appendingPathComponent("later")
        let watch = FolderWatch(folder)
        defer { watch.cancel() }
        await watch.next(orAfter: .milliseconds(1))
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        await watch.next(orAfter: .milliseconds(1))
        let began = ContinuousClock.now
        try Data("{}".utf8).write(to: folder.appendingPathComponent("control.json"))
        await watch.next(orAfter: .seconds(20))
        XCTAssertLessThan(ContinuousClock.now - began, .seconds(10), "woken by the folder, not the time")
    }

    /// A folder replaced by another at its path (the service's, made
    /// again after a release) is watched again: the old one's events no
    /// longer say anything.
    @MainActor
    func testFolderWatchFollowsAReplacedFolder() async throws {
        let folder = harness.root.appendingPathComponent("watched")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let watch = FolderWatch(folder)
        defer { watch.cancel() }
        try FileManager.default.moveItem(at: folder, to: harness.root.appendingPathComponent("watched-old"))
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        await watch.next(orAfter: .seconds(5))
        // Whatever the move left pending.
        await watch.next(orAfter: .milliseconds(200))
        Task.detached {
            try? await Task.sleep(for: .milliseconds(300))
            try? Data("{}".utf8).write(to: folder.appendingPathComponent("control.json"))
        }
        let woke = await watch.next(orAfter: .seconds(10))
        XCTAssertTrue(woke, "woken by the new folder, not the time")
    }

    func testTestAgainAfterAGraphicsCardItCouldntUse() async throws {
        var failed = FakeStatus()
        failed.state = "testing"
        failed.error = "no_gpu"
        failed.server = FakeStatus.Server()
        let server = try await fake(failed)
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "the fault") { worker.status?.error == .noGPU }
        await worker.retest()
        XCTAssertNil(worker.status?.error)
        XCTAssertTrue(server.requests.contains("POST /api/control/retest {}"))
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// A program following another server is told which one to follow.
    func testChosenServerIsSentToTheProgram() async throws {
        var finding = FakeStatus()
        finding.state = "finding"
        let server = try await fake(finding)
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "the follow request") {
            server.requests.contains(#"POST /api/control/server {"address":"http://192.0.2.10:27587","id":"srv-robin"}"#)
        }
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// Removed, the Keychain's copy stays: a removal is believed only when
    /// the pinned server signed it, and the app can't tell. Ask Again (or
    /// Leave, or a new approval) replaces it.
    func testRemovedKeepsTheKeyUntilAskAgain() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        let worker = harness.controller()
        worker.start()
        await eventually(10, "joined") { worker.status?.state == .joined }
        server.update { $0.state = "removed" }
        await eventually(10, "removed") { worker.status?.state == .removed }
        server.update { $0.plays = 0 }
        await eventually(10, "the next status") { worker.status?.rev == server.current.rev }
        XCTAssertEqual(harness.keys.key, "wmo_machine")
        XCTAssertTrue(worker.hasKey)
        await worker.askAgain()
        XCTAssertNil(harness.keys.key)
        XCTAssertTrue(server.requests.contains("POST /api/control/ask-again {}"))
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// The server's newer release is offered whatever state brings it, as
    /// the program names it only once the server has proved itself, and
    /// once a release: a status that names it again isn't a new offer.
    func testAnUpdateIsOfferedInEveryState() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        var offered: [String] = []
        worker.updateAvailable = { offered.append($0) }
        worker.start()
        await eventually(10, "joined") { worker.status?.state == .joined }
        XCTAssertEqual(offered, [], "no release named, none offered")
        let states = WorkerStatus.State.allCases.filter { $0 != .unknown }
        for (index, state) in states.enumerated() {
            let version = "3.3.\(index + 1)"
            server.update { $0.state = state.rawValue; $0.update = FakeStatus.Update(version: version) }
            await eventually(10, state.rawValue) { offered.last == version }
            server.update { $0.measuredPlays = index + 10 }
            await eventually(10, "\(state.rawValue) again") { worker.status?.measuredPlays == index + 10 }
            XCTAssertEqual(offered.count, index + 1, "\(state.rawValue): once a release")
        }
        XCTAssertEqual(offered.count, states.count)
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// The server's newer release installs only from the floor up: below
    /// it, the server needs an update first.
    func testNoUpdateBelowTheFloor() async throws {
        var joined = FakeStatus()
        joined.state = "needs_update"
        joined.server = FakeStatus.Server()
        joined.server?.version = "3.2.9"
        joined.update = FakeStatus.Update(version: "3.2.9")
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        var offered: [String] = []
        worker.updateAvailable = { offered.append($0) }
        worker.start()
        await eventually(10, "the status") { worker.status?.update?.version == "3.2.9" }
        server.update { $0.update = FakeStatus.Update(version: "not-a-release") }
        await eventually(10, "the next") { worker.status?.update?.version == "not-a-release" }
        server.update { $0.update = FakeStatus.Update(version: "3.3.1"); $0.server?.version = "3.3.1" }
        await eventually(10, "a release from the floor up") { offered == ["3.3.1"] }
        XCTAssertEqual(SetupContext(step: .joining, appVersion: "3.3.0").page(for: {
            var below = worker.status!
            below.server?.version = "3.2.9"
            return below
        }()), .fault(.serverBehind(server: "3.2.9", mac: "3.3.0")))
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    func testSettingsChangeAtOnce() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        worker.start()
        await eventually(10, "joined") { worker.status?.state == .joined }
        worker.setPaused(true)
        await eventually(5, "paused") { worker.status?.paused == true }
        worker.setMaxPlays(3)
        await eventually(5, "the limit") { worker.status?.maxPlays == 3 }
        XCTAssertEqual(worker.status?.limit, 3)
        worker.rename("Studio/Mini")
        await eventually(5, "the name") { worker.status?.name == "Studio-Mini" }
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// A name another machine on the server has is refused, and says so:
    /// trying again wouldn't help.
    func testANameAnotherMachineHas() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        server.takenNames = ["Studio"]
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        worker.start()
        await eventually(10, "joined") { worker.status?.state == .joined }
        worker.rename("Studio")
        await eventually(5, "the refusal") { worker.actionFailed != nil }
        XCTAssertEqual(worker.actionFailed, "Another machine on Robin's server has that name. Choose another.")
        XCTAssertEqual(worker.status?.name, "Robin's Mac mini")
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }
}

/// Quitting, and changing what the Mac does both ways.
@MainActor
final class AppModelTests: XCTestCase {
    private var session: URLSession!
    private var harness: WorkerHarness!
    private var servers: [FakeControlServer] = []
    private var asked: [Confirmation] = []
    private var answer = true

    override func setUp() async throws {
        _ = NSApplication.shared
        session = URLSession(configuration: .ephemeral)
        harness = try WorkerHarness(session: session)
        asked = []
        answer = true
    }

    override func tearDown() async throws {
        session.invalidateAndCancel()
        for server in servers { server.stop() }
        harness.remove()
    }

    private func model(role: AppRole?, control: FakeControlServer?) throws -> AppModel {
        try harness.app(role: role, control: control, items: FakeItems()) { [unowned self] question in
            asked.append(question)
            return answer
        }
    }

    func testQuitAsksOnlyWhileConverting() {
        XCTAssertTrue(QuitRule.asks(role: .worker, converting: 2, updating: false, loggingOut: false))
        XCTAssertFalse(QuitRule.asks(role: .worker, converting: 0, updating: false, loggingOut: false))
        XCTAssertFalse(QuitRule.asks(role: .server, converting: 2, updating: false, loggingOut: false))
        XCTAssertFalse(QuitRule.asks(role: .worker, converting: 2, updating: true, loggingOut: false))
        XCTAssertFalse(QuitRule.asks(role: .worker, converting: 2, updating: false, loggingOut: true))
        XCTAssertFalse(QuitRule.asks(role: .worker, converting: 2, updating: false, loggingOut: false, service: true),
                       "the system service goes on converting")
        XCTAssertEqual(Confirmation.quit(plays: 2), Confirmation(title: "Quit while converting 2 plays?",
            message: "They move to another machine. People watching may see a short pause.", confirm: "Quit"))
    }

    func testQuitWhileConvertingCanBeCancelled() async throws {
        var converting = FakeStatus()
        converting.state = "joined"
        converting.plays = 2
        converting.server = FakeStatus.Server()
        let control = try FakeControlServer(status: converting)
        try await control.start()
        servers.append(control)
        let app = try model(role: .worker, control: control)
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "converting") { app.worker.plays == 2 }
        answer = false
        XCTAssertEqual(app.shouldTerminate(), .terminateCancel)
        XCTAssertEqual(asked.map(\.title), ["Quit while converting 2 plays?"])
        XCTAssertTrue(app.worker.running, "Cancel leaves it converting")
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    func testInstallsFromBeforeTheQuestionStayServers() throws {
        let roles = RoleStore(defaults: harness.defaults, serverData: harness.root)
        XCTAssertNil(roles.load())
        try Data().write(to: harness.root.appendingPathComponent("watchmymedia.db"))
        XCTAssertEqual(roles.load(), .server)
        roles.save(.worker)
        XCTAssertEqual(roles.load(), .worker)
    }

    func testServerBecomesAWorkerAndBackKeepingItsData() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.plays = 1
        joined.server = FakeStatus.Server()
        let control = try FakeControlServer(status: joined)
        try await control.start()
        servers.append(control)
        let app = try model(role: .server, control: control)
        app.launched()
        XCTAssertEqual(app.server.state, .starting)
        let data = app.server.dataDir
        try Data("library".utf8).write(to: data.appendingPathComponent("watchmymedia.db"))

        // Cancel changes nothing.
        answer = false
        app.makeThisMacAWorker()
        XCTAssertEqual(app.role, .server)
        XCTAssertEqual(app.server.state, .starting)

        answer = true
        app.makeThisMacAWorker()
        XCTAssertEqual(asked.last, .makeWorker(watching: 0, recording: 0))
        await eventually(10, "the server to stop") { app.role == .worker }
        XCTAssertEqual(app.server.state, .stopped)
        XCTAssertEqual(RoleStore(defaults: harness.defaults).load(), .worker)
        XCTAssertEqual(app.setup.step, .chooseServer)
        XCTAssertTrue(FileManager.default.fileExists(atPath: data.appendingPathComponent("watchmymedia.db").path), "its data stays")
        XCTAssertFalse(app.worker.running, "nothing runs until a server is chosen")

        app.setup.join(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "the worker's status") { app.worker.status?.state == .joined }
        XCTAssertEqual(app.setup.page, .ready)

        app.useAsServer()
        XCTAssertEqual(asked.last, .useAsServer(server: "Robin's server", plays: 1))
        XCTAssertEqual(asked.last?.message, "It stops helping Robin's server. Its play moves to another machine.\n\nThen you set up the server in your browser.")
        await eventually(10, "the server to start") { app.role == .server }
        XCTAssertFalse(app.worker.running)
        XCTAssertEqual(app.server.state, .starting)
        XCTAssertEqual(RoleStore(defaults: harness.defaults).load(), .server)
        XCTAssertEqual(try String(contentsOf: data.appendingPathComponent("watchmymedia.db"), encoding: .utf8), "library")
        await withCheckedContinuation { done in app.server.shutdown { done.resume() } }
    }

    func testLeavingForgetsTheServerAndStartsSetupAgain() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let control = try FakeControlServer(status: joined)
        try await control.start()
        servers.append(control)
        let app = try model(role: .worker, control: control)
        harness.keys.key = "wmmk_machine"
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "joined") { app.worker.status?.state == .joined }
        app.leaveServer()
        XCTAssertEqual(asked.last, .leave(server: "Robin's server"))
        await eventually(10, "left") { app.setup.step == .chooseServer && !app.worker.running }
        XCTAssertTrue(control.requests.contains("POST /api/control/leave {}"))
        XCTAssertNil(harness.keys.key)
        XCTAssertNil(app.worker.chosen)
        XCTAssertEqual(app.role, .worker)
    }

    func testSwitchWords() {
        XCTAssertEqual(Confirmation.makeWorker(watching: 1, recording: 0).message,
            "Its server stops, and 1 person watching from it now loses their place.\n\nIts library and accounts stay on this Mac, and come back if you make it a server again.")
        XCTAssertEqual(Confirmation.makeWorker(watching: 2, recording: 1).message.components(separatedBy: "\n").first,
            "Its server stops, and 2 people watching from it now lose their place. 1 recording stops.")
        XCTAssertEqual(Confirmation.leave(server: "Robin's server").message,
            "This Mac stops converting for it, and Robin's server forgets it.\n\nTo help again, set it up and have an admin approve it.")
    }
}
