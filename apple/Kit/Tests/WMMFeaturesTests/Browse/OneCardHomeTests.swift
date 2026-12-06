import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Home's rows and Continue watching filled from every server, and the Top Shelf's (one card). On the fakes: Living room server in use, Cabin server with a
/// library of its own (Harbor Lights and Ninety Fathoms on both, The Harbor
/// Choir only there), and Den server, which doesn't answer.
@MainActor
@Suite struct OneCardHomeTests {
    let services = AppServices.fake(several: true, redesign: true)
    let navigator = Navigator()
    let defaults = UserDefaults(suiteName: "one-card-\(UUID().uuidString)")!
    var oneCard: OneCardContext { OneCardContext(services: services, choices: CopyChoices(defaults: defaults)) }
    private let cabin = FakeServers.cabin.id
    private let den = FakeServers.den.id

    init() { FakeLatency.duration = .zero }

    /// Held still, so every server answers "within a second" of the server
    /// in use's Home however busy the runner is, and is merged in order.
    private let clock: @MainActor () -> ContinuousClock.Instant = { [start = ContinuousClock.now] in start }

    private func home() async -> HomeModel {
        let model = HomeModel(library: services.library, auth: services.auth, navigator: navigator, rows: services.rows, servers: services.servers, oneCard: oneCard, clock: clock)
        await model.retry()
        return model
    }

    private func row(_ model: HomeModel, _ id: String) -> ScreenRow? {
        guard let home = model.state.value else { return nil }
        return home.rows?.first { $0.id == id } ?? MergedHomeRow(rawValue: id).flatMap { home.cards($0) }
    }

    @Test func aCardsLineRedrawsWhenTheServerInUseTurnsOutToHaveItToo() async throws {
        // The lookup of what the server in use has lands after the card is on screen.
        let library = TestLibrary()
        let (gate, open) = AsyncStream.makeStream(of: Void.self)
        library.tmdbGate = { for await _ in gate { return } }
        let model = HomeModel(library: library, auth: services.auth, navigator: navigator, rows: services.rows, servers: services.servers, oneCard: oneCard, clock: clock)
        let loading = Task { await model.retry() }
        #expect(await eventually { row(model, "continue")?.continueItems.contains { $0.title == "Ninety Fathoms" && $0.server == cabin } == true })
        let fathoms = try #require(row(model, "continue")?.continueItems.first { $0.title == "Ninety Fathoms" })
        let redrawn = Flag()
        let line = withObservationTracking { model.whereLine(fathoms) } onChange: { redrawn.set() }
        #expect(line == "On Cabin", "not known yet")

        open.finish()
        await loading.value
        #expect(await eventually { model.whereLine(fathoms) == "from Cabin" }, "the server in use has it too")
        #expect(redrawn.isSet, "and a screen showing the card is told, so it redraws")
    }

    @Test func continueWatchingIsEveryServersOneCardATitleByWhenLastPlayed() async throws {
        let model = await home()
        #expect(await eventually { row(model, "continue")?.continueItems.contains { $0.server == cabin } == true })
        let items = try #require(row(model, "continue")?.continueItems)
        let dates = items.compactMap(\.updatedAt)
        #expect(dates == dates.sorted(by: >), "by when each was last played, on any server")
        let fathoms = try #require(items.first { $0.title == "Ninety Fathoms" })
        #expect(fathoms.server == cabin, "Resume plays from where it was last played")
        #expect(items.filter { $0.title == "Ninety Fathoms" }.count == 1)
        #expect(await eventually { model.whereLine(fathoms) == "from Cabin" }, "the server in use has it too")
        let nights = try #require(items.first { $0.title == "Harbor Nights" })
        #expect(model.whereLine(nights) == "On Cabin", "only Cabin server has it")
        model.resume(fathoms)
        #expect(navigator.playing?.serverID == cabin)

        // A copy chosen on this device for the title plays instead, from the same place.
        CopyChoices(defaults: defaults).choose("\(FakeServers.livingRoom.id)/9902", for: .movie(tmdbID: FakeData.tmdbID(movieID: 502)))
        model.resume(fathoms)
        #expect(navigator.playing?.serverID == nil)
        #expect(navigator.playing?.fileID == 9902)
        #expect(navigator.playing?.startMs == fathoms.positionMs)
    }

