import Testing
import WMMFakes
import WMMModel

/// The fake player's chapters, which come only when a launch argument asks.
@Suite struct FakeChaptersTests {
    let duration = 52 * 60_000 + 10_000

    @Test func theFakesHaveNoChaptersUnlessAsked() {
        #expect(FakeChapters.chapters(durationMs: duration, arguments: ["-fakes"]).isEmpty)
    }

    @Test func askedTheyAreNamedOrMarksAloneOrOneTooLong() {
        let named = FakeChapters.chapters(durationMs: duration, arguments: ["-fakes", "-fakesChapters"])
        #expect(named.count == 7)
        #expect(named.first == Chapter(startMs: 0, name: "Cold open"))
        #expect(named.allSatisfy { $0.name != nil })
        #expect(FakeChapters.chapters(durationMs: duration, arguments: ["-fakesChapters", "unnamed"]).allSatisfy { $0.name == nil })
        let long = FakeChapters.chapters(durationMs: duration, arguments: ["-fakesChapters", "long"])
        #expect(long.compactMap(\.name).contains { $0.count > 40 })
    }

    @Test func aShorterFileKeepsOnlyTheChaptersInsideIt() {
        #expect(FakeChapters.chapters(durationMs: 800_000, arguments: ["-fakesChapters"]).map(\.startMs) == [0, 250_000, 760_000])
    }
}
