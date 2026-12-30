import Foundation
import WMMModel

/// Several titles at once on the fake server (API level 52, `-fakesSelect`).
/// Marks go to ``FakeLibraryRepository`` as the server keeps them, with an
/// Undo for a minute; adds go to ``FakeWatchlistsRepository``; a delete
/// runs one title every ``step``, as the server's background run does, and
/// deletes from the fake library as it goes.
///
/// The fake Radarr and Sonarr: 4K movies are in Radarr 4K, which has no
/// recycling bin; other movies in Radarr, with one; every fifth movie
/// (by id) and the episodes of shows Sonarr doesn't hold are managed by
/// neither, so they stay. Sonarr holds Harbor Lights and Copperline.
@MainActor
public final class FakeBulkRepository: BulkRepository {
    private let library: FakeLibraryRepository
    private let servers: FakeServerRepository?
    private let watchlists: FakeWatchlistsRepository?
    private let admin: Bool
    /// How long each title of a delete takes; tests set zero.
    public var step: Duration = .milliseconds(700)
    /// The password the fake takes again away from home, as for signing in.
    public var password = "password"
    /// The Seerr a delete tells, or nil for none.
    public var seerr: String? = "Seerr"
    /// Wants the password again before a delete: the fake admin is away from home and hasn't confirmed it.
    public var wantsPassword = false
    /// Every mark sent, for tests.
    public private(set) var sent: [(BulkWatchAction, BulkTitles)] = []
    public private(set) var throughSent: [(episodeID: Int, preview: Bool)] = []
    public private(set) var deletesStarted: [(BulkTitles, BulkDeleteChoices)] = []
    private var undos: [String: [WatchTarget: Bool?]] = [:]
    private var hides: [String: (targets: [WatchTarget], hidden: Bool)] = [:]
    private var listUndos: [String: (id: Int, added: [WatchlistKey])] = [:]
    private var tokens = 0
    private var run: BulkDeleteRun?
    private var running: Task<Void, Never>?
    private var listeners: [UUID: AsyncStream<Void>.Continuation] = [:]

    public init(library: FakeLibraryRepository, servers: FakeServerRepository?, watchlists: FakeWatchlistsRepository?, admin: Bool) {
        self.library = library
        self.servers = servers
        self.watchlists = watchlists
        self.admin = admin
    }

    /// Without a fake server (tests), the server takes several at once.
    public var available: Bool {
        servers.map { ServerFeatures(apiLevel: $0.current?.server.apiLevel).selectSeveral } ?? true
    }

    public func mark(_ action: BulkWatchAction, _ titles: BulkTitles) async throws -> BulkWatchResult {
        await FakeLatency.wait()
        try check(titles.count)
        sent.append((action, titles))
        let movies = titles.movies.map { WatchTarget.movie(id: $0) }
        let episodes = titles.episodes.map { WatchTarget.episode(id: $0) }
        switch action {
        case .watched, .unwatched:
            let watched = action == .watched
            let shows = titles.shows.map { WatchTarget.show(id: $0) }
            let targets = movies + episodes + shows
            let changed = changedCount(movies: titles.movies, episodes: titles.episodes, watched: watched) + titles.shows.count
            let token = nextToken()
            undos[token] = library.marks(for: targets)
            library.markAll(targets, watched: watched)
            if !titles.movies.isEmpty { library.changed(.watched(.movie, ids: titles.movies, watched: watched)) }
            if !titles.episodes.isEmpty { library.changed(.watched(.episode, ids: titles.episodes, watched: watched)) }
            for show in titles.shows { library.changed(.markedShow(id: show, season: nil, watched: watched)) }
            let showEpisodes = titles.shows.reduce(0) { total, id in total + FakeData.show(id: id).seasons.reduce(0) { $0 + $1.availableCount } }
            return BulkWatchResult(movies: titles.movies.count, shows: titles.shows.count, episodes: titles.episodes.count + showEpisodes,
                                   changed: changed, undo: changed > 0 ? token : nil)
        case .hide, .unhide:
            let targets = movies + episodes
            let token = nextToken()
            hides[token] = (targets, action == .hide)
            library.hideAll(targets, hidden: action == .hide)
            if !titles.movies.isEmpty { library.changed(.watched(.movie, ids: titles.movies, watched: nil)) }
            if !titles.episodes.isEmpty { library.changed(.watched(.episode, ids: titles.episodes, watched: nil)) }
            return BulkWatchResult(movies: titles.movies.count, episodes: titles.episodes.count, changed: targets.count,
                                   skipped: titles.shows.count, undo: targets.isEmpty ? nil : token)
        }
    }

