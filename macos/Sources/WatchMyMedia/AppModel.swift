import AppKit
import Foundation
import Observation

/// What this Mac does.
enum AppRole: String, Equatable, Sendable {
    /// Keeps the library and serves it: `watchmymedia serve`.
    case server
    /// Converts video for another server: `watchmymedia worker`. It never
    /// starts a server, not even once.
    case worker
}

/// Where the role is kept, and what an install from before the question
/// counts as.
struct RoleStore {
    var defaults: UserDefaults = .standard
    var serverData: URL = AppPaths.serverData

    /// nil until the first launch's question is answered. An install from
    /// before the question has a server's database, and stays a server.
    func load() -> AppRole? {
        if let raw = defaults.string(forKey: "role"), let role = AppRole(rawValue: raw) {
            return role
        }
        if FileManager.default.fileExists(atPath: serverData.appendingPathComponent("watchmymedia.db").path) {
            return .server
        }
        return nil
    }

    func save(_ role: AppRole) {
        defaults.set(role.rawValue, forKey: "role")
    }
}

/// A question asked in an alert before something stops.
struct Confirmation: Equatable {
    var title: String
    var message: String
    var confirm: String

    /// From a server's menu: Make This Mac a Worker….
    static func makeWorker(watching: Int, recording: Int) -> Confirmation {
        var stops = "Its server stops"
        if watching > 0 {
            stops += watching == 1 ? ", and 1 person watching from it now loses their place"
                : ", and \(watching) people watching from it now lose their place"
        }
        if recording > 0 {
            stops += watching > 0 ? ". " : ", and "
            stops += recording == 1 ? "1 recording stops" : "\(recording) recordings stop"
        }
        return Confirmation(title: "Make this Mac a worker?",
            message: stops + ".\n\nIts library and accounts stay on this Mac, and come back if you make it a server again.",
            confirm: "Stop Server and Continue")
    }

    /// From a worker's Settings: Use as a Server….
    static func useAsServer(server: String, plays: Int) -> Confirmation {
        var message = "It stops helping \(server)."
        if plays > 0 {
            message += plays == 1 ? " Its play moves to another machine." : " Its \(plays) plays move to another machine."
        }
        return Confirmation(title: "Use this Mac as a server?",
            message: message + "\n\nThen you set up the server in your browser.", confirm: "Use as a Server")
    }

    /// From a worker's Settings: Leave <server>….
    static func leave(server: String) -> Confirmation {
        Confirmation(title: "Leave \(server)?",
            message: "This Mac stops converting for it, and \(server) forgets it.\n\nTo help again, set it up and have an admin approve it.",
            confirm: "Leave")
    }

    /// Settings › Starts › Before anyone logs in.
    static let beforeLogin = Confirmation(title: "Run it before anyone logs in?",
        message: "It runs in the background as a system service, so it converts after a restart even when nobody logs in.\n\n"
            + "macOS then asks you to allow it in Login Items, with an administrator's password.\n\n"
            + "After a power cut, a Mac with FileVault still waits for its password at startup.",
        confirm: "Continue")

    /// Before anyone logs in while plays convert here: they move as it
    /// switches.
    static func beforeLogin(converting plays: Int) -> Confirmation {
        guard plays > 0 else { return beforeLogin }
        var question = beforeLogin
        question.message += plays == 1
            ? "\n\nThe play it's converting moves to another machine as it switches. People watching may see a short pause."
            : "\n\nThe \(plays) plays it's converting move to another machine as it switches. People watching may see a short pause."
        return question
    }

    /// Back from Before anyone logs in while the service converts: its
    /// plays move as it switches, as Quit says.
    static func startsWhileConverting(plays: Int) -> Confirmation {
        Confirmation(title: plays == 1 ? "Change when it starts while converting 1 play?"
                        : "Change when it starts while converting \(plays) plays?",
            message: plays == 1 ? "It moves to another machine as this Mac switches. People watching may see a short pause."
                : "They move to another machine as this Mac switches. People watching may see a short pause.",
            confirm: "Change")
    }

