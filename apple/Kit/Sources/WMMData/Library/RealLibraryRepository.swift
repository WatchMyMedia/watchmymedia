import Foundation
import WMMAPI
import WMMModel

/// Browsing the current server's libraries as the signed-in user
/// (android/core/data/.../RealLibraryRepository.kt).
///
/// Made for another server signed in to (`serverID`), it talks to that
/// server alone: its address, its sign-in, through an API built for it
/// (``LocalStore/other(serverID:)``), which asks the server which one it is
/// before the sign-in goes out unless an answer stands. A title opened in
/// place from another server, its copies and a play from there use one.
@MainActor
final class RealLibraryRepository: LibraryRepository {
    private let store: LocalStore
    private let events: ServerEvents
    /// Asks a server that isn't in use which server it is, before its sign-in goes to it.
    private let askOther: @MainActor (_ serverID: String) async throws -> Void
    /// The server this repository talks to; nil for the server in use.
    let serverID: String?

    private static let maxPage = 1000
    private static let maxSearch = 100
    private static let maxShowGuesses = 3

    init(store: LocalStore, events: ServerEvents, serverID: String? = nil, askOther: @escaping @MainActor (_ serverID: String) async throws -> Void) {
        self.store = store
        self.events = events
        self.serverID = serverID
        self.askOther = askOther
    }

    var serverScope: String? { serverID }

    /// A call as the signed-in person: to the server in use, or this
    /// repository's server. Another server is asked which one it is first,
    /// with no sign-in, unless its answer stands, and the answer is kept
    /// (as Search keeps it), so its pictures load with its sign-in. A call
    /// to it that fails forgets the answer, so the next asks again.
    private func call<T: Sendable>(_ operation: @Sendable (Client) async throws -> T) async throws -> T {
        guard let serverID else { return try await store.call(operation) }
        do {
            try await askOther(serverID)
            return try await store.other(serverID: serverID).api.call(operation)
        } catch {
            if !(error is CancellationError), !Task.isCancelled { store.forgetAnswer(serverID) }
            throw error
        }
    }

    /// What this repository's server offers.
    private var features: ServerFeatures {
        guard let serverID else { return store.features }
        return ServerFeatures(apiLevel: store.state.servers.first { $0.server.id == serverID }?.server.apiLevel)
    }

    /// A mark made on another server: the screens of the server in use can't
    /// tell its ids from their own, so they hear only that something changed.
    private func notify(_ change: LibraryChange) {
        events.notify(serverID == nil ? change : .unknown)
    }

    /// A change this device is making, whose echo is dropped; none for another server, which sends no events here.
    private func expect(_ echo: ExpectedEcho) -> UUID? {
        serverID == nil ? events.expect(echo) : nil
    }

    private func forget(_ echo: UUID?) {
        if let echo { events.forget(echo) }
    }

    /// GET /api/movies?tmdbId=: every copy of the movie this server has.
    func movies(tmdbID: Int) async throws -> [BrowseItem] {
        guard features.titlesByTMDB else { return [] }
        return try await call { try await $0.findMoviesByTMDB(query: .init(tmdbId: Int64(tmdbID))).ok.body.json }.items.map(\.browseItem)
    }

    /// GET /api/shows?tmdbId=: every copy of the show this server has.
    func shows(tmdbID: Int) async throws -> [BrowseItem] {
        guard features.titlesByTMDB else { return [] }
        return try await call { try await $0.findShowsByTMDB(query: .init(tmdbId: Int64(tmdbID))).ok.body.json }.items.map(\.browseItem)
    }

    /// From ``rowsAPILevel`` Home comes arranged: its rows in the person's
    /// order (`rows`), the fixed arrays empty. `rows` is left out when there
    /// are none (every row hidden, or nothing scanned): that is still an
    /// arranged Home. A reply with fixed rows and no `rows` keeps them, as
    /// older servers' do. From ``ServerFeatures/nextUp`` Continue watching
    /// also offers each show's next episode, in the same reply. From
    /// ``ServerFeatures/rowFormats`` the built-in rows' titles lead with what
    /// they hold (``ScreenRow/typeFirst``).
    func home() async throws -> HomeData {
        let arranged = features.rows
        // emptyRows: also the built-in rows this server has nothing for right
        // now, which Home fills from the other servers' titles; a server
        // before it ignores the ask and leaves them out, as before.
        let query = Operations.GetHome.Input.Query(arranged: arranged ? true : nil, emptyRows: arranged ? true : nil, nextUp: features.nextUp ? true : nil)
        var home = try await call { try await $0.getHome(query: query).ok.body.json }.model
        if features.rowFormats {
            home.rows = home.rows?.map { row in
                var row = row
                row.typeFirst = true
                return row
            }
        }
        if !arranged {
            home.rows = nil
        } else if home.rows == nil && home.continueWatching.isEmpty && home.recentlyAddedShows.isEmpty && home.recentlyAired.isEmpty
                    && home.recentlyAddedMovies.isEmpty && home.recentlyReleased.isEmpty {
            home.rows = []
        }
        return home
    }

