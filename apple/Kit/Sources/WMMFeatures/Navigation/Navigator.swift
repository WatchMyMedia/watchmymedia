import Foundation
import Observation
import WMMModel

/// The tab bar's tabs, in order.
public enum AppTab: String, CaseIterable, Hashable, Sendable {
    case home, tvShows, movies, search, settings, liveTV

    public var title: String {
        switch self {
        case .home: "Home"
        case .tvShows: "TV Shows"
        case .movies: "Movies"
        case .search: "Search"
        case .settings: "Settings"
        case .liveTV: "Live TV"
        }
    }

    /// Keep established navigation on older servers. Live TV replaces Settings
    /// only when the signed-in viewer can watch; the profile opens Settings.
    public static func phoneTabs(liveTV: Bool) -> [AppTab] {
        liveTV ? [.home, .tvShows, .movies, .liveTV, .search] : [.home, .tvShows, .movies, .search, .settings]
    }

    /// The SF Symbol for the tab.
    public var systemImage: String {
        switch self {
        case .home: "house"
        case .tvShows: "tv"
        case .movies: "film"
        case .search: "magnifyingglass"
        case .settings: "gearshape"
        case .liveTV: "antenna.radiowaves.left.and.right"
        }
    }
}

/// A screen pushed onto a tab's stack.
public indirect enum Route: Hashable, Sendable, Codable {
    /// A show's page with its up-next episode on top, or
    /// on `season` with that season's first unfinished one. With `episode`
    /// it is pushed as ``episode(showID:season:id:)``.
    case show(id: Int, season: Int? = nil, episode: Int? = nil)
    /// The same page with an episode on top; `season` is nil when not known
    /// (Home's hero), and the page looks for it.
    case episode(showID: Int, season: Int?, id: Int)
    case movie(id: Int)
    /// Approve a TV's pairing code; `code` is prefilled from a scanned link.
    case linkTV(code: String? = nil)
    /// Settings › Your requests.
    case myRequests
    /// Settings › Inbox, for admins.
    case inbox
    /// Settings › Downloads, on iPhone and iPad.
    case downloads
    /// Live TV › Reminders, from the guide's toolbar or Settings.
    case liveRecordings
    case liveReminders
    /// Search listings, from the guide's search button on iPhone: listings only.
    case liveSearch
    /// A list's page: every title on it, in rank order, from a list row's See all.
    case mediaList(id: Int)
    /// The person's watchlists, from the account menu.
    case watchlists
    /// A person's movies and shows in the library, from a cast row
    /// (Apple TV); `name` heads the page while it loads.
    case person(id: Int, name: String)
    /// A page from another server signed in to, opened in place: the app
    /// doesn't switch, and the page loads from that server with its
    /// sign-in (a title only it has, a result from search, a link or a
    /// notification from it). Its ids are that server's.
    case onServer(String, Route)

    /// The page itself, without the server it is on.
    public var page: Route {
        if case .onServer(_, let inner) = self { return inner.page }
        return self
    }

    /// The server the page is on; nil for the server in use.
    public var server: String? {
        if case .onServer(let id, _) = self { return id }
        return nil
    }
}

/// One player presentation, with separate domain targets and lifecycles.
public enum PlaybackPresentation: Hashable, Sendable, Identifiable {
    case file(PlayRequest)
    case live(LivePlayRequest)
    public var id: String {
        switch self {
        case .file(let request): "file:" + request.id
        // One for every channel: a change of channel keeps the full picture.
        case .live: "live"
        }
    }
}

/// Where the person is: the tab, each tab's stack, and what is playing.
/// Screens call ``open(_:)`` and ``play(_:)`` instead of holding the
/// navigation themselves, so they stay previewable and the tvOS app can
/// drive the same models with its own layout.
@MainActor
@Observable
public final class Navigator {
    public var tab: AppTab = .home
    public private(set) var paths: [AppTab: [Route]] = [:]
    /// The play in the full-screen player; nil when it is closed.
    public var playing: PlayRequest?
    /// Live channels never become file play requests.
    public var livePlaying: LivePlayRequest?
    /// Counts ``playLive(_:)``, so a channel asked for again (the same one,
    /// from the guide under a full picture that changed channel since) is seen.
    public private(set) var liveAsks = 0
    private var liveIntent = 0
    public var playbackPresentation: PlaybackPresentation? {
        if let livePlaying { return .live(livePlaying) }
        if let playing { return .file(playing) }
        return nil
    }
    /// A note for whichever screen is showing ("Deleted"), after the one that
    /// had it has gone.
    public var toast: String?