    @Test func recentlyAddedIsFilledFromEveryServerOneCardATitle() async throws {
        let model = await home()
        #expect(await eventually { row(model, "recentlyAddedMovies")?.items.contains { $0.server == cabin } == true })
        let items = try #require(row(model, "recentlyAddedMovies")?.items)
        #expect(items.filter { $0.title == "Ninety Fathoms" }.count == 1, "one card for a title on two servers")
        #expect(items.first { $0.title == "Ninety Fathoms" }?.server == nil, "the server in use's card")
        let choir = try #require(items.first { $0.title == "The Harbor Choir" })
        #expect(model.whereLine(choir) == "On Cabin")
        model.open(choir)
        #expect(navigator.path(for: .home) == [.onServer(cabin, .movie(id: 804))], "opened in place, from Cabin server")
    }

    /// The review of 2026-11-29: More to watch's card of another server's
    /// title said nothing of the server, where its row's card does.
    @Test func moreToWatchsCardsOfAnotherServersTitlesSayWhereAsTheirRowsCardsDo() async throws {
        let model = await home()
        #expect(await eventually { row(model, "recentlyAddedMovies")?.items.contains { $0.title == "The Harbor Choir" } == true })
        let movies = try #require(row(model, "recentlyAddedMovies"))
        let choir = try #require(movies.items.first { $0.title == "The Harbor Choir" })
        let card = MoreToWatchCard(row: movies, label: "Recently added", title: .item(choir))
        #expect(model.line(of: card) == card.line() + " · On Cabin")
        #expect(model.line(of: card).hasSuffix(try #require(model.whereLine(row: movies, card: choir.cardID))), "the words its row's card has")

        let continuing = try #require(row(model, "continue"))
        let fathoms = try #require(continuing.continueItems.first { $0.title == "Ninety Fathoms" })
        #expect(await eventually { model.whereLine(fathoms) == "from Cabin" })
        let now = Date()
        #expect(model.line(of: MoreToWatchCard(row: continuing, label: "Continue watching", title: .continuing(fathoms)), now: now).hasSuffix(" · from Cabin"))

        let here = try #require(movies.items.first { $0.server == nil })
        let mine = MoreToWatchCard(row: movies, label: "Recently added", title: .item(here))
        #expect(model.line(of: mine) == mine.line(), "the server in use's title says nothing more")
    }

