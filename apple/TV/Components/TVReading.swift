import SwiftUI
import UIKit
import WMMModel
import WMMUI

/// A slideout's text between its header and its actions (an answer, a
/// recap, a file's details, a programme's description, why a play
/// failed), which scrolls when it doesn't fit, so long text never pushes
/// the actions off the screen and nothing in it is cut short.
///
/// Text that fits is drawn as it is and takes no focus. Text that runs
/// past the body's height fades at the edge with more beyond it, says
/// "Swipe up to read more" under it while focus is on the actions, and is a
/// focus stop: Up from the actions moves focus in, drawn as a plate behind
/// the text; there Up and Down move the text by six tenths of what shows
/// (`ReadingScroll`), so a few lines stay in view; Down at the end goes
/// back to the action focus came from (given `actions`, else the one
/// below), and Up at the top to whatever takes focus above, if anything.
///
/// SwiftUI can't keep focus on the text while Up and Down move it: the
/// focus engine moves focus on to whatever lies that way whatever
/// `onMoveCommand` does with the press. So the focus stop is a UIKit view
/// over the text (`ReadingFocus`), which refuses those moves while the text
/// can still go that way and takes the press itself, as the player's
/// subtitle timing takes Left and Right.
struct TVReadingBody<Content: View, Action: Hashable>: View {
    /// The focus stop's identifier ("scene-answer-body"); its hint's is this with "-hint".
    let id: String
    /// What VoiceOver reads on the focus stop: the text, or what it is.
    var label: String
    /// Takes the height its container leaves, as a panel the screen's
    /// height does; otherwise as tall as the text, up to that (a sheet).
    var fills: Bool
    /// The actions under the text: Down at its end puts focus back on the one it came up from.
    var actions: FocusState<Action?>.Binding?
    /// Between the parts of the text.
    var spacing: CGFloat
    @ViewBuilder let content: () -> Content

    @State private var scroll = ReadingScroll()
    @State private var position = ScrollPosition(y: 0)
    /// Where a press is moving the text: the next press goes on from there.
    @State private var aim: CGFloat?
    @State private var focused = false
    /// The action that last had focus, and the one focus came into the text from.
    @State private var lastAction: Action?
    @State private var cameFrom: Action?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// How far the focused plate reaches past the text at each side.
    private static var inset: CGFloat { 16 }

    init(id: String, label: String = "", fills: Bool = true, spacing: CGFloat = 16, actions: FocusState<Action?>.Binding,
         @ViewBuilder content: @escaping () -> Content) {
        self.id = id
        self.label = label
        self.fills = fills
        self.spacing = spacing
        self.actions = actions
        self.content = content
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if fills {
                scrolling
            } else {
                ViewThatFits(in: .vertical) {
                    text.fixedSize(horizontal: false, vertical: true)
                        .onAppear { scroll = ReadingScroll() }
                    scrolling
                }
            }
            if scroll.overflows {
                // Kept in its place while the text has focus, so the text doesn't grow under the press.
                if focused {
                    hint.hidden()
                } else {
                    hint.accessibilityLabel(ReadingWords.tvReadMore).accessibilityIdentifier("\(id)-hint")
                }
            }
        }
        .onChange(of: actions?.wrappedValue, initial: true) { _, now in if let now { lastAction = now } }
        .onChange(of: focused) { _, now in if now { cameFrom = lastAction } }
    }

    /// How to read on, in the app's hint style.
    private var hint: some View {
        TVLiveHint(systemImage: "chevron.up", text: ReadingWords.tvReadMore)
    }

    private var text: some View {
        VStack(alignment: .leading, spacing: spacing) { content() }
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// The text in a scroll view reaching past it at the sides, with room
    /// around it for the plate drawn when it has focus.
    private var scrolling: some View {
        ScrollView(.vertical) {
            text
                .padding(.horizontal, Self.inset)
                .padding(.vertical, 12)
        }
        .scrollPosition($position)
        .scrollIndicators(.hidden)
        .readingFade(scroll: $scroll)
        .onChange(of: scroll.offset) { _, offset in
            if let aim, abs(offset - aim) < 1 { self.aim = nil }
        }
        .overlay {
            if scroll.overflows {
                ReadingFocus(identifier: id, label: label, focused: $focused, press: press)
            }
        }
        .background {
            if focused {
                RoundedRectangle(cornerRadius: 16)
                    .fill(.white.opacity(0.08))
                    .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(.white.opacity(0.3), lineWidth: 2))
            }
        }
        .animation(.easeOut(duration: 0.15), value: focused)
        .padding(.horizontal, -Self.inset)
    }

    /// Up or Down in the text: moves it, or puts focus back on the action it
    /// came from at the end. True when the press was taken; false lets the
    /// focus engine move focus on.
    private func press(_ press: ReadingScroll.Press) -> Bool {
        var from = scroll
        if let aim { from.offset = aim }
        switch from.press(press) {
        case .scroll(let y):
            aim = y
            withAnimation(reduceMotion ? nil : .easeInOut(duration: 0.3)) { position.scrollTo(y: y) }
            return true
        case .leave:
            guard press == .down, let actions, let back = cameFrom ?? lastAction else { return false }
            actions.wrappedValue = back
            return true
        }
    }
}

