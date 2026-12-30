import UIKit
import XCTest

/// Selecting several titles on iPhone and iPad, on the fakes with a server
/// that has it (`-fakesSelect`): a library's selecting mode, a show's episodes
/// deleted with the run's line over the show's page, and Mark watched up to here.
final class SelectSeveralTests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    func testEpisodesDeletedFromAShowSayHowTheRunWentOnItsPage() {
        let app = launch("watchmymedia://shows/100?season=2")
        defer { app.terminate() }
        let menu = app.buttons["season-download-menu"]
        XCTAssertTrue(menu.waitForExistence(timeout: 20))
        menu.tap()
        app.buttons["Select episodes…"].tap()
        let all = app.buttons["Select all of Season 2"]
        XCTAssertTrue(all.waitForExistence(timeout: 15))
        XCTAssertTrue(waitUntil { all.isEnabled }, "once the season has loaded")
        let count = app.staticTexts["episode-picker-count"]
        XCTAssertEqual(count.label, "0 selected")
        all.tap()
        XCTAssertTrue(waitUntil { count.label == "5 selected" }, count.label)
        shot("Every episode of a season ticked")

        app.buttons["select-more"].firstMatch.tap()
        app.buttons["select-delete"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Delete 5 episodes of Harbor Lights?"].waitForExistence(timeout: 15))
        let confirm = app.buttons["bulk-delete-confirm"]
        XCTAssertTrue(waitUntil { confirm.isEnabled })
        confirm.tap()

        // The show's page is pushed over the tab's own: the line has to be on it too.
        let done = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Deleted 5 episodes, ")).firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 20), "the run's line, over the show's page")
        XCTAssertTrue(waitUntil { done.isHittable }, "in sight")
        XCTAssertFalse(count.exists, "the list closed")
        shot("The run's line over the show's page")
        app.buttons["delete-run-dismiss"].firstMatch.tap()
        XCTAssertTrue(waitUntil { !done.exists }, "until it is dismissed")
    }

    @MainActor
    func testALibrarySelectsTitlesAndCancelClearsThem() {
        let app = launch("watchmymedia://movies")
        defer { app.terminate() }
        let movies = app.tabBars.buttons["Movies"].firstMatch
        (movies.waitForExistence(timeout: 20) ? movies : app.buttons["Movies"].firstMatch).tap()
        let more = app.buttons["library-more"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 10))
        if UIDevice.current.userInterfaceIdiom == .pad {
            XCTAssertTrue(app.buttons["Sort by"].firstMatch.isHittable, "Sort keeps its place in the bar")
        }
        more.tap()
        app.buttons["Select"].firstMatch.tap()
        let count = app.staticTexts["select-count"].firstMatch
        XCTAssertTrue(count.waitForExistence(timeout: 10))
        XCTAssertEqual(count.label, "0 selected")
        XCTAssertFalse(app.buttons["select-mark"].firstMatch.isEnabled, "nothing to act on yet")
        app.buttons["select-all"].firstMatch.tap()
        XCTAssertTrue(waitUntil { count.label != "0 selected" }, count.label)
        XCTAssertTrue(app.buttons["select-mark"].firstMatch.isEnabled)
        shot("A library with its titles ticked")
        app.buttons["select-cancel"].firstMatch.tap()
        XCTAssertTrue(waitUntil { !count.exists }, "Cancel ends selecting")
    }

    @MainActor
    func testMarkWatchedUpToHereSaysHowManyAndUndoes() {
        let app = launch("watchmymedia://shows/100?season=3&episode=100035")
        defer { app.terminate() }
        let more = app.buttons["More"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        let item = app.buttons["episode-mark-through"].firstMatch
        more.tap()
        XCTAssertTrue(item.waitForExistence(timeout: 10))
        item.tap()
        let banner = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "episodes marked watched, up to S")).firstMatch
        XCTAssertTrue(banner.waitForExistence(timeout: 10))
        shot("Marked watched up to here, with Undo")
        app.buttons["through-undo"].firstMatch.tap()
        XCTAssertTrue(waitUntil { !banner.exists }, "Undo takes the banner away")
    }

    @MainActor
    private func launch(_ link: String) -> XCUIApplication {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesSelect", "-open", link]
        app.launch()
        return app
    }

    @MainActor
    private func waitUntil(timeout: TimeInterval = 15, _ done: @escaping @MainActor () -> Bool) -> Bool {
        let end = Date(timeIntervalSinceNow: timeout)
        while Date() < end {
            if done() { return true }
            RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.2))
        }
        return done()
    }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
