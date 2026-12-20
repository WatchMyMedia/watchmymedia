import Foundation
import XCTest
@testable import WatchMyMedia

/// A file a server package keeps for the apps' tests, in its testdata
/// folder (server/internal/workers/testdata by default): read from the
/// repository, never copied, so the app is held to what the server writes
/// and checks.
func serverTestdata(_ name: String, of package: String = "workers") throws -> Data {
    let folder = "server/internal/\(package)"
    let file = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appendingPathComponent("\(folder)/testdata/\(name)")
    guard let data = FileManager.default.contents(atPath: file.path) else { throw MissingServerTestdata(path: file.path, package: folder) }
    return data
}

/// Said as the test's failure, in place of an unwrapped nil.
struct MissingServerTestdata: Error, CustomStringConvertible {
    let path: String
    let package: String
    var description: String {
        "\(path) is missing. The server's tests check it (\(package)); "
            + "a branch without the server's worker changes doesn't have it, so merge them first."
    }
}

/// Waits for `condition`, looking every 20 ms, up to `timeout`.
@MainActor
func eventually(_ timeout: TimeInterval = 10, _ what: String = "condition",
                file: StaticString = #filePath, line: UInt = #line, _ condition: () -> Bool) async {
    let deadline = Date().addingTimeInterval(timeout)
    while !condition() {
        if Date() > deadline {
            XCTFail("timed out waiting for \(what)", file: file, line: line)
            return
        }
        try? await Task.sleep(for: .milliseconds(20))
    }
}

/// The control client: a long poll held until something changes, a poll
/// cancelled, and the address followed again when the program restarts.
@MainActor
final class WorkerControlTests: XCTestCase {
    private var session: URLSession!
    private var servers: [FakeControlServer] = []

    override func setUp() async throws {
        session = URLSession(configuration: .ephemeral)
    }

    override func tearDown() async throws {
        session.invalidateAndCancel()
        for server in servers { server.stop() }
    }

    private func fake(_ status: FakeStatus = FakeStatus()) async throws -> FakeControlServer {
        let server = try FakeControlServer(status: status)
        try await server.start()
        servers.append(server)
        return server
    }

    /// The app talks only to the program itself: the process of this user
    /// that listens on control.json's port, running the program's file. A
    /// port nobody of this user listens on, as one another user took after
    /// the program ended, or another file, isn't it.
    func testOnlyTheProgramItselfAnswers() async throws {
        let server = try await fake()
        let file = WorkerControlFile(address: "127.0.0.1:\(server.port)", token: server.token)
        XCTAssertEqual(ControlListener.pid(listeningOn: Int(server.port)), getpid(), "the fake listens in this process")
        let running = try XCTUnwrap(ControlListener.path(of: getpid()))
        XCTAssertTrue(ControlListener.answers(file, program: URL(fileURLWithPath: running)))
        XCTAssertFalse(ControlListener.answers(file, program: URL(fileURLWithPath: "/Applications/WatchMyMedia.app/Contents/Helpers/watchmymedia")))
        server.stop()
        await eventually(5, "the port to close") { ControlListener.pid(listeningOn: Int(server.port)) == nil }
        XCTAssertFalse(ControlListener.answers(file, program: URL(fileURLWithPath: running)), "nobody of this user listens")
        XCTAssertFalse(ControlListener.answers(WorkerControlFile(address: "", token: "t"), program: URL(fileURLWithPath: running)))
    }

    /// The program's address is plain http on this Mac's loopback,
    /// whatever control.json says: the token goes nowhere else.
    func testTheControlAddressIsLoopbackOnly() {
        for address in ["127.0.0.1:27600", "http://127.0.0.1:27600", "http://127.8.9.1:1", "[::1]:27600", "http://[::1]:27600"] {
            XCTAssertNotNil(WorkerControlFile(address: address, token: "t").baseURL, address)
        }
        for address in ["localhost:27600", "https://127.0.0.1:27600", "http://192.0.2.1:27600", "http://127.0.0.1.example.com:1",
                        "http://127.0.0.1@example.com:1", "http://[::2]:1", "http://[fe80::1]:1", "ftp://127.0.0.1:1", ""] {
            XCTAssertNil(WorkerControlFile(address: address, token: "t").baseURL, address)
            XCTAssertThrowsError(try WorkerControl(file: WorkerControlFile(address: address, token: "t"), session: session), address)
        }
    }

