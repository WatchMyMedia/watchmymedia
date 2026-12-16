import SwiftUI

/// Where the text of a slideout stands in its scrolling body, and what a
/// remote's Up or Down does to it: an answer, a recap, a file's details or
/// a programme's description, under a header that stays and over actions
/// that stay in view.
///
/// A body whose text fits shows no cue and takes no focus. One that runs
/// past its height fades at an edge with more beyond it. On a TV it is a
/// focus stop: in it, Up and Down move the text by most of what shows, so a
/// few lines stay in view, and Down at the end (or Up at the top) leaves it.
public struct ReadingScroll: Sendable, Equatable {
    /// How far the text is scrolled from its top.
    public var offset: CGFloat
    /// The body's height on screen.
    public var visible: CGFloat
    /// The height of all the text.
    public var content: CGFloat

    public init(offset: CGFloat = 0, visible: CGFloat = 0, content: CGFloat = 0) {
        self.offset = offset
        self.visible = visible
        self.content = content
    }

    /// Within this an edge counts as reached: a scroll stops on fractions of a point.
    static let slack: CGFloat = 1
    /// What one press moves the text by, as a share of the body's height.
    public static let pressShare: CGFloat = 0.6

    /// The text is taller than the body: it scrolls, fades and, on a TV, takes focus.
    public var overflows: Bool { visible > 0 && content - visible > Self.slack }
    /// The furthest the text scrolls.
    var end: CGFloat { max(content - visible, 0) }
    /// Where the text stands, kept between its top and its end.
    private var at: CGFloat { min(max(offset, 0), end) }
    /// More text above what shows: the top edge fades.
    public var moreAbove: Bool { overflows && at > Self.slack }
    /// More text below what shows: the bottom edge fades.
    public var moreBelow: Bool { overflows && at < end - Self.slack }

    public enum Press: Sendable, Equatable { case up, down }

    /// What a press does: move the text, or let focus leave the body.
    public enum Outcome: Sendable, Equatable {
        /// Scroll to this offset.
        case scroll(to: CGFloat)
        /// Nothing more that way: Down goes back to the actions, Up to whatever is above.
        case leave
    }

    public func press(_ press: Press) -> Outcome {
        switch press {
        case .down: moreBelow ? .scroll(to: min(at + visible * Self.pressShare, end)) : .leave
        case .up: moreAbove ? .scroll(to: max(at - visible * Self.pressShare, 0)) : .leave
        }
    }
}

extension ReadingScroll {
    /// A scroll view's geometry, its insets counted in, so an offset of 0 is its top.
    public init(_ geometry: ScrollGeometry) {
        self.init(offset: geometry.contentOffset.y + geometry.contentInsets.top,
                  visible: geometry.containerSize.height,
                  content: geometry.contentSize.height + geometry.contentInsets.top + geometry.contentInsets.bottom)
    }

    /// How far an edge fades: 48 points on a TV, 24 on phones and tablets.
    public static var fadeLength: CGFloat {
        #if os(tvOS)
        48
        #else
        24
        #endif
    }
}

extension View {
    /// Fades this vertical scroll view's top edge while there is more above
    /// and its bottom edge while there is more below, and neither when
    /// everything fits. A mask, so nothing is laid over the text to catch a
    /// touch. `scroll`, when given, follows where the text stands.
    public func readingFade(_ length: CGFloat = ReadingScroll.fadeLength, scroll: Binding<ReadingScroll>? = nil) -> some View {
        modifier(ReadingFade(length: length, report: scroll))
    }
}

private struct ReadingFade: ViewModifier {
    let length: CGFloat
    let report: Binding<ReadingScroll>?
    @State private var scroll = ReadingScroll()

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: ReadingScroll.self, of: ReadingScroll.init) { _, now in
                scroll = now
                report?.wrappedValue = now
            }
            .mask { ReadingMask(top: scroll.moreAbove, bottom: scroll.moreBelow, length: length) }
    }
}

/// Opaque where the text shows whole, clear at an edge with more beyond it.
private struct ReadingMask: View {
    let top: Bool
    let bottom: Bool
    let length: CGFloat

    var body: some View {
        VStack(spacing: 0) {
            LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom)
                .frame(height: top ? length : 0)
            Color.black
            LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom)
                .frame(height: bottom ? length : 0)
        }
        .animation(.easeOut(duration: 0.2), value: top)
        .animation(.easeOut(duration: 0.2), value: bottom)
    }
}
