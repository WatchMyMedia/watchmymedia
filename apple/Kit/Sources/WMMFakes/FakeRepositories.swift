import Foundation
import Observation
import WMMModel

/// Delay before fake responses, so loading states show; zero in tests.
@MainActor
public enum FakeLatency {
    public static var duration: Duration = .milliseconds(350)

    static func wait() async {
        if duration > .zero { try? await Task.sleep(for: duration) }
    }
}

public enum FakeServers {
    public static let livingRoom = Server(id: "srv-living", name: "Living room server", baseURL: URL(string: "http://192.168.1.20:27587")!, version: "0.9.3", apiLevel: 6)
    public static let officeMini = Server(id: "srv-office", name: "Office Mac mini", baseURL: URL(string: "http://office-mini.local:27587")!, version: "0.9.1", apiLevel: 3)
    /// Open to the internet, so password sign-in needs a browser check: the phone pairs instead.
    public static let remoteHome = Server(id: "srv-remote", name: "home.watchmy.media", baseURL: URL(string: "https://home.watchmy.media")!, version: "0.9.3", apiLevel: 6, turnstile: true)
    /// Remembered, but older than this app works with.
    public static let oldNAS = Server(id: "srv-nas", name: "Old NAS", baseURL: URL(string: "http://nas.local:27587")!, version: "0.6.0", apiLevel: 0)
    /// With several servers (`-fakesServers`): a second one signed in to,
    /// with a small library of its own (``FakeCabin``). The addresses are
    /// documentation addresses, no real server's.
    public static let cabin = Server(id: "srv-cabin", name: "Cabin server", baseURL: URL(string: "http://192.0.2.31:27587")!, version: "1.4.5", apiLevel: ServerFeatures.Level.redesign)
    /// With several servers: a third one signed in to, which doesn't answer.
    public static let den = Server(id: "srv-den", name: "Den server", baseURL: URL(string: "http://192.0.2.52:27587")!, version: "1.3.2", apiLevel: ServerFeatures.Level.redesign)

    /// What a server that doesn't answer throws, as the real repositories word it.
    static let unreachable = APIError(status: nil, message: "Couldn’t reach the server. Check the connection and try again.")
}

@MainActor
@Observable
public final class FakeServerRepository: ServerRepository {
    public private(set) var discovered: [DiscoveredServer] = []
    public private(set) var saved: [SavedServer]
    public private(set) var current: SavedServer?
    public var localNetworkDenied = false
    /// `-fakesLookedBefore`: someone has looked for servers on this network
    /// from this device. False as on a first launch, when nothing is looked for.
    public var lookedOnNetwork = false
    /// `-fakesNoServersFound`: nothing on this network announces itself.
    public var findsServers = true
    /// How many times the network was browsed (tests).
    public private(set) var browses = 0
    /// `-fakesSlowConnect`: how long an address takes to answer, to be seen
    /// connecting and cancelled.
    public var connectWaits: Duration = .zero
    private struct Credential {
        let user: User
        let baseURL: URL
    }
    private var credentials: [String: Credential] = [:]
    /// Reject auth work started before a selection, sign-out or replacement.
    private(set) var accountRevision = 0

    var currentUser: User? { current.flatMap { user(on: $0.server) } }

    /// The server in use is the one that doesn't answer (``FakeServers/den``):
    /// the app is there to watch its downloads.
    public var reachable: Bool? { current?.server.id == FakeServers.den.id ? false : nil }

    /// - Parameter several: this device is signed in to three servers, as
    ///   Sam on each: Living room server (in use), Cabin server, with a small
    ///   library of its own, and Den server, which doesn't answer.
    public init(signedIn: Bool = true, chosen: Bool = true, admin: Bool = true, liveTV: Bool = false, liveGuide: Bool = false, liveExtras: Bool = false, apiLevel: Int? = nil, several: Bool = false) {
        let account = admin ? User(id: 1, name: "Sam", isAdmin: true) : User(id: 2, name: "Alex", isAdmin: false)
        var livingRoom = FakeServers.livingRoom
        if liveTV { livingRoom.apiLevel = ServerFeatures.Level.liveTV }
        if liveGuide { livingRoom.apiLevel = ServerFeatures.Level.liveGuide }
        if liveGuide && liveExtras { livingRoom.apiLevel = ServerFeatures.Level.livePersonal }
        if let apiLevel { livingRoom.apiLevel = apiLevel }
        saved = [
            SavedServer(server: livingRoom, userName: account.name, signedIn: signedIn, lastUsedAt: .now),
            SavedServer(server: FakeServers.remoteHome, userName: "Sam", signedIn: false, lastUsedAt: .now.addingTimeInterval(-3 * 86_400)),
            SavedServer(server: FakeServers.oldNAS, userName: "Sam", signedIn: false, lastUsedAt: .now.addingTimeInterval(-90 * 86_400)),
        ]
        if several {
            let sam = User(id: 1, name: "Sam", isAdmin: true)
            saved = [
                saved[0],
                SavedServer(server: FakeServers.cabin, userName: sam.name, signedIn: true, lastUsedAt: .now.addingTimeInterval(-86_400)),
                SavedServer(server: FakeServers.den, userName: sam.name, signedIn: true, lastUsedAt: .now.addingTimeInterval(-5 * 86_400)),
            ]
            for server in [FakeServers.cabin, FakeServers.den] { credentials[server.id] = Credential(user: sam, baseURL: server.baseURL) }
        }
        current = chosen ? saved.first : nil
        if signedIn {
            credentials[FakeServers.livingRoom.id] = Credential(user: account, baseURL: FakeServers.livingRoom.baseURL)
        }
    }

    /// `-fakesFirstLaunch`: a device no server was ever used on.
    public func forgetEverything() {
        saved = []
        current = nil
        credentials = [:]
        accountRevision += 1
    }

    /// Whether this device is signed in on `serverID`, for the fakes that answer for a server not in use.
    func signedIn(on serverID: String) -> Bool {
        saved.first { $0.server.id == serverID }.map { user(on: $0.server) != nil } ?? false
    }

    public func rememberLooked() { lookedOnNetwork = true }

    public func startDiscovery() {
        browses += 1
        discovered = !findsServers || localNetworkDenied ? [] : [FakeServers.livingRoom, FakeServers.officeMini].map {
            DiscoveredServer(id: $0.id, name: $0.name, baseURL: $0.baseURL, version: $0.version, apiLevel: $0.apiLevel)
        }
    }

    public func stopDiscovery() {}

    /// How many times an address was asked which server it is (tests).
    public private(set) var probes = 0