    /// Its session keeps nothing between requests and goes through no
    /// proxy, which would see the token.
    func testTheControlSessionKeepsNothingAndUsesNoProxy() {
        let configuration = WorkerControl.session.configuration
        let proxies = configuration.connectionProxyDictionary ?? [:]
        for key in [kCFNetworkProxiesHTTPEnable, kCFNetworkProxiesHTTPSEnable, kCFNetworkProxiesSOCKSEnable,
                    kCFNetworkProxiesProxyAutoConfigEnable, kCFNetworkProxiesProxyAutoDiscoveryEnable] {
            XCTAssertEqual(proxies[key as String] as? Bool, false, key as String)
        }
        XCTAssertNil(configuration.urlCache)
        XCTAssertNil(configuration.httpCookieStorage)
        XCTAssertNil(configuration.urlCredentialStorage)
        XCTAssertFalse(configuration.httpShouldSetCookies)
    }

    /// A redirect isn't followed: the token would go with it.
    func testNoRedirectIsFollowed() async throws {
        let elsewhere = try await fake()
        let server = try await fake()
        server.redirect = "http://127.0.0.1:\(elsewhere.port)/api/control/status"
        let control = try WorkerControl(file: server.file, session: session)
        do {
            _ = try await control.status(after: nil)
            XCTFail("a redirect isn't an answer")
        } catch {
            XCTAssertEqual(error as? WorkerControl.Failure, .status(307))
        }
        XCTAssertEqual(elsewhere.requests, [])
    }

    /// Leave waits longer than the program gives the server, so the app
    /// hears whether the server was told.
    func testLeaveWaitsLongerThanTheProgram() async throws {
        let control = try WorkerControl(file: try await fake().file, session: session)
        XCTAssertGreaterThan(try control.leaveRequest().timeoutInterval, WorkerControl.programLeaveWait)
        XCTAssertEqual(WorkerControl.programLeaveWait, 15, "the program's tellLeave")
    }

    func testStatusIsHeldUntilItChanges() async throws {
        var joined = FakeStatus()
        joined.state = "joined"
        joined.server = FakeStatus.Server()
        let server = try await fake(joined)
        let control = try WorkerControl(file: server.file, session: session)

        let first = try await control.status(after: nil)
        XCTAssertEqual(first.rev, 1)
        XCTAssertEqual(first.state, .joined)

        let held = Task { try await control.status(after: first.rev) }
        await eventually(5, "a held request") { server.heldCount == 1 }
        server.update { $0.plays = 2 }
        let next = try await held.value
        XCTAssertEqual(next.rev, 2)
        XCTAssertEqual(next.plays, 2)
        XCTAssertEqual(server.requests, ["GET /api/control/status", "GET /api/control/status"])
    }

    func testCancelledPollLetsGoOfTheRequest() async throws {
        let server = try await fake()
        let control = try WorkerControl(file: server.file, session: session)
        let held = Task { try await control.status(after: 1) }
        await eventually(5, "a held request") { server.heldCount == 1 }
        held.cancel()
        do {
            _ = try await held.value
            XCTFail("a cancelled poll returned a status")
        } catch {
            XCTAssertEqual((error as? URLError)?.code, .cancelled)
        }
        // The connection closes, so the program isn't left holding it.
        await eventually(5, "the held request to go") { server.heldCount == 0 }
    }

    func testWrongTokenIsRefused() async throws {
        let server = try await fake()
        let control = try WorkerControl(file: WorkerControlFile(address: "127.0.0.1:\(server.port)", token: "wrong"), session: session)
        do {
            _ = try await control.status(after: nil)
            XCTFail("a wrong token was answered")
        } catch {
            XCTAssertEqual(error as? WorkerControl.Failure, .status(401))
        }
    }

