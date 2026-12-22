import XCTest

/// Connect to your server with the Siri Remote, on the fakes: focus starts
/// on Enter its address, whose keyboard connects; what each failure says,
/// with what was typed kept; Look on this network and back; servers that
/// show by themselves without moving focus; and giving up on connecting.
final class ConnectTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws { continueAfterFailure = false }

    // MARK: The address

    @MainActor
    func testTheFirstLaunchAsksOnlyForTheAddress() {
        let app = launch(["-fakesFirstLaunch"])
        let address = app.buttons["connect-address"], look = app.buttons["connect-look"]
        XCTAssertTrue(address.waitUntilExists(timeout: 15))
        XCTAssertTrue(address.waitForFocus(), "focus starts on the address: \(app.focusedButton.label)")
        XCTAssertTrue(app.staticTexts["Connect to your server"].exists)
        XCTAssertTrue(app.staticTexts["Enter the address you were given by the person who runs it."].exists)
        XCTAssertTrue(address.label.contains("Enter its address") && address.label.contains("Such as tv.example.net"), address.label)
        XCTAssertTrue(look.label.contains("Look on this network") && look.label.contains("If the server is in this home"), look.label)
        XCTAssertEqual(app.buttons.count, 2, "two rows, and nothing looked for by itself")
        shot("Connect, first launch")

        // Up and Down stop at the ends.
        remote.press(.up)
        XCTAssertTrue(address.waitForFocus())
        app.press(.down, thenWaitForFocusToMove: 3)
        XCTAssertTrue(look.waitForFocus(), "Down: Look on this network")
        remote.press(.down)
        remote.press(.right)
        XCTAssertTrue(look.waitForFocus(), "Down and Right stop: \(app.focusedButton.label)")
        app.press(.up, thenWaitForFocusToMove: 3)
        XCTAssertTrue(address.waitForFocus(), "Up goes back")

        // The keyboard, with nothing typed.
        remote.press(.select)
        XCTAssertTrue(app.keyboards.firstMatch.waitUntilExists(timeout: 10), "the address opens the keyboard")
        shot("Connect, the keyboard")
        app.typeText("\n")
        XCTAssertTrue(problem(app, "Enter the address first."))
        XCTAssertTrue(address.waitForFocus())
    }

    @MainActor
    func testAnAddressThatDoesNotAnswerIsKeptInTheKeyboard() {
        let app = launch(["-fakesFirstLaunch"])
        let address = app.buttons["connect-address"]
        app.connect(to: "tv.example.org")
        XCTAssertTrue(problem(app, "No answer from that address"))
        XCTAssertTrue(problem(app, "Check the spelling with the person who runs the server. It may also be switched off."))
        XCTAssertTrue(address.waitForFocus(), "focus is back on the address: \(app.focusedButton.label)")
        XCTAssertTrue(address.label.contains("tv.example.org"), address.label)
        shot("Connect, no answer")

        // One more letter, on the end of what was typed.
        remote.press(.select)
        XCTAssertTrue(app.keyboards.firstMatch.waitUntilExists(timeout: 10))
        app.typeText("x")
        remote.press(.menu)
        XCTAssertTrue(address.waitForLabel(containing: "tv.example.orgx"), address.label)
        XCTAssertFalse(any(app, "connect-problem").exists, "a changed address has not failed yet")
    }

    @MainActor
    func testAHomeAddressAwayFromHomeSaysSo() {
        let app = launch(["-fakesFirstLaunch"])
        app.connect(to: "192.168.1.99")
        XCTAssertTrue(problem(app, "That address only works at the server’s home"))
        XCTAssertTrue(app.buttons["connect-address"].waitForFocus())
        shot("Connect, a home address away from home")
    }

    @MainActor
    func testConnectingCanBeCancelledAndKeepsTheAddress() {
        let app = launch(["-fakesFirstLaunch", "-fakesSlowConnect"])
        let address = app.buttons["connect-address"], cancel = app.buttons["connect-cancel"]
        app.connect(to: "tv.example.net")
        XCTAssertTrue(cancel.waitUntilExists(timeout: 5))
        XCTAssertTrue(address.label.contains("Connecting…"), address.label)
        XCTAssertFalse(app.buttons["connect-look"].exists)
        shot("Connect, connecting")
        app.press(.down, thenWaitForFocusToMove: 3)
        XCTAssertTrue(cancel.waitForFocus())
        remote.press(.select)
        XCTAssertTrue(app.buttons["connect-look"].waitUntilExists(timeout: 5))
        XCTAssertTrue(address.waitForFocus(), "focus goes back to the address: \(app.focusedButton.label)")
        XCTAssertTrue(address.label.contains("tv.example.net"), address.label)
        XCTAssertFalse(any(app, "connect-problem").exists, "giving up is no failure")

        // Menu gives up too, and stays on the screen.
        remote.press(.select)
        XCTAssertTrue(app.keyboards.firstMatch.waitUntilExists(timeout: 10))
        app.typeText("\n")
        XCTAssertTrue(cancel.waitUntilExists(timeout: 5))
        remote.press(.menu)
        XCTAssertTrue(app.buttons["connect-look"].waitUntilExists(timeout: 5))
        XCTAssertTrue(address.waitForFocus())

        // Left alone, it connects, and the code comes next.
        remote.press(.select)
        XCTAssertTrue(app.keyboards.firstMatch.waitUntilExists(timeout: 10))
        app.typeText("\n")
        XCTAssertTrue(app.buttons["signIn-newCode"].waitUntilExists(timeout: 20))
    }

    // MARK: On this network

    @MainActor
    func testLookOnThisNetworkAndBack() {
        let app = launch(["-fakesFirstLaunch"])
        let look = app.buttons["connect-look"], instead = app.buttons["connect-enter-instead"]
        let living = app.buttons["connect-server-srv-living"], office = app.buttons["connect-server-srv-office"]
        open(look, in: app)
        XCTAssertTrue(app.staticTexts["On this network"].waitUntilExists(timeout: 10))
        XCTAssertTrue(app.staticTexts["Pick your server, then sign in with your phone."].exists)
        XCTAssertTrue(living.waitUntilExists(timeout: 10) && office.exists)
        XCTAssertTrue(living.label.contains("On this network"), living.label)
        XCTAssertFalse(living.label.contains("192.168"), "no address on a row: \(living.label)")
        XCTAssertTrue(app.waitForFocusedButton { _ in true })
        while living.hasFocus == false { app.press(.up, thenWaitForFocusToMove: 3) }
        shot("On this network")
        app.press(.down, thenWaitForFocusToMove: 3)
        XCTAssertTrue(office.waitForFocus())
        app.press(.down, thenWaitForFocusToMove: 3)
        XCTAssertTrue(instead.waitForFocus(), "Enter an address instead is last: \(app.focusedButton.label)")
        remote.press(.down)
        XCTAssertTrue(instead.waitForFocus())

        // Menu goes back to the row it was opened from, where the servers found are now.
        remote.press(.menu)
        XCTAssertTrue(app.staticTexts["Connect to your server"].waitUntilExists(timeout: 10))
        XCTAssertTrue(living.waitForFocus(), "the servers found are in Look on this network's place: \(app.focusedButton.label)")
        XCTAssertFalse(look.exists)
        app.press(.up, thenWaitForFocusToMove: 3)
        XCTAssertTrue(app.buttons["connect-address"].waitForFocus())
        app.press(.down, thenWaitForFocusToMove: 3)
        app.press(.down, thenWaitForFocusToMove: 3)
        XCTAssertTrue(office.waitForFocus())
        remote.press(.select)
        XCTAssertTrue(app.buttons["signIn-newCode"].waitUntilExists(timeout: 15), "sign-in, with the code")
        XCTAssertTrue(app.staticTexts["Office Mac mini"].exists)
    }

    @MainActor
    func testNothingOnThisNetworkSendsYouToTheAddress() {
        let app = launch(["-fakesFirstLaunch", "-fakesNoServersFound"])
        let instead = app.buttons["connect-enter-instead"], again = app.buttons["connect-look-again"]
        open(app.buttons["connect-look"], in: app)
        XCTAssertTrue(instead.waitForFocus(timeout: 10))
        shot("On this network, looking")
        XCTAssertTrue(again.waitUntilExists(timeout: 20))
        XCTAssertTrue(app.staticTexts["No servers on this Wi-Fi. That’s normal if the server is in someone else’s home. Enter the address they gave you."].exists)
        XCTAssertTrue(instead.waitForFocus(), "it didn't move focus: \(app.focusedButton.label)")
        shot("On this network, none")
        app.press(.up, thenWaitForFocusToMove: 3)
        XCTAssertTrue(again.waitForFocus())
        remote.press(.select)
        XCTAssertTrue(again.waitUntilGone(timeout: 5), "it looks again")
        XCTAssertTrue(instead.waitForFocus(), "with focus on the only row: \(app.focusedButton.label)")

        // Menu goes back to Look on this network.
        remote.press(.menu)
        XCTAssertTrue(app.buttons["connect-look"].waitForFocus(timeout: 10), app.focusedButton.label)
        remote.press(.select)
        XCTAssertTrue(instead.waitForFocus(timeout: 10))
        remote.press(.select)
        XCTAssertTrue(app.keyboards.firstMatch.waitUntilExists(timeout: 10), "Enter an address instead opens the keyboard")
        remote.press(.menu)
        XCTAssertTrue(app.buttons["connect-address"].waitForFocus(timeout: 10), "over the address: \(app.focusedButton.label)")
    }

    /// Once someone has looked here, servers show as the screen opens, and focus stays where it was.
    @MainActor
    func testAnAppleTVThatHasLookedBeforeShowsItsServersByThemselves() {
        let app = launch(["-fakesFirstLaunch", "-fakesLookedBefore"])
        let address = app.buttons["connect-address"]
        XCTAssertTrue(app.buttons["connect-server-srv-living"].waitUntilExists(timeout: 15))
        XCTAssertTrue(address.waitForFocus(), "still on the address: \(app.focusedButton.label)")
        XCTAssertFalse(app.buttons["connect-look"].exists)
        shot("Connect, servers by themselves")
    }

    @MainActor
    func testLocalNetworkRefusedSaysWhereToAllowIt() {
        let app = launch(["-fakesFirstLaunch", "-localNetworkDenied"])
        open(app.buttons["connect-look"], in: app)
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Local network is off for WatchMyMedia")).firstMatch.waitUntilExists(timeout: 10))
        XCTAssertTrue(app.buttons["connect-enter-instead"].waitForFocus())
        shot("On this network, local network off")
    }

    // MARK: Used before

    @MainActor
    func testServersUsedBeforeAreUnderTheRows() {
        let app = launch(["-fakesNoServer"])
        XCTAssertTrue(app.buttons["connect-address"].waitForFocus(timeout: 15))
        XCTAssertTrue(app.staticTexts["USED BEFORE"].exists)
        let old = app.buttons["connect-server-srv-nas"]
        for _ in 0..<6 where !old.hasFocus { app.press(.down, thenWaitForFocusToMove: 3) }
        XCTAssertTrue(old.waitForFocus(), "Down goes through them: \(app.focusedButton.label)")
        XCTAssertTrue(old.label.contains("Too old for this app"), old.label)
        remote.press(.select)
        XCTAssertTrue(problem(app, "That server is too old for this app"))
        XCTAssertTrue(old.waitForFocus(), "it keeps focus: \(app.focusedButton.label)")
        XCTAssertTrue(eventually(timeout: 5) { any(app, "connect-problem").frame.maxY <= app.frame.maxY - 60 }, "all of it is on the screen")
        shot("Connect, too old")
    }

    // MARK: Helpers

    @MainActor
    private func launch(_ arguments: [String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = arguments
        app.launch()
        return app
    }

    /// Down to Look on this network, and into it.
    @MainActor
    private func open(_ look: XCUIElement, in app: XCUIApplication) {
        XCTAssertTrue(app.buttons["connect-address"].waitForFocus(timeout: 15))
        app.press(.down, thenWaitForFocusToMove: 3)
        XCTAssertTrue(look.waitForFocus(), app.focusedButton.label)
        remote.press(.select)
    }

    @MainActor
    private func any(_ app: XCUIApplication, _ identifier: String) -> XCUIElement {
        app.descendants(matching: .any)[identifier]
    }

    @MainActor
    private func problem(_ app: XCUIApplication, _ words: String) -> Bool {
        any(app, "connect-problem").waitForLabel(containing: words)
    }

    @MainActor
    private func shot(_ name: String) {
        // A row takes a moment to light up once it has focus.
        Thread.sleep(forTimeInterval: 0.7)
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