    func libraries() async throws -> [Library] {
        try await call { try await $0.listLibraries().ok.body.json }.items
            .filter { $0._type == .movie || $0._type == .tv }.map(\.model)
    }

    func items(_ query: ItemQuery) async throws -> ItemPage {
        let parameters = Operations.ListLibraryItems.Input.Query(
            sort: query.sort.api,
            filter: query.filter.api,
            contentRating: query.contentRatings.isEmpty || !features.ratingFilter ? nil : query.contentRatings,
            genre: Mapping.nonBlank(query.genre),
            decade: query.decade.map(Int64.init),
            q: Mapping.nonBlank(query.text?.trimmingCharacters(in: .whitespacesAndNewlines)),
            limit: Int64(min(max(query.limit, 1), Self.maxPage)),
            offset: Int64(max(query.offset, 0))
        )
        let id = Int64(query.libraryID)
        return try await call { try await $0.listLibraryItems(path: .init(id: id), query: parameters).ok.body.json }.model
    }

    func show(id: Int) async throws -> ShowDetail {
        try await call { try await $0.getShow(path: .init(id: Int64(id))).ok.body.json }.model
    }

    func season(showID: Int, number: Int) async throws -> SeasonDetail {
        try await call { try await $0.getSeason(path: .init(id: Int64(showID), number: Int64(number))).ok.body.json }.model
    }

    func movie(id: Int) async throws -> MovieDetail {
        try await call { try await $0.getMovie(path: .init(id: Int64(id))).ok.body.json }.model
    }

    var offersRelated: Bool { features.related && (serverID != nil || store.currentCredential != nil) }

    /// Below ``ServerFeatures/related`` nothing is asked. Rows of a style
    /// this app doesn't draw, and rows with nothing in them, are left out.
    func relatedRows(_ title: RelatedTitle) async throws -> [ScreenRow] {
        guard offersRelated else { return [] }
        let reply = try await call { api in
            switch title {
            case .movie(let id): try await api.getMovieRelated(path: .init(id: Int64(id))).ok.body.json
            case .show(let id): try await api.getShowRelated(path: .init(id: Int64(id))).ok.body.json
            }
        }
        return reply.rows.compactMap(\.model)
    }

    /// GET /api/people/{personId}: their titles in this server's libraries.
    func person(id: Int) async throws -> PersonDetail {
        try await call { try await $0.getPerson(path: .init(personId: Int64(id))).ok.body.json }.model
    }

    /// PUT or DELETE /api/watch/{type}/{id}/hidden. Home hears it as a
    /// change to the title, as it hears a mark, and the server's echo is dropped.
    func setHiddenFromContinueWatching(_ kind: WatchKind, id: Int, hidden: Bool) async throws {
        let echo = expect(.watched(kind, ids: [id]))
        do {
            if hidden {
                let type: Operations.HideFromContinueWatching.Input.Path._TypePayload = kind == .movie ? .movie : .episode
                _ = try await call { try await $0.hideFromContinueWatching(path: .init(_type: type, id: Int64(id))).noContent }
            } else {
                let type: Operations.ShowInContinueWatching.Input.Path._TypePayload = kind == .movie ? .movie : .episode
                _ = try await call { try await $0.showInContinueWatching(path: .init(_type: type, id: Int64(id))).noContent }
            }
        } catch {
            forget(echo)
            throw error
        }
        notify(.watched(kind, ids: [id], watched: nil))
    }

    func search(_ text: String) async throws -> SearchResults {
        let q = String(text.trimmingCharacters(in: .whitespacesAndNewlines).prefix(Self.maxSearch))
        guard !q.isEmpty else { return SearchResults() }
        let r = try await call { try await $0.search(query: .init(q: q)).ok.body.json }
        return SearchResults(movies: r.movies.map(\.browseItem), shows: r.shows.map(\.browseItem), episodes: r.episodes.map(\.card))
    }

