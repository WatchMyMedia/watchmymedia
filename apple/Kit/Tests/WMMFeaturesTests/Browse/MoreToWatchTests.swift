import Foundation
import Testing
@testable import WMMFeatures
import WMMModel

/// More to watch, under the large card on Apple TV's Home: one card from
/// each row Home draws, in the person's order, never a title already on the
/// screen, eight at most, and steady while Home's rows are. The cases are
/// the ones the Samsung, LG and Android TV apps run too.
@Suite struct MoreToWatchTests {
    // MARK: The shared cases

    @Test(arguments: SharedCases.shared.cases)
    func pickAsEveryTVAppPicks(_ shared: SharedCases.Case) {
        let cards = MoreToWatch.cards(lead: shared.lead.map(SharedCases.lead), rows: shared.rows.map(SharedCases.row),
                                      live: shared.live ? SharedCases.channel : nil, before: shared.before.map(SharedCases.strip))
        #expect(cards.map(SharedCases.expected) == shared.expected, "\(shared.name)")
    }

    @Test(arguments: SharedCases.shared.lines.cases)
    func sayWhatEachCardIsAsEveryTVAppSaysIt(_ shared: SharedCases.LineCase) throws {
        let lines = SharedCases.shared.lines
        let card = MoreToWatchCard(row: SharedCases.row(shared.row), label: "Row", title: SharedCases.title(shared.item, style: shared.row.style))
        // A clock's AM and PM can come after a narrow space; the cases write a plain one.
        let line = card.line(now: try lines.instant(), clock: try lines.clock()).replacingOccurrences(of: "\u{202F}", with: " ")
        #expect(line == shared.line, "\(shared.name)")
    }

    /// Beside the cases: what is left rounds up to the minute and the end is
    /// now plus what is left, as the web words it; a day added long ago has
    /// its year.
    @Test func timeLeftRoundsUpAndAnOldAdditionHasItsYear() throws {
        let lines = SharedCases.shared.lines
        let now = try lines.instant(), clock = try lines.clock()
        let plain = { (line: String) in line.replacingOccurrences(of: "\u{202F}", with: " ") }
        #expect(plain(leftAndEndsLine(remainingMs: 680_000, now: now, clock: clock)) == "12 min left · ends 8:23 PM")
        #expect(plain(leftAndEndsLine(remainingMs: 20_000, now: now, clock: clock)) == "1 min left · ends 8:12 PM")
        let lastYear = try #require(ISO8601DateFormatter().date(from: "2025-12-30T12:00:00Z"))
        #expect(formatAddedDay(lastYear, today: now, calendar: clock.calendar, locale: clock.locale) == "Dec 30, 2025")
        // An instant just after midnight in the line's time zone is that day, wherever the test runs.
        let early = try #require(ISO8601DateFormatter().date(from: "2026-11-29T00:05:00Z"))
        #expect(formatAddedDay(early, today: now, calendar: clock.calendar, locale: clock.locale) == "today")
    }

    @Test func theSharedCasesAreThere() throws {
        let file = try SharedCases.read()
        #expect(file.cases.count >= 16, "the cases file was found and read")
        #expect(file.lines.cases.count >= 10)
        #expect(Set(file.cases.map(\.name)).count == file.cases.count)
        #expect(try file.lines.instant().formatted(.iso8601.year().month().day()) == file.lines.today, "now is on the day the cases call today")
    }

    // MARK: On Apple TV's Home

    private static func episode(_ show: Int, _ title: String, file: Int, position: Int = 600_000) -> ContinueItem {
        ContinueItem(kind: .episode, title: title, subtitle: "S02 E04 · Drift", fileID: file, showID: show, episodeID: file, season: 2, episode: 4,
                     positionMs: position, durationMs: 2_400_000)
    }

