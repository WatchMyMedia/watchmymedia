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

        // Continue watching is the first row, on screen as the sheet opens.
        XCTAssertTrue(app.buttons["hide-continue"].waitForExistence(timeout: 20), "Home rows is open")
        XCTAssertFalse(app.buttons["format-continue"].exists, "Continue watching keeps its cards")

        // The list draws only the rows on screen: scroll to Movies · Recently added.
        let menu = app.buttons["format-recentlyAddedMovies"]
        XCTAssertTrue(reveal(menu, in: app), "a format menu on Movies · Recently added")
        XCTAssertEqual(menu.label, "Show Movies · Recently added as")
        XCTAssertEqual(menu.value as? String, "Posters")
        XCTAssertTrue(lineSays(app, "recentlyAddedMovies", "Built in · Posters"), "the row's line names its format")

        menu.tap()
        let wide = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Wide cards")).firstMatch
        XCTAssertTrue(wide.waitForExistence(timeout: 5), "the menu offers Wide cards")
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Posters")).firstMatch.exists, "and Posters")
        wide.tap()
        XCTAssertTrue(waitUntil { (menu.value as? String) == "Wide cards" }, "the menu shows the choice: \(menu.value ?? "")")
        XCTAssertTrue(lineSays(app, "recentlyAddedMovies", "Built in · Wide cards"), "and so does the row's line")

        let released = app.buttons["format-recentlyReleased"]
        XCTAssertTrue(reveal(released, in: app), "Movies · Recently released has a menu too")
        XCTAssertEqual(released.value as? String, "Wide cards", "and is wide by default")

        app.buttons["rowsDone"].tap()
        XCTAssertTrue(waitUntil { !app.buttons["rowsDone"].exists }, "Done saves and closes")

        // Home draws the row's cards wide. Its first card says when it was
        // added; the same title in Recently released says when it was released.
        let card = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@ AND label CONTAINS %@", "Dead Reckoning Bay", "added")).firstMatch
        XCTAssertTrue(reveal(card, in: app, swipes: 14), "the row's first card is on Home")
        XCTAssertGreaterThan(card.frame.width, card.frame.height, "and is a wide card: \(card.frame)")
    }

    /// Scrolls down until `element`'s middle is on screen, clear of the bars
    /// at the top and bottom. (`isHittable` fails the test, rather than
    /// answering, for an element the list has made but not scrolled to.)
    @MainActor
    private func reveal(_ element: XCUIElement, in app: XCUIApplication, swipes: Int = 8) -> Bool {
        let window = app.windows.firstMatch
        func shown() -> Bool {
            guard element.exists else { return false }
            let frame = element.frame
            return !frame.isEmpty && window.frame.insetBy(dx: 0, dy: 110).contains(CGPoint(x: frame.midX, y: frame.midY))
        }
        if waitUntil(timeout: 3, shown) { return true }
        for _ in 0..<swipes {
            window.swipeUp(velocity: .slow)
            if waitUntil(timeout: 2, shown) { return true }
        }
        return false
    }

    /// The editor row's words (its title and line, one element) include `text`.
    @MainActor
    private func lineSays(_ app: XCUIApplication, _ id: String, _ text: String) -> Bool {
        let words = app.descendants(matching: .any)["editor-\(id)"]
        return waitUntil(timeout: 5) { words.exists && words.label.contains(text) }
    }

    @MainActor
    private func waitUntil(timeout: TimeInterval = 10, _ condition: @escaping () -> Bool) -> Bool {
        let expectation = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in condition() }, object: nil)
        return XCTWaiter().wait(for: [expectation], timeout: timeout) == .completed
    }
}
