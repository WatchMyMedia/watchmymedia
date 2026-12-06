import XCTest

/// Home rows on a server that keeps each row's format (`-fakesRowFormats`,
/// API level 41), on iPhone and iPad: a row of titles has a Posters or Wide
/// cards menu beside Hide; Continue watching has none. The choice waits for
/// Done, and Home then draws the row as wide cards. Runs through the
/// WatchMyMediaE2E scheme (`-only-testing:WatchMyMediaUITests/RowFormatsTests`).
final class RowFormatsTests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    func testAFormatMenuTurnsARowToWideCardsOnDone() throws {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows", "-fakesRowFormats", "-editRows"]
        app.launch()
        defer { app.terminate() }

        let menu = app.buttons["format-recentlyAddedMovies"]
        XCTAssertTrue(menu.waitForExistence(timeout: 20), "Home rows is open, with a format menu on Movies · Recently added")
        XCTAssertEqual(menu.label, "Show Movies · Recently added as")
        XCTAssertEqual(menu.value as? String, "Posters")
        XCTAssertFalse(app.buttons["format-continue"].exists, "Continue watching keeps its cards")
        XCTAssertEqual(app.buttons["format-recentlyReleased"].value as? String, "Wide cards", "Recently released is wide by default")
        XCTAssertTrue(lineSays(app, "recentlyAddedMovies", "Built in · Posters"), "the row's line names its format")

        for _ in 0..<6 where !menu.isHittable { app.swipeUp(velocity: .slow) }
        menu.tap()
        let wide = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Wide cards")).firstMatch
        XCTAssertTrue(wide.waitForExistence(timeout: 5), "the menu offers Wide cards")
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Posters")).firstMatch.exists, "and Posters")
        wide.tap()
        XCTAssertTrue(waitUntil { (menu.value as? String) == "Wide cards" }, "the menu shows the choice: \(menu.value ?? "")")
        XCTAssertTrue(lineSays(app, "recentlyAddedMovies", "Built in · Wide cards"), "and so does the row's line")

        app.buttons["rowsDone"].tap()
        XCTAssertTrue(waitUntil { !app.buttons["rowsDone"].exists }, "Done saves and closes")

        // Home draws the row's cards wide.
        let row = app.descendants(matching: .any)["row-recentlyAddedMovies"]
        XCTAssertTrue(row.waitForExistence(timeout: 10))
        let card = row.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Dead Reckoning Bay")).firstMatch
        for _ in 0..<10 where !(card.exists && app.windows.firstMatch.frame.contains(card.frame)) {
            app.windows.firstMatch.swipeUp(velocity: .slow)
        }
        XCTAssertTrue(card.exists, "the row's first card")
        XCTAssertGreaterThan(card.frame.width, card.frame.height, "is a wide card: \(card.frame)")
    }

    /// The editor row's words include `text`.
    @MainActor
    private func lineSays(_ app: XCUIApplication, _ id: String, _ text: String) -> Bool {
        let row = app.descendants(matching: .any)["editor-\(id)"]
        return waitUntil(timeout: 5) { row.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).count > 0 || (row.label as String).contains(text) }
    }

    @MainActor
    private func waitUntil(timeout: TimeInterval = 10, _ condition: @escaping () -> Bool) -> Bool {
        let expectation = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in condition() }, object: nil)
        return XCTWaiter().wait(for: [expectation], timeout: timeout) == .completed
    }
}
