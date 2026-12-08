import Foundation
import Observation
import WMMModel

/// A TV Shows or Movies grid: a title search, the filter
/// chips, the genre (and, for movies, decade) chips from the facets, a sort,
/// and the posters a page at a time.
@MainActor
@Observable
public final class LibraryModel {
    /// What the grid holds.
    public struct Grid: Hashable, Sendable {
        public var items: [BrowseItem]
        /// Items matching the query, across all pages.
        public var total: Int
        public var genres: [String]
        public var decades: [Int]
        /// The whole library's counts; nil from servers that do not send them.
        public var summary: LibrarySummary?
        public var letters: [LetterOffset]?
        public var genreCounts: [String: Int]?
        /// The first item held, after jumping directly to a letter.
        public var offset: Int
        /// The library's content ratings, for the rating filter; empty from servers below API level 34.
        public var contentRatings: [String]
        /// Titles per rating after the other filters.
        public var contentRatingCounts: [String: Int]?

        public init(items: [BrowseItem] = [], total: Int = 0, genres: [String] = [], decades: [Int] = [], summary: LibrarySummary? = nil, letters: [LetterOffset]? = nil, genreCounts: [String: Int]? = nil, offset: Int = 0,
                    contentRatings: [String] = [], contentRatingCounts: [String: Int]? = nil) {
            self.items = items
            self.total = total
            self.genres = genres
            self.decades = decades
            self.summary = summary
            self.letters = letters
            self.genreCounts = genreCounts
            self.offset = offset
            self.contentRatings = contentRatings
            self.contentRatingCounts = contentRatingCounts
        }

        /// A grid of `page`, from its first item.
        init(page: ItemPage) {
            self.init(items: page.items, total: page.total, genres: page.genres, decades: page.decades, summary: page.summary, letters: page.letters,
                      genreCounts: page.genreCounts, offset: page.offset, contentRatings: page.contentRatings, contentRatingCounts: page.contentRatingCounts)
        }

        public var hasMore: Bool { offset + items.count < total }
    }

    public static let pageSize = 100

    /// How a jump to a letter beyond the titles held loads them.
    public enum LetterJump: Sendable {
        /// A page from the letter's first title; the grid starts there (iPhone and iPad).
        case page
        /// Every title up to the letter's, and a page more, after those held:
        /// the grid keeps its start, so its rows stay where the whole list puts
        /// them and the titles before the letter are still there to go back to
        /// (Apple TV).
        case extend
    }
    /// The most a quiet reload asks for at once: a grid scrolled further is
    /// asked for in pieces, so a library above the server's limit of 1,000 a
    /// request keeps every title it showed.
    public static let reloadPageSize = 500
    /// Marked titles whose watched state is fetched one by one; more than this
    /// in one event, and the grid is loaded again.
    static let patchLimit = 20

    public let type: LibraryType
    public private(set) var state: Loadable<Grid> = .loading
    /// The server has no library of this type.
    public private(set) var noLibrary = false
    public private(set) var loadingMore = false
    /// Loading the next page failed; the grid offers Try again at its end.
    public private(set) var moreError: String?
    public private(set) var sort: ItemSort = .added
    public private(set) var filter: ItemFilter = .all
    public private(set) var genre: String?
    public private(set) var decade: Int?
    /// The content ratings the grid is narrowed to, in the library's order; empty for every rating.
    public private(set) var contentRatings: [String] = []
    /// The search field; the grid follows it a moment after typing stops.
    public private(set) var searchText = ""
    public private(set) var selectedLetter: String?
    public private(set) var scrollTargetID: Int?
    /// Changes on every jump, including a repeated tap on the same letter.
    public private(set) var scrollRequestID = 0
    /// Changes when the grid has loaded with a Home row's See all:
    /// the screen scrolls to the grid's heading, below the rows.
    public private(set) var gridJump = 0
    /// Home's See all was taken and its options chosen; the grid hasn't loaded with them yet.
    @ObservationIgnored private var browseLinkWaiting = false
    private var changingQuery = false
    public var message: String?
    public var notice: Notice?
    /// The library's rows in the person's order, above the grid;
    /// empty below ``rowsAPILevel``.
    public private(set) var rows: [ScreenRow] = []

