import AppKit
import AuthenticationServices
import Foundation
import Observation

/// What the setup window shows. Setup asks three things: what this Mac
/// does, which server, and an admin's approval. Everything else takes a
/// default and changes in Settings.
enum SetupPage: Equatable {
    /// What will this Mac do?
    case role
    /// Which server will this Mac help?
    case chooseServer
    /// The program is starting, finding the server or asking it.
    case asking
    /// The code, with Sign In and Approve….
    case approve(code: String)
    /// Approved: the program tests its video engine.
    case testing
    /// Joined: what it chose, with Open Settings….
    case ready
    /// The server runs a newer release, which this Mac installs first.
    case updating(version: String)
    /// When setup can't go on, in place of the step.
    case fault(SetupFault)

    /// The dot lit for the step, of three; nil on the first launch's
    /// question.
    var step: Int? {
        switch self {
        case .role: return nil
        case .chooseServer: return 1
        case .testing, .ready: return 3
        default: return 2
        }
    }
}

enum SetupFault: Equatable {
    /// Local Network is off for the app.
    case localNetwork
    /// The server didn't answer.
    case noAnswer
    /// The Mac reaches the server from outside its network.
    case notLocal
    /// The sign-in was closed, the code ran out or was turned away.
    case notApproved
    /// Someone who isn't an admin signed in; their name when the page said.
    case notAdmin(name: String?)
    /// The server runs an older release than this Mac.
    case serverBehind(server: String, mac: String)
    /// Five machines already wait to be approved.
    case busy
    /// The Mac's video engine can't be used.
    case noGPU
    /// The server removed this Mac.
    case removed
}

/// Where setup is, apart from what the program says.
struct SetupContext: Equatable {
    enum Step: Equatable {
        case role, chooseServer, joining
    }

    var step: Step
    var localNetworkDenied = false
    /// The approval sheet was closed before the Mac was approved.
    var signInClosed = false
    /// The approval page said the person signed in isn't an admin.
    var notAdmin: String??
    var appVersion = Versions.app
    var now = Date()

    /// The page for the program's status. Every state and fault the
    /// program reports lands on one page.
    func page(for status: WorkerStatus?) -> SetupPage {
        switch step {
        case .role:
            return .role
        case .chooseServer:
            return localNetworkDenied ? .fault(.localNetwork) : .chooseServer
        case .joining:
            break
        }
        guard let status else { return .asking }
        if let fault = status.error, let page = page(for: fault, status) {
            return page
        }
        switch status.state {
        case .finding, .asking, .stopping, .unknown:
            return .asking
        case .waiting:
            guard let code = status.code, !code.isEmpty else { return .asking }
            if let expires = status.expiresAt, expires <= now { return .fault(.notApproved) }
            if let name = notAdmin { return .fault(.notAdmin(name: name)) }
            if signInClosed { return .fault(.notApproved) }
            return .approve(code: code)
        case .turnedAway:
            return .fault(.notApproved)
        case .testing:
            return .testing
        case .joined, .paused:
            return .ready
        case .needsUpdate:
            return versionPage(status)
        case .unreachable:
            return .fault(.noAnswer)
        case .removed:
            return .fault(.removed)
        }
    }

    private func page(for fault: WorkerStatus.Fault, _ status: WorkerStatus) -> SetupPage? {
        switch fault {
        case .notLocal: return .fault(.notLocal)
        case .noAnswer: return .fault(.noAnswer)
        case .busy: return .fault(.busy)
        case .version: return versionPage(status)
        case .noGPU: return .fault(.noGPU)
        case .expired: return .fault(.notApproved)
        case .unknown: return nil
        }
    }

    /// A server behind this Mac waits to be updated; one ahead of it has
    /// this Mac update itself, without asking.
    private func versionPage(_ status: WorkerStatus) -> SetupPage {
        let server = status.server?.version ?? status.update?.version ?? ""
        if Versions.serverIsBehind(server, app: appVersion) {
            return .fault(.serverBehind(server: server, mac: appVersion))
        }
        return .updating(version: status.update?.version ?? server)
    }
}

/// The setup window's state: the step, the server picked in the list, and
/// the approval sheet.
@MainActor
@Observable
final class SetupModel {
    var step: SetupContext.Step = .role
    /// The first launch's choice: true to help a server.
    var helps = false
    var selected: FoundServer.ID?
    /// Whether Back from which server goes to the first launch's question.
    private(set) var offersRole = false
    private(set) var signInClosed = false
    private(set) var notAdmin: String??

    /// The setup window, for the approval sheet to sit on.
    @ObservationIgnored weak var window: NSWindow?
    @ObservationIgnored private var approval: ApprovalSheet?

    let worker: WorkerController
    let browser: ServerBrowser

    init(worker: WorkerController, browser: ServerBrowser) {
        self.worker = worker
        self.browser = browser
    }

