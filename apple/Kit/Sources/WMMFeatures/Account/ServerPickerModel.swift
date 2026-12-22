import Foundation
import Observation
import WMMModel

/// Connecting to a server: its address typed, or picked among those found on
/// this network and those used before. Every way probes the address first
/// (GET /api/server), refuses a server that is too old, then selects it.
///
/// Nothing is looked for on the network until the person asks
/// (``lookOnNetwork()``): the first browse makes the system ask for local network
/// access, which means nothing to someone whose server is in another home.
/// Once they have looked on this device, the screen looks by itself as it opens.
@MainActor
@Observable
public final class ServerPickerModel {
    /// One server in a list. `address` is what connecting probes.
    public struct Row: Identifiable, Hashable, Sendable {
        public enum Kind: Hashable, Sendable { case found, remembered }

        /// The server's ID.
        public var id: String
        public var kind: Kind
        public var name: String
        public var address: String
        /// "Signed in as Sam", "Sam · last used 3 days ago", "Not signed in" or "Too old for this app".
        public var detail: String
        public var tooOld: Bool
        /// This device is signed in there, so choosing it needs no password.
        public var signedIn: Bool = false
        /// Who signed in there from this device, signed in still or not; nil when nobody has.
        public var userName: String? = nil
    }

    /// What On this network shows.
    public enum Look: Hashable, Sendable {
        case looking, found
        /// Nothing has turned up. Looking goes on: a server that does still appears.
        case none
        /// The person said no to local network access.
        case off
    }

    /// What the connecting spinner sits on: a row's ID, or ``addressKey``.
    public nonisolated static let addressKey = "address"
    /// How long to look before saying there is nothing here.
    public static let lookTime: Duration = .seconds(8)

    private let servers: any ServerRepository
    private let now: () -> Date
    private let sleep: @MainActor (Duration) async throws -> Void
    private let selectionAllowed: () -> Bool
    private let leftOut: () -> Set<String>
    private let refusal: (Server) -> (any Error)?

    /// The address typed. It stays after a failure, to be put right.
    public var address = "" {
        didSet {
            guard address != oldValue, addressFailure != nil else { return }
            failure = nil
        }
    }

    /// The last failure to connect, until something is typed or tried again.
    public private(set) var failure: ConnectFailure?

    /// The row (or ``addressKey``) being connected to.
    public private(set) var connecting: String?
    /// The network is being browsed.
    public private(set) var discovering = false
    /// Looked for ``lookTime`` with nothing found.
    private var lookedLong = false
    private var screens: Set<UUID> = []
    @ObservationIgnored private var lookTimer: Task<Void, Never>?
    @ObservationIgnored private var attempt: Task<Void, any Error>?
    /// The server the attempt under way is bringing into use. The screens hear
    /// of it before connecting has returned, and it is no one else's doing.
    @ObservationIgnored private(set) var selecting: Server?

    /// - Parameters:
    ///   - leftOut: servers not to list: Add a server leaves out those added already.
    ///   - refusal: why the server an address reached isn't chosen,
    ///     when it answers; Add a server refuses one that is added already.
    public init(servers: any ServerRepository, now: @escaping () -> Date = { .now },
                sleep: @escaping @MainActor (Duration) async throws -> Void = { try await Task.sleep(for: $0) },
                selectionAllowed: @escaping () -> Bool = { true },
                leftOut: @escaping () -> Set<String> = { [] },
                refusal: @escaping (Server) -> (any Error)? = { _ in nil }) {
        self.servers = servers
        self.now = now
        self.sleep = sleep
        self.selectionAllowed = selectionAllowed
        self.leftOut = leftOut
        self.refusal = refusal
    }

    // MARK: Lists

    /// Servers announcing themselves on this network, with their sign-in.
    public var found: [Row] {
        let saved = Dictionary(servers.saved.map { ($0.server.id, $0) }, uniquingKeysWith: { a, _ in a })
        let leftOut = leftOut()
        return servers.discovered.filter { !leftOut.contains($0.id) }.map { d in
            let tooOld = !ServerFeatures(apiLevel: d.apiLevel).supported
            return Row(
                id: d.id, kind: .found, name: d.name, address: d.baseURL.absoluteString,
                detail: tooOld ? ServersWords.tooOld : ConnectWords.foundLine(saved[d.id]),
                tooOld: tooOld, signedIn: saved[d.id]?.signedIn == true, userName: saved[d.id]?.userName
            )
        }
    }

    /// Servers used before that are not on this network now, most recent
    /// first. One too old for this app says so, as a found one does.
    public var remembered: [Row] {
        let elsewhere = Set(servers.discovered.map(\.id)).union(leftOut())
        return servers.saved.filter { !elsewhere.contains($0.server.id) }.map { s in
            Row(
                id: s.server.id, kind: .remembered, name: s.server.name, address: s.server.baseURL.absoluteString,
                detail: s.server.tooOld ? ServersWords.tooOld : ConnectWords.usedBeforeLine(s, now: now()),
                tooOld: s.server.tooOld, signedIn: s.signedIn, userName: s.userName
            )
        }
    }

    /// Forgets a server used before and its sign-in.
    public func forget(_ row: Row) async {
        await servers.forget(serverID: row.id)
    }

    // MARK: Looking on this network

    /// The person said no to local network access, so looking finds nothing.
    public var localNetworkDenied: Bool { servers.localNetworkDenied }

    /// Where looking has got to, once the person has asked to look.
    public var look: Look {
        if !found.isEmpty { return .found }
        if localNetworkDenied { return .off }
        return lookedLong ? .none : .looking
    }

