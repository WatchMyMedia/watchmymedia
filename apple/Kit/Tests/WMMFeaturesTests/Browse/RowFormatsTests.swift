import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Rows of titles drawn as posters or wide cards, from API level 41: the
/// editor's choice and its gate, the words on a wide card, and the panel's
/// kicker, which follows the row, not its format.
@MainActor
@Suite struct RowFormatsTests {
    let home = FakeData.home(now: testToday)

    init() {
        FakeLatency.duration = .zero
    }

    private func fakes(apiLevel: Int = ServerFeatures.Level.rowFormats) -> AppServices {
        AppServices.fake(admin: true, apiLevel: apiLevel, rows: true)
    }

    // MARK: The gate

    @Test func fromLevel41EachRowOfTitlesOffersPostersOrWideCards() async throws {
        let services = fakes()
        #expect(services.rows.formats)
        let editor = RowEditorModel(rows: services.rows, screen: .home)
        await editor.load()
        let offering = editor.rows.filter(editor.offersFormat).map(\.id)
        #expect(offering == ["list:9101", "list:9102", "list:9103", "recentlyAddedShows", "list:9001", "recentlyAddedMovies", "list:9002", "recentlyReleased", "list:9003"],
                "watchlists and lists too; Continue watching, Live TV and the episode rows keep their cards")
        #expect(editor.offersFormats)
        #expect(editor.line(row("recentlyAddedShows", in: editor)) == "Built in · Posters")
        #expect(editor.line(row("recentlyReleased", in: editor)) == "Built in · Wide cards")
        #expect(editor.line(row("list:9001", in: editor)) == "For everyone · 4 of 12 · From TMDB · Posters")
        #expect(editor.line(row("list:9003", in: editor)) == "Hidden · For everyone · 4 of 6 · From TMDB · Posters", "a hidden row keeps its format")
        #expect(editor.line(row("continue", in: editor)) == "Built in")
        #expect(editor.line(row("recentlyAired", in: editor)) == "Built in")
        let parts = editor.lineParts(row("recentlyReleased", in: editor))
        #expect(parts.line == "Built in")
        #expect(parts.format == "Wide cards")
        #expect(row("recentlyAddedMovies", in: editor).title == "Movies · Recently added")
    }

    @Test func belowLevel41NoRowOffersAFormat() async throws {
        let services = fakes(apiLevel: ServerFeatures.Level.nextUp)
        #expect(services.rows.available)
        #expect(!services.rows.formats)
        let editor = RowEditorModel(rows: services.rows, screen: .home)
        await editor.load()
        #expect(!editor.rows.contains(where: editor.offersFormat))
        #expect(!editor.offersFormats)
        #expect(editor.line(row("recentlyReleased", in: editor)) == "Built in")
        #expect(row("recentlyAddedMovies", in: editor).title == "Recently added · Movies", "an older server's titles lead with the category")
        #expect(editor.intro() == "Drag a row by its handle to move it. The featured title stays above these rows. Your rows are the same on all your devices.")
        #expect(editor.tvIntro == "Move rows up and down, and hide the ones you don’t want. The featured title stays above them.")
        #expect(editor.tvKeptCards == nil)
        #expect(editor.resetNote == "Puts Home back to the household’s default rows and order.")
        editor.setStyle("recentlyAddedMovies", .wide)
        #expect(!editor.changed, "nothing to change")
        #expect(editor.placements.allSatisfy { $0.style == nil })
    }

    @Test func aRowNeedsBothFormatsAndTheServersLevel() {
        let both = RowLayoutEntry(id: "list:4", title: "Trending", style: .poster, styles: [.poster, .wide], defaultStyle: .poster,
                                  kind: .list, hidden: false, shown: true, listID: 4, owner: .everyone)
        #expect(both.takesEitherFormat)
        var posterOnly = both
        posterOnly.styles = [.poster]
        #expect(!posterOnly.takesEitherFormat)
        var none = both
        none.styles = []
        #expect(!none.takesEitherFormat)

        let editor = RowEditorModel(rows: StyledRows(formats: false, rows: [both]), screen: .home)
        #expect(!editor.offersFormat(both), "a server below 41 that somehow sent styles still offers none")
        let newer = RowEditorModel(rows: StyledRows(formats: true, rows: [both]), screen: .home)
        #expect(newer.offersFormat(both))
        #expect(!newer.offersFormat(posterOnly))
        var episodes = both
        episodes.style = .episode
        #expect(!newer.offersFormat(episodes), "a row drawn some other way isn't switched from here")
    }

    // MARK: The words

    @Test func theEditorSaysWhereTheChoiceIs() async throws {
        let services = fakes()
        let editor = RowEditorModel(rows: services.rows, screen: .home)
        await editor.load()
        #expect(editor.intro() == "Drag a row by its handle to move it. A row of titles shows posters or wide cards: choose with the button beside Hide. The featured title stays above these rows. Your rows are the same on all your devices.")
        #expect(editor.tvIntro == "Move rows up and down, and hide the ones you don’t want. Show a row of titles as posters or wide cards. The featured title stays above them.")
        #expect(editor.tvKeptCards == "Continue watching, Live TV and the episode rows keep their cards.")
        #expect(editor.resetNote == "Puts Home back to the household’s default rows, order and formats.")
        #expect(editor.resetMessage == "Home goes back to the household’s default rows, order and formats. Lists stay as they are.")

        let movies = RowEditorModel(rows: services.rows, screen: .library(FakeData.movieLibrary), screenName: "Movies")
        await movies.load()
        #expect(movies.tvKeptCards == nil, "a library's rows are all titles")
    }

    @Test func theFormatsAreNamedAlikeEverywhere() {
        #expect(RowFormatWords.name(.poster) == "Posters")
        #expect(RowFormatWords.name(.wide) == "Wide cards")
        #expect(RowFormatWords.detail(.poster) == "Tall pictures, more across")
        #expect(RowFormatWords.detail(.wide) == "Each title’s backdrop, fewer across")
        #expect(RowFormatWords.menuTitle("Movies · Recently added") == "Show Movies · Recently added as")
        #expect(RowFormatWords.other(.poster) == .wide)
        #expect(RowFormatWords.other(.wide) == .poster)
        #expect(RowFormatWords.tvAction(from: .poster) == "Show as wide cards")
        #expect(RowFormatWords.tvAction(from: .wide) == "Show as posters")
        #expect(RowFormatWords.tvActionLabel("Top rated this year", from: .poster) == "Show Top rated this year as wide cards")
        #expect(RowFormatWords.tvActionLabel("Top rated this year", from: .wide) == "Show Top rated this year as posters")
    }

    // MARK: Choosing

    @Test func choosingAFormatWaitsForDoneAndIsSavedWithTheOrder() async throws {
        let services = fakes()
        let rows = try #require(services.rows as? FakeRowsRepository)
        let editor = RowEditorModel(rows: rows, screen: .home)
        await editor.load()
        editor.setStyle("recentlyAddedMovies", .wide)
        #expect(row("recentlyAddedMovies", in: editor).style == .wide)
        #expect(editor.line(row("recentlyAddedMovies", in: editor)) == "Built in · Wide cards")
        #expect(editor.changed)
        #expect(rows.saved[.home] == nil, "nothing is sent before Done")
        editor.setStyle("continue", .wide)
        #expect(row("continue", in: editor).style == .continue, "Continue watching keeps its cards")

        let placements = editor.placements
        #expect(placements.first { $0.id == "recentlyAddedMovies" }?.style == .wide)
        #expect(placements.first { $0.id == "recentlyReleased" }?.style == .wide)
        #expect(placements.first { $0.id == "list:9001" }?.style == .poster)
        #expect(placements.first { $0.id == "continue" }?.style == nil)
        #expect(placements.first { $0.id == "list:9003" } == RowPlacement(id: "list:9003", hidden: true, style: .poster))

        #expect(await editor.save())
        let saved = try #require(rows.saved[.home])
        #expect(saved.first { $0.id == "recentlyAddedMovies" }?.style == .wide)
        #expect(saved.first { $0.id == "recentlyReleased" }?.style == nil, "the row's default is kept as no choice")
        #expect(!editor.changed)

        // Home draws the row as chosen.
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: rows)
        await model.retry()
        let drawn = try #require(model.state.value?.rows?.first { $0.id == "recentlyAddedMovies" })
        #expect(drawn.style == .wide)
        #expect(drawn.typeFirst)
        #expect(drawn.heading.title == "Movies")
        #expect(drawn.heading.detail == "Recently added")
    }

    @Test func choosingTheSameFormatChangesNothing() async throws {
        let services = fakes()
        let editor = RowEditorModel(rows: services.rows, screen: .home)
        await editor.load()
        editor.setStyle("recentlyReleased", .wide)
        #expect(!editor.changed)
    }

    @Test func onAppleTVAFormatIsSavedAtOnce() async throws {
        let services = fakes()
        let rows = try #require(services.rows as? FakeRowsRepository)
        let editor = RowEditorModel(rows: rows, screen: .library(FakeData.movieLibrary), screenName: "Movies", autosave: true)
        await editor.load()
        let titles = try #require(editor.rows.first(where: editor.offersFormat))
        editor.setStyle(titles.id, RowFormatWords.other(try #require(titles.style)))
        await editor.pendingSave?.value
        #expect(rows.saved[.library(FakeData.movieLibrary)]?.first { $0.id == titles.id }?.style == RowFormatWords.other(try #require(titles.style)))
    }

    @Test func resetPutsTheHouseholdsFormatsBack() async throws {
        let services = fakes()
        let rows = try #require(services.rows as? FakeRowsRepository)
        let editor = RowEditorModel(rows: rows, screen: .home)
        await editor.load()
        editor.setStyle("recentlyAddedShows", .wide)
        #expect(await editor.save())
        await editor.reset()
        #expect(row("recentlyAddedShows", in: editor).style == .poster)
        #expect(rows.saved[.home] == nil)
    }

    @Test func theFakesRefuseAFormatTheRowDoesNotTake() async throws {
        let services = fakes()
        let rows = try #require(services.rows as? FakeRowsRepository)
        await #expect(throws: APIError.self) {
            _ = try await rows.saveLayout([RowPlacement(id: "continue", style: .wide)], for: .home)
        }
    }

    // MARK: Wide cards

    @Test func aWideCardShowsTheDateOnlyInRecentlyReleased() throws {
        let released = ScreenRow(id: "recentlyReleased", style: .wide, title: "Movies · Recently released", items: home.recentlyReleased, typeFirst: true)
        let first = try #require(home.recentlyReleased.first)
        #expect(released.wideCardDate(first) == "Oct 17, 2026")
        #expect(released.wideCardLine(first) == nil, "the date is on the picture")

        let added = ScreenRow(id: "recentlyAddedMovies", style: .wide, title: "Movies · Recently added", items: home.recentlyAddedMovies, typeFirst: true)
        let movie = try #require(home.recentlyAddedMovies.first)
        #expect(added.wideCardDate(movie) == nil, "a release date isn't news in Recently added")
        #expect(added.wideCardLine(movie) == movie.gridSubtitle, "the line a poster in the row shows")
        #expect(added.wideCardLine(movie) != nil)

        let list = ScreenRow(id: "list:9001", style: .wide, title: "Top rated science fiction", items: home.recentlyAddedMovies, listID: 9001)
        #expect(list.wideCardDate(movie) == nil)
        #expect(list.wideCardLine(movie) == movie.gridSubtitle)
    }

    // MARK: The panel's kicker

    @Test func theKickerFollowsTheRowNotItsFormat() throws {
        // Recently released as posters still leads with its date.
        let released = ScreenRow(id: "recentlyReleased", style: .poster, title: "Movies · Recently released", items: home.recentlyReleased, typeFirst: true)
        #expect(try #require(RowPanel.panel(for: released, card: nil, today: testToday)).kicker == "Released Oct 17, 2026")

        // Recently added as wide cards is the category and the card's line, never "Released".
        let added = ScreenRow(id: "recentlyAddedMovies", style: .wide, title: "Movies · Recently added", items: home.recentlyAddedMovies, typeFirst: true)
        #expect(try #require(RowPanel.panel(for: added, card: nil, today: testToday)).kicker == "Recently added · today")
        let shows = ScreenRow(id: "recentlyAddedShows", style: .wide, title: "TV Shows · Recently added", items: home.recentlyAddedShows, typeFirst: true)
        #expect(try #require(RowPanel.panel(for: shows, card: nil, today: testToday)).kicker == "Recently added · S03 E07 · added today")

        // A list as wide cards keeps its rank.
        let list = ScreenRow(id: "list:9001", style: .wide, title: "Top rated science fiction", items: Array(home.recentlyAddedMovies.prefix(3)), listID: 9001)
        let third = try #require(RowPanel.panel(for: list, card: home.recentlyAddedMovies[2].cardID, today: testToday))
        #expect(third.kicker == "#3 on the list")
    }

    @Test func theCategoryIsTheTitlesSecondPartFromLevel41() {
        let typeFirst = ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Movies · Recently added", typeFirst: true)
        #expect(typeFirst.category == "Recently added")
        #expect(typeFirst.heading.title == "Movies")
        let older = ScreenRow(id: "recentlyAddedMovies", style: .poster, title: "Recently added · Movies")
        #expect(older.category == "Recently added")
        let list = ScreenRow(id: "list:9", style: .poster, title: "Rainy Sunday", typeFirst: true)
        #expect(list.category == "Rainy Sunday", "a title with no dot is all category")
        #expect(ScreenRow(id: "recentlyReleased", style: .wide, title: "x").isRecentlyReleased)
        #expect(!ScreenRow(id: "recentlyAddedMovies", style: .wide, title: "x").isRecentlyReleased)
    }

    @Test func moreToWatchLabelsACardWithItsRowsCategory() async throws {
        let services = fakes()
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: services.rows)
        await model.retry()
        let rows = try #require(model.state.value?.rows)
        let cards = MoreToWatch.cards(lead: nil, rows: rows)
        let added = try #require(cards.first { $0.rowID == "recentlyAddedShows" })
        #expect(added.label == "Recently added", "not the type the heading leads with")
    }

    // MARK: The fakes

    @Test func theFakesCanLeaveACardWithAPosterAndNoBackdrop() async throws {
        let services = fakes()
        let rows = try #require(services.rows as? FakeRowsRepository)
        rows.missingBackdrop = 1
        let model = HomeModel(library: services.library, auth: services.auth, navigator: Navigator(), rows: rows)
        await model.retry()
        let released = try #require(model.state.value?.rows?.first { $0.id == "recentlyReleased" })
        let items = released.items
        #expect(items.count >= 3)
        #expect(items[0].backdropPath == nil)
        #expect(items[0].posterPath == FakeBackdrops.posterPath(for: items[0].title))
        #expect(items[1].backdropPath != nil)
        #expect(items[2].backdropPath == nil)
        #expect(items[2].posterPath == nil)
        let poster = try #require(FakeBackdrops.url(items[0].posterPath, size: .w342))
        #expect(poster.absoluteString.contains("shape=poster"))
    }

    // MARK: Helpers

    private func row(_ id: String, in editor: RowEditorModel) -> RowLayoutEntry {
        editor.rows.first { $0.id == id }!
    }
}