    @ObservationIgnored private let library: any LibraryRepository
    @ObservationIgnored private let rowsRepository: (any RowsRepository)?
    @ObservationIgnored private let navigator: Navigator
    @ObservationIgnored private let pageSize: Int
    @ObservationIgnored private let debounce: Duration
    @ObservationIgnored private(set) var libraryID: Int?
    /// The search waiting out the debounce; tests await it.
    @ObservationIgnored private(set) var pendingSearch: Task<Void, Never>?
    @ObservationIgnored private let changes: ScreenChanges
    /// The grid's loads; a jump to a letter supersedes them too.
    @ObservationIgnored private let loads = LoadController<Grid>()
    @ObservationIgnored private let reloadPageSize: Int
    @ObservationIgnored private let letterJump: LetterJump
    /// Every other signed-in server's titles, merged into the grid (one card); nil with one server.
    public let merged: MergedGrid?
    /// Where the person's sort and filters are kept on this device (Apple
    /// TV); nil keeps nothing and the grid opens by date added.
    @ObservationIgnored private let choices: LibraryChoices?
    /// What the person chose here, as kept: a See all's sort and filters
    /// apply for its visit without changing it.
    @ObservationIgnored private var kept = KeptLibraryChoices()

    /// `libraryID` skips looking the library up (the Apple TV app knows it from Home).
    /// `rows` gives the screen the library's arranged rows above the grid.
    /// `letterJump` says how a jump past the titles held loads.
    /// With `oneCard`, the grid has every other signed-in server's titles too (``MergedGrid``).
    /// With `choices`, the grid opens with the sort and filters the person left it with on this device.
    public init(library: any LibraryRepository, navigator: Navigator, type: LibraryType, libraryID: Int? = nil, rows: (any RowsRepository)? = nil, pageSize: Int = LibraryModel.pageSize, debounce: Duration = .milliseconds(300),
                reloadPageSize: Int = LibraryModel.reloadPageSize, letterJump: LetterJump = .page, oneCard: OneCardContext? = nil, choices: LibraryChoices? = nil,
                now: @escaping @MainActor () -> Date = { Date() }) {
        merged = oneCard.flatMap { $0.applies ? MergedGrid(services: $0.services, type: type, pageSize: pageSize) : nil }
        changes = ScreenChanges(now: now)
        self.letterJump = letterJump
        self.reloadPageSize = reloadPageSize
        self.library = library
        self.rowsRepository = rows
        self.navigator = navigator
        self.type = type
        self.libraryID = libraryID
        self.pageSize = pageSize
        self.debounce = debounce
        self.choices = choices
        if let kept = choices?.kept(type) {
            self.kept = kept
            sort = ItemSort.options(for: type).contains(kept.sort) ? kept.sort : sort
            filter = ItemFilter.options(for: type).contains(kept.filter) ? kept.filter : .all
            genre = kept.genre
            decade = kept.decade
            contentRatings = kept.contentRatings
        }
    }

    /// Keeps a choice the person made, on this device (with `choices`):
    /// only what changed, so a See all's sort and filters aren't kept.
    private func remember(_ change: (inout KeptLibraryChoices) -> Void) {
        guard let choices else { return }
        change(&kept)
        choices.keep(kept, for: type)
    }

    // MARK: Wording

    public var title: String { type == .tv ? "TV Shows" : "Movies" }
    public var noun: String { type == .tv ? "show" : "movie" }
    public var searchPrompt: String { type == .tv ? "Search shows" : "Search movies" }
    public var filters: [ItemFilter] { ItemFilter.options(for: type) }
    public var sorts: [ItemSort] { ItemSort.options(for: type) }
    /// Decade chips are for movies on the iPhone's filter row.
    public var decades: [Int] { decades(includingShows: false) }

