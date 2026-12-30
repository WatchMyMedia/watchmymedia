import UIKit
import XCTest

/// Selecting several titles on iPhone and iPad, on the fakes with a server
/// that has it (`-fakesSelect`): a library's selecting mode, a show's episodes
/// deleted with the run's line over the show's page, and Mark watched up to here.
final class SelectSeveralTests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    func testEpisodesDeletedFromAShowSayHowTheRunWentOnItsPage() {
        let app = launch("watchmymedia://shows/100?season=2")
        defer { app.terminate() }
        let menu = app.buttons["season-download-menu"]
        XCTAssertTrue(menu.waitForExistence(timeout: 20))
        menu.tap()
        app.buttons["Select episodes…"].tap()
        let all = app.buttons["Select all of Season 2"]
        XCTAssertTrue(all.waitForExistence(timeout: 15))
        XCTAssertTrue(waitUntil { all.isEnabled }, "once the season has loaded")
        let count = app.staticTexts["episode-picker-count"]
        XCTAssertEqual(count.label, "0 selected")
        all.tap()
        XCTAssertTrue(waitUntil { count.label == "5 selected" }, count.label)
        shot("Every episode of a season ticked")

        app.buttons["select-more"].firstMatch.tap()
        app.buttons["select-delete"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Delete 5 episodes of Harbor Lights?"].waitForExistence(timeout: 15))
        let confirm = app.buttons["bulk-delete-confirm"]
        XCTAssertTrue(waitUntil { confirm.isEnabled })
        confirm.tap()

        // The show's page is pushed over the tab's own: the line has to be on it too.
        let done = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Deleted 5 episodes, ")).firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 20), "the run's line, over the show's page")
        XCTAssertTrue(waitUntil { done.isHittable }, "in sight")
        XCTAssertFalse(count.exists, "the list closed")
        shot("The run's line over the show's page")
        app.buttons["delete-run-dismiss"].firstMatch.tap()
        XCTAssertTrue(waitUntil { !done.exists }, "until it is dismissed")
    }

