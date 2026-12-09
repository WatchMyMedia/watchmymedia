import XCTest

/// A Home row's See all on Apple TV, on the fakes with
/// arranged rows: Recently aired ends in a card that says where it goes; with
/// it focused the words stay on the row's last episode; Select opens TV
/// Shows (already visited, so its grid is alive) sorted Last aired with focus
/// in the grid, below the tab's own rows; Menu goes back to Home with focus
/// on the card. A poster row's card (Recently added · TV Shows) fits its
/// words. Runs in `make apple-tv-test-sim`.
final class SeeAllTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    func testARowsSeeAllCardOpensItsLibrarySortedTheRowsWay() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows", "-tab", "tvShows"]
        app.launch()
        let sort = app.buttons["Sort by"]
        XCTAssertTrue(sort.waitUntilExists(timeout: 15), "TV Shows first, so the link reaches a grid that is already there")
        XCTAssertTrue(sort.wait(until: NSPredicate(format: "value == %@", "Date added"), timeout: 10))
        XCTAssertTrue(app.waitForFocusedButton(timeout: 15) { _ in true }, "the tab bar has focus")
        // Into the tab's rows, then Menu goes Home (Menu in the tab bar would leave the app).
        app.press(.down, thenWaitForFocusToMove: 5)
        XCTAssertFalse(app.tabBars.buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch.exists, "focus is in TV Shows")
        remote.press(.menu)
        let first = app.homeFirstCard
        XCTAssertTrue(first.waitUntilExists(timeout: 15), "Home shows its first row")
        XCTAssertTrue(app.waitForFocusedButton(timeout: 15) { _ in true }, "the tab bar has focus")
        remote.press(.down)
        XCTAssertTrue(first.waitForFocus(), "Down from the tab bar lands on the first row's first card")

        // Recently aired is the fourth row: Continue watching, Recently added · TV Shows and a list come first.
        let panel = app.homeWords
        let row = app.homeRow("recentlyAired")
        let inRow = row.buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch
        for _ in 0..<3 { app.press(.down, thenWaitForFocusToMove: 5) }
        XCTAssertTrue(inRow.waitUntilExists(timeout: 10), "Down moves Recently aired into place: \(app.focusedButton.label)")

        // ▶ to the row's end: See all comes after the last episode, and the words stay on that episode.
        let card = app.buttons["See all TV shows, by last aired"]
        var lastEpisode = panel.lookedAt?.label ?? ""
        for _ in 0..<12 where card.lookedAt?.hasFocus != true {
            lastEpisode = panel.lookedAt?.label ?? lastEpisode
            app.press(.right, thenWaitForFocusToMove: 3)
        }
        XCTAssertTrue(card.waitForFocus(timeout: 5), "the row ends in See all")
        XCTAssertFalse(lastEpisode.isEmpty)
        XCTAssertFalse(eventually(timeout: 1.5) { panel.lookedAt?.label != lastEpisode },
                       "the words stay on the last episode: \(panel.label), was \(lastEpisode)")
        shot("Recently aired ends in See all; the words stay on the last episode")

        remote.press(.select)
        XCTAssertTrue(sort.waitUntilExists(timeout: 10), "TV Shows opens")
        XCTAssertTrue(sort.wait(until: NSPredicate(format: "value == %@", "Last aired"), timeout: 10), "sorted the row's way: \(sort.value ?? "")")
        let allShows = app.staticTexts["All shows"]
        XCTAssertTrue(allShows.waitUntilExists(timeout: 10))
        XCTAssertTrue(eventually(timeout: 10) {
            guard let focused = app.focusedButton.lookedAt, let heading = allShows.lookedAt else { return false }
            return focused.frame.minY > heading.frame.maxY && app.windows.firstMatch.frame.contains(focused.frame)
        }, "focus is on the grid, below the tab's own rows: \(app.focusedButton.label)")
        shot("TV Shows at its grid, sorted Last aired")

        remote.press(.menu)
        XCTAssertTrue(card.waitForFocus(timeout: 10), "Menu goes back to Home with focus on See all: \(app.focusedButton.label)")
        // The row's frame runs on past the screen's right edge with its cards, so its top is what places it:
        // a row of 16:9 cards in place starts at 573 pt; tvOS's own scroll to the card left it at 655.
        XCTAssertTrue(eventually(timeout: 5) { row.exists && row.frame.minY > 0 && row.frame.minY < 600 }, "Recently aired is in place: \(row.frame)")
        XCTAssertTrue(panel.waitForLabel(containing: lastEpisode, timeout: 5), "the words still on the last episode: \(panel.label)")
        shot("Menu: back on Recently aired, See all focused")

        // Up past the list row to Recently added · TV Shows, a poster row, and along it to its card.
        for _ in 0..<2 { app.press(.up, thenWaitForFocusToMove: 5) }
        let posterCard = app.buttons["See all TV shows, by date added"]
        for _ in 0..<14 where posterCard.lookedAt?.hasFocus != true { app.press(.right, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(posterCard.waitForFocus(timeout: 5), "Recently added · TV Shows ends in See all too")
        shot("A poster row's See all card")
    }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
