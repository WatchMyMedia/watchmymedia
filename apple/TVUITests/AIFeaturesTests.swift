import XCTest

/// The AI features on Apple TV, on the fakes at API level 44
/// (`-fakesAI own|off`), driven with the Siri Remote: Settings › You › AI,
/// Ask in search, Recap on a show's page, the player's questions (Up while
/// watching) and Tonight among Home's rows. Runs in `make apple-tv-test-sim`.
final class AIFeaturesTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    private func launch(_ arguments: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes"] + arguments
        app.launch()
        return app
    }

    @MainActor
    private func any(_ app: XCUIApplication, _ identifier: String) -> XCUIElement {
        app.descendants(matching: .any)[identifier].firstMatch
    }

    /// Presses `button` until `element` has focus, waiting for focus to move after each press.
    @MainActor
    private func move(_ button: XCUIRemote.Button, to element: XCUIElement, in app: XCUIApplication, presses: Int = 6) -> Bool {
        for _ in 0..<presses {
            if element.lookedAt?.hasFocus == true { return true }
            app.press(button, thenWaitForFocusToMove: 2)
        }
        return element.waitForFocus(timeout: 2)
    }

    // MARK: Settings › You › AI

    @MainActor
    func testSettingsSaysWhatIsOnAndWhoseKeyWithNoKeyToEnter() {
        let app = launch(["-fakesAI", "own", "-tab", "settings", "-settingsGroup", "ai"])
        XCTAssertTrue(any(app, "settings-row-ai-scene").waitUntilExists(timeout: 20), "the switches")
        for feature in ["recap", "ask", "tonight"] {
            XCTAssertTrue(any(app, "settings-row-ai-\(feature)").exists, feature)
        }
        XCTAssertTrue(any(app, "settings-row-ai-key").exists, "whose key is used")
        XCTAssertTrue(any(app, "settings-ai-key-note").exists, "where a key is added")
        XCTAssertFalse(app.textFields.firstMatch.exists, "no key is entered on a TV")
    }

    @MainActor
    func testWithAIOffSettingsHasNoAIGroup() {
        let app = launch(["-fakesAI", "off", "-tab", "settings"])
        XCTAssertTrue(any(app, "settings-group-playback").waitUntilExists(timeout: 20))
        XCTAssertFalse(any(app, "settings-group-ai").exists, "absent, not greyed")
    }

    // MARK: Ask in search

    @MainActor
    func testAskIsOfferedFirstAndItsAnswerIsFiltersAndTitles() {
        let app = launch(["-fakesAI", "own", "-tab", "search", "-search", "short comedies from the 90s I haven't seen"])
        let offer = app.buttons["ask-offer"]
        XCTAssertTrue(offer.waitUntilExists(timeout: 20), "the words read as a question")
        XCTAssertTrue(app.buttons["ask-search-titles"].exists, "with the titles' own search under it")
        XCTAssertTrue(move(.down, to: offer, in: app), "one move down from the keyboard: \(app.focusedButton.label)")
        remote.press(.select)
        XCTAssertTrue(any(app, "ask-made-by").waitUntilExists(timeout: 10))
        XCTAssertTrue(any(app, "ask-results").exists, "the library's titles in a row")
        let chips = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'ask-chip-' AND isEnabled == true"))
        let before = chips.count
        XCTAssertGreaterThan(before, 0, "filters that can be taken off")
        // Down from Ask passes the titles' own search to the filters, landing on the one under it.
        let onAChip = { (app.focusedButton.lookedAt?.identifier ?? "").hasPrefix("ask-chip-") }
        for _ in 0..<4 where !onAChip() { app.press(.down, thenWaitForFocusToMove: 2) }
        XCTAssertTrue(onAChip(), "the filters are below Ask: \(app.focusedButton.label)")
        remote.press(.select)
        XCTAssertTrue(eventually(timeout: 10) { chips.count == before - 1 }, "Select takes a filter off")
    }

    @MainActor
    func testWithoutAskSearchIsAsItWas() {
        let app = launch(["-fakesAI", "off", "-tab", "search", "-search", "short comedies from the 90s I haven't seen"])
        XCTAssertTrue(any(app, "search-no-matches").waitUntilExists(timeout: 20) || app.buttons.firstMatch.waitUntilExists(timeout: 5))
        XCTAssertFalse(app.buttons["ask-offer"].exists)
    }

    // MARK: Recap

    @MainActor
    func testRecapBesideResumeOpensTheStoryWithFocusOnResume() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://shows/100"])
        let recap = app.buttons["recap-button"]
        XCTAssertTrue(recap.waitUntilExists(timeout: 20), "the show was last watched weeks ago")
        XCTAssertTrue(any(app, "recap-last-watched").exists)
        XCTAssertTrue(move(.right, to: recap, in: app), "Recap is along the buttons: \(app.focusedButton.label)")
        remote.press(.select)
        XCTAssertTrue(any(app, "recap-story").waitUntilExists(timeout: 10))
        XCTAssertTrue(any(app, "recap-made-by").exists)
        XCTAssertTrue(app.buttons["recap-resume"].waitForFocus(timeout: 5), "focus opens on Resume")
        remote.press(.menu)
        XCTAssertTrue(any(app, "recap-story").waitUntilGone(timeout: 5), "Menu closes it")
        XCTAssertTrue(recap.waitForFocus(timeout: 5), "back on Recap")
    }

    @MainActor
    func testWithoutRecapTheButtonsAreAsTheyWere() {
        let app = launch(["-fakesAI", "off", "-open", "watchmymedia://shows/100"])
        XCTAssertTrue(app.buttons["episode-more"].waitUntilExists(timeout: 20))
        XCTAssertFalse(app.buttons["recap-button"].exists)
    }

    // MARK: The player

    @MainActor
    func testUpShowsTheQuestionsAndAskingOpensTheAnswerOnResume() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101"])
        let questions = any(app, "scene-questions")
        // The transport bar may be up as the play starts; Up is the system's until it goes.
        XCTAssertTrue(eventually(timeout: 30) {
            if questions.exists { return true }
            remote.press(.up)
            return questions.waitUntilExists(timeout: 2)
        }, "Up while watching shows the questions")
        let who = app.buttons["scene-question-who"]
        XCTAssertTrue(who.waitForFocus(timeout: 5), "focus on the first question")
        XCTAssertTrue(app.buttons["scene-question-missed"].exists)
        XCTAssertTrue(any(app, "scene-question-own").exists, "and Ask something else")
        remote.press(.select)
        XCTAssertTrue(any(app, "scene-person-1").waitUntilExists(timeout: 10), "the answer at the side")
        XCTAssertTrue(any(app, "scene-paused-at").exists, "the picture paused")
        XCTAssertTrue(app.buttons["scene-resume"].waitForFocus(timeout: 5), "focus on Resume")
        remote.press(.menu)
        XCTAssertTrue(any(app, "scene-answer").waitUntilGone(timeout: 5), "Menu closes the answer")
        XCTAssertTrue(who.waitForFocus(timeout: 5), "the questions come back, focus on the one asked")
        XCTAssertTrue(app.staticTexts["Paused"].exists, "and the picture stays paused")
        remote.press(.menu)
        XCTAssertTrue(questions.waitUntilGone(timeout: 5), "Menu again puts the questions away")
        XCTAssertTrue(app.staticTexts["Paused"].waitUntilExists(timeout: 5), "the player stays, still paused")
        remote.press(.playPause)
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 10), "Play carries on")
    }

    @MainActor
    func testMenuPutsTheQuestionsAwayAndThePlayerStays() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101"])
        let questions = any(app, "scene-questions")
        XCTAssertTrue(eventually(timeout: 30) {
            if questions.exists { return true }
            remote.press(.up)
            return questions.waitUntilExists(timeout: 2)
        })
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.menu)
        XCTAssertTrue(questions.waitUntilGone(timeout: 5), "Menu puts the questions away")
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 10), "and the player stays, playing on")
    }

    @MainActor
    func testDownPutsTheQuestionsAway() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101"])
        let questions = any(app, "scene-questions")
        XCTAssertTrue(eventually(timeout: 30) {
            if questions.exists { return true }
            remote.press(.up)
            return questions.waitUntilExists(timeout: 2)
        })
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.down)
        XCTAssertTrue(questions.waitUntilGone(timeout: 5))
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 10), "the player plays on")
    }

    @MainActor
    func testWhileAnAnswerIsAwaitedResumeKeepsFocusAndMenuPlaysOn() {
        let app = launch(["-fakesAI", "own", "-fakesAIWaits", "60", "-open", "watchmymedia://play/9101"])
        let questions = any(app, "scene-questions")
        XCTAssertTrue(eventually(timeout: 30) {
            if questions.exists { return true }
            remote.press(.up)
            return questions.waitUntilExists(timeout: 2)
        })
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.select)
        XCTAssertTrue(any(app, "scene-asking").waitUntilExists(timeout: 10), "lines where the answer will be, and what is being read")
        XCTAssertTrue(app.buttons["scene-resume"].waitForFocus(timeout: 5), "focus on Resume while it waits")
        XCTAssertTrue(any(app, "scene-stop-waiting").exists, "the hint says what Menu does")
        remote.press(.menu)
        XCTAssertTrue(any(app, "scene-answer").waitUntilGone(timeout: 5), "Menu stops waiting")
        XCTAssertFalse(questions.exists, "the questions go")
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 10), "and the picture plays on")
    }

    @MainActor
    func testAnAnswerThatCouldntBeMadeSaysWhyInPlace() {
        let app = launch(["-fakesAI", "own", "-fakesAIFails", "limit", "-open", "watchmymedia://play/9101"])
        let questions = any(app, "scene-questions")
        XCTAssertTrue(eventually(timeout: 30) {
            if questions.exists { return true }
            remote.press(.up)
            return questions.waitUntilExists(timeout: 2)
        })
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.select)
        XCTAssertTrue(any(app, "scene-failed").waitUntilExists(timeout: 10))
        XCTAssertTrue(app.buttons["scene-resume"].exists)
    }

    @MainActor
    func testWithoutQuestionsUpIsTheSystems() {
        let app = launch(["-fakesAI", "off", "-open", "watchmymedia://play/9101"])
        XCTAssertTrue(app.otherElements.firstMatch.waitUntilExists(timeout: 20))
        for _ in 0..<3 {
            remote.press(.up)
            XCTAssertFalse(any(app, "scene-questions").waitUntilExists(timeout: 2))
        }
    }

    // MARK: Tonight on Home

    @MainActor
    func testTonightIsARowWhoseCardsSayWhyTheyWerePicked() {
        let app = launch(["-fakesRows", "-fakesAI", "own"])
        XCTAssertTrue(app.homeFirstCard.waitForFocus(timeout: 20), "Home opens on its first card")
        let tonight = app.homeRow("list:9200")
        XCTAssertTrue(tonight.waitUntilExists(timeout: 10), "Tonight is one of the rows")
        for _ in 0..<4 where tonight.buttons.matching(NSPredicate(format: "hasFocus == true")).firstMatch.lookedAt == nil {
            app.press(.down, thenWaitForFocusToMove: 3)
        }
        XCTAssertTrue(app.homeWords.waitForLabel(containing: "picked for you by AI", timeout: 10), app.homeWords.label)
    }

    @MainActor
    func testTonightsOfferIsNotDrawnOnATV() {
        let app = launch(["-fakesRows", "-fakesAI", "own", "-fakesTonight", "offer"])
        XCTAssertTrue(app.homeFirstCard.waitForFocus(timeout: 20))
        XCTAssertFalse(app.homeRow("tonight").exists, "turned on in Settings on a TV")
        XCTAssertFalse(app.buttons["tonight-turn-on"].exists)
    }
}