    /// The screen is up, or the app is back in front: looks quietly if this
    /// device has looked before, and otherwise does nothing, so nothing is
    /// asked. A retained picker can briefly have two views mounted during a
    /// resize, hence `screen`: one disappearing must not stop the other.
    public func appeared(screen: UUID) {
        screens.insert(screen)
        if servers.lookedOnNetwork { browse() }
    }

    /// The screen has gone, or the app went to the background.
    public func disappeared(screen: UUID) {
        screens.remove(screen)
        if screens.isEmpty { stopDiscovery() }
    }

    /// Look on this network: the first time, the system asks for local
    /// network access. From then on this device looks as the screen opens.
    public func lookOnNetwork() {
        servers.rememberLooked()
        browse()
        waitForServers()
    }

    /// Look again, from the start.
    public func lookAgain() {
        stopDiscovery()
        lookOnNetwork()
    }

    /// Gives servers ``lookTime`` to turn up before saying there are none.
    /// Again once the app is back in front: the system's question about the
    /// local network covers it, and nothing is found until that is answered.
    public func waitForServers() {
        lookedLong = false
        lookTimer?.cancel()
        lookTimer = Task { [weak self, sleep] in
            guard (try? await sleep(Self.lookTime)) != nil, !Task.isCancelled else { return }
            self?.lookedLong = true
        }
    }

    /// Stops looking: the screen or the task it belongs to is over.
    public func stopDiscovery() {
        lookTimer?.cancel()
        guard discovering else { return }
        discovering = false
        servers.stopDiscovery()
    }

    private func browse() {
        guard !discovering else { return }
        discovering = true
        servers.startDiscovery()
    }

    // MARK: Connecting

    /// The failure to say under the address: the typed address's, or that of
    /// a server in neither list, as when signing in to one again fails.
    public var addressFailure: ConnectFailure? {
        guard let failure, !(found + remembered).contains(where: { $0.id == failure.key }) else { return nil }
        return failure
    }

    /// The failure to say with a server that was picked.
    public func failure(of row: Row) -> ConnectFailure? {
        failure?.key == row.id ? failure : nil
    }

    /// The typed address is plain http to a name, which the system refuses.
    public var showsHTTPSNudge: Bool { needsHTTPSNudge(address) }

    /// The typed address is being tried.
    public var connectingToAddress: Bool { connecting == Self.addressKey }

    /// Connects to a listed server; true once it is the one in use.
    @discardableResult
    public func choose(_ row: Row) async -> Bool {
        await connect(to: row.address, key: row.id, label: row.name)
    }

    /// Connects to the typed address; true once it is the one in use.
    @discardableResult
    public func connectToAddress() async -> Bool {
        guard connecting == nil else { return false }
        let typed = address.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !typed.isEmpty else {
            failure = ConnectFailure(key: Self.addressKey, label: "", kind: .nothingTyped)
            return false
        }
        return await connect(to: typed, key: Self.addressKey, label: typed)
    }

    /// Connects to the address of a link the person said yes to, as if it had
    /// been typed: it is in the field, and stays there with the failure when
    /// it fails. It takes the place of an address being tried. `reached`
    /// hears which server it is before that comes into use, so that its
    /// sign-in can open with the link's name filled in.
    @discardableResult
    public func connect(to link: ConnectLink, reached: @escaping (Server) -> Void = { _ in }) async -> Bool {
        await stopConnecting()
        address = link.address
        return await connect(to: link.address, key: Self.addressKey, label: link.address, reached: reached)
    }

    /// Cancel, while connecting: what was typed stays, and nothing is said.
    public func cancelConnecting() { attempt?.cancel() }

    /// Cancels what is being tried, and returns once that has ended.
    func stopConnecting() async {
        while let attempt {
            attempt.cancel()
            _ = await attempt.result
            // Whoever started it hears of it next, and clears it.
            await Task.yield()
        }
    }

    public func dismissFailure() { failure = nil }

    private func connect(to address: String, key: String, label: String, reached: @escaping (Server) -> Void = { _ in }) async -> Bool {
        guard connecting == nil else { return false }
        connecting = key
        selecting = nil
        failure = nil
        let attempt = Task { try await reach(address, reached: reached) }
        self.attempt = attempt
        defer {
            connecting = nil
            self.attempt = nil
        }
        do {
            try await withTaskCancellationHandler { try await attempt.value } onCancel: { attempt.cancel() }
            if key == Self.addressKey { self.address = "" }
            return true
        } catch {
            // Given up on: whatever it was failing with doesn't matter any more.
            if !(error is CancellationError), !attempt.isCancelled { failure = ConnectFailure(key: key, label: label, error: error) }
            return false
        }
    }

    private func reach(_ address: String, reached: (Server) -> Void) async throws {
        let server = try await servers.probe(address)
        if server.tooOld { throw ServerTooOldError(server: server) }
        try Task.checkCancellation()
        if let refused = refusal(server) { throw refused }
        // A Settings switch belongs to the account that opened it. A
        // sign-out or account change during the probe must not select
        // its result over the new context.
        guard selectionAllowed() else { throw CancellationError() }
        selecting = server
        reached(server)
        try await servers.select(server)
    }
}

/// Add a server with as many registered as this device keeps. The ways to
/// it are off by then; a link still leads here.
public struct ServerListFull: Error, Hashable, Sendable {
    /// "iPhone", "iPad" or "Apple TV".
    public var device: String
}

/// The address reached a server this device is registered with already:
/// Add a server doesn't add it again.
public struct ServerAlreadyAdded: Error, Hashable, Sendable {
    public var name: String

    public var title: String { "\(name) is already added" }
    public static let body = "Choose it in Servers to switch to it."
}