    /// Where Living room server is reached with passkeys (`-fakesPasskeys`): a
    /// documentation name, no real server's.
    public static let passkeyAddress = URL(string: "https://media.example.com")!

    /// `-fakesPasskeys`: Living room server at API level 36, reached at
    /// ``passkeyAddress``, where someone has a passkey; `atHTTPS` false
    /// keeps its http address, where none can be. The remembered server
    /// with sign-in protection (``FakeServers/remoteHome``, at https by
    /// name) has passkeys too.
    public func offerPasskeys(atHTTPS: Bool = true) {
        let id = FakeServers.livingRoom.id
        guard var entry = saved.first(where: { $0.server.id == id }) else { return }
        entry.server.apiLevel = ServerFeatures.Level.passkeys
        if atHTTPS {
            entry.server.baseURL = Self.passkeyAddress
            entry.server.passkeys = true
        }
        if let credential = credentials[id] { credentials[id] = Credential(user: credential.user, baseURL: entry.server.baseURL) }
        saved = saved.map { saved in
            if saved.server.id == id { return entry }
            guard saved.server.id == FakeServers.remoteHome.id else { return saved }
            var remote = saved
            remote.server.apiLevel = ServerFeatures.Level.passkeys
            remote.server.passkeys = true
            return remote
        }
        if current?.server.id == id { current = entry }
        accountRevision += 1
    }

    /// Keeps `entry` among the remembered servers, over one with its id, and
    /// signs Sam in there when it says signed in: for a state choosing a
    /// server can't reach, such as one that became too old (tests).
    public func remember(_ entry: SavedServer) {
        saved = saved.filter { $0.server.id != entry.server.id } + [entry]
        credentials[entry.server.id] = entry.signedIn ? Credential(user: User(id: 1, name: entry.userName ?? "Sam", isAdmin: true), baseURL: entry.server.baseURL) : nil
        accountRevision += 1
    }

    /// A name nothing answers at, and a home address nothing answers at, to
    /// type into the fakes: every other address reaches one of their servers.
    public static let silentName = "tv.example.org"
    public static let silentHomeAddress = "192.168.1.99"

    public func probe(_ address: String) async throws -> Server {
        probes += 1
        await FakeLatency.wait()
        if connectWaits > .zero { try await Task.sleep(for: connectWaits) }
        try Task.checkCancellation()
        let a = address.trimmingCharacters(in: .whitespaces)
        if a.isEmpty || a.contains(" ") { throw notAServerAddress }
        if a.contains(Self.silentHomeAddress) {
            if localNetworkDenied { throw APIError(status: nil, message: localNetworkOffMessage) }
            throw ServerUnreachableError(address: a, homeOnly: true)
        }
        // Den server doesn't answer.
        if a.contains(Self.silentName) || FakeServers.den.baseURL.absoluteString.contains(a) {
            throw ServerUnreachableError(address: a, homeOnly: false)
        }
        // As it is kept (its level may be set for this run), else as it is known.
        let known = saved.map(\.server) + [FakeServers.livingRoom, FakeServers.officeMini, FakeServers.remoteHome, FakeServers.oldNAS, FakeServers.cabin]
        return known.first { $0.baseURL.absoluteString.contains(a) } ?? FakeServers.livingRoom
    }

    public func select(_ server: Server) async throws {
        try Task.checkCancellation()
        if server.tooOld { throw ServerTooOldError(server: server) }
        var entry = saved.first { $0.server.id == server.id } ?? SavedServer(server: server, userName: nil, signedIn: false, lastUsedAt: .now)
        entry.server = server
        entry.signedIn = user(on: server) != nil
        entry.userName = user(on: server)?.name ?? entry.userName
        entry.lastUsedAt = .now
        saved = [entry] + saved.filter { $0.server.id != server.id }
        current = entry
        accountRevision += 1
    }

    public func forget(serverID: String) async {
        saved.removeAll { $0.server.id == serverID }
        credentials[serverID] = nil
        if current?.server.id == serverID { current = nil }
        accountRevision += 1
    }

    /// The server in use, when it is at a LAN address already; the fakes find no other.
    public func refreshCurrent() async {}

    public func localAddress() async -> URL? {
        current.flatMap { isLANHost($0.server.baseURL.host() ?? "") ? $0.server.baseURL : nil }
    }

    /// `user` on `server` becomes the account in use, as choosing an account
    /// on an Apple TV profile does (``FakeProfilesRepository``).
    func choose(_ user: User, on server: Server) {
        credentials[server.id] = Credential(user: user, baseURL: server.baseURL)
        var entry = saved.first { $0.server.id == server.id } ?? SavedServer(server: server, userName: nil, signedIn: true, lastUsedAt: .now)
        entry.signedIn = true
        entry.userName = user.name
        entry.lastUsedAt = .now
        saved = [entry] + saved.filter { $0.server.id != server.id }
        current = entry
        accountRevision += 1
    }

    /// The account signed in on `serverID`, for the fakes' profiles.
    func account(on serverID: String) -> User? { saved.first { $0.server.id == serverID }.flatMap { user(on: $0.server) } }

    /// Marks the current server signed in or out, as the real repository does when the auth changes.
    func setSignedIn(_ user: User?) {
        guard var entry = current else { return }
        credentials[entry.server.id] = user.map { Credential(user: $0, baseURL: entry.server.baseURL) }
        entry.signedIn = user != nil
        entry.userName = user?.name ?? entry.userName
        current = entry
        saved = saved.map { $0.server.id == entry.server.id ? entry : $0 }
        accountRevision += 1
    }

    private func user(on server: Server) -> User? {
        guard let credential = credentials[server.id], credential.baseURL == server.baseURL else { return nil }
        return credential.user
    }
}

@MainActor
@Observable
public final class FakeAuthRepository: AuthRepository {
    private let account: User
    /// Bound fakes mirror real auth: changing servers changes the current
    /// user, without removing another server's remembered sign-in.
    public var user: User? {
        if let servers { return servers.currentUser }
        return standaloneUser
    }
    private var standaloneUser: User?
    private var standaloneRevision = 0
    public private(set) var deviceName: String
    /// How long the fake pairing waits before it is approved.
    public var pairingApproval: Duration = .seconds(8)
    private let servers: FakeServerRepository?
    private var sessionList: [DeviceSession]
    @ObservationIgnored private let waitForSignIn: @MainActor () async -> Void
    @ObservationIgnored private let waitForPairingApproval: (@MainActor () async -> Void)?

