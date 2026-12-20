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
    /// The server runs another release, which this Mac moves to first.
    case updating(version: String, step: UpdateStep)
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
    /// An admin turned the request away; it may ask again after `after`,
    /// and never asks by itself.
    case turnedAway(after: Date?)
    /// Nobody approved it within ten minutes.
    case expired
    /// The server runs a release older than the floor, which no worker
    /// joins.
    case serverBehind(server: String, mac: String)
    /// Five machines already wait to be approved; it asks again by itself
    /// at `retry`.
    case busy(retry: Date?)
    /// It couldn't use its video encoder, so it converts with its
    /// processor, `plays` at once: at once where the server allows it
    /// (`canContinue`), else once an admin does.
    case noGPU(plays: Int, canContinue: Bool)
    /// The server removed this Mac.
    case removed
    /// The server no longer knows this Mac: something at `host` answers as
    /// it, with another key.
    case serverChanged(host: String?)
    /// Another machine, at `from`, joined with this Mac's approval.
    case duplicate(from: String?)
    /// The server was reached through a proxy on its own machine; it has
    /// its own address, such as `example`, where one was found.
    case proxied(example: String?)
    /// The server this Mac left wasn't told.
    case leftOffline
    /// The server runs a release this Mac doesn't have, why, and when the
    /// installer tries again by itself.
    case cantUpdate(version: String, why: UpdateHold, retry: Date?)
    /// The server no longer takes this Mac's key, for a reason this app
    /// doesn't know.
    case refused
    /// Two or more machines, at `addresses`, announce the server this Mac
    /// follows; it joins none until it's told which.
    case twoServers(addresses: [String])
    /// The worker program in this app failed macOS's check of its
    /// signature, so the app doesn't run it; the app it replaced is being
    /// put back, when the installer kept one.
    case notOurs(puttingBack: Bool)
    /// The `version` installed failed its check when it first started, and
    /// the app it replaced couldn't be put back yet: the program holds,
    /// joining nothing, and tries again at `retry`.
    case cantPutBack(version: String, retry: Date?)
}

/// How far the installer is with the server's release.
enum UpdateStep: Equatable {
    /// Starting, or downloading and checking it.
    case getting
    /// Ready: the plays converting here move to another machine first.
    case waitingForPlays
    /// Swapping the app, which then opens again.
    case installing
}

/// A server's name as a button or menu item says it, in title case:
/// "Open Robin's Server". A word of lowercase letters alone starts with a
/// capital, but the short words title case keeps small; a word with a
/// capital, a digit, a dot or a hyphen already ("macOS", "nas-box") is a
/// name as typed, and stays. Only Settings' footer shortens it (`short`).
enum TitleCase {
    static let longest = 23

    private static let small: Set<String> = ["a", "an", "and", "as", "at", "but", "by", "for", "in", "nor", "of", "on",
                                             "or", "the", "to", "up", "via"]

    static func of(_ name: String) -> String {
        name.split(separator: " ", omittingEmptySubsequences: false).map { word in
            guard !small.contains(String(word)), let first = word.first, first.isLowercase,
                  word.allSatisfy({ $0.isLowercase || $0 == "'" || $0 == "\u{2019}" }) else { return String(word) }
            return first.uppercased() + word.dropFirst()
        }.joined(separator: " ")
    }

    /// The name, past `longest` letters shortened in the middle, so its
    /// start and end show and "Leave …" fits beside Settings' other
    /// buttons. A button that shows it names the server whole to
    /// VoiceOver.
    static func short(_ name: String) -> String {
        let name = of(name)
        guard name.count > longest else { return name }
        let head = name.prefix(longest / 2).trimmingCharacters(in: .whitespaces)
        let tail = name.suffix(longest - 1 - longest / 2).trimmingCharacters(in: .whitespaces)
        return head + "…" + tail
    }
}

/// Why this Mac doesn't have its server's release: Update automatically
/// is off, the installer's last try failed, or the server runs a version
/// no feed lists.
enum UpdateHold: Equatable, Hashable, CaseIterable {
    case turnedOff
    /// The update feed doesn't list it for Mac yet.
    case notOut
    /// Older than every release the update feed keeps for Mac.
    case tooOld
    /// Installed too often lately: it waits a while before the next.
    case limit
    case download
    /// The download wasn't the signed release.
    case untrusted
    /// What it installed started as another version.
    case wrongVersion
    /// The worker program in what it installed failed the app's check, and
    /// the app it replaced was put back.
    case helper
    /// This account can't replace the app: it is installed by hand.
    case notWritable
    /// The plays didn't move off in time.
    case plays
    case system
    /// This copy can't update itself, such as a development build.
    case noInstaller
    case failed
    /// The server runs a development build, which no update feed lists.
    case development