    func testSettingsAndActionsAreSentAsTheProgramTakesThem() async throws {
        let server = try await fake()
        let control = try WorkerControl(file: server.file, session: session)
        let paused = try await control.change(WorkerSettingsChange(paused: true))
        XCTAssertTrue(paused.paused)
        _ = try await control.change(WorkerSettingsChange(maxPlays: 0, name: "Studio"))
        try await control.askAgain()
        try await control.follow(id: "srv-robin", address: "http://192.0.2.10:27587")
        let retested = try await control.retest()
        XCTAssertEqual(retested.state, .testing)
        let left = try await control.leave()
        XCTAssertEqual(left?.state, .finding, "it answers with its status, back to finding")
        XCTAssertNil(left?.server)
        XCTAssertEqual(server.requests, [
            #"POST /api/control/settings {"paused":true}"#,
            #"POST /api/control/settings {"maxPlays":0,"name":"Studio"}"#,
            "POST /api/control/ask-again {}",
            #"POST /api/control/server {"address":"http://192.0.2.10:27587","id":"srv-robin"}"#,
            "POST /api/control/retest {}",
            "POST /api/control/leave {}",
        ])
    }

    func testAddressWithOrWithoutScheme() {
        XCTAssertEqual(WorkerControlFile(address: "127.0.0.1:4100", token: "t").baseURL?.absoluteString, "http://127.0.0.1:4100")
        XCTAssertEqual(WorkerControlFile(address: "http://127.0.0.1:4100", token: "t").baseURL?.absoluteString, "http://127.0.0.1:4100")
        XCTAssertNil(WorkerControlFile(address: " ", token: "t").baseURL)
    }

    /// The controller follows one long poll, and when the program restarts
    /// with a new address and token it reads control.json again.
    func testControllerReconnectsWhenControlFileChanges() async throws {
        var first = FakeStatus()
        first.state = "joined"
        first.server = FakeStatus.Server()
        let a = try await fake(first)
        let harness = try WorkerHarness(session: session)
        defer { harness.remove() }
        try harness.writeProgram(control: a)
        let worker = harness.controller()
        worker.start()
        await eventually(10, "the first status") { worker.status?.state == .joined }
        XCTAssertTrue(worker.answering)

        a.update { $0.plays = 3 }
        await eventually(5, "the next status") { worker.status?.plays == 3 }

        // The program restarts on another port with another token.
        var second = FakeStatus()
        second.state = "paused"
        second.paused = true
        second.name = "Studio"
        second.server = FakeStatus.Server()
        let b = try await fake(second)
        a.stop()
        try b.writeControlFile(into: harness.folder)
        await eventually(10, "the new program's status") { worker.status?.name == "Studio" }
        XCTAssertEqual(worker.status?.state, .paused)
        XCTAssertTrue(worker.answering)

        await withCheckedContinuation { done in worker.stop { done.resume() } }
        XCTAssertFalse(worker.running)
        XCTAssertNil(worker.status)
    }
}

/// A worker folder, a stand-in `watchmymedia` that writes control.json and
/// records how it was started, and a key store in memory.
@MainActor
final class WorkerHarness {
    let root: URL
    let folder: URL
    /// The system service's folders, and its socket's stand-in.
    let service: ServicePaths
    let claims: FakeClaims
    var serviceFolder: URL { service.data }
    let keys = MemoryKeys()
    /// Stands in for the signature check, which the tests' scripts fail.
    let check = StandInCheck()
    let defaults: UserDefaults
    private let suite = "media.watchmy.tests.\(UUID().uuidString)"
    private let session: URLSession

