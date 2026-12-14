import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Spotlight's titles on iPhone and iPad: what is written, how much, and
/// that each account's go when it is signed out, replaced or removed.
@Suite struct SpotlightIndexerTests {
    private static let address = "media.example.test"
    private static let token = "secret-sign-in-token"
    private let a1 = SpotlightAccount(serverID: "srv-a", userID: 1)
    private let a2 = SpotlightAccount(serverID: "srv-a", userID: 2)
    private let b1 = SpotlightAccount(serverID: "srv-b", userID: 1)

    /// An image address as the real repository makes one: the server's address, here with a token to be sure neither leaks.
    private static func imageURL(_ path: String?, _ size: ImageSize) -> URL? {
        path.map { URL(string: "https://\(address):27587/api/images/\(size.rawValue)\($0)?token=\(token)")! }
    }

    private func movie(_ id: Int, _ name: String, year: Int? = nil) -> SpotlightSighting {
        SpotlightSighting(title: SpotlightTitle(kind: .movie, id: id, name: name, year: year),
                          pictures: [Self.imageURL("/m\(id).jpg", .w342)!])
    }

    private func show(_ id: Int, _ name: String, year: Int? = nil) -> SpotlightSighting {
        SpotlightSighting(title: SpotlightTitle(kind: .show, id: id, name: name, year: year),
                          pictures: [Self.imageURL("/s\(id).jpg", .w342)!])
    }

    private func signedIn(_ active: SpotlightAccount?, _ servers: String...) -> SpotlightAccounts {
        SpotlightAccounts(active: active, signedIn: Set(servers))
    }

    // MARK: What is written

    @Test func eachTitleIsWrittenWithItsNameYearKindAndCachedPicture() async throws {
        let h = Harness()
        h.pictures.set(Self.imageURL("/m10.jpg", .w342)!, Data([1, 2, 3]))
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay", year: 2024), show(20, "Copperline", year: 2019)]))
        await h.settle()

        let items = await h.index.items
        let bay = try #require(items["srv-a/movie/10"])
        #expect(bay.title.name == "Dead Reckoning Bay")
        #expect(bay.title.line == "Movie · 2024")
        #expect(bay.domain == "server-srv-a.user-1")
        #expect(bay.thumbnail == Data([1, 2, 3]))
        let copperline = try #require(items["srv-a/show/20"])
        #expect(copperline.title.line == "TV show · 2019")
        #expect(copperline.thumbnail == nil, "no picture on the device: written without one, and nothing fetched")
        #expect(h.pictures.asked.allSatisfy { $0.host() == Self.address }, "only looked up in the cache")
    }

    @Test func nothingWrittenNamesTheServersAddressOrSignIn() async throws {
        let h = Harness()
        h.pictures.set(Self.imageURL("/m10.jpg", .w342)!, Data([9]))
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay", year: 2024)]))
        await h.settle()

        for item in await h.index.items.values {
            let written = [item.identifier, item.domain, item.title.name, item.title.line].joined(separator: " ")
            #expect(!written.contains(Self.address))
            #expect(!written.contains(Self.token))
            #expect(!written.contains("http"))
        }
        let saved = try #require(h.store.data.flatMap { String(data: $0, encoding: .utf8) })
        #expect(!saved.contains(Self.address) && !saved.contains(Self.token), "the list of what is written keeps no address either")
    }

    @Test func aTitleSeenAgainUnchangedIsNotWrittenAgainButItsPictureIsWhenItArrives() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay")]))
        await h.settle()
        #expect(await h.index.writes == 1)

        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay")]))
        await h.settle()
        #expect(await h.index.writes == 1, "no picture yet: nothing to write")