extension TVReadingBody where Action == Never {
    /// Text whose actions are one below it (Done), or a list the focus engine moves along.
    init(id: String, label: String = "", fills: Bool = true, spacing: CGFloat = 16, @ViewBuilder content: @escaping () -> Content) {
        self.id = id
        self.label = label
        self.fills = fills
        self.spacing = spacing
        self.actions = nil
        self.content = content
    }
}

/// The focus stop over overflowing text: a UIKit view, so it can refuse the
/// focus engine's moves up and down and take those presses itself.
///
/// A click of the clickpad asks `shouldUpdateFocus(in:)` twice and then
/// reaches `pressesBegan` as well; a swipe on the touch surface asks only
/// `shouldUpdateFocus(in:)`, again and again along the swipe (tvOS 27.2
/// simulator). The first of them moves the text, and the rest are let go
/// for a moment, so a click moves it once and a swipe once a quarter second.
private struct ReadingFocus: UIViewRepresentable {
    let identifier: String
    let label: String
    @Binding var focused: Bool
    /// True when the press was taken; false lets focus move on.
    let press: (ReadingScroll.Press) -> Bool

    func makeUIView(context: Context) -> FocusView {
        let view = FocusView()
        view.isAccessibilityElement = true
        view.accessibilityTraits = .staticText
        return view
    }

    func updateUIView(_ view: FocusView, context: Context) {
        view.accessibilityIdentifier = identifier
        view.accessibilityLabel = label
        view.press = press
        let focused = $focused
        view.focusChanged = { focused.wrappedValue = $0 }
    }

    static func dismantleUIView(_ view: FocusView, coordinator: ()) {
        view.focusChanged?(false)
    }

    final class FocusView: UIView {
        var press: ((ReadingScroll.Press) -> Bool)?
        var focusChanged: ((Bool) -> Void)?
        /// When the text last moved (or focus was sent back), so one press moves it once.
        private var movedAt: TimeInterval = -1
        /// Within this of a move, the focus engine's question or the press is the same press's.
        private static let samePress: TimeInterval = 0.1
        /// A swipe moves the text at most once in this.
        private static let swipeStep: TimeInterval = 0.25
        /// The press taken, whose end is this view's too.
        private var taken: UIPress.PressType?

        override var canBecomeFocused: Bool { true }

        override func shouldUpdateFocus(in context: UIFocusUpdateContext) -> Bool {
            guard context.previouslyFocusedItem === self, let way = Self.way(context.focusHeading) else {
                return super.shouldUpdateFocus(in: context)
            }
            // The focus engine asks twice for one press, and again and again along a swipe.
            if ProcessInfo.processInfo.systemUptime - movedAt < Self.swipeStep { return false }
            guard press?(way) == true else { return super.shouldUpdateFocus(in: context) }
            movedAt = ProcessInfo.processInfo.systemUptime
            return false
        }

        override func didUpdateFocus(in context: UIFocusUpdateContext, with coordinator: UIFocusAnimationCoordinator) {
            super.didUpdateFocus(in: context, with: coordinator)
            focusChanged?(isFocused)
        }

        override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            guard isFocused, let taking = presses.first(where: { Self.way($0.type) != nil }), let way = Self.way(taking.type) else {
                return super.pressesBegan(presses, with: event)
            }
            // A press with somewhere to go reaches the focus engine first, which moved the text for it.
            if ProcessInfo.processInfo.systemUptime - movedAt < Self.samePress {
                taken = taking.type
                return
            }
            guard press?(way) == true else { return super.pressesBegan(presses, with: event) }
            movedAt = ProcessInfo.processInfo.systemUptime
            taken = taking.type
        }

        override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            if let taken, presses.contains(where: { $0.type == taken }) { self.taken = nil } else { super.pressesEnded(presses, with: event) }
        }

        override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            if let taken, presses.contains(where: { $0.type == taken }) { self.taken = nil } else { super.pressesCancelled(presses, with: event) }
        }

        private static func way(_ heading: UIFocusHeading) -> ReadingScroll.Press? {
            heading.contains(.up) ? .up : heading.contains(.down) ? .down : nil
        }

        private static func way(_ type: UIPress.PressType) -> ReadingScroll.Press? {
            switch type {
            case .upArrow: .up
            case .downArrow: .down
            default: nil
            }
        }
    }
}
