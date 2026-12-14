import Foundation
import Testing
@testable import WMMPlayback
import WMMModel
#if os(tvOS)
import AVKit
#endif

/// The file's chapters handed to the system player, which lists them in
/// tvOS's Chapters tab.
@MainActor
@Suite struct ChapterMarkerTests {
    let chapters = [
        Chapter(startMs: 0, name: "Cold open"),
        Chapter(startMs: 250_000, name: "Low tide"),
        Chapter(startMs: 760_000),
        Chapter(startMs: 3_725_000, name: "End credits"),
    ]

    @Test func eachRunsToTheNextAndTheLastToTheEnd() {
        let markers = chapterMarkers(chapters, durationMs: 3_800_000, clock: .zero)
        #expect(markers == [
            ChapterMarker(title: "Cold open", startMs: 0, durationMs: 250_000),
            ChapterMarker(title: "Low tide", startMs: 250_000, durationMs: 510_000),
            ChapterMarker(title: "12:40", startMs: 760_000, durationMs: 2_965_000),
            ChapterMarker(title: "End credits", startMs: 3_725_000, durationMs: 75_000),
        ])
    }

    @Test func anUnnamedChapterIsListedByWhereItStartsInTheFile() {
        let unnamed = [Chapter(startMs: 0), Chapter(startMs: 754_000, name: ""), Chapter(startMs: 3_725_000)]
        #expect(chapterMarkers(unnamed, durationMs: 3_800_000, clock: .zero).map(\.title) == ["0:00", "12:34", "1:02:05"])
    }

    @Test func noChaptersAreNoMarkers() {
        #expect(chapterMarkers([], durationMs: 3_800_000, clock: .zero).isEmpty)
    }

    @Test func anEventSessionCountsFromItsStartAndLeavesOutWhatEndedBefore() {
        // The session starts 5 min in: Cold open is over, Low tide is under way.
        let clock = StreamClock(offsetMs: 300_000, event: true)
        let markers = chapterMarkers(chapters, durationMs: 3_800_000, clock: clock)
        #expect(markers == [
            ChapterMarker(title: "Low tide", startMs: 0, durationMs: 460_000),
            ChapterMarker(title: "12:40", startMs: 460_000, durationMs: 2_965_000),
            ChapterMarker(title: "End credits", startMs: 3_425_000, durationMs: 75_000),
        ])
        // Starting where a chapter starts keeps that chapter.
        #expect(chapterMarkers(chapters, durationMs: 3_800_000, clock: StreamClock(offsetMs: 250_000, event: true)).first?.title == "Low tide")
    }

    @Test func thePlayerIsHandedTheDecisionsChapters() async throws {
        let h = Harness()
        await h.start(decision(durationMs: 3_800_000, chapters: chapters))
        let source = try #require(h.player.loads.last)
        #expect(source.chapters.map(\.title) == ["Cold open", "Low tide", "12:40", "End credits"])
        #expect(source.chapters.last?.durationMs == 75_000)
    }

    @Test func aFileWithoutChaptersHandsNone() async throws {
        let h = Harness()
        await h.start(decision())
        #expect(try #require(h.player.loads.last).chapters.isEmpty)
    }

    @Test func anEventSessionsChaptersAreOnItsClock() async throws {
        let h = Harness()
        await h.start(PlayRequest(fileID: 1, startMs: 300_000, title: "Harbor Lights"),
                      decision(vod: false, startMs: 300_000, durationMs: 3_800_000, chapters: chapters))
        let source = try #require(h.player.loads.last)
        #expect(source.chapters.first == ChapterMarker(title: "Low tide", startMs: 0, durationMs: 460_000))
    }

    #if os(tvOS)
    @Test func tvOSListsThemAsTheUntitledFirstGroup() throws {
        let markers = chapterMarkers(chapters, durationMs: 3_800_000, clock: .zero)
        let groups = PlayerMetadata.chapterGroups(markers)
        let group = try #require(groups.first)
        #expect(groups.count == 1)
        #expect(group.title == nil, "AVKit takes the untitled first group as the chapters")
        let timed = try #require(group.timedNavigationMarkers)
        #expect(timed.map { $0.items.first?.stringValue } == ["Cold open", "Low tide", "12:40", "End credits"])
        #expect(timed.map { $0.items.first?.identifier } == Array(repeating: .commonIdentifierTitle, count: 4))
        #expect(timed[1].timeRange.start.seconds == 250)
        #expect(timed[1].timeRange.duration.seconds == 510)
        #expect(PlayerMetadata.chapterGroups([]).isEmpty, "no chapters, no tab")
    }

    @Test func tvOSPutsThemOnTheItem() {
        let core = PlayerCore()
        let url = URL(string: "http://srv/api/files/1/stream")!
        let markers = chapterMarkers(chapters, durationMs: 3_800_000, clock: .zero)
        #expect(core.makeItem(url: url, metadata: [], chapters: markers).navigationMarkerGroups.first?.timedNavigationMarkers?.count == 4)
        #expect(core.makeItem(url: url, metadata: []).navigationMarkerGroups.isEmpty)
    }
    #endif
}