        // The card's poster has loaded since.
        h.pictures.set(Self.imageURL("/m10.jpg", .w342)!, Data([7]))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay")]))
        await h.settle()
        #expect(await h.index.writes == 2)
        #expect(await h.index.items["srv-a/movie/10"]?.thumbnail == Data([7]))

        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay")]))
        await h.settle()
        #expect(await h.index.writes == 2, "written with its picture: nothing more to do")
    }

    @Test func continueWatchingDoesNotTakeAwayAYearAPageGave() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay", year: 2024)]))
        await h.settle()
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay")]))
        await h.settle()
        #expect(await h.index.writes == 1)
        #expect(await h.indexer.titles.map(\.title.year) == [2024])

        // A renamed title is written again, keeping the year.
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay (Director's Cut)")]))
        await h.settle()
        #expect(await h.index.items["srv-a/movie/10"]?.title == SpotlightTitle(kind: .movie, id: 10, name: "Dead Reckoning Bay (Director's Cut)", year: 2024))
    }

    @Test func aMovieAndAShowWithTheSameIDAreTwoTitles() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(5, "Five"), show(5, "Five Seasons")]))
        await h.settle()
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/5", "srv-a/show/5"])
    }

    @Test func writesGoOutInBatches() async throws {
        let h = Harness(batch: 3)
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: (1...7).map { movie($0, "Movie \($0)") }))
        await h.settle()
        #expect(await h.index.batchSizes == [3, 3, 1])
    }

    // MARK: How much

    @Test func theLimitKeepsTheTitlesSeenMostRecentlyAndDeletesTheRest() async throws {
        let h = Harness(limit: 5)
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: (1...4).map { movie($0, "Movie \($0)") }))
        await h.settle()
        // A page opened, then Home's rows again.
        await h.indexer.note(SpotlightNote(account: a1, sightings: [show(9, "Opened")]))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(7, "Movie 7"), movie(8, "Movie 8"), movie(1, "Movie 1")]))
        await h.settle()

        #expect(await h.indexer.titles.map(\.title.name) == ["Movie 7", "Movie 8", "Movie 1", "Opened", "Movie 2"])
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/7", "srv-a/movie/8", "srv-a/movie/1", "srv-a/show/9", "srv-a/movie/2"])
        #expect(await h.index.deletedIdentifiers == ["srv-a/movie/3", "srv-a/movie/4"])
    }

    @Test func theLimitIsAFewHundred() {
        #expect(SpotlightRules.limit == 300)
        #expect(SpotlightRules.perList < SpotlightRules.limit)
    }

    // MARK: Whose

    @Test func titlesAreWrittenOnlyForTheAccountInUse() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: b1, sightings: [movie(10, "From Cabin")]))
        await h.settle()
        #expect(await h.index.items.isEmpty, "another server's titles wait until it is the one in use")
    }

    @Test func titlesNotedBeforeTheAccountIsKnownWaitForIt() async throws {
        let h = Harness()
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay")]))
        await h.indexer.flush()
        await h.indexer.idle()
        #expect(await h.index.items.isEmpty)
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.settle()
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/10"])
    }

    @Test func switchingServersKeepsBothAndSigningOutOfOneDeletesOnlyIts() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Living room movie")]))
        await h.settle()
        // Another server in use; the device stays signed in to the first.
        await h.indexer.accountsChanged(signedIn(b1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: b1, sightings: [movie(10, "Cabin movie")]))
        await h.settle()
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/10", "srv-b/movie/10"])
        #expect(await h.index.deletedDomains.isEmpty)

        // Signed out of the first server from Servers, while the second is in use.
        await h.indexer.accountsChanged(signedIn(b1, "srv-b"))
        await h.indexer.idle()
        #expect(await h.index.deletedDomains == ["server-srv-a"])
        #expect(Set(await h.index.items.keys) == ["srv-b/movie/10"])
        #expect(await h.indexer.titles.map(\.account) == [b1])
    }

    @Test func signingOutOfTheServerInUseDeletesItsTitles() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay")]))
        await h.settle()
        await h.indexer.accountsChanged(signedIn(nil))
        await h.indexer.idle()
        #expect(await h.index.items.isEmpty)
        #expect(await h.index.deletedDomains == ["server-srv-a"])
    }

    @Test func anotherPersonOnTheSameServerDeletesOnlyTheFirstPersonsTitles() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(b1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: b1, sightings: [movie(30, "Cabin movie")]))
        await h.settle()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Sam's movie"), show(11, "Sam's show")]))
        await h.settle()

        // Sam signs out and Alex signs in on the same server; the movie they share is written again as Alex's.
        await h.indexer.accountsChanged(signedIn(a2, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: a2, sightings: [movie(10, "Sam's movie")]))
        await h.settle()

        #expect(await h.index.deletedDomains == ["server-srv-a.user-1"])
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/10", "srv-b/movie/30"], "Sam's show is gone")
        #expect(await h.index.items["srv-a/movie/10"]?.domain == "server-srv-a.user-2")
        #expect(await h.index.operations.suffix(2) == ["delete server-srv-a.user-1", "index srv-a/movie/10"],
                "the old person's titles are deleted before the new person's are written")
    }

    @Test func removingAServerDeletesItsTitles() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(b1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: b1, sightings: [movie(30, "Cabin movie")]))
        await h.settle()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Living room movie")]))
        await h.settle()
        // Cabin server removed: it is no longer saved, signed in or not.
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.idle()
        #expect(await h.index.deletedDomains == ["server-srv-b"])
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/10"])
    }

    @Test func aDomainLevelHoldsNoPeriod() {
        #expect(SpotlightAccount(serverID: "a.b", userID: 3).domain == "server-a%2Eb.user-3")
    }

    @Test func accountsKeepWhatIsStillSignedIn() {
        let accounts = signedIn(a1, "srv-a", "srv-b")
        #expect(accounts.keeps(a1))
        #expect(accounts.keeps(b1), "another server signed in to keeps its titles")
        #expect(!accounts.keeps(a2), "another person on the server in use")
        #expect(!accounts.keeps(SpotlightAccount(serverID: "srv-c", userID: 1)))
        #expect(!signedIn(nil).keeps(a1))
    }

    @MainActor
    @Test func theAccountInUseIsTheServerInUsesSignedInPersonAndNoneForAnotherServersPage() throws {
        FakeLatency.duration = .zero
        let services = AppServices.fake(several: true)
        let accounts = SpotlightAccounts(services)
        let active = try #require(accounts.active)
        #expect(active.serverID == services.servers.current?.server.id)
        #expect(active.userID == services.auth.user?.id)
        #expect(accounts.signedIn.contains(active.serverID) && accounts.signedIn.count > 1)
        let other = try #require(accounts.signedIn.first { $0 != active.serverID })
        #expect(SpotlightAccount(services.on(other)) == nil, "a title opened in place from another server isn't written")
        #expect(SpotlightAccounts(AppServices.fake(signedIn: false)).active == nil)
    }

    // MARK: Opening

    @Test func aResultOpensItsPageOnItsServerOnlyWhileItsAccountIsSignedIn() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a", "srv-b"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(10, "Dead Reckoning Bay"), show(20, "Copperline")]))
        await h.settle()

        let movieLink = try #require(await h.indexer.link(for: "srv-a/movie/10"))
        #expect(DeepLink.opening(movieLink, signedInServer: "srv-a") == .movie(id: 10))
        #expect(DeepLink.publishedServer(movieLink) == "srv-a")
        let showLink = try #require(await h.indexer.link(for: "srv-a/show/20"))
        #expect(DeepLink.opening(showLink, signedInServer: "srv-a") == .show(id: 20, season: nil))
        // From another server in use, it opens in place on its own.
        await h.indexer.accountsChanged(signedIn(b1, "srv-a", "srv-b"))
        #expect(DeepLink.opening(try #require(await h.indexer.link(for: "srv-a/movie/10")), signedInServer: "srv-b", others: ["srv-a"])?.server == "srv-a")

        #expect(await h.indexer.link(for: "srv-a/movie/99") == nil)
        await h.indexer.accountsChanged(signedIn(b1, "srv-b"))
        #expect(await h.indexer.link(for: "srv-a/movie/10") == nil, "signed out: the app opens as it is")
    }

    // MARK: Between launches

    @Test func theListIsKeptBetweenLaunchesSoASignOutLaterStillDeletes() async throws {
        let h = Harness(limit: 3)
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(1, "One"), movie(2, "Two")]))
        await h.settle()

        let later = Harness(index: h.index, store: h.store, limit: 3)
        await later.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await later.indexer.note(SpotlightNote(account: a1, sightings: [movie(3, "Three"), movie(4, "Four")]))
        await later.settle()
        #expect(await later.indexer.titles.map(\.title.name) == ["Three", "Four", "One"])
        #expect(await h.index.deletedIdentifiers == ["srv-a/movie/2"])
        #expect(await h.index.deletedAll == 1, "only the first launch, with no list, cleared the index")

        let signedOut = Harness(index: h.index, store: h.store)
        await signedOut.indexer.accountsChanged(signedIn(nil))
        await signedOut.indexer.idle()
        #expect(await h.index.items.isEmpty)
    }

    @Test func aLostListClearsTheIndex() async throws {
        let h = Harness()
        await h.index.seed(SpotlightItem(identifier: "srv-a/movie/1", domain: "server-srv-a.user-1", title: SpotlightTitle(kind: .movie, id: 1, name: "Orphan")))
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.idle()
        #expect(await h.index.items.isEmpty)
    }

    @Test func aListThatCantBeReadYetTouchesNothing() async throws {
        let h = Harness()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(1, "One")]))
        await h.settle()

        // Launched before the first unlock after a restart.
        h.store.locked = true
        let locked = Harness(index: h.index, store: h.store)
        await locked.indexer.accountsChanged(signedIn(nil))
        await locked.indexer.idle()
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/1"])
        #expect(await locked.indexer.link(for: "srv-a/movie/1") == nil)

        h.store.locked = false
        await locked.indexer.accountsChanged(signedIn(a1, "srv-a"))
        #expect(await locked.indexer.link(for: "srv-a/movie/1") != nil)
    }

    @Test func aWriteTheIndexRefusesIsTriedAgainNextTime() async throws {
        let h = Harness()
        await h.index.failNextWrite()
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(1, "One")]))
        await h.settle()
        #expect(await h.index.items.isEmpty)
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(1, "One")]))
        await h.settle()
        #expect(Set(await h.index.items.keys) == ["srv-a/movie/1"])
    }

    @Test func notedTitlesAreWrittenAfterAWait() async throws {
        let gate = FlushGate()
        let h = Harness(flushDelay: .seconds(2), sleep: { _ in await gate.wait() })
        await h.indexer.accountsChanged(signedIn(a1, "srv-a"))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(1, "One")]))
        await h.indexer.note(SpotlightNote(account: a1, sightings: [movie(2, "Two")]))
        #expect(await h.index.items.isEmpty)
        await gate.open()
        await h.indexer.idle()
        #expect(await h.index.batchSizes == [2], "both notes in one write")
    }

    // MARK: Where titles come from

    private func home(rows: [ScreenRow]? = nil) -> HomeData {
        var other = BrowseItem(kind: .movie, id: 512, libraryID: 2, title: "On the cabin server", posterPath: "/cabin.jpg")
        other.server = "srv-b"
        var otherContinue = ContinueItem(kind: .movie, title: "Cabin resume", fileID: 9100, movieID: 700, positionMs: 1, durationMs: 2)
        otherContinue.server = "srv-b"
        return HomeData(
            hero: nil,
            continueWatching: [
                ContinueItem(kind: .episode, title: "The Quiet Meridian", posterPath: "/meridian-poster.jpg", backdropPath: "/meridian.jpg", stillPath: "/still.jpg",
                             fileID: 9001, showID: 101, episodeID: 101024, season: 2, episode: 4, positionMs: 1, durationMs: 2),
                ContinueItem(kind: .movie, title: "Dead Reckoning Bay", stillPath: "/bay-still.jpg", fileID: 9002, movieID: 500, positionMs: 1, durationMs: 2),
                ContinueItem(kind: .movie, title: "holiday.mkv", fileID: 9003, positionMs: 1, durationMs: 2),
                otherContinue,
            ],
            recentlyAddedShows: [
                BrowseItem(kind: .show, id: 101, libraryID: 1, title: "The Quiet Meridian", year: 2021),
                BrowseItem(kind: .show, id: 106, libraryID: 1, title: "Glass Country", year: 2019, posterPath: "/glass.jpg"),
            ],
            recentlyAired: [],
            recentlyAddedMovies: [
                BrowseItem(kind: .movie, id: 510, libraryID: 2, title: "Signal to Noise", year: 2024, posterPath: "/signal.jpg"),
                BrowseItem(kind: .unmatched, id: 9900, libraryID: 2, title: "holiday.mkv"),
                other,
            ],
            recentlyReleased: [BrowseItem(kind: .movie, id: 777, libraryID: 2, title: "Not a Recently added row")],
            totals: LibraryTotals(movies: 3, shows: 2, episodes: 9, files: 12, totalSizeBytes: 0),
            lastScannedAt: nil, movieLibraryID: 2, tvLibraryID: 1, rows: rows
        )
    }

    @MainActor
    @Test func homeGivesContinueWatchingThenRecentlyAddedEachOnce() throws {
        let sightings = SpotlightSource.home(home()).sightings(imageURL: Self.imageURL)
        #expect(sightings.map(\.title) == [
            SpotlightTitle(kind: .show, id: 101, name: "The Quiet Meridian"),
            SpotlightTitle(kind: .movie, id: 500, name: "Dead Reckoning Bay"),
            SpotlightTitle(kind: .show, id: 106, name: "Glass Country", year: 2019),
            SpotlightTitle(kind: .movie, id: 510, name: "Signal to Noise", year: 2024),
        ], "no unmatched file, nothing from another server, Recently released isn't asked for, and the show once")
        #expect(sightings[0].pictures.map { $0.path() } == [
            "/api/images/w342/meridian-poster.jpg", "/api/images/w185/meridian-poster.jpg", "/api/images/w500/meridian-poster.jpg",
            "/api/images/w780/meridian.jpg",
        ], "the show's poster, then its backdrop; never the episode's still")
        #expect(sightings[1].pictures.isEmpty)
    }

    @MainActor
    @Test func arrangedHomeTakesItsContinueAndRecentlyAddedRows() throws {
        let data = home(rows: [
            ScreenRow(id: "list:4", style: .poster, title: "Staff picks", items: [BrowseItem(kind: .movie, id: 900, libraryID: 2, title: "Picked")], listID: 4),
            ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Recently added", items: [BrowseItem(kind: .movie, id: 510, libraryID: 2, title: "Signal to Noise")]),
            ScreenRow(id: "continue", style: .continue, title: "Continue watching",
                      continueItems: [ContinueItem(kind: .movie, title: "Dead Reckoning Bay", fileID: 9002, movieID: 500, positionMs: 1, durationMs: 2)]),
        ])
        let sightings = SpotlightSource.home(data).sightings(imageURL: Self.imageURL)
        #expect(sightings.map(\.title.name) == ["Dead Reckoning Bay", "Signal to Noise"])
    }

    @MainActor
    @Test func pagesGiveTheirTitle() throws {
        let movie = FakeData.movie(id: FakeData.movies[0].id)
        #expect(SpotlightSource.movie(movie).sightings(imageURL: Self.imageURL).map(\.title)
                == [SpotlightTitle(kind: .movie, id: movie.id, name: movie.title, year: movie.year)])
        let show = FakeData.show(id: FakeData.shows[0].id)
        #expect(SpotlightSource.show(show).sightings(imageURL: Self.imageURL).map(\.title)
                == [SpotlightTitle(kind: .show, id: show.id, name: show.title, year: show.year)])
    }

    @MainActor
    @Test func aWatchlistGivesTheTitlesTheLibraryHasUpToALimitAndOtherListsNone() throws {
        let entries = (1...(SpotlightRules.perList + 20)).map { i in
            MediaListEntry(rank: i, mediaType: .movie, tmdbID: i, title: "Saved \(i)",
                           item: i == 2 ? nil : BrowseItem(kind: .movie, id: i, libraryID: 2, title: "Saved \(i)"))
        }
        let watchlist = MediaListModel.Page(list: MediaList(id: 1, name: "Watchlist", sourceKind: watchlistSourceKind), entries: entries, total: entries.count, inLibrary: entries.count - 1)
        let sightings = SpotlightSource.list(watchlist).sightings(imageURL: Self.imageURL)
        #expect(sightings.count == SpotlightRules.perList)
        #expect(sightings.prefix(2).map(\.title.id) == [1, 3], "a title the library doesn't have has no page")

        let staffPicks = MediaListModel.Page(list: MediaList(id: 2, name: "Staff picks", sourceKind: "tmdb"), entries: entries, total: entries.count, inLibrary: entries.count - 1)
        #expect(SpotlightSource.list(staffPicks).sightings(imageURL: Self.imageURL).isEmpty)
    }

    @MainActor
    @Test func downloadsGiveTheirMoviesAndTheShowsOfTheirEpisodes() throws {
        func download(_ id: String, _ item: OfflineItem) -> OfflineDownload {
            OfflineDownload(id: id, fileID: 1, item: item, quality: .original, mode: .direct, protocol: .file, sizeBytes: 1, sizeEstimated: false, status: .downloaded)
        }
        let downloads = [
            download("1", OfflineItem(kind: .episode, title: "Drift", showID: 101, episodeID: 101024, showTitle: "The Quiet Meridian", season: 2, episode: 4, year: 2023, posterPath: "/meridian.jpg")),
            download("2", OfflineItem(kind: .episode, title: "Ashore", showID: 101, episodeID: 101025, showTitle: "The Quiet Meridian", season: 2, episode: 5)),
            download("3", OfflineItem(kind: .movie, title: "Dead Reckoning Bay", movieID: 500, year: 2024)),
            download("4", OfflineItem(kind: .file, title: "holiday.mkv")),
        ]
        let sightings = SpotlightSource.downloads(downloads).sightings(imageURL: Self.imageURL)
        #expect(sightings.map(\.title) == [
            SpotlightTitle(kind: .show, id: 101, name: "The Quiet Meridian"),
            SpotlightTitle(kind: .movie, id: 500, name: "Dead Reckoning Bay", year: 2024),
        ])
    }

    @Test func theKindLineIsSearchs() {
        #expect(kindLine(.movie, year: 2024) == "Movie · 2024")
        #expect(kindLine(.tv, year: nil) == "TV show")
        #expect(SpotlightTitle(kind: .show, id: 1, name: "Copperline", year: 2019).line == "TV show · 2019")
    }
}