    /// A list's page opened from a Movies or TV Shows screen: a watchlist's
    /// page opens on that kind of title. Taken by the page that opens.
    @ObservationIgnored public var listOpenedOn: (listID: Int, mediaType: MediaType)?

    /// ⌘F asked for Search: the Search screen puts the cursor in its field, then clears this.
    public var searchFieldRequested = false

    /// ⌘F asked for Search settings: Settings' root puts the cursor in its field, then clears this.
    public var settingsFieldRequested = false

    /// How many of Settings' roots, with their Search settings field, are on
    /// screen (the iPad's sidebar, or the iPhone's root with no page pushed
    /// over it). A count, not a flag: when the window changes width one root
    /// can appear before the other has gone.
    @ObservationIgnored public var settingsFieldsShown = 0

    /// The server a link asks to connect to, until the person has said yes or
    /// no to it; a later link takes its place. The app asks over whatever is
    /// on screen, and nothing on it changes meanwhile.
    public var connectLink: ConnectLink?

    /// Where a switch to another server is headed, kept until the screens
    /// have been rebuilt on it (``land(on:)``).
    public var arrival: ServerArrival?

    /// Words for Search to ask when it next shows (``takeSearchWords()``):
    /// the search a result on another server was opened from, asked again
    /// on that server.
    public var searchWords: String?

    /// A row's See all for a library, kept for the
    /// tab that shows it until that tab's grid takes it: one a tab, used once.
    @ObservationIgnored private var browseLinks: [AppTab: RowLink] = [:]

    public init() {}

    /// Keeps `link` for `tab`'s grid, over one it hasn't taken yet.
    public func post(_ link: RowLink, for tab: AppTab) {
        browseLinks[tab] = link
    }

    /// The link kept for `tab`, once: taking it clears it, so selecting the
    /// tab again later leaves the grid as the person last had it.
    public func takeBrowseLink(for tab: AppTab) -> RowLink? {
        browseLinks.removeValue(forKey: tab)
    }

    /// ⌘F on a hardware keyboard: the Search tab,
    /// with the cursor in its field. Nothing while a player is open.
    public func findInSearch() {
        guard playbackPresentation == nil else { return }
        liveIntent += 1
        tab = .search
        searchFieldRequested = true
    }

    /// ⌘F: in Settings, with its root on screen, the cursor in Search
    /// settings; anywhere else the Search tab (``findInSearch()``).
    public func find() {
        if tab == .settings, settingsFieldsShown > 0, playbackPresentation == nil {
            settingsFieldRequested = true
        } else {
            findInSearch()
        }
    }

    public func path(for tab: AppTab) -> [Route] { paths[tab] ?? [] }

    public func setPath(_ path: [Route], for tab: AppTab) { paths[tab] = path }

    /// Pushes `route` onto the current tab's stack. A show, a season and an
    /// episode are one page, pushed once, so Back leaves
    /// the show in one step.
    public func open(_ route: Route) {
        switch route {
        case .show(let id, let season, let episode?):
            open(.episode(showID: id, season: season, id: episode))
        case .onServer(let server, .show(let id, let season, let episode?)):
            open(.onServer(server, .episode(showID: id, season: season, id: episode)))
        default:
            paths[tab, default: []].append(route)
        }
    }

    /// Pushes `route` on `serverID`, in place: the server in use's route as
    /// it is when `serverID` is nil.
    public func open(_ route: Route, on serverID: String?) {
        open(serverID.map { Route.onServer($0, route.page) } ?? route)
    }

    /// Switches tab; choosing the tab already shown goes back to its root.
    public func select(_ newTab: AppTab) {
        liveIntent += 1
        if newTab == tab {
            paths[tab] = []
        } else {
            tab = newTab
        }
    }

    /// Counts the times Menu went from a section's root to Home
    /// (``exitSection()``), not a tab chosen in the tab bar: Apple TV's Home
    /// puts focus back on a row's See all after Menu from the grid it opened.
    public private(set) var exitsToHome = 0

    /// Menu (Back) on the Siri Remote, past what the stacks handle: pops the
    /// current tab's stack, else goes from a section's root to Home. False at
    /// Home's root, where the system takes over (the tvOS Home screen).
    @discardableResult
    public func exitSection() -> Bool {
        if !path(for: tab).isEmpty {
            paths[tab]?.removeLast()
            return true
        }
        guard tab != .home else { return false }
        tab = .home
        exitsToHome += 1
        return true
    }

    public func play(_ request: PlayRequest) {
        liveIntent += 1
        livePlaying = nil
        playing = request
    }

    public func playLive(_ request: LivePlayRequest) {
        liveIntent += 1
        playing = nil
        livePlaying = request
        liveAsks += 1
    }