    var page: SetupPage {
        SetupContext(step: step, localNetworkDenied: browser.denied, signInClosed: signInClosed, notAdmin: notAdmin)
            .page(for: worker.status)
    }

    /// The first launch: asks what this Mac does, picking Help when a
    /// server is on the network.
    func beginFirstRun() {
        step = .role
        offersRole = true
        browser.start()
    }

    /// Straight to which server, from Make This Mac a Worker… or Change….
    func chooseServer() {
        step = .chooseServer
        browser.start()
    }

    /// Picks the server alone on the network, or keeps the pick.
    func found(_ servers: [FoundServer]) {
        if step == .role, !servers.isEmpty { helps = true }
        if selected.flatMap({ id in servers.first { $0.id == id } }) == nil {
            let pickable = servers.filter { !Versions.serverIsBehind($0.version) }
            selected = pickable.count == 1 ? pickable[0].id : nil
        }
    }

    func join(_ server: ChosenServer) {
        signInClosed = false
        notAdmin = nil
        step = .joining
        worker.choose(server)
    }

    func askAgain() {
        signInClosed = false
        notAdmin = nil
        Task { await worker.askAgain() }
    }

    func signInAsSomeoneElse() {
        notAdmin = nil
        approve(ephemeral: true)
    }

    // MARK: Approval

    /// Opens the server's own approval page in a sheet over the window. The
    /// window moves on by itself once the status says approved.
    func approve(ephemeral: Bool = false) {
        guard case .approve(let code) = page, let base = worker.status?.serverURL,
              let url = Self.approvalURL(server: base, code: code) else { return }
        signInClosed = false
        approval?.cancel()
        let sheet = ApprovalSheet(window: window) { [weak self] result in
            self?.approvalEnded(result)
        }
        approval = sheet
        sheet.open(url, ephemeral: ephemeral)
    }

    /// `<server>/settings/transcoding/approve?code=XXXX`, the web's page.
    nonisolated static func approvalURL(server: URL, code: String) -> URL? {
        var components = URLComponents(url: server.appendingPathComponent("settings/transcoding/approve"), resolvingAgainstBaseURL: false)
        components?.queryItems = [URLQueryItem(name: "code", value: code)]
        return components?.url
    }

    /// The program moved past waiting: the sheet's work is done.
    func statusChanged() {
        switch worker.status?.state {
        case .testing, .joined, .paused:
            approval?.cancel()
            approval = nil
            signInClosed = false
            notAdmin = nil
        default:
            break
        }
    }

    private func approvalEnded(_ result: ApprovalSheet.Result) {
        approval = nil
        switch result {
        case .notAdmin(let name):
            notAdmin = .some(name)
        case .closed:
            if case .approve = page { signInClosed = true }
        case .approved:
            break
        }
    }
}

/// The server's approval page in ASWebAuthenticationSession, which shares
/// Safari's sign-in: a passkey or the password is asked only when the
/// admin isn't signed in already. The admin's sign-in stays in the page;
/// the app never holds it. The page may end it by sending the browser to
/// `watchmymedia-worker://approve?result=approved|not_admin&name=…`.
@MainActor
final class ApprovalSheet: NSObject, ASWebAuthenticationPresentationContextProviding {
    enum Result: Equatable {
        case approved, closed
        case notAdmin(String?)
    }

    static let callbackScheme = "watchmymedia-worker"

    private weak var window: NSWindow?
    private let ended: @MainActor (Result) -> Void
    private var session: ASWebAuthenticationSession?
    private var cancelled = false

    init(window: NSWindow?, ended: @escaping @MainActor (Result) -> Void) {
        self.window = window
        self.ended = ended
    }

    func open(_ url: URL, ephemeral: Bool) {
        let session = ASWebAuthenticationSession(url: url, callbackURLScheme: Self.callbackScheme) { [weak self] callback, _ in
            MainActor.assumeIsolated {
                guard let self, !self.cancelled else { return }
                self.ended(callback.map(Self.result(from:)) ?? .closed)
            }
        }
        session.presentationContextProvider = self
        // Ephemeral for Sign In as Someone Else…, so Safari's sign-in isn't used.
        session.prefersEphemeralWebBrowserSession = ephemeral
        self.session = session
        session.start()
    }

    func cancel() {
        cancelled = true
        session?.cancel()
        session = nil
    }

    nonisolated static func result(from url: URL) -> Result {
        let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        let value = { (name: String) in items.first { $0.name == name }?.value }
        switch value("result") {
        case "not_admin": return .notAdmin(value("name").flatMap { $0.isEmpty ? nil : $0 })
        case "approved": return .approved
        default: return .closed
        }
    }

    nonisolated func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        MainActor.assumeIsolated { window ?? NSApp.keyWindow ?? ASPresentationAnchor() }
    }
}
