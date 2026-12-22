import Foundation
import Observation
import OpenAPIRuntime
import WMMAPI
import WMMModel

/// Servers found on the network, remembered, and the one in use
/// (android/core/data/.../RealServerRepository.kt).
@MainActor
@Observable
final class RealServerRepository: ServerRepository {
    private(set) var discovered: [DiscoveredServer] = []
    private(set) var localNetworkDenied = false

    var saved: [SavedServer] { store.saved }
    var current: SavedServer? { store.current }
    var reachable: Bool? { reachability?.serverID == current?.server.id ? reachability?.answered : nil }

    /// What the last check of the server in use found.
    private var reachability: (serverID: String, answered: Bool)?

    @ObservationIgnored private let store: LocalStore
    @ObservationIgnored private let discovery: any ServerDiscovery
    @ObservationIgnored private let probeSession: URLSession
    @ObservationIgnored private let probeTimeout: Duration
    @ObservationIgnored private let localAddressTimeout: Duration
    @ObservationIgnored private let now: @Sendable () -> Date
    @ObservationIgnored private let reader: ServerInfoReader
    /// The screens browsing now; discovery runs while there is one.
    @ObservationIgnored private var browsing = 0
    /// The question to each other server that is out now, by server ID
    /// (``askOther(_:)``): whoever needs its answer waits for the same one.
    @ObservationIgnored private var questions: [String: SharedQuestion<Void>] = [:]

    /// - Parameters:
    ///   - probeSession: for looking up a typed address; gives up connecting quickly.
    ///   - probeTimeout: how long one address may take altogether.
    ///   - localAddressTimeout: how long ``localAddress()`` looks.
    init(store: LocalStore, discovery: any ServerDiscovery, probeSession: URLSession, probeTimeout: Duration, localAddressTimeout: Duration = .seconds(10),
         now: @escaping @Sendable () -> Date, reader: ServerInfoReader? = nil) {
        self.reader = reader ?? ServerInfoReader(store: store, session: probeSession, timeout: probeTimeout, now: now)
        self.store = store
        self.discovery = discovery
        self.probeSession = probeSession
        self.probeTimeout = probeTimeout
        self.localAddressTimeout = localAddressTimeout
        self.now = now
    }

    var lookedOnNetwork: Bool { store.state.lookedOnNetwork == true }

    func rememberLooked() {
        guard !lookedOnNetwork else { return }
        store.update { $0.lookedOnNetwork = true }
    }

    /// Counted, so a picker that takes another's place (Add a server's sheet
    /// when an iPad window is resized) keeps discovery going although the
    /// old one's stop comes after the new one's start.
    func startDiscovery() {
        browsing += 1
        guard browsing == 1 else { return }
        discovered = []
        discovery.start(
            found: { [weak self] in self?.discovered = $0 },
            denied: { [weak self] in
                self?.localNetworkDenied = $0
                self?.store.localNetwork.denied = $0
            }
        )
    }

    func stopDiscovery() {
        guard browsing > 0 else { return }
        browsing -= 1
        if browsing == 0 { discovery.stop() }
    }

    /// Tries each URL the address could mean, in order, and returns the first
    /// that answers as a WatchMyMedia server; refuses one that is too old.
    /// A failure says what was found: a reply
    /// this app can't read (update), a server error (restarting), something
    /// else answering, or nothing.
    func probe(_ address: String) async throws -> Server {
        var reached = false
        var outdated = false
        var serverError: Int?
        var explained: APIError?
        let bases = try self.bases(address)
        for base in bases {
            try Task.checkCancellation()
            do {
                let server = try await lookUp(base, within: probeTimeout)
                if server.tooOld { throw ServerTooOldError(server: server) }
                return server
            } catch let error as ServerTooOldError {
                throw error
            } catch {
                if Task.isCancelled { throw CancellationError() }
                switch Self.failure(error) {
                case .unreachable: break
                case .explained(let message): explained = message
                case .reached: reached = true
                case .serverError(let status): serverError = serverError ?? status
                case .outdated: outdated = true
                }
            }
        }
        let shown = address.trimmingCharacters(in: .whitespacesAndNewlines)
        if outdated { throw APIError(status: nil, message: Self.outdatedMessage(shown)) }
        if let serverError { throw APIError(status: serverError, message: Self.serverErrorMessage(shown, status: serverError)) }
        if reached { throw APIError(status: nil, message: "\(shown) doesn't look like a WatchMyMedia server.") }
        if let explained { throw explained }
        let homeOnly = bases.first?.host().map(isHomeOnlyHost) ?? false
        if localNetworkDenied && homeOnly { throw APIError(status: nil, message: localNetworkOffMessage) }
        throw ServerUnreachableError(address: shown, homeOnly: homeOnly)
    }

    /// The URLs to ask for `address`. The address of a server this device
    /// keeps, or has found on this network, is asked as it stands first: one
    /// kept from before may have a path (a proxy that serves it under one),
    /// which is dropped from an address someone types.
    private func bases(_ address: String) throws -> [URL] {
        let candidates = try ServerAddress.candidates(address)
        let known = (store.saved.map(\.server.baseURL) + discovered.map(\.baseURL)).first { $0.absoluteString == address }
        guard let known else { return candidates }
        return [known] + candidates.filter { $0 != known }
    }

