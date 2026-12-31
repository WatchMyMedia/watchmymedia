import SwiftUI
import WMMUI

/// One piece the app draws over a playing picture, there while `value` is:
/// the one way such a piece comes and goes (``PlayerPiece`` has the distances
/// and times). All of it fades where it is, and what inside it says
/// `slidesWithPiece()` slides a short way too, so a shade or a dim never
/// moves, only the words, buttons and panels over it. Only opacity and place
/// change on the way: nothing is laid out again. The animation is the
/// layer's own and starts only when the piece comes or goes, so a countdown
/// ticking inside it, or anything else in the player, isn't animated.
///
/// A piece asks for focus itself as it appears, with a `@FocusState` of its
/// own set in `onAppear`: `defaultFocus` alone leaves focus on what is still
/// on its way out. That way it takes focus and presses as soon as it starts
/// to arrive. What leaves is only a picture by then: a press does nothing
/// there and VoiceOver passes it by. With nothing arriving, tvOS moves focus
/// back to the player once the leaving one is gone.
struct PlayerPieceLayer<Value, Content: View>: View {
    let piece: PlayerPiece
    let value: Value?
    let content: (Value) -> Content
    /// How many times it has left. Asked back while on its way out (Menu at
    /// once on an answer brings back the questions), it is a new one: turned
    /// round, it would keep what it had already done as it appeared, such as
    /// asking for focus.
    @State private var departures = 0

    init(_ piece: PlayerPiece, _ value: Value?, @ViewBuilder content: @escaping (Value) -> Content) {
        self.piece = piece
        self.value = value
        self.content = content
    }

    var body: some View {
        ZStack {
            if let value {
                // A container of its own: what the transition sets in the environment
                // doesn't reach the modifiers around a view's outermost container.
                ZStack { content(value) }
                    .id(departures)
                    .transition(PieceTransition(piece: piece))
            }
        }
        .animation(piece.animation(leaving: value == nil), value: value != nil)
        .onChange(of: value != nil) { _, there in if !there { departures += 1 } }
    }
}

extension View {
    /// The part of a piece that slides as it comes and goes. Anywhere else it does nothing.
    func slidesWithPiece() -> some View { modifier(PieceSlide()) }
}

private struct PieceTransition: Transition {
    let piece: PlayerPiece

    /// Not left to SwiftUI, which with Reduce Motion would put a plain fade
    /// in place of all of it, focus included: ``PiecePlace`` reads the
    /// setting and leaves out only the slide.
    static let properties = TransitionProperties(hasMotion: false)

    func body(content: Content, phase: TransitionPhase) -> some View {
        content.modifier(PiecePlace(piece: piece, phase: phase))
    }
}

/// Where a piece is on its way in or out.
private struct PiecePlace: ViewModifier {
    let piece: PlayerPiece
    let phase: TransitionPhase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        let leaving = phase == .didDisappear
        content
            .environment(\.pieceOffset, phase.isIdentity ? .zero : piece.offset(leaving: leaving, reduceMotion: reduceMotion))
            .opacity(phase.isIdentity ? 1 : 0)
            .disabled(leaving)
            .accessibilityHidden(leaving)
    }
}

private struct PieceSlide: ViewModifier {
    @Environment(\.pieceOffset) private var offset

    func body(content: Content) -> some View { content.offset(offset) }
}

private extension EnvironmentValues {
    /// How far from its place the piece around is, set once as it starts to come or go.
    @Entry var pieceOffset = CGSize.zero
}

private extension PlayerPiece {
    /// Quick at the start and easing out, each way.
    @MainActor func animation(leaving: Bool) -> Animation {
        let seconds = leaving ? departure : arrival
        #if DEBUG
        return .easeOut(duration: seconds * PlayerLaunchArguments.slowMotion)
        #else
        return .easeOut(duration: seconds)
        #endif
    }
}