    /// GET /api/search on a server that isn't in use, through an API built
    /// for that server alone: its address, its token (``LocalStore/other(serverID:)``).
    /// First the server is asked, with no sign-in, which server it is
    /// (``RealServerRepository/askOther(_:)``), once while its answer
    /// stands: the sign-in goes only to an address where the remembered
    /// server answered. A 401 there forgets that sign-in and leaves the one
    /// in use alone.
    func search(_ text: String, serverID: String) async throws -> SearchResults {
        let q = String(text.trimmingCharacters(in: .whitespacesAndNewlines).prefix(Self.maxSearch))
        guard !q.isEmpty else { return SearchResults() }
        try await askOther(serverID)
        do {
            let r = try await store.other(serverID: serverID).api.call { try await $0.search(query: .init(q: q)).ok.body.json }
            return SearchResults(movies: r.movies.map(\.browseItem), shows: r.shows.map(\.browseItem), episodes: r.episodes.map(\.card))
        } catch {
            // Whatever answered a moment ago may not be there now: Try again asks it again first.
            if !(error is CancellationError), !Task.isCancelled { store.forgetAnswer(serverID) }
            throw error
        }
    }

    /// Asks a server that isn't in use which server it is, without
    /// searching it: its pictures go on loading with its sign-in.
    func askServer(_ serverID: String) async throws {
        try await askOther(serverID)
    }

    func answerStands(serverID: String) -> Bool {
        store.answered(serverID)
    }

    /// The visit to Search ended: the other servers' answers are forgotten,
    /// and each is asked again before its sign-in next goes to it.
    func searchVisitEnded() {
        store.forgetAnswers()
    }

    /// Each mark tells every listener what changed, and the server's echo of
    /// it is dropped (``ServerEvents/expect(_:)``), so every screen showing it
    /// loads once.
    func setWatched(_ kind: WatchKind, id: Int, watched: Bool) async throws {
        let echo = expect(.watched(kind, ids: [id]))
        let id64 = Int64(id)
        do {
            if watched {
                let type: Operations.MarkWatched.Input.Path._TypePayload = kind == .movie ? .movie : .episode
                _ = try await call { try await $0.markWatched(path: .init(_type: type, id: id64)).noContent }
            } else {
                let type: Operations.MarkUnwatched.Input.Path._TypePayload = kind == .movie ? .movie : .episode
                _ = try await call { try await $0.markUnwatched(path: .init(_type: type, id: id64)).noContent }
            }
        } catch {
            forget(echo)
            throw error
        }
        notify(.watched(kind, ids: [id], watched: watched))
    }

    func setSeasonWatched(showID: Int, season: Int, watched: Bool) async throws {
        let echo = expect(.episodes)
        do {
            try await markSeason(showID: showID, season: season, watched: watched)
        } catch {
            forget(echo)
            throw error
        }
        notify(.markedShow(id: showID, season: season, watched: watched))
    }

    /// One call for the whole show; a server without it gets one per season.
    func setShowWatched(showID: Int, watched: Bool) async throws {
        let id = Int64(showID)
        let echo = expect(.episodes)
        do {
            if watched {
                _ = try await call { try await $0.markShowWatched(path: .init(id: id)).noContent }
            } else {
                _ = try await call { try await $0.markShowUnwatched(path: .init(id: id)).noContent }
            }
        } catch let error as APIError where error.status == 404 || error.status == 405 {
            do {
                for season in try await show(id: showID).seasons {
                    _ = expect(.episodes)
                    try await markSeason(showID: showID, season: season.number, watched: watched)
                }
            } catch {
                forget(echo)
                throw error
            }
        } catch {
            forget(echo)
            throw error
        }
        notify(.markedShow(id: showID, season: nil, watched: watched))
    }

    private func markSeason(showID: Int, season: Int, watched: Bool) async throws {
        let path = Operations.MarkSeasonWatched.Input.Path(id: Int64(showID), number: Int64(season))
        if watched {
            _ = try await call { try await $0.markSeasonWatched(path: path).noContent }
        } else {
            _ = try await call { try await $0.markSeasonUnwatched(path: .init(id: path.id, number: path.number)).noContent }
        }
    }

    /// The file names its movie, or its episode and show; then the episode is
    /// found in its season. A file the server has not linked gets its show
    /// found by the title guessed from the file name, and the episode by its
    /// file in that season. Failing that, the guess itself.
    func playRequest(fileID: Int) async throws -> PlayRequest {
        let file = try await fileInfo(fileID)
        if let movieID = file.movieId {
            let movie = try await movie(id: Int(movieID))
            return PlayRequest(fileID: fileID, title: movie.title, subtitle: movie.year.map(String.init), backdropPath: movie.backdropPath, posterPath: movie.posterPath,
                               overview: Mapping.nonBlank(movie.overview), year: movie.year, contentRating: movie.contentRating, genres: movie.genres)
        }
        if let showID = file.showId, let number = file.seasonNumber {
            let detail = try await season(showID: Int(showID), number: Int(number))
            if let episode = detail.episodes.first(where: { file.episodeId == Int64($0.id) }) {
                return Self.episodeRequest(fileID: fileID, episode, showTitle: detail.showTitle, backdropPath: detail.showBackdropPath, posterPath: detail.season.posterPath, showID: Int(showID))
            }
        }
        let guess = file.parsed
        let title = Mapping.nonBlank(guess.title) ?? Mapping.fileName(file.relativePath)
        guard guess.kind == .episode, let season = guess.season.map(Int.init) else { return PlayRequest(fileID: fileID, title: title) }
        if let found = try await findEpisode(fileID: fileID, showTitle: guess.title, season: season) { return found }
        let code = guess.episodes?.first.map { episodeCode(season: season, episode: Int($0)) }
        let subtitle = [code, Mapping.nonBlank(guess.episodeTitle)].compactMap { $0 }.joined(separator: " · ")
        return PlayRequest(fileID: fileID, title: title, subtitle: subtitle.isEmpty ? nil : subtitle)
    }