    /// GET /api/server at `base`.
    private func lookUp(_ base: URL, within timeout: Duration) async throws -> Server {
        let api = store.api(baseURL: base, session: probeSession)
        let info = try await withDeadline(timeout) { try await api.client.getServer().ok.body.json }
        return Server(
            id: info.id, name: info.name, baseURL: base, version: info.version, apiLevel: Int(info.apiLevel),
            setupRequired: info.setupRequired, turnstile: info.turnstile, passkeys: info.passkeys ?? false
        )
    }

    /// How long a server has to say which server it is, as a switch gives it.
    private static let identifyTimeout: Duration = .seconds(5)

    /// Which server answers at `base`: GET /api/server there, with no
    /// sign-in. What the store asks before a kept sign-in goes to a server
    /// that isn't the one in use (``LocalStore/ask(serverID:baseURL:)``).
    func whichServer(at base: URL) async throws -> Server {
        try await lookUp(base, within: min(probeTimeout, Self.identifyTimeout))
    }

    /// Search across servers asks each other server which one it is once
    /// for a visit, and keeps the answer for the visit: its searches and
    /// its pictures then go with its sign-in without asking again
    /// (``LocalStore/noteAnswer(serverID:baseURL:)``). Throws when nothing
    /// answers or another server does, and ``ServerTooOldError`` when it
    /// has become too old for this app (kept as it was, as for the server
    /// in use); otherwise keeps its name, version and API level as it gave
    /// them.
    ///
    /// One question is out at a time for a server. A caller that is
    /// cancelled (a keystroke cancels its search) leaves at once and the
    /// question carries on, so the next search waits for the same answer:
    /// typing while a server is slow asks it once, not once a keystroke.
    func askOther(_ serverID: String) async throws {
        guard serverID != store.state.currentID, !store.answered(serverID) else { return }
        // With no sign-in to send there, or a server kept as too old, there is nothing to ask for.
        guard let known = store.state.servers.first(where: { $0.server.id == serverID })?.server,
              store.credentials[serverID] != nil else { throw SignedOutError() }
        if known.tooOld { throw ServerTooOldError(server: known) }
        if let question = questions[serverID] { return try await question.wait() }
        let question = SharedQuestion<Void>()
        questions[serverID] = question
        Task { [weak self] in
            let outcome: Result<Void, any Error>
            do {
                try await self?.ask(serverID, at: known.baseURL)
                outcome = .success(())
            } catch {
                outcome = .failure(error)
            }
            // Gone before anyone waiting hears: a caller after a failure asks anew.
            if self?.questions[serverID] === question { self?.questions[serverID] = nil }
            question.finish(outcome)
        }
        try await question.wait()
    }

    /// The question (the store's, shared with anything else asking that
    /// server now), and what its answer changes for Search.
    private func ask(_ serverID: String, at base: URL) async throws {
        let found = try await store.ask(serverID: serverID, baseURL: base)
        // As it is kept now: the question may have been out a while.
        guard let kept = store.state.servers.first(where: { $0.server.id == serverID })?.server, kept.baseURL == found.baseURL else {
            throw CancellationError()
        }
        if found.tooOld { throw ServerTooOldError(server: found) }
        if found != kept { store.update { $0.updateServer(serverID) { $0.server = found } } }
        store.noteAnswer(serverID: serverID, baseURL: kept.baseURL)
    }

    /// Only an explicitly selected LAN endpoint is trusted for AirPlay.
    /// Discovery and a matching public ID cannot authenticate another origin.
    /// Otherwise keep the original media URL instead of forwarding its token.
    func localAddress() async -> URL? {
        guard let server = current?.server, isLANHost(server.baseURL.host() ?? "") else { return nil }
        return server.baseURL
    }

    /// A server answered GET /api/server in a shape this app can't read: a
    /// newer or older server than it knows. Worded as the Android app words a
    /// reply it doesn't understand.
    static func outdatedMessage(_ shown: String) -> String {
        "\(shown) sent a reply this app doesn't understand. Update the app or the server."
    }

    /// A server error (5xx): usually a server, or the proxy in front of it,
    /// that is starting up or restarting.
    static func serverErrorMessage(_ shown: String, status: Int) -> String {
        "The server at \(shown) didn't answer (error \(status)). If it's starting up, try again in a moment."
    }

    private enum Failure: Equatable {
        /// Nothing answered.
        case unreachable
        /// Something stopped the connection that the person can fix (https, a certificate).
        case explained(APIError)
        /// Something answered, but not as a WatchMyMedia server.
        case reached
        /// A server error: not answering yet.
        case serverError(Int)
        /// JSON in a shape this app doesn't know: a WatchMyMedia server of another version.
        case outdated
    }