    init(session: URLSession) throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        folder = root.appendingPathComponent("worker")
        service = ServicePaths(root: root.appendingPathComponent("service", isDirectory: true))
        claims = FakeClaims(service: service)
        try FileManager.default.createDirectory(at: service.root, withIntermediateDirectories: true)
        defaults = UserDefaults(suiteName: suite)!
        self.session = session
    }

    var environmentFile: URL { root.appendingPathComponent("env.txt") }
    var stdinKeyFile: URL { root.appendingPathComponent("stdin-key.txt") }
    /// The versions `worker-update` was started for, a line each, and its
    /// environment the last time.
    var updatesFile: URL { root.appendingPathComponent("updates.txt") }
    var updateEnvironmentFile: URL { root.appendingPathComponent("update-env.txt") }
    /// While this file is there, the program goes on after its stdin
    /// closes, as one whose plays haven't moved yet does: put it there
    /// before the program starts.
    var drainHold: URL { root.appendingPathComponent("drain-hold") }

    /// The versions the installer was started for.
    func updatesStarted() -> [String] {
        ((try? String(contentsOf: updatesFile, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
    }

    /// The key the program was last given on stdin, nil when none.
    func keyGiven() -> String? {
        (try? String(contentsOf: stdinKeyFile, encoding: .utf8)).flatMap { $0.isEmpty ? nil : $0 }
    }

    /// `watchmymedia`: as `worker`, it writes control.json for `control`
    /// and its environment to env.txt, then runs until its stdin closes
    /// (and `drainHold` is gone); as `serve`, it only runs until then; as
    /// `worker-update`, it records its version and environment and ends.
    ///
    /// With `forks`, it first starts a program of its own and writes that
    /// one's pid there.
    func writeProgram(control: FakeControlServer?, forks: URL? = nil) throws {
        var script = "#!/bin/sh\n"
        if let forks {
            script += "/bin/sleep 30 & echo $! > '\(forks.path).new'; mv '\(forks.path).new' '\(forks.path)'\n"
        }
        script += "if [ \"$1\" = worker-update ]; then\n"
        // Its environment first: a test that sees the version reads it next.
        script += "  env > '\(updateEnvironmentFile.path)'; printf '%s\\n' \"$2\" >> '\(updatesFile.path)'; exit 0\n"
        script += "fi\n"
        script += "if [ \"$1\" = worker ]; then\n"
        script += "  env > '\(environmentFile.path)'\n"
        script += "  if [ \"$WATCHMYMEDIA_WORKER_KEY_STDIN\" = 1 ]; then IFS= read -r key; printf '%s' \"$key\" > '\(stdinKeyFile.path)'; fi\n"
        if let control {
            script += "  printf '%s' '{\"address\":\"127.0.0.1:\(control.port)\",\"token\":\"\(control.token)\"}' > \"$WATCHMYMEDIA_WORKER_DIR/control.json\"\n"
        }
        script += "fi\n"
        script += "if [ -f '\(drainHold.path)' ]; then /bin/cat >/dev/null; while [ -f '\(drainHold.path)' ]; do /bin/sleep 0.05; done; exit 0; fi\n"
        script += "exec /bin/cat >/dev/null\n"
        let program = root.appendingPathComponent("watchmymedia")
        try Data(script.utf8).write(to: program)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: program.path)
    }

    /// How long the service may stay silent, and the wait to try it again.
    var serviceGrace: Duration = .seconds(60)
    var serviceRetry: Duration = .seconds(60)
    /// How long before the installer is started again for one version.
    var installAgain: Duration = .seconds(3600)

    func controller() -> WorkerController {
        WorkerController(folder: folder, helpers: root, logURL: root.appendingPathComponent("logs/worker.log"),
                         service: service, claims: claims,
                         keys: keys, defaults: defaults, session: session,
                         serviceGrace: serviceGrace, serviceRetry: serviceRetry, installAgainAfter: installAgain,
                         answers: { [answers] in answers($0) }, check: check)
    }

    /// The program of the app the installer kept: it records how it was
    /// started, a line of arguments and its environment, and ends.
    var putBackFile: URL { root.appendingPathComponent("put-back.txt") }
    var putBackEnvironmentFile: URL { root.appendingPathComponent("put-back-env.txt") }

    /// Refuses a process once the program written with `forks` has
    /// started its own.
    func refuseOnceItForks(_ forks: URL) -> Bool {
        let deadline = Date() + 10
        while !FileManager.default.fileExists(atPath: forks.path), Date() < deadline { usleep(10_000) }
        return false
    }

    /// The pid the program wrote with `forks`.
    func forked(_ forks: URL) throws -> pid_t {
        try XCTUnwrap(pid_t(String(contentsOf: forks, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)))
    }

    func writeKeptProgram() throws {
        let kept = KeptApp.program(in: folder)
        try FileManager.default.createDirectory(at: kept.deletingLastPathComponent(), withIntermediateDirectories: true)
        let script = "#!/bin/sh\nenv > '\(putBackEnvironmentFile.path)'\nprintf '%s\\n' \"$*\" >> '\(putBackFile.path)'\n"
        try Data(script.utf8).write(to: kept)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: kept.path)
    }

    /// Whether the program answers on a control file's address. The fake
    /// control servers listen in the tests' own process, not the program's.
    var answers: (WorkerControlFile) -> Bool = { _ in true }

    /// The service's program for `control`, claimed for this user: its
    /// folder, and control.json, as it writes it once claimed.
    func runService(_ control: FakeControlServer) throws {
        claims.program = control
        try claims.claim()
    }

    /// The app, with `role` and a program for `control`.
    @MainActor
    /// Whether the user is an administrator, and how often the app quit.
    var admin = true
    var quits = 0
    /// The app's bundle, as the service's installer replaces it, and the
    /// bundles the app asked to be opened again.
    var replacement: AppReplacement?
    var reopened: [URL] = []

    func app(role: AppRole?, control: FakeControlServer?, items: BackgroundItems,
             confirm: @escaping @MainActor (Confirmation) -> Bool) throws -> AppModel {
        try writeProgram(control: control)
        let roles = RoleStore(defaults: defaults, serverData: root.appendingPathComponent("server-data"))
        if let role { roles.save(role) }
        let server = ServerController(port: try ServerStartup.unusedPort(), dataDir: root.appendingPathComponent("server-data"),
            logURL: root.appendingPathComponent("logs/server.log"), helpers: root,
            defaults: defaults, session: session, openURL: { _ in true }, check: check)
        return AppModel(server: server, worker: controller(), browser: ServerBrowser(begin: { _ in }, connect: { _ in }), updater: nil,
                        roles: roles, items: items, confirm: confirm,
                        isAdmin: { [unowned self] in admin }, quit: { [unowned self] in quits += 1 },
                        replacement: replacement, reopen: { [unowned self] in reopened.append($0) })
    }

    /// The environment the program was last started with.
    func environment() -> [String: String] {
        let text = (try? String(contentsOf: environmentFile, encoding: .utf8)) ?? ""
        var env: [String: String] = [:]
        for line in text.split(separator: "\n") {
            let parts = line.split(separator: "=", maxSplits: 1)
            if parts.count == 2 { env[String(parts[0])] = String(parts[1]) }
        }
        return env
    }

    func remove() {
        defaults.removePersistentDomain(forName: suite)
        try? FileManager.default.removeItem(at: root)
    }
}

