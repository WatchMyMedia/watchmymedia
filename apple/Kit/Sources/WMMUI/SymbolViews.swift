import SwiftUI
import WMMModel

// Drawing an idea's picture (``Symbol``) on both apps: screens ask for the
// idea, and these turn it into the SF Symbol.

extension Image {
    /// The idea's SF Symbol.
    public init(symbol: Symbol) {
        self.init(systemName: symbol.name)
    }
}

extension Label where Title == Text, Icon == Image {
    /// The word with its idea's picture beside it.
    public init(_ title: some StringProtocol, symbol: Symbol) {
        self.init(title, systemImage: symbol.name)
    }
}

extension View {
    /// Names a control drawn as a picture alone, which only a picture people
    /// already know may be (``Symbol/standsAlone``). VoiceOver reads the name,
    /// a long press at the larger text sizes shows it with the picture (the
    /// large content viewer), and an iPad's pointer shows it.
    public func iconOnly(_ name: String, symbol: Symbol) -> some View {
        iconOnly(name, systemImage: symbol.name)
    }

    /// ``iconOnly(_:symbol:)`` for a picture that isn't one of the shared
    /// ideas: a symbol with a state drawn in it, or one only this control uses.
    public func iconOnly(_ name: String, systemImage: String) -> some View {
        accessibilityLabel(name)
            .help(name)
            .accessibilityShowsLargeContentViewer {
                Label(name, systemImage: systemImage)
            }
    }
}

extension Text {
    /// A done line, "✓ Saved for everyone", with the tick as the chosen
    /// symbol in gold rather than a typed character. VoiceOver reads the words.
    public static func done(_ words: String) -> Text {
        let tick = Text(Image(symbol: .chosen)).foregroundStyle(Palette.gold).fontWeight(.bold)
        return Text("\(tick) \(words)").accessibilityLabel(words)
    }

    /// A score after the rating's star symbol, "★ 8.1", said as ``Score/spoken``.
    public init(score: Score) {
        self = Text("\(Image(symbol: .rating)) \(score.text)").accessibilityLabel(score.spoken)
    }

    /// A facts line with the score after it: "2026 · 1 h 52 min · R · ★ 6.5",
    /// the star drawn as its symbol. VoiceOver reads "…, rated 6.5", or on a
    /// page "…, The Movie Database, 6.5 out of 10".
    public static func facts(_ facts: String, score: Score?) -> Text {
        guard let score else { return Text(facts) }
        guard !facts.isEmpty else { return Text(score: score) }
        return Text("\(facts) · \(Text(score: score))").accessibilityLabel("\(facts), \(score.spoken)")
    }
}

/// Try again with its arrow: the one name and picture for asking again
/// after something failed, wherever it is.
public struct TryAgainLabel: View {
    let title: String

    /// `title` only while it is working ("Trying again…").
    public init(_ title: String = Symbol.tryAgainTitle) {
        self.title = title
    }

    public var body: some View {
        Label(title, symbol: .tryAgain)
    }
}
