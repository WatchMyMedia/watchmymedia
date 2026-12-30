import Foundation
import Observation

/// Loads image bytes for an image URL, with the sign-in the server wants.
public protocol ImageLoader: Sendable {
    func data(for url: URL) async throws -> Data

    /// The picture at `url` if it is already on the device, without asking
    /// the server; nil when it isn't. Spotlight's thumbnails come from here.
    func cachedData(for url: URL) async -> Data?
}

extension ImageLoader {
    /// A loader that keeps nothing has nothing on the device.
    public func cachedData(for url: URL) async -> Data? { nil }
}

/// Everything the screens use, provided by the app (the real repositories)
/// or by WMMFakes (previews, tests, and `-fakes`). Screens read it from the
/// SwiftUI environment and never reach past these protocols.
@MainActor
@Observable
public final class AppServices {
    public let servers: any ServerRepository
    public let auth: any AuthRepository
    public let library: any LibraryRepository
    /// Requests and problem reports; does nothing below API level 5.
    public let requests: any RequestsRepository
    public let liveTV: any LiveTVRepository
    public let livePlayback: (any LivePlaybackControllerFactory)?
    public let preferences: any PreferencesRepository
    public let playback: any PlaybackControllerFactory
    public let images: any ImageLoader
    /// This device as the server sees it; `name` is the name at launch, see ``AuthRepository/deviceName``.
    public let client: ClientInfo
    /// Offline downloads on iPhone and iPad; ``UnavailableDownloads`` on Apple TV.
    public let downloads: any DownloadRepository
    public let casting: any CastGateway
    /// Arranged rows and lists; ``UnavailableRows`` below ``rowsAPILevel``.
    public let rows: any RowsRepository
    /// Following shows and their new episodes; ``UnavailableFollows`` below ``followsAPILevel``.
    public let follows: any FollowsRepository
    /// The person's watchlists; ``UnavailableWatchlists`` below ``watchlistsAPILevel``.
    public let watchlists: any WatchlistsRepository
    /// The AI features; ``UnavailableAI`` below API level 44 and for another server's services.
    public let ai: any AIRepository
    /// Several titles at once; ``UnavailableBulk`` below API level 52 and for another server's services.
    public let bulk: any BulkRepository
    /// The server these services talk to when it isn't the one in use: a
    /// title opened in place from another server, or a copy played from
    /// there. Nil for the server in use.
    public let scope: String?
    /// The accounts this Apple TV keeps for its profiles, and which one
    /// this profile uses; nil on iPhone and iPad, which have no profiles.
    /// Set once, when the app makes its services.
    @ObservationIgnored public var profiles: (any ProfilesRepository)?
    /// Makes the services for another server signed in to (``on(_:)``).
    @ObservationIgnored public var makeScoped: (@MainActor (_ serverID: String) -> AppServices?)?
    @ObservationIgnored private var scoped: [String: AppServices] = [:]
    /// The app's services, from those for another server, which ask them for every other.
    @ObservationIgnored public private(set) weak var root: AppServices?

    public init(servers: any ServerRepository, auth: any AuthRepository, library: any LibraryRepository, requests: any RequestsRepository, preferences: any PreferencesRepository, playback: any PlaybackControllerFactory, images: any ImageLoader, client: ClientInfo, liveTV: (any LiveTVRepository)? = nil, livePlayback: (any LivePlaybackControllerFactory)? = nil, downloads: any DownloadRepository = UnavailableDownloads(), casting: any CastGateway = UnavailableCastGateway(), rows: (any RowsRepository)? = nil, follows: (any FollowsRepository)? = nil, watchlists: (any WatchlistsRepository)? = nil, ai: (any AIRepository)? = nil, bulk: (any BulkRepository)? = nil, scope: String? = nil) {
        self.servers = servers
        self.auth = auth
        self.library = library
        self.requests = requests
        self.liveTV = liveTV ?? UnavailableLiveTVRepository()
        self.livePlayback = livePlayback
        self.preferences = preferences
        self.playback = playback
        self.images = images
        self.client = client
        self.downloads = downloads
        self.casting = casting
        self.rows = rows ?? UnavailableRows()
        self.follows = follows ?? UnavailableFollows()
        self.watchlists = watchlists ?? UnavailableWatchlists()
        self.ai = ai ?? UnavailableAI()
        self.bulk = bulk ?? UnavailableBulk()
        self.scope = scope
    }

    /// The highest quality the person may play on the server in use
    /// (``StreamQuality/cap(of:apiLevel:)``); nil for any. Settings' quality
    /// lists stop there; a play and a download ask their own server.
    public var qualityCap: StreamQuality? {
        StreamQuality.cap(of: auth.user?.maxQuality, apiLevel: servers.current?.server.apiLevel)
    }

    /// The services for `serverID`: these, for the server in use (or nil);
    /// for another server signed in to, a set that talks to it alone, with
    /// its own address and sign-in, which a title opened in place and a copy
    /// played from there use. Those hold only the library and playback:
    /// requests, Live TV, downloads, casting, rows, follows and watchlists
    /// stay the server in use's, so they offer nothing. These, when the
    /// server can't be used.
    public func on(_ serverID: String?) -> AppServices {
        if let root { return serverID == scope ? self : root.on(serverID ?? root.servers.current?.server.id) }
        guard let serverID, serverID != servers.current?.server.id else { return self }
        if let made = scoped[serverID] { return made }
        guard let made = makeScoped?(serverID) else { return self }
        made.root = self
        scoped[serverID] = made
        return made
    }
}
