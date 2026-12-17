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

    // MARK: The questions' presses and focus

    /// Plays the episode and settles on watching with nothing at the top:
    /// the transport bar may be up as the play starts, and Up is the
    /// system's until it goes, so Up is pressed until the questions show,
    /// then Down folds them.
    @MainActor
    private func watching() -> XCUIApplication {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101"])
        let questions = any(app, "scene-questions")
        XCTAssertTrue(eventually(timeout: 30) {
            if questions.exists { return true }
            remote.press(.up)
            return questions.waitUntilExists(timeout: 2)
        }, "Up while watching shows the questions")
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.down)
        XCTAssertTrue(questions.waitUntilGone(timeout: 5), "Down folds them")
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 10), "and the picture plays on")
        return app
    }

    /// From watching, Up opens the row on Who, a Right for each question
    /// after it, then Select asks: the answer opens on `words`.
    @MainActor
    private func ask(_ question: String, reads words: String, presses: Int) {
        let app = watching()
        let rights = presses - 2
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5), "Up opens the row with focus on Who")
        for _ in 0..<rights { app.press(.right, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(app.buttons["scene-question-\(question)"].waitForFocus(timeout: 5), "\(rights) Right: \(app.focusedButton.label)")
        remote.press(.select)
        let asked = any(app, "scene-answer-question")
        XCTAssertTrue(asked.waitUntilExists(timeout: 10), "Select asks")
        XCTAssertEqual(asked.label, words)
        XCTAssertTrue(any(app, "scene-paused-at").exists, "the picture paused")
    }

    @MainActor
    func testWhoIsTwoPressesFromWatching() {
        ask("who", reads: "Who is in this scene?", presses: 2)
    }

    @MainActor
    func testWhatJustHappenedIsThreePressesFromWatching() {
        ask("happened", reads: "What just happened?", presses: 3)
    }

    @MainActor
    func testWhatHaveIMissedIsFourPressesFromWatching() {
        ask("missed", reads: "What have I missed?", presses: 4)
    }

    /// The row is headed by the sparkle and its name alone. On a question
    /// Up does nothing, Left and Right stop at the ends, and the row
    /// doesn't fold by itself; Down folds it, leaving the remote with the
    /// player, and the next Up opens it again.
    @MainActor
    func testTheRowIsHeadedByItsNameAndStopsAtItsEnds() {
        let app = watching()
        let questions = any(app, "scene-questions")
        let who = app.buttons["scene-question-who"]
        remote.press(.up)
        XCTAssertTrue(who.waitForFocus(timeout: 5))
        let head = any(app, "scene-questions-head")
        XCTAssertTrue(head.exists, "the sparkle's head line")
        XCTAssertEqual(head.label, "Ask about this moment")
        XCTAssertFalse(questions.staticTexts["Harbor Lights"].exists, "no title over the questions")
        XCTAssertFalse(questions.staticTexts.containing(NSPredicate(format: "label CONTAINS 'Swipe'")).firstMatch.exists, "and no hint")
        let stays = { (element: XCUIElement) in !eventually(timeout: 1.5) { element.lookedAt?.hasFocus != true } }
        remote.press(.up)
        XCTAssertTrue(stays(who), "Up on a question does nothing: \(app.focusedButton.label)")
        remote.press(.left)
        XCTAssertTrue(stays(who), "Left stops at the first: \(app.focusedButton.label)")
        for _ in 0..<3 { app.press(.right, thenWaitForFocusToMove: 3) }
        let own = app.buttons["scene-question-own"]
        XCTAssertTrue(own.waitForFocus(timeout: 5), "Ask something else… is last: \(app.focusedButton.label)")
        XCTAssertEqual(own.label, "Ask something else…")
        remote.press(.right)
        XCTAssertTrue(stays(own), "Right stops at the end: \(app.focusedButton.label)")
        XCTAssertTrue(questions.exists, "the row doesn't fold by itself")
        remote.press(.down)
        XCTAssertTrue(questions.waitUntilGone(timeout: 5), "Down folds it")
        XCTAssertTrue(app.staticTexts["Playing"].exists, "the picture plays on")
        remote.press(.up)
        XCTAssertTrue(who.waitForFocus(timeout: 5), "Up opens it again, on Who")
    }

    /// Ask something else… is five presses from watching: Up, three Rights
    /// and Select open tvOS's keyboard screen. Menu there closes it with
    /// nothing asked and focus back on it; Done asks what was typed.
    @MainActor
    func testAskSomethingElseOpensTheKeyboardScreenAndDoneAsks() {
        let app = watching()
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        for _ in 0..<3 { app.press(.right, thenWaitForFocusToMove: 3) }
        let own = app.buttons["scene-question-own"]
        XCTAssertTrue(own.waitForFocus(timeout: 5), app.focusedButton.label)
        remote.press(.select)
        let keyboard = app.keyboards.firstMatch
        XCTAssertTrue(keyboard.waitUntilExists(timeout: 10), "the fifth press opens tvOS's keyboard screen")
        remote.press(.menu)
        XCTAssertTrue(keyboard.waitUntilGone(timeout: 5), "Menu closes it")
        XCTAssertTrue(own.waitForFocus(timeout: 5), "back on Ask something else…: \(app.focusedButton.label)")
        XCTAssertTrue(any(app, "scene-questions").exists, "the row stays")
        XCTAssertFalse(any(app, "scene-answer").exists, "nothing asked")
        remote.press(.select)
        XCTAssertTrue(keyboard.waitUntilExists(timeout: 10))
        // One character at a time: typed at once, a busy simulator drops some.
        for character in "who sings" { app.typeText(String(character)) }
        app.typeText("\n")
        let asked = any(app, "scene-answer-question")
        XCTAssertTrue(asked.waitUntilExists(timeout: 10), "Done asks")
        XCTAssertEqual(asked.label, "who sings")
    }

    /// Resume on an answer plays on with nothing at the top: the questions
    /// stay folded, and the next Up opens them on the question asked last.
    @MainActor
    func testResumeLeavesTheQuestionsFoldedAndUpOpensOnTheOneAskedLast() {
        let app = watching()
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        app.press(.right, thenWaitForFocusToMove: 3)
        let happened = app.buttons["scene-question-happened"]
        XCTAssertTrue(happened.waitForFocus(timeout: 5))
        remote.press(.select)
        XCTAssertTrue(app.buttons["scene-resume"].waitForFocus(timeout: 10), "the answer opens on Resume")
        remote.press(.select)
        XCTAssertTrue(any(app, "scene-answer").waitUntilGone(timeout: 5), "Resume closes the answer")
        XCTAssertFalse(any(app, "scene-questions").exists, "nothing at the top")
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 10), "the picture plays on")
        remote.press(.up)
        XCTAssertTrue(happened.waitForFocus(timeout: 5), "Up opens on the question asked last: \(app.focusedButton.label)")
    }

    // MARK: Long answers and recaps

    /// The part of `element` that shows in `body`'s frame: all of it, within a point.
    @MainActor
    private func shows(_ element: XCUIElement, in body: XCUIElement) -> Bool {
        guard let seen = element.lookedAt?.frame, let shown = body.lookedAt?.frame else { return false }
        return seen.minY >= shown.minY - 1 && seen.maxY <= shown.maxY + 1
    }

    /// Down in a long text until `end` shows: each press moves the text with
    /// focus staying in it. Returns the presses it took, nil if it never showed.
    @MainActor
    private func readDown(_ body: XCUIElement, to end: XCUIElement, max: Int = 12) -> Int? {
        for presses in 0...max {
            if eventually(timeout: 1.5, { shows(end, in: body) }) { return presses }
            remote.press(.down)
            guard eventually(timeout: 1, { body.lookedAt?.hasFocus == true }) else { return nil }
        }
        return nil
    }

    /// Asks a question with "long" in it from Ask something else…: the fakes
    /// answer it with more than the panel holds. Returns once the answer is
    /// in, Resume has focus and the hint shows (Resume has focus while the
    /// answer is awaited too).
    @MainActor
    private func askForALongAnswer(_ app: XCUIApplication) {
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        for _ in 0..<3 { app.press(.right, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(app.buttons["scene-question-own"].waitForFocus(timeout: 5), app.focusedButton.label)
        remote.press(.select)
        XCTAssertTrue(app.keyboards.firstMatch.waitUntilExists(timeout: 10))
        for character in "long" { app.typeText(String(character)) }
        app.typeText("\n")
        XCTAssertTrue(app.buttons["scene-resume"].waitForFocus(timeout: 10), "the answer opens on Resume")
        XCTAssertTrue(any(app, "scene-answer-body-hint").waitUntilExists(timeout: 10), "an answer past the panel says how to read on")
    }

    /// An answer longer than the panel: Resume keeps focus with the hint
    /// over it; Up moves focus into the text, Down moves the text with
    /// focus staying until its end shows, and Down there goes back to
    /// Resume; the next question, Up and Down find their way back to it too.
    @MainActor
    func testALongAnswerIsReadWithUpAndDownAndResumeStaysInView() {
        let app = watching()
        askForALongAnswer(app)
        let resume = app.buttons["scene-resume"]
        let body = any(app, "scene-answer-body")
        let hint = any(app, "scene-answer-body-hint")
        XCTAssertEqual(hint.label, "Swipe up to read more")
        let end = any(app, "scene-made-by")
        XCTAssertTrue(end.exists)
        XCTAssertFalse(shows(end, in: body), "its end is out of sight")
        XCTAssertTrue(resume.isHittable && resume.frame.minY >= body.frame.maxY, "Resume stays in view, under the text")
        let opened = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        opened.name = "tv-long-answer"; opened.lifetime = .keepAlways; add(opened)

        remote.press(.up)
        XCTAssertTrue(body.waitForFocus(timeout: 5), "Up moves focus into the text: \(app.focusedButton.label)")
        let reading = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        reading.name = "tv-long-answer-reading"; reading.lifetime = .keepAlways; add(reading)
        XCTAssertTrue(hint.waitUntilGone(timeout: 5), "the hint goes while it is read")
        let presses = readDown(body, to: end)
        XCTAssertNotNil(presses, "Down reaches the end with focus in the text")
        XCTAssertGreaterThan(presses ?? 0, 1, "a few lines at a time")
        XCTAssertTrue(resume.isHittable, "Resume still in view")
        remote.press(.down)
        XCTAssertTrue(resume.waitForFocus(timeout: 5), "Down at the end goes back to Resume: \(app.focusedButton.label)")
        XCTAssertTrue(hint.waitUntilExists(timeout: 5), "and the hint is back")

        // From the next question, Up and Down at the end come back to it.
        app.press(.right, thenWaitForFocusToMove: 3)
        let next = app.focusedButton
        let nextLabel = next.label
        XCTAssertTrue(nextLabel.hasSuffix("?"), "the next question: \(nextLabel)")
        remote.press(.up)
        XCTAssertTrue(body.waitForFocus(timeout: 5), "Up from the next question reaches the text too")
        remote.press(.down)
        XCTAssertTrue(app.waitForFocusedButton(timeout: 5) { $0 == nextLabel }, "Down at the end comes back to it: \(app.focusedButton.label)")
        remote.press(.menu)
        XCTAssertTrue(any(app, "scene-answer").waitUntilGone(timeout: 5), "Menu closes the answer")
    }

    /// Up at the top of a long answer stays in it; Menu there closes the answer as it does from Resume.
    @MainActor
    func testUpAtTheTopOfALongAnswerStaysAndMenuClosesIt() {
        let app = watching()
        askForALongAnswer(app)
        let body = any(app, "scene-answer-body")
        remote.press(.up)
        XCTAssertTrue(body.waitForFocus(timeout: 5))
        let top = any(app, "scene-answer-question")
        XCTAssertTrue(shows(top, in: body), "it opens at its top")
        remote.press(.up)
        XCTAssertFalse(eventually(timeout: 1.5) { body.lookedAt?.hasFocus != true }, "Up at the top stays: \(app.focusedButton.label)")
        remote.press(.down)
        XCTAssertTrue(eventually(timeout: 2) { !shows(top, in: body) }, "Down moves the text")
        remote.press(.up)
        XCTAssertTrue(eventually(timeout: 2) { shows(top, in: body) }, "and Up moves it back")
        XCTAssertTrue(body.lookedAt?.hasFocus == true)
        remote.press(.menu)
        XCTAssertTrue(any(app, "scene-answer").waitUntilGone(timeout: 5), "Menu closes the answer")
        XCTAssertTrue(app.buttons["scene-question-own"].waitForFocus(timeout: 5), "the questions come back on the one asked")
    }

    /// A short answer has no hint and nothing to move into.
    @MainActor
    func testAnAnswerThatFitsHasNoHintAndUpStaysOnResume() {
        let app = watching()
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        app.press(.right, thenWaitForFocusToMove: 3)
        remote.press(.select)
        let resume = app.buttons["scene-resume"]
        XCTAssertTrue(resume.waitForFocus(timeout: 10))
        XCTAssertTrue(any(app, "scene-answer-text").waitUntilExists(timeout: 5))
        XCTAssertFalse(any(app, "scene-answer-body-hint").exists, "no hint when it fits")
        XCTAssertFalse(any(app, "scene-answer-body").exists, "and no focus stop")
        remote.press(.up)
        XCTAssertFalse(eventually(timeout: 1.5) { resume.lookedAt?.hasFocus != true }, "Up stays on Resume: \(app.focusedButton.label)")
    }

    /// A recap longer than the screen: the heading stays, Resume and Close
    /// stay in view with the hint over them, and the story is read with Up
    /// and Down; Down at its end goes back to the button it came from.
    @MainActor
    func testALongRecapIsReadWithUpAndDownAndItsButtonsStay() {
        let app = launch(["-fakesAI", "own", "-fakesRecapLong", "-open", "watchmymedia://shows/100"])
        let recap = app.buttons["recap-button"]
        XCTAssertTrue(recap.waitUntilExists(timeout: 20))
        XCTAssertTrue(move(.right, to: recap, in: app), app.focusedButton.label)
        remote.press(.select)
        let resume = app.buttons["recap-resume"]
        let close = app.buttons["recap-close"]
        XCTAssertTrue(resume.waitForFocus(timeout: 10), "focus opens on Resume")
        XCTAssertTrue(resume.isHittable && close.isHittable, "the buttons stay on screen")
        XCTAssertTrue(any(app, "recap-heading").isHittable, "and so does the heading")
        let body = any(app, "recap-body")
        let hint = any(app, "recap-body-hint")
        XCTAssertTrue(hint.waitUntilExists(timeout: 5), "the hint says how to read on")
        let end = any(app, "recap-made-by")
        XCTAssertFalse(shows(end, in: body), "the end is out of sight")
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(close.waitForFocus(timeout: 5))
        remote.press(.up)
        XCTAssertTrue(body.waitForFocus(timeout: 5), "Up moves focus into the story")
        XCTAssertNotNil(readDown(body, to: end), "Down reaches its end")
        XCTAssertTrue(close.isHittable)
        remote.press(.down)
        XCTAssertTrue(close.waitForFocus(timeout: 5), "Down at the end goes back to Close: \(app.focusedButton.label)")
        remote.press(.menu)
        XCTAssertTrue(body.waitUntilGone(timeout: 5), "Menu closes it")
        XCTAssertTrue(recap.waitForFocus(timeout: 5))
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