    /// `client` is this device (``ClientInfo/fakePhone``, ``ClientInfo/fakePad`` or
    /// ``ClientInfo/fakeAppleTV``): its name, and the session marked as this one.
    /// A bound server repository owns the initial and remembered accounts;
    /// `signedIn` supplies the initial user only for standalone auth fakes.
    /// Optional delays let tests hold a reply without changing global latency.
    public init(signedIn: Bool = true, servers: FakeServerRepository? = nil, client: ClientInfo = .fakePhone, admin: Bool = true,
                signInDelay: (@MainActor () async -> Void)? = nil, pairingDelay: (@MainActor () async -> Void)? = nil) {
        account = admin ? User(id: 1, name: "Sam", isAdmin: true) : User(id: 2, name: "Alex", isAdmin: false)
        standaloneUser = signedIn ? account : nil
        self.servers = servers
        waitForSignIn = signInDelay ?? { await FakeLatency.wait() }
        waitForPairingApproval = pairingDelay
        deviceName = client.name
        let day: TimeInterval = 86_400
        let phone = ClientInfo.fakePhone
        let others = client.platform == phone.platform ? [] : [
            DeviceSession(id: "e5f60718293a4b5c", kind: .device, name: phone.name, product: phone.product, platform: phone.platform, version: "1.0.0", lastIP: "192.168.1.44", createdAt: .now.addingTimeInterval(-9 * day), lastSeenAt: .now.addingTimeInterval(-day), current: false, userName: "Sam", model: phone.model),
        ]
        sessionList = [
            DeviceSession(id: "a1b2c3d4e5f60718", kind: .device, name: client.name, product: client.product, platform: client.platform, version: "1.0.0", lastIP: "192.168.1.44", createdAt: .now.addingTimeInterval(-9 * day), lastSeenAt: .now, current: true, userName: "Sam", model: client.model),
        ] + others + [
            DeviceSession(id: "b2c3d4e5f6071829", kind: .device, name: "Living room TV", product: "WatchMyMedia for Android TV", platform: "androidtv", version: "1.0.0", lastIP: "192.168.1.31", createdAt: .now.addingTimeInterval(-20 * day), lastSeenAt: .now.addingTimeInterval(-3600), current: false, userName: "Sam", model: "Google TV Streamer"),
            DeviceSession(id: "c3d4e5f60718293a", kind: .device, name: "Bedroom Apple TV", product: "WatchMyMedia for Apple TV", platform: "tvos", version: "1.0.0", lastIP: "192.168.1.52", createdAt: .now.addingTimeInterval(-30 * day), lastSeenAt: .now.addingTimeInterval(-3 * day), current: false, userName: "Sam", model: "Apple TV 4K"),
            DeviceSession(id: "d4e5f60718293a4b", kind: .browser, name: "Chrome on macOS", lastIP: "100.101.7.2", createdAt: .now.addingTimeInterval(-3 * day), lastSeenAt: .now.addingTimeInterval(-2 * day), current: false, userName: "Sam"),
        ]
    }

    public func setDeviceName(_ name: String) async {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        if !trimmed.isEmpty { deviceName = trimmed }
    }

    public func signIn(name: String, password: String) async throws -> User {
        let context = try accountContext()
        await waitForSignIn()
        try Task.checkCancellation()
        guard password == "password" else { throw APIError(status: 401, message: "Wrong name or password.") }
        let signedIn = User(id: account.id, name: name, isAdmin: account.isAdmin)
        guard keep(signedIn, context: context) else { throw CancellationError() }
        return signedIn
    }

