import CoreGraphics
import Testing
@testable import WMMUI

/// A slideout's text in its scrolling body: which edges fade, and what a
/// remote's Up and Down do.
@Suite struct ReadingScrollTests {
    /// 1,000 points of text in a body 400 tall.
    private func long(at offset: CGFloat) -> ReadingScroll { ReadingScroll(offset: offset, visible: 400, content: 1000) }

    @Test func textThatFitsNeitherFadesNorScrolls() {
        for content: CGFloat in [0, 120, 399, 400, 401] {
            let fits = ReadingScroll(offset: 0, visible: 400, content: content)
            #expect(!fits.overflows, "\(content)")
            #expect(!fits.moreAbove && !fits.moreBelow)
            #expect(fits.press(.down) == .leave)
            #expect(fits.press(.up) == .leave)
        }
    }

    @Test func aBodyNotYetLaidOutDoesntOverflow() {
        #expect(!ReadingScroll(offset: 0, visible: 0, content: 800).overflows)
    }

    @Test func theBottomFadesAtTheTopAndTheTopAtTheEnd() {
        #expect(long(at: 0).moreBelow && !long(at: 0).moreAbove)
        #expect(long(at: 300).moreBelow && long(at: 300).moreAbove)
        #expect(!long(at: 600).moreBelow && long(at: 600).moreAbove)
    }

    @Test func aPointShortOfAnEdgeCountsAsThere() {
        #expect(!long(at: 0.6).moreAbove)
        #expect(!long(at: 599.4).moreBelow)
    }

    @Test func aBounceOrTextThatShrankCountsAsTheNearestEnd() {
        #expect(!long(at: -30).moreAbove && long(at: -30).moreBelow)
        #expect(long(at: 640).moreAbove && !long(at: 640).moreBelow)
        #expect(long(at: 640).press(.up) == .scroll(to: 360))
    }

    @Test func downMovesTheTextBySixTenthsOfWhatShows() {
        #expect(long(at: 0).press(.down) == .scroll(to: 240))
        #expect(long(at: 240).press(.down) == .scroll(to: 480))
    }

    @Test func downStopsAtTheEndThenLeaves() {
        #expect(long(at: 480).press(.down) == .scroll(to: 600))
        #expect(long(at: 600).press(.down) == .leave)
    }

    @Test func upMovesBackAndStopsAtTheTopThenLeaves() {
        #expect(long(at: 600).press(.up) == .scroll(to: 360))
        #expect(long(at: 100).press(.up) == .scroll(to: 0))
        #expect(long(at: 0).press(.up) == .leave)
    }

    @Test func pressesFromTheTopReachTheEndInAFewSteps() {
        var scroll = long(at: 0)
        var presses = 0
        while case .scroll(let to) = scroll.press(.down) {
            scroll.offset = to
            presses += 1
        }
        #expect(presses == 3)
        #expect(scroll.offset == 600)
    }

    @Test func thePlatformsFadeLengths() {
        #if os(tvOS)
        #expect(ReadingScroll.fadeLength == 48)
        #else
        #expect(ReadingScroll.fadeLength == 24)
        #endif
    }
}