    /// The decade chips from the facets: for movies always, and for shows too
    /// where the filter row has the room for them (the iPad's)
    /// or a Decade menu takes them (Apple TV's).
    public func decades(includingShows: Bool) -> [Int] {
        type == .movie || includingShows ? state.value?.decades ?? [] : []
    }
    public var genres: [String] { state.value?.genres ?? [] }
    /// Exact totals supplied by the server; older servers leave unknown counts blank.
    public var genreCounts: [String: Int] { changingQuery ? [:] : state.value?.genreCounts ?? [:] }
    public var activeFilterCount: Int { (filter == .all ? 0 : 1) + (genre == nil ? 0 : 1) + (decade == nil ? 0 : 1) + (contentRatings.isEmpty ? 0 : 1) }
    /// The server's index of the title-sorted list; none while other
    /// servers' titles are in the grid, since its offsets are the server in use's alone.
    public var letters: [LetterOffset] { sort == .title && !changingQuery && !othersShown ? state.value?.letters ?? [] : [] }

    /// The grid's cards: the server in use's, with every other server's
    /// merged in where one card applies.
    public var gridItems: [BrowseItem] {
        guard let grid = state.value else { return [] }
        return merged?.items(own: grid.items, ownHasMore: grid.hasMore) ?? grid.items
    }

    /// Other servers' titles are in the grid.
    public var othersShown: Bool { merged?.feeds.values.contains { !$0.items.isEmpty } == true }

    /// Under the header's count, from other servers: still asking, one that
    /// didn't answer (with Try again), one that can't apply a filter.
    public var otherServersLine: String? { merged?.line }

    /// Try again on the server that didn't answer.
    public func retryOtherServer() async {
        guard let server = merged?.retryable else { return }
        await merged?.retry(server)
    }
    public var sortLabel: String { "Sort: \(sort.label)" }

    /// The Decade chip: "Decade", or the decade chosen ("1990s").
    public var decadeChipLabel: String { decade.map(decadeLabel) ?? "Decade" }

    /// Anything narrowing the grid: a filter, genre, decade or title search.
    public var isFiltered: Bool { filter != .all || genre != nil || decade != nil || !contentRatings.isEmpty || queryText != nil }

    /// "142 shows", the whole library, beside the title; "0 movies · 4 not
    /// matched yet" while files wait for a match.
    public var headerCount: String? {
        guard let grid = state.value, !noLibrary else { return nil }
        if let mergedCount { return mergedCount }
        guard let summary = grid.summary else { return plural(grid.total, noun) }
        return [plural(summary.items, noun), unmatchedCount(summary.unmatched)].compactMap { $0 }.joined(separator: " · ")
    }

    /// The whole library across servers while other servers are merged in:
    /// every server's titles added up, less those on two, "About" until
    /// every server has answered ("About 12 movies"). The header and the line
    /// over the grid both say it, so they agree: the line said the server in
    /// use's count alone ("10 movies") under a header of 12. No episode or
    /// unmatched counts: other servers' would count a shared show twice.
    private var mergedCount: String? {
        guard let grid = state.value, let merged, merged.applies, !merged.feeds.isEmpty || merged.counting else { return nil }
        let total = merged.total(own: grid.summary?.items ?? grid.total, ownItems: grid.items)
        return merged.counting ? "About \(plural(total, noun))" : plural(total, noun)
    }

