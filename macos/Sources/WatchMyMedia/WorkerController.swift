import AppKit
import Foundation
import Observation
import SystemConfiguration

/// A server chosen to help: one found on the network, by its id, or an
/// address typed in.
struct ChosenServer: Codable, Equatable, Sendable {
    var id: String?
    var name: String
    var address: String?

    /// Whether the program follows this server: by its id, or for an
    /// address typed in (or a server that hasn't said its id), by its host
    /// and port.
    func matches(_ server: WorkerStatus.Server) -> Bool {
        if let id, let theirs = server.id { return id == theirs }
        guard let mine = address.flatMap(WorkerStatus.url(for:)),
              let theirs = WorkerStatus.url(for: server.address),
              mine.host?.lowercased() == theirs.host?.lowercased() else { return false }
        return mine.port == nil || theirs.port == nil || mine.port == theirs.port
    }

    /// As the status names a server, to compare with another choice.
    var reference: WorkerStatus.Server {
        WorkerStatus.Server(id: id, name: name, address: address ?? "")
    }
}

/// Runs this Mac as a worker: `watchmymedia worker` from the bundle, its
/// key in the Keychain, and what it says about itself, followed with one
/// long poll of its control address. It never starts a server.
///
/// Started before anyone logs in, the program runs as a system service
/// instead (`SMAppService.daemon`). The app claims it over its socket, and
/// it runs as the user who claimed it, with its folder and key file in
/// /Library (ServicePaths). The app then only follows it, through the same
/// control address, and quitting the app leaves it converting.
@MainActor
@Observable
final class WorkerController {
    /// The program's last status; nil until it first answers.
    private(set) var status: WorkerStatus?
    /// Whether the program runs, and whether its control address answers.
    private(set) var running = false
    private(set) var answering = false
    /// When the server last answered, for "Can't reach … · last reached".
    private(set) var lastReached: Date?
    /// The server this Mac helps, as setup chose it.
    private(set) var chosen: ChosenServer?
    /// Whether a key from an approval is kept.
    private(set) var hasKey = false
    /// What a control request last failed with, for Settings to show.
    private(set) var actionFailed: String?
    /// Whether the system service runs the program, rather than the app.
    private(set) var runsAsService: Bool
    /// Why the system service can't run the program for this user; it runs
    /// in the app meanwhile.
    private(set) var serviceProblem: ServiceProblem?

    enum ServiceProblem: Equatable {
        /// Only an administrator of this Mac may claim it.
        case notAdmin
        /// Another user of this Mac claimed it, named here when this Mac
        /// knows them.
        case taken(String?)
        /// Its socket never appeared, or it didn't answer.
        case notRunning
    }

    var keepAwake: Bool {
        didSet {
            defaults.set(keepAwake, forKey: Keys.keepAwake)
            updateAwake()
            // Before anyone logs in, the program keeps the Mac awake itself.
            if runsAsService {
                if control != nil { change(WorkerSettingsChange(keepAwake: keepAwake)) } else { keepAwakeAgreed = false }
            }
        }
    }
    /// Update automatically, as the program keeps it: on until it says off.
    var updatesAutomatically: Bool { status?.updatesAutomatically ?? true }

    /// The worker drains for its update: its plays move off, and the app
    /// quits once it has exited, for the installer to swap it.
    private(set) var drainingForUpdate = false
    /// Quits the app, once the worker has drained for its update. The
    /// installer opens the new app, or the old one after a failed swap.
    @ObservationIgnored var quitForUpdate: (@MainActor () -> Void)?

    /// The worker program in this app's bundle failed its check: the app
    /// runs nothing from the bundle until it opens again.
    private(set) var programRefused = false
    /// The app the installer kept is being put back in its place.
    private(set) var puttingBack = false

    /// The app quits for its replacement: Quit doesn't ask, whatever the
    /// status last said of plays, since they move or stop either way.
    var quitsForUpdate: Bool { drainingForUpdate || puttingBack }

    /// The fault for a refused program, which outlasts setup.
    var programFault: SetupFault? {
        programRefused ? .notOurs(puttingBack: puttingBack) : nil
    }

    @ObservationIgnored private let program: URL
    @ObservationIgnored private let check: ProgramCheck
    /// Called when the program joins its server with its key, as when it
    /// was first approved.
    @ObservationIgnored var joined: (@MainActor () -> Void)?
    /// Reads again what macOS registered, and runs the worker where it
    /// says: the app's refreshStarts.
    @ObservationIgnored var recheckStarts: (@MainActor () async -> Void)?

