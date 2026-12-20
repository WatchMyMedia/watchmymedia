import XCTest

extension XCUIApplication {
    /// Launches the app with at least `room` seconds left in the half hour.
    ///
    /// The fakes' Live TV guide (`-fakesLiveGuide`) puts its evening's 8:00
    /// PM half hour, Quiz Parlor on 2.1 and the rest, in the half hour the app
    /// is launched in (`FakeLiveGuide`'s anchor, fixed at launch), while the
    /// guide's grid starts at the half hour now is in when its screen is
    /// made, and what is on now moves on with the clock. Launched at
    /// 07:29:58 UTC on CI's runner (2026-12-19), the app put Quiz Parlor at
    /// 07:00–07:30 and its guide opened at 07:30, without it, and
    /// `PlayPauseCardTests` looked for the cell for 27 s. So with less room
    /// left than a test of the guide needs, this waits for the next half
    /// hour to begin: 120 s is four times the longest such test on CI.
    @MainActor
    func launchInOneHalfHour(room: TimeInterval = 120) {
        let c = Calendar.current.dateComponents([.minute, .second, .nanosecond], from: Date())
        let into = Double((c.minute ?? 0) % 30 * 60 + (c.second ?? 0)) + Double(c.nanosecond ?? 0) / 1e9
        let left = 1800 - into
        if left < room { Thread.sleep(forTimeInterval: left + 1) }
        launch()
    }
}
