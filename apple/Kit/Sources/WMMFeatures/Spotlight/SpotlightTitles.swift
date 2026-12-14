import Foundation
import WMMModel

/// What Spotlight holds of the library on iPhone and iPad, and how much.
public enum SpotlightRules {
    /// The most titles the index holds, every account's together, the ones
    /// the app saw most recently kept. Home's Continue watching and two
    /// Recently added rows are about 60 titles, downloads and a watchlist
    /// some tens more, so 300 keeps what a person has been watching, saving
    /// and opening for weeks, while each write to the index, its thumbnails
    /// (a few KB each) and the list of what is written stay small.
    public static let limit = 300
    /// The most titles one list's page adds: a watchlist holds up to 500,
    /// and would otherwise push out everything else.
    public static let perList = 100
    /// Titles are written to the index this many at a time.
    public static let batch = 50
    /// The `source=` of the link a result opens.
    public static let linkSource = "spotlight"
    /// The poster sizes the app draws, tried in turn for a picture already
    /// on the device, then the backdrop's.
    static let posterSizes: [ImageSize] = [.w342, .w185, .w500]
    static let artSizes: [ImageSize] = [.w780]
}

/// Someone signed in on a server: whose titles an entry in the index is.
/// Only one person is signed in on a server at a time on this device.
public struct SpotlightAccount: Hashable, Sendable, Codable {
    public var serverID: String
    public var userID: Int

    public init(serverID: String, userID: Int) {
        self.serverID = serverID
        self.userID = userID
    }

    /// The account the screens show now: the person signed in on the server
    /// in use. Nil when no one is, and for another server's services (a
    /// title opened in place from there), whose titles are never written.
    @MainActor
    public init?(_ services: AppServices) {
        guard services.scope == nil, let server = services.servers.current, server.signedIn,
              let user = services.auth.user else { return nil }
        self.init(serverID: server.server.id, userID: user.id)
    }

    /// The index's domain for this account's titles, under its server's, so
    /// removing the server deletes every account's there
    /// (``serverDomain(_:)``). A level of a domain holds no period.
    public var domain: String { "\(Self.serverDomain(serverID)).user-\(userID)" }

    /// The index's domain for every title from `serverID`.
    public static func serverDomain(_ serverID: String) -> String {
        "server-" + serverID.replacingOccurrences(of: "%", with: "%25").replacingOccurrences(of: ".", with: "%2E")
    }
}

/// Which accounts this device is signed in to now, as the index sees them.
public struct SpotlightAccounts: Hashable, Sendable {
    /// The person signed in on the server in use, whose titles are written;
    /// nil when no one is.
    public var active: SpotlightAccount?
    /// Every server this device is signed in to, the one in use among them.
    public var signedIn: Set<String>

    public init(active: SpotlightAccount?, signedIn: Set<String>) {
        self.active = active
        self.signedIn = signedIn
    }

    @MainActor
    public init(_ services: AppServices) {
        self.init(active: SpotlightAccount(services), signedIn: Set(services.servers.saved.filter(\.signedIn).map(\.server.id)))
    }

    /// Whether `account`'s titles stay: its server is still signed in to,
    /// and on the server in use it is still the person signed in there. A
    /// change of account only happens on the server in use, since signing in
    /// makes a server the one in use.
    public func keeps(_ account: SpotlightAccount) -> Bool {
        guard signedIn.contains(account.serverID) else { return false }
        guard let active, active.serverID == account.serverID else { return true }
        return active.userID == account.userID
    }
}

/// A movie or show as the index holds it: what a search matches and shows.
public struct SpotlightTitle: Hashable, Sendable, Codable {
    public enum Kind: String, Hashable, Sendable, Codable { case movie, show }

    public var kind: Kind
    public var id: Int
    public var name: String
    public var year: Int?

    public init(kind: Kind, id: Int, name: String, year: Int? = nil) {
        self.kind = kind
        self.id = id
        self.name = name
        self.year = year
    }

    /// "Movie · 2024", "TV show · 2019": the line search gives a title.
    public var line: String { kindLine(kind == .movie ? .movie : .tv, year: year) }

    /// The title's page.
    public var link: DeepLink { kind == .movie ? .movie(id: id) : .show(id: id, season: nil) }

    /// The index's identifier for this title on `serverID`: the server's ID
    /// and the title's, with its kind, since a movie and a show can share an
    /// ID. Nothing else of the server: no address and no sign-in.
    public func identifier(on serverID: String) -> String { "\(serverID)/\(kind.rawValue)/\(id)" }
}

/// A title the app loaded for the account in use, with where a picture of
/// it may already be on the device. The addresses are only for looking in
/// the image cache: they name the server, so they never go into the index
/// or the list of what it holds.
public struct SpotlightSighting: Hashable, Sendable {
    public var title: SpotlightTitle
    /// Best first.
    public var pictures: [URL]

    public init(title: SpotlightTitle, pictures: [URL] = []) {
        self.title = title
        self.pictures = pictures
    }
}

