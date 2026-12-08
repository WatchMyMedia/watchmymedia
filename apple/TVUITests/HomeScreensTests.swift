import XCTest

/// Home on the fakes with arranged rows, one row in place at a time: it
/// opens on the first row's first card under the tab bar, the focused card's
/// words above the row and the next row's name at the screen's foot. ▼ moves
/// the next row into place and the tab bar scrolls away; ▲ comes back, to
/// the card each row had, and from the first row reaches the tab bar. Menu
/// from anywhere goes to the first row's first card, then is the system's.
/// The last row has the end's line under it, and the end's Back to the top
/// returns to the first card. Runs in `make apple-tv-test-sim`.
final class HomeScreensTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    private func launch(_ arguments: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows"] + arguments
        app.launch()
        return app
    }

    /// Waits until `element` has focus.
    @MainActor
    private func focused(_ element: XCUIElement, timeout: TimeInterval = 10) -> Bool {
        element.waitForFocus(timeout: timeout)
    }

    /// Waits until `element` is on screen.
    @MainActor
    private func visible(_ element: XCUIElement, timeout: TimeInterval = 10) -> Bool {
        eventually(timeout: timeout) { element.exists && XCUIApplication().windows.firstMatch.frame.contains(element.frame) }
    }

    /// Waits until the words over the rows speak of `title`.
    @MainActor
    private func wordsSay(_ app: XCUIApplication, _ title: String, timeout: TimeInterval = 10) -> Bool {
        app.homeWords.waitForLabel(containing: title, timeout: timeout)
    }

    /// Waits until a card in Home's row `id` has focus.
    @MainActor
    private func focusIsIn(_ app: XCUIApplication, row id: String, timeout: TimeInterval = 10) -> Bool {
        app.homeRow(id).buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch.waitUntilExists(timeout: timeout)
    }

    /// Waits until the tab bar shows over the first row (`shows`), or has
    /// scrolled away with it.
    @MainActor
    private func tabBar(_ app: XCUIApplication, shows: Bool, timeout: TimeInterval = 10) -> Bool {
        let window = app.windows.firstMatch.frame
        return eventually(timeout: timeout) {
            let bar = app.tabBars.firstMatch
            let onScreen = bar.exists && bar.frame.height > 0 && bar.frame.minY >= window.minY && window.intersects(bar.frame)
            return onScreen == shows
        }
    }

    /// Waits until a tab has focus.
    @MainActor
    private func tabBarHasFocus(_ app: XCUIApplication, timeout: TimeInterval = 10) -> Bool {
        eventually(timeout: timeout) { app.tabBars.buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch.exists }
    }

    /// Home opens on Continue watching's first card under the tab bar, with
    /// its words above the row and the next row's name at the foot; no
    /// large card, no hero buttons, no More to watch.
    @MainActor
    func testHomeOpensOnTheFirstRowsFirstCardUnderTheTabBar() {
        let app = launch()
        let card = app.homeFirstCard
        XCTAssertTrue(focused(card, timeout: 20), "Home opens on its first card: \(app.focusedButton.label)")
        XCTAssertEqual(app.homeFirstRow.identifier, "homeRow-continue", "Continue watching is the first row")
        XCTAssertTrue(card.label.contains("The Quiet Meridian"), "its first card: \(card.label)")
        XCTAssertTrue(wordsSay(app, "The Quiet Meridian"), "the words are the focused card's: \(app.homeWords.label)")
        XCTAssertTrue(app.homeWords.label.contains("23 min left"), "where you were: \(app.homeWords.label)")
        XCTAssertTrue(tabBar(app, shows: true), "the tab bar shows over the first row")

        let window = app.windows.firstMatch.frame
        let next = app.homeRow("recentlyAddedShows")
        XCTAssertTrue(eventually(timeout: 5) { next.exists && next.frame.minY > window.height * 0.8 && next.frame.minY < window.maxY },
                      "the next row starts at the screen's foot: \(next.frame)")
        XCTAssertFalse(app.buttons["Play"].exists, "no hero with buttons: the card is the one thing to press")
        XCTAssertFalse(app.staticTexts["More to watch"].exists)
        shot("Home as it opens")
    }

    /// ▼ moves each row into place and the tab bar scrolls away; a row
    /// that comes back has the card it had; ▲ from the first row reaches
    /// the tab bar.
    @MainActor
    func testDownMovesTheNextRowIntoPlaceAndUpComesBack() {
        let app = launch()
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on its first card")

        remote.press(.down)
        XCTAssertTrue(focusIsIn(app, row: "recentlyAddedShows"), "Down goes to the next row: \(app.focusedButton.label)")
        XCTAssertTrue(wordsSay(app, "Harbor Lights"), "on its first card: \(app.homeWords.label)")
        XCTAssertTrue(tabBar(app, shows: false), "the tab bar has scrolled away")
        let row = app.homeRow("recentlyAddedShows")
        let window = app.windows.firstMatch.frame
        XCTAssertTrue(eventually(timeout: 5) { row.frame.minY > window.minY && row.frame.minY < window.midY }, "the row is in place: \(row.frame)")
        shot("Down: posters in place, the tab bar gone")

        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(wordsSay(app, "The Quiet Meridian"), "▶ moves the words to the next card: \(app.homeWords.label)")
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(wordsSay(app, "Saltmarsh"), app.homeWords.label)

        remote.press(.down)
        XCTAssertTrue(focusIsIn(app, row: "list:9001"), "Down again goes to the list row: \(app.focusedButton.label)")
        remote.press(.up)
        XCTAssertTrue(focusIsIn(app, row: "recentlyAddedShows"))
        XCTAssertTrue(wordsSay(app, "Saltmarsh"), "the row that comes back has the card it had: \(app.homeWords.label)")

        remote.press(.up)
        XCTAssertTrue(focused(app.homeFirstCard), "Up returns to the first row: \(app.focusedButton.label)")
        XCTAssertTrue(tabBar(app, shows: true), "under the tab bar again")
        remote.press(.up)
        XCTAssertTrue(tabBarHasFocus(app), "Up from the first row reaches the tab bar: \(app.focusedButton.label)")
    }

    /// Menu from a later row, and from along the first row, goes to the
    /// first row's first card; from there it is the system's (the tab bar).
    @MainActor
    func testMenuGoesToTheFirstCardThenToTheTabBar() {
        let app = launch()
        let card = app.homeFirstCard
        XCTAssertTrue(focused(card, timeout: 20), "Home opens on its first card")

        remote.press(.down)
        XCTAssertTrue(focusIsIn(app, row: "recentlyAddedShows"))
        remote.press(.down)
        XCTAssertTrue(focusIsIn(app, row: "list:9001"))
        app.press(.right, thenWaitForFocusToMove: 3)
        remote.press(.menu)
        XCTAssertTrue(focused(card), "Menu from a later row goes to the first card: \(app.focusedButton.label)")
        XCTAssertTrue(tabBar(app, shows: true), "under the tab bar")

        app.press(.right, thenWaitForFocusToMove: 3)
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(wordsSay(app, "Saltmarsh"), "two cards along the first row: \(app.homeWords.label), focus on \(app.focusedButton.label)")
        remote.press(.menu)
        XCTAssertTrue(focused(card), "Menu from along the first row goes to its first card: \(app.focusedButton.label)")

        remote.press(.menu)
        XCTAssertTrue(tabBarHasFocus(app), "Menu on the first card goes to the tab bar: \(app.focusedButton.label)")
    }

    /// The last row has the end's line under it; ▼ reaches the end, whose
    /// Back to the top returns to the first card under the tab bar.
    @MainActor
    func testTheLastRowShowsTheEndAndBackToTheTopReturnsToTheFirstCard() {
        let app = launch()
        let card = app.homeFirstCard
        XCTAssertTrue(focused(card, timeout: 20), "Home opens on its first card")
        let last = app.homeRow("recentlyReleased")
        let lastHasFocus = last.buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch
        for _ in 0..<10 where !lastHasFocus.exists { app.press(.down, thenWaitForFocusToMove: 5) }
        XCTAssertTrue(focusIsIn(app, row: "recentlyReleased"), "Down reaches the last row: \(app.focusedButton.label)")
        // The line is read as one element with the buttons after it, ahead of the end's own title.
        let line = app.descendants(matching: .any)["homeEnd"].descendants(matching: .any)
            .matching(NSPredicate(format: "label BEGINSWITH %@", "That's everything on Home")).firstMatch
        XCTAssertTrue(visible(line), "the end's line shows under the last row: \(line.frame)")
        XCTAssertTrue(line.label.contains("Back to the top"), line.label)
        shot("The last row, the end's line under it")

        let edit = app.buttons["editRows"]
        let back = app.buttons["homeBackToTop"]
        remote.press(.down)
        XCTAssertTrue(focused(edit), "Down reaches the end on Edit rows: \(app.focusedButton.label)")
        XCTAssertTrue(visible(back))
        // From a card further along, over Back to the top, Down lands on Edit rows all the same.
        remote.press(.up)
        XCTAssertTrue(focusIsIn(app, row: "recentlyReleased"), "Up goes back to the last row: \(app.focusedButton.label)")
        for _ in 0..<3 { app.press(.right, thenWaitForFocusToMove: 3) }
        remote.press(.down)
        XCTAssertTrue(focused(edit), "Down from further along lands on Edit rows too: \(app.focusedButton.label)")
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(focused(back, timeout: 5), "Back to the top: \(app.focusedButton.label)")
        shot("The end")

        remote.press(.select)
        XCTAssertTrue(focused(card), "Back to the top returns to the first card: \(app.focusedButton.label)")
        XCTAssertTrue(tabBar(app, shows: true), "under the tab bar")
    }

    /// Home's other first screens: nothing in progress opens on the first
    /// row there is, here posters, which have no line about the title under
    /// the tab bar; still loading; and a long title.
    @MainActor
    func testTheFirstScreensOtherStates() {
        var app = launch(["-fakesHome", "pick"])
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on its first card")
        XCTAssertEqual(app.homeFirstRow.identifier, "homeRow-recentlyAddedShows", "nothing in progress: the first row there is")
        XCTAssertFalse(app.homeRow("continue").exists, "no Continue watching")
        XCTAssertTrue(wordsSay(app, "Harbor Lights"))
        XCTAssertFalse(app.homeWords.label.contains("A storm closes the harbour"), "posters first: no line about the title: \(app.homeWords.label)")
        shot("Nothing in progress: posters first")
        app.terminate()

        app = launch(["-fakesHome", "loading"])
        XCTAssertTrue(app.descendants(matching: .any)["homeLoading"].waitUntilExists(timeout: 20))
        shot("Loading")
        app.terminate()

        app = launch(["-fakesHome", "long"])
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20))
        XCTAssertTrue(wordsSay(app, "The Lighthouse Keepers of the Northern Strait"), app.homeWords.label)
        XCTAssertTrue(visible(app.homeFirstCard), "the row keeps its place under a long title")
        shot("A long title")
    }

    /// Continue watching emptied with focus in it, one Remove from Continue
    /// watching at a time: the row stays while focus is on it, then the
    /// next row becomes the first, under the tab bar, with focus on its
    /// first card.
    @MainActor
    func testARowThatEmptiesWithFocusInItHandsFocusToTheNextRow() {
        let app = launch(["-fakesRedesign"])
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on its first card")
        XCTAssertEqual(app.homeFirstRow.identifier, "homeRow-continue")
        let rows = app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "homeRow-"))
        let next = rows.element(boundBy: 1).identifier
        let row = app.homeRow("continue")
        // The menu's items are not buttons to XCUI; Remove is the last.
        let remove = app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "Remove from Continue watching")).firstMatch
        let cards = row.buttons.count
        XCTAssertGreaterThan(cards, 1)
        for left in (1...cards).reversed() {
            XCTAssertTrue(focusIsIn(app, row: "continue", timeout: 5), "focus stays in the row with \(left) cards left")
            remote.press(.select, forDuration: 1.5)
            XCTAssertTrue(remove.waitUntilExists(timeout: 5), "a long press offers Remove from Continue watching")
            for _ in 0..<5 where remove.lookedAt?.hasFocus != true { remote.press(.down) ; _ = eventually(timeout: 1) { remove.lookedAt?.hasFocus == true } }
            remote.press(.select)
            XCTAssertTrue(remove.waitUntilGone(timeout: 5), "choosing closes the menu")
            if left > 1 {
                XCTAssertTrue(eventually(timeout: 5) { row.buttons.count == left - 1 }, "the card has gone")
            }
        }
        XCTAssertTrue(row.waitUntilGone(timeout: 10), "Continue watching has gone")
        XCTAssertTrue(eventually(timeout: 10) { app.homeFirstRow.identifier == next }, "the next row is first: \(app.homeFirstRow.identifier)")
        XCTAssertTrue(focused(app.homeFirstCard), "with focus on its first card: \(app.focusedButton.label)")
        XCTAssertTrue(tabBar(app, shows: true), "under the tab bar")
    }

    /// Nothing in progress on Living room server, so Home opens on the first
    /// row there is. Cabin server's Continue watching is held back
    /// (`-fakesLateContinue`) until the test lets it arrive; before any
    /// press Home then moves to it, at once.
    @MainActor
    func testARowArrivingAboveBeforeAnyPressBecomesWhereHomeOpens() {
        let app = launch(["-fakesServers", "-fakesLateContinue", "-fakesHome", "pick"])
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on its first card")
        XCTAssertFalse(app.homeRow("continue").exists, "Cabin server's Continue watching is held back")
        letCabinsContinueArrive()
        XCTAssertTrue(app.homeRow("continue").waitUntilExists(timeout: 15), "Cabin server's Continue watching arrives")
        XCTAssertTrue(eventually(timeout: 5) { app.homeFirstRow.identifier == "homeRow-continue" }, app.homeFirstRow.identifier)
        XCTAssertTrue(focusIsIn(app, row: "continue"), "focus is on its first card: \(app.focusedButton.label)")
        XCTAssertTrue(focused(app.homeFirstCard))
        XCTAssertTrue(tabBar(app, shows: true), "under the tab bar")
        shot("A late Continue watching before any press")
    }

    /// The same, with Right pressed before Cabin server's Continue watching
    /// arrives: focus stays on the card it reached, and its row where it was
    /// on the screen.
    @MainActor
    func testARowArrivingAboveAfterAPressLeavesFocusAndItsRowWhereTheyAre() {
        let app = launch(["-fakesServers", "-fakesLateContinue", "-fakesHome", "pick"])
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on its first card")
        XCTAssertFalse(app.homeRow("continue").exists, "Cabin server's Continue watching is held back")
        let first = String(app.homeFirstRow.identifier.dropFirst("homeRow-".count))
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(focusIsIn(app, row: first))
        let card = app.focusedButton.label
        let row = app.homeRow(first)
        let top = row.frame.minY
        letCabinsContinueArrive()
        XCTAssertTrue(app.homeRow("continue").waitUntilExists(timeout: 15), "Cabin server's Continue watching arrives")
        XCTAssertTrue(eventually(timeout: 3) { abs(row.frame.minY - top) < 2 }, "the row stays where it was: \(top) then \(row.frame.minY)")
        XCTAssertFalse(eventually(timeout: 2) { abs(row.frame.minY - top) >= 2 }, "and doesn't move after: \(row.frame.minY)")
        XCTAssertEqual(app.focusedButton.label, card, "focus stays on the card it reached")
        XCTAssertTrue(focusIsIn(app, row: first))
        shot("A late Continue watching after a press")
    }

    /// Lets Cabin server's Continue watching arrive (`-fakesLateContinue`)
    /// with a Darwin notification, which presses nothing and moves no focus
    /// (`LateContinue` in `TV/Shell/ServicesFactory.swift`).
    @MainActor
    private func letCabinsContinueArrive() {
        let name = CFNotificationName("media.watchmy.client.fakes.lateContinue" as CFString)
        CFNotificationCenterPostNotification(CFNotificationCenterGetDarwinNotifyCenter(), name, nil, nil, true)
    }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    /// Where a row starts: moving back along a row, the card before the
    /// focused one stays whole on screen, so the 2nd card never sits where
    /// the 1st does; Left on the 1st card keeps focus there.
    @MainActor
    func testMovingBackAlongARowKeepsTheCardBeforeInViewAndStopsAtTheFirst() {
        let app = launch()
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on its first card")
        let window = app.windows.firstMatch.frame
        remote.press(.down)
        XCTAssertTrue(focusIsIn(app, row: "recentlyAddedShows"), "Recently added is in place")
        XCTAssertTrue(wordsSay(app, "Harbor Lights"))

        // A title can have a card in other rows too: take the one in this row.
        let row = app.homeRow("recentlyAddedShows")
        func card(_ title: String) -> CGRect {
            row.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).firstMatch.frame
        }
        // To the row's end, which scrolls it, then back to its 3rd card.
        func focusedIs(_ prefix: String) -> Bool { app.focusedButton.lookedAt?.label.hasPrefix(prefix) == true }
        for _ in 0..<20 where !focusedIs("See all") { app.press(.right, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(focusedIs("See all"), "focus reached the row's end")
        for _ in 0..<20 where !focusedIs("Saltmarsh") { app.press(.left, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(wordsSay(app, "Saltmarsh"), "focus is back on the 3rd card: \(app.homeWords.label)")
        XCTAssertTrue(eventually(timeout: 3) { card("The Quiet Meridian").minX >= window.minX }, "the 2nd card is whole on screen: \(card("The Quiet Meridian"))")
        XCTAssertLessThan(card("Harbor Lights").minX, window.minX, "the 1st is past the edge, so the row still goes on")

        app.press(.left, thenWaitForFocusToMove: 3)
        XCTAssertTrue(wordsSay(app, "The Quiet Meridian"))
        XCTAssertTrue(eventually(timeout: 3) { card("Harbor Lights").minX >= window.minX }, "the 1st card comes whole into view: \(card("Harbor Lights"))")
        let second = card("The Quiet Meridian").minX

        app.press(.left, thenWaitForFocusToMove: 3)
        XCTAssertTrue(wordsSay(app, "Harbor Lights"))
        XCTAssertLessThan(card("Harbor Lights").minX + 50, second, "the 1st card's place isn't the one the 2nd had: the row has reached its start")

        remote.press(.left)
        remote.press(.left)
        XCTAssertTrue(wordsSay(app, "Harbor Lights"), "Left on the first card keeps focus there")
        XCTAssertTrue(focusIsIn(app, row: "recentlyAddedShows"), "and in this row")
    }
}
