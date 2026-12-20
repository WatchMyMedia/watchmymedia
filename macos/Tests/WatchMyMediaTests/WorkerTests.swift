import AppKit
import Foundation
import Network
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
        try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: try serverTestdata(name))
    }

    func testGoldenStatusDecodes() throws {
        let status = try golden("control-status.json")
        XCTAssertNotEqual(status.state, .unknown)
        XCTAssertNotNil(status.server?.id)
        XCTAssertNotNil(status.server?.name)
        XCTAssertNotNil(status.server?.version)
        XCTAssertNotNil(status.code)
        XCTAssertNotNil(status.expiresAt)
        // The waiting request's id, which Sign In and Approve… links by.
        let request = try XCTUnwrap(status.request)
        XCTAssertNotNil(request.wholeMatch(of: ApprovalGrant.requestID))
        XCTAssertNotNil(SetupModel.approvalURL(server: URL(string: "http://192.0.2.10:27587")!, request: request))
        XCTAssertNotNil(status.encoder)
        XCTAssertNotNil(status.gpu)
        XCTAssertNotNil(status.error)
        XCTAssertNotEqual(status.error, .unknown)
        XCTAssertNotNil(status.update)
        // The installer's step, why it failed and when it tries again.
        XCTAssertNotNil(status.update?.state)
        XCTAssertNotEqual(status.update?.state, .unknown)
        XCTAssertNotNil(status.update?.error)
        XCTAssertNotEqual(status.update?.error, .unknown)
        XCTAssertNotNil(status.update?.detail)
        XCTAssertNotEqual(status.update?.detail, .unknown)
        XCTAssertNotNil(status.update?.retryAt)
        XCTAssertEqual(status.autoUpdate, false)
        XCTAssertFalse(status.updatesAutomatically)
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
        XCTAssertNil(status.request)
        XCTAssertNil(status.encoder)
        XCTAssertNil(status.gpu)
        XCTAssertNil(status.error)
        XCTAssertNil(status.update)
        XCTAssertNil(status.retryAt)
        XCTAssertNil(status.duplicateFrom)
        XCTAssertNil(status.keepAwake)
        XCTAssertNil(status.autoUpdate)
        XCTAssertTrue(status.updatesAutomatically, "left out: on")
    }

    /// The installer's steps and failures from a newer program than this
    /// app fall back to one it knows, and Update automatically left out is
    /// on, so settings carried elsewhere agree with it.
    func testUpdateFieldsLeftOutOrNewDecode() throws {
        let json = #"{"rev":1,"state":"needs_update","plays":0,"maxPlays":0,"measuredPlays":0,"paused":false,"name":"Mac","update":{"version":"3.3.1","state":"verifying","error":"cosmic_ray"}}"#
        let status = try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: Data(json.utf8))
        XCTAssertEqual(status.update?.state, .unknown)
        XCTAssertEqual(status.update?.error, .unknown)
        XCTAssertEqual(UpdateHold(status.update?.error), .failed)
        XCTAssertNil(WorkerSettingsChange(autoUpdate: true).differing(from: status))
        XCTAssertEqual(WorkerSettingsChange(autoUpdate: false).differing(from: status), WorkerSettingsChange(autoUpdate: false))
        XCTAssertEqual(WorkerSettingsChange(keeping: status).autoUpdate, true)
        // The installer's two waits, by the codes agreed with it: too old
        // for the feed, and too many installs lately.
        func update(_ fields: String) throws -> WorkerStatus.Update? {
            let json = #"{"rev":1,"state":"needs_update","plays":0,"maxPlays":0,"measuredPlays":0,"paused":false,"name":"Mac","update":{"version":"3.3.1","state":"failed",\#(fields),"retryAt":"2026-12-19T05:00:00Z"}}"#
            return try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: Data(json.utf8)).update
        }
        let old = try update(#""error":"not_out","detail":"too_old""#)
        XCTAssertEqual(old?.error, .notOut)
        XCTAssertEqual(old?.detail, .tooOld)
        XCTAssertEqual(UpdateHold(old?.error, detail: old?.detail), .tooOld)
        XCTAssertEqual(try update(#""error":"not_out","detail":"cosmic_ray""#)?.detail, .unknown)
        XCTAssertNil(try update(#""error":"not_out""#)?.detail)
        let limit = try update(#""error":"limit""#)
        XCTAssertEqual(limit?.error, .limit)
        XCTAssertNotNil(limit?.retryAt)
        // A release whose service plist the updater refused: not signed as
        // WatchMyMedia's, whatever the detail.
        let unguarded = try update(#""error":"not_signed","detail":"launch_constraint""#)
        XCTAssertEqual(unguarded?.error, .notSigned)
        XCTAssertEqual(UpdateHold(unguarded?.error, detail: unguarded?.detail), .untrusted)
    }

    /// A release build says its version as its tag does, v3.3.1: the app
    /// keeps it bare, so it shows, compares and installs 3.3.1.
    func testATagsVersionIsKeptBare() throws {
        let json = #"{"rev":1,"state":"needs_update","plays":0,"maxPlays":0,"measuredPlays":0,"paused":false,"name":"Mac","server":{"id":"srv","name":"Robin's server","address":"http://192.0.2.10:27587","version":"v3.3.1"},"servers":[{"address":"http://192.0.2.10:27587","version":"v3.3.1"}],"update":{"version":"v3.3.1"}}"#
        let status = try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: Data(json.utf8))
        XCTAssertEqual(status.server?.version, "3.3.1")
        XCTAssertEqual(status.servers?.first?.version, "3.3.1")
        XCTAssertEqual(status.update?.version, "3.3.1")
        XCTAssertEqual(WorkerInstaller.version(toInstall: status), "3.3.1")
        XCTAssertEqual(SetupContext(step: .joining, appVersion: "3.3.0").page(for: status), .updating(version: "3.3.1", step: .getting))
        let found = try XCTUnwrap(ServerBrowser.server(name: "Robin's Server", host: .ipv4(.loopback), port: 27587,
                                                       txt: ["id": "srv", "version": "v3.3.1"]))
        XCTAssertEqual(found.version, "3.3.1")
        XCTAssertEqual(Versions.compare("v3.3.1", "3.3.0"), 1)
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
        await eventually(10, "the key to go once the program took it") { harness.keys.key == nil }
        XCTAssertFalse(worker.hasKey)
        XCTAssertEqual(worker.chosen?.id, "srv-sam")
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// A change of server the program didn't take says which server this
    /// Mac still helps.
    func testAServerChangeThatFailedSaysWhatWasKept() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "joined") { worker.status?.state == .joined }
        server.refuseServer = true
        worker.choose(ChosenServer(id: "srv-sam", name: "Sam's server", address: "http://192.0.2.20:27587"))
        await eventually(10, "the failure") { worker.actionFailed != nil }
        XCTAssertEqual(worker.actionFailed, "Couldn't change the server, so this Mac still helps Robin's server. Try again in a moment.")
        XCTAssertEqual(WorkerController.serverNotChanged(still: nil), "Couldn't change the server. Try again in a moment.")
        // What it says is so: the server it still helps, and its key.
        XCTAssertEqual(harness.keys.key, "wmo_machine")
        XCTAssertTrue(worker.hasKey)
        XCTAssertEqual(worker.chosen?.id, "srv-robin")
        XCTAssertEqual(harness.controller().chosen?.id, "srv-robin", "kept for the next start too")
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// A change of server whose answer was lost, as one slower than the
    /// app waits, is decided by the program's next status: taken, the new
    /// server stays and the old key goes; not taken, the old server and its
    /// key come back. The app waits as long as the program takes to tell
    /// the old server it left.
    func testAChangeOfServerWhoseAnswerWasLostFollowsTheProgram() async throws {
        XCTAssertGreaterThanOrEqual(try WorkerControl(file: WorkerControlFile(address: "127.0.0.1:1", token: "t"), session: session)
            .followRequest(id: "srv-sam", address: nil).timeoutInterval, WorkerControl.programLeaveWait * 2)
        var sam = FakeStatus.Server()
        sam.id = "srv-sam"
        sam.name = "Sam's server"
        sam.address = "http://192.0.2.20:27587"
        for takes in [true, false] {
            var joined = FakeStatus()
            joined.state = "joined"
            joined.server = FakeStatus.Server()
            let server = try await fake(joined)
            try harness.writeProgram(control: server)
            harness.keys.key = "wmo_machine"
            let worker = harness.controller()
            worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
            await eventually(10, "joined") { worker.status?.state == .joined }
            server.loseServerAnswer = (takes, sam)
            worker.choose(ChosenServer(id: "srv-sam", name: "Sam's server", address: sam.address))
            if takes {
                await eventually(10, "the program's next status") { worker.status?.server?.id == "srv-sam" }
                await eventually(5, "the old key gone") { harness.keys.key == nil }
                XCTAssertEqual(worker.chosen?.id, "srv-sam")
                XCTAssertNil(worker.actionFailed, "it was taken")
            } else {
                await eventually(10, "the failure") { worker.actionFailed != nil }
                XCTAssertEqual(worker.actionFailed, "Couldn't change the server, so this Mac still helps Robin's server. Try again in a moment.")
                XCTAssertEqual(harness.keys.key, "wmo_machine")
                XCTAssertEqual(worker.chosen?.id, "srv-robin")
            }
            XCTAssertEqual(server.requests.filter { $0.hasPrefix("POST /api/control/server") }.count, 1, "sent once: \(takes)")
            await withCheckedContinuation { done in worker.stop { done.resume() } }
            server.stop()
        }
    }

    /// A failure line is about the page it was said on: it goes with the
    /// page, when a server is chosen, and once the program takes the server
    /// it didn't.
    func testAFailureLineGoesWithItsPage() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "joined") { worker.status?.state == .joined }
        XCTAssertEqual(worker.rename("..."), "...")
        XCTAssertNotNil(worker.actionFailed)
        server.update { $0.plays = 1 }
        await eventually(10, "the next status") { worker.status?.rev == server.current.rev }
        XCTAssertNotNil(worker.actionFailed, "the same page")
        server.update { $0.state = "removed" }
        await eventually(10, "removed") { worker.status?.state == .removed }
        XCTAssertNil(worker.actionFailed, "the removal's page")
        XCTAssertEqual(worker.rename("..."), "...")
        server.update { $0.error = "server_changed" }
        await eventually(10, "another fault") { worker.status?.error == .serverChanged }
        XCTAssertNil(worker.actionFailed, "the same state, another fault's page")

        XCTAssertEqual(worker.rename("..."), "...")
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://robin.local:27587"))
        XCTAssertNil(worker.actionFailed, "a server chosen")

        server.update { $0.state = "joined"; $0.error = nil }
        await eventually(10, "joined") { worker.status?.state == .joined }
        server.refuseServer = true
        worker.choose(ChosenServer(id: nil, name: "192.0.2.30", address: "http://192.0.2.30:27587"))
        await eventually(10, "the refusal") { worker.actionFailed != nil }
        server.refuseServer = false
        server.update { $0.plays = 2 }
        await eventually(10, "taken when sent again") { worker.actionFailed == nil }
        XCTAssertEqual(server.requests.filter { $0.contains("192.0.2.30") }.count, 2)
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// A program that comes back following no server, as the real one
    /// does when it started again after it forgot the old server and before
    /// the new one answered, is told the chosen server again: after a
    /// change it answered, after one whose answer was lost, after Try Now,
    /// and when it comes back following the old one. Once, not at every
    /// status after.
    func testAProgramThatComesBackWithoutItsServerIsToldAgain() async throws {
        var sam = FakeStatus.Server()
        sam.id = "srv-sam"
        sam.name = "Sam's server"
        sam.address = "http://192.0.2.20:27587"
        let toSam = ChosenServer(id: "srv-sam", name: "Sam's server", address: sam.address)
        func follows(_ server: FakeControlServer) -> Int {
            server.requests.filter { $0.hasPrefix("POST /api/control/server") && $0.contains("srv-sam") }.count
        }
        for way in ["answered", "lost", "try now", "old server"] {
            var joined = FakeStatus()
            joined.state = "joined"
            joined.server = FakeStatus.Server()
            let server = try await fake(joined)
            try harness.writeProgram(control: server)
            harness.keys.key = "wmo_machine"
            let worker = harness.controller()
            worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
            await eventually(10, "joined") { worker.status?.state == .joined }
            if way == "lost" { server.loseServerAnswer = (false, sam) }
            worker.choose(toSam)
            await eventually(10, "sent: \(way)") { follows(server) == 1 }
            switch way {
            case "answered", "lost":
                server.loseServerAnswer = nil
                // Before the lost answer's own status: the program forgot
                // Robin's and doesn't follow Sam's yet.
                server.update { $0.server = nil; $0.state = "finding" }
            case "try now":
                server.update { $0.server = sam; $0.state = "unreachable" }
                await eventually(10, "unreachable") { worker.status?.state == .unreachable }
                worker.restart()
                await eventually(10, "back") { worker.running && worker.status?.state == .unreachable }
                server.update { $0.server = nil; $0.state = "finding" }
            default:
                await eventually(10, "taken") { harness.keys.key == nil }
                worker.restart()
                await eventually(10, "back") { worker.running }
                server.update { $0.server = FakeStatus.Server(); $0.state = "joined" }
            }
            await eventually(10, "told again: \(way)") { follows(server) == 2 }
            XCTAssertEqual(worker.chosen?.id, "srv-sam", way)
            if way != "old server" {
                server.update { $0.plays = 3 }
                await eventually(10, "the next status") { worker.status?.rev == server.current.rev }
                server.update { $0.plays = 4 }
                await eventually(10, "the next status") { worker.status?.rev == server.current.rev }
                XCTAssertEqual(follows(server), 2, "once, not at every status: \(way)")
            }
            await withCheckedContinuation { done in worker.stop { done.resume() } }
            server.stop()
        }
    }

    /// Leave tells the program nothing after it: not the server it left,
    /// though the program says it has left before it answers, whether the
    /// app told it the server this time or it already followed it.
    func testLeaveTellsTheProgramNoServerAfter() async throws {
        for toldThisRun in [true, false] {
            var status = FakeStatus()
            if !toldThisRun {
                status.state = "joined"
                status.server = FakeStatus.Server()
            }
            let server = try await fake(status)
            try harness.writeProgram(control: server)
            harness.keys.key = "wmo_machine"
            let worker = harness.controller()
            worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
            if toldThisRun {
                await eventually(10, "told") { server.requests.contains { $0.hasPrefix("POST /api/control/server") } }
                server.update { $0.state = "joined"; $0.server = FakeStatus.Server() }
            }
            await eventually(10, "joined") { worker.status?.state == .joined }
            server.leaveAnswersAfter = 0.5
            _ = await worker.leave()
            let log = server.requests
            let leftAt = try XCTUnwrap(log.firstIndex { $0.hasPrefix("POST /api/control/leave") })
            XCTAssertEqual(log[(leftAt + 1)...].filter { $0.hasPrefix("POST /api/control/server") }, [],
                           "told this run: \(toldThisRun)")
            server.stop()
        }
    }

    // MARK: The program's check

    var program: URL { harness.root.appendingPathComponent("watchmymedia") }

    /// A program that fails its check before it runs never runs, and
    /// nothing else starts from the bundle: not again, not Try Now, not
    /// the service. The menu, the top of Settings and setup say why.
    func testAProgramThatFailsItsCheckNeverRuns() async throws {
        let server = try await fake(FakeStatus())
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        harness.check.refuse(program)
        let worker = harness.controller()
        var quits = 0
        worker.quitForUpdate = { quits += 1 }
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        worker.start()
        XCTAssertFalse(worker.running)
        XCTAssertEqual(worker.programFault, .notOurs(puttingBack: false))
        worker.start()
        worker.restart()
        await worker.runAsService(true)
        XCTAssertFalse(worker.runsAsService)
        XCTAssertFalse(worker.checkProgram())
        XCTAssertEqual(harness.check.files, [program.path], "checked once, then refused without looking")
        XCTAssertEqual(harness.check.processes, [])
        XCTAssertFalse(FileManager.default.fileExists(atPath: harness.environmentFile.path), "it never ran")
        XCTAssertEqual(quits, 0, "nothing kept to put back")

        let menu = WorkerSummary.of(worker.status, server: worker.serverName, running: worker.running,
                                    lastReached: nil, setUp: true, program: worker.programFault)
        XCTAssertEqual(menu, WorkerSummary(mark: .problem, title: "This copy of WatchMyMedia can't convert",
                                           detail: "Download WatchMyMedia again", action: nil))
        XCTAssertEqual(SetupFault.afterJoining(nil, program: worker.programFault), .notOurs(puttingBack: false))
        XCTAssertEqual(SetupContext(step: .joining, program: worker.programFault).page(for: nil), .fault(.notOurs(puttingBack: false)))
    }

    /// A program that passed its check but whose process fails the second
    /// is stopped before it's given the key, with what it started before
    /// it was checked, and isn't started again.
    func testAProcessThatFailsItsCheckIsStoppedBeforeItHearsTheKey() async throws {
        let server = try await fake(FakeStatus())
        let forks = harness.root.appendingPathComponent("forked.pid")
        try harness.writeProgram(control: server, forks: forks)
        harness.keys.key = "wmo_machine"
        harness.check.processPasses = { [harness] _ in harness.refuseOnceItForks(forks) }
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        worker.start()
        XCTAssertEqual(worker.programFault, .notOurs(puttingBack: false))
        let pid = try XCTUnwrap(harness.check.processes.first)
        let child = try harness.forked(forks)
        defer { kill(child, SIGKILL) }
        await eventually(10, "stopped") { kill(pid, 0) != 0 }
        await eventually(10, "what it started stopped too") { kill(child, 0) != 0 }
        XCTAssertNil(harness.keyGiven(), "never told the key")
        XCTAssertFalse(worker.running)
        worker.start()
        XCTAssertEqual(harness.check.processes, [pid], "nothing started again")
    }

    /// A refused program has the app the installer kept put back, by that
    /// app's own program once it passes the same checks, with this app's
    /// version, as the installer is started: then the app quits, as for an
    /// update, without asking. A kept program that fails either check is
    /// stopped, and nothing is put back.
    func testARefusedProgramPutsBackTheKeptApp() async throws {
        let server = try await fake(FakeStatus())
        try harness.writeProgram(control: server)
        try harness.writeKeptProgram()
        let kept = KeptApp.program(in: harness.folder)
        XCTAssertEqual(kept.path, harness.folder.path + "/update/kept/WatchMyMedia.app/Contents/Helpers/watchmymedia")
        for way in ["passes", "its file fails", "its process fails"] {
            try? FileManager.default.removeItem(at: harness.putBackFile)
            // Each as a first refusal of this version.
            harness.defaults.removeObject(forKey: "workerPutBackTried")
            let check = harness.check
            check.refused = [program.path]
            if way == "its file fails" { check.refuse(kept) }
            check.processPasses = { _ in way != "its process fails" }
            let worker = harness.controller()
            var quits = 0
            worker.quitForUpdate = { quits += 1 }
            worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
            worker.start()
            XCTAssertTrue(check.files.last == kept.path, way)
            if way == "passes" {
                XCTAssertEqual(quits, 1)
                XCTAssertTrue(worker.puttingBack)
                XCTAssertEqual(worker.programFault, .notOurs(puttingBack: true))
                await eventually(10, "put back") { FileManager.default.fileExists(atPath: harness.putBackFile.path) }
                XCTAssertEqual(try String(contentsOf: harness.putBackFile, encoding: .utf8), "worker-update --put-back \(Versions.app)\n")
                let env = try String(contentsOf: harness.putBackEnvironmentFile, encoding: .utf8)
                XCTAssertTrue(env.contains("WATCHMYMEDIA_WORKER_DIR=\(harness.folder.path)\n"))
                XCTAssertTrue(env.contains("WATCHMYMEDIA_WORKER_INSTALL=macos-app\n"))
                XCTAssertFalse(env.contains("WATCHMYMEDIA_WORKER_KEY"))
                XCTAssertTrue(worker.quitsForUpdate, "Quit doesn't ask")
            } else {
                XCTAssertEqual(quits, 0, way)
                XCTAssertFalse(worker.puttingBack, way)
                XCTAssertFalse(worker.quitsForUpdate, way)
                XCTAssertEqual(worker.programFault, .notOurs(puttingBack: false), way)
                if way == "its process fails" {
                    let pid = try XCTUnwrap(check.processes.last)
                    await eventually(10, "stopped") { kill(pid, 0) != 0 }
                }
            }
        }
    }

    /// The put back as the app starts it, run by the real program (set
    /// WATCHMYMEDIA_MAC_TEST_SERVER to a built `watchmymedia`): it takes
    /// the app's arguments and environment, finds the worker's folder, and,
    /// with nothing kept there, refuses in the worker's log.
    func testThePutBackRunsTheRealCommand() async throws {
        guard let binary = ProcessInfo.processInfo.environment["WATCHMYMEDIA_MAC_TEST_SERVER"] else {
            throw XCTSkip("set WATCHMYMEDIA_MAC_TEST_SERVER to a built server for the real put back")
        }
        let kept = KeptApp.program(in: harness.folder)
        try FileManager.default.createDirectory(at: kept.deletingLastPathComponent(), withIntermediateDirectories: true)
        try FileManager.default.copyItem(at: URL(fileURLWithPath: binary), to: kept)
        let log = harness.root.appendingPathComponent("logs/worker.log")
        let installer = WorkerInstaller(program: harness.root.appendingPathComponent("watchmymedia"), logURL: log,
                                        every: .seconds(60), check: StandInCheck())
        XCTAssertTrue(installer.putBack("3.3.2", folder: harness.folder))
        await eventually(30, "its answer in the log") {
            ((try? String(contentsOf: log, encoding: .utf8)) ?? "").contains("the installer keeps no app to put back for that version")
        }
        XCTAssertTrue(FileManager.default.fileExists(atPath: harness.folder.appendingPathComponent("update/lock").path), "it took the installer's lock")
    }

    /// A put back that failed leaves this app as it was, and the next time
    /// it opens it isn't tried again for the same version: the card says
    /// to download it again. Once the program passes, it's forgotten.
    func testAFailedPutBackIsntTriedAgainForTheSameVersion() async throws {
        let server = try await fake(FakeStatus())
        try harness.writeProgram(control: server)
        try harness.writeKeptProgram()
        let kept = KeptApp.program(in: harness.folder)
        harness.check.refuse(program)
        func open() -> (WorkerController, () -> Int) {
            let worker = harness.controller()
            var quits = 0
            worker.quitForUpdate = { quits += 1 }
            worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
            worker.start()
            return (worker, { quits })
        }
        func putBacks() -> Int {
            ((try? String(contentsOf: harness.putBackFile, encoding: .utf8)) ?? "").split(separator: "\n").count
        }
        let (first, firstQuits) = open()
        XCTAssertEqual(firstQuits(), 1)
        XCTAssertTrue(first.puttingBack)
        await eventually(10, "put back") { putBacks() == 1 }

        // It failed: the app is opened again as it was.
        let (again, againQuits) = open()
        XCTAssertEqual(againQuits(), 0)
        XCTAssertFalse(again.puttingBack)
        XCTAssertEqual(again.programFault, .notOurs(puttingBack: false))
        XCTAssertEqual(harness.check.files.filter { $0 == kept.path }.count, 1, "the kept app isn't run again")
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(putBacks(), 1)

        // A copy whose program passes forgets it.
        harness.check.refused = []
        let (passing, _) = open()
        XCTAssertNil(passing.programFault)
        await withCheckedContinuation { done in passing.stop { done.resume() } }
        harness.check.refuse(program)
        let (later, laterQuits) = open()
        XCTAssertEqual(laterQuits(), 1)
        XCTAssertTrue(later.puttingBack)
        await eventually(10, "put back again") { putBacks() == 2 }
    }

    /// A refusal cancels the installer's next try: its wake, due while the
    /// program still drains (the status still there), starts nothing, nor
    /// looks at the program again.
    func testARefusalCancelsTheInstallersNextTry() async throws {
        harness.installAgain = .milliseconds(500)
        let server = try await fake(needsUpdate("3.3.1"))
        // A program that takes its time to drain: it outlasts both SIGTERMs.
        let program = harness.root.appendingPathComponent("watchmymedia")
        try Data("""
            #!/bin/sh
            if [ "$1" = worker-update ]; then printf '%s\\n' "$2" >> '\(harness.updatesFile.path)'; exit 0; fi
            printf '%s' '{"address":"127.0.0.1:\(server.port)","token":"\(server.token)"}' > "$WATCHMYMEDIA_WORKER_DIR/control.json"
            trap '' TERM
            while :; do /bin/sleep 0.05; done

            """.utf8).write(to: program)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: program.path)
        let worker = harness.controller()
        worker.start()
        await eventually(10, "the installer") { self.harness.updatesStarted() == ["3.3.1"] }
        server.update { $0.update?.state = "failed"; $0.update?.error = "download" }
        await eventually(10, "failed") { worker.status?.update?.state == .failed }
        harness.check.refuse(program)
        await worker.runAsService(true)
        XCTAssertEqual(worker.programFault, .notOurs(puttingBack: false))
        let looked = harness.check.files.count
        try await Task.sleep(for: .milliseconds(1200))
        XCTAssertNotNil(worker.status, "still draining")
        XCTAssertEqual(harness.check.files.count, looked, "the wake looked again")
        XCTAssertEqual(harness.updatesStarted(), ["3.3.1"])
        await eventually(15, "stopped at last") { !worker.running }
    }

    /// The installer's program is checked as the worker's is: one whose
    /// file changed after the worker started, or whose process fails, is
    /// refused, and the worker running stops.
    func testTheInstallersProgramIsCheckedToo() async throws {
        for way in ["file", "process"] {
            var joined = FakeStatus()
            joined.state = "joined"
            joined.server = FakeStatus.Server()
            let server = try await fake(joined)
            try harness.writeProgram(control: server)
            try? FileManager.default.removeItem(at: harness.updatesFile)
            let check = harness.check
            check.refused = []
            check.processPasses = { _ in true }
            let worker = harness.controller()
            worker.start()
            await eventually(10, "joined: \(way)") { worker.status?.state == .joined }
            let started = check.processes.count
            let forks = harness.root.appendingPathComponent("forked-\(way).pid")
            if way == "file" {
                check.refuse(program)
            } else {
                // The worker has gone on to cat, so its script isn't read again.
                try harness.writeProgram(control: server, forks: forks)
                check.processPasses = { [harness] in $0 < started || harness.refuseOnceItForks(forks) }
            }
            server.update { $0.state = "needs_update"; $0.update = FakeStatus.Update(version: "3.3.1") }
            await eventually(10, "refused: \(way)") { worker.programFault != nil }
            XCTAssertEqual(worker.programFault, .notOurs(puttingBack: false), way)
            await eventually(10, "stopped: \(way)") { !worker.running }
            if way == "file" {
                XCTAssertEqual(harness.updatesStarted(), [], "never ran")
                XCTAssertEqual(check.processes.count, started)
            } else {
                let pid = try XCTUnwrap(check.processes.last)
                XCTAssertEqual(check.processes.count, started + 1)
                let child = try harness.forked(forks)
                defer { kill(child, SIGKILL) }
                await eventually(10, "stopped") { kill(pid, 0) != 0 }
                await eventually(10, "what it started stopped too") { kill(child, 0) != 0 }
            }
            server.stop()
        }
    }

    /// Ask Again and Join as a New Machine change the program's key: the
    /// Keychain's goes only once the program took the request, and one it
    /// didn't take says so.
    func testAKeyRequestThatFailedKeepsTheKeyAndSaysSo() async throws {
        var duplicate = FakeStatus()
        duplicate.state = "removed"
        duplicate.error = "duplicate"
        duplicate.duplicateFrom = "192.0.2.40"
        duplicate.server = FakeStatus.Server()
        let server = try await fake(duplicate)
        try harness.writeProgram(control: server)
        harness.keys.key = "wmo_machine"
        let worker = harness.controller()
        worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        await eventually(10, "the fault") { worker.status?.duplicateFrom == "192.0.2.40" }
        server.stop()
        await worker.joinAsNewMachine()
        XCTAssertEqual(harness.keys.key, "wmo_machine", "a new machine the program didn't make")
        XCTAssertEqual(worker.actionFailed, "This Mac's worker isn't answering. Try again in a moment.")
        await worker.askAgain()
        XCTAssertEqual(harness.keys.key, "wmo_machine", "a removal the program didn't ask again after")
        XCTAssertEqual(worker.actionFailed, WorkerController.notAnswering)
        // Setup's page shows it under the card, as Settings does.
        let setup = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/WatchMyMedia/SetupWindow.swift"), encoding: .utf8)
        XCTAssertTrue(setup.contains("if let failed = worker.actionFailed {"))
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
    /// removal the program forgets its own key for: not after one where
    /// the server no longer knows this Mac, which it asks again with its
    /// key, nor after one this app can't read.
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
        // The program asks with the key it has, and the Keychain's is its
        // only lasting copy.
        await worker.askAgain()
        XCTAssertTrue(server.requests.contains("POST /api/control/ask-again {}"))
        XCTAssertEqual(harness.keys.key, "wmo_machine", "the server no longer knows this Mac: the program keeps its key")

        server.update { $0.state = "removed"; $0.error = "from_a_newer_program" }
        await eventually(10, "the unknown fault") { worker.status?.error == .unknown }
        XCTAssertEqual(harness.keys.key, "wmo_machine", "a reason this app doesn't know revokes nothing")
        await worker.askAgain()
        XCTAssertEqual(harness.keys.key, "wmo_machine", "nor asking again after it")
        server.update { $0.state = "removed"; $0.error = "duplicate" }
        await eventually(10, "the duplicate") { worker.status?.error == .duplicate }
        await worker.askAgain()
        XCTAssertNil(harness.keys.key, "the program forgets its key after any other removal")
        harness.keys.key = "wmo_machine"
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

    private func needsUpdate(_ version: String) -> FakeStatus {
        var status = FakeStatus()
        status.state = "needs_update"
        status.server = FakeStatus.Server()
        status.server?.version = version
        status.update = FakeStatus.Update(version: version)
        return status
    }

    /// The bundle's installer starts for the version the program names,
    /// up or down, whatever state brings it: once a version, not while a
    /// step of it is under way, never with Update automatically off, and
    /// with nothing but the worker's folder to find its control address.
    func testTheInstallerStartsOnceForEachVersion() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        // The app's own environment, as one started from a shell may have:
        // none of it reaches the installer.
        setenv("WATCHMYMEDIA_WORKER_KEY", "wmo_from_the_shell", 1)
        defer { unsetenv("WATCHMYMEDIA_WORKER_KEY") }
        let worker = harness.controller()
        worker.start()
        await eventually(10, "joined") { worker.status?.state == .joined }
        XCTAssertEqual(harness.updatesStarted(), [], "no version named, none installed")

        server.update { $0.state = "needs_update"; $0.update = FakeStatus.Update(version: "3.3.1") }
        await eventually(10, "the installer for 3.3.1") { self.harness.updatesStarted() == ["3.3.1"] }
        let env = try String(contentsOf: harness.updateEnvironmentFile, encoding: .utf8)
        XCTAssertTrue(env.contains("WATCHMYMEDIA_WORKER_DIR=\(harness.folder.path)\n"))
        XCTAssertTrue(env.contains("WATCHMYMEDIA_WORKER_INSTALL=macos-app\n"))
        for absent in ["WATCHMYMEDIA_WORKER_KEY", "WATCHMYMEDIA_EXIT_ON_STDIN_EOF", "WATCHMYMEDIA_WORKER_KEY_STDIN"] {
            XCTAssertFalse(env.contains(absent + "="), absent)
        }

        // The same version again, and its steps as the installer says them
        // (waiting for the plays drains the worker: a test of its own).
        for step in ["downloading", "installing", "failed"] {
            server.update { $0.update?.state = step; $0.measuredPlays += 1 }
            await eventually(10, step) { worker.status?.update?.state?.rawValue == step }
        }
        // Another version while a step is under way waits for it.
        server.update { $0.update = FakeStatus.Update(version: "3.3.2", state: "downloading") }
        await eventually(10, "3.3.2 downloading") { worker.status?.update?.version == "3.3.2" }
        // Off: nothing runs, the version still named.
        server.update { $0.update = FakeStatus.Update(version: "3.3.3"); $0.autoUpdate = false }
        await eventually(10, "turned off") { worker.status?.updatesAutomatically == false }
        // Below the floor, or not a release: nothing either.
        server.update { $0.update = FakeStatus.Update(version: "3.2.9"); $0.autoUpdate = nil }
        await eventually(10, "below the floor") { worker.status?.update?.version == "3.2.9" }
        server.update { $0.update = FakeStatus.Update(version: "not-a-release") }
        await eventually(10, "not a release") { worker.status?.update?.version == "not-a-release" }
        // Down to an older release from the floor up.
        server.update { $0.update = FakeStatus.Update(version: "3.3.0"); $0.server?.version = "3.3.0" }
        await eventually(10, "the installer for 3.3.0") { self.harness.updatesStarted() == ["3.3.1", "3.3.0"] }
        server.update { $0.measuredPlays += 1 }
        await eventually(10, "the status after") { worker.status?.measuredPlays == server.current.measuredPlays }
        try await Task.sleep(for: .seconds(1))
        XCTAssertEqual(harness.updatesStarted(), ["3.3.1", "3.3.0"])
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// One version that fails is tried again once the wait has passed, not
    /// at each status (the installer waits longer itself), and also when
    /// the installer ended without a word, with no status since.
    func testTheInstallerIsStartedAgainAfterTheWait() async throws {
        harness.installAgain = .milliseconds(800)
        let server = try await fake(needsUpdate("3.3.1"))
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        worker.start()
        await eventually(10, "the installer") { self.harness.updatesStarted() == ["3.3.1"] }
        server.update { $0.update?.state = "failed"; $0.update?.error = "download" }
        await eventually(10, "failed") { worker.status?.update?.state == .failed }
        XCTAssertEqual(harness.updatesStarted(), ["3.3.1"], "not at once")
        await eventually(10, "again after the wait") { self.harness.updatesStarted() == ["3.3.1", "3.3.1"] }
        // The stand-in says nothing, and the status stays as it was.
        let rev = worker.status?.rev
        await eventually(10, "again with no status since") { self.harness.updatesStarted().count == 3 }
        XCTAssertEqual(worker.status?.rev, rev)
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// Before anyone logs in, the service installs by itself as root: the
    /// app starts nothing.
    func testTheServiceInstallsByItself() async throws {
        let program = try await fake(needsUpdate("3.3.1"))
        let items = FakeItems()
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(program)
        let app = try harness.app(role: .worker, control: nil, items: items) { _ in true }
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "the service's status") { app.worker.runsAsService && app.worker.status?.update?.version == "3.3.1" }
        program.update { $0.measuredPlays += 1 }
        await eventually(10, "the status after") { app.worker.status?.measuredPlays == program.current.measuredPlays }
        // Long enough for one started to have said so, on a busy Mac too.
        try await Task.sleep(for: .seconds(1))
        XCTAssertEqual(harness.updatesStarted(), [])
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Waiting for the plays, the app closes its worker's stdin, which
    /// drains it, with no signal to hurry it; once it ends, the app quits
    /// for the installer, which opens it again itself.
    func testWaitingForPlaysDrainsTheWorkerThenQuits() async throws {
        let server = try await fake(needsUpdate("3.3.1"))
        let app = try harness.app(role: .worker, control: server, items: FakeItems()) { _ in true }
        try Data().write(to: harness.drainHold)
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "the installer") { self.harness.updatesStarted() == ["3.3.1"] }
        server.update { $0.update?.state = "waiting_for_plays"; $0.plays = 1 }
        await eventually(10, "draining") { app.worker.drainingForUpdate }
        XCTAssertTrue(app.worker.running, "it goes on until its plays have moved")
        XCTAssertFalse(QuitRule.asks(role: .worker, converting: 1, updating: app.worker.drainingForUpdate, loggingOut: false),
                       "quitting for the update asks nothing")
        XCTAssertEqual(harness.quits, 0)
        try FileManager.default.removeItem(at: harness.drainHold)
        await eventually(10, "quit") { self.harness.quits == 1 }
        XCTAssertFalse(app.worker.running)
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertFalse(app.worker.running, "not started again")
        XCTAssertEqual(harness.reopened, [], "the installer opens it again")
    }

    /// Installing failed while it drained, as when the plays took too long
    /// to move: it converts again, and the app stays.
    func testAFailedInstallKeepsTheWorkerConverting() async throws {
        let server = try await fake(needsUpdate("3.3.1"))
        let app = try harness.app(role: .worker, control: server, items: FakeItems()) { _ in true }
        try Data().write(to: harness.drainHold)
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "running") { app.worker.status?.update?.version == "3.3.1" }
        server.update { $0.update?.state = "waiting_for_plays" }
        await eventually(10, "draining") { app.worker.drainingForUpdate }
        server.update { $0.update?.state = "failed"; $0.update?.error = "plays" }
        await eventually(10, "failed") { app.worker.status?.update?.state == .failed }
        let started = try String(contentsOf: harness.environmentFile, encoding: .utf8)
        try FileManager.default.removeItem(at: harness.environmentFile)
        try FileManager.default.removeItem(at: harness.drainHold)
        await eventually(15, "started again") { FileManager.default.fileExists(atPath: self.harness.environmentFile.path) }
        XCTAssertFalse(started.isEmpty)
        XCTAssertEqual(harness.quits, 0)
        XCTAssertFalse(app.worker.drainingForUpdate)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// A bundle as the installer leaves one, with its version.
    private func bundle(_ version: String, in folder: URL) throws -> URL {
        let app = folder.appendingPathComponent("WatchMyMedia.app")
        let contents = app.appendingPathComponent("Contents")
        try FileManager.default.createDirectory(at: contents, withIntermediateDirectories: true)
        let info = try PropertyListSerialization.data(fromPropertyList: ["CFBundleShortVersionString": version], format: .xml, options: 0)
        try info.write(to: contents.appendingPathComponent("Info.plist"))
        return app
    }

    /// The service's installer swaps the bundle under the app: the app
    /// sees the folder it is in change, and another version there.
    func testAReplacedBundleIsNoticed() async throws {
        let apps = harness.root.appendingPathComponent("Applications")
        let app = try bundle("3.3.0", in: apps)
        let replacement = AppReplacement(bundle: app, running: "3.3.0")
        var replaced = 0
        replacement.watch { replaced += 1 }
        defer { replacement.cancel() }
        try await Task.sleep(for: .milliseconds(200))
        // Something else in the folder, and the new copy made beside it.
        let staging = apps.appendingPathComponent(".staging")
        let new = try bundle("3.3.1", in: staging)
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(replaced, 0, "the same version where the app is")
        try FileManager.default.moveItem(at: app, to: apps.appendingPathComponent("old.app"))
        try FileManager.default.moveItem(at: new, to: app)
        await eventually(10, "the new version noticed") { replaced == 1 }
        XCTAssertEqual(Versions.of(bundle: app), "3.3.1")
    }

    /// Replaced under the service, the app opens again as the new version;
    /// replaced while it runs the worker itself, the installer that did it
    /// opens it, and the app does nothing.
    func testTheAppOpensAgainOnlyWhenTheServiceReplacedIt() async throws {
        let apps = harness.root.appendingPathComponent("Applications")
        let app = try bundle("3.3.0", in: apps)
        harness.replacement = AppReplacement(bundle: app, running: "3.3.0")
        let program = try await fake(needsUpdate("3.3.1"))
        let items = FakeItems()
        items.set(.beforeLogin)
        harness.defaults.set(true, forKey: "workerRunsAsService")
        try harness.runService(program)
        let model = try harness.app(role: .worker, control: nil, items: items) { _ in true }
        model.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        model.launched()
        await eventually(10, "the service") { model.worker.runsAsService && model.worker.status != nil }
        let new = try bundle("3.3.1", in: harness.root.appendingPathComponent("staging"))
        try FileManager.default.moveItem(at: app, to: apps.appendingPathComponent("old.app"))
        try FileManager.default.moveItem(at: new, to: app)
        await eventually(10, "opened again") { self.harness.reopened == [app] }
        XCTAssertEqual(harness.quits, 1)
        await withCheckedContinuation { done in model.worker.stop { done.resume() } }

        // In the app, the installer opens it.
        harness.defaults.set(false, forKey: "workerRunsAsService")
        let here = try harness.app(role: .worker, control: nil, items: FakeItems()) { _ in true }
        XCTAssertFalse(here.worker.runsAsService)
        here.appReplaced()
        XCTAssertEqual(harness.reopened, [app])
        XCTAssertEqual(harness.quits, 1)
    }

    /// The app opens again only once the one running has quit.
    func testReopenWaitsForTheAppToQuit() async throws {
        let opened = harness.root.appendingPathComponent("opened.txt")
        let open = harness.root.appendingPathComponent("open")
        try Data("#!/bin/sh\nprintf '%s' \"$1\" > '\(opened.path)'\n".utf8).write(to: open)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: open.path)
        let running = Process()
        running.executableURL = URL(fileURLWithPath: "/bin/sleep")
        running.arguments = ["1"]
        try running.run()
        let app = URL(fileURLWithPath: "/Applications/WatchMyMedia.app")
        try AppReplacement.reopen(app, after: running.processIdentifier, open: open.path)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertFalse(FileManager.default.fileExists(atPath: opened.path), "the app still runs")
        await eventually(10, "opened once it quit") { (try? String(contentsOf: opened, encoding: .utf8)) == app.path }
    }

    /// Sign In and Approve… opens the page for the program's request, by
    /// its id; the code goes in no address the app builds or sends. With
    /// no id from the program, there's no link, only the code.
    func testTheApprovalLinkHoldsTheRequestNeverTheCode() async throws {
        var waiting = FakeStatus()
        waiting.state = "waiting"
        waiting.code = "4F7K"
        waiting.request = "0123456789abcdef"
        waiting.server = FakeStatus.Server()
        let server = try await fake(waiting)
        let app = try harness.app(role: .worker, control: server, items: FakeItems()) { _ in true }
        app.setup.step = .joining
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "waiting") { app.setup.page == .approve(code: "4F7K") }
        let link = try XCTUnwrap(app.setup.approvalLink)
        XCTAssertEqual(link, URL(string: "http://192.0.2.10:27587/settings/transcoding/approve?request=0123456789abcdef&from=app"))

        // Every address the app built or sent while waiting.
        let built = [link.absoluteString, app.worker.status?.serverURL?.absoluteString ?? ""] + server.requests
        for address in built {
            XCTAssertFalse(address.localizedCaseInsensitiveContains("4F7K"), address)
        }

        server.update { $0.request = nil }
        await eventually(10, "no request id") { app.worker.status?.request == nil && app.worker.status != nil }
        XCTAssertEqual(app.setup.page, .approve(code: "4F7K"), "the code still shows")
        XCTAssertNil(app.setup.approvalLink)
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// The approval page's grant reaches the program, which joins at once;
    /// another request's grant is refused and changes nothing; an address
    /// that isn't the page's sends nothing.
    func testTheApprovalPagesGrantIsRedeemed() async throws {
        var waiting = FakeStatus()
        waiting.state = "waiting"
        waiting.code = "4F7K"
        waiting.server = FakeStatus.Server()
        let server = try await fake(waiting)
        let mine = try XCTUnwrap(ApprovalGrant(request: "0123456789abcdef", grant: "Q2xhdWRlIHdyb3RlIHRoaXMgZ3JhbnQgZm9yIHRlc3Q"))
        server.grant = mine
        let app = try harness.app(role: .worker, control: server, items: FakeItems()) { _ in true }
        app.setup.step = .joining
        app.worker.choose(ChosenServer(id: "srv-robin", name: "Robin's server", address: "http://192.0.2.10:27587"))
        await eventually(10, "waiting") { app.worker.status?.state == .waiting }
        XCTAssertEqual(app.setup.page, .approve(code: "4F7K"))
        let redeemed = { server.requests.filter { $0.hasPrefix("POST /api/control/redeem") } }

        app.setup.approvalEnded(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approved?request=0123456789abcdef&grant=\(mine.grant)")!))
        app.setup.approvalEnded(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approved?request=XYZ&grant=\(mine.grant)")!))
        app.setup.approvalEnded(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://approved")!))
        app.setup.approvalEnded(ApprovalSheet.result(from: URL(string: "watchmymedia-worker://closed")!))
        await eventually(10, "joined at once") { app.worker.status?.state == .testing }
        XCTAssertEqual(redeemed(), [#"POST /api/control/redeem {"grant":"Q2xhdWRlIHdyb3RlIHRoaXMgZ3JhbnQgZm9yIHRlc3Q","request":"0123456789abcdef"}"#])

        // Another request's grant: refused, and the request goes on waiting.
        server.update { $0.state = "waiting"; $0.code = "4F7K" }
        await eventually(10, "waiting again") { app.worker.status?.state == .waiting }
        let other = try XCTUnwrap(ApprovalGrant(request: "fedcba9876543210", grant: mine.grant))
        app.setup.approvalEnded(.approved(other))
        await eventually(10, "the second") { redeemed().count == 2 }
        server.update { $0.measuredPlays += 1 }
        await eventually(10, "the status after") { app.worker.status?.measuredPlays == server.current.measuredPlays }
        XCTAssertEqual(app.worker.status?.state, .waiting)
        XCTAssertNil(app.worker.actionFailed, "nothing said")
        XCTAssertEqual(app.setup.page, .approve(code: "4F7K"))
        await withCheckedContinuation { done in app.worker.stop { done.resume() } }
    }

    /// Update automatically is the program's: the switch reads its status
    /// and sets it there.
    func testUpdateAutomaticallyIsTheProgramsSetting() async throws {
        let server = try await fake(needsUpdate("3.3.0"))
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        worker.start()
        await eventually(10, "the status") { worker.status != nil }
        XCTAssertTrue(worker.updatesAutomatically, "left out: on")
        worker.setUpdatesAutomatically(false)
        await eventually(10, "off") { !worker.updatesAutomatically }
        XCTAssertTrue(server.requests.contains(#"POST /api/control/settings {"autoUpdate":false}"#))
        worker.setUpdatesAutomatically(true)
        await eventually(10, "on") { worker.updatesAutomatically }
        XCTAssertTrue(server.requests.contains(#"POST /api/control/settings {"autoUpdate":true}"#))
        XCTAssertNil(server.current.autoUpdate)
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

    /// A control.json whose address isn't the program's own (left by one
    /// that ended, its port taken since) gets no token and no trust: the
    /// app sends it nothing and shows nothing from it.
    func testAControlFileTheProgramDoesntAnswerIsNotFollowed() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        var asked: [WorkerControlFile] = []
        harness.answers = { asked.append($0); return false }
        let worker = harness.controller()
        worker.start()
        await eventually(10, "the file read") { !asked.isEmpty }
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertTrue(server.requests.isEmpty, "\(server.requests)")
        XCTAssertNil(worker.status)
        XCTAssertEqual(asked.first?.token, server.token)
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// By default the app checks the program itself: here the address is
    /// the tests' own process, not the program's file, so it gets nothing.
    func testTheAppChecksTheProgramByDefault() async throws {
        let server = try await fake(FakeStatus())
        try harness.writeProgram(control: server)
        let worker = WorkerController(folder: harness.folder, helpers: harness.root,
                                      logURL: harness.root.appendingPathComponent("logs/worker.log"), service: harness.service,
                                      claims: harness.claims, keys: harness.keys, defaults: harness.defaults, session: session,
                                      check: harness.check)
        worker.start()
        await eventually(10, "control.json") { FileManager.default.fileExists(atPath: harness.folder.appendingPathComponent("control.json").path) }
        try await Task.sleep(for: .milliseconds(800))
        XCTAssertTrue(server.requests.isEmpty, "\(server.requests)")
        XCTAssertNil(worker.status)
        await withCheckedContinuation { done in worker.stop { done.resume() } }
    }

    /// A blank field keeps the name; one the server can't take stays in the
    /// field and says so, and neither is sent.
    func testANameTheServerCantTakeIsntSent() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        try harness.writeProgram(control: server)
        let worker = harness.controller()
        worker.start()
        await eventually(10, "joined") { worker.status?.state == .joined }
        XCTAssertEqual(worker.rename("   "), "Robin's Mac mini")
        XCTAssertNil(worker.actionFailed)
        XCTAssertEqual(worker.rename("..."), "...")
        XCTAssertEqual(worker.actionFailed, "That name can't be used on Robin's server. Choose another.")
        XCTAssertEqual(worker.rename("Studio\u{00A0}Mini"), "Studio Mini")
        await eventually(5, "the name") { worker.status?.name == "Studio Mini" }
        XCTAssertFalse(server.requests.contains { $0.contains(#""name":"   ""#) || $0.contains(#""name":"...""#) || $0.contains(#""name":"Mac""#) })
        // Settings' field shows the name rename gives, on Return and on leaving it.
        let settings = try String(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/WatchMyMedia/SettingsWindow.swift"), encoding: .utf8)
        XCTAssertTrue(settings.contains(".onSubmit { name = worker.rename(name) }"))
        XCTAssertTrue(settings.contains(".onChange(of: naming) { _, now in if !now { name = worker.rename(name) } }"))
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

    /// A refused program is the server's program too: Use as a Server…
    /// asks nothing and starts nothing, and setup keeps the card.
    func testARefusedProgramDoesntBecomeAServer() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let control = try FakeControlServer(status: joined)
        try await control.start()
        servers.append(control)
        let app = try model(role: .worker, control: control)
        harness.check.refuse(harness.root.appendingPathComponent("watchmymedia"))
        app.setup.join(ChosenServer(id: "srv-robin", name: "Robin's server", address: nil))
        XCTAssertEqual(app.setup.page, .fault(.notOurs(puttingBack: false)), "setup says why")
        app.useAsServer()
        XCTAssertEqual(asked, [])
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(app.role, .worker)
        XCTAssertEqual(app.server.state, .stopped)
        XCTAssertEqual(app.setup.page, .fault(.notOurs(puttingBack: false)))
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
