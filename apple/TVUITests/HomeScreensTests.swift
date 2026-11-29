import XCTest

/// Home on the fakes with arranged rows: it opens on one large card for the
/// title most likely to be resumed, with its words beside it and More to
/// watch under them, a card from each row; ▼ goes into More to watch, ▼
/// again pages to Continue watching, which holds the rest, then one row a
/// screen, whose words follow the focused card; the row that comes back
/// restores its card; Menu returns to the first screen, and so does the last
/// screen's Back to the top; Menu on the first screen goes to the tab bar.
/// Runs in `make apple-tv-test-sim`.
final class HomeScreensTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws {
        continueAfterFailure = false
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

    /// Waits until the panel above the row speaks of `title`.
    @MainActor
    private func panelSays(_ panel: XCUIElement, _ title: String, timeout: TimeInterval = 10) -> Bool {
        panel.waitForLabel(containing: title, timeout: timeout)
    }

    /// Home opens on the large card, which says where you were and when it
    /// would end, and the last screen's Back to the top returns there.
    @MainActor
    func testHomeOpensOnTheLargeCardAndBackToTheTopReturnsThere() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows"]
        app.launch()
        let card = app.homeFirstCard
        XCTAssertTrue(focused(card, timeout: 20), "Home opens on the large card: \(app.focusedButton.label)")
        XCTAssertTrue(card.label.hasPrefix("Continue watching. The Quiet Meridian. S02 E04 · Drift. 23 min left, Ends at"),
                      "it says where you were and when it ends: \(card.label)")
        XCTAssertTrue(visible(app.descendants(matching: .any)["homeNextRow-lead"]), "the next row is named at its foot")
        XCTAssertFalse(app.buttons["Play"].exists, "no hero with buttons: the card is the one thing to press")

        // Down through the card, More to watch and the seven rows to the last screen's buttons.
        let edit = app.buttons["editRows"]
        let back = app.buttons["homeBackToTop"]
        for _ in 0..<12 where edit.lookedAt?.hasFocus != true && back.lookedAt?.hasFocus != true {
            app.press(.down, thenWaitForFocusToMove: 5)
        }
        XCTAssertTrue(visible(back), "Down reaches the last screen: \(app.focusedButton.label)")
        for _ in 0..<2 where back.lookedAt?.hasFocus != true { app.press(.right, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(focused(back, timeout: 5), "Right from Edit rows reaches Back to the top: \(app.focusedButton.label)")

        remote.press(.select)
        XCTAssertTrue(focused(card), "Back to the top returns to the first screen, on its card: \(app.focusedButton.label)")
        XCTAssertTrue(visible(app.homeFirstScreen))

        // Menu on the first screen goes to the tab bar.
        remote.press(.menu)
        XCTAssertTrue(eventually(timeout: 10) { app.tabBars.buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch.exists },
                      "Menu on the first screen goes to the tab bar: \(app.focusedButton.label)")
    }

    @MainActor
    func testDownPagesToContinueWatchingWhosePanelFollowsFocusAndMenuReturnsToTheCard() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows"]
        app.launch()
        let card = app.homeFirstCard
        XCTAssertTrue(focused(card, timeout: 20), "Home opens on the large card: \(app.focusedButton.label)")
        // Every screen is laid out (the screens are a VStack), so the others' panels exist off screen.
        let panel = app.descendants(matching: .any)["homeFocusPanel-continue"]
        XCTAssertFalse(app.windows.firstMatch.frame.contains(panel.frame), "Continue watching's words are on its own screen")

        remote.press(.down)
        XCTAssertTrue(focused(app.buttons["homeMore-continue"]), "Down from the card goes into More to watch: \(app.focusedButton.label)")
        remote.press(.down)
        XCTAssertTrue(visible(panel), "Down again pages to Continue watching")
        XCTAssertTrue(visible(app.staticTexts["1 of 7"]), "the rows are counted without the card")
        XCTAssertTrue(panelSays(panel, "Dead Reckoning Bay"), "the row starts after the title on the card: \(panel.label)")
        XCTAssertFalse(panel.label.contains("The Quiet Meridian"), "the title on the card isn't in the row again: \(panel.label)")
        XCTAssertFalse(app.windows.firstMatch.frame.contains(app.homeFirstScreen.frame), "the first screen has gone")

        remote.press(.right)
        XCTAssertTrue(panelSays(panel, "Saltmarsh"), "▶ moves the words to the next card: \(panel.label)")

        remote.press(.menu)
        XCTAssertTrue(focused(card), "Menu on a row screen returns to the first screen, on its card")
        XCTAssertTrue(visible(app.homeFirstScreen))

        remote.press(.down)
        XCTAssertTrue(focused(app.buttons["homeMore-continue"]))
        remote.press(.down)
        XCTAssertTrue(visible(panel))
        XCTAssertTrue(panelSays(panel, "Saltmarsh"), "the row that comes back restores the card it had focus on: \(panel.label)")

        remote.press(.down)
        let next = app.descendants(matching: .any)["homeFocusPanel-recentlyAddedShows"]
        XCTAssertTrue(visible(next), "Down again pages to the next row")
        XCTAssertTrue(visible(app.staticTexts["2 of 7"]))
        XCTAssertTrue(panelSays(next, "Recently added · S03 E07 · added today. Harbor Lights"), "the words are the first card's: \(next.label)")
        XCTAssertFalse(next.label.contains("4K") || next.label.contains("HDR"), "no format on Home: \(next.label)")
    }
    /// More to watch: under the large card, a card from each row in the
    /// person's order, labelled with its row's name, never the large card's
    /// title. The large card and its words stay as they are while focus moves
    /// along it; Up goes back to the large card, and Down from it again lands
    /// on the card it left. Down, Down reaches the first row's screen, Up
    /// comes back to that card, and Menu goes to the tab bar from anywhere on
    /// the first screen.
    @MainActor
    func testMoreToWatchIsOneCardARowUnderTheLargeCardAndDownDownMenuWalksIt() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows"]
        app.launch()
        let card = app.homeFirstCard
        XCTAssertTrue(focused(card, timeout: 20), "Home opens on the large card: \(app.focusedButton.label)")
        let leadLabel = card.label
        // The rows' order on the fakes: Continue watching, Recently added · TV Shows, a list, Recently aired, Recently added · Movies…
        let strip = ["continue", "recentlyAddedShows", "list:9001", "recentlyAired", "recentlyAddedMovies"].map { app.buttons["homeMore-\($0)"] }
        XCTAssertTrue(strip.allSatisfy { $0.waitUntilExists(timeout: 10) }, "a card from each row")
        XCTAssertTrue(eventually(timeout: 5) { zip(strip, strip.dropFirst()).allSatisfy { $0.frame.minX < $1.frame.minX } }, "in the person's order")
        XCTAssertTrue(strip[0].label.hasPrefix("Continue watching: Dead Reckoning Bay"), "Continue watching's next title, not the large card's: \(strip[0].label)")
        XCTAssertTrue(strip[1].label.hasPrefix("Recently added: Harbor Lights"), strip[1].label)
        XCTAssertFalse(app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@ AND label CONTAINS %@", "homeMore-", "The Quiet Meridian")).firstMatch.exists,
                       "the large card's title isn't repeated")
        XCTAssertTrue(visible(app.staticTexts["More to watch"]))
        shot("Home's first screen, focus on the large card")