    /// The program's folder here, and the service's.
    let appFolder: URL
    let service: ServicePaths
    @ObservationIgnored private let claims: ServiceClaims
    @ObservationIgnored private let runner: ProcessRunner
    @ObservationIgnored private let installer: WorkerInstaller
    @ObservationIgnored private let keys: WorkerKeyStore
    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let session: URLSession
    @ObservationIgnored private var followTask: Task<Void, Never>?
    @ObservationIgnored private var control: WorkerControl?
    @ObservationIgnored private var stopping = false
    @ObservationIgnored private let awake = SleepGuard(reason: "WatchMyMedia converts video for its server")
    @ObservationIgnored private let power = PowerSource()
    /// The settings the program had where it ran before, for the one that
    /// takes over.
    @ObservationIgnored private var carried: WorkerSettingsChange?
    /// The service's program tested again since this app opened, as when
    /// someone logged in.
    @ObservationIgnored private var retestedSinceLogin = false
    /// The service's program has the Keep awake this app has, as sent or
    /// as its first status since the app opened said.
    @ObservationIgnored private var keepAwakeAgreed = false
    /// How long the service's program may go without answering before the
    /// app converts here instead, and how long it then waits to try the
    /// service again: from a minute, doubling, up to an hour.
    @ObservationIgnored private let serviceGrace: Duration
    @ObservationIgnored private let firstServiceRetry: Duration
    @ObservationIgnored private var serviceRetryWait: Duration
    @ObservationIgnored private var serviceRetry: Task<Void, Never>?

    private enum Keys {
        static let chosen = "workerServer"
        static let keepAwake = "workerKeepAwake"
        static let name = "workerName"
        static let service = "workerRunsAsService"
        /// This app's version, once it had the app the installer kept put
        /// back after refusing its program: a put back that failed leaves
        /// it, and it isn't tried again for the same version.
        static let putBackTried = "workerPutBackTried"
    }

    init(folder: URL = AppPaths.workerData, helpers: URL = AppPaths.helpers,
         logURL: URL = AppPaths.logs.appendingPathComponent("worker.log"),
         service: ServicePaths = .system, claims: ServiceClaims? = nil,
         keys: WorkerKeyStore = KeychainWorkerKeys(), defaults: UserDefaults = .standard,
         session: URLSession = WorkerControl.session, serviceGrace: Duration = .seconds(60), serviceRetry: Duration = .seconds(60),
         installAgainAfter: Duration = .seconds(3600), answers: ((WorkerControlFile) -> Bool)? = nil,
         check: ProgramCheck = HelperCheck.own) {
        appFolder = folder
        let program = helpers.appendingPathComponent("watchmymedia")
        self.program = program
        self.check = check
        self.answers = answers ?? { ControlListener.answers($0, program: program) }
        self.serviceGrace = serviceGrace
        firstServiceRetry = serviceRetry
        serviceRetryWait = serviceRetry
        self.service = service
        self.claims = claims ?? SocketClaims(socket: service.socket)
        self.keys = keys
        self.defaults = defaults
        self.session = session
        runner = ProcessRunner(executable: program, logURL: logURL)
        installer = WorkerInstaller(program: program,
                                    logURL: logURL.deletingLastPathComponent().appendingPathComponent("worker-update.log"),
                                    every: installAgainAfter, check: check)
        keepAwake = defaults.object(forKey: Keys.keepAwake) as? Bool ?? true
        chosen = defaults.data(forKey: Keys.chosen).flatMap { try? JSONDecoder().decode(ChosenServer.self, from: $0) }
        runsAsService = defaults.bool(forKey: Keys.service)
        hasKey = (try? keys.read()) != nil
            || FileManager.default.fileExists(atPath: WorkerKeyHandoff.keyFile(in: serviceFolder).path)
        installer.refused = { [weak self] in self?.refuseProgram() }
    }

    var serviceFolder: URL { service.data }

    /// Whether the program itself answers on a control file's address, as
    /// the app checks before it sends the file's token there.
    @ObservationIgnored private let answers: (WorkerControlFile) -> Bool

    /// The folder of the program that runs now.
    var folder: URL { runsAsService ? serviceFolder : appFolder }

    var logURL: URL { runsAsService ? service.log : runner.logURL }

    /// The name the server lists this Mac as: what it last said, else the
    /// computer's own name.
    var name: String {
        status?.name ?? defaults.string(forKey: Keys.name) ?? Self.computerName
    }

    /// The server's name for the words, while the program has none to say.
    var serverName: String {
        status?.server?.name ?? chosen?.name ?? "the server"
    }

    var plays: Int { status?.plays ?? 0 }

    // MARK: Running

