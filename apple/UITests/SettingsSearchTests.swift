import XCTest
import UIKit

/// Search settings on the fakes: typing filters Settings to a card per
/// matching group, a match opens its page at the setting, Back (on iPhone)
/// comes back to the matches with the text kept, nothing matching says so
/// and points an admin at Server settings, a web tab's name finds Server
/// settings, and leaving Settings forgets the text. On an iPhone, where a
/// server with Live TV makes Settings a sheet with Done in its bar, and on
/// an iPad, where the list stays beside the page and ⌘F puts the cursor in
/// the field.
final class SettingsSearchTests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = false }

    private var pad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    @MainActor
    func testAMatchOpensItsPageAtTheSettingAndTheMatchesStay() {
        let app = launch(["-fakesDialogue"])
        defer { app.terminate() }
        type("sub", in: app)
        XCTAssertTrue(waitFor(app.staticTexts["settings-search-count"], "label == '5 results'"))
        XCTAssertTrue(app.buttons["settings-search-group-languages"].exists, "the group is a row of its own")
        XCTAssertFalse(app.buttons["settings-playback"].exists, "groups with nothing to show are gone")
        let size = app.buttons["settings-search-subtitle-size"]
        XCTAssertEqual(size.label, "Subtitle size, in Audio & subtitles")
        let download = app.buttons["settings-search-automatic-download"]
        XCTAssertEqual(download.label, "Automatic download, in Audio & subtitles, Online subtitles", "the heading that matched is its second line")
        shot(app, "Search settings — sub")

        size.tap()
        let picker = app.descendants(matching: .any)["settings-subtitle-size"]
        XCTAssertTrue(picker.waitForExistence(timeout: 10), "Audio & subtitles opens")
        XCTAssertTrue(waitFor(picker, "isHittable == true"), "scrolled to Subtitle size")
        shot(app, "Search settings — Subtitle size opened")

        if pad {
            // The list stays beside the page, the match that opened it marked.
            XCTAssertTrue(size.exists)
            XCTAssertTrue(size.isSelected)
        } else {
            app.navigationBars.buttons.element(boundBy: 0).tap()
            XCTAssertTrue(size.waitForExistence(timeout: 10), "Back comes back to the matches")
            XCTAssertTrue(size.isSelected, "with the match that was opened marked")
            XCTAssertEqual(field(app).value as? String, "sub", "and the text kept")
        }

        // Clearing the field brings the whole menu back and leaves the open page open.
        field(app).buttons.firstMatch.tap()
        XCTAssertTrue(app.buttons["settings-playback"].waitForExistence(timeout: 10))
        if pad { XCTAssertTrue(picker.exists) }
    }

    @MainActor
    func testNothingMatchingSaysSoAndPointsAnAdminAtServerSettings() {
        let admin = launch([])
        type("parental", in: admin)
        XCTAssertTrue(admin.staticTexts["No Results for “parental”"].waitForExistence(timeout: 10))
        XCTAssertTrue(admin.buttons["settings-search-server-pointer"].waitForExistence(timeout: 10), "an admin is pointed at Server settings")
        admin.terminate()

        let member = launch(["-fakesMember"])
        defer { member.terminate() }
        type("parental", in: member)
        XCTAssertTrue(member.staticTexts["No Results for “parental”"].waitForExistence(timeout: 10))
        XCTAssertFalse(member.buttons["settings-search-server-pointer"].exists, "a member has no Server settings")
        type(" libraries", in: member, clearing: true)
        XCTAssertTrue(member.staticTexts["No Results for “libraries”"].waitForExistence(timeout: 10), "nor the web's tabs")
    }

    @MainActor
    func testAWebTabsNameFindsServerSettingsInTheWebApp() {
        let app = launch([])
        defer { app.terminate() }
        type("libraries", in: app)
        let match = app.buttons["settings-search-server-settings"]
        XCTAssertTrue(match.waitForExistence(timeout: 10))
        XCTAssertEqual(match.label, "Open Server settings, in Server, Libraries is in the web app")
        XCTAssertTrue(app.buttons["settings-search-group-server"].exists)
        XCTAssertTrue(waitFor(app.staticTexts["settings-search-count"], "label == '1 result'"))
    }

    @MainActor
    func testLeavingSettingsForgetsTheText() throws {
        try XCTSkipIf(pad, "On iPad the tabs are at the top and the same rule holds; checked on iPhone")
        let app = launch([])
        defer { app.terminate() }
        type("down", in: app)
        XCTAssertTrue(app.staticTexts["settings-search-count"].waitForExistence(timeout: 10))
        // The keyboard covers the tab bar. Its Search key puts it away, and opens nothing on iPhone.
        app.keyboards.buttons["Search"].tap()
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["settings-search-count"].exists, "the matches stay")
        let home = app.tabBars.buttons["Home"].exists ? app.tabBars.buttons["Home"] : app.buttons["Home"]
        home.tap()
        XCTAssertTrue(waitFor(home, "isSelected == true"))
        let settings = app.tabBars.buttons["Settings"].exists ? app.tabBars.buttons["Settings"] : app.buttons["Settings"]
        settings.tap()
        XCTAssertTrue(app.buttons["settings-playback"].waitForExistence(timeout: 10), "the whole menu")
        XCTAssertFalse(app.staticTexts["settings-search-count"].exists)
    }

    @MainActor
    func testTheLiveTVSheetHasDoneInItsBarAndCancelWhileSearching() throws {
        try XCTSkipIf(pad, "On iPad the sheet is the split view, with Done over its corner")
        let app = launch(["-fakesLiveTV"])
        defer { app.terminate() }
        let done = app.navigationBars.buttons["settings-sheet-done"]
        XCTAssertTrue(done.waitForExistence(timeout: 20), "Done is in the navigation bar")
        type("down", in: app)
        XCTAssertTrue(app.staticTexts["settings-search-count"].waitForExistence(timeout: 10))
        XCTAssertFalse(done.isHittable, "the field has the bar while it is in use")
        shot(app, "Search settings — the Live TV sheet")
        // The system's Cancel: an × labelled Close on iOS 27.
        let cancel = app.buttons["Close"].exists ? app.buttons["Close"] : app.buttons["Cancel"]
        cancel.firstMatch.tap()
        XCTAssertTrue(app.buttons["settings-accountCard"].waitForExistence(timeout: 10), "Cancel brings the whole menu back")
        XCTAssertTrue(waitFor(done, "isHittable == true"))
        done.tap()
        XCTAssertTrue(done.waitForNonExistence(timeout: 10), "Done closes Settings")
    }

    @MainActor
    func testCommandFPutsTheCursorInSearchSettingsAndReturnOpensTheFirstMatch() throws {
        try XCTSkipIf(!pad, "Keyboard checks run on an iPad simulator.")
        let app = launch(["-fakesDialogue"])
        defer { app.terminate() }
        XCTAssertTrue(app.buttons["settings-playback"].waitForExistence(timeout: 20))
        XCTAssertTrue(waitFor(field(app), "isHittable == true"))
        app.typeKey("f", modifierFlags: .command)
        // On the iPadOS 27.2 simulator the first key press after the app is launched again in
        // the same run never reached it (no key command ran, by the app's log), so a press that
        // changed nothing is made once more.
        if !waitFor(field(app), "hasKeyboardFocus == true") { app.typeKey("f", modifierFlags: .command) }
        XCTAssertTrue(waitFor(field(app), "hasKeyboardFocus == true"), "⌘F in Settings is Search settings")
        field(app).typeText("size")
        XCTAssertTrue(app.buttons["settings-search-subtitle-size"].waitForExistence(timeout: 10))
        field(app).typeText("\n")
        XCTAssertTrue(app.descendants(matching: .any)["settings-subtitle-size"].waitForExistence(timeout: 10), "Return opens the first match")
    }

    // MARK: Helpers

    @MainActor
    private func launch(_ extra: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-tab", "settings"] + extra
        app.launch()
        return app
    }

    /// Settings' field, by its prompt: another tab's may still be in the tree.
    @MainActor
    private func field(_ app: XCUIApplication) -> XCUIElement {
        app.searchFields["Search settings"].firstMatch
    }

    @MainActor
    private func type(_ text: String, in app: XCUIApplication, clearing: Bool = false) {
        let field = field(app)
        XCTAssertTrue(field.waitForExistence(timeout: 20))
        if clearing, field.buttons.firstMatch.exists { field.buttons.firstMatch.tap() }
        field.tap()
        // On a busy simulator the tap can land before the field takes focus.
        XCTAssertTrue(waitFor(field, "hasKeyboardFocus == true"))
        field.typeText(text.trimmingCharacters(in: .whitespaces))
    }

    private func waitFor(_ element: XCUIElement, _ format: String) -> Bool {
        let done = expectation(for: NSPredicate(format: format), evaluatedWith: element)
        return XCTWaiter().wait(for: [done], timeout: 10) == .completed
    }

    @MainActor
    private func shot(_ app: XCUIApplication, _ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
