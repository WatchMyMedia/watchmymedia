import XCTest
import UIKit

/// Connect to your server, the first screen, on the fakes: the address is
/// all it asks for and nothing is looked for until asked; what each failure
/// says, with the address kept; Look on this network, with servers and with
/// none; servers that show by themselves afterwards, and those used before.
/// On an iPhone and on an iPad, where the column is centred and stays as it
/// was when the window changes size.
final class ConnectTests: XCTestCase {
    override func setUp() async throws { continueAfterFailure = false }

    private var pad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    // MARK: The address

    @MainActor
    func testTheFirstLaunchAsksOnlyForTheAddress() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        let address = app.textFields["Server address"]
        XCTAssertTrue(address.waitForExistence(timeout: 15))
        XCTAssertTrue(app.staticTexts["Connect to your server"].exists)
        XCTAssertTrue(app.staticTexts["Enter the address you were given by the person who runs it."].exists)
        XCTAssertTrue(waitUntil { self.hasKeyboard(address) }, "the cursor is in the address")
        XCTAssertEqual(app.buttons["connect-look"].label, "Look on this network instead")
        XCTAssertFalse(app.staticTexts["On this network"].exists)
        XCTAssertFalse(app.staticTexts["Used before"].exists)
        XCTAssertEqual(servers(app).count, 0, "nothing is looked for by itself")
        XCTAssertFalse(app.buttons["Sign in"].exists)
        shot("Connect — first launch")

