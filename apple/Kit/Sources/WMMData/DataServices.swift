import Foundation
import WMMModel
#if canImport(UIKit)
import UIKit
#endif

/// Timings the data layer waits on; tests shorten them.
struct DataTuning: Sendable {
    /// How long one address being looked up may take altogether.
    var probeTimeout: Duration = .seconds(10)
    /// How long a looked-up address may take to connect (and between bytes).
    var probeConnectTimeout: TimeInterval = 4
    /// How long the player looks for the server's address on this network when AirPlay starts.
    var localAddressTimeout: Duration = .seconds(10)
    /// The shortest wait between pairing polls, whatever the server asks.
    var minimumPoll: Duration = .milliseconds(250)
    /// The wait before reconnecting the event stream, by attempt.
    var eventBackoff: @Sendable (Int) -> Duration = ServerEvents.defaultBackoff
    /// How long the event stream stays open after its last listener leaves.
    var eventLinger: Duration = .seconds(5)
    /// How the event stream waits out its backoff and linger.
    var eventSleep: @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }
    var now: @Sendable () -> Date = { .now }
}

/// The real data layer, made once by the app (android/core/data/.../DataServices.kt):
///
/// ```swift
/// let data = DataServices.live()
/// let services = data.makeAppServices(playback: playbackFactory)
/// ```
///
/// It reads the saved servers and sign-ins at once, so `servers.current` and
/// `auth.user` are right from the first frame. Every repository talks to the
/// server in use; a 401 from it clears the sign-in, so `user` turns nil and
/// calls throw ``SignedOutError``.
@MainActor
public final class DataServices {
    public let servers: any ServerRepository
    public let auth: any AuthRepository
    public let library: any LibraryRepository
    public let requests: any RequestsRepository
    public let liveTV: any LiveTVRepository
    public let preferences: any PreferencesRepository
    public let images: any ImageLoader
    /// The offline routes, as the account that made each download (WMMDownloads).
    public let offline: any OfflineGateway
    public let casting: any CastGateway
    public let rows: any RowsRepository
    /// Following shows and their new episodes.
    public let follows: any FollowsRepository
    public let watchlists: any WatchlistsRepository
    /// The AI features (API level 44).
    public let ai: any AIRepository
    /// Several titles at once (API level 52).
    public let bulk: any BulkRepository
    /// The accounts kept for an Apple TV's profiles; nil without profiles (iPhone and iPad).
    public let profiles: (any ProfilesRepository)?

    let store: LocalStore
    let serverRepository: RealServerRepository
    let authRepository: RealAuthRepository
    let libraryRepository: RealLibraryRepository
    let requestsRepository: RealRequestsRepository
    let preferencesRepository: RealPreferencesRepository
    let events: ServerEvents
    let serverInfo: ServerInfoReader
    /// Follows the device's network path for as long as these services live.
    private var networkWatch: Task<Void, Never>?

