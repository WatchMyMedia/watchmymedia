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
///
/// As the server does, each preview gives a check, and a start deletes only
/// what the preview with that check said goes: without a good one it is
/// refused (`delete-unchecked`). An app in ``unanswering`` doesn't answer,
/// so its titles are left out; a movie in ``titleFails`` is left out on its
/// own. `-fakesDeleteFails <list>` sets them in a debug build: an app's
/// name, a movie's id, or `check` for a start that finds its check
/// forgotten, as after the server restarted (``applyFails(_:)``).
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
    /// The apps that don't answer ("Radarr", "Radarr 4K", "Sonarr"): what they hold is left out.
    public var unanswering: Set<String> = []
    /// Movies whose own call fails, and why: each is left out on its own.
    public var titleFails: [Int: String] = [:]
    /// The next start finds no record of its check, as after a restart, and is refused.
    public var forgetsNextCheck = false
    /// Awaited by each preview, so a test can hold one while it looks at the sheet.
    public var previewWait: (@MainActor () async -> Void)?
    /// The next start's refusal, for tests of one the sheet can't bring about.
    public var refusesNextStart: APIError?
    /// Every mark sent, for tests.
    public private(set) var sent: [(BulkWatchAction, BulkTitles)] = []
    public private(set) var throughSent: [(episodeID: Int, preview: Bool)] = []
    /// Every start that went ahead, with the check it kept to.
    public private(set) var deletesStarted: [(BulkTitles, BulkDeleteChoices, String)] = []
    /// Every check a start sent, refused or not.
    public private(set) var checksSent: [String?] = []
    /// What each check's preview said goes, as the server keeps it.
    private var checks: [String: (titles: BulkTitles, plan: Plan)] = [:]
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
        await previewWait?()
        let plan = plan(titles)
        var apps: [BulkDeleteApp] = []
        for (name, group) in [("Radarr", plan.radarr), ("Radarr 4K", plan.radarr4K)] {
            let failed = plan.leftOut.count { $0.app == name && $0.error == nil }
            guard !group.isEmpty || failed > 0 else { continue }
            apps.append(BulkDeleteApp(connection: name, kind: .radarr, titles: group.count, files: group.count, sizeBytes: group.reduce(0) { $0 + $1.size },
                                      recycleBin: name == "Radarr" && failed == 0 ? "/data/recycle" : nil, recycleDays: name == "Radarr" && failed == 0 ? 7 : 0,
                                      unreachable: failed, error: failed > 0 ? Self.noAnswer : nil))
        }
        let failedShows = plan.leftOut.count { $0.app == "Sonarr" && $0.error == nil }
        if !plan.sonarr.isEmpty || failedShows > 0 {
            let shows = Set(plan.sonarr.map { $0.id / 1000 }).count
            apps.append(BulkDeleteApp(connection: "Sonarr", kind: .sonarr, titles: shows, files: plan.sonarr.count, sizeBytes: plan.sonarr.reduce(0) { $0 + $1.size },
                                      recycleBin: failedShows == 0 ? "/data/recycle" : nil, recycleDays: failedShows == 0 ? 7 : 0,
                                      unreachable: failedShows, error: failedShows > 0 ? Self.noAnswer : nil))
        }
        let going = plan.going
        let token = "check-\(nextToken())"
        checks[token] = (titles, plan)
        return BulkDeletePreview(
            movies: titles.movies.count { id in FakeData.movies.contains { $0.id == id } }, episodes: titles.episodes.count,
            files: going.count, sizeBytes: going.reduce(0) { $0 + $1.size }, apps: apps,
            keptFiles: plan.kept.count, kept: plan.kept.map { BulkKeptTitle(type: $0.movie == nil ? .episodes : .movie, title: $0.title, id: $0.id) },
            leftOut: plan.leftOut.map { out in
                BulkLeftOutTitle(type: out.item.movie == nil ? .episodes : .movie, title: out.item.title, id: out.item.id,
                                 connectionID: out.error == nil ? nil : Self.connectionID(out.app), connection: out.error == nil ? nil : out.app, error: out.error)
            },
            seerr: seerr,
            running: run?.isOver == false,
            check: token
        )
    }

    public func startDelete(_ titles: BulkTitles, choices: BulkDeleteChoices, check token: String?) async throws -> BulkDeleteRun {
        await FakeLatency.wait()
        try checkAdmin()
        try check(titles.count)
        checksSent.append(token)
        if wantsPassword { throw APIError(status: 403, message: "Enter your password again.", problemType: BulkProblem.confirmPassword) }
        if run?.isOver == false { throw APIError(status: 409, message: "A delete is already running.", problemType: BulkProblem.deleteRunning) }
        if let refusal = refusesNextStart {
            refusesNextStart = nil
            throw refusal
        }
        if forgetsNextCheck {
            forgetsNextCheck = false
            checks = [:]
        }
        guard let token, let checked = checks[token], Self.same(checked.titles, titles) else {
            throw APIError(status: 428, message: "Check what these delete again first.", problemType: BulkProblem.deleteUnchecked)
        }
        let plan = checked.plan
        // Nothing the check said goes: nothing starts, and the check stays.
        guard !plan.going.isEmpty else {
            throw APIError(status: 422, message: "None of these can be deleted now.", problemType: BulkProblem.deleteNothing)
        }
        checks[token] = nil
        deletesStarted.append((titles, choices, token))
        // A movie is a title of the run, a show's episodes one; those no app
        // manages are kept from the start, and those left out aren't there.
        let keptMovies = Set(plan.kept.compactMap(\.movie))
        let goingMovies = Set(plan.going.compactMap(\.movie))
        let keptShows = Set(plan.kept.filter { $0.movie == nil }.map(\.id))
        let goingShows = Set(plan.sonarr.map { $0.id / 1000 })
        let movieItems: [BulkDeleteRun.Item] = titles.movies.compactMap { id in
            guard keptMovies.contains(id) || goingMovies.contains(id) else { return nil }
            return BulkDeleteRun.Item(type: .movie, title: FakeData.movies.first { $0.id == id }?.title ?? "Movie", id: id, state: keptMovies.contains(id) ? .kept : .waiting)
        }
        let showItems: [BulkDeleteRun.Item] = Set(titles.episodes.map { $0 / 1000 }).sorted().compactMap { show in
            guard keptShows.contains(show) || goingShows.contains(show) else { return nil }
            return BulkDeleteRun.Item(type: .episodes, title: FakeData.show(id: show).title, id: show, episodes: titles.episodes.count { $0 / 1000 == show },
                                      state: keptShows.contains(show) ? .kept : .waiting)
        }
        let items = movieItems + showItems
        let started = BulkDeleteRun(id: "run-\(nextToken())", state: .running, titles: items.count { $0.state == .waiting }, movies: goingMovies.count,
                                    episodes: plan.sonarr.count, kept: items.count { $0.state == .kept }, items: items)
        run = started
        tell()
        running = Task { [weak self] in await self?.work(titles: titles) }
        return started
    }

    private func work(titles: BulkTitles) async {
        let steps = run?.items.indices.filter { run?.items[$0].state == .waiting } ?? []
        for index in steps {
            if var current = run, current.state == .running {
                current.items[index].state = .deleting
                run = current
            }
            if step > .zero { try? await Task.sleep(for: step) }
            guard var current = run, current.state == .running else { break }
            let item = current.items[index]
            current.items[index].state = .deleted
            if item.type == .movie, let movie = item.id {
                library.deletedMovies.insert(movie)
                current.files += 1
                current.sizeBytes += Self.movieSize(movie)
            } else if let show = item.id {
                let episodes = titles.episodes.filter { $0 / 1000 == show }
                library.deleted.formUnion(episodes)
                current.files += episodes.count
                current.sizeBytes += Int64(episodes.count) * Self.episodeSize
            }
            current.done += 1
            run = current
            library.changed(.library(id: item.type == .movie ? FakeData.movieLibrary : FakeData.tvLibrary))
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
        /// Left out, with the app that holds them: with no error the app
        /// itself didn't answer, with one only that title's call failed.
        /// A show's episodes are one, by the show's id.
        var leftOut: [(app: String, item: Item, error: String?)] = []

        var going: [Item] { radarr + radarr4K + sonarr }
    }

    static let episodeSize: Int64 = 2_400_000_000
    /// What the server says of an app that didn't answer.
    static let noAnswer = "it didn’t answer"

    static func movieSize(_ id: Int) -> Int64 {
        FakeData.movies.first { $0.id == id }?.quality == "4K" ? 7_800_000_000 : 4_100_000_000
    }

    static func connectionID(_ app: String) -> Int { app == "Radarr" ? 1 : app == "Radarr 4K" ? 2 : 3 }

    /// The same selection, whatever the order, as the server compares them.
    static func same(_ a: BulkTitles, _ b: BulkTitles) -> Bool {
        Set(a.movies) == Set(b.movies) && Set(a.shows) == Set(b.shows) && Set(a.episodes) == Set(b.episodes)
    }

    func plan(_ titles: BulkTitles) -> Plan {
        var plan = Plan()
        for id in titles.movies {
            guard let movie = FakeData.movies.first(where: { $0.id == id }) else { continue }
            let item = Item(id: id, title: movie.title, size: Self.movieSize(id), movie: id)
            let app = movie.quality == "4K" ? "Radarr 4K" : "Radarr"
            if id % 5 == 4 {
                plan.kept.append(item)
            } else if unanswering.contains(app) {
                plan.leftOut.append((app, item, nil))
            } else if let error = titleFails[id] {
                plan.leftOut.append((app, item, error))
            } else if app == "Radarr 4K" {
                plan.radarr4K.append(item)
            } else {
                plan.radarr.append(item)
            }
        }
        var keptShows: Set<Int> = []
        for id in titles.episodes {
            let show = id / 1000
            if !FakeData.sonarrShows.contains(show) {
                if keptShows.insert(show).inserted { plan.kept.append(Item(id: show, title: FakeData.show(id: show).title, size: 0)) }
            } else if unanswering.contains("Sonarr") {
                if keptShows.insert(show).inserted { plan.leftOut.append(("Sonarr", Item(id: show, title: FakeData.show(id: show).title, size: 0), nil)) }
            } else {
                plan.sonarr.append(Item(id: id, title: "", size: Self.episodeSize))
            }
        }
        return plan
    }

    /// `-fakesDeleteFails <list>`, comma separated: an app's name doesn't
    /// answer, a movie's id has its own call fail ("it no longer has it"),
    /// and `check` has the first start find its check forgotten.
    public func applyFails(_ arguments: [String]) {
        guard let i = arguments.firstIndex(of: "-fakesDeleteFails"), i + 1 < arguments.count else { return }
        for part in arguments[i + 1].split(separator: ",").map({ $0.trimmingCharacters(in: .whitespaces) }) where !part.isEmpty {
            if part == "check" {
                forgetsNextCheck = true
            } else if let id = Int(part) {
                titleFails[id] = "it no longer has it"
            } else {
                unanswering.insert(part)
            }
        }
    }
}
