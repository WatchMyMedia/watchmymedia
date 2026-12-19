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
    /// An admin turned the request away.
    case turnedAway
    /// Nobody approved it within ten minutes.
    case expired
    /// The server runs an older release than this Mac.
    case serverBehind(server: String, mac: String)
    /// Five machines already wait to be approved.
    case busy
    /// It would convert on its processor, until an admin allows that.
    case noGPU
    /// The server removed this Mac.
    case removed
    /// The server no longer knows this Mac.
    case serverChanged
    /// Another machine joined with this Mac's key.
    case duplicate
    /// The server was reached through a proxy on its own machine.
    case proxied
    /// The server this Mac left wasn't told.
    case leftOffline
    /// The server runs a newer release that this Mac can't get by itself.
    case cantUpdate(version: String)
    /// The server no longer takes this Mac's key, for a reason this app
    /// doesn't know.
    case refused
}

/// A server this Mac left without telling it, for setup to say so.
struct LeftOffline: Equatable {
    var server: String
    var url: URL?
}

/// Where setup is, apart from what the program says.
struct SetupContext: Equatable {
    enum Step: Equatable {
        case role, chooseServer, joining
    }

    var step: Step
    var localNetworkDenied = false
    var appVersion = Versions.app
    var now = Date()
    /// Where this Mac is with its server's newer release.
    var update: UpdateProgress?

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
            // Closing the sign-in isn't a no: the request still waits on
            // the server's Transcoding page, so the code stays up.
            if let expires = status.expiresAt, expires <= now { return .fault(.expired) }
            return .approve(code: code)
        case .turnedAway:
            return .fault(.turnedAway)
        case .testing:
            return .testing
        case .joined, .paused:
            return .ready
        case .needsUpdate:
            return versionPage(status)
        case .unreachable:
            return .fault(.noAnswer)
        case .removed:
            // Only a removal the program explains as such says an admin did it.
            return status.error == nil ? .fault(.removed) : .fault(.refused)
        }
    }

    private func page(for fault: WorkerStatus.Fault, _ status: WorkerStatus) -> SetupPage? {
        switch fault {
        case .notLocal: return .fault(.notLocal)
        case .noAnswer: return .fault(.noAnswer)
        case .busy: return .fault(.busy)
        case .version: return versionPage(status)
        case .noGPU: return .fault(.noGPU)
        case .expired: return .fault(.expired)
        case .serverChanged: return .fault(.serverChanged)
        case .duplicate: return .fault(.duplicate)
        case .proxied: return .fault(.proxied)
        // Said after Leave, on the page that chooses the next server.
        case .leftOffline, .unknown: return nil
        }
    }

    /// A server behind this Mac waits to be updated; one ahead of it has
    /// this Mac update itself, without asking.
    private func versionPage(_ status: WorkerStatus) -> SetupPage {
        let server = status.server?.version ?? status.update?.version ?? ""
        if Versions.serverIsBehind(server, app: appVersion) {
            return .fault(.serverBehind(server: server, mac: appVersion))
        }
        let version = status.update?.version ?? server
        // Updating only while Sparkle installs it.
        switch update ?? .unavailable(version) {
        case .installing(let installing): return .updating(version: installing)
        case .looking: return .asking
        case .unavailable(let missing): return .fault(.cantUpdate(version: missing))
        }
    }
}

/// The setup window's state: the step, the server picked in the list, and
/// the approval sheet.
@MainActor
@Observable
final class SetupModel {
    var step: SetupContext.Step = .role
    /// The server Leave couldn't tell, until another is chosen.
    var leftOffline: LeftOffline?
    /// The first launch's choice: true to help a server.
    var helps = false
    var selected: FoundServer.ID?
    /// Whether Back from which server goes to the first launch's question.
    private(set) var offersRole = false

    /// The setup window, for the approval sheet to sit on.
    @ObservationIgnored weak var window: NSWindow?
    @ObservationIgnored private var approval: ApprovalSheet?