    /// - Parameters:
    ///   - client: how this device describes itself; the ID is replaced by the
    ///     stored one, and the name is the first device name.
    ///   - session: API calls and the event stream's requests.
    ///   - modelSession: the API calls that wait on an AI model, which need a
    ///     longer time limit (``ModelCalls``); nil sends them on `session`.
    ///   - apiCache: `session`'s HTTP cache, emptied whenever the sign-in in
    ///     use changes (another server or account, or signed out), so one
    ///     account's replies are never on disk under another.
    ///   - network: the device's path, which the event stream follows; a
    ///     change of it forgets which other servers answered as themselves.
    init(
        storage: any LocalStorage,
        client: ClientInfo,
        userAgent: String,
        session: URLSession,
        modelSession: URLSession? = nil,
        probeSession: URLSession? = nil,
        eventSession: URLSession? = nil,
        imageSession: URLSession? = nil,
        discovery: any ServerDiscovery = NoDiscovery(),
        apiCache: URLCache? = nil,
        network: (any NetworkPath)? = nil,
        tuning: DataTuning = DataTuning()
    ) {
        let store = LocalStore(storage: storage, session: session, modelSession: modelSession, userAgent: userAgent, client: client)
        self.store = store
        events = ServerEvents(store: store, session: eventSession ?? session, backoff: tuning.eventBackoff, linger: tuning.eventLinger,
                              now: tuning.now, network: network, sleep: tuning.eventSleep)
        let probeSession = probeSession ?? Self.probeSession(connectTimeout: tuning.probeConnectTimeout, total: tuning.probeTimeout)
        serverInfo = ServerInfoReader(store: store, session: probeSession, timeout: tuning.probeTimeout, now: tuning.now)
        serverRepository = RealServerRepository(
            store: store, discovery: discovery, probeSession: probeSession,
            probeTimeout: tuning.probeTimeout, localAddressTimeout: tuning.localAddressTimeout, now: tuning.now, reader: serverInfo
        )
        authRepository = RealAuthRepository(store: store, minimumPoll: tuning.minimumPoll, now: tuning.now)
        libraryRepository = RealLibraryRepository(store: store, events: events, askOther: { [serverRepository] in try await serverRepository.askOther($0) })
        store.whichServer = { [serverRepository] in try await serverRepository.whichServer(at: $0) }
        requestsRepository = RealRequestsRepository(store: store, events: events)
        preferencesRepository = RealPreferencesRepository(store: store)
        servers = serverRepository
        auth = authRepository
        library = libraryRepository
        requests = requestsRepository
        liveTV = RealLiveTVRepository(store: store, events: events)
        preferences = preferencesRepository
        offline = RealOfflineGateway(store: store)
        casting = RealCastGateway(store: store, reader: serverInfo)
        rows = RealRowsRepository(store: store, events: events)
        follows = RealFollowsRepository(store: store, events: events)
        watchlists = RealWatchlistsRepository(store: store, events: events)
        ai = RealAIRepository(store: store, events: events)
        bulk = RealBulkRepository(store: store, events: events)
        profiles = store.profiles.map { [authRepository] in RealProfilesRepository(store: store, keeping: $0, auth: authRepository, now: tuning.now) }
        images = CachedImageLoader(
            session: imageSession ?? session,
            signIn: { [weak store] url in store?.signedIn(for: url) }
        )

        // On each sign-in (and at launch, when signed in): check the session is still good and load the
        // user's playback settings. Signed out or another account: the default settings at once.
        store.onSessionChange { [weak self] signedIn in
            apiCache?.removeAllCachedResponses()
            guard let self else { return }
            preferencesRepository.reset()
            if signedIn { Task { await self.loadSession() } }
        }
        // A server that restarted (the event stream came back) may have been upgraded,
        // and what the person may watch may have changed while it was away.
        let servers = serverRepository
        events.onReconnect = { [weak servers, weak self] in
            Task { await self?.refreshAccess() }
            await servers?.refreshCurrent(fresh: true)
        }
        // An admin saved the person's viewing limits: their highest quality and Live TV may differ.
        events.onAccessChange = { [weak self] in await self?.refreshAccess() }
        if store.currentCredential != nil { Task { await loadSession() } }
        // On another network a kept address can be another machine: the other
        // servers are asked which they are again before their sign-ins go out.
        if let network {
            networkWatch = Task { [weak store] in
                var first = true
                for await _ in network.updates() {
                    if first { first = false } else { store?.forgetAnswers() }
                }
            }
        }
    }

    isolated deinit {
        networkWatch?.cancel()
    }

    /// The API's own HTTP cache under Caches,
    /// rather than the app's shared one: the server's replies are
    /// `private, no-cache` with an ETag, which the system keeps and asks
    /// again with If-None-Match, so an unchanged reply comes back as a 304.
    static func apiCache() -> URLCache {
        let folder = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first?
            .appendingPathComponent("media.watchmy.client.api", isDirectory: true)
        return URLCache(memoryCapacity: 4 << 20, diskCapacity: 64 << 20, directory: folder)
    }

    /// How API calls go: `timeLimit` without a byte from the server, no
    /// waiting for a connection, and `cache` for the replies.
    static func apiConfiguration(cache: URLCache?, timeLimit: TimeInterval) -> URLSessionConfiguration {
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = timeLimit
        config.waitsForConnectivity = false
        config.urlCache = cache
        return config
    }

    /// The device's storage, the system's sessions and Bonjour.
    public static func live() -> DataServices {
        #if os(tvOS)
        let storage = ProfileStorage.live()
        #else
        let storage = DeviceStorage()
        #endif
        let cache = apiCache()
        let session = URLSession(configuration: apiConfiguration(cache: cache, timeLimit: ModelCalls.usualLimit))
        // The calls that wait on a model get longer: see ModelCalls.
        let models = URLSession(configuration: apiConfiguration(cache: cache, timeLimit: ModelCalls.timeLimit))
        let events = URLSession(configuration: {
            let config = URLSessionConfiguration.default
            // The server pings every 15 s, so silence for longer means the connection is gone.
            config.timeoutIntervalForRequest = 45
            config.timeoutIntervalForResource = 7 * 24 * 3600
            config.requestCachePolicy = .reloadIgnoringLocalCacheData
            return config
        }())
        let client = ClientIdentity.client(deviceID: storage.deviceID(), name: ClientIdentity.defaultName)
        let data = DataServices(
            storage: storage, client: client, userAgent: ClientIdentity.userAgent(), session: session, modelSession: models,
            eventSession: events, imageSession: CachedImageLoader.makeSession(), discovery: BonjourDiscovery(),
            apiCache: cache, network: SystemNetworkPath()
        )
        #if canImport(UIKit)
        data.followTheApp()
        #endif
        return data
    }

    #if canImport(UIKit)
    private var appObservers: [any NSObjectProtocol] = []