    @MainActor
    func testALibrarySelectsTitlesAndCancelClearsThem() {
        let app = launch("watchmymedia://movies")
        defer { app.terminate() }
        let movies = app.tabBars.buttons["Movies"].firstMatch
        (movies.waitForExistence(timeout: 20) ? movies : app.buttons["Movies"].firstMatch).tap()
        let more = app.buttons["library-more"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 10))
        if UIDevice.current.userInterfaceIdiom == .pad {
            XCTAssertTrue(app.buttons["Sort by"].firstMatch.isHittable, "Sort keeps its place in the bar")
        }
        more.tap()
        app.buttons["Select"].firstMatch.tap()
        let count = app.staticTexts["select-count"].firstMatch
        XCTAssertTrue(count.waitForExistence(timeout: 10))
        XCTAssertEqual(count.label, "0 selected")
        XCTAssertFalse(app.buttons["select-mark"].firstMatch.isEnabled, "nothing to act on yet")
        app.buttons["select-all"].firstMatch.tap()
        XCTAssertTrue(waitUntil { count.label != "0 selected" }, count.label)
        XCTAssertTrue(app.buttons["select-mark"].firstMatch.isEnabled)
        shot("A library with its titles ticked")
        app.buttons["select-cancel"].firstMatch.tap()
        XCTAssertTrue(waitUntil { !count.exists }, "Cancel ends selecting")
    }

    /// An iPad held upright hasn't room in the top bar for every action and
    /// Cancel once Select all reads Deselect all, and the system moves what
    /// doesn't fit into its ⋯. Each must still be offered once, in the bar or
    /// there, and a row there must do what it says: the ⋯ once held one row
    /// named Mark watched that opened More's items.
    @MainActor
    func testEveryActionInTheIPadBarIsOfferedOnceAndDoesWhatItSays() throws {
        guard UIDevice.current.userInterfaceIdiom == .pad else { throw XCTSkip("The iPhone's actions have a bar of their own.") }
        let app = launch("watchmymedia://movies")
        defer { app.terminate() }
        let movies = app.tabBars.buttons["Movies"].firstMatch
        (movies.waitForExistence(timeout: 20) ? movies : app.buttons["Movies"].firstMatch).tap()
        let more = app.buttons["library-more"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 10))
        more.tap()
        app.buttons["Select"].firstMatch.tap()
        let all = app.buttons["select-all"].firstMatch
        XCTAssertTrue(all.waitForExistence(timeout: 10))
        all.tap()
        XCTAssertTrue(waitUntil { all.label == "Deselect all" }, all.label)

        let actions = [("select-mark", "Mark watched"), ("select-watchlist", "Add to watchlist…"), ("select-download", "Download"),
                       ("select-more", "More"), ("select-cancel", "Cancel")]
        let folded = actions.filter { id, _ in
            let button = app.buttons[id].firstMatch
            return !(button.exists && button.isHittable)
        }.map(\.1)
        shot("iPad upright, everything ticked")
        guard !folded.isEmpty else { return }

        XCTAssertEqual(openOverflow(app), folded, "what the bar has no room for, each once, in the bar's order")
        shot("The bar's ⋯")
        closeMenu(app)
        for label in folded {
            _ = openOverflow(app)
            menuRow(label, app).tap()
            switch label {
            case "Mark watched":
                let banner = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "marked watched")).firstMatch
                XCTAssertTrue(banner.waitForExistence(timeout: 10), "Mark watched marks")
                app.buttons["select-undo"].firstMatch.tap()
            case "Add to watchlist…":
                XCTAssertTrue(app.staticTexts["Add to watchlist"].waitForExistence(timeout: 10), "Add to watchlist… asks which")
                closeMenu(app)
            case "Download":
                XCTAssertTrue(app.buttons["download-season-confirm"].waitForExistence(timeout: 30), "Download opens its sheet")
                app.navigationBars["Download"].buttons["Cancel"].tap()
            case "More":
                XCTAssertTrue(menuRow("Remove from Continue watching", app).waitForExistence(timeout: 10), "More opens its items")
                XCTAssertTrue(menuRow("Delete…", app).exists)
                closeMenu(app)
            default:
                XCTAssertTrue(waitUntil { !all.exists }, "Cancel ends selecting")
            }
            XCTAssertTrue(waitUntil { !self.menuRows(app).firstMatch.exists }, "the menu closed")
        }
    }

    @MainActor
    func testMarkWatchedUpToHereSaysHowManyAndUndoes() {
        let app = launch("watchmymedia://shows/100?season=3&episode=100035")
        defer { app.terminate() }
        let more = app.buttons["More"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        let item = app.buttons["episode-mark-through"].firstMatch
        more.tap()
        XCTAssertTrue(item.waitForExistence(timeout: 10))
        item.tap()
        let banner = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "episodes marked watched, up to S")).firstMatch
        XCTAssertTrue(banner.waitForExistence(timeout: 10))
        shot("Marked watched up to here, with Undo")
        app.buttons["through-undo"].firstMatch.tap()
        XCTAssertTrue(waitUntil { !banner.exists }, "Undo takes the banner away")
    }

    @MainActor
    private func launch(_ link: String) -> XCUIApplication {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesSelect", "-open", link]
        app.launch()
        return app
    }

    /// Opens the bar's ⋯ (the system's, not the selection's More) and gives its rows' names.
    @MainActor
    private func openOverflow(_ app: XCUIApplication) -> [String] {
        let overflow = app.buttons.matching(NSPredicate(format: "label == 'More' AND identifier != 'select-more'")).firstMatch
        XCTAssertTrue(overflow.waitForExistence(timeout: 10), "the bar's ⋯")
        overflow.tap()
        XCTAssertTrue(menuRows(app).firstMatch.waitForExistence(timeout: 10), "the ⋯ opened")
        return menuRows(app).allElementsBoundByIndex.map(\.label)
    }

    /// An open menu's rows.
    @MainActor
    private func menuRows(_ app: XCUIApplication) -> XCUIElementQuery { app.collectionViews.buttons }

    @MainActor
    private func menuRow(_ label: String, _ app: XCUIApplication) -> XCUIElement { menuRows(app)[label].firstMatch }

    /// Closes an open menu or popover with a tap outside it, in the page's
    /// margin, where no poster is.
    @MainActor
    private func closeMenu(_ app: XCUIApplication) {
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.01, dy: 0.6)).tap()
    }

    @MainActor
    private func waitUntil(timeout: TimeInterval = 15, _ done: @escaping @MainActor () -> Bool) -> Bool {
        let end = Date(timeIntervalSinceNow: timeout)
        while Date() < end {
            if done() { return true }
            RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.2))
        }
        return done()
    }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
