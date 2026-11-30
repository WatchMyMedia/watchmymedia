import SwiftUI
import WMMFeatures
import WMMUI

/// A match chosen in Search settings, for the page it opens: the setting to
/// bring into view and ring. Each choice is a new mark, so choosing the
/// same setting again rings it again.
struct SettingsMark: Hashable {
    let anchor: SettingsAnchor
    let id = UUID()
}

extension EnvironmentValues {
    /// The setting a Settings page opens at, from Search settings; nil when the page was opened from its row.
    @Entry var settingsMark: SettingsMark?
    /// Scrolls the Settings page that holds a mark (``SettingsPageView``).
    @Entry var settingsScroller: ScrollViewProxy?
}

extension View {
    /// Where a match from Search settings opens: the page scrolls this into
    /// the middle of the screen and rings it in gold for two seconds, and
    /// VoiceOver moves to it. `inList` for a row of a `List`, whose ring is
    /// its row's background.
    func settingAnchor(_ anchor: SettingsAnchor, inList: Bool = false) -> some View {
        modifier(SettingAnchorModifier(anchor: anchor, inList: inList))
    }
}

private struct SettingAnchorModifier: ViewModifier {
    let anchor: SettingsAnchor
    let inList: Bool
    @Environment(\.settingsMark) private var mark
    @Environment(\.settingsScroller) private var scroller
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var ringed = false
    /// The mark this view has already shown: coming back to the page doesn't ring it again.
    @State private var shown: UUID?
    @AccessibilityFocusState private var focused: Bool

    func body(content: Content) -> some View {
        Group {
            if inList {
                content.listRowBackground(ZStack {
                    Palette.surfaceRaised
                    if ringed { ring(cornerRadius: 10) }
                })
            } else {
                content.overlay { if ringed { ring(cornerRadius: 12) } }
            }
        }
        .accessibilityFocused($focused)
        .id(anchor)
        .task(id: mark?.id) { await bringIntoView() }
    }

    private func ring(cornerRadius: CGFloat) -> some View {
        RoundedRectangle(cornerRadius: cornerRadius)
            .fill(Palette.gold.opacity(0.10))
            .overlay(RoundedRectangle(cornerRadius: cornerRadius).strokeBorder(Palette.gold, lineWidth: 2))
            .allowsHitTesting(false)
            .accessibilityHidden(true)
            .transition(.opacity)
    }

    private func bringIntoView() async {
        guard let mark, mark.anchor == anchor, shown != mark.id else { return }
        shown = mark.id
        // Let the page arrive (pushed, or beside the iPad's list) before it scrolls.
        try? await Task.sleep(for: .milliseconds(400))
        guard !Task.isCancelled else { return }
        if reduceMotion {
            scroller?.scrollTo(anchor, anchor: .center)
        } else {
            withAnimation(.easeInOut(duration: 0.35)) { scroller?.scrollTo(anchor, anchor: .center) }
            // The ring starts once the scroll has arrived, so it is seen for its whole two seconds.
            try? await Task.sleep(for: .milliseconds(350))
        }
        guard !Task.isCancelled else { return }
        ringed = true
        focused = true
        try? await Task.sleep(for: .seconds(2))
        // With reduced motion the ring goes without fading.
        if reduceMotion { ringed = false } else { withAnimation(.easeOut(duration: 0.6)) { ringed = false } }
    }
}

/// Text with the letters typed in Search settings marked: bold, gold and
/// underlined, so the mark never rests on colour alone.
extension MarkedText {
    var attributed: AttributedString {
        parts.reduce(into: AttributedString()) { text, part in
            var piece = AttributedString(part.text)
            if part.marked {
                piece.foregroundColor = Palette.gold
                piece.inlinePresentationIntent = .stronglyEmphasized
                piece.underlineStyle = .single
            }
            text += piece
        }
    }
}