    /// Shows a code for a few seconds, then signs in, so the pairing flow can be seen end to end.
    public func pair() -> AsyncStream<PairingState> {
        let context: AccountContext
        do { context = try accountContext() }
        catch { return AsyncStream { $0.yield(.failed(error.displayMessage)); $0.finish() } }
        return AsyncStream { continuation in
            let task = Task { @MainActor in
                continuation.yield(.starting)
                await FakeLatency.wait()
                guard !Task.isCancelled, contextIsCurrent(context) else { return continuation.finish() }
                let base = context.server?.baseURL ?? FakeServers.livingRoom.baseURL
                let code = PairingCode(code: "K7M4PQ", expiresAt: .now.addingTimeInterval(600), linkURL: base.appendingPathComponent("link").appending(queryItems: [URLQueryItem(name: "code", value: "K7M4PQ")]), pollInterval: .seconds(2))
                continuation.yield(.waiting(code))
                if let waitForPairingApproval { await waitForPairingApproval() }
                else { try? await Task.sleep(for: pairingApproval) }
                // A code given up (another way in, another server) signs nobody in.
                guard !Task.isCancelled, keep(account, context: context) else { return continuation.finish() }
                continuation.yield(.approved(account))
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    public func signOut() async {
        if let servers {
            servers.setSignedIn(nil)
        } else {
            standaloneUser = nil
            standaloneRevision += 1
        }
    }

    private struct AccountContext {
        let server: Server?
        let revision: Int
    }

    private func accountContext() throws -> AccountContext {
        if let servers {
            guard let server = servers.current?.server else { throw APIError(status: nil, message: "Choose a server first.") }
            return AccountContext(server: server, revision: servers.accountRevision)
        }
        return AccountContext(server: nil, revision: standaloneRevision)
    }

    private func contextIsCurrent(_ context: AccountContext) -> Bool {
        if let server = context.server {
            return servers?.accountRevision == context.revision && servers?.current?.server.id == server.id && servers?.current?.server.baseURL == server.baseURL
        }
        return servers == nil && standaloneRevision == context.revision
    }

    private func keep(_ user: User, context: AccountContext) -> Bool {
        guard !Task.isCancelled, contextIsCurrent(context) else { return false }
        if let servers {
            servers.setSignedIn(user)
        } else {
            standaloneUser = user
            standaloneRevision += 1
        }
        return true
    }

    public func sessions(all: Bool) async throws -> [DeviceSession] {
        await FakeLatency.wait()
        return sessionList
    }

    public func revoke(sessionID: String) async throws {
        await FakeLatency.wait()
        sessionList.removeAll { $0.id == sessionID }
    }

    public func lookUpPairing(code: String) async throws -> PendingDevice {
        await FakeLatency.wait()
        let clean = code.uppercased().filter { $0.isLetter || $0.isNumber }
        guard clean.count == 6 else { throw APIError(status: 404, message: "That code is not waiting to be linked.") }
        return PendingDevice(code: clean, name: "Living room TV", product: "WatchMyMedia for Android TV", platform: "androidtv", version: "1.0.0", ip: "192.168.1.44", approved: false, model: "Google TV Streamer", expiresAt: .now.addingTimeInterval(8 * 60))
    }

    public func approvePairing(code: String) async throws -> PendingDevice {
        var device = try await lookUpPairing(code: code)
        device.approved = true
        return device
    }

    /// Server settings' state as the fake server says it; an admin is at home unless set.
    public var access: AdminAccess?

    /// Makes the next Change password fail with this, once.
    public var passwordFailure: (any Error)?

    /// The current password is "password", as for signing in; the account's
    /// other devices are signed out, this one stays.
    public func changePassword(current: String, new: String) async throws {
        await FakeLatency.wait()
        if let failure = passwordFailure {
            passwordFailure = nil
            throw failure
        }
        guard let user else { throw SignedOutError() }
        guard current == "password" else { throw APIError(status: 401, message: "Current password is wrong.") }
        guard (8...256).contains(new.count) else { throw APIError(status: 422, message: "A password has 8 to 256 characters.") }
        sessionList.removeAll { !$0.current && $0.userName == user.name }
    }

    public func adminAccess() async -> AdminAccess? {
        await FakeLatency.wait()
        guard let user else { return nil }
        return access ?? (user.isAdmin ? .home : .member)
    }

    /// Whether the fake server has passkeys on; by default, whether it is
    /// at the passkeys' API level (`-fakesPasskeys`).
    public var passkeysOn: Bool?

    public func accountStatus() async -> AccountStatus? {
        guard let admin = await adminAccess() else { return nil }
        return AccountStatus(admin: admin, passkeysOn: passkeysOn ?? (servers?.current?.server.features.passkeys == true))
    }
}

@MainActor
public final class FakeLibraryRepository: LibraryRepository {
    /// Offline page previews: only the held downloads can be read.
    public var offline = false
    /// Replaces the fake movies' YouTube trailer with these keys, best first:
    /// `-fakesTrailerKeys a,b` tries real videos in YouTube's player on a
    /// simulator, such as one whose owner keeps it on YouTube.
    public var trailerKeys: [String]?
    /// First-run previews, with fictional library errors.
    public var firstRun: FakeFirstRunState?
    /// Home's first screen in another state (``FakeHomeShape``).
    public var homeShape: FakeHomeShape?
    /// The Movies library holds ``FakeData/largeMovies`` (about 1,200), for measuring the grid (`-fakesLargeLibrary`).
    public var largeLibrary = false
    /// Review scores on movie and show pages and lead scores on Home's cards
    /// (``FakeRatings``), as a server with ratings on sends them (`-fakesRatings`).
    public var ratings = false
    /// Arranged rows: from ``rowsAPILevel``, Home comes as its rows in order.
    public var rows: FakeRowsRepository?
    /// Follows, so a show's page says whether Sam follows it (API level 29).
    public var follows: FakeFollowsRepository?
    /// Watchlists, so a title's page says which hold it (API level 33).
    public var watchlists: FakeWatchlistsRepository?
    /// The fake server, whose API level says whether related titles are
    /// offered (``ServerFeatures/related``); without one they are.
    public var servers: FakeServerRepository?
    /// Watched marks set here, by target, so the fake reflects a mark after a refetch.
    public private(set) var marks: [WatchTarget: Bool] = [:]
    /// Requests by show and season, set by ``FakeRequestsRepository``.
    var seasonRequests: [SeasonKey: RequestState] = [:]
    /// Sonarr's monitoring, as Monitor changed it, by episode ID.
    var monitored: [Int: Bool] = [:]
    /// Downloads Search now started, by episode ID.
    var downloads: [Int: QueueDownload] = [:]
    /// Episodes whose file was deleted, by ID.
    var deleted: Set<Int> = []
    /// Movies deleted, by ID: they leave the Movies grid.
    var deletedMovies: Set<Int> = []
    private var listeners: [UUID: AsyncStream<Void>.Continuation] = [:]
    private var typedListeners: [UUID: AsyncStream<LibraryChange>.Continuation] = [:]

    struct SeasonKey: Hashable {
        var showID: Int
        var season: Int
    }

    public init() {}

    /// The server this fake talks to when it isn't the one in use (a title
    /// opened in place from another server); nil for the server in use.
    public var scope: String?

    public var serverScope: String? { scope }

    /// The server this fake answers for: its scope, else the one in use.
    private var answering: String? { scope ?? servers?.current?.server.id }

    /// The server answering is Cabin server, which has its own library (``FakeCabin``).
    private var onCabin: Bool { answering == FakeServers.cabin.id }

    /// A fake like this one for another server signed in to, as the app's
    /// services for that server have (``AppServices/on(_:)``): Cabin
    /// server's library, Den server's silence, or the sample's for Living
    /// room server when it isn't the one in use.
    public func scoped(to serverID: String) -> FakeLibraryRepository {
        let other = FakeLibraryRepository()
        other.scope = serverID
        other.root = self
        other.servers = servers
        other.otherServerDelay = otherServerDelay
        other.denWaits = denWaits
        return other
    }

    /// The fake for the server in use, from one for another server.
    private weak var root: FakeLibraryRepository?

    /// Cabin server's Continue watching is empty until
    /// ``releaseCabinsContinue()`` (`-fakesLateContinue`), so a UI test can
    /// have it arrive above Home's first row when the test chooses, not
    /// after a time that a busy runner overruns.
    public var holdsCabinsContinue = false

    /// Cabin server's Continue watching comes back, and the screens hear that
    /// something changed, as for a mark on another server: Home asks every
    /// server again and Cabin's answer now has it.
    public func releaseCabinsContinue() {
        holdsCabinsContinue = false
        changed(.unknown)
    }

    /// How long Den server takes to fail to answer (`-fakesSlowServer`
    /// makes it longer than a server is given, so screens say they are still asking).
    public var denWaits: Duration = .zero

    public func movies(tmdbID: Int) async throws -> [BrowseItem] {
        await FakeLatency.wait()
        try checkOnline()
        guard features.titlesByTMDB else { return [] }
        return (onCabin ? FakeCabin.movies : FakeData.movies).filter { $0.tmdbID == tmdbID }.map(applied)
    }

    public func shows(tmdbID: Int) async throws -> [BrowseItem] {
        await FakeLatency.wait()
        try checkOnline()
        guard features.titlesByTMDB else { return [] }
        return (onCabin ? FakeCabin.shows : FakeData.shows).filter { $0.tmdbID == tmdbID }.map(applied)
    }

    /// How long Cabin server takes to answer a search from another server,
    /// to see Search say it is still asking (`-fakesSlowServer`).
    public var otherServerDelay: Duration = .zero

    /// A server this device is signed in to that isn't the one in use:
    /// Cabin server answers from its own library, Den server doesn't answer,
    /// and any other (Living room server, or one added on the fakes) answers
    /// from the sample's.
    public func search(_ text: String, serverID: String) async throws -> SearchResults {
        await FakeLatency.wait()
        guard let servers, servers.signedIn(on: serverID) else { throw SignedOutError() }
        let t = text.trimmingCharacters(in: .whitespaces)
        switch serverID {
        case FakeServers.cabin.id:
            if otherServerDelay > .zero { try await Task.sleep(for: otherServerDelay) }
            answered.insert(serverID)
            return FakeCabin.search(t)
        case FakeServers.den.id:
            answered.remove(serverID)
            throw FakeServers.unreachable
        default:
            answered.insert(serverID)
            return Self.sampleSearch(t)
        }
    }

    /// The other servers that answered on this visit to Search, as the real
    /// one keeps which servers said they are the ones remembered.
    private var answered: Set<String> = []

    public func searchVisitEnded() { answered = [] }

    public func askServer(_ serverID: String) async throws {
        await FakeLatency.wait()
        guard let servers, servers.signedIn(on: serverID) else { throw SignedOutError() }
        guard serverID != FakeServers.den.id else { throw FakeServers.unreachable }
        answered.insert(serverID)
    }

    public func answerStands(serverID: String) -> Bool { answered.contains(serverID) }

    public func imageURL(_ path: String?, size: ImageSize, serverID: String) -> URL? { FakeBackdrops.url(path, size: size) }

    /// What the server in use offers: below API level 34 the fakes leave out
    /// what such a server doesn't send (people's IDs, a card's counts, the
    /// library's new totals and ratings).
    private var features: ServerFeatures {
        guard let servers else { return ServerFeatures(apiLevel: ServerFeatures.Level.redesign) }
        return ServerFeatures(apiLevel: servers.saved.first { $0.server.id == answering }?.server.apiLevel ?? servers.current?.server.apiLevel)
    }

    /// Taken off Continue watching here (Remove from Continue watching), by file.
    public private(set) var hiddenFromContinue: Set<WatchTarget> = []

    public func person(id: Int) async throws -> PersonDetail {
        await FakeLatency.wait()
        try checkOnline()
        guard features.people, var person = onCabin ? FakeCabin.person(id: id) : FakePeople.person(id: id) else {
            throw APIError(status: 404, message: "Nobody by that name is in the library.")
        }
        person.movies = person.movies.map { PersonTitle(item: applied($0.item), character: $0.character) }
        person.shows = person.shows.map { PersonTitle(item: applied($0.item), character: $0.character) }
        return person
    }

    public func setHiddenFromContinueWatching(_ kind: WatchKind, id: Int, hidden: Bool) async throws {
        await FakeLatency.wait()
        try checkOnline()
        guard features.hideFromContinueWatching else { throw APIError(status: 404, message: "Not found.") }
        let target: WatchTarget = kind == .movie ? .movie(id: id) : .episode(id: id)
        if hidden { hiddenFromContinue.insert(target) } else { hiddenFromContinue.remove(target) }
        for listener in listeners.values { listener.yield() }
        for listener in typedListeners.values { listener.yield(.watched(kind, ids: [id], watched: nil)) }
        root?.changed(.unknown)
    }

    /// Continue watching without what was taken off it here.
    private func shown(_ items: [ContinueItem]) -> [ContinueItem] {
        items.filter { item in
            let target: WatchTarget? = item.kind == .movie ? item.movieID.map { .movie(id: $0) } : item.episodeID.map { .episode(id: $0) }
            return target.map { !hiddenFromContinue.contains($0) } ?? true
        }
    }

    /// A card as a server below API level 34 sends it.
    private func older(_ item: BrowseItem) -> BrowseItem {
        guard !features.cardFacts else { return item }
        var copy = item
        copy.unwatchedCount = nil
        copy.newEpisodeCount = nil
        copy.seasonCount = nil
        return copy
    }

    public func home() async throws -> HomeData {
        await FakeLatency.wait()
        try await otherServerWaits()
        try checkOnline()
        if onCabin {
            // Cabin's Home comes with its fixed rows, which one card reads by the arranged rows' ids.
            var home = FakeCabin.home()
            home.continueWatching = root?.holdsCabinsContinue == true ? [] : shown(home.continueWatching)
            return home
        }
        if firstRun != nil {
            return HomeData(hero: nil, continueWatching: [], recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [], totals: LibraryTotals(movies: 0, shows: 0, episodes: 0, files: 0, totalSizeBytes: 0), lastScannedAt: nil, movieLibraryID: nil, tvLibraryID: nil)
        }
        if homeShape == .loading { try await Task.sleep(for: .seconds(3600)) }
        var home = FakeData.home()
        if features.nextUp { home.continueWatching = FakeData.withNextUp(home.continueWatching) }
        home.continueWatching = shown(home.continueWatching)
        switch homeShape {
        case .pick:
            home.continueWatching = []
        case .long where !home.continueWatching.isEmpty:
            home.continueWatching[0].title = "The Lighthouse Keepers of the Northern Strait"
            home.continueWatching[0].subtitle = "S01 E07 · What the Water Remembers About Us"
        default:
            break
        }
        home.recentlyAddedShows = home.recentlyAddedShows.map(older)
        if let rows, rows.available {
            // As the server sends it with arranged=true: the rows, and the fixed arrays empty.
            home.rows = rows.screenRows(.home, home: home)
            home.continueWatching = []
            home.recentlyAddedShows = []
            home.recentlyAired = []
            home.recentlyAddedMovies = []
            home.recentlyReleased = []
        }
        if ratings {
            home.recentlyAddedShows = home.recentlyAddedShows.map(FakeRatings.withLead)
            home.recentlyAddedMovies = home.recentlyAddedMovies.map(FakeRatings.withLead)
            home.recentlyReleased = home.recentlyReleased.map(FakeRatings.withLead)
            home.rows = home.rows?.map { row in
                var copy = row
                copy.items = row.items.map(FakeRatings.withLead)
                return copy
            }
        }
        return home
    }

    public func libraries() async throws -> [Library] {
        try await otherServerWaits()
        try checkOnline()
        if let firstRun {
            return switch firstRun {
            case .noLibraries: []
            case .scanning: [Library(id: 1, name: "Movies", type: .movie, scanning: true)]
            case .failed: [Library(id: 1, name: "Movies", type: .movie, lastScanError: "Permission denied.")]
            case .empty: [Library(id: 1, name: "Movies", type: .movie, lastScannedAt: Date(timeIntervalSince1970: 1_800_000_000))]
            }
        }
        return [Library(id: FakeData.movieLibrary, name: "Movies", type: .movie), Library(id: FakeData.tvLibrary, name: "TV Shows", type: .tv)]
    }

    public func items(_ query: ItemQuery) async throws -> ItemPage {
        await FakeLatency.wait()
        try await otherServerWaits()
        try checkOnline()
        let all = onCabin ? (query.libraryID == FakeCabin.movieLibrary ? FakeCabin.movies : FakeCabin.shows)
            : query.libraryID == FakeData.movieLibrary ? (largeLibrary ? FakeData.largeMovies : FakeData.movies) : FakeData.shows
        var list = all.filter { !($0.kind == .movie && deletedMovies.contains($0.id)) }.filter { item in
            switch query.filter {
            case .all: true
            case .continuing: !item.watched && item.kind == .show
            case .ended: item.watched
            case .fourK: item.quality == "4K"
            case .hdr: item.hdr
            case .unwatched: !item.watched
            }
        }
        if let d = query.decade { list = list.filter { ($0.year ?? 0) / 10 * 10 == d } }
        if let t = query.text, !t.isEmpty { list = list.filter { $0.title.localizedCaseInsensitiveContains(t) } }
        var genreCounts = Dictionary(uniqueKeysWithValues: Set(all.flatMap(\.genres)).map { ($0, 0) })
        for item in list {
            for genre in Set(item.genres) { genreCounts[genre, default: 0] += 1 }
        }
        if let g = query.genre { list = list.filter { $0.genres.contains(g) } }
        switch query.sort {
        case .title: list.sort { sortTitle($0.title) < sortTitle($1.title) }
        case .added: break
        case .year, .released, .aired: list.sort { ($0.year ?? 0) > ($1.year ?? 0) }
        case .rating: list.sort { ($0.rating ?? 0) > ($1.rating ?? 0) }
        case .runtime: list.sort { ($0.runtimeMin ?? 0) > ($1.runtimeMin ?? 0) }
        }
        var letters: [LetterOffset] = []
        for (offset, item) in list.enumerated() {
            let first = String(sortTitle(item.title).prefix(1)).uppercased()
            let letter = first.range(of: "^[A-Z]$", options: .regularExpression) == nil ? "#" : first
            if !letters.contains(where: { $0.letter == letter }) {
                letters.append(LetterOffset(letter: letter, offset: offset))
            }
        }
        // Content ratings, as a server at API level 34 counts and filters them.
        let ratings = features.ratingFilter ? Self.ratingOrder.filter { rating in all.contains { ($0.contentRating ?? unratedContentRating) == rating } } : []
        var ratingCounts: [String: Int]? = features.ratingFilter ? Dictionary(uniqueKeysWithValues: ratings.map { ($0, 0) }) : nil
        if ratingCounts != nil {
            for item in list { ratingCounts?[item.contentRating ?? unratedContentRating, default: 0] += 1 }
        }
        if features.ratingFilter, !query.contentRatings.isEmpty {
            list = list.filter { query.contentRatings.contains($0.contentRating ?? unratedContentRating) }
        }
        return ItemPage(
            items: Array(list.dropFirst(query.offset).prefix(query.limit)).map { older(applied($0)) }, total: list.count, offset: query.offset,
            genres: Array(Set(all.flatMap(\.genres))).sorted(),
            decades: Array(Set(all.compactMap { $0.year.map { $0 / 10 * 10 } })).sorted(by: >),
            summary: summary(libraryID: query.libraryID),
            letters: query.sort == .title ? letters : nil,
            genreCounts: genreCounts,
            contentRatings: ratings,
            contentRatingCounts: ratingCounts
        )
    }

    /// The US systems' order, as the server ranks them, unrated last.
    private static let ratingOrder = ["G", "PG", "PG-13", "R", "NC-17", "TV-Y", "TV-Y7", "TV-G", "TV-PG", "TV-14", "TV-MA", unratedContentRating]

    /// The library's counts, with the large library's in the Movies' when it holds them.
    private func summary(libraryID: Int) -> LibrarySummary {
        if onCabin { return FakeCabin.summary(libraryID: libraryID) }
        var summary = FakeData.summary(libraryID: libraryID)
        if largeLibrary, libraryID == FakeData.movieLibrary { summary.items = FakeData.largeMovies.count }
        if features.libraryTotals {
            let all = libraryID == FakeData.movieLibrary ? FakeData.movies : FakeData.shows
            summary.unwatched = all.filter { !applied($0).watched }.count
            summary.inProgress = all.filter { ($0.progress ?? 0) > 0 && !$0.watched }.count
            summary.newEpisodes = libraryID == FakeData.movieLibrary ? nil : all.filter { ($0.newEpisodeCount ?? 0) > 0 }.count
            summary.addedThisMonth = 3
        }
        return summary
    }

    public func show(id: Int) async throws -> ShowDetail {
        await FakeLatency.wait()
        try await otherServerWaits()
        try checkOnline()
        if onCabin {
            guard FakeCabin.holds(showID: id) else { throw APIError(status: 404, message: "Not found.") }
            return FakeCabin.show(id: id)
        }
        var show = FakeData.show(id: id)
        show.seasons = show.seasons.map { s in
            var copy = s
            copy.request = seasonRequests[SeasonKey(showID: id, season: s.number)]
            // What is watched follows the marks, as the server counts it.
            copy.watchedCount = FakeData.season(showID: id, number: s.number).episodes
                .map { applied($0, showID: id, number: s.number, request: copy.request) }
                .filter { $0.hasFile && $0.watched }.count
            return copy
        }
        if !features.people { show.cast = show.cast.map { Person(name: $0.name, role: $0.role, profilePath: $0.profilePath) } }
        show.tmdbRating = FakeRatings.tmdb(show.rating)
        if ratings { show.ratings = FakeRatings.show(id: id) }
        if let follows, follows.available { show.following = follows.following(showID: id) }
        if let watchlists, watchlists.available, let key = show.watchlistTitle?.key { show.watchlists = watchlists.holding(key) }
        return show
    }

    public func season(showID: Int, number: Int) async throws -> SeasonDetail {
        await FakeLatency.wait()
        try await otherServerWaits()
        try checkOnline()
        if onCabin {
            guard FakeCabin.holds(showID: showID) else { throw APIError(status: 404, message: "Not found.") }
            var season = FakeCabin.season(showID: showID, number: number)
            season.episodes = season.episodes.map { applied($0, showID: showID, number: number, request: nil) }
            return season
        }
        var season = FakeData.season(showID: showID, number: number)
        let request = seasonRequests[SeasonKey(showID: showID, season: number)]
        season.season.request = request
        season.episodes = season.episodes.map { applied($0, showID: showID, number: number, request: request) }
        return season
    }

    /// An episode with what was deleted, monitored, downloaded and marked here.
    private func applied(_ e: EpisodeDetail, showID: Int, number: Int, request: RequestState?) -> EpisodeDetail {
        var copy = e
        if deleted.contains(e.id) {
            copy.hasFile = false
            copy.versions = []
            copy.monitored = false
        }
        if !copy.hasFile {
            copy.request = request
            if let m = monitored[e.id] { copy.monitored = m }
            if let d = downloads[e.id] { copy.download = d }
        }
        guard let mark = marks[.episode(id: e.id)] ?? marks[.season(showID: showID, number: number)] ?? marks[.show(id: showID)] else { return copy }
        if copy.hasFile { copy.watch = mark ? WatchProgress(positionMs: 0, durationMs: (e.runtimeMin ?? 50) * 60_000, completed: true) : nil }
        return copy
    }

    public func movie(id: Int) async throws -> MovieDetail {
        await FakeLatency.wait()
        try await otherServerWaits()
        try checkOnline()
        if onCabin {
            guard FakeCabin.holds(movieID: id) else { throw APIError(status: 404, message: "Not found.") }
            var movie = FakeCabin.movie(id: id)
            if let mark = marks[.movie(id: id)] {
                movie.watch = mark ? WatchProgress(positionMs: 0, durationMs: (movie.runtimeMin ?? 100) * 60_000, completed: true) : nil
            }
            return movie
        }
        var movie = FakeData.movie(id: id)
        if let trailerKeys, movie.trailers.contains(where: { $0.youTube != nil }) {
            movie.trailers = movie.trailers.filter { $0.youTube == nil } + trailerKeys.enumerated().compactMap { i, key in
                YouTubeTrailer(name: "Trailer \(i + 1)", key: key).map { MovieTrailer(name: $0.name, source: .youTube($0)) }
            }
        }
        if let mark = marks[.movie(id: id)] {
            movie.watch = mark ? WatchProgress(positionMs: 0, durationMs: (movie.runtimeMin ?? 100) * 60_000, completed: true) : nil
        }
        movie.tmdbRating = FakeRatings.tmdb(movie.rating)
        if ratings { movie.ratings = FakeRatings.movie(id: id) }
        if let watchlists, watchlists.available, let key = movie.watchlistTitle?.key { movie.watchlists = watchlists.holding(key) }
        if !features.people {
            movie.cast = movie.cast.map { Person(name: $0.name, role: $0.role, profilePath: $0.profilePath) }
            movie.crew = []
        }
        if !features.cardFacts { movie.trailers = movie.trailers.map { MovieTrailer(name: $0.name, source: $0.source, durationMs: $0.durationMs) } }
        return movie
    }

    public var offersRelated: Bool {
        guard let servers else { return true }
        if onCabin { return false }
        return ServerFeatures(apiLevel: servers.current?.server.apiLevel).related && servers.currentUser != nil
    }

    /// ``FakeRelated``'s rows, with the marks made here on their cards.
    public func relatedRows(_ title: RelatedTitle) async throws -> [ScreenRow] {
        await FakeLatency.wait()
        try checkOnline()
        guard offersRelated else { return [] }
        return FakeRelated.rows(for: title).map { row in
            var marked = row
            marked.items = row.items.map(applied)
            return marked
        }
    }

    /// A title as the marks made here leave it.
    private func applied(_ item: BrowseItem) -> BrowseItem {
        let target: WatchTarget = item.kind == .movie ? .movie(id: item.id) : .show(id: item.id)
        guard let mark = marks[target] else { return item }
        var copy = item
        copy.watched = mark
        copy.progress = nil
        return copy
    }

    public func search(_ text: String) async throws -> SearchResults {
        await FakeLatency.wait()
        try checkOnline()
        let t = text.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return SearchResults() }
        return onCabin ? FakeCabin.search(t) : Self.sampleSearch(t)
    }

    /// The sample library's matches, Living room server's.
    private static func sampleSearch(_ t: String) -> SearchResults {
        SearchResults(
            movies: FakeData.movies.filter { $0.title.localizedCaseInsensitiveContains(t) },
            shows: FakeData.shows.filter { $0.title.localizedCaseInsensitiveContains(t) },
            episodes: FakeData.recentlyAired().filter { $0.title.localizedCaseInsensitiveContains(t) || $0.showTitle.localizedCaseInsensitiveContains(t) }
        )
    }

    public func setWatched(_ kind: WatchKind, id: Int, watched: Bool) async throws {
        try checkOnline()
        try await record(kind == .movie ? .movie(id: id) : .episode(id: id), watched)
    }

    public func setSeasonWatched(showID: Int, season: Int, watched: Bool) async throws {
        try await record(.season(showID: showID, number: season), watched)
    }

    public func setShowWatched(showID: Int, watched: Bool) async throws {
        try await record(.show(id: showID), watched)
    }

    public func playRequest(fileID: Int) async throws -> PlayRequest {
        await FakeLatency.wait()
        return onCabin ? FakeCabin.playRequest(fileID: fileID) : FakeData.playRequest(fileID: fileID)
    }

    public func filePage(fileID: Int) async throws -> FilePage? {
        await FakeLatency.wait()
        if onCabin { return FakeCabin.filePage(fileID: fileID) }
        if let m = FakeData.movies.first(where: { fileID == 9400 + $0.id || fileID == 9500 + $0.id }) { return .movie(id: m.id) }
        if let found = FakeData.playbackEpisode(fileID: fileID) {
            return .episode(showID: found.show.id, season: found.episode.season, episode: found.episode.id)
        }
        return nil
    }

    private func checkOnline() throws {
        // Offline, or the server in use is the one that doesn't answer.
        if scope == nil, offline || servers?.reachable == false { throw FakeServers.unreachable }
        if let scope, scope == FakeServers.den.id || servers?.signedIn(on: scope) == false { throw FakeServers.unreachable }
    }

    /// Den server, asked for anything, fails after ``denWaits``; Cabin server
    /// takes ``otherServerDelay``, as for a search.
    private func otherServerWaits() async throws {
        if scope == FakeServers.den.id, denWaits > .zero { try await Task.sleep(for: denWaits) }
        if scope == FakeServers.cabin.id, otherServerDelay > .zero { try await Task.sleep(for: otherServerDelay) }
    }

    /// The fake library's only pictures are its backdrops (``FakeBackdrops``);
    /// posters have no path, so they show their placeholders.
    public func imageURL(_ path: String?, size: ImageSize) -> URL? { FakeBackdrops.url(path, size: size) }

    public func changes() -> AsyncStream<Void> {
        AsyncStream { continuation in
            let id = UUID()
            listeners[id] = continuation
            continuation.onTermination = { [weak self] _ in Task { @MainActor in self?.listeners[id] = nil } }
        }
    }

    public func libraryChanges() -> AsyncStream<LibraryChange> {
        AsyncStream { continuation in
            let id = UUID()
            typedListeners[id] = continuation
            continuation.onTermination = { [weak self] _ in Task { @MainActor in self?.typedListeners[id] = nil } }
        }
    }

    private func record(_ target: WatchTarget, _ watched: Bool) async throws {
        await FakeLatency.wait()
        // A season or show mark covers every episode under it, as on the
        // server (a fake episode's ID is show × 1000 + season × 10 + number).
        switch target {
        case .season(let showID, let number):
            marks = marks.filter { key, _ in
                if case .episode(let id) = key { return !(id / 1000 == showID && id % 1000 / 10 == number) }
                return true
            }
        case .show(let showID):
            marks = marks.filter { key, _ in
                switch key {
                case .episode(let id): id / 1000 != showID
                case .season(let show, _): show != showID
                default: true
                }
            }
        default: break
        }
        marks[target] = watched
        switch target {
        case .movie(let id): changed(.watched(.movie, ids: [id], watched: watched))
        case .episode(let id): changed(.watched(.episode, ids: [id], watched: watched))
        case .season(let showID, let number): changed(.markedShow(id: showID, season: number, watched: watched))
        case .show(let id): changed(.markedShow(id: id, season: nil, watched: watched))
        case .onServer: changed(.unknown)
        }
        // A mark on another server: the server in use's screens hear only that something changed, as with the real ones.
        root?.changed(.unknown)
    }

    /// Several marks at once, as a bulk mark makes them: the screens hear once, after all of them.
    func markAll(_ targets: [WatchTarget], watched: Bool?) {
        for target in targets { marks[target] = watched }
    }

    /// The marks these targets have, for an Undo.
    func marks(for targets: [WatchTarget]) -> [WatchTarget: Bool?] {
        Dictionary(uniqueKeysWithValues: targets.map { ($0, marks[$0]) })
    }

    /// Puts marks back as they were.
    func restore(_ before: [WatchTarget: Bool?]) {
        for (target, mark) in before { marks[target] = mark }
    }

    /// Takes titles off Continue watching, or puts them back.
    func hideAll(_ targets: [WatchTarget], hidden: Bool) {
        for target in targets {
            if hidden { hiddenFromContinue.insert(target) } else { hiddenFromContinue.remove(target) }
        }
    }

    /// Whether an episode or movie is watched now, marks included.
    func isWatched(_ target: WatchTarget, base: Bool) -> Bool {
        if let mark = marks[target] { return mark }
        if case .episode(let id) = target {
            let showID = id / 1000, number = id % 1000 / 10
            if let mark = marks[.season(showID: showID, number: number)] ?? marks[.show(id: showID)] { return mark }
        }
        return base
    }

    /// Tells the screens following ``changes()`` and ``libraryChanges()`` what changed, as the real repository does.
    public func changed(_ change: LibraryChange = .unknown) {
        for listener in listeners.values { listener.yield() }
        for listener in typedListeners.values { listener.yield(change) }
    }

    private func sortTitle(_ title: String) -> String {
        title.hasPrefix("The ") ? String(title.dropFirst(4)) : title
    }
}

@MainActor
@Observable
public final class FakePreferencesRepository: PreferencesRepository {
    public private(set) var playback = PlaybackPreferences()
    /// Automatic, as on a device that never picked one.
    public private(set) var quality: StreamQuality = .auto
    /// Saves refused as a server would (`-fakesSaveFails`, ``FakeSaveRefusal``).
    public var refusal: FakeSaveRefusal?
    /// How long a refused save takes, so the row says Saving first; none while ``FakeLatency`` is zero.
    public var refusalDelay: Duration = .milliseconds(600)

    public init() {}

    public func refresh() async throws { await FakeLatency.wait() }

    public func setSkip(_ kind: SegmentKind, mode: SkipMode) async throws {
        try await refuse(kind.rawValue)
        playback.skip[kind] = mode
    }

    public func setAutoplayNext(_ enabled: Bool) async throws {
        try await refuse("autoplay")
        playback.autoplayNext = enabled
    }

    private func refuse(_ part: String, in group: String? = nil) async throws {
        guard let refusal, refusal.refuses(part, in: group) else { return }
        if FakeLatency.duration > .zero { try? await Task.sleep(for: refusalDelay) }
        throw refusal.error
    }

    /// The server's rule: someone who saves their
    /// first audio language and never chose how subtitles start gets
    /// subtitles for foreign audio.
    public func setLanguages(_ change: LanguageChange) async throws {
        let part = change.audioLanguages != nil ? "audioLanguages"
            : change.subtitleLanguages != nil ? "subtitleLanguages"
            : change.choice != nil ? "subtitleChoice"
            : change.dialogueBoost != nil ? "dialogueBoost"
            : change.reduceLoudSounds != nil ? "reduceLoudSounds"
            : change.subtitleSize != nil ? "subtitleSize" : "automaticDownload"
        try await refuse(part, in: "languages")
        // A sound setting or the size takes a moment, as a server's save does, so the row says so.
        if change.needsDialogueAndSubtitles { await FakeLatency.wait() }
        change.apply(to: &playback)
        if change.choice != nil { choseSubtitles = true }
        if change.audioLanguages?.isEmpty == false, !choseSubtitles {
            playback.subtitles.choice = .foreign
            choseSubtitles = true
        }
    }

    private var choseSubtitles = false

    /// Someone who saved `audio` as their first audio languages: the server
    /// then starts subtitles for foreign audio (`-fakesAudioLanguages es,en`).
    public func seedLanguages(_ audio: [String]) {
        playback.audio.languages = audio
        playback.subtitles.choice = .foreign
        choseSubtitles = true
    }

    public func setQuality(_ quality: StreamQuality) {
        self.quality = quality
    }

    private var missingShown: Set<Int> = []

    public func showsMissing(showID: Int) -> Bool { missingShown.contains(showID) }

    public func setShowsMissing(_ on: Bool, showID: Int) {
        if on { missingShown.insert(showID) } else { missingShown.remove(showID) }
    }
}

/// The fake library's pictures, all drawn in code: its backdrops, the fake
/// player's seek-thumbnail sheets and the fake listings' pictures and logos.
public struct FakeImageLoader: ImageLoader {
    public init() {}

    public func data(for url: URL) async throws -> Data {
        guard let data = FakeSeekSheets.sheet(url) ?? FakeLiveArt.image(url) ?? FakeBackdrops.image(url) else { throw URLError(.fileDoesNotExist) }
        return data
    }
}