    private static func film(_ id: Int, _ title: String, watched: Bool = false) -> BrowseItem {
        BrowseItem(kind: .movie, id: id, libraryID: 1, title: title, year: 2024, watched: watched, runtimeMin: 118)
    }

    private let quiet = Self.episode(100, "The Quiet Meridian", file: 9101)
    private let harbor = Self.episode(101, "Harbor Lights", file: 9102)
    private let copperline = Self.episode(103, "Copperline", file: 9103)

    private func continuing(_ items: [ContinueItem]) -> ScreenRow {
        ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: items)
    }

    private var live: ScreenRow { ScreenRow(id: "live", style: .live, title: "Live TV") }
    private var movies: ScreenRow {
        ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Recently added · Movies", items: [Self.film(500, "Ninety Fathoms")])
    }
    private var weekend: ScreenRow {
        ScreenRow(id: "list:4", style: .poster, title: "Weekend list", subtitle: "3 of 10 · Yours", items: [Self.film(501, "Paper Moons")], listID: 4)
    }

    private static let channel = LiveChannel(id: "ch-71", number: "7.1", name: "KBAY")

    /// Apple TV's Home: it looks at More to watch again whenever Home
    /// changes, from the rows the server sent, and keeps the strip it drew.
    private struct Home {
        var strip: MoreToWatch.Strip?

        /// The strip from Home's `rows` (as the server sends them), with Live TV's `channel` once it is drawn.
        mutating func look(_ rows: [ScreenRow], hero: Hero? = nil, live channel: LiveChannel? = nil) -> [MoreToWatchCard] {
            let home = HomeData(hero: hero, continueWatching: [], recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
                                totals: LibraryTotals(movies: 1, shows: 0, episodes: 0, files: 1, totalSizeBytes: 0), lastScannedAt: nil, movieLibraryID: 1,
                                tvLibraryID: nil, rows: rows)
            let lead = HomeLead.split(home.drawnRows(liveTV: channel != nil), hero: hero).lead
            let cards = MoreToWatch.cards(lead: lead, rows: home.moreToWatchRows, live: channel, before: strip)
            strip = MoreToWatch.Strip(rows: home.moreToWatchRows, cards: cards)
            return cards
        }
    }

    @Test func eachCardIsLabelledWithItsRowsName() {
        var home = Home()
        let cards = home.look([continuing([quiet, harbor]), movies, weekend])
        #expect(cards.map(\.rowID) == ["continue", "recentlyAddedMovies", "list:4"])
        #expect(cards.map(\.label) == ["Continue watching", "Recently added", "Weekend list"])
        #expect(cards.first?.title == .continuing(harbor), "the lead is Continue watching's first, so its card is the second")
    }

    /// The review of 2026-11-29: once a second title was started, Continue
    /// watching's row came back and its card went to the end of the strip.
    @Test func continueWatchingComingBackTakesItsPlaceFirst() {
        var home = Home()
        #expect(home.look([continuing([quiet]), movies, weekend]).map(\.rowID) == ["recentlyAddedMovies", "list:4"], "the lead's row has nothing else")

        // A second title started: the server sends the row with both.
        let after = home.look([continuing([harbor, quiet]), movies, weekend])
        #expect(after.map(\.rowID) == ["continue", "recentlyAddedMovies", "list:4"])
        #expect(after.first?.title == .continuing(quiet))
        #expect(home.look([continuing([harbor, quiet]), movies, weekend]) == after, "and so it stays")
    }

    @Test func aRowAddedOrHiddenInEditRowsStartsTheStripAgainInThePersonsOrder() {
        var home = Home()
        _ = home.look([continuing([quiet, harbor]), movies])
        #expect(home.look([continuing([quiet, harbor]), weekend, movies]).map(\.rowID) == ["continue", "list:4", "recentlyAddedMovies"])
        #expect(home.look([continuing([quiet, harbor]), movies]).map(\.rowID) == ["continue", "recentlyAddedMovies"])
    }

    @Test func liveTVsCardJoinsAtTheEndOnceItsChannelsArriveAndStaysThere() {
        let rows = [continuing([quiet, harbor]), live, movies, weekend]
        var home = Home()
        let early = home.look(rows)
        #expect(early.map(\.rowID) == ["continue", "recentlyAddedMovies", "list:4"])

        let after = home.look(rows, live: Self.channel)
        #expect(after.map(\.rowID) == ["continue", "recentlyAddedMovies", "list:4", "live"])
        #expect(Array(after.prefix(3)) == early)
        #expect(home.look(rows, live: Self.channel) == after, "and so it stays")
        var fresh = Home()
        #expect(fresh.look(rows, live: Self.channel).map(\.rowID) == ["continue", "live", "recentlyAddedMovies", "list:4"], "a fresh Home walks the person's order")
    }

    @Test func liveTVsCardIsItsFirstChannelUnderItsRowsName() throws {
        let card = try #require(MoreToWatch.cards(lead: nil, rows: [live], live: Self.channel, liveTitle: liveRowTitle(nil)).first)
        #expect(card.label == "Live TV")
        #expect(card.live)
        #expect(card.title == .channel(Self.channel))
        #expect(card.name() == "KBAY", "without listings, the channel")
        #expect(card.line() == "7.1 KBAY")
        let listings = LiveTVCapabilities(enabled: true, allowed: true, playback: true, guide: true)
        #expect(liveRowTitle(listings) == "On now")
        #expect(MoreToWatch.cards(lead: nil, rows: [live]).isEmpty, "no channel yet, no card")
    }

    @Test func aRowWhoseOnlyTitleLeadsGivesNone() {
        var home = Home()
        #expect(home.look([continuing([quiet])]).isEmpty)
        let rows = [continuing([copperline]),
                    ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired · Episodes",
                              episodes: [EpisodeCard(episodeID: 300, showID: 103, showTitle: "Copperline", season: 4, episode: 1, title: "Return", hasFile: true, fileID: 300, isNew: true)]),
                    movies]
        #expect(home.look(rows).map(\.rowID) == ["recentlyAddedMovies"], "the lead's show, whichever episode")
    }

    @Test func aChannelSaysWhatIsOnAndHowLongIsLeft() throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        var channel = Self.channel
        channel.now = LiveProgramme(id: "p1", start: now.addingTimeInterval(-600), end: now.addingTimeInterval(18 * 60), title: "The Evening Report")
        let card = try #require(MoreToWatch.cards(lead: nil, rows: [live], live: channel).first)
        #expect(card.name(now: now) == "The Evening Report")
        #expect(card.line(now: now) == "7.1 KBAY · 18 min left")
    }
}

