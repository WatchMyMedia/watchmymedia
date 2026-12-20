import AppKit
import Foundation

/// Moves a worker that runs in the app to the version its server runs, up
/// or down, with the bundle's `watchmymedia worker-update <version>`. Sparkle
/// only ever goes up, and a worker follows its server down too, as a new
/// Mac joining a slightly older server does.
///
/// The installer checks the download, says when it's ready, waits for the
/// app to drain its worker and quit, swaps the app and opens it again. It
/// says how it goes on the worker's control address, which the status
/// shows (`update.state`). It installs only the version the program names
/// with Update automatically on, keeps its own record, and waits longer
/// after each failure, so the app starts it when the version changes and
/// at most once `every` otherwise. It runs apart from the app: the app
/// neither waits for it nor stops it.
///
/// Before anyone logs in, the service installs as root by itself, and the
/// app starts nothing.
@MainActor
final class WorkerInstaller {
    let program: URL
    let logURL: URL
    let every: Duration
    let check: ProgramCheck
    /// Called once `every` has passed since the last start, for the owner
    /// to consider the latest status again.
    var due: (@MainActor () -> Void)?
    /// Called when the bundle's program fails its check: nothing started.
    var refused: (@MainActor () -> Void)?

    private let clock = ContinuousClock()
    private var last: (version: String, at: ContinuousClock.Instant)?
    private var again: Task<Void, Never>?
    /// Those started and still running, held only until they end.
    private var running: [Process] = []

    init(program: URL, logURL: URL, every: Duration, check: ProgramCheck) {
        self.program = program
        self.logURL = logURL
        self.every = every
        self.check = check
    }

    /// The version the installer is for, from `status`: its server's
    /// release at the floor or later, with Update automatically on.
    nonisolated static func version(toInstall status: WorkerStatus) -> String? {
        guard status.updatesAutomatically, let update = status.update, Versions.installable(update.version) else { return nil }
        return update.version
    }

    /// Whether an installer is under way and reporting its steps.
    nonisolated static func underWay(_ status: WorkerStatus) -> Bool {
        guard let step = status.update?.state else { return false }
        return [.downloading, .waitingForPlays, .installing].contains(step)
    }

    /// Starts the installer for what `status` names, when it names another
    /// version than last time, or `every` has passed since, unless one is
    /// under way.
    func consider(_ status: WorkerStatus, folder: URL) {
        guard let version = Self.version(toInstall: status) else {
            cancel()
            return
        }
        if Self.underWay(status) { return }
        if let last, last.version == version, clock.now < last.at + every {
            wake(at: last.at + every)
            return
        }
        start(version, folder: folder)
        wake(at: clock.now + every)
    }

    func cancel() {
        last = nil
        again?.cancel()
        again = nil
    }

    private func wake(at time: ContinuousClock.Instant) {
        again?.cancel()
        again = Task { [weak self, clock] in
            try? await clock.sleep(until: time)
            guard !Task.isCancelled else { return }
            self?.due?()
        }
    }

    private func start(_ version: String, folder: URL) {
        switch launch(program, ["worker-update", version], folder: folder) {
        case .started: last = (version, clock.now)
        case .refused: refused?()
        case .failed: break
        }
    }

    /// Has the app the installer kept put back in place of this one, whose
    /// program failed its check, by the kept app's own program: `version`
    /// is this app's. False when there is none, it fails the same check,
    /// or it didn't start. It puts the app back once the app has quit, and
    /// opens it.
    func putBack(_ version: String, folder: URL) -> Bool {
        let kept = KeptApp.program(in: folder)
        guard FileManager.default.isExecutableFile(atPath: kept.path) else { return false }
        return launch(kept, ["worker-update", "--put-back", version], folder: folder) == .started
    }

    private enum Launch { case started, refused, failed }

    /// Runs `program` apart from the app, once it passes its check before
    /// and after it starts; a process refused is killed.
    private func launch(_ program: URL, _ arguments: [String], folder: URL) -> Launch {
        guard check.file(program) else {
            NSLog("worker update: %@ isn't WatchMyMedia's worker program; not running it", program.path)
            return .refused
        }
        let p = Process()
        p.executableURL = program
        p.arguments = arguments
        // What finds the worker's folder and its control address: never a
        // key, and nothing that makes it exit with the app.
        var env = ProcessInfo.processInfo.environment.filter { !$0.key.hasPrefix("WATCHMYMEDIA_") }
        env["WATCHMYMEDIA_WORKER_DIR"] = folder.path
        env["WATCHMYMEDIA_WORKER_INSTALL"] = "macos-app"
        env["WATCHMYMEDIA_INSTALL"] = "macos-app"
        p.environment = env
        p.standardInput = FileHandle.nullDevice
        do {
            let log = try ProcessRunner.openLog(logURL, keeping: 5 * 1024 * 1024)
            log.seekToEndOfFile()
            p.standardOutput = log
            p.standardError = log
            p.terminationHandler = { [weak self] ended in
                Task { @MainActor in self?.running.removeAll { $0 === ended } }
            }
            try p.run()
            guard check.process(p.processIdentifier) else {
                ProcessRunner.stopRefused(p.processIdentifier)
                NSLog("worker update: the process started from %@ isn't WatchMyMedia's worker program; stopped it", program.path)
                return .refused
            }
            running.append(p)
            return .started
        } catch {
            NSLog("worker update: %@", error.localizedDescription)
            return .failed
        }
    }
}

/// Opens the app again when its bundle is replaced under it, as the
/// service's installer does before anyone logs in: the app running is the
/// old version until it opens again. It watches the folder the app is in
/// and compares the version there with its own.
@MainActor
final class AppReplacement {
    let bundle: URL
    private let running: String
    private var task: Task<Void, Never>?

    init(bundle: URL = Bundle.main.bundleURL, running: String = Versions.app) {
        self.bundle = bundle
        self.running = running
    }

    /// Calls `replaced` once the bundle holds another version than the one
    /// running.
    func watch(_ replaced: @escaping @MainActor () -> Void) {
        guard task == nil else { return }
        task = Task { [weak self, bundle, running] in
            let watch = FolderWatch(bundle.deletingLastPathComponent())
            defer { watch.cancel() }
            while !Task.isCancelled {
                // A change in the folder, or an hour: a copy made in place
                // changes nothing the folder sees.
                await watch.next(orAfter: .seconds(3600))
                guard !Task.isCancelled else { return }
                if let now = Versions.of(bundle: bundle), now != running {
                    self?.task = nil
                    replaced()
                    return
                }
            }
        }
    }

    func cancel() {
        task?.cancel()
        task = nil
    }

    /// Opens the app at `bundle` once this one, `pid`, has quit: a second
    /// copy open at once would be the same app twice.
    nonisolated static func reopen(_ bundle: URL, after pid: pid_t = getpid(), open: String = "/usr/bin/open") throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sh")
        p.arguments = ["-c", "while /bin/kill -0 \"$0\" 2>/dev/null; do /bin/sleep 0.2; done; exec \"$2\" \"$1\"",
                       String(pid), bundle.path, open]
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        try p.run()
    }
}
