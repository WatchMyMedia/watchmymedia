import SwiftUI
import Testing
@testable import WMMUI

/// How the Apple TV app's pieces over a playing picture come and go, and the
/// shade its bare words stand on.
@Suite struct PlayerPieceTests {
    @Test(arguments: PlayerPiece.allCases)
    func comesAndGoesQuicklyAndNeverLeavesSlower(_ piece: PlayerPiece) {
        #expect((0.15...0.25).contains(piece.arrival))
        #expect((0.15...0.25).contains(piece.departure))
        #expect(piece.departure <= piece.arrival)
    }

    @Test(arguments: PlayerPiece.allCases)
    func slidesInFromAShortWayOff(_ piece: PlayerPiece) {
        let from = piece.offset(leaving: false, reduceMotion: false)
        #expect((24...64).contains(abs(from.width) + abs(from.height)))
        #expect(from.width == 0 || from.height == 0, "along one way, not aslant")
    }

    @Test func leavesTheWayItCame() {
        for piece in [PlayerPiece.questions, .answer, .upNext] {
            #expect(piece.offset(leaving: true, reduceMotion: false) == piece.offset(leaving: false, reduceMotion: false))
        }
        #expect(PlayerPiece.questions.offset(leaving: false, reduceMotion: false).height < 0, "down from the top")
        #expect(PlayerPiece.answer.offset(leaving: false, reduceMotion: false).width > 0, "in from the right")
        #expect(PlayerPiece.upNext.offset(leaving: false, reduceMotion: false).width > 0, "in from the right")
    }

    @Test func aPromptRisesInAndOnlyFadesOut() {
        #expect(PlayerPiece.prompt.offset(leaving: false, reduceMotion: false).height > 0)
        #expect(PlayerPiece.prompt.offset(leaving: true, reduceMotion: false) == .zero)
    }

    @Test(arguments: PlayerPiece.allCases)
    func nothingSlidesWithReduceMotion(_ piece: PlayerPiece) {
        #expect(piece.offset(leaving: false, reduceMotion: true) == .zero)
        #expect(piece.offset(leaving: true, reduceMotion: true) == .zero)
    }

    // MARK: The shade

    /// The shade behind the player's questions: a row ending at 232 pt.
    private let shade = PlayerTopShade(foot: 232, height: 460)

    /// The shade's black at `y` points from the top.
    private func opacity(at y: CGFloat) -> Double {
        let at = y / shade.height
        guard let next = shade.stops.firstIndex(where: { $0.location >= at }), next > 0 else { return shade.stops[0].opacity }
        let (a, b) = (shade.stops[next - 1], shade.stops[next])
        return a.opacity + (b.opacity - a.opacity) * Double((at - a.location) / (b.location - a.location))
    }

    /// WCAG contrast of `color` on a white picture under black at `shade`.
    private func contrast(_ color: Color, under shade: Double) -> Double {
        func linear(_ encoded: Double) -> Double { encoded <= 0.04045 ? encoded / 12.92 : pow((encoded + 0.055) / 1.055, 2.4) }
        let words = color.resolve(in: EnvironmentValues())
        let light = 0.2126 * Double(words.linearRed) + 0.7152 * Double(words.linearGreen) + 0.0722 * Double(words.linearBlue)
        return (light + 0.05) / (linear(1 - shade) + 0.05)
    }

    @Test func wordsReadOverAWhitePictureDownToTheirFoot() {
        for y in stride(from: 0, through: shade.foot, by: 4) {
            #expect(contrast(Palette.text, under: opacity(at: y)) >= 4.5, "names, \(y) pt down")
            #expect(contrast(Palette.textSecondary, under: opacity(at: y)) >= 4.5, "quieter words, \(y) pt down")
        }
    }

    @Test func theShadeFadesOutBelowTheWords() {
        let below = stride(from: shade.foot, through: shade.height, by: 4).map(opacity)
        #expect(zip(below, below.dropFirst()).allSatisfy { $0 >= $1 }, "never darker further down")
        #expect(shade.stops.last?.opacity == 0)
        #expect(shade.stops.last?.location == 1)
    }
}