    public func markThrough(episodeID: Int, showID: Int, season: Int, preview: Bool) async throws -> BulkWatchResult {
        await FakeLatency.wait()
        throughSent.append((episodeID, preview))
        let episodes = Self.through(episodeID: episodeID, showID: showID, season: season)
        guard !episodes.isEmpty else { throw APIError(status: 404, message: "Not found.") }
        let targets = episodes.map { WatchTarget.episode(id: $0.id) }
        let changed = episodes.filter { !library.isWatched(.episode(id: $0.id), base: $0.watched) }.count
        guard !preview else { return BulkWatchResult(episodes: episodes.count, changed: changed) }
        let token = nextToken()
        undos[token] = library.marks(for: targets)
        library.markAll(targets, watched: true)
        library.changed(.markedShow(id: showID, season: season, watched: true))
        return BulkWatchResult(episodes: episodes.count, changed: changed, undo: changed > 0 ? token : nil)
    }

    /// Mark watched up to here's episodes in the sample: the season's up to
    /// this one, and every earlier numbered season's, that aired or have a file.
    static func through(episodeID: Int, showID: Int, season: Int) -> [EpisodeDetail] {
        let show = FakeData.show(id: showID)
        guard season > 0 else {
            return FakeData.season(showID: showID, number: season).episodes.filter { $0.id == episodeID }
        }
        var found: [EpisodeDetail] = []
        for summary in show.seasons where summary.number > 0 && summary.number <= season {
            let episodes = FakeData.season(showID: showID, number: summary.number).episodes.filter { $0.aired || $0.hasFile }
            if summary.number < season {
                found += episodes
            } else {
                guard let here = episodes.first(where: { $0.id == episodeID }) else { return [] }
                found += episodes.filter { $0.number <= here.number }
            }
        }
        return found
    }

    public func undoMark(_ token: String) async throws -> BulkUndoResult {
        await FakeLatency.wait()
        if let before = undos.removeValue(forKey: token) {
            library.restore(before)
            library.changed(.unknown)
            return BulkUndoResult(restored: before.count)
        }
        if let hide = hides.removeValue(forKey: token) {
            library.hideAll(hide.targets, hidden: !hide.hidden)
            library.changed(.unknown)
            return BulkUndoResult(restored: hide.targets.count)
        }
        throw APIError(status: 410, message: "Too late to undo.", problemType: BulkProblem.undoExpired)
    }

    public func addToWatchlist(_ titles: [WatchlistTitle], listID: Int) async throws -> WatchlistBulkResult {
        guard let watchlists else { throw APIError(status: 404, message: "Not found.") }
        try check(titles.count)
        var changed = 0, already = 0
        var added: [WatchlistKey] = []
        var last: Watchlist?
        for title in titles {
            if watchlists.holding(title.key).contains(listID) {
                already += 1
                continue
            }
            last = try await watchlists.save(title, to: listID).watchlist
            added.append(title.key)
            changed += 1
        }
        let list = try await watchlists.watchlists(containing: nil).items.first { $0.id == listID } ?? last
        guard let list else { throw APIError(status: 404, message: "Not found.") }
        let token = nextToken()
        listUndos[token] = (listID, added)
        return WatchlistBulkResult(changed: changed, already: already, undo: changed > 0 ? token : nil, watchlist: list)
    }

    public func undoWatchlist(_ token: String) async throws -> BulkUndoResult {
        guard let watchlists, let undo = listUndos.removeValue(forKey: token) else {
            throw APIError(status: 410, message: "Too late to undo.", problemType: BulkProblem.undoExpired)
        }
        for key in undo.added { _ = try await watchlists.remove(key, from: undo.id) }
        return BulkUndoResult(restored: undo.added.count)
    }

