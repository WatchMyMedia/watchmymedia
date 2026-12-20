import Darwin
import Foundation

/// Runs one of the programs in the bundle's Helpers folder as a child: the
/// server (`watchmymedia serve`) or a worker (`watchmymedia worker`). Both
/// are run the same way:
///
/// - its output goes to a log in ~/Library/Logs/WatchMyMedia, which keeps
///   one previous file once it passes 20 MB;
/// - a pipe on its stdin, with WATCHMYMEDIA_EXIT_ON_STDIN_EOF=1, makes it
///   exit if the app dies without stopping it; its first line can carry
///   what the environment mustn't, since `ps eww` shows the environment;
/// - `stop` sends each signal it is given and waits for the child to exit,
///   then kills it; `closeInput` lets it drain and exit in its own time;
/// - when it exits on its own, the owner is told and may start it again
///   after a delay that doubles each time, up to a minute.
@MainActor
final class ProcessRunner {
    let executable: URL
    let logURL: URL

    private var child: Child?
    private var restartTask: Task<Void, Never>?
    private var restartDelay: Duration = .seconds(1)
    private var launchLogOffset: UInt64 = 0

    init(executable: URL, logURL: URL) {
        self.executable = executable
        self.logURL = logURL
    }

    var isRunning: Bool { child != nil }

    /// The process started was refused, and killed.
    struct Refused: Error {}

    /// Starts the program with `arguments` and the app's environment plus
    /// `environment`, and `firstLine` as its stdin's first line. `exited`
    /// is called with its status when it exits on its own, never after
    /// `stop`. A process `trusted` refuses is killed before it's told
    /// anything, and `start` throws `Refused`.
    func start(arguments: [String], environment: [String: String], firstLine: String? = nil,
               trusted: (pid_t) -> Bool = { _ in true },
               exited: @escaping @MainActor (Int32) -> Void) throws {
        guard child == nil else { return }
        restartTask?.cancel()
        let log = try Self.openLog(logURL, keeping: 20 * 1024 * 1024)
        launchLogOffset = log.seekToEndOfFile()

        let p = Process()
        p.executableURL = executable
        p.arguments = arguments
        var env = ProcessInfo.processInfo.environment
        env["WATCHMYMEDIA_EXIT_ON_STDIN_EOF"] = "1"
        // How it was installed: Check for updates in a server's Settings
        // links to the DMG, and the server words a worker's updates by it.
        env["WATCHMYMEDIA_INSTALL"] = "macos-app"
        env.merge(environment) { _, new in new }
        // A key never goes in the environment, where `ps eww` shows it.
        env.removeValue(forKey: "WATCHMYMEDIA_WORKER_KEY")
        p.environment = env
        let stdin = Pipe()
        p.standardInput = stdin
        p.standardOutput = log
        p.standardError = log
        let started = Child(process: p, stdin: stdin, exited: exited)
        p.terminationHandler = { [weak self, weak started] proc in
            let status = proc.terminationStatus
            Task { @MainActor in
                guard let started else { return }
                started.finish(status)
                // A child that was stopped, or replaced since, is not
                // reported: its owner already knows.
                guard let self, self.child === started else { return }
                self.child = nil
                started.exited(status)
            }
        }
        try p.run()
        guard trusted(p.processIdentifier) else {
            Self.stopRefused(p.processIdentifier)
            throw Refused()
        }
        child = started
        if let firstLine {
            try stdin.fileHandleForWriting.write(contentsOf: Data((firstLine + "\n").utf8))
        }
    }

    /// Stops the child, if one runs, and calls `done` once it has exited.
    /// Each step sends its signal and waits up to its time for the exit;
    /// after the last, the child is killed.
    func stop(_ steps: [(signal: Int32, wait: Duration)] = [(SIGTERM, .seconds(5))],
              then done: @escaping @MainActor () -> Void) {
        restartTask?.cancel()
        guard let stopping = child else {
            done()
            return
        }
        child = nil
        Task { @MainActor in
            for step in steps {
                stopping.signal(step.signal)
                if await stopping.waitForExit(within: step.wait) {
                    done()
                    return
                }
            }
            stopping.signal(SIGKILL)
            _ = await stopping.waitForExit(within: .seconds(5))
            done()
        }
    }

    /// Closes the child's stdin: with WATCHMYMEDIA_EXIT_ON_STDIN_EOF it
    /// drains and exits as on a first SIGTERM, but nothing hurries it.
    /// It's reported as an exit on its own.
    func closeInput() {
        try? child?.stdin.fileHandleForWriting.close()
    }

    /// Starts the child again after the current delay, which then doubles
    /// up to a minute; `succeeded` puts it back to a second.
    func scheduleRestart(_ start: @escaping @MainActor () -> Void) {
        let delay = restartDelay
        restartDelay = min(restartDelay * 2, .seconds(60))
        restartTask?.cancel()
        restartTask = Task { @MainActor [weak self] in
            try? await Task.sleep(for: delay)
            guard let self, !Task.isCancelled, self.child == nil else { return }
            start()
        }
    }

    func cancelRestart() {
        restartTask?.cancel()
    }

    func succeeded() {
        restartDelay = .seconds(1)
    }

    /// What this launch wrote to the log, at most its last 16 KB.
    func launchLogTail() -> String {
        guard let handle = try? FileHandle(forReadingFrom: logURL) else { return "" }
        defer { try? handle.close() }
        do {
            let end = try handle.seekToEnd()
            try handle.seek(toOffset: max(launchLogOffset, end > 16_384 ? end - 16_384 : 0))
            return String(data: try handle.readToEnd() ?? Data(), encoding: .utf8) ?? ""
        } catch {
            return ""
        }
    }

    /// Stops a program that failed its check, with whatever it started
    /// before it was checked: Process starts each program as the leader of
    /// a process group of its own. The program itself too, by its pid, in
    /// case it has left that group.
    static func stopRefused(_ pid: pid_t) {
        killpg(pid, SIGKILL)
        kill(pid, SIGKILL)
    }

    /// The log at `url`, made if missing, for a program to write: past
    /// `size` bytes it becomes the one previous file, so it never grows
    /// forever.
    static func openLog(_ url: URL, keeping size: Int) throws -> FileHandle {
        let fm = FileManager.default
        try fm.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        if ((try? fm.attributesOfItem(atPath: url.path)[.size] as? Int) ?? 0) > size {
            let old = url.deletingPathExtension().appendingPathExtension("1.log")
            try? fm.removeItem(at: old)
            try? fm.moveItem(at: url, to: old)
        }
        if !fm.fileExists(atPath: url.path) {
            fm.createFile(atPath: url.path, contents: nil)
        }
        return try FileHandle(forWritingTo: url)
    }
}

/// One launch of the program, and who waits for it to exit.
@MainActor
private final class Child {
    let process: Process
    let stdin: Pipe
    let exited: @MainActor (Int32) -> Void
    private(set) var status: Int32?
    private let exit = Wakeup()

    init(process: Process, stdin: Pipe, exited: @escaping @MainActor (Int32) -> Void) {
        self.process = process
        self.stdin = stdin
        self.exited = exited
    }

    func signal(_ signal: Int32) {
        guard status == nil else { return }
        kill(process.processIdentifier, signal)
    }

    func finish(_ status: Int32) {
        self.status = status
        exit.fire()
    }

    /// Whether the child exited within `time`. Its exit wakes the wait;
    /// nothing looks at it in between.
    func waitForExit(within time: Duration) async -> Bool {
        if status != nil { return true }
        return await exit.wait(upTo: time)
    }
}