        remote.press(.down)
        XCTAssertTrue(focused(strip[0]), "Down from the large card goes into More to watch, on its first card: \(app.focusedButton.label)")
        XCTAssertTrue(visible(app.homeFirstScreen), "on the first screen still")
        shot("More to watch, focus on its first card")

        for target in strip[1...3] { app.press(.right, thenWaitForFocusToMove: 3); XCTAssertTrue(focused(target, timeout: 5)) }
        XCTAssertEqual(card.label, leadLabel, "the large card stays as it was")
        shot("More to watch, focus four cards along")

        remote.press(.up)
        XCTAssertTrue(focused(card), "Up goes back to the large card")
        remote.press(.down)
        XCTAssertTrue(focused(strip[3]), "Down again lands on the card it left: \(app.focusedButton.label)")

        remote.press(.down)
        let panel = app.descendants(matching: .any)["homeFocusPanel-continue"]
        XCTAssertTrue(visible(panel), "Down, Down reaches the first row's screen")
        XCTAssertFalse(app.windows.firstMatch.frame.contains(app.homeFirstScreen.frame), "the first screen has gone")
        remote.press(.up)
        XCTAssertTrue(focused(strip[3]), "Up comes back to the card it left: \(app.focusedButton.label)")
        XCTAssertTrue(visible(app.homeFirstScreen))