    init(_ failure: WorkerStatus.Update.Failure?, detail: WorkerStatus.Update.Detail? = nil) {
        switch failure {
        case .notOut: self = detail == .tooOld ? .tooOld : .notOut
        case .limit: self = .limit
        case .download: self = .download
        case .notSigned where detail == .helper: self = .helper
        case .signature, .notSigned: self = .untrusted
        case .wrongVersion: self = .wrongVersion
        case .notWritable: self = .notWritable
        case .plays: self = .plays
        case .system: self = .system
        case .noInstaller: self = .noInstaller
        case .failed, .unknown, nil: self = .failed
        }
    }
}

/// A server this Mac left without telling it, for setup to say so.
struct LeftOffline: Equatable {
    var server: String
}

extension SetupFault {
    /// A fault that outlasts setup: one an admin or another machine causes
    /// after this Mac joined. The top of Settings shows it with its fix as
    /// a button, and the menu points there.
    var outlastsSetup: Bool {
        switch self {
        case .serverChanged, .duplicate, .proxied, .removed, .refused, .twoServers, .notOurs, .cantPutBack: return true
        default: return false
        }
    }

    /// The fault the top of Settings shows for `status`: setup's own page
    /// for it, when that is one that outlasts setup.
    static func afterJoining(_ status: WorkerStatus?, program: SetupFault? = nil) -> SetupFault? {
        if let program { return program }
        guard let status, case .fault(let fault) = SetupContext(step: .joining).page(for: status),
              fault.outlastsSetup else { return nil }
        return fault
    }

    /// The menu's line under the fault's own title, and its dot, for the
    /// faults the menu names; nil for those it words by the state.
    var inMenu: (mark: WorkerSummary.Mark, detail: String)? {
        switch self {
        case .serverChanged, .removed, .refused: return (.problem, "Ask again in Settings")
        case .duplicate: return (.problem, "Join as a new machine in Settings")
        case .proxied: return (.problem, "Choose its own address in Settings")
        case .twoServers: return (.problem, "Choose yours in Settings")
        case .notOurs(let puttingBack):
            return puttingBack ? (.busy, "Putting back the version before") : (.problem, "Download WatchMyMedia again")
        case .cantPutBack: return (.problem, "Couldn't put back the version before · trying again")
        case .serverBehind(let server, let mac): return (.problem, "It's on \(server), this Mac on \(mac)")
        case .cantUpdate(let version, let why, _):
            switch why {
            case .turnedOff: return (.problem, "Update automatically is off")
            case .notOut: return (.busy, "\(version) isn't out for Mac yet · looking again")
            // Waits too, as notOut: nothing here went wrong.
            case .tooOld: return (.busy, "\(version) is too old to download for Mac")
            case .limit: return (.busy, "Installed several versions lately · waiting")
            case .download: return (.problem, "Couldn't download \(version) · trying again")
            case .untrusted: return (.problem, "The download didn't check out · trying again")
            case .wrongVersion: return (.problem, "The new version reports itself as another · trying again")
            case .helper: return (.problem, "The new version's worker program didn't check out · trying again")
            case .notWritable: return (.problem, "Install \(version) by hand")
            case .plays: return (.busy, "Its plays didn't move in time · trying again")
            case .system: return (.problem, "macOS didn't let it install · trying again")
            case .noInstaller: return (.problem, "This Mac can't get \(version) by itself")
            case .failed: return (.problem, "Couldn't install \(version) · trying again")
            case .development: return (.problem, "A development build · install it by hand")
            }
        default: return nil
        }
    }

    static func twoServers(_ status: WorkerStatus) -> SetupFault? {
        let twins = status.twins
        guard !twins.isEmpty else { return nil }
        return .twoServers(addresses: twins.map { WorkerStatus.url(for: $0.address)?.host ?? $0.address })
    }
}

extension SetupPage {
    /// The page's heading.
    func title(server: String, code: String?) -> String {
        switch self {
        case .role: return "What will this Mac do?"
        case .chooseServer: return "Which server will this Mac help?"
        case .asking: return "Asking \(server)"
        case .approve: return "Approve this Mac"
        case .testing: return "Setting up this Mac"
        case .ready: return "This Mac now helps \(server)"
        case .updating: return "Updating this Mac"
        case .fault(let fault): return FaultCard.words(fault, server: server, code: code).title
        }
    }

