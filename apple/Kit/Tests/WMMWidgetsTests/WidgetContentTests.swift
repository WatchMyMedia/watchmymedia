import Foundation
import Testing
@testable import WMMWidgets

/// What the widgets and the Resume control show in each state, and where a tap goes.
@Suite struct WidgetContentTests {
    private let home = URL(string: "watchmymedia://home?source=widget&server=srv-a")!

    private func item(_ title: String, file: Int, downloaded: Bool = false) -> WidgetItem {
        WidgetItem(id: "continue-\(file)", title: title, line: "S03 E07 · 29 min left", shortLine: "S03 E07 · 29 min", left: "29 min left",
                   inline: "29 min", circleTop: "29m", circleBottom: "left", spoken: "Resume \(title), season 3 episode 7, 29 minutes left",
                   progress: 0.44, downloaded: downloaded, play: URL(string: "watchmymedia://play/\(file)?source=widget&server=srv-a")!)
    }

    private func snapshot(_ items: [WidgetItem], answering: Bool = true) -> WidgetSnapshot {
        WidgetSnapshot(writtenAt: Date(), owner: "o", serverName: "Cabin server", answering: answering, items: items, home: home)
    }

    @Test func titlesPlayFromATap() {
        let content = WidgetContent(snapshot([item("Harbor Lights", file: 1), item("The Quiet Coast", file: 2)]))
        #expect(content.state == .titles)
        let first = content.first!
        #expect(content.link(first) == first.play)
        #expect(content.widgetLink == first.play)
        #expect(content.controlLink == first.play)
        #expect(content.homeLink == home)
        #expect(!content.dimmed(first))
        #expect(!content.showsDownloadMark(first))
        #expect(content.line(first) == "S03 E07 · 29 min left")
        #expect(content.label(first) == "Resume Harbor Lights, season 3 episode 7, 29 minutes left")
        #expect(content.lockTitle == "Harbor Lights")
        #expect(content.lockLine == "S03 E07 · 29 min left")
        #expect(content.inline == "Harbor Lights 29 min")
        #expect([content.controlTitle, content.controlLine] == ["Harbor Lights", "29 min left"])
        #expect(content.controlHasTitle && !content.controlWarns)
    }

    @Test func nothingToContinueOpensHome() {
        let content = WidgetContent(snapshot([]))
        #expect(content.state == .nothing)
        #expect(!content.hasTitles)
        #expect(content.widgetLink == home)
        #expect(content.controlLink == home)
        #expect(content.emptyTitle == "Nothing to continue")
        #expect(content.emptyLine == "What you start shows here.")
        #expect(content.emptyLong == "What you start in WatchMyMedia shows here, ready to resume.")
        #expect(content.standByEmptyLine == "What you start in WatchMyMedia shows here.")
        #expect([content.lockTitle, content.lockLine] == ["WatchMyMedia", "Nothing to continue"])
        #expect(content.inline == "Nothing to continue")
        #expect([content.controlTitle, content.controlLine] == ["WatchMyMedia", "Nothing yet"])
        #expect(content.widgetLabel == "Open WatchMyMedia: nothing to continue")
        #expect(!content.controlHasTitle)
    }

    @Test func noSnapshotIsSignedOutAndOpensTheSignIn() {
        let content = WidgetContent(nil)
        #expect(content.state == .signedOut)
        #expect(content.widgetLink == URL(string: "watchmymedia://home")!, "published for no server: the app opens as it is")
        #expect(content.controlLink == content.widgetLink)
        #expect(content.emptyTitle == "Sign in to WatchMyMedia")
        #expect(content.emptyLine == "What you’re watching shows here.")
        #expect(content.emptyLong == "What you’re watching shows here once you’ve signed in.")
        #expect(content.standByEmptyLine == "What you’re watching shows here once you’ve signed in.")
        #expect([content.lockTitle, content.lockLine] == ["WatchMyMedia", "Sign in to see it here"])
        #expect(content.inline == "Sign in")
        #expect([content.controlTitle, content.controlLine] == ["WatchMyMedia", "Sign in"])
        #expect(content.widgetLabel == "Open WatchMyMedia to sign in")
    }

    @Test func aServerNotAnsweringDimsTheListAndDownloadsStillPlay() {
        let content = WidgetContent(snapshot([item("Harbor Lights", file: 1), item("The Quiet Coast", file: 2, downloaded: true)], answering: false))
        #expect(content.state == .offline)
        let (first, downloaded) = (content.items[0], content.items[1])

        #expect(content.dimmed(first))
        #expect(content.link(first) == home, "Home asks the server again, and offers Downloads if it still doesn't answer")
        #expect(content.line(first) == "Server isn’t answering")
        #expect(content.standByLine(first) == "Cabin server isn’t answering")
        #expect(content.notAnswering == "Cabin server isn’t answering")
        #expect(content.notAnsweringHeadings == ["Cabin server isn’t answering", "Server isn’t answering"])
        #expect(content.label(first) == "Harbor Lights: your server isn’t answering")
        #expect(content.lockLine == "Server isn’t answering")
        #expect([content.controlTitle, content.controlLine] == ["Harbor Lights", "Not answering"])
        #expect(content.controlWarns && content.controlHasTitle)
        #expect(content.controlLink == home)

        #expect(!content.dimmed(downloaded))
        #expect(content.showsDownloadMark(downloaded))
        #expect(content.link(downloaded) == downloaded.play, "a download plays from the device")
        #expect(content.line(downloaded) == "S03 E07 · 29 min left")
    }

    @Test func aDownloadedFirstTitleStillResumesFromTheControl() {
        let content = WidgetContent(snapshot([item("Harbor Lights", file: 1, downloaded: true)], answering: false))
        #expect(content.controlLink == content.first?.play)
        #expect(content.controlLine == "29 min left")
        #expect(!content.controlWarns)
    }

    @Test func aServerNotAnsweringWithNothingToContinueIsNothing() {
        #expect(WidgetContent(snapshot([], answering: false)).state == .nothing)
    }
}