/// A rows service whose layout is fixed, at a level that does or doesn't keep formats.
@MainActor
private final class StyledRows: RowsRepository {
    let formats: Bool
    let entries: [RowLayoutEntry]
    init(formats: Bool, rows: [RowLayoutEntry]) {
        self.formats = formats
        entries = rows
    }

    var available: Bool { true }
    func libraryRows(libraryID: Int) async throws -> [ScreenRow] { [] }
    func layout(_ screen: RowScreen) async throws -> RowLayout { RowLayout(screen: screen, rows: entries, customized: false) }
    func saveLayout(_ rows: [RowPlacement], for screen: RowScreen) async throws -> RowLayout { try await layout(screen) }
    func resetLayout(_ screen: RowScreen) async throws -> RowLayout { try await layout(screen) }
    func lists() async throws -> [MediaList] { [] }
    func list(id: Int) async throws -> MediaList { throw APIError(status: 404, message: "No list.") }
    func entries(listID: Int, offset: Int, limit: Int, sort: ListSort?, mediaType: MediaType?) async throws -> MediaListEntries {
        throw APIError(status: 404, message: "No list.")
    }
    func refresh(listID: Int) async throws -> MediaList { throw APIError(status: 404, message: "No list.") }
    func delete(listID: Int) async throws {}
    func changes() -> AsyncStream<Void> { AsyncStream { _ in } }
}
