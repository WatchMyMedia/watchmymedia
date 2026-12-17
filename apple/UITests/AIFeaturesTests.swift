import XCTest
import UIKit

/// The AI features on the fakes at API level 44 (`-fakesAI own|server|none|off`):
/// Settings › You › AI and adding a key, Ask in search, Recap on a show's
/// page, the player's questions and Tonight on Home, each in its states.
/// A key starting "bad" is refused; any other works (`FakeAIRepository`).
final class AIFeaturesTests: XCTestCase {
    /// The words a long wait adds (`AIWords.stillWorking`; UI tests can't import the Kit).
    private enum AIWait { static let stillWorking = "Still working. Some models take up to a minute." }

    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    private func launch(_ arguments: [String]) -> XCUIApplication {
        XCUIDevice.shared.orientation = UIDevice.current.userInterfaceIdiom == .pad ? .landscapeLeft : .portrait
        let app = XCUIApplication()
        app.launchArguments = ["-fakes"] + arguments
        app.launch()
        return app
    }

    /// Anything with that identifier: a switch, a button or a group.
    @MainActor
    private func any(_ app: XCUIApplication, _ identifier: String) -> XCUIElement {
        app.descendants(matching: .any)[identifier].firstMatch
    }

    /// Scrolls the page up until `element` is on screen, a few swipes at most.
    @MainActor
    private func reveal(_ element: XCUIElement, in app: XCUIApplication) -> Bool {
        for _ in 0..<6 {
            if element.exists, element.isHittable { return true }
            app.swipeUp()
        }
        return element.exists
    }