    private func findEpisode(fileID: Int, showTitle: String, season: Int) async throws -> PlayRequest? {
        guard Mapping.nonBlank(showTitle) != nil else { return nil }
        let shows: [BrowseItem]
        do {
            shows = try await search(showTitle).shows
        } catch is APIError {
            return nil
        }
        for show in shows.prefix(Self.maxShowGuesses) {
            let detail: SeasonDetail
            do {
                detail = try await self.season(showID: show.id, number: season)
            } catch is APIError {
                continue
            }
            guard let episode = detail.episodes.first(where: { $0.versions.contains { $0.fileID == fileID } }) else { continue }
            return Self.episodeRequest(fileID: fileID, episode, showTitle: detail.showTitle, backdropPath: show.backdropPath, posterPath: show.posterPath, showID: show.id)
        }
        return nil
    }

    /// Plays `fileID` as `episode` of its show, named and pictured as the
    /// episode's page names it, with its description. `fileID` rather than the
    /// episode's first file, since a play link names one version.
    private static func episodeRequest(fileID: Int, _ episode: EpisodeDetail, showTitle: String, backdropPath: String?, posterPath: String?, showID: Int) -> PlayRequest {
        PlayRequest(
            fileID: fileID, title: showTitle,
            subtitle: episodeCodeAndTitle(season: episode.season, episode: episode.number, title: episode.title),
            backdropPath: backdropPath ?? episode.stillPath, stillPath: episode.stillPath, posterPath: posterPath, showID: showID, seasonNumber: episode.season,
            overview: Mapping.nonBlank(episode.overview)
        )
    }

    func filePage(fileID: Int) async throws -> FilePage? {
        let file = try await fileInfo(fileID)
        if let movieID = file.movieId { return .movie(id: Int(movieID)) }
        guard let showID = file.showId else { return nil }
        return .episode(showID: Int(showID), season: file.seasonNumber.map(Int.init), episode: file.episodeId.map(Int.init))
    }

    /// GET /api/files/{id}: what the server knows about a file.
    private func fileInfo(_ id: Int) async throws -> Components.Schemas.MediaFileDetail {
        try await call { try await $0.getFile(path: .init(id: Int64(id))).ok.body.json }
    }

    func imageURL(_ path: String?, size: ImageSize) -> URL? {
        if let serverID { return imageURL(path, size: size, serverID: serverID) }
        return Self.imageURL(path, size: size, base: store.current?.server.baseURL)
    }

    func imageURL(_ path: String?, size: ImageSize, serverID: String) -> URL? {
        Self.imageURL(path, size: size, base: store.state.servers.first { $0.server.id == serverID }?.server.baseURL)
    }

    private static func imageURL(_ path: String?, size: ImageSize, base: URL?) -> URL? {
        guard let p = Mapping.nonBlank(path?.trimmingCharacters(in: .whitespacesAndNewlines)), let base else { return nil }
        return URL(string: base.absoluteString + "/api/images/\(size.rawValue)" + (p.hasPrefix("/") ? p : "/" + p))
    }

    func changes() -> AsyncStream<Void> {
        events.changes()
    }

    func libraryChanges() -> AsyncStream<LibraryChange> {
        events.libraryChanges()
    }
}

/// A media file as GET /api/files/{id} describes it.
private extension ItemSort {
    var api: Operations.ListLibraryItems.Input.Query.SortPayload {
        switch self {
        case .title: .title
        case .added: .added
        case .year: .year
        case .rating: .rating
        case .released: .released
        case .runtime: .runtime
        case .aired: .aired
        }
    }
}

private extension ItemFilter {
    /// Nil for All, which sends no filter.
    var api: Operations.ListLibraryItems.Input.Query.FilterPayload? {
        switch self {
        case .all: nil
        case .continuing: .continuing
        case .ended: .ended
        case .fourK: ._4k
        case .hdr: .hdr
        case .unwatched: .unwatched
        }
    }
}
