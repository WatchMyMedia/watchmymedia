import XCTest

/// Sign in with a passkey on the fakes (`-fakesPasskeys`): the button shows
/// under Sign in where the server has passkeys at this address, takes the
/// person to the code that the server's own page approves, "Use a password
/// instead" goes back to the form, and the code signs the phone in once the
/// fakes approve it. Account & devices has the Passkeys row under "Password
/// and passkeys"; on an older server neither shows.
final class PasskeySignInTests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    private func launch(_ arguments: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = arguments
        app.launch()
        return app
    }

    @MainActor
    func testAPasskeyTakesTheCodeOnTheServersPageAndSignsIn() {
        let app = launch(["-fakesSignedOut", "-fakesPasskeys"])
        defer { app.terminate() }
        let passkey = app.buttons["signIn-passkey"]
        XCTAssertTrue(passkey.waitForExistence(timeout: 15), "the server has passkeys at this address")
        XCTAssertEqual(passkey.label, "Sign in with a passkey")
        XCTAssertTrue(app.staticTexts["Opens this server’s sign-in page, where your passkey works. Approve this iPhone there."].exists
                      || app.staticTexts["Opens this server’s sign-in page, where your passkey works. Approve this iPad there."].exists)

        passkey.tap()
        let onward = app.buttons["signIn-continue"]
        XCTAssertTrue(onward.waitForExistence(timeout: 10), "the way to the server's page")
        XCTAssertTrue(app.staticTexts["signIn-code"].waitForExistence(timeout: 10), "with the code it should show")
        XCTAssertEqual(onward.label, "Continue")
        let usePassword = app.buttons["signIn-usePassword"]
        XCTAssertTrue(usePassword.exists)
        usePassword.tap()
        XCTAssertTrue(passkey.waitForExistence(timeout: 10), "Use a password instead goes back to the form")
        XCTAssertTrue(app.secureTextFields.firstMatch.exists)

        passkey.tap()
        // The fakes approve the code by themselves after a few seconds, as the server's page would.
        XCTAssertTrue(app.buttons["Home"].waitForExistence(timeout: 30) || app.tabBars.buttons["Home"].exists, "signed in")
    }

    @MainActor
    func testAccountAndDevicesOpensTheServersPageForPasskeys() {
        let app = launch(["-fakes", "-fakesPasskeys", "-tab", "settings", "-settingsPage", "account"])
        defer { app.terminate() }
        let row = app.buttons["account-passkeys"]
        XCTAssertTrue(row.waitForExistence(timeout: 15))
        XCTAssertTrue(row.label.contains("Passkeys"), row.label)
        XCTAssertTrue(app.staticTexts["PASSWORD AND PASSKEYS"].exists || app.staticTexts["Password and passkeys"].exists)
    }

    @MainActor
    func testAnOlderServerShowsNothingNew() {
        let app = launch(["-fakesSignedOut"])
        defer { app.terminate() }
        XCTAssertTrue(app.buttons["Sign in"].waitForExistence(timeout: 15))
        XCTAssertFalse(app.buttons["signIn-passkey"].exists)
        app.terminate()

        let settings = launch(["-fakes", "-tab", "settings", "-settingsPage", "account"])
        XCTAssertTrue(settings.buttons["account-changePassword"].waitForExistence(timeout: 15))
        XCTAssertFalse(settings.descendants(matching: .any)["account-passkeys"].exists)
    }
}