    /// Over the grid: "16 shows · 312 episodes" for the whole library (every
    /// server's count with others merged in), or what matches: "3 shows in
    /// Sci-Fi", "1 movie from the 2010s".
    public var resultLine: String? {
        guard let grid = state.value, !noLibrary else { return nil }
        if !isFiltered, let mergedCount { return mergedCount }
        if !isFiltered, let summary = grid.summary {
            return [plural(summary.items, noun), summary.episodes > 0 ? plural(summary.episodes, "episode") : nil, unmatchedCount(summary.unmatched)]
                .compactMap { $0 }.joined(separator: " · ")
        }
        var total = grid.total
        if let merged, merged.applies { total = merged.total(own: grid.total, ownItems: grid.items) }
        var parts = [(merged?.counting == true ? "About " : "") + plural(total, noun)]
        if let genre { parts.append("in \(genre)") }
        if let decade { parts.append("from the \(decadeLabel(decade))") }
        if !contentRatings.isEmpty { parts.append("rated \(contentRatings.map(contentRatingName).joined(separator: " or "))") }
        if let text = queryText { parts.append("matching “\(text)”") }
        return parts.joined(separator: " ")
    }

    /// The empty grid's words: no library, nothing matching, or nothing yet.
    public var emptyMessage: (title: String, message: String) {
        if noLibrary {
            return (type == .tv ? "No TV library" : "No movie library", "This server has no \(title) library yet. Add one in the web app.")
        }
        if isFiltered { return ("Nothing matches", "No \(noun)s match these filters.") }
        return ("No \(noun)s yet", "When the server has scanned the library, its \(noun)s appear here.")
    }

    // MARK: Loading

    /// Loads the grid, then follows what changes until cancelled:
    /// another library's changes and scans
    /// are ignored, marks are drawn from the event (one request a title when
    /// the event doesn't say watched or not), and the grid is loaded again,
    /// in pieces, only when this library changed or a show's state can't be
    /// told otherwise. Coming back to it loads nothing unless something
    /// changed meanwhile (``ScreenChanges``). Each time it starts it takes a
    /// Home row's See all for this tab, if one is waiting: the grid loads
    /// from the top with its sort, then ``gridJump`` moves. A See all taken
    /// while the grid is on screen loads it again; one that was left before
    /// it loaded loads when the screen shows again.
    public func run() async {
        takeBrowseLink()
        if browseLinkWaiting, state.value != nil {
            await load(.change)
            changes.loaded()
            browseLinkLoaded()
        }
        await changes.run(
            subscribe: { merge(library.libraryChanges(), unknown: rowsRepository?.changes()) },
            hasContent: state.value != nil,
            load: { quiet in
                await load(quiet ? .quiet : .first)
                browseLinkLoaded()
            },
            apply: { changes in await apply(changes) }
        )
    }

    /// What `changes` mean for the grid and the rows above it.
    func apply(_ changes: [LibraryChange]) async {
        guard let grid = state.value, !noLibrary, let libraryID else { return await load(.quiet) }
        let own: WatchKind = type == .movie ? .movie : .episode
        let held = Set(grid.items.map(\.id))
        var reload = false
        var rowsChanged = false
        var marks: [Int: Bool] = [:]
        var fetchMovies: Set<Int> = []
        var fetchShows: Set<Int> = []
        for change in changes {
            switch change {
            case .unknown:
                reload = true
            case .library:
                reload = reload || change.touches(library: libraryID)
            case .scan, .scores:
                // The grid shows no scores.
                break
            case .watched(let kind, let ids, let watched):
                guard kind == own else { continue }
                rowsChanged = true
                if filter == .unwatched || kind == .episode {
                    // A show's state follows its episodes, which the grid can't tell
                    // apart; and Unwatched gains or loses titles.
                    reload = true
                } else if let watched {
                    for id in ids where held.contains(id) { marks[id] = watched }
                } else {
                    fetchMovies.formUnion(ids.filter(held.contains))
                }
            case .markedShow(let id, let season, let watched):
                guard type == .tv else { continue }
                rowsChanged = true
                if filter == .unwatched {
                    reload = true
                } else if season == nil {
                    if held.contains(id) { marks[id] = watched }
                } else if held.contains(id) {
                    fetchShows.insert(id)
                }
            }
        }
        if fetchMovies.count + fetchShows.count > Self.patchLimit { reload = true }
        if reload { return await load(.quiet) }
        let load = loads.current
        for id in fetchMovies {
            guard let movie = try? await library.movie(id: id) else { continue }
            marks[id] = movie.watched
        }
        for id in fetchShows {
            guard let show = try? await library.show(id: id) else { continue }
            marks[id] = show.allWatched
        }
        guard loads.isCurrent(load), !Task.isCancelled else { return }
        if !marks.isEmpty { patch(marks) }
        if rowsChanged, !rows.isEmpty, let fetched = await fetchRows(libraryID), loads.isCurrent(load) { rows = fetched }
    }

