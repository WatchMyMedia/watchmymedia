import AppKit
import Foundation

/// One running ffmpeg session, as the server reports it.
struct StreamSession: Decodable, Identifiable {
    let id: String
    let fileId: Int64
    let mode: String
    let encoder: String
    let started: Date
}

/// A play running now, direct play included: who is watching what.
struct LocalPlay: Decodable, Identifiable {
    let id: String
    let user: String
    let title: String
    let mode: String
    let state: String
    let startedAt: Date
}

/// `GET /api/playback/local`, which the server answers only on loopback.
struct LocalStatus: Decodable {
    let version: String
    let setupRequired: Bool
    /// A server with an account still needs a library or a saved tuner.
    /// Older servers expose only setupRequired.
    let setupIncomplete: Bool?
    let sessions: [StreamSession]
    /// Missing from servers older than the Activity section.
    let plays: [LocalPlay]?

    var needsSetup: Bool { setupIncomplete ?? setupRequired }
}

/// Runs the Go server from the app bundle and watches it. The server is a
/// child process (`ProcessRunner`): it logs to ~/Library/Logs/WatchMyMedia,
/// keeps its data in ~/Library/Application Support/WatchMyMedia, is
/// restarted with backoff if it exits on its own, and is stopped when the
/// app quits.
@MainActor
final class ServerController: ObservableObject {
    static let shared = ServerController()

    enum State: Equatable {
        case stopped
        case starting
        case running(version: String)
        case portInUse(Int)
        case failed(String)
    }

    @Published private(set) var state: State = .stopped
    @Published private(set) var sessions: [StreamSession] = []
    @Published private(set) var plays: [LocalPlay] = []
    @Published private(set) var setupRequired = false

    @Published private(set) var port: Int
    let dataDir: URL
    var logURL: URL { runner.logURL }

    private let runner: ProcessRunner
    private var pollTask: Task<Void, Never>?
    private var stopping = false
    private let awake = SleepGuard(reason: "WatchMyMedia is playing or recording")
    private let decoder = JSONDecoder.watchMyMedia
    private let defaults: UserDefaults
    private let session: URLSession
    private let openURL: (URL) -> Bool
    private let check: ProgramCheck

    /// Why the server doesn't start: the program failed its check.
    static let refused = "its program wasn't signed by WatchMyMedia. Download WatchMyMedia again from watchmy.media."

    init(port configuredPort: Int? = nil, dataDir configuredDataDir: URL? = nil,
         logURL configuredLogURL: URL? = nil, helpers: URL? = nil,
         defaults: UserDefaults = .standard, session: URLSession = .shared,
         openURL: @escaping (URL) -> Bool = { NSWorkspace.shared.open($0) },
         check: ProgramCheck = HelperCheck.own) {
        // WATCHMYMEDIA_PORT in the environment (development), else the
        // `port` default (`defaults write media.watchmy.WatchMyMedia port`).
        let fromEnv = ProcessInfo.processInfo.environment["WATCHMYMEDIA_PORT"].flatMap(Int.init).flatMap(ServerStartup.validPort)
        port = configuredPort.flatMap(ServerStartup.validPort) ?? fromEnv
            ?? ServerStartup.validPort(defaults.integer(forKey: "port")) ?? 27587
        self.defaults = defaults
        self.session = session
        self.openURL = openURL
        self.check = check
        dataDir = configuredDataDir ?? AppPaths.serverData
        runner = ProcessRunner(executable: (helpers ?? AppPaths.helpers).appendingPathComponent("watchmymedia"),
                               logURL: configuredLogURL ?? AppPaths.logs.appendingPathComponent("server.log"))
    }

    var url: URL { URL(string: "http://localhost:\(port)/")! }

    var canOpenInBrowser: Bool {
        if case .portInUse = state { return false }
        return true
    }

    // MARK: Lifecycle

