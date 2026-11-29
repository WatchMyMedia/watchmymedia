import Foundation
import Testing
@testable import WMMFeatures
import WMMModel

/// More to watch, under the large card on Apple TV's Home: one card from
/// each row Home draws, in the person's order, never a title already on the
/// screen, eight at most, and a row that arrives late joins at the end.
@Suite struct MoreToWatchTests {
    // MARK: Titles

    private static func episode(_ show: Int, _ title: String, file: Int, position: Int = 600_000) -> ContinueItem {
        ContinueItem(kind: .episode, title: title, subtitle: "S02 E04 · Drift", fileID: file, showID: show, episodeID: file, season: 2, episode: 4,
                     positionMs: position, durationMs: 2_400_000)
    }

    private static func film(_ id: Int, _ title: String, watched: Bool = false, server: String? = nil) -> BrowseItem {
        var item = BrowseItem(kind: .movie, id: id, libraryID: 1, title: title, year: 2024, watched: watched, runtimeMin: 118)
        item.server = server
        return item
    }

    private static func show(_ id: Int, _ title: String, line: String? = nil, watched: Bool = false) -> BrowseItem {
        BrowseItem(kind: .show, id: id, libraryID: 2, title: title, year: 2023, subtitle: line, watched: watched, episodeCount: 12)
    }

    private static func aired(_ show: Int, _ title: String, id: Int, file: Bool = true, watched: Bool = false) -> EpisodeCard {
        EpisodeCard(episodeID: id, showID: show, showTitle: title, season: 4, episode: 1, title: "Return", airDate: "2026-10-29",
                    hasFile: file, fileID: file ? id : nil, isNew: true, watched: watched)
    }

    private let quiet = Self.episode(100, "The Quiet Meridian", file: 9101)
    private let harbor = Self.episode(101, "Harbor Lights", file: 9102)