    /// Draws each title's watched mark as given; a mark ends its progress either way.
    private func patch(_ marks: [Int: Bool]) {
        guard var grid = state.value else { return }
        grid.items = grid.items.map { item in
            guard let watched = marks[item.id] else { return item }
            var copy = item
            copy.watched = watched
            copy.progress = nil
            return copy
        }
        if grid != state.value { state = .loaded(grid) }
    }

    // MARK: Rows

    /// The screen the rows are arranged on, once the library is known.
    public var screen: RowScreen? { libraryID.map(RowScreen.library) }

    /// The rows above the grid: none while a title search narrows the grid.
    public var shownRows: [ScreenRow] { queryText == nil && !noLibrary ? rows.filter { $0.style != .live && !$0.isEmpty } : [] }

    /// A title search narrows the grid, so the rows step aside.
    public var isSearching: Bool { queryText != nil }

    /// The grid's heading below the rows: "All movies", "All shows".
    public var allTitle: String { type == .tv ? "All shows" : "All movies" }

    /// Edit rows is offered: the server arranges rows and this library is known.
    public var canEditRows: Bool { rowsRepository?.available == true && libraryID != nil && !noLibrary }

    /// A row's See all: a list's page, or the grid below with the row's sort and filters.
    public func open(_ link: RowLink) async {
        switch link {
        case .list(let id):
            // A watchlist's page opens on this screen's kind of title.
            navigator.listOpenedOn = (id, type == .tv ? .tv : .movie)
            navigator.open(.mediaList(id: id))
        case .library:
            choose(link)
            await load(.change)
        }
    }

    /// What a row's See all card and heading link say;
    /// nil for a row without one. A library link opens the grid below.
    public func seeAll(_ row: ScreenRow) -> SeeAllWords? {
        SeeAllWords(row: row, libraryType: type)
    }

    /// The tab that shows this grid, whose Home See all it takes.
    private var tab: AppTab { type.tab }

    /// A library link's sort (when this library offers it) and filters, as the
    /// person's own choice: the filter All unless
    /// the link names one, the link's genre and decade, no title search.
    private func choose(_ link: RowLink) {
        guard case .library(_, let sort, let filter, let genre, let decade) = link else { return }
        self.sort = sort.flatMap { sorts.contains($0) ? $0 : nil } ?? self.sort
        self.filter = filter.flatMap { filters.contains($0) ? $0 : nil } ?? .all
        self.genre = genre
        self.decade = decade
        searchText = ""
        pendingSearch?.cancel()
    }

    /// Takes Home's See all for this tab, when there is one
    /// (``Navigator/takeBrowseLink(for:)``): its sort and filters are chosen
    /// now and the grid loads with them; then ``gridJump`` moves.
    private func takeBrowseLink() {
        guard let link = navigator.takeBrowseLink(for: tab), case .library = link else { return }
        choose(link)
        browseLinkWaiting = true
    }

    /// Home's See all was taken: the grid loaded with it, so the screen goes to it.
    private func browseLinkLoaded() {
        guard browseLinkWaiting, !Task.isCancelled else { return }
        browseLinkWaiting = false
        gridJump += 1
    }

    /// The library's rows; nil when they couldn't be read (the grid still
    /// works, and the rows come back with the next change or refresh).
    private func fetchRows(_ libraryID: Int) async -> [ScreenRow]? {
        guard let rowsRepository, rowsRepository.available else { return [] }
        return try? await rowsRepository.libraryRows(libraryID: libraryID)
    }