    func start() {
        guard !runner.isRunning else { return }
        stopping = false
        runner.cancelRestart()
        setupRequired = false
        // Do not poll or open the browser on somebody else's service. A
        // bind probe reads nothing from the app occupying this port.
        guard ServerStartup.portIsAvailable(port) else {
            state = .portInUse(port)
            return
        }
        // The program is checked as the worker's is, before it runs and
        // once it has started; one that fails isn't started again.
        guard check.file(runner.executable) else {
            NSLog("server: %@ isn't WatchMyMedia's program; not starting it", runner.executable.path)
            state = .failed(Self.refused)
            return
        }
        do {
            try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
            try runner.start(arguments: ["serve"], environment: [
                "WATCHMYMEDIA_DATA_DIR": dataDir.path,
                "WATCHMYMEDIA_PORT": String(port),
            ], trusted: { [check] in check.process($0) }) { [weak self] status in self?.exited(status: status) }
            state = .starting
            startPolling()
        } catch is ProcessRunner.Refused {
            NSLog("server: the process started from %@ isn't WatchMyMedia's program; stopped it", runner.executable.path)
            state = .failed(Self.refused)
        } catch {
            state = .failed(error.localizedDescription)
            runner.scheduleRestart { [weak self] in self?.start() }
        }
    }

    /// Stops the server and calls back once it has exited; the delegate
    /// uses this before letting the app quit.
    func shutdown(then done: @escaping @MainActor () -> Void) {
        stopping = true
        pollTask?.cancel()
        awake.hold(false)
        runner.stop { [weak self] in
            self?.sessions = []
            self?.plays = []
            self?.state = .stopped
            done()
        }
    }

    func restart() {
        guard !stopping else { return }
        shutdown { [weak self] in
            self?.runner.succeeded()
            self?.start()
        }
    }

    func useAnotherPort() {
        guard !runner.isRunning else { return }
        do {
            port = try ServerStartup.unusedPort()
            defaults.set(port, forKey: "port")
            runner.succeeded()
            start()
        } catch {
            state = .failed("Couldn't find an available port. Choose Restart Server to try again.")
        }
    }

    func quit() {
        NSApp.terminate(nil)
    }

    private func exited(status: Int32) {
        pollTask?.cancel()
        sessions = []
        plays = []
        awake.hold(false)
        if stopping {
            state = .stopped
            return
        }
        if ServerStartup.addressInUse(runner.launchLogTail()) {
            state = .portInUse(port)
            return
        }
        state = .failed("server exited with status \(status)")
        runner.scheduleRestart { [weak self] in self?.start() }
    }

    // MARK: Status

    private func startPolling() {
        pollTask?.cancel()
        pollTask = Task { [weak self] in
            while !Task.isCancelled {
                await self?.poll()
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    private func poll() async {
        guard runner.isRunning else { return }
        var req = URLRequest(url: url.appendingPathComponent("api/playback/local"))
        req.timeoutInterval = 2
        do {
            let (data, resp) = try await session.data(for: req)
            guard runner.isRunning, !Task.isCancelled else { return }
            guard (resp as? HTTPURLResponse)?.statusCode == 200 else { return }
            let status = try decoder.decode(LocalStatus.self, from: data)
            state = .running(version: status.version)
            sessions = status.sessions
            plays = status.plays ?? []
            setupRequired = status.needsSetup
            if setupRequired && !defaults.bool(forKey: "openedInitialSetup") {
                if openURL(url.appendingPathComponent("setup")) {
                    defaults.set(true, forKey: "openedInitialSetup")
                }
            }
            runner.succeeded()
            // Keeps the Mac awake while something is streaming, direct
            // play included.
            awake.hold(!sessions.isEmpty || !plays.isEmpty)
        } catch {
            guard runner.isRunning, !Task.isCancelled else { return }
            // Still starting, or between a crash and its restart; the
            // termination handler reports the latter.
            if case .running = state {
                state = .starting
            }
        }
    }

    // MARK: Actions

    func openInBrowser(path: String = "") {
        guard canOpenInBrowser else { return }
        _ = openURL(path.isEmpty ? url : url.appendingPathComponent(path))
    }

    func showLogs() {
        NSWorkspace.shared.activateFileViewerSelecting([logURL])
    }
}
