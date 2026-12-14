import XCTest

/// Trailer on the Apple TV movie page,
/// on the fakes: Dead Reckoning Bay has a YouTube trailer, The Paper
/// Kite a trailer file and a YouTube one, so its button reads Trailers and
/// lists both. A simulator has no YouTube app, so a YouTube trailer
/// shows the code to scan. Runs in `make apple-tv-test-sim`.
final class TrailerTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    func testAYouTubeTrailerWithoutTheYouTubeAppShowsACodeToScan() {
        let app = launch(movie: 500)
        let trailer = app.buttons["movie-trailer"]
        XCTAssertTrue(trailer.waitUntilExists(timeout: 20))
        XCTAssertTrue(focus(trailer), "Right from Play, where the page opens, reaches Trailer")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "Shows a code to scan with your phone")).firstMatch.exists)
        shot("Trailer focused, no YouTube app")
        remote.press(.select)
        let done = app.buttons["trailer-code-done"]
        XCTAssertTrue(done.waitUntilExists(timeout: 10), "the code to scan")
        XCTAssertTrue(app.staticTexts["Watch the trailer on your iPhone"].exists)
        XCTAssertTrue(focused(done), "Done holds the focus")
        shot("Trailer code to scan")
        remote.press(.menu)
        XCTAssertTrue(done.waitUntilGone(timeout: 5), "Menu closes it")
        XCTAssertTrue(focused(trailer), "back on Trailer")
        remote.press(.select)
        XCTAssertTrue(done.waitUntilExists(timeout: 10))
        XCTAssertTrue(focused(done), "Done holds the focus again")
        remote.press(.select)
        XCTAssertTrue(done.waitUntilGone(timeout: 5), "Done closes it")
    }

    @MainActor
    func testATrailerFilePlaysInThePlayer() {
        let app = launch(movie: 501)
        let trailer = app.buttons["movie-trailer"]
        XCTAssertTrue(trailer.waitUntilExists(timeout: 20))
        XCTAssertTrue(app.buttons["From the start"].exists, "a movie partway through")
        XCTAssertTrue(focus(trailer), "Right from Resume and From the start reaches Trailer")
        XCTAssertFalse(app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "YouTube")).firstMatch.exists, "a file says nothing about YouTube")
        shot("Trailers focused, a trailer file and a YouTube one")
        remote.press(.select)
        let file = app.buttons["movie-trailer-0"]
        XCTAssertTrue(file.waitUntilExists(timeout: 10), "two trailers: the list of them")
        XCTAssertTrue(app.buttons["movie-trailer-1"].exists)
        XCTAssertTrue(file.waitForFocus(timeout: 5), "the list opens on the first")
        shot("Trailers listed")
        remote.press(.menu)
        XCTAssertTrue(file.waitUntilGone(timeout: 5), "Menu closes the list")
        XCTAssertTrue(focused(trailer), "back on Trailers")
        remote.press(.select)
        XCTAssertTrue(file.waitForFocus(timeout: 10))
        remote.press(.select)
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "Trailer")).firstMatch.waitUntilExists(timeout: 20), "the player names it")
        XCTAssertFalse(app.buttons["trailer-code-done"].exists)
    }

    /// A trailer file is asked about as a film's file is: with questions
    /// while watching on, Up pulls them out over the trailer.
    @MainActor
    func testATrailerFileHasTheQuestions() {
        let app = launch(movie: 501, ["-fakesAI", "own"])
        let trailer = app.buttons["movie-trailer"]
        XCTAssertTrue(trailer.waitUntilExists(timeout: 20))
        XCTAssertTrue(focus(trailer), "Right from Resume and From the start reaches Trailers")
        remote.press(.select)
        let file = app.buttons["movie-trailer-0"]
        XCTAssertTrue(file.waitForFocus(timeout: 10), "the list opens on the trailer file")
        remote.press(.select)
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "Trailer")).firstMatch.waitUntilExists(timeout: 20), "the player names it")
        // The transport bar may be up as the trailer starts; Up is the system's until it goes.
        let questions = app.descendants(matching: .any)["scene-questions"]
        XCTAssertTrue(eventually(timeout: 30) {
            if questions.exists { return true }
            remote.press(.up)
            return questions.waitUntilExists(timeout: 2)
        }, "Up shows the questions over a trailer")
        XCTAssertTrue(app.buttons["scene-question-who"].waitForFocus(timeout: 5))
    }

    @MainActor
    private func launch(movie: Int, _ arguments: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes"] + arguments + ["-open", "watchmymedia://movies/\(movie)"]
        app.launch()
        return app
    }

    /// The page opens with focus on Play, in the button row; left or right
    /// along it until `element` has focus.
    @MainActor
    private func focus(_ element: XCUIElement) -> Bool {
        let app = XCUIApplication()
        let inRow = app.buttons.matching(NSPredicate(format: "hasFocus == true"))
        _ = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Play' OR label BEGINSWITH 'Resume'")).firstMatch.waitForFocus(timeout: 15)
        for _ in 0..<6 where !element.hasFocus {
            guard let current = inRow.allElementsBoundByIndex.first else {
                _ = focused(element, timeout: 1)
                continue
            }
            remote.press(current.frame.minX > element.frame.minX ? .left : .right)
            _ = focused(element, timeout: 1)
        }
        return element.hasFocus
    }

    @MainActor
    private func focused(_ element: XCUIElement, timeout: TimeInterval = 5) -> Bool {
        element.waitForFocus(timeout: timeout)
    }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