    /// The server leaves out of an arranged Home a built-in row with nothing
    /// in it, and a server that sends it empty (asked to) gets it filled
    /// from the other servers here: with nothing in progress on this server,
    /// another server's titles in progress still make Continue watching.
    @Test func aRowEmptyHereIsDrawnWhenAnotherServerFillsIt() throws {
        func home(_ rows: [ScreenRow]) -> HomeData {
            HomeData(hero: nil, continueWatching: [], recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
                     totals: LibraryTotals(movies: 1, shows: 0, episodes: 0, files: 1, totalSizeBytes: 0), lastScannedAt: nil, movieLibraryID: 1,
                     tvLibraryID: nil, rows: rows)
        }
        let film = BrowseItem(kind: .movie, id: 500, libraryID: 1, title: "Ninety Fathoms", tmdbID: 4242)
        let started = ContinueItem(kind: .movie, title: "The Harbor Choir", fileID: 9804, movieID: 804, positionMs: 600_000, durationMs: 6_000_000,
                                   tmdbID: 8804, updatedAt: Date(timeIntervalSince1970: 1_800_000_000))
        let here = home([
            ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle),
            ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Recently added · Movies", items: [film]),
            ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired · Episodes"),
        ])
        let theirs = home([
            ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [started]),
            ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Recently added · Movies"),
            ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired · Episodes"),
        ])
        #expect(here.drawnRows(liveTV: false).map(\.id) == ["recentlyAddedMovies"], "alone, the empty rows aren't drawn")

        let merged = HomeMerge.merge(here, others: [(cabin, theirs)])
        let drawn = merged.drawnRows(liveTV: false)
        #expect(drawn.map(\.id) == ["continue", "recentlyAddedMovies"], "Continue watching, from Cabin; Recently aired is empty everywhere")
        #expect(drawn.first?.continueItems.map(\.server) == [cabin])
        #expect(tvRowCounter(index: 1, of: drawn.count) == "2 of 2", "an empty row is counted nowhere")
        #expect(HomeLead.split(drawn, hero: nil).lead == .resume(try #require(drawn.first?.continueItems.first)))

        // More to watch gets every row, the empty one too, and has no card from it.
        let cards = MoreToWatch.cards(lead: HomeLead.split(drawn, hero: nil).lead, rows: merged.moreToWatchRows)
        #expect(merged.moreToWatchRows.map(\.id) == ["recentlyAddedMovies", "recentlyAired"], "the lead's row went with its one title")
        #expect(cards.map(\.rowID) == ["recentlyAddedMovies"])
        #expect(home([ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired · Episodes")]).isEmpty, "a Home of empty rows has nothing yet")
    }

    @Test func aServerThatDoesntAnswerEndsTheRowsWithTryAgain() async throws {
        let model = await home()
        #expect(await eventually { model.unanswered.map(\.server.id) == [den] })
        #expect(model.unanswered.first?.line == "Den server didn’t answer, so its titles aren’t on Home.")
        let continuing = try #require(row(model, "continue"))
        #expect(model.isMerged(continuing))
        #expect(model.firstMergedRowID == "continue")
        await model.retry(try #require(model.unanswered.first?.server))
        #expect(model.unanswered.map(\.server.id) == [den], "still not answering")
    }

    @Test func markingATitleOnTwoServersMarksItOnEach() async throws {
        let model = await home()
        #expect(await eventually { row(model, "continue")?.continueItems.contains { $0.server == cabin } == true })
        let fathoms = try #require(row(model, "continue")?.continueItems.first { $0.title == "Ninety Fathoms" })
        await model.setWatched(try #require(fathoms.watchTarget), true)
        #expect(model.message == "Marked as watched")
        let fake = try #require(services.library as? FakeLibraryRepository)
        #expect(fake.marks[.movie(id: 502)] == true, "Living room server's copy too")
    }

    @Test func cardsAlreadyShownKeepTheirPlacesAndALateServersJoinTheEnd() {
        func item(_ id: Int, _ minutesAgo: Double) -> ContinueItem {
            ContinueItem(kind: .movie, title: "T\(id)", fileID: id, movieID: id, positionMs: 1, durationMs: 10,
                         tmdbID: 10 + id, updatedAt: Date(timeIntervalSince1970: 1_000_000 - minutesAgo * 60))
        }
        func home(_ items: [ContinueItem]) -> HomeData {
            HomeData(hero: nil, continueWatching: items, recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
                     totals: LibraryTotals(movies: 0, shows: 0, episodes: 0, files: 0, totalSizeBytes: 0), lastScannedAt: nil, movieLibraryID: nil, tvLibraryID: nil)
        }
        let mine = home([item(1, 10), item(2, 20)])
        let theirs = home([item(7, 1)])
        let inOrder = HomeMerge.merge(mine, others: [(server: cabin, home: theirs)])
        #expect(inOrder.continueWatching.map(\.title) == ["T7", "T1", "T2"], "within a second: by when each was last played")
        let late = HomeMerge.merge(mine, others: [(server: cabin, home: theirs)], shown: HomeMerge.shownKeys(mine))
        #expect(late.continueWatching.map(\.title) == ["T1", "T2", "T7"], "later: the cards on screen stay put, the new one at the end")
    }

    @Test func aShowIsOneCardWhicheverEpisodeEachServerHasTheLatestWinning() {
        func episode(_ file: Int, season: Int, episode: Int, tmdb: Int?, minutesAgo: Double, next: Bool = false) -> ContinueItem {
            ContinueItem(kind: .episode, title: "Tideline", fileID: file, showID: 7, episodeID: file, season: season, episode: episode,
                         positionMs: next ? 0 : 60_000, durationMs: 2_820_000, tmdbID: tmdb, updatedAt: Date(timeIntervalSince1970: 1_000_000 - minutesAgo * 60), next: next)
        }
        func home(_ items: [ContinueItem]) -> HomeData {
            HomeData(hero: nil, continueWatching: items, recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
                     totals: LibraryTotals(movies: 0, shows: 0, episodes: 0, files: 0, totalSizeBytes: 0), lastScannedAt: nil, movieLibraryID: nil, tvLibraryID: nil)
        }
        // Here: partway through S02 E03, an hour ago. Cabin: S02 E03 finished there since, so S02 E04 is next.
        let mine = home([episode(1, season: 2, episode: 3, tmdb: 77, minutesAgo: 60)])
        let theirs = home([episode(1, season: 2, episode: 4, tmdb: 77, minutesAgo: 5, next: true)])
        let merged = HomeMerge.merge(mine, others: [(server: cabin, home: theirs)]).continueWatching
        #expect(merged.count == 1, "one card a show")
        #expect(merged.first?.next == true && merged.first?.server == cabin, "the one played or become next most recently")
        let older = HomeMerge.merge(theirs, others: [(server: cabin, home: mine)]).continueWatching
        #expect(older.count == 1 && older.first?.next == true && older.first?.server == nil, "the server in use's card when it is the latest")

        // Without a TMDB id a show can't be matched across servers: both stay, with keys of their own.
        let unmatched = HomeMerge.merge(home([episode(1, season: 2, episode: 3, tmdb: nil, minutesAgo: 60)]),
                                        others: [(server: cabin, home: home([episode(1, season: 2, episode: 4, tmdb: nil, minutesAgo: 5, next: true)]))]).continueWatching
        #expect(unmatched.count == 2)
        #expect(Set(unmatched.map(\.cardKey)).count == 2, "the same file id on two servers keeps two keys")
    }

    @Test func removingAShowsCardTakesItOffEveryServerThatHasItAndUndoPutsItBack() async throws {
        let time = ManualTime()
        let tideline = try #require(FakeCabin.continueWatching().first { $0.title == "Tideline" })
        let library = TestLibrary()
        library.fake.servers = try #require(services.servers as? FakeServerRepository)
        let next = ContinueItem(kind: .episode, title: "Tideline", subtitle: "S02 E04 · Slack Water", fileID: 9_904, showID: 9, episodeID: 9_024, season: 2, episode: 4,
                                positionMs: 0, durationMs: 47 * 60_000, tmdbID: tideline.tmdbID, updatedAt: .now, next: true)
        var here = FakeData.home()
        here.continueWatching = [next]
        library.homeOverride = here
        let model = HomeModel(library: library, auth: services.auth, navigator: navigator, rows: services.rows, servers: services.servers, oneCard: oneCard,
                              undoesRemoval: true, clock: clock, sleep: { try? await time.sleep($0) })
        await model.retry()
        #expect(await eventually { model.unanswered.map(\.server.id) == [den] })
        let cards = try #require(row(model, "continue")?.continueItems)
        #expect(cards.filter { $0.title == "Tideline" }.count == 1, "Cabin's S02 E03 and this server's next are one card")
        let card = try #require(cards.first { $0.title == "Tideline" })
        #expect(card.next && card.server == nil)

        await model.removeFromContinueWatching(card)
        let onCabin = try #require(services.on(cabin).library as? FakeLibraryRepository)
        #expect(library.hiddenCalls == ["hide episode 9024"])
        #expect(onCabin.hiddenFromContinue == [.episode(id: try #require(tideline.episodeID))], "Cabin's copy goes too")
        #expect(model.removal?.text == nextRemovedNote)
        #expect(model.message == nil, "said once, with Undo")
        #expect(row(model, "continue")?.continueItems.contains { $0.title == "Tideline" } == false)

        await model.undoRemoval()
        #expect(library.hiddenCalls == ["hide episode 9024", "show episode 9024"])
        #expect(onCabin.hiddenFromContinue.isEmpty)
        #expect(model.removal == nil)
        #expect(row(model, "continue")?.continueItems.contains { $0.title == "Tideline" } == true, "back at once")
    }

    @Test func theTopShelfsContinueWatchingLinksNameTheirServer() {
        var item = ContinueItem(kind: .movie, title: "Ninety Fathoms", backdropPath: "/b.jpg", fileID: 80_803, movieID: 803, positionMs: 1, durationMs: 2)
        item.server = cabin
        let home = HomeData(hero: nil, continueWatching: [item], recentlyAddedShows: [], recentlyAired: [], recentlyAddedMovies: [], recentlyReleased: [],
                            totals: LibraryTotals(movies: 0, shows: 0, episodes: 0, files: 0, totalSizeBytes: 0), lastScannedAt: nil, movieLibraryID: nil, tvLibraryID: nil)
        let plan = TopShelfPlan(home, serverID: FakeServers.livingRoom.id)
        let card = plan.sections.first?.cards.first
        #expect(card?.server == cabin, "its picture comes from Cabin server")
        #expect(card?.item.open.absoluteString.contains("server=\(cabin)") == true)
        #expect(card?.item.id == "continue-\(cabin)/80803")
    }

}

/// Set once, from any thread: observation's onChange is not isolated.
private final class Flag: @unchecked Sendable {
    private let lock = NSLock()
    private var value = false
    func set() { lock.withLock { value = true } }
    var isSet: Bool { lock.withLock { value } }
}