        remote.press(.menu)
        XCTAssertTrue(eventually(timeout: 10) { app.tabBars.buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch.exists },
                      "Menu from More to watch goes to the tab bar: \(app.focusedButton.label)")
    }

    /// Down, Down, Menu: the first row's screen, then Menu back to the large card.
    @MainActor
    func testDownDownMenuComesBackToTheLargeCard() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows"]
        app.launch()
        let card = app.homeFirstCard
        XCTAssertTrue(focused(card, timeout: 20), "Home opens on the large card")
        remote.press(.down)
        XCTAssertTrue(focused(app.buttons["homeMore-continue"]))
        remote.press(.down)
        XCTAssertTrue(visible(app.descendants(matching: .any)["homeFocusPanel-continue"]))
        remote.press(.menu)
        XCTAssertTrue(focused(card), "Menu on the first row's screen returns to the large card: \(app.focusedButton.label)")
        XCTAssertTrue(visible(app.homeFirstScreen))
    }

    /// Home's first screen in its other states, for a look: nothing in
    /// progress (the server's pick leads, with no Continue watching card),
    /// still loading, and a long title, whose words give way so More to
    /// watch keeps its place.
    @MainActor
    func testTheFirstScreensOtherStates() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows", "-fakesHome", "pick"]
        app.launch()
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "the server's pick takes the large card")
        XCTAssertFalse(app.buttons["homeMore-continue"].exists, "nothing in progress, no Continue watching card")
        XCTAssertTrue(app.buttons["homeMore-recentlyAddedShows"].waitUntilExists(timeout: 5))
        shot("Nothing in progress: the server's pick")
        app.terminate()

        app.launchArguments = ["-fakes", "-fakesRows", "-fakesHome", "loading"]
        app.launch()
        XCTAssertTrue(app.descendants(matching: .any)["homeLoading"].waitUntilExists(timeout: 20))
        shot("Loading")
        app.terminate()

        app.launchArguments = ["-fakes", "-fakesRows", "-fakesHome", "long"]
        app.launch()
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20))
        XCTAssertTrue(app.homeFirstCard.label.contains("The Lighthouse Keepers of the Northern Strait"), app.homeFirstCard.label)
        XCTAssertTrue(visible(app.buttons["homeMore-continue"]), "More to watch keeps its place")
        shot("A long title")
    }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    /// Where a row starts: moving back along a row,
    /// the card before the focused one stays whole on screen, so the 2nd card
    /// never sits where the 1st does; Left on the 1st card keeps focus there.
    @MainActor
    func testMovingBackAlongARowKeepsTheCardBeforeInViewAndStopsAtTheFirst() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesRows"]
        app.launch()
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on its large card")
        let window = app.windows.firstMatch.frame
        let panel = app.descendants(matching: .any)["homeFocusPanel-recentlyAddedShows"]
        // Down to Recently added's screen, however many presses the way there takes: the way down is the other test's to check.
        for _ in 0..<7 where !(panel.exists && window.contains(panel.frame)) { app.press(.down, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(visible(panel), "Recently added's screen shows")
        XCTAssertTrue(panelSays(panel, "Harbor Lights"))

        // Every screen is laid out, so a title matches cards on other screens too: take the one in this row.
        func card(_ title: String) -> CGRect {
            app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", title)).allElementsBoundByIndex
                .map(\.frame).first { window.intersects($0) && $0.minY > window.midY - 100 } ?? .null
        }
        // To the row's end, which scrolls it, then back to its 3rd card.
        func focusedIs(_ prefix: String) -> Bool { app.focusedButton.lookedAt?.label.hasPrefix(prefix) == true }
        for _ in 0..<20 where !focusedIs("See all") { app.press(.right, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(focusedIs("See all"), "focus reached the row's end")
        for _ in 0..<20 where !focusedIs("Saltmarsh") { app.press(.left, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(panelSays(panel, "Saltmarsh"), "focus is back on the 3rd card: \(panel.label)")
        XCTAssertTrue(eventually(timeout: 3) { card("The Quiet Meridian").minX >= window.minX }, "the 2nd card is whole on screen: \(card("The Quiet Meridian"))")
        XCTAssertLessThan(card("Harbor Lights").minX, window.minX, "the 1st is past the edge, so the row still goes on")

        app.press(.left, thenWaitForFocusToMove: 3)
        XCTAssertTrue(panelSays(panel, "The Quiet Meridian"))
        XCTAssertTrue(eventually(timeout: 3) { card("Harbor Lights").minX >= window.minX }, "the 1st card comes whole into view: \(card("Harbor Lights"))")
        let second = card("The Quiet Meridian").minX

        app.press(.left, thenWaitForFocusToMove: 3)
        XCTAssertTrue(panelSays(panel, "Harbor Lights"))
        XCTAssertLessThan(card("Harbor Lights").minX + 50, second, "the 1st card's place isn't the one the 2nd had: the row has reached its start")

        remote.press(.left)
        remote.press(.left)
        XCTAssertTrue(panelSays(panel, "Harbor Lights"), "Left on the first card keeps focus there")
        XCTAssertTrue(visible(panel), "and on this screen")
    }
}