    public func retry() async {
        await load(.first)
        changes.loaded()
    }

    /// Pull to refresh: keeps the grid, and says why if it fails.
    public func refresh() async {
        await load(.quiet)
        changes.loaded()
    }

    public func setSort(_ sort: ItemSort) async {
        guard sort != self.sort else { return }
        self.sort = sort
        remember { $0.sort = sort }
        await load(.change)
    }

    public func setFilter(_ filter: ItemFilter) async {
        guard filter != self.filter else { return }
        self.filter = filter
        remember { $0.filter = filter }
        await load(.change)
    }

    /// The ratings the rating filter offers: the library's, from API level 34.
    public var ratingOptions: [String] { state.value?.contentRatings ?? [] }

    /// How many titles a rating has under the other filters; nil when the server doesn't say.
    public func ratingCount(_ rating: String) -> Int? {
        changingQuery ? nil : state.value?.contentRatingCounts?[rating]
    }

    /// A rating turned on or off in the rating filter; several may be on.
    public func setRating(_ rating: String, on: Bool) async {
        var chosen = contentRatings.filter { $0 != rating }
        if on { chosen.append(rating) }
        let order = ratingOptions
        chosen.sort { (order.firstIndex(of: $0) ?? .max) < (order.firstIndex(of: $1) ?? .max) }
        guard chosen != contentRatings else { return }
        contentRatings = chosen
        remember { $0.contentRatings = chosen }
        await load(.change)
    }

    /// Picking the selected genre again clears it.
    public func toggleGenre(_ genre: String) async {
        let chosen = self.genre == genre ? nil : genre
        self.genre = chosen
        remember { $0.genre = chosen }
        await load(.change)
    }

    /// Picking the selected decade again clears it.
    public func toggleDecade(_ decade: Int) async {
        let chosen = self.decade == decade ? nil : decade
        self.decade = chosen
        remember { $0.decade = chosen }
        await load(.change)
    }

    public func clearFilters() async {
        filter = .all
        genre = nil
        decade = nil
        contentRatings = []
        remember { $0 = KeptLibraryChoices(sort: $0.sort) }
        searchText = ""
        pendingSearch?.cancel()
        await load(.change)
    }

    /// The search field changed: the grid follows a moment after typing stops.
    public func setSearchText(_ text: String) {
        guard text != searchText else { return }
        let before = queryText
        searchText = text
        guard queryText != before else { return }
        pendingSearch?.cancel()
        changingQuery = true
        pendingSearch = Task { [weak self, debounce] in
            try? await Task.sleep(for: debounce)
            guard !Task.isCancelled else { return }
            await self?.load(.change)
        }
    }

    /// A poster came on screen: near the end, the next page loads.
    public func itemAppeared(_ item: BrowseItem) async {
        guard let grid = state.value else { return }
        if let merged, othersShown || !merged.feeds.isEmpty {
            // Near the end of what shows: a page more from whichever server holds the grid back.
            guard gridItems.suffix(12).contains(where: { $0.cardID == item.cardID }) else { return }
            await loadMore()
            await merged.loadMore(own: state.value?.items ?? grid.items, ownHasMore: state.value?.hasMore ?? false)
            return
        }
        guard grid.items.suffix(12).contains(where: { $0.id == item.id }) else { return }
        await loadMore()
    }

    /// Loads the next page, when there is one and nothing else is loading.
    public func loadMore() async {
        guard let grid = state.value, grid.hasMore, !changingQuery, !loadingMore, moreError == nil, let id = libraryID else { return }
        let load = loads.current
        loadingMore = true
        do {
            let page = try await library.items(query(id, offset: grid.offset + grid.items.count, limit: pageSize))
            guard loads.isCurrent(load), var current = state.value else { return }
            let known = Set(current.items.map(\.id))
            current.items += page.items.filter { !known.contains($0.id) }
            current.total = page.total
            current.genreCounts = page.genreCounts
            current.contentRatingCounts = page.contentRatingCounts ?? current.contentRatingCounts
            state = .loaded(current)
        } catch is CancellationError {
        } catch {
            if loads.isCurrent(load) { moreError = error.displayMessage }
        }
        if loads.isCurrent(load) { loadingMore = false }
    }

