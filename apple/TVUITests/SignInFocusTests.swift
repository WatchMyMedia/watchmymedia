import XCTest

/// Sign-in with the Siri Remote, on the fakes. It opens on New code, in a
/// row with Use a password instead and Another server, which Up and Down
/// leave alone; the password form opens on its name; Menu goes from the form
/// back to the code, and from the code to Connect to your server
/// (`ConnectTests`). The fakes approve a code eight seconds after it shows,
/// so the walk on the code asks for a new one first. Runs in
/// `make apple-tv-test-sim`.
final class SignInFocusTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }

    @MainActor
    func testTheCodeOpensOnNewCodeAndMenuGoesToConnecting() {
        let app = XCUIApplication()
        app.launchArguments = ["-fakesSignedOut"]
        app.launch()
        let newCode = app.buttons["signIn-newCode"]
        XCTAssertTrue(newCode.waitUntilExists(timeout: 15))
        XCTAssertTrue(newCode.waitForFocus(), "focus rests on New code: \(app.focusedButton.label)")
        // A fresh code, so the fakes' approval doesn't cut the walk short.
        remote.press(.select)
        XCTAssertTrue(app.staticTexts["Sign in with your phone"].waitUntilExists(timeout: 10))
        XCTAssertTrue(app.staticTexts["Living room server"].exists, "the server is called by its name")
        XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "This device")).firstMatch.exists, "no device line")
        XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "v0.9.3")).firstMatch.exists, "no version")
        XCTAssertTrue(newCode.waitForFocus())
        shot("Sign in, the code")

        let password = app.buttons["Use a password instead"]
        let another = app.buttons["Another server"]
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(password.waitForFocus(), "Right: Use a password instead")
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(another.waitForFocus(), "Right: Another server")
        remote.press(.right)
        remote.press(.up)
        remote.press(.down)
        XCTAssertTrue(another.waitForFocus(), "Right at the end, Up and Down stay put: \(app.focusedButton.label)")
        app.press(.left, thenWaitForFocusToMove: 3)
        app.press(.left, thenWaitForFocusToMove: 3)
        XCTAssertTrue(newCode.waitForFocus(), "Left goes back along the row")

        // The password form, on its name; Menu back to the code.
        app.press(.right, thenWaitForFocusToMove: 3)
        XCTAssertTrue(password.waitForFocus())
        remote.press(.select)
        let name = app.textFields["Name"]
        XCTAssertTrue(name.waitUntilExists(timeout: 10), "the password form is up")
        XCTAssertTrue(name.waitForFocus(), "on the name")
        XCTAssertTrue(app.staticTexts["Type on your iPhone"].exists)
        shot("Sign in with a password")
        remote.press(.menu)
        XCTAssertTrue(newCode.waitUntilExists(timeout: 10), "Menu goes back to the code")
        XCTAssertTrue(newCode.waitForFocus(), "on New code: \(app.focusedButton.label)")

        // Menu from the code: Connect to your server.
        remote.press(.menu)
        XCTAssertTrue(app.staticTexts["Connect to your server"].waitUntilExists(timeout: 10), "Menu from the code goes to connecting to a server")
        XCTAssertTrue(app.buttons["connect-address"].waitForFocus(), "on the address: \(app.focusedButton.label)")
    }
}