    private var continuing: ScreenRow { ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [quiet, harbor]) }
    private var live: ScreenRow { ScreenRow(id: "live", style: .live, title: "Live TV") }
    private var shows: ScreenRow {
        ScreenRow(id: "recentlyAddedShows", style: .poster, title: "Recently added · TV Shows",
                  items: [Self.show(101, "Harbor Lights", line: "S03 E07 · added today"), Self.show(102, "Saltmarsh", line: "S01 E02 · added today")])
    }
    private var recentlyAired: ScreenRow {
        ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired · Episodes", episodes: [Self.aired(103, "Copperline", id: 300)])
    }
    private var movies: ScreenRow {
        ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Recently added · Movies", items: [Self.film(500, "Ninety Fathoms")])
    }
    private var weekend: ScreenRow {
        ScreenRow(id: "list:4", style: .poster, title: "Weekend list", subtitle: "3 of 10 · Yours", items: [Self.film(501, "Paper Moons")], listID: 4)
    }

    private static let channel = LiveChannel(id: "ch-71", number: "7.1", name: "KBAY")

    /// The rows under the lead, as Home splits them.
    private func split(_ rows: [ScreenRow], hero: Hero? = nil) -> (lead: HomeLead?, rows: [ScreenRow]) {
        HomeLead.split(rows, hero: hero)
    }

    // MARK: §8's cases

    @Test func rowsInThePersonsOrderGiveCardsInThatOrder() {
        let (lead, rows) = split([continuing, recentlyAired, movies, weekend])
        let cards = MoreToWatch.cards(lead: lead, rows: rows)
        #expect(cards.map(\.rowID) == ["continue", "recentlyAired", "recentlyAddedMovies", "list:4"])
        #expect(cards.map(\.label) == ["Continue watching", "Recently aired", "Recently added", "Weekend list"], "each card is labelled with its row's name")

        // Moved up in Edit rows, its card moves up; hidden, its row isn't drawn and gives none.
        let was = MoreToWatch.Places(rows: rows, cards: cards)
        let (_, edited) = split([continuing, weekend, movies])
        #expect(MoreToWatch.cards(lead: lead, rows: edited, after: was).map(\.rowID) == ["continue", "list:4", "recentlyAddedMovies"])
        let (_, hidden) = split([continuing, movies, weekend])
        #expect(MoreToWatch.cards(lead: lead, rows: hidden, after: was).map(\.rowID) == ["continue", "recentlyAddedMovies", "list:4"])
    }

    @Test func theLeadsTitleIsSkippedAndContinueWatchingGivesItsSecond() throws {
        let (lead, rows) = split([continuing, movies])
        #expect(lead == .resume(quiet))
        let first = try #require(MoreToWatch.cards(lead: lead, rows: rows).first)
        #expect(first.title == .continuing(harbor))
        #expect(first.name() == "Harbor Lights")
        #expect(first.line() == "S02 E04 · 30 min left")
        #expect(first.progress == harbor.progress)
    }

    @Test func aShowAlreadyShownIsSkippedAndItsRowGivesItsNextTitle() {
        // Harbor Lights is Continue watching's card, so Recently added gives Saltmarsh.
        let (lead, rows) = split([continuing, shows])
        let cards = MoreToWatch.cards(lead: lead, rows: rows)
        #expect(cards.map { $0.name() } == ["Harbor Lights", "Saltmarsh"])

        // The lead's show counts too, whichever episode: Recently aired's only card is the lead's show.
        let copperline = Self.episode(103, "Copperline", file: 9103)
        let (lead2, rows2) = split([ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [copperline]), recentlyAired, movies])
        #expect(MoreToWatch.cards(lead: lead2, rows: rows2).map(\.rowID) == ["recentlyAddedMovies"], "a row whose titles are all on screen gives none")
    }

    @Test func theSameTitleOnAnotherServerCountsOnceByItsTMDBId() {
        var here = Self.film(500, "Ninety Fathoms")
        here.tmdbID = 4242
        var there = Self.film(77, "Ninety Fathoms", server: "srv-cabin")
        there.tmdbID = 4242
        let rows = [ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Recently added · Movies", items: [here]),
                    ScreenRow(id: "recentlyReleased", style: .wide, title: "Recently released · Movies", items: [there, Self.film(78, "Low Orbit", server: "srv-cabin")])]
        #expect(MoreToWatch.cards(lead: nil, rows: rows).map { $0.name() } == ["Ninety Fathoms", "Low Orbit"])
    }

    @Test func aTitleNotInTheLibraryOrFinishedIsSkipped() {
        // A list row's titles are the library's own; an episode the library doesn't have says Not in library on its card.
        let missing = ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired · Episodes",
                                episodes: [Self.aired(103, "Copperline", id: 300, file: false), Self.aired(104, "Tidewater", id: 301)])
        let finished = ScreenRow(id: "list:4", style: .poster, title: "Weekend list",
                                 items: [Self.film(501, "Paper Moons", watched: true), Self.film(502, "Second Ascent")], listID: 4)
        let cards = MoreToWatch.cards(lead: nil, rows: [missing, finished])
        #expect(cards.map { $0.name() } == ["Tidewater", "Second Ascent"])

        let allWatched = ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired · Episodes", episodes: [Self.aired(103, "Copperline", id: 300, watched: true)])
        #expect(MoreToWatch.cards(lead: nil, rows: [allWatched]).isEmpty)
    }

    @Test func eightAtMostSoNineRowsGiveEight() {
        let nine = (1...9).map { n in
            ScreenRow(id: "list:\(n)", style: .poster, title: "List \(n)", items: [Self.film(600 + n, "Film \(n)")], listID: n)
        }
        let cards = MoreToWatch.cards(lead: nil, rows: nine)
        #expect(cards.count == 8)
        #expect(cards.last?.rowID == "list:8", "the ninth row is still a screen below")
    }

    @Test func nothingInProgressGivesNoContinueWatchingCard() {
        let hero = Hero(kind: .episode, kicker: "New episode · aired yesterday", title: "Harbor Lights", facts: "S03 E08 · Low Water · 49 min", overview: "", showID: 101, episodeID: 400)
        let (lead, rows) = split([shows, movies], hero: hero)
        #expect(lead == .pick(hero))
        let cards = MoreToWatch.cards(lead: lead, rows: rows)
        #expect(!cards.contains { $0.rowID == "continue" })
        #expect(cards.map { $0.name() } == ["Saltmarsh", "Ninety Fathoms"], "the pick's show isn't repeated either")
    }

    @Test func liveTVGivesACardOnlyWhereThisTVDrawsItsRow() {
        let home = HomeData(hero: nil, continueWatching: [], recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
                            totals: LibraryTotals(movies: 1, shows: 0, episodes: 0, files: 1, totalSizeBytes: 0), lastScannedAt: nil, movieLibraryID: 1, tvLibraryID: nil,
                            rows: [live, movies])
        let without = MoreToWatch.cards(lead: nil, rows: home.drawnRows(liveTV: false), channels: [Self.channel])
        #expect(without.map(\.rowID) == ["recentlyAddedMovies"])

        let with = MoreToWatch.cards(lead: nil, rows: home.drawnRows(liveTV: true), channels: [Self.channel])
        #expect(with.map(\.rowID) == ["live", "recentlyAddedMovies"])
        #expect(with[0].label == "On now")
        #expect(with[0].live)
        #expect(with[0].title == .channel(Self.channel))
        #expect(with[0].name() == "KBAY", "without listings, the channel")
        #expect(with[0].line() == "7.1 KBAY")
        #expect(MoreToWatch.cards(lead: nil, rows: [live], channels: [Self.channel], liveTitle: "Live TV").first?.label == "Live TV")

        #expect(MoreToWatch.cards(lead: nil, rows: home.drawnRows(liveTV: true), channels: []).map(\.rowID) == ["recentlyAddedMovies"],
                "no channels yet, no card")
    }

    @Test func aRowThatArrivesLateIsAppendedAndTheCardsBeforeItKeepTheirPlaces() {
        let (lead, early) = split([continuing, live, movies, weekend])
        let before = MoreToWatch.cards(lead: lead, rows: early, channels: [])
        #expect(before.map(\.rowID) == ["continue", "recentlyAddedMovies", "list:4"])

        // Live TV's channels arrive: its row is second, but its card joins at the end.
        let after = MoreToWatch.cards(lead: lead, rows: early, channels: [Self.channel], after: MoreToWatch.Places(rows: early, cards: before))
        #expect(after.map(\.rowID) == ["continue", "recentlyAddedMovies", "list:4", "live"])
        #expect(Array(after.prefix(3)) == before)

        // And so it stays.
        #expect(MoreToWatch.cards(lead: lead, rows: early, channels: [Self.channel], after: MoreToWatch.Places(rows: early, cards: after)) == after)
        // A fresh Home, with nothing kept, walks the person's order.
        #expect(MoreToWatch.cards(lead: lead, rows: early, channels: [Self.channel]).map(\.rowID) == ["continue", "live", "recentlyAddedMovies", "list:4"])
    }

    @Test func noRowsWithAnythingGiveNoCardsAndTheLeadStandsAlone() {
        #expect(MoreToWatch.cards(lead: .resume(quiet), rows: []).isEmpty)
        let (lead, rows) = split([ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [quiet])])
        #expect(lead == .resume(quiet))
        #expect(MoreToWatch.cards(lead: lead, rows: rows).isEmpty)
    }

    // MARK: What each card says

    @Test func eachCardSaysWhatItIs() throws {
        let today = try #require(ISO8601DateFormatter().date(from: "2026-10-30T12:00:00Z"))
        let cards = MoreToWatch.cards(lead: nil, rows: [shows, recentlyAired, movies,
            ScreenRow(id: "recentlyReleased", style: .wide, title: "Recently released · Movies",
                      items: [{ var f = Self.film(510, "Low Orbit"); f.releaseDate = "2026-11-21"; return f }()])])
        #expect(cards.map { $0.line(now: today) } == ["S03 E07 · added today", "S04 E01 · aired yesterday", "1 h 58 min · 2024", "Released Nov 21, 2026 · 1 h 58 min"])
        #expect(cards[0].accessibilityLabel(now: today) == "Recently added: Harbor Lights, S03 E07 · added today")
        #expect(Set(cards.map(\.id)).count == cards.count)
    }

    @Test func aChannelSaysWhatIsOnAndHowLongIsLeft() throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let programme = LiveProgramme(id: "p1", start: now.addingTimeInterval(-600), end: now.addingTimeInterval(18 * 60), title: "The Evening Report")
        var channel = Self.channel
        channel.now = programme
        let card = try #require(MoreToWatch.cards(lead: nil, rows: [live], channels: [channel]).first)
        #expect(card.name(now: now) == "The Evening Report")
        #expect(card.line(now: now) == "7.1 KBAY · 18 min left")
    }
}