    /// Types into a field once it has the keyboard; a tap that lands first would type nowhere.
    @MainActor
    private func type(_ text: String, into field: XCUIElement) {
        let focused = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in (field.value(forKey: "hasKeyboardFocus") as? Bool) == true }, object: nil)
        if XCTWaiter().wait(for: [focused], timeout: 3) != .completed { field.tap() }
        field.typeText(text)
    }

    // MARK: Settings › You › AI

    @MainActor
    func testYourOwnKeyIsShownWithTheSwitchesInTheBoardsOrder() {
        let app = launch(["-fakesAI", "own", "-tab", "settings", "-settingsPage", "ai"])
        XCTAssertTrue(any(app, "ai-key").waitForExistence(timeout: 20), "the key in use is yours")
        XCTAssertTrue(app.buttons["ai-replace-key"].exists)
        XCTAssertTrue(app.buttons["ai-remove-key"].exists)
        let switches = ["scene", "recap", "ask", "tonight"].map { any(app, "ai-switch-\($0)") }
        XCTAssertTrue(reveal(switches[3], in: app), "each feature has its switch")
        let ys = switches.map(\.frame.minY)
        XCTAssertEqual(ys, ys.sorted(), "scene, recap, ask, tonight")
    }

    @MainActor
    func testChangeModelKeepsTheKeyAndSaysTheNewModel() {
        let app = launch(["-fakesAI", "own", "-tab", "settings", "-settingsPage", "ai"])
        let key = any(app, "ai-key")
        XCTAssertTrue(key.waitForExistence(timeout: 20))
        XCTAssertTrue(key.label.contains("Claude Opus 5.5") && key.label.contains("7Q2f"), key.label)
        let change = app.buttons["ai-change-model"]
        XCTAssertTrue(change.exists, "beside Replace key")
        change.tap()
        let sonnet = any(app, "ai-model-claude-sonnet-5-5")
        XCTAssertTrue(sonnet.waitForExistence(timeout: 10), "the key's models are listed")
        XCTAssertTrue(any(app, "ai-model-claude-opus-5-5").isSelected, "the model in use is chosen")
        sonnet.tap()
        app.buttons["ai-use-model"].tap()
        XCTAssertTrue(sonnet.waitForNonExistence(timeout: 10), "the sheet closes")
        XCTAssertTrue(eventually { key.label.contains("Claude Sonnet 5.5") && key.label.contains("7Q2f") }, "the same key, the new model: \(key.label)")
    }

    @MainActor
    func testOnTheServersKeyYouCanAddYourOwn() {
        let app = launch(["-fakesAI", "server", "-tab", "settings", "-settingsPage", "ai"])
        XCTAssertTrue(any(app, "ai-server-key").waitForExistence(timeout: 20), "whose key is in use")
        XCTAssertTrue(app.buttons["ai-add-key"].exists)
        XCTAssertFalse(any(app, "ai-key").exists)
    }

    @MainActor
    func testAddingAKeyRefusesABadOneInPlaceThenSavesAGoodOne() {
        let app = launch(["-fakesAI", "none", "-tab", "settings", "-settingsPage", "ai"])
        let add = app.buttons["ai-add-key"]
        XCTAssertTrue(add.waitForExistence(timeout: 20), "no key yet: Add your key")
        add.tap()
        let field = app.secureTextFields["ai-key-field"]
        XCTAssertTrue(field.waitForExistence(timeout: 10))
        type("bad-test-0000", into: field)
        app.buttons["ai-check-key"].tap()
        XCTAssertTrue(any(app, "task-problem").waitForExistence(timeout: 10), "a refused key is said in place")
        XCTAssertFalse(app.buttons["ai-save-key"].exists, "nothing to save")

        field.tap()
        field.press(forDuration: 1.2)
        if app.menuItems["Select All"].waitForExistence(timeout: 2) { app.menuItems["Select All"].tap() }
        field.typeText(XCUIKeyboardKey.delete.rawValue)
        type("test-key-0001", into: field)
        app.buttons["ai-check-key"].tap()
        let save = app.buttons["ai-save-key"]
        XCTAssertTrue(save.waitForExistence(timeout: 10), "a working key goes on to its model")
        save.tap()
        XCTAssertTrue(any(app, "ai-key-saved").waitForExistence(timeout: 10))
        app.buttons["ai-key-done"].tap()
        XCTAssertTrue(any(app, "ai-key").waitForExistence(timeout: 10), "your key is the one in use now")
    }

    @MainActor
    func testWithAIOffSettingsHasNoAIPage() {
        let app = launch(["-fakesAI", "off", "-tab", "settings"])
        XCTAssertTrue(app.buttons["settings-playback"].waitForExistence(timeout: 20))
        XCTAssertFalse(app.buttons["settings-ai"].exists, "absent, not greyed")
    }

    // MARK: Ask in search

    @MainActor
    func testAQuestionIsOfferedAsAskAndItsFiltersComeOff() {
        let app = launch(["-fakesAI", "own", "-tab", "search", "-search", "short comedies from the 90s I haven't seen"])
        let offer = app.buttons["ask-offer"]
        XCTAssertTrue(offer.waitForExistence(timeout: 20), "the words read as a question")
        offer.tap()
        XCTAssertTrue(any(app, "ask-results-heading").waitForExistence(timeout: 10))
        XCTAssertTrue(any(app, "ask-made-by").exists)
        let readAs = app.staticTexts["ask-read-as"].label
        XCTAssertTrue(readAs.hasSuffix("Read as") && !readAs.contains("SwiftUI"), "the line before the chips is words: \(readAs)")
        let chips = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'ask-chip-' AND isEnabled == true"))
        let before = chips.count
        XCTAssertGreaterThan(before, 0, "filters that can be taken off")
        chips.element(boundBy: 0).tap()
        XCTAssertTrue(eventually { chips.count == before - 1 }, "a filter comes off")
    }

    @MainActor
    func testAQuestionItCantReadOrThatFindsNothingSaysSo() {
        let unclear = launch(["-fakesAI", "own", "-tab", "search", "-search", "something unclear about the sea"])
        XCTAssertTrue(unclear.buttons["ask-offer"].waitForExistence(timeout: 20))
        unclear.buttons["ask-offer"].tap()
        XCTAssertTrue(any(unclear, "ask-unclear").waitForExistence(timeout: 10))
        unclear.terminate()

        let nothing = launch(["-fakesAI", "own", "-tab", "search", "-search", "films with nothing in them at all"])
        XCTAssertTrue(nothing.buttons["ask-offer"].waitForExistence(timeout: 20))
        nothing.buttons["ask-offer"].tap()
        XCTAssertTrue(any(nothing, "ask-none").waitForExistence(timeout: 10))
    }

    @MainActor
    func testWithoutAskSearchIsAsItWas() {
        let app = launch(["-fakesAI", "off", "-tab", "search", "-search", "short comedies from the 90s I haven't seen"])
        XCTAssertTrue(app.searchFields.firstMatch.waitForExistence(timeout: 20))
        XCTAssertFalse(app.buttons["ask-offer"].waitForExistence(timeout: 3))
    }

    // MARK: Recap

    @MainActor
    func testRecapBesideResumeOpensTheStorySoFar() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://shows/100"])
        let recap = app.buttons["recap-button"]
        XCTAssertTrue(recap.waitForExistence(timeout: 20), "the show was last watched weeks ago")
        XCTAssertTrue(any(app, "recap-last-watched").exists)
        recap.tap()
        XCTAssertTrue(any(app, "recap-story").waitForExistence(timeout: 10))
        XCTAssertTrue(any(app, "recap-made-by").exists)
        app.buttons["recap-close"].tap()
        XCTAssertTrue(any(app, "recap-story").waitForNonExistence(timeout: 5))
        recap.tap()
        XCTAssertTrue(any(app, "recap-story").waitForExistence(timeout: 5), "made once, shown again without a call")
    }

    @MainActor
    func testARecapBeingMadeSaysSo() {
        let app = launch(["-fakesAI", "own", "-fakesRecapMaking", "-open", "watchmymedia://shows/100"])
        let recap = app.buttons["recap-button"]
        XCTAssertTrue(recap.waitForExistence(timeout: 20))
        recap.tap()
        XCTAssertTrue(any(app, "recap-making").waitForExistence(timeout: 10))
    }

    @MainActor
    func testARecapThatFailedSaysWhyWithTryAgain() {
        let app = launch(["-fakesAI", "own", "-fakesAIFails", "provider", "-open", "watchmymedia://shows/100"])
        let recap = app.buttons["recap-button"]
        XCTAssertTrue(recap.waitForExistence(timeout: 20))
        recap.tap()
        XCTAssertTrue(any(app, "recap-failed").waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["recap-try-again"].exists)
    }

    @MainActor
    func testWithoutRecapTheShowPageIsAsItWas() {
        let app = launch(["-fakesAI", "off", "-open", "watchmymedia://shows/100"])
        XCTAssertTrue(any(app, "about-the-show").waitForExistence(timeout: 20))
        XCTAssertFalse(app.buttons["recap-button"].exists)
    }

    // MARK: The player

    /// The sparkle under Close: the questions fold into it, and it is their menu.
    @MainActor
    private func sparkle(_ app: XCUIApplication) -> XCUIElement { any(app, "scene-questions") }

    /// Asks `question` from the sparkle's menu ("Who is in this scene?").
    @MainActor
    private func askFromTheMenu(_ question: String, in app: XCUIApplication) {
        let sparkle = sparkle(app)
        XCTAssertTrue(sparkle.waitForExistence(timeout: 20), "the sparkle is under Close")
        sparkle.tap()
        let item = app.buttons[question].firstMatch
        XCTAssertTrue(item.waitForExistence(timeout: 5), "the menu lists the questions")
        item.tap()
    }

    @MainActor
    func testAQuestionPausesAndTheAnswerHasResume() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        askFromTheMenu("Who is in this scene?", in: app)
        XCTAssertTrue(any(app, "scene-person-1").waitForExistence(timeout: 10), "who is in the scene, numbered")
        XCTAssertTrue(any(app, "scene-made-by").exists)
        let resume = app.buttons["scene-resume"]
        XCTAssertTrue(resume.exists)
        resume.tap()
        XCTAssertTrue(any(app, "scene-answer").waitForNonExistence(timeout: 5))
        XCTAssertTrue(sparkle(app).waitForExistence(timeout: 5), "the controls come back")
        XCTAssertFalse(app.buttons["scene-question-who"].exists, "with the questions folded")
    }

    @MainActor
    func testThePlayerOpensFoldedAndTheTapThatShowsTheControlsPullsTheQuestionsOut() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        XCTAssertTrue(sparkle(app).waitForExistence(timeout: 20))
        XCTAssertFalse(app.buttons["scene-question-who"].exists, "folded into the sparkle")
        let picture = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6))
        picture.tap()
        XCTAssertTrue(sparkle(app).waitForNonExistence(timeout: 5), "a tap hides the controls")
        picture.tap()
        XCTAssertTrue(app.buttons["scene-question-who"].waitForExistence(timeout: 3), "the tap that shows them pulls the questions out")
        XCTAssertTrue(app.buttons["scene-question-type"].exists)
        XCTAssertEqual(app.buttons["scene-question-type"].label, "Ask something else…")
        XCTAssertTrue(app.buttons["scene-question-who"].waitForNonExistence(timeout: 10), "they fold again by themselves")
        XCTAssertTrue(sparkle(app).exists, "into the sparkle, with the controls still up")
    }

    @MainActor
    func testPressingTheSparkleAndSlidingToAQuestionAsksIt() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        let sparkle = sparkle(app)
        XCTAssertTrue(sparkle.waitForExistence(timeout: 20))
        // Where the menu puts the question, read from the menu opened by a tap and put away.
        sparkle.tap()
        let item = app.buttons["What just happened?"].firstMatch
        XCTAssertTrue(item.waitForExistence(timeout: 5))
        let at = item.frame
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.8, dy: 0.5)).tap()
        XCTAssertTrue(item.waitForNonExistence(timeout: 5), "the menu put away")
        let origin = app.coordinate(withNormalizedOffset: .zero)
        sparkle.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
            .press(forDuration: 0.6, thenDragTo: origin.withOffset(CGVector(dx: at.midX, dy: at.midY)))
        XCTAssertTrue(any(app, "scene-answer").waitForExistence(timeout: 10), "one touch asks")
        XCTAssertTrue(app.staticTexts["What just happened?"].exists)
    }

    @MainActor
    func testAskSomethingElseInTheMenuOpensTheFieldBesideTheSparkle() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        askFromTheMenu("Ask something else…", in: app)
        let field = app.textFields["scene-question-field"]
        XCTAssertTrue(field.waitForExistence(timeout: 5), "the field opens beside the sparkle")
        XCTAssertFalse(app.buttons["scene-question-who"].exists, "on its own")
        type("Whose boat is it?\n", into: field)
        XCTAssertTrue(any(app, "scene-answer").waitForExistence(timeout: 10), "Return asks")
        app.buttons["scene-resume"].tap()
        XCTAssertTrue(sparkle(app).waitForExistence(timeout: 5))
        XCTAssertFalse(field.exists, "the field went with the question")
    }

    /// An answer longer than the sheet scrolls above Resume: its last line
    /// is reached with a swipe, Resume stays on screen all along, and the
    /// swipe moves the answer rather than putting it away.
    @MainActor
    func testALongAnswerScrollsToItsLastLineWithResumeInView() {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        askFromTheMenu("Ask something else…", in: app)
        let field = app.textFields["scene-question-field"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        type("Tell me the long version\n", into: field)
        let text = any(app, "scene-answer-text")
        let resume = app.buttons["scene-resume"]
        XCTAssertTrue(text.waitForExistence(timeout: 10), "the answer")
        XCTAssertTrue(resume.isHittable, "Resume is on screen")
        let body = any(app, "scene-answer-body")
        XCTAssertTrue(body.exists)
        // What scrolls: its end is where the answer's last line and the room under it end
        // (the answer's own frame runs a little past its last line).
        let scrolled = body.children(matching: .other).firstMatch
        XCTAssertGreaterThan(scrolled.frame.maxY, body.frame.maxY + 100, "its end is out of sight, under Resume")
        XCTAssertLessThanOrEqual(body.frame.maxY, resume.frame.minY + 1, "the text scrolls above Resume")
        let top = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        top.name = "long-answer-top"; top.lifetime = .keepAlways; add(top)
        // Each swipe's scroll runs on after the finger lifts: read where it stopped.
        let atEnd = { scrolled.frame.maxY <= body.frame.maxY + 1 }
        for _ in 0..<8 where !eventually(timeout: 2, atEnd) {
            body.swipeUp()
        }
        XCTAssertTrue(eventually(timeout: 3, atEnd), "a swipe reaches its last line: \(scrolled.frame.maxY) under \(body.frame.maxY)")
        XCTAssertLessThan(text.frame.minY, body.frame.minY, "the answer's start scrolled up out of sight")
        XCTAssertTrue(any(app, "scene-answer").exists, "the swipes moved the answer, not put it away")
        XCTAssertTrue(resume.isHittable, "Resume still on screen")
        let shot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        shot.name = "long-answer-end"; shot.lifetime = .keepAlways; add(shot)
        // The sheet's own swipe down puts it away; in the text a swipe down scrolls it back.
        body.swipeDown()
        XCTAssertFalse(any(app, "scene-answer").waitForNonExistence(timeout: 2), "a swipe down in the text keeps the answer")
        XCTAssertTrue(eventually(timeout: 3) { scrolled.frame.maxY > body.frame.maxY + 50 }, "and scrolls it back")
        resume.tap()
        XCTAssertTrue(any(app, "scene-answer").waitForNonExistence(timeout: 5))
    }

    @MainActor
    func testAWaitSaysWhatItReadsThenThatTheModelIsStillWorking() {
        // Held 20 s, so a slow machine still sees the wait between eight seconds and the answer.
        let app = launch(["-fakesAI", "own", "-fakesAIWaits", "20", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        askFromTheMenu("Who is in this scene?", in: app)
        let asking = any(app, "scene-asking")
        XCTAssertTrue(asking.waitForExistence(timeout: 5), "lines where the answer will be, and what is being read")
        XCTAssertTrue(app.buttons["scene-resume"].exists, "Resume is in reach while it waits")
        XCTAssertFalse(asking.label.contains(AIWait.stillWorking))
        let slow = XCTNSPredicateExpectation(predicate: NSPredicate(format: "label CONTAINS %@", AIWait.stillWorking), object: asking)
        XCTAssertEqual(XCTWaiter().wait(for: [slow], timeout: 18), .completed, "after eight seconds it says the model is still working")
        XCTAssertTrue(any(app, "scene-person-1").waitForExistence(timeout: 20), "then the answer comes")
    }

    @MainActor
    func testAnAnswerThatCouldntBeMadeSaysWhyInPlace() {
        let app = launch(["-fakesAI", "own", "-fakesAIFails", "limit", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        askFromTheMenu("Who is in this scene?", in: app)
        XCTAssertTrue(any(app, "scene-failed").waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["scene-resume"].exists, "Resume is still there")
    }

    @MainActor
    func testWithoutQuestionsThePlayerIsAsItWas() {
        let app = launch(["-fakesAI", "off", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        XCTAssertTrue(app.buttons["player-play-pause"].firstMatch.waitForExistence(timeout: 20), "the controls are up")
        XCTAssertFalse(sparkle(app).waitForExistence(timeout: 3), "no sparkle, nothing greyed")
        XCTAssertFalse(app.buttons["scene-question-who"].exists)
    }

    // MARK: Tonight on Home

    @MainActor
    func testTonightIsARowSayingWhoPickedIt() {
        let app = launch(["-fakesAI", "own", "-tab", "home"])
        let madeBy = any(app, "tonight-made-by")
        XCTAssertTrue(madeBy.waitForExistence(timeout: 20) || reveal(madeBy, in: app), "Tonight is one of Home's rows")
    }

    @MainActor
    func testTonightsTitlesWorthAskingForSayWhereEachStandsAndRequestOne() {
        let app = launch(["-fakesAI", "own", "-tab", "home"])
        let worth = any(app, "tonight-worth-asking")
        XCTAssertTrue(worth.waitForExistence(timeout: 20), "listed under Tonight's picks")
        let ghosts = any(app, "tonight-ask-movie-72001")
        let request = ghosts.buttons["tonight-request"]
        XCTAssertTrue(reveal(request, in: app))
        XCTAssertTrue(worth.staticTexts["Worth asking for"].exists)
        // Where each stands, in place of Request; the badge's label also names its icon.
        let state = { (id: String) in self.any(app, id).descendants(matching: .any)["tonight-ask-state"].firstMatch.label }
        XCTAssertTrue(state("tonight-ask-movie-72002").hasSuffix("Requested by Alex"), "asked for by someone else: \(state("tonight-ask-movie-72002"))")
        XCTAssertTrue(state("tonight-ask-tv-71002").hasSuffix("Downloading"))
        XCTAssertFalse(any(app, "tonight-ask-movie-72002").buttons["tonight-request"].exists)
        request.tap()
        let send = app.buttons["Request movie"]
        XCTAssertTrue(send.waitForExistence(timeout: 10), "the request sheet opens on the title")
        XCTAssertTrue(eventually { send.isEnabled })
        send.tap()
        let done = app.buttons["Done"]
        XCTAssertTrue(done.waitForExistence(timeout: 10))
        done.tap()
        XCTAssertTrue(eventually { state("tonight-ask-movie-72001").hasSuffix("Requested") }, "asked for here, it reads Requested")
        XCTAssertFalse(ghosts.buttons["tonight-request"].exists)
    }

    @MainActor
    func testTonightsOfferGoesWithNotNow() {
        let app = launch(["-fakesAI", "own", "-fakesTonight", "offer", "-tab", "home"])
        let offer = any(app, "tonight-offer")
        XCTAssertTrue(offer.waitForExistence(timeout: 20) || reveal(offer, in: app), "offered once, on Home")
        XCTAssertTrue(app.buttons["tonight-turn-on"].exists)
        app.buttons["tonight-not-now"].tap()
        XCTAssertTrue(offer.waitForNonExistence(timeout: 10))
    }
}

/// Asks `condition` every quarter second until it holds or ten seconds pass.
@MainActor
private func eventually(timeout: TimeInterval = 10, _ condition: () -> Bool) -> Bool {
    let end = Date().addingTimeInterval(timeout)
    while Date() < end {
        if condition() { return true }
        RunLoop.current.run(until: Date().addingTimeInterval(0.25))
    }
    return condition()
}
