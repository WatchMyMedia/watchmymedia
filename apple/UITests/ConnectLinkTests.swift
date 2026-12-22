import XCTest
import UIKit

/// A link to connect to a server, `watchmymedia://connect?address=…&name=…`,
/// on the fakes, opened through the system as Safari or Messages opens it:
/// the app asks first, over whatever is on screen, and Not now changes
/// nothing. With nobody signed in, yes connects from the first screen; with
/// someone, it runs Add a server.
final class ConnectLinkTests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = false }

    private var pad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    // MARK: Nobody signed in

    @MainActor
    func testALinkAsksThenConnectsAndFillsInTheUsername() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        let address = app.textFields["Server address"]
        XCTAssertTrue(address.waitForExistence(timeout: 15))
        XCTAssertTrue(waitUntil { self.hasKeyboard(address) })
        open("address=https%3A%2F%2Ftv.example.net&name=Riley")
        expect(app, title: "Connect to tv.example.net?", body: "You opened a link to this server. Connect if you know who sent it.", go: "Connect")
        XCTAssertTrue(waitUntil { !self.keyboardIsUp(app) }, "the keyboard under it is away")
        XCTAssertEqual(app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'Living room'")).count, 0, "nothing was asked who it is")
        shot("Link — connect")

        // Not now leaves the first screen as it was, with the cursor back in the address.
        app.buttons["connect-link-not-now"].tap()
        expectNoQuestion(app)
        XCTAssertTrue(app.staticTexts["Connect to your server"].exists)
        XCTAssertTrue(waitUntil { self.hasKeyboard(address) && self.keyboardIsUp(app) })
        address.typeText("t")
        XCTAssertEqual(address.value as? String, "t")

        open("address=https%3A%2F%2Ftv.example.net&name=Riley")
        XCTAssertTrue(app.buttons["connect-link-go"].waitForExistence(timeout: 15))
        app.buttons["connect-link-go"].tap()
        XCTAssertTrue(app.staticTexts["Sign in to Living room server"].waitForExistence(timeout: 15))
        XCTAssertEqual(app.textFields["Username"].value as? String, "Riley")
        let password = app.secureTextFields["Password"]
        XCTAssertTrue(waitUntil { self.hasKeyboard(password) && self.keyboardIsUp(app) }, "the cursor is in the password")
        shot("Link — sign in")
        password.typeText("password\n")
        XCTAssertTrue(app.navigationBars["Home"].waitForExistence(timeout: 20), "signed in")
    }

    @MainActor
    func testALinkThatDoesNotAnswerLeavesItsAddressInTheField() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        let address = app.textFields["Server address"]
        XCTAssertTrue(address.waitForExistence(timeout: 15))
        open("address=https%3A%2F%2Ftv.example.org")
        XCTAssertTrue(app.buttons["connect-link-go"].waitForExistence(timeout: 15))
        app.buttons["connect-link-go"].tap()
        XCTAssertTrue(app.staticTexts["No answer from that address"].waitForExistence(timeout: 15))
        XCTAssertEqual(address.value as? String, "tv.example.org")
        XCTAssertTrue(waitUntil { self.hasKeyboard(address) }, "to put right, as when it was typed")
        shot("Link — no answer")
    }

    /// Sign-in for another server, with the list on this network, which a sheet can't be shown over.
    @MainActor
    func testALinkOverSignInAndOverASheet() {
        let app = launch(["-fakesSignedOut"])
        defer { app.terminate() }
        let name = app.textFields["Username"]
        XCTAssertTrue(name.waitForExistence(timeout: 15))
        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        expect(app, title: "Connect to office-mini.local:27587?", body: nil, go: "Connect")
        // Put away with a swipe, it is Not now.
        let title = app.staticTexts["connect-link-title"]
        title.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.99)))
        expectNoQuestion(app)
        XCTAssertFalse(app.buttons["connect-link-go"].waitForExistence(timeout: 2), "and it doesn't come back")
        XCTAssertTrue(waitUntil { self.hasKeyboard(name) && self.keyboardIsUp(app) })

        putKeyboardAway(app)
        app.buttons["signIn-change"].tapOnceHittable(self)
        app.lookOnThisNetwork()
        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        XCTAssertTrue(app.buttons["connect-link-go"].waitForExistence(timeout: 15))
        shot("Link — over a sheet")
        app.buttons["connect-link-not-now"].tap()
        expectNoQuestion(app)
        XCTAssertTrue(app.buttons["look-close"].isHittable, "the sheet under it is still there")

        // A later link takes the place of the one being asked about.
        open("address=tv.example.org&name=Sam")
        expect(app, title: "Connect to tv.example.org?", body: nil, go: "Connect")
        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        expect(app, title: "Connect to office-mini.local:27587?", body: nil, go: "Connect")
        app.buttons["connect-link-go"].tap()
        XCTAssertTrue(app.staticTexts["Sign in to Office Mac mini"].waitForExistence(timeout: 15))
        XCTAssertEqual(name.value as? String, "Riley")
        XCTAssertTrue(app.buttons["look-close"].waitForNonExistence(timeout: 10))
        expectNoQuestion(app)

        // Straight from one server's sign-in to another's, the cursor moves on to the password.
        open("address=http%3A%2F%2F192.168.1.20%3A27587&name=Sam")
        expect(app, title: "Connect to 192.168.1.20:27587?", body: nil, go: "Connect")
        app.buttons["connect-link-go"].tap()
        XCTAssertTrue(app.staticTexts["Sign in to Living room server"].waitForExistence(timeout: 15))
        XCTAssertEqual(name.value as? String, "Sam")
        XCTAssertTrue(waitUntil { self.hasKeyboard(app.secureTextFields["Password"]) }, "the cursor is in the password")
    }

    @MainActor
    func testWhatIsNotAnAddressOpensTheAppAndAsksNothing() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        XCTAssertTrue(app.textFields["Server address"].waitForExistence(timeout: 15))
        open("address=ftp%3A%2F%2Fnas.local&name=Riley")
        open("name=Riley")
        XCTAssertFalse(app.buttons["connect-link-go"].waitForExistence(timeout: 4))
        XCTAssertEqual(app.textFields["Server address"].value as? String ?? "", "tv.example.net", "empty, with its example")
    }

    /// Plain http over the internet says so, in the words the address field has for it.
    @MainActor
    func testAnUnencryptedAddressSaysSo() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        XCTAssertTrue(app.textFields["Server address"].waitForExistence(timeout: 15))
        open("address=http%3A%2F%2Ftv.example.net")
        expect(app, title: "Connect to http://tv.example.net?", body: nil, go: "Connect")
        XCTAssertTrue(app.staticTexts["This address needs https: plain http only reaches an IP address or a .local name on your network."].exists)
        shot("Link — not encrypted")
    }

    // MARK: Signed in

    @MainActor
    func testALinkWhileSignedInAddsTheServer() {
        let app = launch(["-fakes", "-fakesServers", "-tab", "movies"])
        defer { app.terminate() }
        XCTAssertTrue(app.navigationBars["Movies"].waitForExistence(timeout: 20))
        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        expect(app, title: "Add office-mini.local:27587?",
               body: "You opened a link to this server. You stay signed in to Living room server, and can switch between them in Servers.",
               go: "Add server")
        shot("Link — add")
        app.buttons["connect-link-not-now"].tap()
        expectNoQuestion(app)
        XCTAssertTrue(app.navigationBars["Movies"].isHittable || app.navigationBars["Movies"].exists)

        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        app.buttons["connect-link-go"].tapOnceHittable(self)
        expectSignInStep(app, name: "Riley")
        shot("Link — add, sign in")
        app.secureTextFields["add-password"].typeText("password\n")
        XCTAssertTrue(app.buttons["add-done"].waitForExistence(timeout: 20))
        app.buttons["add-done"].tapOnceHittable(self)
        XCTAssertTrue(app.navigationBars["Home"].waitForExistence(timeout: 20))
    }

    @MainActor
    func testALinkToAServerAddedAlreadySaysSo() {
        let app = launch(["-fakes", "-fakesServers", "-tab", "movies"])
        defer { app.terminate() }
        XCTAssertTrue(app.navigationBars["Movies"].waitForExistence(timeout: 20))
        open("address=http%3A%2F%2F192.168.1.20%3A27587")
        app.buttons["connect-link-go"].tapOnceHittable(self)
        XCTAssertTrue(app.staticTexts["Living room server is already added"].waitForExistence(timeout: 20))
        shot("Link — added already")
        // Cancel goes back to where the link was opened.
        app.buttons["task-cancel"].tapOnceHittable(self)
        XCTAssertTrue(app.navigationBars["Movies"].waitForExistence(timeout: 20))
    }

    /// Over the player, the question leaves it alone; adding the server closes it.
    @MainActor
    func testALinkOverThePlayer() {
        XCUIDevice.shared.orientation = .portrait
        let app = launch(["-fakes", "-open", "watchmymedia://play/9101", "-playerKeepControls"])
        defer { app.terminate(); XCUIDevice.shared.orientation = .portrait }
        let close = app.buttons["Close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 20))
        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        XCTAssertTrue(app.buttons["connect-link-go"].waitForExistence(timeout: 15))
        XCTAssertTrue(waitUntil { app.buttons["connect-link-go"].isHittable && app.buttons["connect-link-not-now"].isHittable }, "both fit on a phone held sideways")
        shot("Link — over the player")
        app.buttons["connect-link-not-now"].tap()
        expectNoQuestion(app)
        XCTAssertTrue(waitUntil { close.exists }, "still playing")

        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        app.buttons["connect-link-go"].tapOnceHittable(self)
        expectSignInStep(app, name: "Riley")
        XCTAssertFalse(close.exists)
        shot("Link — add from the player")
    }

    /// With Live TV, Settings is itself a sheet, and holds Add a server's.
    @MainActor
    func testALinkOverSettingsAsASheet() {
        let app = launch(["-fakes", "-fakesLiveGuide", "-tab", "settings"])
        defer { app.terminate() }
        XCTAssertTrue(app.buttons["settings-sheet-done"].firstMatch.waitForExistence(timeout: 20) || app.buttons["Done"].firstMatch.exists)
        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        app.buttons["connect-link-go"].tapOnceHittable(self)
        expectSignInStep(app, name: "Riley")

        // Steps under way take a later link: the address it reaches is the one signed in to.
        open("address=http%3A%2F%2F192.168.1.20%3A27587&name=Sam")
        XCTAssertTrue(app.staticTexts["connect-link-title"].waitForExistence(timeout: 15))
        app.buttons["connect-link-go"].tapOnceHittable(self)
        XCTAssertTrue(app.staticTexts["Living room server is already added"].waitForExistence(timeout: 20))
        app.buttons["task-cancel"].tapOnceHittable(self)
        XCTAssertTrue(app.buttons["task-cancel"].waitForNonExistence(timeout: 15))
    }

    // MARK: As the window changes

    @MainActor
    func testTheQuestionStaysThroughARotation() throws {
        guard pad else { throw XCTSkip("Outside the player an iPhone's window stays upright.") }
        XCUIDevice.shared.orientation = .portrait
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate(); XCUIDevice.shared.orientation = .portrait }
        XCTAssertTrue(app.textFields["Server address"].waitForExistence(timeout: 15))
        open("address=tv.example.net&name=Riley")
        expect(app, title: "Connect to tv.example.net?", body: nil, go: "Connect")
        XCTAssertEqual(app.buttons["connect-link-go"].frame.midX, app.frame.midX, accuracy: 3, "centred")
        shot("iPad — link, portrait")
        XCUIDevice.shared.orientation = .landscapeLeft
        XCTAssertTrue(waitUntil { app.frame.width > app.frame.height })
        expect(app, title: "Connect to tv.example.net?", body: nil, go: "Connect")
        XCTAssertEqual(app.buttons["connect-link-go"].frame.midX, app.frame.midX, accuracy: 3)
        shot("iPad — link, landscape")
        app.buttons["connect-link-go"].tap()
        XCTAssertTrue(app.textFields["Username"].waitForExistence(timeout: 15))
        XCTAssertEqual(app.textFields["Username"].value as? String, "Riley")
    }

    /// Made as narrow as an iPhone and wide again while the app is signed in, which swaps the tabs' layouts under it.
    @MainActor
    func testTheQuestionStaysAsAnIPadWindowChangesSize() throws {
        guard pad else { throw XCTSkip("Requires an iPad.") }
        guard #available(iOS 26, *) else { throw XCTSkip("Requires iPadOS window resizing.") }
        XCUIDevice.shared.orientation = .landscapeLeft
        let app = launch(["-fakes", "-fakesServers", "-tab", "movies"])
        defer { app.terminate(); XCUIDevice.shared.orientation = .portrait }
        XCTAssertTrue(app.staticTexts["Movies"].firstMatch.waitForExistence(timeout: 20) || app.navigationBars["Movies"].exists)
        let wide = app.windows.firstMatch.frame
        open("address=http%3A%2F%2Foffice-mini.local%3A27587&name=Riley")
        expect(app, title: "Add office-mini.local:27587?", body: nil, go: "Add server")
        shot("iPad — link, add")
        app.coordinate(withNormalizedOffset: CGVector(dx: 1, dy: 1)).withOffset(CGVector(dx: -3, dy: -3))
            .press(forDuration: 0.5, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.9)))
        XCTAssertTrue(waitUntil { app.windows.firstMatch.frame.width < 600 }, "the window went compact")
        expect(app, title: "Add office-mini.local:27587?", body: nil, go: "Add server")
        XCTAssertTrue(waitUntil { app.buttons["connect-link-go"].isHittable && app.buttons["connect-link-not-now"].isHittable })
        shot("iPad — link, compact window")

        // Back to full width: the window keeps its size for whatever is opened next.
        let window = app.windows.firstMatch
        window.coordinate(withNormalizedOffset: CGVector(dx: 1, dy: 1)).withOffset(CGVector(dx: -3, dy: -3))
            .press(forDuration: 0.5, thenDragTo: window.coordinate(withNormalizedOffset: .zero)
                .withOffset(CGVector(dx: wide.maxX - window.frame.minX - 3, dy: wide.maxY - window.frame.minY - 3)))
        XCTAssertTrue(waitUntil { app.windows.firstMatch.frame.width >= 1000 })
        expect(app, title: "Add office-mini.local:27587?", body: nil, go: "Add server")
        app.buttons["connect-link-go"].tapOnceHittable(self)
        expectSignInStep(app, name: "Riley")
        shot("iPad — link, add, sign in")
    }

    // MARK: Helpers

    @MainActor
    private func launch(_ arguments: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = arguments
        app.launch()
        return app
    }

    /// Opens a link to connect, as another app would.
    @MainActor
    private func open(_ query: String) {
        XCUIDevice.shared.system.open(URL(string: "watchmymedia://connect?\(query)")!)
    }

    @MainActor
    private func expect(_ app: XCUIApplication, title: String, body: String?, go: String, file: StaticString = #filePath, line: UInt = #line) {
        let shown = app.staticTexts["connect-link-title"]
        XCTAssertTrue(shown.waitForExistence(timeout: 15), "the question", file: file, line: line)
        XCTAssertTrue(waitUntil { shown.label == title }, "\(shown.label) for \(title)", file: file, line: line)
        if let body { XCTAssertTrue(app.staticTexts[body].exists, body, file: file, line: line) }
        XCTAssertEqual(app.buttons["connect-link-go"].label, go, file: file, line: line)
        XCTAssertEqual(app.buttons["connect-link-not-now"].label, "Not now", file: file, line: line)
    }

    @MainActor
    private func expectNoQuestion(_ app: XCUIApplication, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(app.buttons["connect-link-go"].waitForNonExistence(timeout: 10), "the question has gone", file: file, line: line)
    }

    /// Add a server's sign-in, with the link's name in it and the cursor in the password.
    @MainActor
    private func expectSignInStep(_ app: XCUIApplication, name: String, file: StaticString = #filePath, line: UInt = #line) {
        let field = app.textFields["add-name"]
        XCTAssertTrue(field.waitForExistence(timeout: 20), "Add a server's sign-in", file: file, line: line)
        XCTAssertEqual(field.value as? String, name, file: file, line: line)
        let password = app.secureTextFields["add-password"]
        XCTAssertTrue(waitUntil { self.hasKeyboard(password) }, "the cursor is in the password", file: file, line: line)
    }

    @MainActor
    private func hasKeyboard(_ field: XCUIElement) -> Bool {
        field.exists && (field.value(forKey: "hasKeyboardFocus") as? Bool) == true
    }

    /// On iPad a keyboard that has been put away is still there, below the screen.
    @MainActor
    private func keyboardIsUp(_ app: XCUIApplication) -> Bool {
        let keyboard = app.keyboards.firstMatch
        return keyboard.exists && keyboard.frame.minY < app.frame.maxY - 60
    }

    @MainActor
    private func putKeyboardAway(_ app: XCUIApplication) {
        guard keyboardIsUp(app) else { return }
        let hide = app.keyboards.firstMatch.buttons["Hide keyboard"].firstMatch
        if hide.exists {
            hide.tap()
        } else {
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
                .press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.98)))
        }
        XCTAssertTrue(waitUntil { !self.keyboardIsUp(app) }, "the keyboard is away")
    }

    @MainActor
    fileprivate func waitUntil(timeout: TimeInterval = 10, _ condition: @escaping @MainActor () -> Bool) -> Bool {
        let met = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in MainActor.assumeIsolated { condition() } }, object: nil)
        return XCTWaiter.wait(for: [met], timeout: timeout) == .completed
    }

    @MainActor
    private func shot(_ name: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}

private extension XCUIElement {
    /// Taps it once it is there and nothing moving is over it.
    @MainActor
    func tapOnceHittable(_ test: ConnectLinkTests, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(waitForExistence(timeout: 15), file: file, line: line)
        XCTAssertTrue(test.waitUntil { self.isHittable }, file: file, line: line)
        tap()
    }
}
