import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Apple TV's Home as rows: it opens on the first row there is, Continue
/// watching when anything is in progress; under each row the next one shows,
/// and under the last the end's line; Menu goes to the first row's first card,
/// then is the system's; a row that goes while focused hands over to the next.
@Suite struct TVHomeRowsTests {
    private static let film = BrowseItem(kind: .movie, id: 500, libraryID: 1, title: "Tin Sky")
    private static let show = BrowseItem(kind: .show, id: 100, libraryID: 2, title: "Hollow Pines", episodeCount: 6, unwatchedCount: 6)
    private static let started = ContinueItem(kind: .movie, title: "Paper Moons", fileID: 9804, movieID: 804, positionMs: 600_000, durationMs: 6_000_000)

    private static func rows(continuing: [ContinueItem] = [started]) -> [ScreenRow] {
        [
            ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: continuing),
            ScreenRow(id: "live", style: .live, title: "On now"),
            ScreenRow(id: "recentlyAddedShows", style: .poster, title: "TV Shows · Recently added", items: [show], typeFirst: true),
            ScreenRow(id: "recentlyAired", style: .episode, title: "TV Shows · Recently aired", typeFirst: true),
            ScreenRow(id: "recentlyAddedMovies", style: .wide, title: "Movies · Recently added", items: [film], typeFirst: true),
        ]
    }

    @Test func theFirstScreenIsTheFirstRowOnItsFirstCard() {
        let home = TVHomeRows(Self.rows(), liveTV: true)
        #expect(home.first?.id == "continue", "Continue watching, with something in progress")
        #expect(home.opening == .row("continue"))
        #expect(home.isFirst("continue"))
    }

    @Test func withNothingInProgressItOpensOnTheFirstRowThereIs() {
        let home = TVHomeRows(Self.rows(continuing: []), liveTV: false)
        #expect(home.first?.id == "recentlyAddedShows", "no Continue watching row, and no Live TV here")
        #expect(home.opening == .row("recentlyAddedShows"))

        // The server's pick isn't drawn: Home is rows only.
        var data = FakeData.home(now: testToday)
        data.continueWatching = []
        #expect(data.hero != nil)
        #expect(TVHomeRows(home: data, liveTV: false).first?.id == "recentlyAddedShows")
        data.continueWatching = FakeData.continueWatching
        #expect(TVHomeRows(home: data, liveTV: false).first?.id == "continue")
    }

    @Test func emptyRowsAreNotDrawnNorLiveTVWithoutIt() {
        #expect(TVHomeRows(Self.rows(), liveTV: false).rows.map(\.id) == ["continue", "recentlyAddedShows", "recentlyAddedMovies"])
        #expect(TVHomeRows(Self.rows(), liveTV: true).rows.map(\.id) == ["continue", "live", "recentlyAddedShows", "recentlyAddedMovies"])
        let empty = TVHomeRows([ScreenRow(id: "recentlyAired", style: .episode, title: "Recently aired")], liveTV: false)
        #expect(empty.isEmpty && empty.opening == nil, "no rows: Home says it has nothing yet")
    }

    @Test func tonightsOfferIsNotDrawnButItsPicksAre() {
        // Apple TV turns Tonight on in Settings: the offer to, a row of two buttons elsewhere, isn't drawn.
        let offer = ScreenRow(id: "tonight", style: .offer, title: "Tonight", tonight: TonightInfo(state: .offer))
        #expect(TVHomeRows(Self.rows() + [offer], liveTV: false).rows.map(\.id) == ["continue", "recentlyAddedShows", "recentlyAddedMovies"])
        let picks = ScreenRow(id: "tonight", style: .wide, title: "Tonight", items: [Self.film], tonight: TonightInfo(state: .on))
        #expect(TVHomeRows([picks] + Self.rows(), liveTV: false).rows.map(\.id) == ["tonight", "continue", "recentlyAddedShows", "recentlyAddedMovies"])
    }

    @Test func theSliceUnderARowIsTheNextRows() {
        let home = TVHomeRows(Self.rows(), liveTV: false)
        #expect(home.slice(under: .row("continue"))?.id == "recentlyAddedShows")
        #expect(home.slice(under: .row("recentlyAddedShows"))?.id == "recentlyAddedMovies", "the empty row between isn't drawn, so isn't the slice")
        #expect(home.below(.row("continue")) == .row("recentlyAddedShows"))
        #expect(home.above(.row("recentlyAddedShows")) == .row("continue"))
        #expect(home.above(.row("continue")) == nil, "above the first row is the tab bar")
    }

    @Test func theLastRowHasTheEndsLineUnderIt() {
        let home = TVHomeRows(Self.rows(), liveTV: false)
        #expect(home.isLast("recentlyAddedMovies"))
        #expect(!home.isLast("continue"))
        #expect(home.slice(under: .row("recentlyAddedMovies")) == nil, "no row under the last, the end's line")
        #expect(home.below(.row("recentlyAddedMovies")) == .end)
        #expect(home.above(.end) == .row("recentlyAddedMovies"))
        #expect(home.slice(under: .end) == nil)
        #expect(home.below(.end) == nil)

        let one = TVHomeRows([ScreenRow(id: "recentlyAddedMovies", style: .wide, title: "Movies", items: [Self.film])], liveTV: false)
        #expect(one.isFirst("recentlyAddedMovies") && one.isLast("recentlyAddedMovies"), "one row: the first, with the end's line under it")

        #expect(HomeEndScreen.buttonsLine(canEditRows: true) == "Edit rows · Back to the top", "the line names the buttons that follow")
        #expect(HomeEndScreen.buttonsLine(canEditRows: false) == "Back to the top")
    }

    @Test func menuGoesToTheFirstRowsFirstCardThenIsTheSystems() {
        let home = TVHomeRows(Self.rows(), liveTV: false)
        #expect(home.back(from: .row("recentlyAddedMovies"), atFirstCard: false) == .firstCard, "from a later row")
        #expect(home.back(from: .row("recentlyAddedShows"), atFirstCard: true) == .firstCard, "from a later row's first card")
        #expect(home.back(from: .end, atFirstCard: false) == .firstCard, "from the end")
        #expect(home.back(from: .row("continue"), atFirstCard: false) == .firstCard, "from a later card of the first row")
        #expect(home.back(from: .row("continue"), atFirstCard: true) == .system, "from the first card: the tab bar, then out")
    }

    @Test func aRowThatGoesWhileFocusedHandsOverToTheNext() {
        let before = TVHomeRows(Self.rows(), liveTV: false)
        let after = TVHomeRows(Self.rows(continuing: []), liveTV: false)
        #expect(after.replacement(forGone: "continue", before: before) == .row("recentlyAddedShows"), "the next row comes up into its place")
        #expect(after.replacement(forGone: "recentlyAddedShows", before: before) == .row("recentlyAddedShows"), "a row still there keeps it")

        var rows = Self.rows()
        rows[4].items = []
        let lastGone = TVHomeRows(rows, liveTV: false)
        #expect(lastGone.replacement(forGone: "recentlyAddedMovies", before: before) == .row("recentlyAddedShows"), "with no row after it, the one before")

        let none = TVHomeRows([], liveTV: false)
        #expect(none.replacement(forGone: "continue", before: before) == nil, "no row left: Home has nothing yet")

        let kept = TVHomeRows(Self.rows(continuing: []), liveTV: false, keeping: "continue")
        #expect(kept.first?.id == "continue", "drawn while focus is still in it")
        #expect(TVHomeRows(Self.rows(continuing: []), liveTV: false, keeping: "recentlyAddedShows").first?.id == "recentlyAddedShows", "gone once focus has left it")

        var holding = TVHomeRows.Holding()
        holding.entered(.row("continue"))
        #expect(after.focus(afterChangeFrom: before, holding: holding) == .row("recentlyAddedShows"), "with focus in it, focus goes to the next row")
        #expect(before.focus(afterChangeFrom: before, holding: holding) == nil, "a row still there keeps focus")
    }

    /// The only title in progress played to its end from Continue watching:
    /// focus left the row for the player while it still had its card, and
    /// Home's rows come back without it.
    @Test func aRowThatEmptiesWhileFocusIsElsewhereGoesAndFocusStaysPut() {
        var holding = TVHomeRows.Holding()
        holding.entered(.row("continue"))
        holding.left(.row("continue"))
        #expect(holding.isEmpty)
        #expect(holding.row == nil)

        let before = TVHomeRows(Self.rows(), liveTV: false)
        let after = TVHomeRows(Self.rows(continuing: []), liveTV: false, keeping: holding.row)
        #expect(after.row("continue") == nil, "nothing in progress: no Continue watching, not even its name")
        #expect(after.opening == .row("recentlyAddedShows"), "Home's first screen is the next row")
        #expect(after.focus(afterChangeFrom: before, holding: holding) == nil, "focus isn't moved while it is under the player")

        // From the tab bar, or another row, the same.
        holding.entered(.row("recentlyAddedShows"))
        #expect(after.focus(afterChangeFrom: before, holding: holding) == nil)
    }

    /// Home opened on Recently added (nothing in progress here), and another
    /// server's Continue watching answered late.
    @Test func aRowArrivingAboveBeforeAnyPressBecomesWhereHomeOpens() {
        let before = TVHomeRows(Self.rows(continuing: []), liveTV: false)
        let after = TVHomeRows(Self.rows(), liveTV: false)
        var untouched = TVHomeRows.Untouched()
        untouched.homeFocused(before.opening!)
        untouched.entered(.row("recentlyAddedShows"))
        #expect(untouched.isUntouched)
        #expect(after.reopening(from: before, untouched: untouched.isUntouched) == .row("continue"))

        // Home moves focus there itself: still no press.
        untouched.homeFocused(.row("continue"))
        untouched.left(.row("recentlyAddedShows"))
        untouched.entered(.row("continue"))
        #expect(untouched.isUntouched, "Home's own move isn't a press")
        #expect(after.reopening(from: after, untouched: true) == nil, "the same first row: nothing to do")
    }

    @Test func aRowArrivingAboveAfterAPressLeavesFocusWhereItIs() {
        let before = TVHomeRows(Self.rows(continuing: []), liveTV: false)
        let after = TVHomeRows(Self.rows(), liveTV: false)
        var along = TVHomeRows.Untouched()
        along.homeFocused(.row("recentlyAddedShows"))
        along.entered(.row("recentlyAddedShows"))
        along.movedAlong()
        #expect(!along.isUntouched, "Right along the row")
        #expect(after.reopening(from: before, untouched: along.isUntouched) == nil)
        var holding = TVHomeRows.Holding()
        holding.entered(.row("recentlyAddedShows"))
        #expect(after.focus(afterChangeFrom: before, holding: holding) == nil, "its row is still there: focus stays on it")

        var down = TVHomeRows.Untouched()
        down.homeFocused(.row("recentlyAddedShows"))
        down.entered(.row("recentlyAddedShows"))
        down.entered(.row("recentlyAired"))
        #expect(!down.isUntouched, "Down to the next row")

        var away = TVHomeRows.Untouched()
        away.homeFocused(.row("recentlyAddedShows"))
        away.entered(.row("recentlyAddedShows"))
        away.left(.row("recentlyAddedShows"))
        #expect(!away.isUntouched, "Up to the tab bar, Select into the player, or a long press")

        #expect(!TVHomeRows.Untouched().isUntouched, "Home reached from the tab bar didn't put focus anywhere")
    }

    /// Live TV first in the person's order, its channels arriving after Home opened.
    @Test func liveTVsChannelsArrivingAboveFollowTheSameRule() {
        var rows = Self.rows(continuing: [])
        rows.swapAt(0, 1)
        let before = TVHomeRows(rows, liveTV: false)
        let after = TVHomeRows(rows, liveTV: true)
        #expect(before.opening == .row("recentlyAddedShows"))
        #expect(after.reopening(from: before, untouched: true) == .row("live"), "before a press: Home opens on Live TV")
        #expect(after.reopening(from: before, untouched: false) == nil, "after one: focus stays")
    }

    /// A reload that empties the first row: before a press Home moves to the
    /// next row; after one, a row emptied above the focused row moves nothing.
    @Test func aReloadThatEmptiesARowAboveFollowsTheSameRule() {
        let before = TVHomeRows(Self.rows(), liveTV: false)
        let after = TVHomeRows(Self.rows(continuing: []), liveTV: false)
        #expect(after.reopening(from: before, untouched: true) == .row("recentlyAddedShows"))

        var holding = TVHomeRows.Holding()
        holding.entered(.row("recentlyAired"))
        #expect(after.reopening(from: before, untouched: false) == nil)
        #expect(after.focus(afterChangeFrom: before, holding: holding) == nil, "focus stays on Recently aired")
    }

    @Test func focusMovingOnHoldsTheRowItReached() {
        var holding = TVHomeRows.Holding()
        holding.entered(.row("continue"))
        holding.entered(.row("recentlyAddedShows"))
        #expect(holding.row == "recentlyAddedShows", "the next row says focus came before the first says it went")
        holding.left(.row("continue"))
        #expect(holding.row == "recentlyAddedShows")

        holding.left(.row("recentlyAddedShows"))
        holding.entered(.row("continue"))
        #expect(holding.row == "continue", "or after")

        holding.entered(.end)
        holding.left(.row("continue"))
        #expect(holding.row == nil, "on the end's buttons, no row is kept")
        #expect(!holding.isEmpty)
        holding.left(.end)
        #expect(holding.isEmpty, "the tab bar, a card's menu or the player")
    }

    @Test func aRowsPlaceIsSpokenNotDrawn() {
        let home = TVHomeRows(Self.rows(), liveTV: false)
        #expect(home.spokenPlace(of: "recentlyAddedShows") == "Row 2 of 3")
        #expect(home.spokenPlace(of: "recentlyAired") == nil, "an empty row has no place")
    }

    @Test func aRowOfPostersFirstUnderTheTabBarHasNoLineAboutTheTitle() {
        let nothingInProgress = TVHomeRows(Self.rows(continuing: []), liveTV: false)
        #expect(!nothingInProgress.wordsHaveAbout("recentlyAddedShows"), "posters first: the tab bar takes the room")
        let home = TVHomeRows(Self.rows(), liveTV: false)
        #expect(home.wordsHaveAbout("recentlyAddedShows"), "posters later have room")
        #expect(home.wordsHaveAbout("continue"), "wide cards first have room")
    }

    @Test func continueWatchingsWordsCarryTheRatingAndTwoLinesAbout() throws {
        let row = ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: FakeData.withNextUp(FakeData.continueWatching))
        let next = try #require(row.continueItems.first { $0.title == "Northfield Precinct" })
        let words = try #require(TVFocusWords.words(for: row, card: next.cardKey))
        #expect(words.kicker == nil, "the row's name under the words says it")
        #expect(words.rating == "TV-MA")
        #expect(words.overview == "A night shift ends with a confession nobody asked for.")
    }
}