/// `web/src/lib/moreToWatch.cases.json`, read from the repository, and its
/// neutral shape in the Kit's types: the server the app is on is no server
/// (nil), another is its name; a title is `type:id@server`.
enum SharedCases {
    struct File: Decodable, Sendable {
        var server: String
        var cases: [Case]
        var lines: Lines
    }

    struct Lines: Decodable, Sendable {
        var today: String
        var now: String
        var timeZone: String
        var locale: String
        var cases: [LineCase]

        func instant() throws -> Date {
            try #require(ISO8601DateFormatter().date(from: now))
        }

        func clock() throws -> LiveClock {
            var calendar = Calendar(identifier: .gregorian)
            calendar.timeZone = try #require(TimeZone(identifier: timeZone))
            return LiveClock(locale: Locale(identifier: locale), calendar: calendar)
        }
    }

    struct LineCase: Decodable, Sendable, CustomTestStringConvertible {
        var name: String
        var row: Row
        var item: Item
        var line: String
        var testDescription: String { name }
    }

    struct Case: Decodable, Sendable, CustomTestStringConvertible {
        var name: String
        var lead: Lead?
        var live: Bool
        var before: Before?
        var rows: [Row]
        var expected: [Card]
        var testDescription: String { name }
    }

    struct Lead: Decodable, Sendable {
        var from: String
        var type: String
        var movieId: Int?
        var showId: Int?
        var tmdbId: Int?
        var server: String?
    }