    public func previewDelete(_ titles: BulkTitles) async throws -> BulkDeletePreview {
        await FakeLatency.wait()
        try checkAdmin()
        try check(titles.count)
        let plan = Self.plan(titles)
        var apps: [BulkDeleteApp] = []
        for (name, group) in [("Radarr", plan.radarr), ("Radarr 4K", plan.radarr4K)] where !group.isEmpty {
            apps.append(BulkDeleteApp(connection: name, kind: .radarr, titles: group.count, files: group.count, sizeBytes: group.reduce(0) { $0 + $1.size },
                                      recycleBin: name == "Radarr" ? "/data/recycle" : nil, recycleDays: name == "Radarr" ? 7 : 0))
        }
        if !plan.sonarr.isEmpty {
            let shows = Set(plan.sonarr.map { $0.id / 1000 }).count
            apps.append(BulkDeleteApp(connection: "Sonarr", kind: .sonarr, titles: shows, files: plan.sonarr.count, sizeBytes: plan.sonarr.reduce(0) { $0 + $1.size },
                                      recycleBin: "/data/recycle", recycleDays: 7))
        }
        let going = plan.radarr + plan.radarr4K + plan.sonarr
        return BulkDeletePreview(
            movies: titles.movies.count, episodes: titles.episodes.count,
            files: going.count, sizeBytes: going.reduce(0) { $0 + $1.size }, apps: apps,
            keptFiles: plan.kept.count, kept: plan.kept.map { BulkKeptTitle(type: $0.movie == nil ? .episodes : .movie, title: $0.title, id: $0.id) },
            seerr: seerr,
            running: run?.isOver == false
        )
    }

    public func startDelete(_ titles: BulkTitles, choices: BulkDeleteChoices) async throws -> BulkDeleteRun {
        await FakeLatency.wait()
        try checkAdmin()
        try check(titles.count)
        if wantsPassword { throw APIError(status: 403, message: "Enter your password again.", problemType: BulkProblem.confirmPassword) }
        if run?.isOver == false { throw APIError(status: 409, message: "A delete is already running.", problemType: BulkProblem.deleteRunning) }
        deletesStarted.append((titles, choices))
        let plan = Self.plan(titles)
        // A movie is a title of the run; a show's episodes are one.
        let showIDs = Set(titles.episodes.map { $0 / 1000 })
        let items = titles.movies.map { id in
            BulkDeleteRun.Item(type: .movie, title: FakeData.movies.first { $0.id == id }?.title ?? "Movie", id: id, state: .waiting)
        } + showIDs.sorted().map { show in
            BulkDeleteRun.Item(type: .episodes, title: FakeData.show(id: show).title, id: show, episodes: titles.episodes.filter { $0 / 1000 == show }.count, state: .waiting)
        }
        let started = BulkDeleteRun(id: "run-\(nextToken())", state: .running, titles: items.count, movies: titles.movies.count, episodes: titles.episodes.count, items: items)
        run = started
        tell()
        running = Task { [weak self] in await self?.work(plan, shows: showIDs.sorted(), titles: titles) }
        return started
    }

    private func work(_ plan: Plan, shows: [Int], titles: BulkTitles) async {
        let keptMovies = Set(plan.kept.compactMap(\.movie))
        var steps: [(movie: Int?, show: Int?)] = titles.movies.map { ($0, nil) }
        steps += shows.map { (nil, $0) }
        for (index, next) in steps.enumerated() {
            if var current = run, current.state == .running {
                current.items[index].state = .deleting
                run = current
            }
            if step > .zero { try? await Task.sleep(for: step) }
            guard var current = run, current.state == .running else { break }
            current.items[index].state = .deleted
            if let movie = next.movie {
                if keptMovies.contains(movie) {
                    current.kept += 1
                    current.items[index].state = .kept
                } else {
                    library.deletedMovies.insert(movie)
                    current.files += 1
                    current.sizeBytes += Self.movieSize(movie)
                }
            } else if let show = next.show {
                let episodes = titles.episodes.filter { $0 / 1000 == show }
                if FakeData.sonarrShows.contains(show) {
                    library.deleted.formUnion(episodes)
                    current.files += episodes.count
                    current.sizeBytes += Int64(episodes.count) * Self.episodeSize
                } else {
                    current.kept += 1
                    current.items[index].state = .kept
                }
            }
            current.done += 1
            run = current
            library.changed(.library(id: next.movie == nil ? FakeData.tvLibrary : FakeData.movieLibrary))
            tell()
        }
        guard var last = run else { return }
        last.state = last.state == .running && last.done == last.titles ? .finished : .stopped
        for i in last.items.indices where last.items[i].state == .waiting || last.items[i].state == .deleting { last.items[i].state = .stopped }
        run = last
        tell()
    }