    /// Back in the foreground, the event stream connects again at once: the
    /// system may have closed it while the app was away. Once the device is
    /// unlocked after a restart, the sign-ins that couldn't be read are.
    private func followTheApp() {
        let center = NotificationCenter.default
        appObservers.append(center.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.events.reconnectNow() }
        })
        appObservers.append(center.addObserver(forName: UIApplication.protectedDataDidBecomeAvailableNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.protectedDataBecameAvailable() }
        })
    }
    #endif

    /// The device was unlocked: a sign-in the launch couldn't read (before
    /// the first unlock) is read again, so this run isn't left signed out.
    func protectedDataBecameAvailable() {
        store.readUnreadableAgain()
    }

    /// How this device describes itself, with the device name as it is now.
    public var client: ClientInfo { store.client }

    /// Calls `listener` whenever a sign-in on this device ends, on any
    /// server: signed out here, a session the server refused or ended from
    /// elsewhere, or a server removed (also one never signed in to). What
    /// the app keeps of a sign-in outside these services goes then: the
    /// iPhone and iPad clear what the in-app Safari keeps of the server's
    /// pages, where someone may have signed in to approve this device.
    public func onSignInEnded(_ listener: @escaping @MainActor () -> Void) {
        store.onSignInEnded(listener)
    }

    /// The current server's API with its sign-in, for the playback calls; a
    /// 401 from it signs out. Throws ``SignedOutError`` when nobody is signed in.
    public func api() throws -> ServerAPI {
        try store.signedIn().api
    }

    /// The current server's API level as last refreshed (at launch and on
    /// foreground), for what the playback calls send; nil with no server.
    public var apiLevel: Int? { servers.current?.server.apiLevel }

    /// Another server signed in to: its API with its sign-in, for a copy
    /// played from there. Throws ``SignedOutError`` when no sign-in is kept
    /// for it. Its sign-in goes out only once the server has said, asked with
    /// none, that it is the one remembered.
    public func api(serverID: String) throws -> ServerAPI {
        try store.other(serverID: serverID).api
    }

    /// Another server's API level as last refreshed.
    public func apiLevel(serverID: String) -> Int? {
        store.state.servers.first { $0.server.id == serverID }?.server.apiLevel
    }

    /// The highest quality the person signed in may play on the server in
    /// use (``StreamQuality/cap(of:apiLevel:)``); nil for any.
    public var qualityCap: StreamQuality? { StreamQuality.cap(of: store.user?.maxQuality, apiLevel: apiLevel) }

    /// The same on another server signed in to, as its account was last read.
    public func qualityCap(serverID: String) -> StreamQuality? {
        StreamQuality.cap(of: store.credentials[serverID]?.user.maxQuality, apiLevel: apiLevel(serverID: serverID))
    }

    /// The library of another server signed in to, which talks to it alone.
    public func library(serverID: String) -> any LibraryRepository {
        let servers = serverRepository
        return RealLibraryRepository(store: store, events: events, serverID: serverID, askOther: { try await servers.askOther($0) })
    }

    /// The services for another server signed in to (``AppServices/on(_:)``):
    /// its library (`library`, from ``library(serverID:)``) and `playback`
    /// for it; requests, Live TV, downloads, casting, rows, follows and
    /// watchlists offer nothing, since they stay the server in use's. Nil
    /// for a server this device isn't signed in to, or one too old.
    public func makeScopedServices(serverID: String, library: any LibraryRepository, playback: any PlaybackControllerFactory) -> AppServices? {
        guard serverID != store.state.currentID, let server = store.state.servers.first(where: { $0.server.id == serverID })?.server,
              store.credentials[serverID] != nil, !server.tooOld else { return nil }
        return AppServices(servers: servers, auth: auth, library: library, requests: UnavailableRequests(), preferences: preferences,
                           playback: playback, images: images, client: client, scope: serverID)
    }

    /// The services for the screens, with `playback` from WMMPlayback and `downloads` from WMMDownloads.
    public func makeAppServices(playback: any PlaybackControllerFactory, livePlayback: (any LivePlaybackControllerFactory)? = nil, downloads: any DownloadRepository = UnavailableDownloads()) -> AppServices {
        let services = AppServices(servers: servers, auth: auth, library: library, requests: requests, preferences: preferences, playback: playback, images: images, client: client, liveTV: liveTV, livePlayback: livePlayback, downloads: downloads, casting: casting, rows: rows, follows: follows, watchlists: watchlists, ai: ai, bulk: bulk)
        services.profiles = profiles
        return services
    }

    /// What the person may watch, as their apps hold it: their account (its
    /// highest quality) and Live TV's capabilities (their own Live TV switch).
    private func refreshAccess() async {
        guard store.currentCredential != nil else { return }
        await authRepository.refreshUser()
        try? await liveTV.refresh()
    }

    /// The account and its playback settings, side by side.
    private func loadSession() async {
        async let user: Void = authRepository.refreshUser()
        async let preferences: Void? = try? preferencesRepository.refresh()
        _ = await (user, preferences)
    }

    private static func probeSession(connectTimeout: TimeInterval, total: Duration) -> URLSession {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = connectTimeout
        config.timeoutIntervalForResource = Double(total.components.seconds)
        config.waitsForConnectivity = false
        return URLSession(configuration: config)
    }
}