// MARK: - Test support

/// The indexer with a fake index, an in-memory list and pictures to find.
private struct Harness {
    let index: FakeSpotlightIndex
    let store: MemoryLedgerStore
    let pictures = PictureCache()
    let indexer: SpotlightIndexer

    init(index: FakeSpotlightIndex = FakeSpotlightIndex(), store: MemoryLedgerStore = MemoryLedgerStore(), limit: Int = SpotlightRules.limit,
         batch: Int = SpotlightRules.batch, flushDelay: Duration? = nil, sleep: @escaping @Sendable (Duration) async -> Void = { _ in }) {
        self.index = index
        self.store = store
        let pictures = pictures
        indexer = SpotlightIndexer(index: index, store: store, cachedPicture: { pictures.get($0) },
                                   limit: limit, batch: batch, flushDelay: flushDelay, sleep: sleep)
    }

    /// Writes what was noted and waits for it to be done.
    func settle() async {
        await indexer.flush()
        await indexer.idle()
    }
}

/// The system's index, with Core Spotlight's rule that a domain's delete takes the domains under it.
private actor FakeSpotlightIndex: SpotlightIndex {
    private(set) var items: [String: SpotlightItem] = [:]
    private(set) var batchSizes: [Int] = []
    private(set) var deletedIdentifiers: [String] = []
    private(set) var deletedDomains: [String] = []
    private(set) var deletedAll = 0
    /// Each change in order: "index <id>", "delete <domain>".
    private(set) var operations: [String] = []
    private var failing = false

    var writes: Int { batchSizes.count }

    func seed(_ item: SpotlightItem) { items[item.identifier] = item }

    func failNextWrite() { failing = true }

    func index(_ items: [SpotlightItem]) async throws {
        if failing {
            failing = false
            throw CocoaError(.fileWriteUnknown)
        }
        batchSizes.append(items.count)
        for item in items {
            self.items[item.identifier] = item
            operations.append("index \(item.identifier)")
        }
    }

    func delete(identifiers: [String]) async throws {
        deletedIdentifiers += identifiers
        for id in identifiers { items[id] = nil }
    }

    func delete(domains: [String]) async throws {
        deletedDomains += domains
        operations += domains.map { "delete \($0)" }
        items = items.filter { _, item in !domains.contains { item.domain == $0 || item.domain.hasPrefix($0 + ".") } }
    }

    func deleteAll() async throws {
        deletedAll += 1
        items = [:]
    }
}