    struct Row: Decodable, Sendable {
        var id: String
        var style: String
        var sort: String?
        var list: Bool?
        var items: [Item]?
    }

    struct Item: Decodable, Sendable {
        var type: String?
        var id: Int?
        var movieId: Int?
        var showId: Int?
        var tmdbId: Int?
        var showTmdbId: Int?
        var hasFile: Bool?
        var watched: Bool?
        var progress: Double?
        var server: String?
        var newEpisodeCount: Int?
        var subtitle: String?
        var runtimeMin: Int?
        var releaseDate: String?
        var year: Int?
        var seasonCount: Int?
        var seasonNumber: Int?
        var episodeNumber: Int?
        var airDate: String?
        var durationMs: Int?
        var positionMs: Int?
        var addedAt: Date?
    }

    struct Before: Decodable, Sendable {
        var rows: [String]
        var cards: [Card]
    }

    struct Card: Decodable, Sendable, Hashable, CustomStringConvertible {
        var row: String
        var title: String
        var description: String { "\(row) \(title)" }
    }

    /// The file, found from this one up to the repository.
    static func read() throws -> File {
        var folder = URL(filePath: #filePath).deletingLastPathComponent()
        while folder.pathComponents.count > 1 {
            let file = folder.appending(path: "web/src/lib/moreToWatch.cases.json")
            if FileManager.default.fileExists(atPath: file.path()) {
                let decoder = JSONDecoder()
                decoder.dateDecodingStrategy = .iso8601
                return try decoder.decode(File.self, from: Data(contentsOf: file))
            }
            folder.deleteLastPathComponent()
        }
        throw CocoaError(.fileNoSuchFile)
    }

    /// Read once, for `@Test(arguments:)`; ``MoreToWatchTests/theSharedCasesAreThere()`` fails when it can't be.
    static let shared: File = (try? read()) ?? File(server: "", cases: [], lines: Lines(today: "", now: "", timeZone: "UTC", locale: "en_US", cases: []))

    private static var here: String { shared.server }

    private static func server(_ name: String?) -> String? { name == nil || name == here ? nil : name }

    static let channel = LiveChannel(id: "ch-live", number: "7.1", name: "KBAY")

    static func lead(_ lead: Lead) -> HomeLead {
        if lead.from == "pick" {
            return .pick(Hero(kind: lead.type == "movie" ? .movie : .episode, kicker: "", title: "Pick", facts: "", overview: "",
                              showID: lead.showId, movieID: lead.movieId))
        }
        var item = ContinueItem(kind: lead.type == "movie" ? .movie : .episode, title: "Lead", fileID: 1, movieID: lead.movieId, showID: lead.showId,
                                positionMs: 600_000, durationMs: 2_400_000, tmdbID: lead.tmdbId)
        item.server = server(lead.server)
        return .resume(item)
    }

    static func row(_ row: Row) -> ScreenRow {
        let items = row.items ?? []
        let link: RowLink? = row.sort == "released" ? .library(id: 1, sort: .released, filter: nil, genre: nil, decade: nil) : nil
        let listID = row.list == true ? 3 : nil
        switch row.style {
        case "continue":
            return ScreenRow(id: row.id, style: .continue, title: continueWatchingTitle,
                             continueItems: items.enumerated().map { n, item in continuing(item, file: 1000 + n) }, seeAll: link, listID: listID)
        case "episode":
            return ScreenRow(id: row.id, style: .episode, title: "Recently aired · Episodes",
                             episodes: items.enumerated().map { n, item in episode(item, id: 2000 + n) }, seeAll: link, listID: listID)
        case "live":
            return ScreenRow(id: row.id, style: .live, title: "Live TV")
        default:
            return ScreenRow(id: row.id, style: row.style == "wide" ? .wide : .poster, title: "\(row.id) · Library", items: items.map(browse),
                             seeAll: link, listID: listID)
        }
    }

    /// The title a line case's item is, by its row's style.
    static func title(_ item: Item, style: String) -> MoreToWatchCard.Title {
        switch style {
        case "continue": .continuing(continuing(item, file: 1000))
        case "episode": .episode(episode(item, id: 2000))
        default: .item(browse(item))
        }
    }

    private static func continuing(_ item: Item, file: Int) -> ContinueItem {
        let movie = item.type == "movie"
        var card = ContinueItem(kind: movie ? .movie : .episode, title: "Title", fileID: file, movieID: item.movieId, showID: item.showId,
                                season: item.seasonNumber ?? (movie ? nil : 1), episode: item.episodeNumber ?? (movie ? nil : 1),
                                positionMs: item.positionMs ?? 600_000, durationMs: item.durationMs ?? 2_400_000, tmdbID: item.tmdbId)
        card.server = server(item.server)
        return card
    }

    private static func episode(_ item: Item, id: Int) -> EpisodeCard {
        var card = EpisodeCard(episodeID: id, showID: item.showId ?? 0, showTitle: "Show", season: item.seasonNumber ?? 1, episode: item.episodeNumber ?? 1,
                               title: "Episode", airDate: item.airDate, hasFile: item.hasFile ?? true, fileID: item.hasFile == false ? nil : id, isNew: false,
                               watched: item.watched ?? false, showTMDBID: item.showTmdbId, runtimeMin: item.runtimeMin)
        card.server = server(item.server)
        return card
    }

    private static func browse(_ item: Item) -> BrowseItem {
        let kind: ItemKind = switch item.type ?? "" { case "movie": .movie; case "show": .show; default: .unmatched }
        var card = BrowseItem(kind: kind, id: item.id ?? 0, libraryID: 1, title: "Title", year: item.year, subtitle: item.subtitle, watched: item.watched ?? false,
                              progress: item.progress, runtimeMin: item.runtimeMin, releaseDate: item.releaseDate, tmdbID: item.tmdbId,
                              newEpisodeCount: item.newEpisodeCount, seasonCount: item.seasonCount, addedAt: item.addedAt)
        card.server = server(item.server)
        return card
    }

    static func strip(_ before: Before) -> MoreToWatch.Strip {
        MoreToWatch.Strip(rowIDs: before.rows, cards: before.cards.map { card in
            MoreToWatch.Strip.Card(row: card.row, title: titleKeys(card.title))
        })
    }

    /// `show:3@lakeside` as the Kit keys a title.
    private static func titleKeys(_ title: String) -> Set<String> {
        guard let colon = title.firstIndex(of: ":"), let at = title.firstIndex(of: "@"), let id = Int(title[title.index(after: colon)..<at]) else { return [] }
        let kind = String(title[..<colon])
        return titleIdentity(kind: kind == "file" ? "unmatched" : kind, id: id, tmdbID: nil, server: server(String(title[title.index(after: at)...])))
    }

    /// A card as the cases name it.
    static func expected(_ card: MoreToWatchCard) -> Card {
        let title: String = switch card.title {
        case .continuing(let item): item.kind == .movie ? named("movie", item.movieID, item.server) : named("show", item.showID, item.server)
        case .item(let item): named(item.kind == .unmatched ? "file" : item.kind.rawValue, item.id, item.server)
        case .episode(let episode): named("show", episode.showID, episode.server)
        case .channel: "live"
        }
        return Card(row: card.rowID, title: title)
    }

    private static func named(_ type: String, _ id: Int?, _ server: String?) -> String {
        "\(type):\(id.map(String.init) ?? "?")@\(server ?? here)"
    }
}