    let worker: WorkerController
    let browser: ServerBrowser

    /// Where this Mac is with its server's newer release, from the updater.
    @ObservationIgnored var update: @MainActor () -> UpdateProgress? = { nil }

    init(worker: WorkerController, browser: ServerBrowser) {
        self.worker = worker
        self.browser = browser
    }

    var page: SetupPage {
        SetupContext(step: step, localNetworkDenied: browser.denied, update: update()).page(for: worker.status)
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
        leftOffline = nil
        step = .joining
        worker.choose(server)
    }

    func askAgain() {
        Task { await worker.askAgain() }
    }

    // MARK: Approval

    /// Opens the server's own approval page in a sheet over the window. The
    /// window moves on by itself once the status says approved.
    func approve() {
        guard case .approve(let code) = page, let base = worker.status?.serverURL,
              let url = Self.approvalURL(server: base, code: code) else { return }
        approval?.cancel()
        let sheet = ApprovalSheet(window: window) { [weak self] _ in
            // Approved or not, the status says what comes next.
            self?.approval = nil
        }
        approval = sheet
        sheet.open(url)
    }

    /// `<server>/settings/transcoding/approve?code=XXXX`, the web's page.
    nonisolated static func approvalURL(server: URL, code: String) -> URL? {
        var components = URLComponents(url: server.appendingPathComponent("settings/transcoding/approve"), resolvingAgainstBaseURL: false)
        // from=app: the page closes into the app's callback once approved.
        components?.queryItems = [URLQueryItem(name: "code", value: code), URLQueryItem(name: "from", value: "app")]
        return components?.url
    }

    /// Approved, from anywhere: the sheet's work is done.
    func statusChanged(from old: WorkerStatus?, to new: WorkerStatus?) {
        guard Self.approvalIsOver(from: old?.state, to: new?.state) else { return }
        approval?.cancel()
        approval = nil
    }

    /// The program tests only once approved, so testing straight after
    /// waiting is the approval; joined is in any case.
    nonisolated static func approvalIsOver(from old: WorkerStatus.State?, to new: WorkerStatus.State?) -> Bool {
        switch new {
        case .joined, .paused: return true
        case .testing: return old == .waiting
        default: return false
        }
    }
}

/// The server's approval page in an ephemeral ASWebAuthenticationSession:
/// the admin signs in for this approval alone, so no admin stays signed in
/// on this Mac, and macOS asks nothing first. The app never holds the
/// sign-in. The page ends it at `watchmymedia-worker://approved`, or
/// `watchmymedia-worker://closed` for Not Now, which leaves the request
/// waiting.
@MainActor
final class ApprovalSheet: NSObject, ASWebAuthenticationPresentationContextProviding {
    enum Result: Equatable {
        case approved, closed
    }

    nonisolated static let callbackScheme = "watchmymedia-worker"

    private weak var window: NSWindow?
    private let ended: @MainActor (Result) -> Void
    private var session: ASWebAuthenticationSession?
    private var cancelled = false

    init(window: NSWindow?, ended: @escaping @MainActor (Result) -> Void) {
        self.window = window
        self.ended = ended
    }

    func open(_ url: URL) {
        let session = ASWebAuthenticationSession(url: url, callbackURLScheme: Self.callbackScheme) { [weak self] callback, _ in
            MainActor.assumeIsolated {
                guard let self, !self.cancelled else { return }
                self.ended(callback.map(Self.result(from:)) ?? .closed)
            }
        }
        session.presentationContextProvider = self
        session.prefersEphemeralWebBrowserSession = true
        self.session = session
        session.start()
    }

    func cancel() {
        cancelled = true
        session?.cancel()
        session = nil
    }

    nonisolated static func result(from url: URL) -> Result {
        url.scheme == callbackScheme && url.host?.lowercased() == "approved" ? .approved : .closed
    }

    nonisolated func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        MainActor.assumeIsolated { window ?? NSApp.keyWindow ?? ASPresentationAnchor() }
    }
}