/// What the app loaded that Spotlight takes titles from: Home's Continue
/// watching and Recently added, a movie's or show's page that was opened,
/// a watchlist's page, and the account's downloads. Nothing else, and
/// never anything fetched only for the index.
public enum SpotlightSource: Hashable, Sendable {
    case home(HomeData)
    case movie(MovieDetail)
    case show(ShowDetail)
    case list(MediaListModel.Page)
    case downloads([OfflineDownload])

    /// The titles in the order the screen has them, each once. Another
    /// server's cards (one card's) are left out: they are that server's
    /// account's, written when it is the one in use. So are unmatched files,
    /// which have no page to open.
    @MainActor
    public func sightings(imageURL: (String?, ImageSize) -> URL?) -> [SpotlightSighting] {
        func pictures(poster: String?, art: String?) -> [URL] {
            SpotlightRules.posterSizes.compactMap { imageURL(poster, $0) } + SpotlightRules.artSizes.compactMap { imageURL(art, $0) }
        }
        func browse(_ item: BrowseItem) -> SpotlightSighting? {
            guard item.server == nil else { return nil }
            let kind: SpotlightTitle.Kind
            switch item.kind {
            case .movie: kind = .movie
            case .show: kind = .show
            case .unmatched: return nil
            }
            return SpotlightSighting(title: SpotlightTitle(kind: kind, id: item.id, name: item.title, year: item.year),
                                     pictures: pictures(poster: item.posterPath, art: item.backdropPath))
        }

        var found: [SpotlightSighting]
        switch self {
        case .home(let home):
            let continuing: [ContinueItem], added: [BrowseItem]
            if let rows = home.rows {
                continuing = rows.filter { $0.style == .continue }.flatMap(\.continueItems)
                added = rows.filter { Self.recentlyAddedRows.contains($0.id) }.flatMap(\.items)
            } else {
                continuing = home.continueWatching
                added = home.recentlyAddedShows + home.recentlyAddedMovies
            }
            found = continuing.compactMap { item -> SpotlightSighting? in
                guard item.server == nil else { return nil }
                let title: SpotlightTitle
                if let movie = item.movieID {
                    title = SpotlightTitle(kind: .movie, id: movie, name: item.title)
                } else if let show = item.showID {
                    title = SpotlightTitle(kind: .show, id: show, name: item.title)
                } else {
                    return nil
                }
                // An episode's still is the episode's: the show's poster and backdrop stand for the show.
                return SpotlightSighting(title: title, pictures: pictures(poster: item.posterPath, art: item.backdropPath))
            } + added.compactMap(browse)
        case .movie(let movie):
            found = [SpotlightSighting(title: SpotlightTitle(kind: .movie, id: movie.id, name: movie.title, year: movie.year),
                                       pictures: pictures(poster: movie.posterPath, art: movie.backdropPath))]
        case .show(let show):
            found = [SpotlightSighting(title: SpotlightTitle(kind: .show, id: show.id, name: show.title, year: show.year),
                                       pictures: pictures(poster: show.posterPath, art: show.backdropPath))]
        case .list(let page):
            // A watchlist's titles the library has; other lists are the server's or TMDB's picks, not the person's.
            guard page.list.isWatchlist else { return [] }
            found = Array(page.entries.compactMap(\.item).compactMap(browse).prefix(SpotlightRules.perList))
        case .downloads(let downloads):
            found = downloads.compactMap { download -> SpotlightSighting? in
                let item = download.item
                switch item.kind {
                case .movie:
                    guard let id = item.movieID else { return nil }
                    return SpotlightSighting(title: SpotlightTitle(kind: .movie, id: id, name: item.title, year: item.year),
                                             pictures: pictures(poster: item.posterPath, art: nil))
                case .episode:
                    // The episode's show; the year kept with an episode isn't the show's.
                    guard let id = item.showID else { return nil }
                    return SpotlightSighting(title: SpotlightTitle(kind: .show, id: id, name: item.showTitle ?? item.title),
                                             pictures: pictures(poster: item.posterPath, art: nil))
                case .file:
                    return nil
                }
            }
        }
        var seen = Set<String>()
        return found.filter { seen.insert("\($0.title.kind.rawValue)/\($0.title.id)").inserted }
    }

    /// Home's Recently added rows, among its arranged rows.
    static let recentlyAddedRows: Set<String> = ["recentlyAddedShows", "recentlyAddedMovies"]
}

/// What a screen hands the index: the titles it loaded, and whose they are.
public struct SpotlightNote: Hashable, Sendable {
    public var account: SpotlightAccount
    public var sightings: [SpotlightSighting]

    public init(account: SpotlightAccount, sightings: [SpotlightSighting]) {
        self.account = account
        self.sightings = sightings
    }

    /// `source`'s titles for the account in use; nil when there is nothing
    /// to write (no one signed in, another server's page, no titles).
    @MainActor
    public init?(_ source: SpotlightSource?, services: AppServices) {
        guard let source, let account = SpotlightAccount(services) else { return nil }
        let library = services.library
        let sightings = source.sightings { library.imageURL($0, size: $1) }
        guard !sightings.isEmpty else { return nil }
        self.init(account: account, sightings: sightings)
    }
}