    /// The letter index over the grid (Apple TV's), when there is one.
    public var letterIndex: LetterIndex? {
        guard let grid = state.value else { return nil }
        return LetterIndex(letters: letters, total: grid.total)
    }

    /// Uses the server's whole-list offset, so letters outside the loaded page
    /// work too: as a page from the letter, or (``LetterJump/extend``) by
    /// loading the titles up to it after those held.
    public func jump(to letter: LetterOffset) async {
        guard sort == .title, let grid = state.value, let id = libraryID,
              letters.contains(letter), letter.offset >= 0, letter.offset < grid.total else { return }
        // Even an in-memory jump supersedes a pending page or another letter's request.
        let load = loads.supersede()
        loadingMore = false
        moreError = nil
        if letter.offset >= grid.offset && letter.offset < grid.offset + grid.items.count {
            selectedLetter = letter.letter
            scrollTargetID = grid.items[letter.offset - grid.offset].id
            scrollRequestID += 1
            return
        }
        loadingMore = true
        do {
            if letterJump == .extend && letter.offset > grid.offset {
                try await extend(grid, to: letter, libraryID: id, load: load)
            } else {
                let page = try await library.items(query(id, offset: letter.offset, limit: pageSize))
                guard loads.isCurrent(load) else { return }
                state = .loaded(Grid(page: page))
                selectedLetter = letter.letter
                scrollTargetID = page.items.first?.id
                scrollRequestID += 1
            }
        } catch is CancellationError {
        } catch {
            if loads.isCurrent(load) { message = error.displayMessage }
        }
        if loads.isCurrent(load) { loadingMore = false }
    }

    /// Loads the titles after those held up to `letter`'s first and a page
    /// more, then scrolls to it where the fresh index now puts it.
    private func extend(_ grid: Grid, to letter: LetterOffset, libraryID id: Int, load: LoadController<Grid>.Load) async throws {
        let start = grid.offset + grid.items.count
        let page = try await items(id, offset: start, count: letter.offset - start + pageSize)
        guard loads.isCurrent(load), var current = state.value else { return }
        let known = Set(current.items.map(\.id))
        current.items += page.items.filter { !known.contains($0.id) }
        current.total = page.total
        current.letters = page.letters ?? current.letters
        current.genreCounts = page.genreCounts ?? current.genreCounts
        state = .loaded(current)
        let offset = current.letters?.first { $0.letter == letter.letter }?.offset ?? letter.offset
        guard offset >= current.offset, offset < current.offset + current.items.count else { return }
        selectedLetter = letter.letter
        scrollTargetID = current.items[offset - current.offset].id
        scrollRequestID += 1
    }

    public func retryMore() async {
        moreError = nil
        await loadMore()
    }

    // MARK: Taps

    public func open(_ item: BrowseItem) {
        notice = navigator.open(item)
    }

    /// A row's episode card opens the episode's page.
    public func open(_ episode: EpisodeCard) {
        navigator.open(episode)
    }

    public func play(_ episode: EpisodeCard) {
        guard let request = episode.playRequest else { return }
        navigator.play(request)
    }

    public func resume(_ item: ContinueItem) {
        navigator.play(item.playRequest)
    }

    /// A mark from a row's card; the rows and grid follow from the mark's
    /// own notice (``apply(_:)``), as every screen showing it does.
    public func setWatched(_ target: WatchTarget, _ watched: Bool) async {
        message = await markWatched(target, watched, in: library)
    }

    /// A mark from a poster: drawn at once; its notice brings the rows.
    public func setWatched(_ item: BrowseItem, _ watched: Bool) async {
        guard let target = item.watchTarget else { return }
        message = await markWatched(target, watched, in: library, drawn: { patch([item.id: watched]) })
    }