    /// What VoiceOver announces when the program's status brings this
    /// page by itself; nil for the pages the person moves to.
    func announcement(server: String, code: String?) -> String? {
        switch self {
        case .role, .chooseServer: return nil
        case .approve(let code):
            return "\(title(server: server, code: code)). Code \(code.map(String.init).joined(separator: " "))"
        default: return title(server: server, code: code)
        }
    }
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
    /// Continue with the Processor was chosen, where the server allows it.
    var continuedOnProcessor = false
    /// The chosen server's own addresses on the network, for a proxied one.
    var found: [FoundServer] = []
    /// The fault for this app's worker program, when it failed its check.
    var program: SetupFault?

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
        if let program { return .fault(program) }
        guard let status else { return .asking }
        // Held, it says so whatever its state, which it no longer moves on.
        if let update = status.update, update.state == .failed, update.error == .notSigned, update.detail == .putBack {
            return .fault(.cantPutBack(version: update.version, retry: update.retryAt))
        }
        if let fault = status.error, let page = page(for: fault, status) {
            return page
        }
        if let twins = SetupFault.twoServers(status) { return .fault(twins) }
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
            return .fault(.turnedAway(after: status.retryAt))
        case .testing:
            return .testing
        case .joined, .paused:
            // The server allows it on the processor: it says so once.
            if WorkerController.onProcessor(status), !continuedOnProcessor {
                return .fault(.noGPU(plays: status.measuredPlays, canContinue: true))
            }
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
        case .busy: return .fault(.busy(retry: status.retryAt))
        case .version: return versionPage(status)
        case .noGPU: return .fault(.noGPU(plays: status.measuredPlays, canContinue: false))
        case .expired: return .fault(.expired)
        case .serverChanged: return .fault(.serverChanged(host: status.serverURL?.host))
        case .duplicate: return .fault(.duplicate(from: status.duplicateFrom))
        case .proxied: return .fault(.proxied(example: ownAddress(of: status.server)))
        // Said after Leave, on the page that chooses the next server.
        case .leftOffline, .unknown: return nil
        }
    }

    /// The server's address on the network, as found there, other than the
    /// one this Mac reached it at.
    private func ownAddress(of server: WorkerStatus.Server?) -> String? {
        guard let id = server?.id else { return nil }
        let reached = server.flatMap { WorkerStatus.url(for: $0.address)?.host }
        // With its port, to type under Other Server.
        return found.first { $0.serverID == id && $0.address.host != reached }
            .flatMap { found in found.address.host.map { "\($0):\(found.address.port ?? 27587)" } }
    }

    /// A server below the floor waits to be updated; from the floor up,
    /// older or newer, this Mac moves to its version by itself, without
    /// asking, as the installer reports.
    private func versionPage(_ status: WorkerStatus) -> SetupPage {
        let server = status.server?.version ?? status.update?.version ?? ""
        if Versions.serverIsBehind(server) {
            return .fault(.serverBehind(server: server, mac: appVersion))
        }
        // The program names the version once the server has proved it, and
        // never one that isn't a release's.
        guard let update = status.update else {
            if !server.isEmpty, !Versions.isRelease(server) {
                return .fault(.cantUpdate(version: server, why: .development, retry: nil))
            }
            return .updating(version: server, step: .getting)
        }
        guard status.updatesAutomatically else {
            return .fault(.cantUpdate(version: update.version, why: .turnedOff, retry: nil))
        }
        switch update.state {
        case .failed: return .fault(.cantUpdate(version: update.version, why: UpdateHold(update.error, detail: update.detail), retry: update.retryAt))
        case .waitingForPlays: return .updating(version: update.version, step: .waitingForPlays)
        case .installing: return .updating(version: update.version, step: .installing)
        case .downloading, .unknown, nil: return .updating(version: update.version, step: .getting)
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

    init(worker: WorkerController, browser: ServerBrowser) {
        self.worker = worker
        self.browser = browser
    }

    /// Continue with the Processor, where the server allows it.
    var continuedOnProcessor = false
    /// Enter an Address…: the Other Server sheet is open.
    var enteringAddress = false

    var page: SetupPage {
        SetupContext(step: step, localNetworkDenied: browser.denied,
                     continuedOnProcessor: continuedOnProcessor, found: browser.servers,
                     program: worker.programFault).page(for: worker.status)
    }

    /// Enter an Address…, for a server reached through a proxy.
    func enterAddress() {
        chooseServer()
        enteringAddress = true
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
        continuedOnProcessor = false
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
        guard let url = approvalLink else { return }
        approval?.cancel()
        let sheet = ApprovalSheet(window: window) { [weak self] result in
            self?.approval = nil
            self?.approvalEnded(result)
        }
        approval = sheet
        sheet.open(url)
    }

    /// The sheet's end: with a grant, the program redeems it at once.
    /// Approved or not, the status says what comes next; an address that
    /// isn't one of the page's does nothing.
    func approvalEnded(_ result: ApprovalSheet.Result?) {
        guard case .approved(let grant?) = result else { return }
        Task { await worker.redeem(grant) }
    }

    /// Sign In and Approve…'s link, while the program waits with a
    /// request whose id it says; nil otherwise, and the window then offers
    /// only the code, to approve on the server's page.
    var approvalLink: URL? {
        guard case .approve = page, let base = worker.status?.serverURL, let request = worker.status?.request else { return nil }
        return Self.approvalURL(server: base, request: request)
    }

    /// `<server>/settings/transcoding/approve?request=<id>&from=app`, the
    /// web's page for this request. By its id, never its code: a link that
    /// carried the code would let a machine that only sent an admin a link
    /// be approved by the admin typing that code back.
    nonisolated static func approvalURL(server: URL, request: String) -> URL? {
        guard request.wholeMatch(of: ApprovalGrant.requestID) != nil else { return nil }
        var components = URLComponents(url: server.appendingPathComponent("settings/transcoding/approve"), resolvingAgainstBaseURL: false)
        // from=app: the page closes into the app's callback once approved.
        components?.queryItems = [URLQueryItem(name: "request", value: request), URLQueryItem(name: "from", value: "app")]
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

/// What the approval page hands the app for its program's request: the
/// request's id and a one-time grant the program redeems for its key.
struct ApprovalGrant: Encodable, Equatable, Sendable {
    var request: String
    var grant: String

    /// A request id is 16 lowercase hex characters; a grant, 32 random
    /// bytes in unpadded base64url, 43 characters.
    static let requestID = #/^[0-9a-f]{16}$/#
    private static let grantText = #/^[A-Za-z0-9_-]{43}$/#

    init?(request: String, grant: String) {
        guard request.wholeMatch(of: Self.requestID) != nil, grant.wholeMatch(of: Self.grantText) != nil else { return nil }
        self.request = request
        self.grant = grant
    }
}

/// The server's approval page in an ephemeral ASWebAuthenticationSession:
/// the admin signs in for this approval alone, so no admin stays signed in
/// on this Mac, and macOS asks nothing first. The app never holds the
/// sign-in. The page ends it at
/// `watchmymedia-worker://approved?request=<id>&grant=<grant>`, at
/// `watchmymedia-worker://approved` from a server that gives no grant, or
/// at `watchmymedia-worker://closed` for Not Now, which leaves the request
/// waiting.
@MainActor
final class ApprovalSheet: NSObject, ASWebAuthenticationPresentationContextProviding {
    enum Result: Equatable {
        /// Approved, with the grant for the program when the page gave one.
        case approved(ApprovalGrant?)
        case closed
    }

    nonisolated static let callbackScheme = "watchmymedia-worker"

    private weak var window: NSWindow?
    private let ended: @MainActor (Result?) -> Void
    private var session: ASWebAuthenticationSession?
    private var cancelled = false

    init(window: NSWindow?, ended: @escaping @MainActor (Result?) -> Void) {
        self.window = window
        self.ended = ended
    }

    func open(_ url: URL) {
        let session = ASWebAuthenticationSession(url: url, callbackURLScheme: Self.callbackScheme) { [weak self] callback, _ in
            MainActor.assumeIsolated {
                guard let self, !self.cancelled else { return }
                // Cancelled, or an address that isn't the page's: nothing
                // to act on.
                self.ended(callback.flatMap(Self.result(from:)))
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

    /// Only the page's two addresses, exactly: anything else is nil.
    nonisolated static func result(from url: URL) -> Result? {
        guard let parts = URLComponents(url: url, resolvingAgainstBaseURL: false), parts.scheme == callbackScheme,
              parts.user == nil, parts.password == nil, parts.port == nil, parts.path.isEmpty, parts.fragment == nil
        else { return nil }
        let items = parts.queryItems ?? []
        switch parts.host {
        case "closed":
            return items.isEmpty ? .closed : nil
        case "approved":
            if items.isEmpty { return .approved(nil) }
            guard items.count == 2, Set(items.map(\.name)) == ["request", "grant"],
                  let request = items.first(where: { $0.name == "request" })?.value,
                  let grant = items.first(where: { $0.name == "grant" })?.value,
                  let handed = ApprovalGrant(request: request, grant: grant) else { return nil }
            return .approved(handed)
        default:
            return nil
        }
    }

    nonisolated func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        MainActor.assumeIsolated { window ?? NSApp.keyWindow ?? ASPresentationAnchor() }
    }
}