        // Connect with nothing typed.
        app.buttons["connect-go"].tap()
        XCTAssertTrue(app.staticTexts["Enter the address first."].waitForExistence(timeout: 5))
        XCTAssertTrue(waitUntil { self.hasKeyboard(address) })
        shot("Connect — nothing typed")
        address.typeText("t")
        XCTAssertTrue(app.staticTexts["Enter the address first."].waitForNonExistence(timeout: 5), "typing takes it away")
    }

    @MainActor
    func testAnAddressThatDoesNotAnswerIsKeptToBePutRight() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        let address = app.textFields["Server address"]
        type("tv.example.org", into: address, app)
        app.buttons["connect-go"].tap()
        XCTAssertTrue(app.staticTexts["No answer from that address"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["Check the spelling with the person who runs the server. It may also be switched off."].exists)
        XCTAssertEqual(address.value as? String, "tv.example.org", "what was typed stays")
        XCTAssertTrue(waitUntil { self.hasKeyboard(address) }, "with the cursor back in it")
        XCTAssertEqual(app.buttons["connect-go"].label, "Connect")
        XCTAssertTrue(waitUntil { app.buttons["connect-look"].isHittable }, "nothing is under the keyboard")
        shot("Connect — no answer")

        app.buttons["connect-clear"].tap()
        XCTAssertTrue(app.staticTexts["No answer from that address"].waitForNonExistence(timeout: 5))
        type("192.168.1.99", into: address, app)
        app.buttons["connect-go"].tap()
        XCTAssertTrue(app.staticTexts["That address only works at the server’s home"].waitForExistence(timeout: 10))
        XCTAssertEqual(address.value as? String, "192.168.1.99")
        XCTAssertEqual(app.buttons["connect-go"].label, "Try again")
        XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 5), "typing it again would not help")
        shot("Connect — a home address away from home")
    }

    @MainActor
    func testConnectingCanBeCancelledAndKeepsTheAddress() {
        let app = launch(["-fakesFirstLaunch", "-fakesSlowConnect"])
        defer { app.terminate() }
        let address = app.textFields["Server address"]
        type("tv.example.net", into: address, app)
        app.buttons["connect-go"].tap()
        XCTAssertTrue(app.buttons["connect-cancel"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["connect-go"].label.contains("Connecting…"), app.buttons["connect-go"].label)
        XCTAssertFalse(app.buttons["connect-look"].exists)
        XCTAssertFalse(app.buttons["connect-clear"].exists)
        shot("Connect — connecting")
        app.buttons["connect-cancel"].tap()
        XCTAssertTrue(app.buttons["connect-look"].waitForExistence(timeout: 5))
        XCTAssertEqual(address.value as? String, "tv.example.net")
        XCTAssertFalse(app.descendants(matching: .any)["connect-problem"].exists, "giving up is no failure")

        // Left alone, it connects.
        app.buttons["connect-go"].tap()
        XCTAssertTrue(app.textFields["Username"].waitForExistence(timeout: 20))
    }

    @MainActor
    func testConnectsSignsInAndChangeGoesBackToTheAddress() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        type("http://192.168.1.20:27587\n", into: app.textFields["Server address"], app)
        XCTAssertTrue(app.staticTexts["Sign in to Living room server"].waitForExistence(timeout: 15), "Go on the keyboard connects")
        XCTAssertTrue(app.staticTexts["Use the username and password you were given."].exists)
        let name = app.textFields["Username"]
        XCTAssertTrue(waitUntil { self.hasKeyboard(name) })
        shot("Sign in — keyboard up")
        type("Sam", into: name, app)

        // Change, and the server just left is under Used before; what was typed is still there.
        putKeyboardAway(app)
        XCTAssertTrue(app.staticTexts["Connected to 192.168.1.20:27587"].waitForExistence(timeout: 5))
        shot("Sign in")
        app.buttons["signIn-change"].tap()
        XCTAssertTrue(app.staticTexts["Connect to your server"].waitForExistence(timeout: 10))
        let before = app.buttons["connect-server-srv-living"]
        XCTAssertTrue(before.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["Used before"].exists)
        before.tap()
        XCTAssertTrue(name.waitForExistence(timeout: 15))
        XCTAssertEqual(name.value as? String, "Sam")
        type("password\n", into: app.secureTextFields["Password"], app)
        XCTAssertTrue(app.navigationBars["Home"].waitForExistence(timeout: 20), "signed in")
    }

    /// A server whose sign-in protection only its own page can answer.
    @MainActor
    func testAServerThatSignsInOnItsOwnPageSaysSo() {
        let app = launch(["-fakesNoServer", "-fakesPairingHolds"])
        defer { app.terminate() }
        let remote = app.buttons["connect-server-srv-remote"]
        XCTAssertTrue(remote.waitForExistence(timeout: 15))
        remote.tap()
        XCTAssertTrue(app.staticTexts["This server has you sign in on its own page. Use the username and password you were given."].waitForExistence(timeout: 15))
        XCTAssertTrue(app.staticTexts["signIn-code"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["The page should show this code. If it does, approve it and you’re in."].exists)
        XCTAssertTrue(app.buttons["signIn-continue"].isEnabled)
        XCTAssertFalse(app.secureTextFields.firstMatch.exists)
        shot("Sign in — on the server's own page")
    }

    // MARK: On this network

    @MainActor
    func testLookOnThisNetworkListsServersThatThenShowByThemselves() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        app.lookOnThisNetwork()
        XCTAssertTrue(app.staticTexts["On this network"].firstMatch.exists)
        let listed = app.buttons["look-server-srv-living"]
        XCTAssertTrue(listed.waitForExistence(timeout: 10) && app.buttons["look-server-srv-office"].exists)
        XCTAssertTrue(listed.label.contains("Not signed in"), listed.label)
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Only servers on the Wi-Fi you’re using now appear here.")).firstMatch.exists)
        shot("On this network")

        // Closed, they are under Connect, in the link's place.
        app.buttons["look-close"].tap()
        XCTAssertTrue(app.buttons["look-close"].waitForNonExistence(timeout: 10))
        let office = app.buttons["connect-server-srv-office"]
        XCTAssertTrue(app.buttons["connect-server-srv-living"].exists && office.exists)
        XCTAssertFalse(app.buttons["connect-look"].exists)
        office.tap()
        XCTAssertTrue(app.staticTexts["Sign in to Office Mac mini"].waitForExistence(timeout: 15))
    }

    @MainActor
    func testChoosingInTheListGoesToSignIn() {
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        app.lookOnThisNetwork()
        let office = app.buttons["look-server-srv-office"]
        XCTAssertTrue(office.waitForExistence(timeout: 10))
        office.tap()
        XCTAssertTrue(app.staticTexts["Sign in to Office Mac mini"].waitForExistence(timeout: 15))
        XCTAssertTrue(app.buttons["look-close"].waitForNonExistence(timeout: 10), "the list closes")
        XCTAssertTrue(waitUntil { app.textFields["Username"].isHittable })
    }

    @MainActor
    func testNothingOnThisNetworkSendsYouToTheAddress() {
        let app = launch(["-fakesFirstLaunch", "-fakesNoServersFound"])
        defer { app.terminate() }
        app.lookOnThisNetwork()
        XCTAssertTrue(app.staticTexts["Looking for servers…"].exists)
        let none = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "No servers on this Wi-Fi")).firstMatch
        XCTAssertTrue(none.waitForExistence(timeout: 20))
        XCTAssertTrue(none.label.contains("That’s normal if the server is in someone else’s home. Enter the address they gave you."), none.label)
        shot("On this network — none")
        app.buttons["look-again"].tap()
        XCTAssertTrue(app.staticTexts["Looking for servers…"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.buttons["look-enter-address"].waitForExistence(timeout: 20))
        app.buttons["look-enter-address"].tap()
        let address = app.textFields["Server address"]
        XCTAssertTrue(waitUntil { self.hasKeyboard(address) }, "the cursor goes to the address")
        XCTAssertTrue(app.buttons["connect-look"].exists, "with nothing found the link stays")
    }

    /// Once someone has looked here, servers show as the screen opens, and take nothing from the address.
    @MainActor
    func testADeviceThatHasLookedBeforeShowsItsServersByThemselves() {
        let app = launch(["-fakesFirstLaunch", "-fakesLookedBefore"])
        defer { app.terminate() }
        XCTAssertTrue(app.buttons["connect-server-srv-living"].waitForExistence(timeout: 15))
        XCTAssertTrue(app.staticTexts["On this network"].exists)
        XCTAssertFalse(app.buttons["connect-look"].exists)
        XCTAssertTrue(waitUntil { self.hasKeyboard(app.textFields["Server address"]) }, "the cursor stays in the address")
        shot("Connect — servers by themselves")
    }

    @MainActor
    func testLocalNetworkRefusedSaysWhereToAllowIt() {
        let app = launch(["-fakesFirstLaunch", "-localNetworkDenied"])
        defer { app.terminate() }
        app.lookOnThisNetwork()
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Local network is off for WatchMyMedia")).firstMatch.waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["Open Settings"].exists)
        shot("On this network — local network off")
        app.buttons["look-enter-address"].tap()
        type("192.168.1.99\n", into: app.textFields["Server address"], app)
        XCTAssertTrue(app.staticTexts["Local network access is turned off for WatchMyMedia"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["Open Settings"].exists)
        shot("Connect — local network off")
    }

    // MARK: Used before

    @MainActor
    func testServersUsedBeforeAreOneTapAwayAndCanBeForgotten() {
        let app = launch(["-fakesNoServer"])
        defer { app.terminate() }
        let living = app.buttons["connect-server-srv-living"], old = app.buttons["connect-server-srv-nas"]
        XCTAssertTrue(living.waitForExistence(timeout: 15))
        XCTAssertTrue(living.label.contains("Sam · last used"), living.label)
        XCTAssertFalse(app.keyboards.firstMatch.waitForExistence(timeout: 2), "the keyboard would cover them")
        XCTAssertTrue(living.isHittable)
        shot("Connect — used before")

        // One this app is too new for says so, under the list.
        XCTAssertTrue(old.label.contains("Too old for this app"), old.label)
        old.tap()
        XCTAssertTrue(app.staticTexts["That server is too old for this app"].waitForExistence(timeout: 10))
        shot("Connect — too old")

        old.press(forDuration: 1.2)
        let forget = app.buttons["Forget"].firstMatch
        XCTAssertTrue(forget.waitForExistence(timeout: 5))
        forget.tap()
        XCTAssertTrue(old.waitForNonExistence(timeout: 10))
        XCTAssertTrue(living.exists)
    }

    /// Paste is the system's button, which does nothing when something else takes its presses.
    @MainActor
    func testACopiedAddressIsPasted() {
        UIPasteboard.general.string = "https://tv.example.net/login"
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate() }
        let address = app.textFields["Server address"]
        XCTAssertTrue(address.waitForExistence(timeout: 15))
        app.buttons["connect-paste"].tap()
        XCTAssertTrue(waitUntil { address.value as? String == "https://tv.example.net/login" })
        XCTAssertTrue(app.buttons["connect-clear"].exists, "Clear takes its place")
        app.buttons["connect-go"].tap()
        XCTAssertTrue(app.buttons["signIn-change"].waitForExistence(timeout: 15))
    }

    // MARK: iPad

    /// One centred column, and what is typed stays when the iPad turns and
    /// when its window is made as narrow as an iPhone.
    @MainActor
    func testTheColumnIsCentredAndKeepsWhatIsTypedAsTheWindowChanges() throws {
        guard pad else { throw XCTSkip("Requires an iPad.") }
        guard #available(iOS 26, *) else { throw XCTSkip("Requires iPadOS window resizing.") }
        XCUIDevice.shared.orientation = .landscapeLeft
        let app = launch(["-fakesFirstLaunch"])
        defer { app.terminate(); XCUIDevice.shared.orientation = .portrait }
        let address = app.textFields["Server address"]
        XCTAssertTrue(address.waitForExistence(timeout: 15))
        let connect = app.buttons["connect-go"]
        XCTAssertEqual(connect.frame.midX, app.frame.midX, accuracy: 2)
        XCTAssertEqual(connect.frame.width, 460, accuracy: 2)
        shot("iPad — connect, landscape")
        type("tv.example.org", into: address, app)
        putKeyboardAway(app)
        shot("iPad — connect, typed")

        XCUIDevice.shared.orientation = .portrait
        XCTAssertTrue(waitUntil { app.frame.height > app.frame.width })
        XCTAssertEqual(address.value as? String, "tv.example.org")
        shot("iPad — connect, portrait")
        XCUIDevice.shared.orientation = .landscapeLeft
        XCTAssertTrue(waitUntil { app.frame.height < app.frame.width })

        // The window's corner is under the keyboard while it is up.
        putKeyboardAway(app)
        let wide = app.windows.firstMatch.frame
        let corner = app.coordinate(withNormalizedOffset: CGVector(dx: 1, dy: 1)).withOffset(CGVector(dx: -3, dy: -3))
        corner.press(forDuration: 0.5, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.9)))
        XCTAssertTrue(waitUntil { app.windows.firstMatch.frame.width < 600 }, "the window went compact")
        XCTAssertEqual(address.value as? String, "tv.example.org", "a compact window keeps the address")
        XCTAssertTrue(waitUntil { connect.isHittable })
        shot("iPad — connect, compact window")

        // Back to full width: the window keeps its size for whatever is opened next.
        let window = app.windows.firstMatch
        window.coordinate(withNormalizedOffset: CGVector(dx: 1, dy: 1)).withOffset(CGVector(dx: -3, dy: -3))
            .press(forDuration: 0.5, thenDragTo: window.coordinate(withNormalizedOffset: .zero)
                .withOffset(CGVector(dx: wide.maxX - window.frame.minX - 3, dy: wide.maxY - window.frame.minY - 3)))
        XCTAssertTrue(waitUntil { app.windows.firstMatch.frame.width >= 1000 })
        XCTAssertEqual(address.value as? String, "tv.example.org")
        connect.tap()
        XCTAssertTrue(app.staticTexts["No answer from that address"].waitForExistence(timeout: 10))
        shot("iPad — connect, no answer")
    }

    // MARK: Helpers

    @MainActor
    private func launch(_ arguments: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = arguments
        app.launch()
        return app
    }

    @MainActor
    private func servers(_ app: XCUIApplication) -> XCUIElementQuery {
        app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'connect-server-'"))
    }

    @MainActor
    private func hasKeyboard(_ field: XCUIElement) -> Bool {
        field.exists && (field.value(forKey: "hasKeyboardFocus") as? Bool) == true
    }

    /// Types once the field has the cursor, tapping it when it hasn't taken it by itself.
    @MainActor
    private func type(_ text: String, into field: XCUIElement, _ app: XCUIApplication) {
        XCTAssertTrue(field.waitForExistence(timeout: 15))
        for _ in 0..<4 where !waitUntil(timeout: 2, { self.hasKeyboard(field) }) { field.tap() }
        field.typeText(text)
    }

    /// Drags the page down over the keyboard, which takes it away, or on iPad presses the keyboard's own key for it.
    @MainActor
    private func putKeyboardAway(_ app: XCUIApplication) {
        let keyboard = app.keyboards.firstMatch
        // On iPad one that has been put away is still there, below the screen.
        let up = { keyboard.exists && keyboard.frame.minY < app.frame.maxY - 60 }
        guard up() else { return }
        let hide = keyboard.buttons["Hide keyboard"].firstMatch
        if hide.exists {
            hide.tap()
            XCTAssertTrue(waitUntil(timeout: 5) { !up() })
            return
        }
        let from = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
        from.press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.98)))
        _ = keyboard.waitForNonExistence(timeout: 5)
    }

    @MainActor
    private func waitUntil(timeout: TimeInterval = 10, _ condition: @escaping @MainActor () -> Bool) -> Bool {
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
