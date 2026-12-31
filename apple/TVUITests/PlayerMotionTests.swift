import XCTest

/// Presses made while something the app draws over the picture is still on
/// its way in or out, which `-playerSlowMotion 20` makes seconds long. What
/// arrives has focus and answers already, and what leaves is only a
/// picture: a press on it does nothing. Runs in `make apple-tv-test-sim`.
final class PlayerMotionTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    /// How long pieces are on their way at a twentieth of their speed: the
    /// questions and the prompts leave in 3 s, Up next in 3.6 s, and nothing
    /// arrives in less than 4 s.
    private let promptLeaves: TimeInterval = 3, upNextLeaves: TimeInterval = 3.6
    /// Within this what has focus is still on its way in.
    private let arriving: TimeInterval = 3.5

    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    private func launch(_ arguments: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-playerSlowMotion", "20"] + arguments
        app.launch()
        return app
    }

    @MainActor
    private func any(_ app: XCUIApplication, _ identifier: String) -> XCUIElement {
        app.descendants(matching: .any)[identifier].firstMatch
    }

    /// Plays the episode and settles on watching, with nothing on its way in
    /// or out: the transport bar may be up as the play starts, and Up is the
    /// system's until it goes, so Up is pressed until the questions show,
    /// then Down folds them.
    @MainActor
    private func watching() -> XCUIApplication {
        let app = launch(["-fakesAI", "own", "-open", "watchmymedia://play/9101"])
        XCTAssertTrue(eventually(timeout: 30) { opened(any(app, "scene-questions")) }, "Up while watching shows the questions")
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.down)
        // The row's three seconds on its way out, and the player taking focus back.
        RunLoop.current.run(until: .now.addingTimeInterval(4))
        return app
    }

    /// Presses Up unless `questions` are there, and says whether they came.
    @MainActor
    private func opened(_ questions: XCUIElement) -> Bool {
        if questions.exists { return true }
        remote.press(.up)
        return eventually(timeout: 2) { questions.exists }
    }

    /// Presses `button`, which puts a piece away, then Select while it is
    /// still on its way out, `departure` seconds long. Pressed after it had
    /// gone, Select would reach the player and prove nothing, so both are timed.
    @MainActor
    private func select(rightAfter button: XCUIRemote.Button, within departure: TimeInterval) {
        let start = Date.now
        remote.press(button)
        remote.press(.select)
        XCTAssertLessThan(Date.now.timeIntervalSince(start), departure, "Select came while the piece was still leaving")
    }

    @MainActor
    func testTheQuestionsHaveFocusAsTheyArriveAndMenuFoldsThem() {
        let app = watching()
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: arriving), "on the first question, before the row is in its place")
        remote.press(.menu)
        XCTAssertTrue(eventually(timeout: 2) { !any(app, "scene-questions").exists }, "Menu folds them while they arrive")
        XCTAssertTrue(app.staticTexts["Playing"].exists, "and the player stays, playing on")
    }

    @MainActor
    func testALeavingQuestionTakesNoPress() {
        let app = watching()
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.right)
        XCTAssertTrue(app.buttons["scene-question-happened"].waitForFocus(timeout: 5))
        select(rightAfter: .down, within: promptLeaves)
        XCTAssertFalse(app.buttons["scene-resume"].waitUntilExists(timeout: 4), "the question on its way out isn't asked, so no answer comes")
        XCTAssertTrue(app.staticTexts["Playing"].exists, "and the player plays on")
    }

    @MainActor
    func testTheQuestionsComeBackWithFocusWhileTheyStillLeave() {
        let app = watching()
        remote.press(.up)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
        remote.press(.select)
        XCTAssertTrue(app.buttons["scene-resume"].waitForFocus(timeout: arriving), "Resume has focus as the answer arrives")
        // Menu before the words are there stops waiting and plays on instead.
        XCTAssertTrue(eventually(timeout: 5) { any(app, "scene-person-1").exists })
        remote.press(.menu)
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 2), "the question asked has it as the answer leaves")
        XCTAssertFalse(app.buttons["scene-resume"].exists, "and nothing reads the answer any more")
        remote.press(.select)
        XCTAssertTrue(app.buttons["scene-resume"].waitForFocus(timeout: 5), "it can be asked again at once")
    }

    @MainActor
    func testUpNextOnItsWayOutStartsNothing() {
        let app = launch(["-open", "watchmymedia://play/9101", "-playerSeek", "2970000"])
        let play = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Play in")).firstMatch
        XCTAssertTrue(eventually(timeout: 15) { play.exists })
        XCTAssertTrue(play.waitForFocus(timeout: 5))
        select(rightAfter: .menu, within: upNextLeaves)
        XCTAssertTrue(eventually(timeout: 2) { !play.exists }, "Menu puts it away")
        XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Squall Line")).firstMatch.waitUntilExists(timeout: 3),
                       "and Select right after doesn't start the next episode")
    }

    @MainActor
    func testStillWatchingIsAnsweredWhileItArrives() {
        let app = launch(["-open", "watchmymedia://play/9101", "-playerStillWatching"])
        let keep = app.buttons["Keep watching"]
        XCTAssertTrue(eventually(timeout: 15) { keep.exists })
        XCTAssertTrue(keep.waitForFocus(timeout: arriving), "focus on Keep watching while the prompt arrives")
        remote.press(.select)
        XCTAssertTrue(eventually(timeout: 2) { !keep.exists }, "which answers it")
        XCTAssertTrue(app.staticTexts["Playing"].waitUntilExists(timeout: 10), "and the player plays on")
    }

    @MainActor
    func testLiveTVsPromptOnItsWayOutStopsNothing() {
        let app = launch(["-fakesLiveTV", "-open", "watchmymedia://live-tv/live-1", "-liveStillWatching"])
        XCTAssertTrue(eventually(timeout: 15) { app.buttons["live-keep-watching"].exists })
        XCTAssertTrue(app.buttons["live-keep-watching"].waitForFocus(timeout: 5))
        let stop = app.buttons["live-stop-watching"]
        remote.press(.down)
        XCTAssertTrue(stop.waitForFocus(timeout: 5))
        select(rightAfter: .menu, within: promptLeaves)
        XCTAssertTrue(eventually(timeout: 2) { !stop.exists }, "Menu keeps watching")
        XCTAssertFalse(app.staticTexts["live-player-title"].waitUntilGone(timeout: 3), "and Select right after, on Stop as it leaves, doesn't stop")
    }

    @MainActor
    func testLiveTVsStoppedSheetTakesFocusFromThePromptLeaving() {
        let app = launch(["-fakesLiveTV", "-open", "watchmymedia://live-tv/live-1", "-liveUnanswered"])
        let watch = app.buttons["live-retry"]
        XCTAssertTrue(app.buttons["live-keep-watching"].waitForFocus(timeout: 20))
        XCTAssertTrue(eventually(timeout: 10) { watch.exists }, "nobody answers, so Live TV stops")
        XCTAssertTrue(watch.waitForFocus(timeout: 2), "Watch live has focus while the prompt still leaves")
        remote.press(.select)
        XCTAssertTrue(eventually(timeout: 2) { !watch.exists }, "and answers")
        XCTAssertTrue(app.staticTexts["live-player-title"].exists, "the channel plays again")
    }

    @MainActor
    func testAChannelThatFailsAgainAtOnceHasFocusOnTryAgain() {
        let app = launch(["-fakesLiveTV", "-open", "watchmymedia://live-tv/live-1", "-liveBusy", "-liveRetryFails"])
        let retry = app.buttons["live-retry"]
        XCTAssertTrue(app.staticTexts["No tuner is free"].waitUntilExists(timeout: 15))
        XCTAssertTrue(retry.waitForFocus(timeout: 5))
        remote.press(.select)
        XCTAssertTrue(eventually(timeout: 2) { app.staticTexts["No signal on 2.1 Cedar One"].exists }, "it fails again, for another reason")
        XCTAssertTrue(retry.waitForFocus(timeout: 2), "Try again has focus while the first message still leaves")
        remote.press(.down)
        XCTAssertTrue(app.buttons["live-other-channels"].waitForFocus(timeout: 2), "and the remote moves from it")
    }
}