    public func deleteRun() async throws -> BulkDeleteRun? {
        run
    }

    public func stopDelete() async throws -> BulkDeleteRun? {
        guard var current = run, !current.isOver else { return run }
        current.state = .stopping
        run = current
        tell()
        // The fake stops at once when it has no steps to wait out.
        if step == .zero {
            current.state = .stopped
            for i in current.items.indices where current.items[i].state == .waiting || current.items[i].state == .deleting { current.items[i].state = .stopped }
            run = current
            tell()
        }
        return run
    }

    public func confirmPassword(_ password: String) async throws {
        await FakeLatency.wait()
        guard password == self.password else { throw APIError(status: 401, message: "That password is wrong.") }
        wantsPassword = false
    }

    public func deleteChanges() -> AsyncStream<Void> {
        AsyncStream(bufferingPolicy: .bufferingNewest(1)) { continuation in
            let id = UUID()
            listeners[id] = continuation
            continuation.onTermination = { [weak self] _ in Task { @MainActor in self?.listeners[id] = nil } }
        }
    }

    /// Ends a run in progress at once, for tests.
    public func finishRun() async {
        await running?.value
    }

    private func tell() {
        for listener in listeners.values { listener.yield() }
    }

    private func nextToken() -> String {
        tokens += 1
        return "fake-\(tokens)"
    }

    private func check(_ count: Int) throws {
        guard count <= Selection<Int>.limit else {
            throw APIError(status: 422, message: "That is more than 500 at once.", problemType: BulkProblem.tooLarge)
        }
    }

    private func checkAdmin() throws {
        guard admin else { throw APIError(status: 403, message: "Only an admin can delete files.") }
    }

    private func changedCount(movies: [Int], episodes: [Int], watched: Bool) -> Int {
        let movieChanges = movies.filter { id in
            let base = FakeData.movies.first { $0.id == id }?.watched ?? false
            return library.isWatched(.movie(id: id), base: base) != watched
        }.count
        let episodeChanges = episodes.filter { id in
            let base = FakeData.season(showID: id / 1000, number: id % 1000 / 10).episodes.first { $0.id == id }?.watched ?? false
            return library.isWatched(.episode(id: id), base: base) != watched
        }.count
        return movieChanges + episodeChanges
    }

    // MARK: Who holds what

    struct Item {
        var id: Int
        var title: String
        var size: Int64
        var movie: Int?
    }

    struct Plan {
        var radarr: [Item] = []
        var radarr4K: [Item] = []
        var sonarr: [Item] = []
        var kept: [Item] = []
    }

    static let episodeSize: Int64 = 2_400_000_000

    static func movieSize(_ id: Int) -> Int64 {
        FakeData.movies.first { $0.id == id }?.quality == "4K" ? 7_800_000_000 : 4_100_000_000
    }

    static func plan(_ titles: BulkTitles) -> Plan {
        var plan = Plan()
        for id in titles.movies {
            guard let movie = FakeData.movies.first(where: { $0.id == id }) else { continue }
            let item = Item(id: id, title: movie.title, size: movieSize(id), movie: id)
            if id % 5 == 4 {
                plan.kept.append(item)
            } else if movie.quality == "4K" {
                plan.radarr4K.append(item)
            } else {
                plan.radarr.append(item)
            }
        }
        var keptShows: Set<Int> = []
        for id in titles.episodes {
            let show = id / 1000
            if FakeData.sonarrShows.contains(show) {
                plan.sonarr.append(Item(id: id, title: "", size: episodeSize))
            } else if keptShows.insert(show).inserted {
                plan.kept.append(Item(id: show, title: FakeData.show(id: show).title, size: 0))
            }
        }
        return plan
    }
}