/// The list of what is written, in memory; `locked` as before the first unlock.
private final class MemoryLedgerStore: SpotlightLedgerStore, @unchecked Sendable {
    private let lock = NSLock()
    private var saved: Data?
    private var isLocked = false

    var data: Data? { lock.withLock { saved } }
    var locked: Bool {
        get { lock.withLock { isLocked } }
        set { lock.withLock { isLocked = newValue } }
    }

    func load() throws -> Data? {
        try lock.withLock {
            if isLocked { throw CocoaError(.fileReadNoPermission) }
            return saved
        }
    }

    func save(_ data: Data) throws {
        lock.withLock { saved = data }
    }
}

/// The image cache: pictures on the device, and every address asked for.
private final class PictureCache: @unchecked Sendable {
    private let lock = NSLock()
    private var pictures: [URL: Data] = [:]
    private var lookups: [URL] = []

    var asked: [URL] { lock.withLock { lookups } }

    func set(_ url: URL, _ data: Data) { lock.withLock { pictures[url] = data } }

    func get(_ url: URL) -> Data? {
        lock.withLock {
            lookups.append(url)
            return pictures[url]
        }
    }
}

/// Holds the indexer's wait until opened.
private actor FlushGate {
    private var opened = false
    private var waiting: [CheckedContinuation<Void, Never>] = []

    func wait() async {
        if opened { return }
        await withCheckedContinuation { waiting.append($0) }
    }

    func open() {
        opened = true
        waiting.forEach { $0.resume() }
        waiting = []
    }
}