    /// Quit, only while plays are converting here.
    static func quit(plays: Int) -> Confirmation {
        Confirmation(title: plays == 1 ? "Quit while converting 1 play?" : "Quit while converting \(plays) plays?",
            message: plays == 1 ? "It moves to another machine. People watching may see a short pause."
                : "They move to another machine. People watching may see a short pause.",
            confirm: "Quit")
    }
}

/// Quitting asks first only while plays are converting here: they move to
/// another machine, and people watching may see a pause. Quitting when idle,
/// while installing an update, or as the Mac shuts down asks nothing, and
/// neither does quitting while the system service converts, which goes on.
enum QuitRule {
    static func asks(role: AppRole?, converting plays: Int, updating: Bool, loggingOut: Bool,
                     service: Bool = false) -> Bool {
        role == .worker && plays > 0 && !updating && !loggingOut && !service
    }
}

/// The app: what this Mac does, the server or the worker it runs, setup,
/// and changing from one to the other. Nothing is deleted on the way: a
/// server's library and accounts stay for when it is a server again.
@MainActor
@Observable
final class AppModel {
    private(set) var role: AppRole?
    /// Whether the setup window was asked for; one restored by the system
    /// at launch closes itself.
    var setupWanted = false
    /// Whether this user is an administrator of the Mac, who alone may run
    /// the worker before anyone logs in.
    private(set) var isAdmin = false
    /// Make This Mac a Worker… is new to a server's menu until first chosen.
    private(set) var workerItemIsNew: Bool

    @ObservationIgnored let server: ServerController
    let worker: WorkerController
    let browser: ServerBrowser
    let setup: SetupModel
    @ObservationIgnored let updater: Updater?
    /// Opens a worker's app again once the service's installer has replaced
    /// it; nil in the tests that don't watch.
    @ObservationIgnored private let replacement: AppReplacement?
    @ObservationIgnored private let reopen: @MainActor (URL) throws -> Void
    @ObservationIgnored private let items: BackgroundItems
    @ObservationIgnored private let roles: RoleStore
    @ObservationIgnored private let confirm: @MainActor (Confirmation) -> Bool
    @ObservationIgnored private let checkAdmin: @MainActor () -> Bool
    @ObservationIgnored private let quit: @MainActor () -> Void
    @ObservationIgnored private var loggingOut = false
    /// Set by a view that can open windows, which opens setup if it was
    /// asked for before there was one.
    @ObservationIgnored var openSetupWindow: (@MainActor () -> Void)? {
        didSet { if setupWanted { openSetupWindow?() } }
    }

    /// Set once Open at login or Starts was chosen, by the person or when
    /// the Mac first joined; never chosen again for them.
    private static let loginItemChosen = "loginItemChosen"
    static let workerItemUsed = "workerItemUsed"