    /// Starts the program, if it isn't running, and follows its status. The
    /// service's program launchd starts: the app only follows it.
    func start() {
        if runsAsService {
            guard followTask == nil else { return }
            stopping = false
            running = true
            power.watch { [weak self] in self?.updateAwake() }
            followTask = Task { [weak self] in
                // Once left, the service waits to be claimed again.
                guard let self, await self.claimService() else {
                    // It runs in the app meanwhile.
                    self?.followTask = nil
                    await self?.runAsService(false)
                    return
                }
                guard !Task.isCancelled else { return }
                self.followStatus()
            }
            return
        }
        guard !runner.isRunning, checkProgram() else { return }
        stopping = false
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            let env = [
                "WATCHMYMEDIA_WORKER_INSTALL": "macos-app",
                "WATCHMYMEDIA_WORKER_DIR": folder.path,
                "WATCHMYMEDIA_WORKER_NAME": Self.workerName(name) ?? "Mac",
                // The key, if any, is stdin's first line: never in the
                // environment, where `ps eww` shows it.
                "WATCHMYMEDIA_WORKER_KEY_STDIN": "1",
            ]
            let key = try keys.read() ?? ""
            // The program's last control.json is no longer true.
            try? FileManager.default.removeItem(at: folder.appendingPathComponent("control.json"))
            try runner.start(arguments: ["worker"], environment: env, firstLine: key,
                             trusted: { [check] in check.process($0) }) { [weak self] status in
                self?.exited(status)
            }
            running = true
            followStatus()
            power.watch { [weak self] in self?.updateAwake() }
        } catch is ProcessRunner.Refused {
            NSLog("worker: the process started from %@ isn't WatchMyMedia's worker program; stopped it", program.path)
            refuseProgram()
        } catch {
            NSLog("worker: %@", error.localizedDescription)
            runner.scheduleRestart { [weak self] in self?.start() }
        }
    }

    /// Whether the bundle's worker program passes its check, as before the
    /// app runs it or has the service run it; once it fails, never again
    /// until the app opens again.
    func checkProgram() -> Bool {
        guard !programRefused else { return false }
        guard check.file(program) else {
            NSLog("worker: %@ isn't WatchMyMedia's worker program; not running it", program.path)
            refuseProgram()
            return false
        }
        defaults.removeObject(forKey: Keys.putBackTried)
        return true
    }

    /// The bundle's program failed its check: what runs from the bundle
    /// stops and nothing more starts from it, and the app the installer
    /// kept, if one passes the same check, is put back, which quits this
    /// app as an update does. Only while the app runs the program: the
    /// service's runs on as launchd started it, and putting back would
    /// wait for it to end.
    private func refuseProgram() {
        guard !programRefused else { return }
        programRefused = true
        installer.cancel()
        stop()
        // A put back already tried for this version failed: the app closed
        // and was opened again as it was. It says to download it again.
        if defaults.string(forKey: Keys.putBackTried) == Versions.app {
            NSLog("worker: putting back the version before already failed for %@; not trying again", Versions.app)
            return
        }
        if !runsAsService, installer.putBack(Versions.app, folder: appFolder) {
            defaults.set(Versions.app, forKey: Keys.putBackTried)
            puttingBack = true
            quitForUpdate?()
        }
    }

    /// Stops the program. Its first signal drains it: it tells the server,
    /// whose plays move to another machine; the second stops it at once.
    /// The service's program keeps running: the app stops following it.
    func stop(then done: @escaping @MainActor () -> Void = {}) {
        stopping = true
        followTask?.cancel()
        followTask = nil
        control = nil
        power.stop()
        awake.hold(false)
        if runsAsService {
            running = false
            answering = false
            status = nil
            done()
            return
        }
        runner.stop([(SIGTERM, .seconds(3)), (SIGTERM, .seconds(3))]) { [weak self] in
            self?.running = false
            self?.answering = false
            self?.status = nil
            done()
        }
    }

    /// Has the program try its server again now, as Try Now asks: the
    /// app's own starts again; the service's, which the app can't start,
    /// is asked to follow its server again, which an unjoined program
    /// takes as a try now.
    func restart() {
        if runsAsService {
            guard let control, let chosen else { return }
            Task {
                do {
                    try await control.follow(id: chosen.id, address: chosen.address)
                } catch {
                    actionFailed = Self.notAnswering
                }
            }
            return
        }
        stop { [weak self] in
            self?.runner.succeeded()
            self?.start()
        }
    }

    private func exited(_ exitCode: Int32) {
        followTask?.cancel()
        followTask = nil
        control = nil
        running = false
        answering = false
        awake.hold(false)
        guard !stopping else { return }
        if drainingForUpdate {
            // Drained for its update: the app quits for the installer to
            // swap it, unless installing failed meanwhile, as when the
            // plays took too long to move. Then it converts again.
            if status?.update?.state != .failed {
                quitForUpdate?()
                return
            }
            drainingForUpdate = false
        }
        NSLog("worker exited with status %d", exitCode)
        runner.scheduleRestart { [weak self] in self?.start() }
    }

    // MARK: Following the status

    /// One task, cancelled on stop: read control.json, then long-poll the
    /// status, reading control.json again whenever the address stops
    /// answering (the program restarted, with a new address and token).
    ///
    /// The service's program silent for `serviceGrace` (it didn't start,
    /// or stopped), the app reads again what macOS registered, says so, and
    /// converts here.
    private func followStatus() {
        followTask?.cancel()
        followTask = Task { [weak self, folder] in
            let watch = FolderWatch(folder)
            defer { watch.cancel() }
            var rev: UInt64?
            var delay: Duration = .milliseconds(100)
            let clock = ContinuousClock()
            var answered = clock.now
            while !Task.isCancelled {
                guard let self else { return }
                if self.runsAsService, clock.now - answered >= self.serviceGrace {
                    self.followTask = nil
                    Task { await self.serviceStopped() }
                    return
                }
                // Only to the program itself: a file left by one that ended
                // may name a port someone else has taken since.
                guard let file = WorkerControl.read(from: folder), self.answers(file),
                      let control = try? WorkerControl(file: file, session: self.session) else {
                    await watch.next(orAfter: delay)
                    delay = min(delay * 2, .seconds(2))
                    continue
                }
                do {
                    let status = try await control.status(after: rev)
                    guard !Task.isCancelled else { return }
                    rev = status.rev
                    delay = .milliseconds(100)
                    answered = clock.now
                    // A program that answers anew (started again, or back
                    // after it didn't answer) is told its server again
                    // unless it follows it.
                    if self.control?.file != control.file { self.followSent = nil }
                    self.control = control
                    if self.runsAsService { self.serviceAnswered() }
                    self.apply(status)
                } catch {
                    guard !Task.isCancelled else { return }
                    rev = nil
                    self.answering = false
                    self.control = nil
                    await watch.next(orAfter: delay)
                    delay = min(delay * 2, .seconds(2))
                }
            }
        }
    }

    /// The service's program stopped answering: unless macOS no longer
    /// runs it, the app says it didn't start, converts here, and tries it
    /// again later.
    private func serviceStopped() async {
        await recheckStarts?()
        guard runsAsService else { return }
        serviceProblem = .notRunning
        await runAsService(false)
        // Its folder still holds the only key: it stays.
        guard !runsAsService else { return }
        retryServiceLater()
    }

    private func retryServiceLater() {
        serviceRetry?.cancel()
        let wait = serviceRetryWait
        serviceRetryWait = min(serviceRetryWait * 2, .seconds(3600))
        serviceRetry = Task { [weak self] in
            try? await Task.sleep(for: wait)
            guard !Task.isCancelled, let self, !self.runsAsService, self.serviceProblem == .notRunning else { return }
            await self.recheckStarts?()
            if !self.runsAsService, self.serviceProblem == .notRunning { self.retryServiceLater() }
        }
    }

    /// Settings' Try Again, when the service didn't start: it's tried now,
    /// not at the end of the wait, which goes on if it's still down.
    func retryService() async {
        guard !runsAsService, serviceProblem == .notRunning else { return }
        serviceRetry?.cancel()
        serviceRetry = nil
        await recheckStarts?()
        if !runsAsService, serviceProblem == .notRunning { retryServiceLater() }
    }

    /// The service answers: the next time it stops, the app waits a minute
    /// again before trying it.
    private func serviceAnswered() {
        serviceRetryWait = firstServiceRetry
        serviceRetry?.cancel()
        serviceRetry = nil
    }

    private func apply(_ new: WorkerStatus) {
        let previous = status
        // A failure line is about the page it was said on, and another
        // state or fault is another page.
        if previous?.state != new.state || previous?.error != new.error { actionFailed = nil }
        status = new
        answering = true
        runner.succeeded()
        if new.state != .unreachable, new.server != nil {
            lastReached = Date()
        }
        defaults.set(new.name, forKey: Keys.name)
        settleUnheardSwitch(new)
        // A program that no longer follows a server, as one that started
        // again before it kept the server it was told, is told again: once
        // as it drops it, not at every status after.
        if previous?.server != nil, new.server == nil { followSent = nil }
        if let server = new.server, chosen.map({ $0.matches(server) }) ?? true {
            remember(ChosenServer(id: server.id ?? chosen?.id, name: server.name ?? chosen?.name ?? server.address,
                                  address: server.address))
        }
        if runsAsService, !retestedSinceLogin, [.joined, .paused].contains(new.state), Self.onProcessor(new) {
            // Before anyone logged in it may not have had the encoder:
            // with someone logged in, it tests again, once.
            retestedSinceLogin = true
            Task { await retest() }
        }
        if Self.provesKey(new, chosen: chosen) {
            if !(previous.map { Self.provesKey($0, chosen: chosen) } ?? false) { joined?() }
            if runsAsService {
                // The service's program joined with its key: the copy in
                // the Keychain, from before it took over, goes.
                if FileManager.default.fileExists(atPath: WorkerKeyHandoff.keyFile(in: serviceFolder).path) {
                    try? keys.delete()
                    hasKey = true
                }
            } else {
                // Approved: the key the program made when it asked now
                // lets it in, and from here on lives in the Keychain.
                adoptKey()
            }
        }
        // Removed keeps the Keychain's copy: only a new approval, Ask Again
        // or Leave replaces it, so a removal the server didn't sign can't
        // take this Mac's key.
        followUpdate(new)
        handKeyToService()
        if let carried {
            self.carried = nil
            if let change = carried.differing(from: new) { self.change(change) }
        } else if runsAsService, !keepAwakeAgreed, (new.keepAwake ?? false) != keepAwake {
            // Changed while the service's program didn't answer.
            change(WorkerSettingsChange(keepAwake: keepAwake))
        }
        if runsAsService { keepAwakeAgreed = true }
        sendChosenServer()
        updateAwake()
    }

    /// Moves this Mac to its server's version through the installer in the
    /// bundle. Run in the app, the app starts it, and drains the worker
    /// once it has the new version ready; the service's installs as root by
    /// itself, and the app only shows how it goes.
    private func followUpdate(_ new: WorkerStatus) {
        guard !runsAsService else {
            installer.cancel()
            return
        }
        installer.due = { [weak self] in
            guard let self, !self.runsAsService, let status = self.status else { return }
            self.installer.consider(status, folder: self.folder)
        }
        installer.consider(new, folder: folder)
        if new.update?.state == .waitingForPlays, !drainingForUpdate, runner.isRunning {
            // Its stdin closed, the program drains: its plays move to
            // another machine, and it exits. No signal hurries it.
            drainingForUpdate = true
            runner.closeInput()
        }
    }

    /// Only joining the chosen server proves a key: testing comes before
    /// the server has taken it, and a status still about the server
    /// followed before proves nothing about the one chosen since.
    nonisolated static func provesKey(_ status: WorkerStatus, chosen: ChosenServer?) -> Bool {
        guard [.joined, .paused, .needsUpdate].contains(status.state),
              let id = status.server?.id, let chosen = chosen?.id else { return false }
        return id == chosen
    }

    /// The key in the Keychain goes to the service's folder, once its
    /// program has made it, with the server's pinned key and the machine's
    /// ID from the app's: the service's program reads them when the app
    /// sends it the server, and joins as the same machine, approved.
    private func handKeyToService() {
        guard runsAsService else { return }
        let file = WorkerKeyHandoff.keyFile(in: serviceFolder)
        guard !FileManager.default.fileExists(atPath: file.path),
              FileManager.default.isWritableFile(atPath: serviceFolder.path),
              let key = try? keys.read() else { return }
        do {
            try WorkerKeyHandoff.copyIdentity(from: appFolder, to: serviceFolder)
            try WorkerKeyHandoff.write(key, to: serviceFolder)
            hasKey = true
        } catch {
            NSLog("worker key: %@", error.localizedDescription)
        }
    }

    /// Moves the program between the app and the system service, keeping
    /// its approval and its settings. Its key goes where it runs: the
    /// Keychain here, a file only this user reads in the service's folder;
    /// the server's pinned key and the machine's ID go with it. The app
    /// then sends the program that takes over the server, and the settings
    /// the other had. A program that was running runs in its new place.
    func runAsService(_ service: Bool) async {
        guard service != runsAsService else { return }
        // The service runs the bundle's program too.
        if service, !checkProgram() { return }
        // The service runs only for the user who claimed it.
        if service, !(await claimService()) { return }
        let wasRunning = running
        if let status { carried = WorkerSettingsChange(keeping: status) }
        // The service's program keeps the Mac awake itself.
        if service { carried = (carried ?? WorkerSettingsChange()).with(keepAwake: keepAwake) }
        await withCheckedContinuation { done in stop { done.resume() } }
        if !service {
            do {
                // Copied, not moved: the service's program still runs on
                // them until it's released.
                if try WorkerKeyHandoff.adopt(from: serviceFolder, into: keys, removing: false) {
                    hasKey = true
                    try FileManager.default.createDirectory(at: appFolder, withIntermediateDirectories: true)
                    try WorkerKeyHandoff.copyIdentity(from: serviceFolder, to: appFolder)
                }
            } catch {
                NSLog("worker key: %@", error.localizedDescription)
            }
            // The two must never run on one key at once, and the service's
            // folder never goes with the only copy of the key: then the
            // service keeps converting.
            guard await releaseService() else {
                if wasRunning { start() }
                return
            }
        }
        runsAsService = service
        defaults.set(service, forKey: Keys.service)
        followSent = nil
        handKeyToService()
        if wasRunning { start() }
    }

    /// Claims the system service for this user, unless it's theirs
    /// already. True once it runs as them; else `serviceProblem` says why.
    func claimService() async -> Bool {
        switch service.ownerID() {
        case getuid():
            // It stopped answering before: is it back?
            if serviceProblem == .notRunning, (try? await claims.send(.claim)) != .claimed { return false }
            serviceProblem = nil
            return true
        case let other?:
            serviceProblem = .taken(userName(other))
            return false
        case nil:
            break
        }
        do {
            switch try await claims.send(.claim) {
            case .claimed:
                serviceProblem = nil
                return true
            case .notAdmin:
                serviceProblem = .notAdmin
            case .taken:
                serviceProblem = .taken(service.ownerID().flatMap(userName))
            case .released, .notOwner, .unknown:
                serviceProblem = .notRunning
            }
        } catch {
            NSLog("worker service: %@", String(describing: error))
            serviceProblem = .notRunning
        }
        return false
    }

    /// Has the service stop its program and forget this user, which
    /// removes its folder, key and all; it then waits to be claimed. One
    /// that isn't running can't be asked: the key that would rejoin it goes
    /// here, as the service would.
    ///
    /// Never while its folder holds the only copy of the key, unless the
    /// key is to go (Leave): then it stays this user's, and false says so.
    @discardableResult
    func releaseService(forgettingKey: Bool = false) async -> Bool {
        guard service.ownerID() == getuid() else { return true }
        guard forgettingKey || WorkerKeyHandoff.storeHolds(keyIn: serviceFolder, keys) else {
            actionFailed = "Couldn't keep this Mac's key in the Keychain, so it goes on converting before anyone logs in."
            return false
        }
        do {
            if try await claims.send(.release) == .released { return true }
        } catch {
            NSLog("worker service: %@", String(describing: error))
        }
        for name in ["key"] + WorkerKeyHandoff.identityFiles {
            try? FileManager.default.removeItem(at: serviceFolder.appendingPathComponent(name))
        }
        return true
    }

    private func forgetKey() {
        try? keys.delete()
        hasKey = false
    }

    /// Moves the program's key file into the Keychain, once approved.
    private func adoptKey() {
        do {
            if try WorkerKeyHandoff.adopt(from: folder, into: keys) {
                hasKey = true
            }
        } catch {
            NSLog("worker key: %@", error.localizedDescription)
        }
    }

    /// The Mac stays awake while it converts, on battery too, so no play
    /// breaks; and idle on power with Keep awake on, so the server can
    /// reach it. The display may sleep.
    private func updateAwake() {
        awake.hold(wantsAwake)
    }

    /// Whether the app keeps the Mac awake now. The service's program
    /// holds its own.
    var wantsAwake: Bool {
        !runsAsService
            && Self.staysAwake(running: running, converting: plays, keepAwake: keepAwake, onPower: onPower(),
                               state: status?.state)
    }

    /// Whether the Mac is on its power adapter; the tests stand in for it.
    @ObservationIgnored var onPower: () -> Bool = { PowerSource.onAdapter }

    /// Converting with its processor: it tested, and has no graphics card
    /// to name.
    nonisolated static func onProcessor(_ status: WorkerStatus) -> Bool {
        status.encoder != nil && status.gpu == nil
    }

    /// Awake while converting, and idle on power with Keep awake on, but
    /// not for a server that removed or turned away this Mac: it sends no
    /// plays until someone acts.
    nonisolated static func staysAwake(running: Bool, converting: Int, keepAwake: Bool, onPower: Bool,
                                       state: WorkerStatus.State? = nil) -> Bool {
        guard running else { return false }
        if converting > 0 { return true }
        if let state, [.removed, .turnedAway].contains(state) { return false }
        return keepAwake && onPower
    }

    // MARK: Actions

    /// Helps `server` from now on: the program follows it and asks to join.
    /// It leaves the server it followed first, whose key then no longer
    /// works, so once the program has taken the change the Keychain's goes
    /// too. A change it didn't take keeps the server and its key.
    func choose(_ server: ChosenServer) {
        actionFailed = nil
        // Another server, by its id: an address alone may be the same one,
        // which the program finds out, and its key is kept until then.
        if let new = server.id, let old = status?.server?.id ?? chosen?.id, new != old {
            switching = Switch(from: chosen, to: server)
        } else {
            switching = nil
        }
        remember(server)
        followSent = nil
        start()
        sendChosenServer()
    }

    @ObservationIgnored private var followSent: ChosenServer?

    /// A change to another server the program hasn't taken yet: the server
    /// chosen before, kept if it refuses.
    private struct Switch {
        var from: ChosenServer?
        var to: ChosenServer
        /// The program's answer was lost: it may have taken the change,
        /// and its next status that names a server says whether it did.
        var unheard = false
    }

    @ObservationIgnored private var switching: Switch?

    /// Tells the program which server to follow, once it answers, unless it
    /// already follows it. The program keeps the server it follows, so a
    /// later start with the key joins it again by itself.
    private func sendChosenServer() {
        guard let chosen, let control, followSent != chosen else { return }
        // Already following it, unless two machines announce it: then the
        // address chosen says which.
        if let status, let server = status.server, chosen.matches(server), status.twins.isEmpty { return }
        followSent = chosen
        Task {
            do {
                try await control.follow(id: chosen.id, address: chosen.address)
                actionFailed = nil
                if switching?.to == chosen {
                    switching = nil
                    forgetKey()
                }
            } catch WorkerControl.Failure.status {
                // Refused: the program kept its server.
                followSent = nil
                if let switching, switching.to == chosen, self.chosen == chosen {
                    self.switching = nil
                    if let from = switching.from { remember(from) }
                }
                actionFailed = Self.serverNotChanged(still: status?.server?.name)
            } catch {
                // No answer: the program may have left the old server and
                // taken the new one all the same. Its next status decides.
                if switching?.to == chosen {
                    switching?.unheard = true
                } else {
                    followSent = nil
                    actionFailed = Self.serverNotChanged(still: status?.server?.name)
                }
            }
        }
    }

    /// A change of server whose answer was lost, decided by the first status
    /// after it that names a server: the new one, and the old key goes; any
    /// other, and the old server comes back.
    private func settleUnheardSwitch(_ new: WorkerStatus) {
        guard let switching, switching.unheard, let server = new.server else { return }
        self.switching = nil
        if switching.to.matches(server) {
            forgetKey()
        } else {
            if chosen == switching.to, let from = switching.from { remember(from) }
            actionFailed = Self.serverNotChanged(still: server.name)
        }
    }

    /// A change of server the program didn't take: the server it still
    /// helps, when it has one.
    nonisolated static func serverNotChanged(still server: String?) -> String {
        server.map { "Couldn't change the server, so this Mac still helps \($0). Try again in a moment." }
            ?? "Couldn't change the server. Try again in a moment."
    }

    private func remember(_ server: ChosenServer) {
        guard chosen != server else { return }
        chosen = server
        defaults.set(try? JSONEncoder().encode(server), forKey: Keys.chosen)
    }

    func setPaused(_ paused: Bool) { change(WorkerSettingsChange(paused: paused)) }

    /// Update automatically, which the program keeps: while it's off, the
    /// program names its server's version but has nothing install it.
    func setUpdatesAutomatically(_ on: Bool) { change(WorkerSettingsChange(autoUpdate: on)) }

    /// Plays at once, held to what the server takes: 0 (automatic) to 16.
    func setMaxPlays(_ max: Int) {
        let range = WorkerSettingsChange.maxPlaysRange
        change(WorkerSettingsChange(maxPlays: Swift.min(Swift.max(max, range.lowerBound), range.upperBound)))
    }

    /// Renames this Mac, and gives the name the field shows after it. A
    /// blank field keeps the name it has; a name the server can't take
    /// stays in the field, and says so.
    @discardableResult
    func rename(_ name: String) -> String {
        guard !name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return self.name }
        guard let clean = Self.workerName(name) else {
            actionFailed = "That name can't be used on \(serverName). Choose another."
            return name
        }
        if clean != status?.name { change(WorkerSettingsChange(name: clean)) }
        return clean
    }

    private func change(_ settings: WorkerSettingsChange) {
        guard let control else {
            actionFailed = Self.notAnswering
            return
        }
        actionFailed = nil
        Task {
            do {
                applyAnswer(try await control.change(settings), from: control)
            } catch WorkerControl.Failure.status(409) where settings.name != nil {
                actionFailed = "Another machine on \(serverName) has that name. Choose another."
            } catch {
                actionFailed = "Couldn't save that. Try again in a moment."
            }
        }
    }

    /// Tests the video engine again, after one it couldn't use.
    func retest() async {
        guard let control else { return }
        if let new = try? await control.retest() { applyAnswer(new, from: control) }
    }

    /// A status a request was answered with, if it's from the program the
    /// app still follows and no older than what it has. An answer from a
    /// program left behind (the service's, after the worker came home, or
    /// one that restarted) would show its status as this Mac's, and use up
    /// the settings carried to the program that now runs.
    private func applyAnswer(_ new: WorkerStatus, from control: WorkerControl) {
        guard self.control?.file == control.file, new.rev >= (status?.rev ?? 0) else { return }
        apply(new)
    }

    /// Turns the request away and asks again, for a new code. After a
    /// removal the person chose to ask again, and the key goes, as the
    /// program's does. When the server no longer knows this Mac, the
    /// program asks with the key it has, and keeps it once approved, so
    /// the Keychain's, its only lasting copy, stays; so it does for a
    /// reason this app doesn't know, which a newer program may keep its
    /// key for too.
    func askAgain() async {
        let forgets = status?.state == .removed && status?.error.map(Self.keepsKeyRemoved.contains) != true
        guard await ask({ try await $0.askAgain() }), forgets else { return }
        forgetKey()
    }

    /// Removals after which the program asks again with the key it has.
    nonisolated static let keepsKeyRemoved: Set<WorkerStatus.Fault> = [.serverChanged, .unknown]

    static let notAnswering = "This Mac's worker isn't answering. Try again in a moment."

    /// Sends a request that changes the program's key, which the Keychain's
    /// follows only once the program took it. False, and the reason said,
    /// when it didn't.
    private func ask(_ request: (WorkerControl) async throws -> Void) async -> Bool {
        guard let control else {
            actionFailed = Self.notAnswering
            return false
        }
        do {
            try await request(control)
            actionFailed = nil
            return true
        } catch {
            actionFailed = Self.notAnswering
            return false
        }
    }

    /// The grant the approval page ended with. A refusal, such as another
    /// request's grant, changes nothing: the request goes on waiting, and
    /// the program still learns of the approval at its next look.
    func redeem(_ grant: ApprovalGrant) async {
        guard let control else { return }
        try? await control.redeem(grant)
    }

    /// Join as a New Machine, when another machine (a copy of this Mac's
    /// disk) uses its approval: the program makes a new key and machine id
    /// and asks again, and the old key goes.
    func joinAsNewMachine() async {
        guard await ask({ try await $0.askAgain(newMachine: true) }) else { return }
        forgetKey()
    }

    /// Leaves the server: it forgets this Mac and revokes its key, and the
    /// program, back to finding, is stopped until another server is chosen.
    /// The service is released, which removes its folder; the next server
    /// claims it again. The key goes either way, for a server too old to be
    /// asked. False when the server couldn't be told, and still lists this
    /// Mac.
    @discardableResult
    func leave() async -> Bool {
        var told = false
        // The program says it has left before it answers: followed, that
        // status would have it told to follow the server again.
        followTask?.cancel()
        followTask = nil
        if let control {
            do {
                // A reply that says nothing isn't the server told.
                if let reply = try await control.leave() { told = reply.error != .leftOffline }
            } catch {
                NSLog("worker leave: %@", error.localizedDescription)
            }
        }
        await withCheckedContinuation { continuation in
            stop { continuation.resume() }
        }
        if runsAsService {
            await releaseService(forgettingKey: true)
        } else {
            try? FileManager.default.removeItem(at: WorkerKeyHandoff.keyFile(in: folder))
        }
        forgetKey()
        chosen = nil
        followSent = nil
        defaults.removeObject(forKey: Keys.chosen)
        return told
    }

    // MARK: Names

    /// The name in Sharing settings, such as "Robin's Mac mini".
    static var computerName: String {
        (SCDynamicStoreCopyComputerName(nil, nil) as String?) ?? ProcessInfo.processInfo.hostName
    }

    /// `name` as the server takes one, as its CheckWorkerName judges it:
    /// only what prints, no slashes, 1 to 64 characters as it counts them
    /// (a Go string's runes, which are Unicode scalars), not dots alone,
    /// and neither of the words its pages use in their addresses. Nil when
    /// nothing of that is left.
    nonisolated static func workerName(_ name: String) -> String? {
        let cleaned = StatedText.clean(name.replacingOccurrences(of: "/", with: "-").replacingOccurrences(of: "\\", with: "-"))
        let short = StatedText.prefix(cleaned, scalars: 64).trimmingCharacters(in: .whitespaces)
        guard !short.isEmpty, !short.allSatisfy({ $0 == "." }), !["add", "requests"].contains(short.lowercased()) else {
            return nil
        }
        return short
    }
}
