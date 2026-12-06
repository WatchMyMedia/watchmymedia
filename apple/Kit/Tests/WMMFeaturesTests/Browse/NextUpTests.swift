import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// A show's next episode in Continue watching: each place that shows it
/// (the card, Apple TV's words and large card, the iPad's row panel, More
/// to watch, the Top Shelf) words it from the same lines on the item, says
/// Play rather than Resume, and draws no bar.
@MainActor
@Suite struct NextUpTests {
    private static let zone = TimeZone(identifier: "America/New_York")!
    private static func calendar() -> Calendar { var c = Calendar(identifier: .gregorian); c.timeZone = zone; return c }
    private let us = LiveClock(locale: Locale(identifier: "en_US"), calendar: calendar())
    private func plain(_ s: String?) -> String? { s?.replacingOccurrences(of: "\u{202F}", with: " ") }

    /// 2026-10-30 at 9:18 PM in New York.
    private var evening: Date { Self.calendar().date(from: DateComponents(year: 2026, month: 10, day: 30, hour: 21, minute: 18))! }

    static func next(isNew: Bool = false, durationMs: Int = 51 * 60_000) -> ContinueItem {
        ContinueItem(kind: .episode, title: "The Quiet Meridian", subtitle: "S02 E05 · Low Water", backdropPath: "/meridian.jpg", stillPath: "/meridian-s2e5.jpg",
                     fileID: 9005, showID: 101, episodeID: 101025, season: 2, episode: 5, positionMs: 0, durationMs: durationMs, tmdbID: 7101,
                     next: true, isNew: isNew)
    }

    private let resume = FakeData.continueWatching[0]

    // MARK: The card

    @Test func theCardSaysNextOrNewItsCodeAndItsLength() {
        #expect(Self.next().remainingLine == "Next · S02 E05 · 51 min")
        #expect(Self.next(isNew: true).remainingLine == "New · S02 E05 · 51 min")
        #expect(Self.next(durationMs: 0).remainingLine == "Next · S02 E05", "no length when the server has none")
        #expect(resume.remainingLine == "S02 E04 · 23 min left", "a resume card is as it was")
    }

    @Test func itPlaysFromTheStartWithNoBar() {
        let next = Self.next()
        #expect(next.playLabel == "Play")
        #expect(resume.playLabel == "Resume")
        #expect(next.playHint == playsFromStartHint)
        #expect(resume.playHint == resumesPlayingHint)
        #expect(next.shownProgress == nil)
        #expect(resume.shownProgress == resume.progress)
        #expect(next.playRequest.startMs == 0)
        #expect(resume.playRequest.startMs == nil)
        #expect(CardPlayPause.card(next) == .play(next.playRequest))
    }

    @Test func removingItSaysWhatBringsItBack() {
        #expect(Self.next().removedNote == "Removed from Continue watching. Playing an episode brings it back.")
        #expect(resume.removedNote == continueRemovedNote)
    }

    // MARK: Apple TV

    @Test func theWordsAboveTheRowLeadWithNextEpisodeAndSayWhenItWouldEnd() throws {
        let row = ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [Self.next(), resume])
        let words = try #require(TVFocusWords.words(for: row, card: nil, now: evening, clock: us))
        #expect(words.title == "The Quiet Meridian")
        #expect(words.subtitle == "S02 E05 · Low Water")
        #expect(words.lead == "Next episode")
        #expect(words.facts.map(plain) == ["51 min", "Ends at 10:09 PM"])
        let new = try #require(TVFocusWords.words(for: ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [Self.next(isNew: true)]),
                                                  card: nil, now: evening, clock: us))
        #expect(new.lead == "New episode")
    }

    @Test func theLargeCardLeadsWithItHasNoBarAndPlaysFromTheStart() {
        let next = Self.next()
        let lead = HomeLead.resume(next)
        #expect(lead.progress == nil)
        #expect(lead.picturePath == next.stillPath)
        let words = TVFocusWords(lead: lead, now: evening, clock: us)
        #expect(words.lead == "Next episode")
        #expect(words.facts.map(plain) == ["51 min", "Ends at 10:09 PM"])
        #expect(HomeLead.resume(resume).progress == resume.progress)
    }

    @Test func aNextEpisodeFirstInTheRowLeadsHome() {
        var home = FakeData.home(now: testToday)
        home.continueWatching = [Self.next()] + home.continueWatching
        let (lead, _) = HomeLead.split(home.fixedRows, hero: home.hero)
        #expect(lead == .resume(Self.next()))
    }

    // MARK: iPad

    @Test func theRowPanelSaysNextAndOffersPlay() throws {
        let row = ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [Self.next(), resume])
        let panel = try #require(RowPanel.panel(for: row, card: Self.next().cardKey))
        #expect(panel.kicker == "Continue watching · Next · 51 min")
        #expect(panel.opens == "plays from the start")
        #expect(panel.buttons.map(\.label) == ["Play", "Go to show"])
        let new = try #require(RowPanel.panel(for: ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [Self.next(isNew: true)]), card: nil))
        #expect(new.kicker == "Continue watching · New · 51 min")
    }

    // MARK: More to watch

    @Test func moreToWatchSaysItAsTheCardDoes() {
        let row = ScreenRow(id: "continue", style: .continue, title: continueWatchingTitle, continueItems: [Self.next()])
        let card = MoreToWatchCard(row: row, label: continueWatchingTitle, title: .continuing(Self.next()))
        #expect(card.line(now: evening, clock: us) == "Next · S02 E05 · 51 min", "no ends, as on the card")
    }

    // MARK: Top Shelf

    @Test func theTopShelfSaysNextWithNoProgress() throws {
        var home = FakeData.home(now: testToday)
        home.continueWatching = [Self.next(), resume]
        let plan = TopShelfPlan(home, serverID: "srv-a")
        let cards = try #require(plan.sections.first { $0.kind == .continueWatching }).cards
        #expect(cards.map(\.item.title) == ["The Quiet Meridian · Next · S2, E5", "The Quiet Meridian · S2, E4"])
        #expect(cards[0].item.progress == nil)
        #expect(cards[1].item.progress != nil)
        var new = home
        new.continueWatching = [Self.next(isNew: true)]
        #expect(TopShelfPlan(new, serverID: "srv-a").sections.first?.cards.first?.item.title == "The Quiet Meridian · New · S2, E5")
    }
}
