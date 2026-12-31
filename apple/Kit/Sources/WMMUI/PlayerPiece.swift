import SwiftUI

/// A piece the Apple TV app draws over a playing picture, and how it comes
/// and goes: a fade with a short slide from the side it belongs to, which
/// also says which way it went. The numbers follow what a TV needs:
///
/// - quick (150 to 250 ms), and never slower to leave than to arrive, since
///   the next press may already be on its way;
/// - short (24 to 64 points): a big picture moving across a big screen is
///   uncomfortable to watch and dear to draw;
/// - with Reduce Motion nothing slides, and the fade stays.
public enum PlayerPiece: CaseIterable, Sendable {
    /// The questions about the moment, along the top.
    case questions
    /// The answer to one, down the right.
    case answer
    /// Up next, in the corner at the credits.
    case upNext
    /// What stops the play and asks: Still watching, a play an admin
    /// stopped, one that can't play, a channel that can't.
    case prompt

    /// How far from its place the piece is before it arrives, or once it
    /// has left. A prompt rises into place and then only fades, so its
    /// answer isn't followed by the question sinking.
    public func offset(leaving: Bool, reduceMotion: Bool) -> CGSize {
        if reduceMotion { return .zero }
        return switch self {
        case .questions: CGSize(width: 0, height: -24)
        case .answer, .upNext: CGSize(width: 64, height: 0)
        case .prompt: CGSize(width: 0, height: leaving ? 0 : 24)
        }
    }

    /// Seconds to arrive.
    public var arrival: TimeInterval {
        switch self {
        case .questions, .prompt: 0.2
        case .answer: 0.22
        case .upNext: 0.25
        }
    }

    /// Seconds to leave.
    public var departure: TimeInterval {
        switch self {
        case .questions, .prompt: 0.15
        case .answer, .upNext: 0.18
        }
    }
}

/// The black behind words drawn straight on the picture along its top, with
/// no box of their own: all their contrast comes from it. It holds one depth
/// down to the foot of the words, then fades out below them.
public struct PlayerTopShade: Sendable {
    /// Over a white picture this leaves names (`Palette.text`) at 6:1 and
    /// quieter words (`Palette.textSecondary`) at 4.5:1.
    static let held = 0.65
    /// At the screen's edge, above the words.
    static let edge = 0.85

    /// Where the words end, from the top of the screen.
    public let foot: CGFloat
    /// Where the shade has gone.
    public let height: CGFloat

    public init(foot: CGFloat, height: CGFloat) {
        self.foot = foot
        self.height = height
    }

    public var gradient: LinearGradient {
        LinearGradient(stops: stops.map { Gradient.Stop(color: .black.opacity($0.opacity), location: $0.location) }, startPoint: .top, endPoint: .bottom)
    }

    /// The fade below the words starts fast and ends slow, so no edge shows where it runs out.
    var stops: [(opacity: Double, location: CGFloat)] {
        let words = foot / height
        return [(Self.edge, 0), (Self.held, words), (Self.held * 0.35, words + (1 - words) * 0.55), (0, 1)]
    }
}
