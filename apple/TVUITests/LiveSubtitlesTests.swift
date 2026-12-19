import XCTest

/// Live TV's Subtitles tab and the banner's line after a change of channel,
/// on the fakes: 4.1 sends captions, 7.1 none but speaks English, 14.1 none
/// and speaks Spanish. `-livePanel subtitles` draws the tab's content as
/// AVKit would host it, since the fake player has no AVPlayerItem.
final class LiveSubtitlesTests: XCTestCase {
    @MainActor private var remote: XCUIRemote { XCUIRemote.shared }

    override func setUp() async throws { continueAfterFailure = false }

    @MainActor
    private func play(_ number: String, _ arguments: [String] = []) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-fakes", "-fakesLiveGuide", "-open", "watchmymedia://live-tv/ch-\(number)"] + arguments
        app.launchInOneHalfHour()
        return app
    }

    private let selected = NSPredicate(format: "isSelected == true")

    @MainActor
    private func snap(_ name: String) {
        let shot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        shot.name = name
        shot.lifetime = .keepAlways
        add(shot)
    }

    @MainActor
    func testTheTabOpensOnCaptionsAndOneClickTurnsThemOnAtTheSizeChosen() {
        // `-fakesDialogue`: a server that keeps the person's Subtitle size (API level 35).
        let app = play("4.1", ["-livePanel", "subtitles", "-fakesDialogue"])
        XCTAssertTrue(app.staticTexts["live-panel-subtitles"].waitUntilExists(timeout: 15))
        let off = app.buttons["live-subtitles-off"]
        let captions = app.buttons["live-subtitles-cc1"]
        XCTAssertTrue(off.isSelected, "subtitles start off")
        XCTAssertTrue(app.buttons["live-subtitles-generated"].exists)
        XCTAssertTrue(captions.waitForFocus(), "with Off ticked the tab opens on the row after it")
        XCTAssertTrue(app.staticTexts["live-subtitles-why"].waitForLabel(containing: "Kept when you change channel."))
        XCTAssertFalse(app.buttons["live-subtitle-size-normal"].exists, "no size while nothing shows")
        snap("tv-live-subtitles-tab")

        remote.press(.select)
        XCTAssertTrue(captions.wait(until: selected, timeout: 5))
        XCTAssertTrue(captions.hasFocus, "focus stays on the row picked")
        let lines = app.descendants(matching: .any)["live-subtitle-lines"]
        XCTAssertTrue(lines.waitForLabel(containing: "Captions: [KETTLE WHISTLES]"))
        let normal = app.buttons["live-subtitle-size-normal"]
        XCTAssertTrue(normal.waitUntilExists(timeout: 5))
        XCTAssertTrue(normal.isSelected)

        // Right to the sizes, then along to Larger.
        let larger = app.buttons["live-subtitle-size-larger"]
        for _ in 0..<4 where !larger.hasFocus { app.press(.right) }
        XCTAssertTrue(larger.waitForFocus())
        remote.press(.select)
        XCTAssertTrue(larger.wait(until: selected, timeout: 5))
        XCTAssertFalse(normal.isSelected)
        snap("tv-live-subtitles-chosen")

        // Off again: Left along the sizes to the list, then up to Off. The lines go and so do the sizes.
        for _ in 0..<5 where !captions.hasFocus && !off.hasFocus { app.press(.left) }
        for _ in 0..<3 where !off.hasFocus { app.press(.up) }
        XCTAssertTrue(off.waitForFocus())
        remote.press(.select)
        XCTAssertTrue(lines.waitUntilGone(timeout: 5))
        XCTAssertTrue(larger.waitUntilGone(timeout: 5))
    }

    @MainActor
    func testAChannelWithNothingListsOffAloneAndSaysWhy() {
        let app = play("14.1", ["-livePanel", "subtitles", "-liveSubtitlesOn"])
        XCTAssertTrue(app.staticTexts["live-panel-subtitles"].waitUntilExists(timeout: 15))
        let off = app.buttons["live-subtitles-off"]
        XCTAssertTrue(off.waitForFocus())
        XCTAssertFalse(app.buttons["live-subtitles-cc1"].exists)
        XCTAssertFalse(app.buttons["live-subtitles-generated"].exists)
        XCTAssertTrue(app.staticTexts["live-subtitles-why"].waitForLabel(
            containing: "No captions came with 14.1. Subtitles written from the speech are in English only."))
        snap("tv-live-subtitles-none")
    }

    @MainActor
    func testAChangeOfChannelSaysInTheBannerWhatShowsNow() {
        // On at the start on 4.1 (its captions), then to 7.1 after ten seconds, which has none.
        let app = play("4.1", ["-liveSubtitlesOn", "-liveChangeTo", "7.1"])
        let lines = app.descendants(matching: .any)["live-subtitle-lines"]
        XCTAssertTrue(lines.waitForLabel(containing: "Captions: [KETTLE WHISTLES]", timeout: 15))
        let note = app.descendants(matching: .any)["live-subtitle-note"]
        XCTAssertTrue(note.waitForLabel(containing: "Subtitles: English (Generated) · 7.1 sends no captions", timeout: 25))
        snap("tv-live-subtitles-change")
        XCTAssertTrue(lines.waitForLabel(containing: "Subtitles written from the speech:"))
        // Nobody is asked: nothing takes focus from the picture.
        XCTAssertFalse(app.buttons["live-subtitles-off"].exists)
    }
}
