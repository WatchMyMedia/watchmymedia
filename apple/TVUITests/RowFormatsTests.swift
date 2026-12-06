import XCTest

/// Settings › Home rows on a server that keeps each row's format
/// (`-fakesRowFormats`, API level 41): a row of titles has Show as wide cards
/// or Show as posters among its chips, which saves at once and keeps focus,
/// now reading the other way; Continue watching has none. Runs in
/// `make apple-tv-test-sim`.
final class RowFormatsTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    func testAFormatChipTurnsARowToWideCardsAndKeepsFocus() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows", "-fakesRowFormats", "-tab", "settings", "-homeRowsSettings"]
        app.launch()
        let chip = app.buttons["format-recentlyAddedMovies"]
        XCTAssertTrue(chip.waitUntilExists(timeout: 20), "Home rows is open, with a format chip on Movies · Recently added")
        XCTAssertEqual(chip.label, "Show Movies · Recently added as wide cards")
        XCTAssertFalse(app.buttons["format-continue"].exists, "Continue watching keeps its cards")
        let row = app.descendants(matching: .any)["editor-recentlyAddedMovies"]
        XCTAssertTrue(row.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "Built in · Posters")).count > 0, "the row's line names its format")
        XCTAssertEqual(app.buttons["format-recentlyReleased"].label, "Show Movies · Recently released as posters", "Recently released is wide by default")

        // Down the Move up column to the row, then Right past Move down to its chip.
        let up = app.buttons["Move Movies · Recently added up"]
        XCTAssertTrue(app.waitForFocusedButton { $0.hasPrefix("Move ") }, "focus starts on a row's Move up")
        for _ in 0..<20 where !up.hasFocus {
            app.press(.down, thenWaitForFocusToMove: 3)
        }
        XCTAssertTrue(up.waitForFocus(), "focus reaches the row")
        app.press(.right, thenWaitForFocusToMove: 3)
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(chip.waitForFocus(), "Right twice reaches the format chip")

        remote.press(.select)
        XCTAssertTrue(chip.waitForLabel(containing: "as posters"), "the chip reads the other way")
        XCTAssertEqual(chip.label, "Show Movies · Recently added as posters")
        XCTAssertTrue(chip.hasFocus, "and keeps focus")
        let line = NSPredicate(format: "label CONTAINS %@", "Built in · Wide cards")
        XCTAssertTrue(eventually(timeout: 5) { row.descendants(matching: .any).matching(line).count > 0 }, "the row's line names its format")
    }
}