    init(server: ServerController, worker: WorkerController, browser: ServerBrowser,
         updater: Updater?, roles: RoleStore = RoleStore(), items: BackgroundItems,
         confirm: @escaping @MainActor (Confirmation) -> Bool = AppModel.ask,
         isAdmin: @escaping @MainActor () -> Bool = { isAdministrator() },
         quit: @escaping @MainActor () -> Void = { NSApp.terminate(nil) },
         replacement: AppReplacement? = nil,
         reopen: @escaping @MainActor (URL) throws -> Void = { try AppReplacement.reopen($0) }) {
        self.server = server
        self.worker = worker
        self.browser = browser
        self.updater = updater
        self.items = items
        self.roles = roles
        self.confirm = confirm
        checkAdmin = isAdmin
        self.quit = quit
        self.replacement = replacement
        self.reopen = reopen
        setup = SetupModel(worker: worker, browser: browser)
        workerItemIsNew = !roles.defaults.bool(forKey: Self.workerItemUsed)
        role = roles.load()
        readStarts()
        worker.quitForUpdate = { [weak self] in self?.quit() }
        worker.joined = { [weak self] in self?.firstJoined() }
        worker.recheckStarts = { [weak self] in await self?.refreshStarts() }
        NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.willPowerOffNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.loggingOut = true }
        }
        // Back from Login Items, where the service may have been allowed or
        // turned off.
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                Task { await self.refreshStarts() }
            }
        }
    }

    static let shared = AppModel(server: .shared, worker: WorkerController(), browser: ServerBrowser(), updater: .shared,
                                 items: SystemBackgroundItems(), replacement: AppReplacement())

    /// Starts what this Mac does, or asks on the first launch.
    func launched() {
        configureUpdates()
        switch role {
        case .server:
            server.start()
        case .worker:
            if worker.chosen != nil {
                Task {
                    await renewService()
                    await refreshStarts()
                    worker.start()
                }
            } else {
                Task { await refreshStarts() }
                setup.chooseServer()
                showSetup()
            }
        case nil:
            setup.beginFirstRun()
            showSetup()
        }
    }

    func showSetup() {
        setupWanted = true
        NSApp.activate()
        openSetupWindow?()
    }

    // MARK: The first launch's question

    func chooseServerRole() {
        setupWanted = false
        browser.stop()
        become(.server)
        server.start()
    }

    func chooseHelping() {
        become(.worker)
        setup.chooseServer()
    }

    /// The setup window closed: with no choice made on the first launch,
    /// the app quits and asks again next time. One the system restored,
    /// which closed itself unasked, changes nothing.
    func setupClosed() {
        guard setupWanted else { return }
        setupWanted = false
        browser.stop()
        if role == nil { quit() }
    }

    /// The Mac joined its server: from the first time, the app opens at
    /// login, unless Open at login or Starts was already chosen.
    private func firstJoined() {
        guard !roles.defaults.bool(forKey: Self.loginItemChosen), starts == .whenOpened else { return }
        setOpenAtLogin(true)
    }

    // MARK: Changing what this Mac does

    /// Make This Mac a Worker…: the server stops and its data stays.
    func makeThisMacAWorker() {
        if workerItemIsNew {
            workerItemIsNew = false
            roles.defaults.set(true, forKey: Self.workerItemUsed)
        }
        let watching = Set(server.plays.filter { $0.mode != "recording" }.map(\.user)).count
        let recording = server.plays.filter { $0.mode == "recording" }.count
        guard confirm(.makeWorker(watching: watching, recording: recording)) else { return }
        server.shutdown { [weak self] in
            guard let self else { return }
            become(.worker)
            setup.chooseServer()
            showSetup()
        }
    }

    /// Use as a Server…: the worker stops, its plays move, and the server
    /// starts with whatever data it had. A server isn't a system service:
    /// the worker's service goes, and its key comes back to the Keychain
    /// for when this Mac helps again.
    func useAsServer() {
        // The server runs the same program: refused, the card stays.
        guard worker.programFault == nil,
              confirm(.useAsServer(server: worker.serverName, plays: worker.plays)) else { return }
        worker.stop { [weak self] in
            guard let self else { return }
            Task {
                await self.removeService()
                self.readStarts()
                self.become(.server)
                self.server.start()
            }
        }
    }

    /// Leave <server>…: it forgets this Mac, and setup starts again, saying
    /// so if the server couldn't be told.
    func leaveServer() {
        let server = worker.serverName
        guard confirm(.leave(server: server)) else { return }
        Task {
            let told = await worker.leave()
            setup.leftOffline = told ? nil : LeftOffline(server: server)
            setup.chooseServer()
            showSetup()
        }
    }

    /// Change… in Settings: another server, approved again.
    func changeServer() {
        setup.chooseServer()
        showSetup()
    }

    /// Enter an Address…, from a proxied server's box in Settings.
    func enterAddress() {
        setup.enterAddress()
        showSetup()
    }

    private func become(_ new: AppRole) {
        role = new
        roles.save(new)
        configureUpdates()
    }

    /// A server updates with Sparkle; a worker moves to its server's
    /// version with the bundle's installer, and Sparkle leaves it alone.
    /// Before anyone logs in, the service's installer replaces the app
    /// under it, which then opens again.
    private func configureUpdates() {
        updater?.configure(worker: role == .worker)
        guard role == .worker else {
            replacement?.cancel()
            return
        }
        replacement?.watch { [weak self] in self?.appReplaced() }
    }

    /// The app on disk is another version: the service's installer put it
    /// there, and this one opens it once it has quit. Run in the app, the
    /// installer that replaced it opens it again itself.
    func appReplaced() {
        guard role == .worker, worker.runsAsService, let bundle = replacement?.bundle else {
            if role == .worker { replacement?.watch { [weak self] in self?.appReplaced() } }
            return
        }
        do {
            try reopen(bundle)
        } catch {
            NSLog("reopen: %@", error.localizedDescription)
            return
        }
        quit()
    }

    /// The worker's state as the menu says it.
    var workerSummary: WorkerSummary {
        WorkerSummary.of(worker.status, server: worker.serverName, running: worker.running,
                         lastReached: worker.lastReached, setUp: worker.chosen != nil, program: worker.programFault)
    }

    /// What VoiceOver says for the menu bar icon: the app, and a worker's
    /// state, which the menu's first line shows with its dot.
    var menuBarLabel: String {
        role == .worker ? "WatchMyMedia, \(workerSummary.title)" : "WatchMyMedia"
    }

    // MARK: Starts

    /// When the worker starts, as macOS has registered it.
    private(set) var starts: WorkerStart = .whenOpened
    /// Before anyone logs in was chosen, and waits for an administrator to
    /// allow it in Login Items; the worker runs in the app meanwhile.
    private(set) var serviceNeedsApproval = false
    /// The server's menu offers this alone.
    private(set) var openAtLogin = false
    /// What changing Starts last failed with, for Settings to show.
    private(set) var startsFailed: String?

    /// Before anyone logs in is offered only to an administrator, and to
    /// the app in /Applications.
    var canRunBeforeLogin: Bool { isAdmin && WorkerStart.runsFromApplications(items.bundle) }

    /// Why Before anyone logs in isn't offered here, under Starts.
    var beforeLoginNote: StartsNote? {
        guard !canRunBeforeLogin, starts != .beforeLogin else { return nil }
        guard WorkerStart.runsFromApplications(items.bundle) else {
            return StartsNote(title: "Move WatchMyMedia to Applications to run it before anyone logs in",
                detail: "The background service runs only from the Applications folder. Quit WatchMyMedia, drag it there, and open it again.")
        }
        return Self.note(.notAdmin, person: WorkerStart.person)
    }

    /// The digest of the service definition this user registered: kept
    /// only by the user who registered it, which also says so.
    static let registeredKey = "serviceRegistered"
    private var registeredHere: Bool { roles.defaults.string(forKey: Self.registeredKey) != nil }

    /// Registers the service, and remembers which definition this user
    /// registered. It throws as well when it needs allowing, which the
    /// status says: registered all the same.
    private func registerService() throws {
        defer {
            if items.service == .enabled || items.service == .requiresApproval {
                roles.defaults.set(items.serviceDigest ?? "", forKey: Self.registeredKey)
            }
        }
        try items.registerService()
    }

    /// After an update that changed the service's definition, launchd still
    /// has the old one: registering it again has launchd take the new. The
    /// claim stays, so the program comes back for the same user.
    func renewService() async {
        guard items.service == .enabled || items.service == .requiresApproval,
              registeredHere || worker.service.ownerID() == getuid(),
              let digest = items.serviceDigest, roles.defaults.string(forKey: Self.registeredKey) != digest else { return }
        // The new definition would run this bundle's program: one that
        // fails its check is never registered, and the old stays.
        guard worker.checkProgram() else { return }
        do {
            try await items.unregisterService()
            try registerService()
        } catch {
            NSLog("starts: registering the service again: %@", error.localizedDescription)
        }
    }

    /// Whether the registered service is this user's: claimed for them, or
    /// registered from here and not claimed by anyone yet. macOS registers
    /// one service for the whole Mac, so another user's isn't this user's
    /// choice, claimed or not.
    private var serviceIsMine: Bool {
        worker.service.ownerID().map { $0 == getuid() } ?? registeredHere
    }

    private func readStarts() {
        isAdmin = checkAdmin()
        let service = serviceIsMine ? items.service : .notRegistered
        openAtLogin = items.app == .enabled
        serviceNeedsApproval = service == .requiresApproval
        starts = WorkerStart.from(app: items.app, service: service)
    }

    /// Follows what macOS has registered: a worker runs as the service once
    /// it's allowed and claimed for this user, and in the app otherwise, as
    /// when it was turned off in Login Items.
    func refreshStarts() async {
        readStarts()
        if starts == .beforeLogin, !serviceNeedsApproval { startsFailed = nil }
        guard role == .worker else { return }
        // Claimed only by the user who chose it: another user's app reading
        // Starts first doesn't take one it finds unclaimed. One claimed by
        // another user is still looked at, to say whose it is.
        await worker.runAsService(items.service == .enabled && (serviceIsMine || worker.service.ownerID() != nil))
        if worker.serviceProblem == .notAdmin {
            // Nobody here may claim it: one this user registered isn't
            // left running as root for nothing.
            await removeService()
            readStarts()
        }
    }

    /// Under Starts: what Before anyone logs in does and, until it's
    /// chosen, that macOS asks an administrator once. Once chosen, the
    /// asking is the Waiting to be allowed row's, while it waits.
    static func startsCaption(chosen: Bool) -> String {
        let does = "Before anyone logs in keeps it converting after a restart, with nobody logged in."
        return chosen ? does : does + " macOS asks an administrator to allow it once."
    }

    var startsCaption: String { Self.startsCaption(chosen: starts == .beforeLogin) }

    /// A line under Starts, and its fixes, if any.
    struct StartsNote: Equatable {
        var title: String
        var detail: String
        var fixes: [Fix] = []

        enum Fix: Equatable {
            case tryAgain, openLoginItems

            var label: String {
                switch self {
                case .tryAgain: return "Try Again"
                case .openLoginItems: return "Open Login Items…"
                }
            }
        }
    }

    /// A fix under Starts.
    func act(_ fix: StartsNote.Fix) async {
        switch fix {
        case .tryAgain: await worker.retryService()
        case .openLoginItems: openLoginItems()
        }
    }

    /// Why the service doesn't run this user's worker, under Starts.
    var serviceNote: StartsNote? {
        worker.serviceProblem.map { Self.note($0, person: WorkerStart.person) }
    }

    /// The service's program on its processor, as it may be before anyone
    /// logged in; nil when it has the encoder.
    nonisolated static func processorNote(_ status: WorkerStatus?, server: String) -> StartsNote? {
        guard let status, WorkerController.onProcessor(status) else { return nil }
        let title = "This Mac couldn't use its video encoder before anyone logged in"
        if status.error == .noGPU {
            // The server takes no plays from it until an admin allows its
            // processor.
            return StartsNote(title: title,
                detail: "So it would convert with its processor once an admin allows that on \(server)'s Transcoding page. It tests again when someone logs in.")
        }
        let plays = status.measuredPlays
        let count = plays > 0 ? ", up to \(plays == 1 ? "1 play" : "\(plays) plays") at once" : ""
        return StartsNote(title: title, detail: "So it converts with its processor\(count), and tests again when someone logs in.")
    }

    nonisolated static func note(_ problem: WorkerController.ServiceProblem, person: String) -> StartsNote {
        switch problem {
        case .notAdmin:
            return StartsNote(title: "Only an administrator of this Mac can run it before anyone logs in",
                detail: "\(person) isn't one, so it keeps converting while \(person) is logged in. Log in as an administrator to choose it.")
        case .taken(let owner):
            let name = owner.map(givenName)
            return StartsNote(title: "\(name ?? "Another user") already runs it before anyone logs in",
                detail: "One person on this Mac can. It keeps converting for \(name.map { "\($0)'s" } ?? "their") choice of server.")
        case .notRunning:
            return StartsNote(title: "The background service didn't start",
                detail: "So it keeps converting while \(person) is logged in. Try again, or check that WatchMyMedia is allowed in System Settings › General › Login Items.",
                fixes: [.tryAgain, .openLoginItems])
        }
    }

    /// Settings › Starts. Before anyone logs in asks first, and then macOS
    /// asks an administrator to allow it, in Login Items, which opens.
    func setStarts(_ new: WorkerStart) async {
        // A program that failed its check runs nowhere: its card says so.
        if new.runsAsService, !worker.checkProgram() { return }
        // Moving the program stops the one converting: it asks first, as
        // Quit does.
        let converting = new.runsAsService != worker.runsAsService ? worker.plays : 0
        if new == .beforeLogin, starts != .beforeLogin {
            guard canRunBeforeLogin, confirm(.beforeLogin(converting: converting)) else { return }
        } else if converting > 0 {
            guard confirm(.startsWhileConverting(plays: converting)) else { return }
        }
        roles.defaults.set(true, forKey: Self.loginItemChosen)
        startsFailed = nil
        var failure: Error?
        if new.runsAsService {
            if items.service != .enabled, items.service != .requiresApproval {
                // Throws as well when it needs allowing, which the status says.
                do { try registerService() } catch { failure = error }
            }
        } else {
            await removeService()
        }
        if new.opensAtLogin != (items.app == .enabled) {
            do { try items.setApp(new.opensAtLogin) } catch { failure = failure ?? error }
        }
        await refreshStarts()
        if starts != new, let failure {
            NSLog("starts: %@", failure.localizedDescription)
            startsFailed = Self.startsFailed(kept: starts, person: WorkerStart.person, macOS: failure.localizedDescription)
        }
        if serviceNeedsApproval { items.openLoginItems() }
    }

    func openLoginItems() { items.openLoginItems() }

    /// Under Starts when macOS didn't take a change: what it still does,
    /// then macOS's own reason.
    nonisolated static func startsFailed(kept: WorkerStart, person: String, macOS reason: String) -> String {
        let said = reason.last.map { ".!?".contains($0) } == true ? reason : reason + "."
        return "Couldn't change when it starts, so it still \(kept.still(person: person)). macOS said: \(said)"
    }

    /// The key comes home and the service forgets this user, which stops
    /// its program; then launchd lets it go. One another user claimed
    /// stays, and so does an unclaimed one another user registered.
    private func removeService() async {
        // Whose it is, before releasing it forgets.
        let mine = serviceIsMine
        await worker.runAsService(false)
        // Not while its folder holds the only key: the service stays.
        guard await worker.releaseService() else { return }
        guard mine, items.service == .enabled || items.service == .requiresApproval else { return }
        do {
            try await items.unregisterService()
            roles.defaults.removeObject(forKey: Self.registeredKey)
        } catch {
            NSLog("starts: %@", error.localizedDescription)
        }
    }

    // MARK: Settings shared by both

    func setOpenAtLogin(_ on: Bool) {
        roles.defaults.set(true, forKey: Self.loginItemChosen)
        do {
            try items.setApp(on)
        } catch {
            NSLog("open at login: %@", error.localizedDescription)
        }
        readStarts()
    }

    func setUpdatesAutomatically(_ on: Bool) {
        worker.setUpdatesAutomatically(on)
    }

    // MARK: Quitting

    /// Whether Quit asks first: while the app's worker converts, unless it
    /// quits for its replacement, macOS logs out, or the service converts.
    var quitAsks: Bool {
        QuitRule.asks(role: role, converting: worker.plays, updating: worker.quitsForUpdate, loggingOut: loggingOut,
                      service: worker.runsAsService)
    }

    func shouldTerminate() -> NSApplication.TerminateReply {
        if quitAsks, !confirm(.quit(plays: worker.plays)) {
            return .terminateCancel
        }
        let done = { NSApp.reply(toApplicationShouldTerminate: true) }
        switch role {
        case .worker:
            worker.stop(then: done)
        case .server, nil:
            server.shutdown(then: done)
        }
        return .terminateLater
    }

    /// An alert, as macOS asks before something stops.
    static func ask(_ question: Confirmation) -> Bool {
        NSApp.activate()
        let alert = NSAlert()
        alert.messageText = question.title
        alert.informativeText = question.message
        alert.addButton(withTitle: question.confirm)
        alert.addButton(withTitle: "Cancel")
        return alert.runModal() == .alertFirstButtonReturn
    }
}