/// The service's claim socket: claimed, it writes `owner` and makes
/// `data/` with control.json for `program`; released, it removes both.
/// The signature check's stand-in: every program passes but the files in
/// `refused`, and the processes `process` refuses, by the order they were
/// started in. It keeps what it checked.
final class StandInCheck: ProgramCheck {
    var refused: Set<String> = []
    var processPasses: (Int) -> Bool = { _ in true }
    private(set) var files: [String] = []
    private(set) var processes: [pid_t] = []

    func refuse(_ program: URL) { refused.insert(program.path) }

    func file(_ program: URL) -> Bool {
        files.append(program.path)
        return !refused.contains(program.path)
    }

    func process(_ pid: pid_t) -> Bool {
        processes.append(pid)
        return processPasses(processes.count - 1)
    }
}

@MainActor
final class FakeClaims: ServiceClaims {
    let service: ServicePaths
    var program: FakeControlServer?
    /// What a claim answers, when not `claimed`.
    var refuse: ClaimAnswer?
    /// The service isn't running: nothing answers.
    var down = false
    private(set) var requests: [ClaimRequest] = []

    init(service: ServicePaths) { self.service = service }

    func send(_ request: ClaimRequest) async throws -> ClaimAnswer {
        requests.append(request)
        if down { throw SocketClaims.Failure.notRunning }
        switch request {
        case .claim:
            if let refuse { return refuse }
            try claim()
            return .claimed
        case .release:
            try? FileManager.default.removeItem(at: service.owner)
            try? FileManager.default.removeItem(at: service.data)
            return .released
        }
    }

    func claim() throws {
        try Data("\(getuid())\n".utf8).write(to: service.owner)
        try FileManager.default.createDirectory(at: service.data, withIntermediateDirectories: true)
        if let program {
            try Data(#"{"address":"127.0.0.1:\#(program.port)","token":"\#(program.token)"}"#.utf8)
                .write(to: service.data.appendingPathComponent("control.json"))
        }
    }
}

/// A key store in memory, for the handoff's tests.
final class MemoryKeys: WorkerKeyStore {
    var key: String?
    var failSave = false

    func read() throws -> String? { key }

    func save(_ key: String) throws {
        if failSave { throw KeychainWorkerKeys.Failure(status: errSecNotAvailable) }
        self.key = key
    }

    func delete() throws { key = nil }
}