    private static func failure(_ error: Error) -> Failure {
        var underlying = error
        while let wrapped = underlying as? ClientError { underlying = wrapped.underlyingError }
        if underlying is TimedOut { return .unreachable }
        if let api = underlying as? APIError, let status = api.status, status >= 500 { return .serverError(status) }
        if let decoding = underlying as? DecodingError {
            // Not JSON at all (a web page): something else answered.
            if case .dataCorrupted = decoding { return .reached }
            return .outdated
        }
        guard let url = underlying as? URLError else { return .reached }
        switch url.code {
        case .appTransportSecurityRequiresSecureConnection, .serverCertificateUntrusted, .serverCertificateHasBadDate,
             .serverCertificateNotYetValid, .serverCertificateHasUnknownRoot:
            return (ServerAPI.translate(url) as? APIError).map(Failure.explained) ?? .unreachable
        default:
            return .unreachable
        }
    }

    /// Makes `server` the one in use, remembering it most recent first; its
    /// sign-in, if one is kept, is in use again.
    func select(_ server: Server) async throws {
        if server.tooOld { throw ServerTooOldError(server: server) }
        store.loadCredential(serverID: server.id, baseURL: server.baseURL)
        let now = now()
        store.update { state in
            var entry = state.servers.first { $0.server.id == server.id } ?? StoredServer(server: server, lastUsedAt: now)
            // Public server IDs identify saved entries, never credential origins.
            entry.server = server
            entry.lastUsedAt = now
            state.servers = [entry] + state.servers.filter { $0.server.id != server.id }
            state.currentID = server.id
        }
    }

    /// Keeps the address, the sign-in and when it was last used; a server
    /// that now answers as another, or is too old, is left as it was. An
    /// answer from the last few seconds (Cast's check) stands in for asking.
    func refreshCurrent() async {
        await refreshCurrent(fresh: false)
    }

    /// `fresh` asks whatever was heard lately: the event stream came back,
    /// perhaps from a server upgraded meanwhile. True when the API level changed.
    @discardableResult
    func refreshCurrent(fresh: Bool) async -> Bool {
        guard let saved = current?.server else { return false }
        let info: Components.Schemas.ServerInfo
        do {
            info = try await reader.info(at: saved.baseURL, maxAge: fresh ? nil : ServerInfoReader.maxAge)
        } catch {
            if !(error is CancellationError), current?.server.id == saved.id { reachability = (saved.id, false) }
            return false
        }
        guard current?.server.id == saved.id else { return false }
        reachability = (saved.id, true)
        let found = Server(
            id: info.id, name: info.name, baseURL: saved.baseURL, version: info.version, apiLevel: Int(info.apiLevel),
            setupRequired: info.setupRequired, turnstile: info.turnstile, passkeys: info.passkeys ?? false
        )
        guard found.id == saved.id, !found.tooOld, found != saved else { return false }
        store.update { $0.updateServer(saved.id) { $0.server = found } }
        return found.apiLevel != saved.apiLevel
    }

    /// Forgets the server and its sign-in, whichever server is in use, and
    /// ends the session on the server when it can be reached (forgetting
    /// works offline either way). First, while that session stands, what a
    /// sign-out does for the server in use: its downloads here report every
    /// copy removed (``LocalStore/runSignOutHooks(serverID:)``). Then the
    /// sign-in goes, and its downloads are deleted from this device.
    ///
    /// The server is asked which server it is first, once for all a
    /// removal sends, whether or not it is the one in use: its answer
    /// stands until the sign-out has gone. When nothing answers at its kept
    /// address, or another server does, nothing is sent there with its
    /// sign-in: no report from its downloads and no sign-out, and nothing
    /// is kept to try again later. It leaves this device at once all the
    /// same, with its downloads; its session stays on the server until it
    /// runs out or is ended from that server's list of devices.
    func forget(serverID: String) async {
        guard let kept = store.state.servers.first(where: { $0.server.id == serverID })?.server else { return }
        let signedIn = store.loadCredential(serverID: serverID) != nil
        let itself = signedIn ? await store.answersAsItself(serverID) : false
        if itself {
            store.noteAnswer(serverID: serverID, baseURL: kept.baseURL)
            await store.runSignOutHooks(serverID: serverID)
        }
        // As it stands now: the hooks may have waited on a server that doesn't answer.
        guard let gone = store.state.servers.first(where: { $0.server.id == serverID }) else { return }
        let credential = store.credentials[serverID]
        store.update { state in
            state.servers.removeAll { $0.server.id == serverID }
            if state.currentID == serverID { state.currentID = nil }
        }
        store.setCredential(nil, serverID: serverID)
        // Signed in or not, a page of it may have been opened from the app.
        if credential == nil { store.signInEnded() }
        questions[serverID] = nil
        guard let credential, itself else { return store.forgetAnswer(serverID) }
        // It answered a moment ago (taking the server in use away forgot every answer): the
        // sign-out is the last thing its answer is kept for.
        store.noteAnswer(serverID: serverID, baseURL: gone.server.baseURL)
        let store = store
        Task {
            await store.signOutQuietly(serverID: serverID, baseURL: gone.server.baseURL, token: credential.token)
            store.forgetAnswer(serverID)
        }
    }
}