    // MARK: Internals

    enum Reason {
        /// The first load, or Try again: a spinner, and an error page on failure.
        case first
        /// A new sort, filter or search: the grid stays until the new one arrives.
        case change
        /// The library changed, or pull to refresh: the grid stays, with as
        /// many items as it had, and a failure is a message.
        case quiet
    }

    private var queryText: String? {
        let t = searchText.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? nil : t
    }

    private func query(_ libraryID: Int, offset: Int, limit: Int) -> ItemQuery {
        ItemQuery(libraryID: libraryID, sort: sort, filter: filter, genre: genre, decade: decade, text: queryText, offset: offset, limit: limit, contentRatings: contentRatings)
    }

    /// A load still running when another starts is cancelled.
    func load(_ reason: Reason) async {
        await loads.run { [weak self] load in await self?.fetch(load, reason) }
    }

    private func fetch(_ load: LoadController<Grid>.Load, _ reason: Reason) async {
        loadingMore = false
        moreError = nil
        loads.begin(&state, quiet: reason != .first)
        if reason != .quiet {
            changingQuery = true
            selectedLetter = nil
            scrollTargetID = nil
        }
        let offset = reason == .quiet ? state.value?.offset ?? 0 : 0
        let limit = reason == .quiet ? max(pageSize, state.value?.items.count ?? 0) : pageSize
        // The rows load beside the grid (not for a new sort or filter, which leaves them as they are).
        var fetchedRows: [ScreenRow]?
        let result = await loads.fetch(load) { () async throws -> Grid? in
            guard let id = try await self.resolveLibrary() else { return nil }
            let rowsTask = reason == .change ? nil : Task { await self.fetchRows(id) }
            defer { rowsTask?.cancel() }
            let page = try await self.items(id, offset: offset, count: limit)
            fetchedRows = await rowsTask?.value
            return Grid(page: page)
        }
        guard let result else { return }
        changingQuery = false
        if let text = loads.quietFailure(result, quiet: reason == .quiet, over: state) {
            message = text
            return
        }
        switch result {
        case .loaded(let grid?):
            noLibrary = false
            state = .loaded(grid)
            if let fetchedRows { rows = fetchedRows }
            // The other servers' first pages, with the same sort and filters.
            if let merged, merged.applies, let id = libraryID {
                let asked = query(id, offset: 0, limit: pageSize)
                Task { await merged.start(asked) }
            }
        case .loaded(nil):
            noLibrary = true
            rows = []
            state = .loaded(Grid())
        case .failed(let text):
            state = .failed(text)
        case .loading:
            break
        }
    }

    /// `count` titles from `offset`, in requests of at most ``reloadPageSize``,
    /// as one page: the first request's facets, the last one's total.
    private func items(_ id: Int, offset: Int, count: Int) async throws -> ItemPage {
        var asked = min(count, reloadPageSize)
        var page = try await library.items(query(id, offset: offset, limit: asked))
        var fetched = page.items.count
        var last = fetched
        var known = Set(page.items.map(\.id))
        // A short page is the end, whatever the total said.
        while last == asked, fetched < count, offset + fetched < page.total {
            asked = min(count - fetched, reloadPageSize)
            let next = try await library.items(query(id, offset: offset + fetched, limit: asked))
            last = next.items.count
            fetched += last
            page.items += next.items.filter { known.insert($0.id).inserted }
            page.total = next.total
            page.genreCounts = next.genreCounts ?? page.genreCounts
        }
        return page
    }

    /// The library of this type: from the server's list, else from Home's IDs.
    private func resolveLibrary() async throws -> Int? {
        if let libraryID { return libraryID }
        var id = try await library.libraries().first { $0.type == type }?.id
        if id == nil {
            let home = try await library.home()
            id = type == .tv ? home.tvLibraryID : home.movieLibraryID
        }
        libraryID = id
        return id
    }
}