    public func closePlayer() {
        liveIntent += 1
        livePlaying = nil
        playing = nil
    }

    /// Applies launch arguments: `-tab settings` picks a tab, `-open <url>`
    /// opens a `watchmymedia://` link. For screenshots and UI checks on a
    /// simulator, where nothing can tap. They are the app's own, so a play
    /// or channel link acts as it reads (``DeepLink/opening(_:signedInServer:others:)``
    /// is for links from outside).
    public func applyLaunchArguments(_ arguments: [String], library: any LibraryRepository, liveTV: (any LiveTVRepository)? = nil) async {
        func value(after flag: String) -> String? {
            guard let i = arguments.firstIndex(of: flag), arguments.indices.contains(i + 1) else { return nil }
            return arguments[i + 1]
        }
        if let name = value(after: "-tab"), let tab = AppTab(rawValue: name) { self.tab = tab }
        if let text = value(after: "-open"), let url = URL(string: text), let link = DeepLink(url: url) {
            await open(link, library: library, liveTV: liveTV)
        }
    }

    /// Opens a `watchmymedia://` link the app was opened with, as
    /// ``DeepLink/opening(_:signedInServer:others:)`` read it. With another
    /// server's `library` (``LibraryRepository/serverScope``), a title opens
    /// in place from there, and a play plays its copy there.
    public func open(_ link: DeepLink, library: any LibraryRepository, liveTV: (any LiveTVRepository)? = nil) async {
        let server = library.serverScope
        if server != nil, !link.opensInPlace { return }
        switch link {
        case .filePage(let fileID):
            // Not this app's link: the page, with Play ready, rather than playing.
            liveIntent += 1
            let intent = liveIntent
            guard let page = try? await library.filePage(fileID: fileID), intent == liveIntent else { return }
            closePlayer()
            switch page {
            case .movie(let id): open(.movie(id: id), on: server)
            case .episode(let showID, let season, let episode?): open(.episode(showID: showID, season: season, id: episode), on: server)
            case .episode(let showID, let season, nil): open(.show(id: showID, season: season), on: server)
            }
        case .liveRecordings:
            closePlayer()
            tab = .liveTV
            guard let liveTV else { return }
            let intent = liveIntent, context = liveTV.contextID
            try? await liveTV.refresh()
            guard intent == liveIntent, context == liveTV.contextID, tab == .liveTV else { return }
            if liveTV.capabilities?.withheld == true { tab = .home; return }
            guard liveTV.capabilities?.recordingsAvailable == true else { return }
            paths[.liveTV] = [.liveRecordings]
        case .liveTV(let channelID):
            closePlayer()
            tab = .liveTV
            guard let liveTV else { return }
            let intent = liveIntent, context = liveTV.contextID
            do { try await liveTV.refresh() } catch { return }
            guard intent == liveIntent, context == liveTV.contextID, tab == .liveTV else { return }
            // Live TV the person may not watch isn't in their apps: the link opens Home.
            if liveTV.capabilities?.withheld == true { tab = .home; return }
            guard liveTV.capabilities?.available == true else { return }
            if let channelID, let channel = liveTV.channels.first(where: { $0.id == channelID }) {
                playLive(LivePlayRequest(channel: channel))
            }
        case .play(let fileID):
            let request = (try? await library.playRequest(fileID: fileID)) ?? PlayRequest(fileID: fileID, title: "")
            play(request.on(server))
        case .show(let id, let season, let episode):
            closePlayer()
            open(.show(id: id, season: season, episode: episode), on: server)
        case .movie(let id):
            closePlayer()
            open(.movie(id: id), on: server)
        case .playMovie(let id):
            // As Play/Pause on its card: loaded, then played; its page if it can't be.
            await playPause(.playMovie(id: id), library: library) {}
        case .mediaList(let id):
            closePlayer()
            open(.mediaList(id: id))
        case .watchlists:
            closePlayer()
            open(.watchlists)
        case .linkTV(let code):
            closePlayer()
            tab = .settings
            paths[.settings] = [.linkTV(code: code)]
        case .myRequests:
            closePlayer()
            tab = .settings
            paths[.settings] = [.myRequests]
        case .inbox:
            closePlayer()
            tab = .settings
            paths[.settings] = [.inbox]
        case .downloads:
            closePlayer()
            tab = .settings
            paths[.settings] = [.downloads]
        case .search:
            closePlayer()
            findInSearch()
        case .home:
            closePlayer()
            tab = .home
            paths[.home] = []
        case .connect(let link):
            // Only asked about: what is playing goes on.
            connectLink = link
        }
    }
}
