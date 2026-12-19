import AppKit
import Foundation
import Observation
import ServiceManagement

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
/// while installing an update, or as the Mac shuts down asks nothing.
enum QuitRule {
    static func asks(role: AppRole?, converting plays: Int, updating: Bool, loggingOut: Bool) -> Bool {
        role == .worker && plays > 0 && !updating && !loggingOut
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

    @ObservationIgnored let server: ServerController
    let worker: WorkerController
    let browser: ServerBrowser
    let setup: SetupModel
    @ObservationIgnored let updater: Updater?
    @ObservationIgnored private let roles: RoleStore
    @ObservationIgnored private let confirm: @MainActor (Confirmation) -> Bool
    @ObservationIgnored private var loggingOut = false
    /// Set by a view that can open windows.
    @ObservationIgnored var openSetupWindow: (@MainActor () -> Void)?

    init(server: ServerController, worker: WorkerController, browser: ServerBrowser,
         updater: Updater?, roles: RoleStore = RoleStore(),
         confirm: @escaping @MainActor (Confirmation) -> Bool = AppModel.ask) {
        self.server = server
        self.worker = worker
        self.browser = browser
        self.updater = updater
        self.roles = roles
        self.confirm = confirm
        setup = SetupModel(worker: worker, browser: browser)
        role = roles.load()
        worker.updateAvailable = { [weak updater] version in updater?.serverRuns(version) }
        NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.willPowerOffNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.loggingOut = true }
        }
    }

    static let shared = AppModel(server: .shared, worker: WorkerController(), browser: ServerBrowser(), updater: .shared)

    /// Starts what this Mac does, or asks on the first launch.
    func launched() {
        updater?.configure(worker: role == .worker, automatic: worker.updatesAutomatically)
        switch role {
        case .server:
            server.start()
        case .worker:
            if worker.chosen != nil {
                worker.start()
            } else {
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
    /// the app quits and asks again next time.
    func setupClosed() {
        setupWanted = false
        if role == nil {
            NSApp.terminate(nil)
            return
        }
        if setup.step != .joining { browser.stop() }
    }

    /// Setup finished: the app opens at login unless that was turned off.
    func setupDone() {
        browser.stop()
        if !UserDefaults.standard.bool(forKey: "loginItemChosen") {
            setOpenAtLogin(true)
        }
    }

    // MARK: Changing what this Mac does

    /// Make This Mac a Worker…: the server stops and its data stays.
    func makeThisMacAWorker() {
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
    /// starts with whatever data it had.
    func useAsServer() {
        guard confirm(.useAsServer(server: worker.serverName, plays: worker.plays)) else { return }
        worker.stop { [weak self] in
            guard let self else { return }
            become(.server)
            server.start()
        }
    }

    /// Leave <server>…: it forgets this Mac, and setup starts again.
    func leaveServer() {
        guard confirm(.leave(server: worker.serverName)) else { return }
        Task {
            await worker.leave()
            setup.chooseServer()
            showSetup()
        }
    }

    /// Change… in Settings: another server, approved again.
    func changeServer() {
        setup.chooseServer()
        showSetup()
    }

    private func become(_ new: AppRole) {
        role = new
        roles.save(new)
        updater?.configure(worker: new == .worker, automatic: worker.updatesAutomatically)
    }

    // MARK: Settings shared by both

    private(set) var openAtLogin = SMAppService.mainApp.status == .enabled

    func setOpenAtLogin(_ on: Bool) {
        UserDefaults.standard.set(true, forKey: "loginItemChosen")
        do {
            if on {
                try SMAppService.mainApp.register()
            } else {
                try SMAppService.mainApp.unregister()
            }
        } catch {
            NSLog("open at login: %@", error.localizedDescription)
        }
        openAtLogin = SMAppService.mainApp.status == .enabled
    }

    func setUpdatesAutomatically(_ on: Bool) {
        worker.updatesAutomatically = on
        updater?.configure(worker: role == .worker, automatic: on)
    }

    // MARK: Quitting

    func shouldTerminate() -> NSApplication.TerminateReply {
        if QuitRule.asks(role: role, converting: worker.plays, updating: updater?.installing != nil, loggingOut: loggingOut),
           !confirm(.quit(plays: worker.plays)) {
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
