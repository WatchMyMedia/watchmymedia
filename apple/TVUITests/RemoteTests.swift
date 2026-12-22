import XCTest

/// The Apple TV app on the fakes, driven with the Siri Remote: where focus
/// lands, a long press for the context menu, and Menu going back (the stack,
/// then Home, then out of the player). Runs in `make apple-tv-test-sim`.
final class RemoteTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    private func launch(_ arguments: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes"] + arguments
        app.launch()
        return app
    }

    /// Waits until `element` has focus.
    @MainActor
    private func focused(_ element: XCUIElement, timeout: TimeInterval = 10) -> Bool {
        element.waitForFocus(timeout: timeout)
    }

    /// A screenshot kept with the results, to look at what a test saw.
    @MainActor
    private func snap(_ name: String) {
        let shot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        shot.name = name
        shot.lifetime = .keepAlways
        add(shot)
    }

    /// Waits until `query` finds `n` elements.
    @MainActor
    private func count(_ query: XCUIElementQuery, is n: Int, timeout: TimeInterval = 5) -> Bool {
        eventually(timeout: timeout) { query.count == n }
    }

    @MainActor
    func testHomeOpensOnItsFirstCard() {
        let app = launch()
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on the first Continue watching card: \(app.focusedButton.label)")
    }

    @MainActor
    func testALongPressOpensTheCardsMenuAndMenuClosesIt() {
        let app = launch()
        XCTAssertTrue(focused(app.homeFirstCard, timeout: 20), "Home opens on the first Continue watching card")
        remote.press(.select, forDuration: 1.5)
        // The menu's items are not buttons to XCUI.
        let mark = app.descendants(matching: .any)["Mark watched"]
        XCTAssertTrue(mark.waitUntilExists(timeout: 5), "a long press on a Continue watching card offers Mark watched")
        XCTAssertTrue(app.descendants(matching: .any)["Go to show"].exists, "and Go to show")
        remote.press(.menu)
        XCTAssertTrue(mark.waitUntilGone(timeout: 5), "Menu closes the menu")
        XCTAssertTrue(app.homeFirstRow.exists, "and stays on Home")
    }

    @MainActor
    func testTheShowPageOpensOnPlayAndFocusAlongTheRowChangesTheEpisodeOnTop() {
        let app = launch(["-open", "watchmymedia://shows/100?season=3&episode=100035"])
        let resume = app.buttons["Resume from 21:00"]
        XCTAssertTrue(resume.waitUntilExists(timeout: 15), "the show's page is open on the episode")
        XCTAssertTrue(focused(resume), "with focus on Resume")
        XCTAssertTrue(app.buttons["From the start"].exists)
        remote.press(.down)
        // One look for either label ("Season 3" alone or with more after it),
        // rather than ten seconds on the first before trying the second.
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@ AND hasFocus == true", "Season 3")).firstMatch.waitUntilExists(timeout: 10),
                      "Down reaches the chosen season's tab")
        remote.press(.down)
        let this = app.buttons["episode-card-100035"]
        XCTAssertTrue(focused(this), "Down reaches the episode on top in the row")
        remote.press(.right)
        XCTAssertTrue(focused(app.buttons["episode-card-100036"]))
        let play = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Play ·")).firstMatch
        XCTAssertTrue(play.waitUntilExists(timeout: 5), "focus on the next card puts it on top")
        XCTAssertFalse(resume.exists)
        remote.press(.select)
        XCTAssertTrue(focused(play), "Select goes back up to Play")
        XCTAssertNil(app.staticTexts["Playing"].exists ? true : nil, "and never plays")
        remote.press(.menu)
        XCTAssertTrue(app.homeFirstRow.waitUntilExists(timeout: 10), "Menu leaves the show in one step, for Home")
    }

    @MainActor
    func testTheShowOpensOnItsNextEpisodeAndAboutTheShowIsBelow() {
        let app = launch(["-open", "watchmymedia://shows/100"])
        let resume = app.buttons["Resume from 21:00"]
        XCTAssertTrue(resume.waitUntilExists(timeout: 15), "the next episode is on top")
        XCTAssertTrue(focused(resume))
        XCTAssertTrue(app.staticTexts["show-episode-kicker"].label.hasPrefix("UP NEXT · SEASON 3, EPISODE 5"), app.staticTexts["show-episode-kicker"].label)
        remote.press(.down)
        XCTAssertTrue(focused(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Season 3")).firstMatch), "Down reaches the tabs")
        remote.press(.down)
        XCTAssertTrue(focused(app.buttons["episode-card-100035"]), "then the row, on the episode on top")
        remote.press(.down)
        // Without Notify me and watchlists (older servers), About the show's first button is its More.
        let more = app.buttons["show-more"]
        XCTAssertTrue(focused(more), "Down from the row reaches About the show, on its first button")
        remote.press(.select)
        let markShow = app.buttons["show-mark-watched"]
        XCTAssertTrue(focused(markShow), "its More opens on Mark show watched")
        remote.press(.menu)
        XCTAssertTrue(focused(more), "Menu closes it, back on More")
    }

    @MainActor
    func testALongPressOnAnEarlierSeasonsTabMarksThatSeasonNotTheLast() {
        // The Quiet Meridian: two seasons, the first watched, the second under way and on top.
        let app = launch(["-open", "watchmymedia://shows/101"])
        let resume = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Resume")).firstMatch
        XCTAssertTrue(resume.waitUntilExists(timeout: 15), "the show's page is open")
        XCTAssertTrue(focused(resume))
        remote.press(.down)
        let second = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Season 2")).firstMatch
        XCTAssertTrue(focused(second), "Down reaches the season on top")
        // The button at the tabs' end names the season it marks.
        XCTAssertTrue(app.buttons["Mark Season 2 watched"].waitUntilExists(timeout: 5))
        remote.press(.left)
        let first = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Season 1")).firstMatch
        XCTAssertTrue(focused(first), "Left reaches Season 1, which focus chooses")
        XCTAssertTrue(app.buttons["Mark Season 1 unwatched"].waitUntilExists(timeout: 5), "the button follows the chosen season")
        snap("tv-season-tab-hint")
        remote.press(.select, forDuration: 1.5)
        // The menu's items are not buttons to XCUI; the button at the tabs' end has the same words.
        let mark = app.descendants(matching: .any).matching(NSPredicate(format: "label == %@ AND elementType != %d", "Mark Season 1 unwatched", XCUIElement.ElementType.button.rawValue)).firstMatch
        XCTAssertTrue(mark.waitUntilExists(timeout: 5), "a long press on Season 1 offers its mark")
        snap("tv-season-menu")
        remote.press(.select)
        XCTAssertTrue(mark.waitUntilGone(timeout: 5), "choosing closes the menu")
        XCTAssertTrue(app.buttons["Mark Season 1 watched"].waitUntilExists(timeout: 10), "Season 1 is marked unwatched")
        XCTAssertTrue(focused(first), "and focus is still on Season 1's tab")
        snap("tv-season-marked")
    }

    @MainActor
    func testDeletingAsksFullScreenWithFocusOnCancel() {
        let app = launch(["-open", "watchmymedia://shows/100?season=3&episode=100037"])
        let play = app.buttons["Play · 52 min"]
        XCTAssertTrue(play.waitUntilExists(timeout: 15))
        XCTAssertTrue(focused(play))
        // More, beside Play, opens its panel.
        remote.press(.right)
        XCTAssertTrue(focused(app.buttons["episode-more"]))
        remote.press(.select)
        let delete = app.buttons["episode-delete"]
        XCTAssertTrue(delete.waitUntilExists(timeout: 5), "More offers Delete episode…")
        XCTAssertEqual(delete.label, "Delete episode…")
        // The show's group moved to About the show; the season's own button is under the panel, out of reach.
        XCTAssertFalse(app.buttons.matching(NSPredicate(format: "label == %@ AND isEnabled == true", "Mark Season 3 watched")).firstMatch.exists)
        XCTAssertFalse(app.descendants(matching: .any)["Cast & details"].exists)
        for _ in 0..<10 where !delete.hasFocus { remote.press(.down) }
        remote.press(.select)
        let cancel = app.buttons["Cancel"]
        XCTAssertTrue(cancel.waitUntilExists(timeout: 10), "the confirmation is up")
        XCTAssertTrue(app.staticTexts["Delete “The Long Dark”?"].exists)
        XCTAssertTrue(focused(cancel), "with focus on Cancel, so a stray press deletes nothing")
        remote.press(.select)
        XCTAssertTrue(cancel.waitUntilGone(timeout: 5), "Cancel closes it")
        XCTAssertTrue(play.exists, "and the episode stays")
    }

    /// More's File details opens on Done, which stays on screen under the
    /// details; details that fit have no hint and Done goes back to More.
    @MainActor
    func testFileDetailsOpensOnDoneUnderTheDetails() {
        let app = launch(["-open", "watchmymedia://shows/100?season=3&episode=100037"])
        let play = app.buttons["Play · 52 min"]
        XCTAssertTrue(play.waitUntilExists(timeout: 15))
        XCTAssertTrue(focused(play))
        remote.press(.right)
        XCTAssertTrue(focused(app.buttons["episode-more"]))
        remote.press(.select)
        let files = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "File details")).firstMatch
        XCTAssertTrue(files.waitUntilExists(timeout: 5), "More offers File details")
        for _ in 0..<10 where !files.hasFocus {
            remote.press(.down)
            _ = focused(files, timeout: 1)
        }
        remote.press(.select)
        let done = app.buttons["Done"]
        XCTAssertTrue(focused(done, timeout: 5), "File details opens on Done")
        XCTAssertTrue(app.staticTexts["File details"].exists)
        XCTAssertTrue(done.isHittable, "Done is on screen")
        XCTAssertFalse(app.descendants(matching: .any)["title-files-body-hint"].exists, "details that fit have no hint")
        snap("tv-file-details")
        remote.press(.select)
        XCTAssertTrue(done.waitUntilGone(timeout: 5), "Done closes the details")
        XCTAssertTrue(files.waitUntilExists(timeout: 5), "back on More")
    }

    @MainActor
    func testALongPressForgetsARememberedServer() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakesNoServer"]
        app.launch()
        let remembered = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "home.watchmy.media")).firstMatch
        XCTAssertTrue(remembered.waitUntilExists(timeout: 15), "the remembered server is listed")
        for _ in 0..<5 where !remembered.hasFocus { app.press(.down, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(focused(remembered))
        remote.press(.select, forDuration: 1.5)
        let forget = app.descendants(matching: .any)["Forget"]
        XCTAssertTrue(forget.waitUntilExists(timeout: 5), "a long press offers Forget")
        remote.press(.select)
        XCTAssertTrue(remembered.waitUntilGone(timeout: 5), "Forget takes it off the list")
    }

    @MainActor
    func testMenuPopsThenGoesFromASectionToHome() {
        let app = launch(["-tab", "movies", "-open", "watchmymedia://movies/501"])
        XCTAssertTrue(app.buttons["From the start"].waitUntilExists(timeout: 15), "the movie page is open")
        remote.press(.down)
        remote.press(.menu)
        let sort = app.buttons["Sort by"]
        // The grid stays laid out under the page: wait for the page to go.
        XCTAssertTrue(app.buttons["From the start"].waitUntilGone(timeout: 10), "Menu leaves the movie page")
        XCTAssertTrue(sort.waitUntilExists(timeout: 10), "Menu goes back to the Movies grid")
        remote.press(.down)
        remote.press(.menu)
        XCTAssertTrue(app.homeFirstRow.waitUntilExists(timeout: 10), "Menu at the grid goes to Home")
    }

    @MainActor
    func testMenuLeavesThePlayer() {
        let app = launch(["-open", "watchmymedia://play/9101"])
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 15) || app.staticTexts["Paused"].exists, "the player is up")
        remote.press(.menu)
        XCTAssertTrue(app.homeFirstRow.waitUntilExists(timeout: 10), "Menu leaves the player for Home")
    }
}
