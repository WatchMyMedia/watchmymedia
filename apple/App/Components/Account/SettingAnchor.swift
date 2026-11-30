import SwiftUI
import WMMFeatures
import WMMUI

/// A match chosen in Search settings, for the page it opens: the setting to
/// bring into view and ring. Each choice is a new mark, so choosing the
/// same setting again rings it again.
struct SettingsMark: Hashable {
    let anchor: SettingsAnchor
    let id = UUID()

    /// How long the page takes to arrive (pushed, or beside the iPad's list) before it scrolls.
    static let arrival = Duration.milliseconds(400)
    /// How long its scroll to the setting takes.
    static let scrolling = Duration.milliseconds(350)
}

extension Duration {
    var seconds: Double { Double(components.seconds) + Double(components.attoseconds) / 1e18 }
}

extension EnvironmentValues {
    /// The setting a Settings page opens at, from Search settings; nil when the page was opened from its row.
    @Entry var settingsMark: SettingsMark?
    /// The setting ringed right now, for two seconds once its page has scrolled to it (``SettingsPageView``).
    @Entry var settingsRinging: SettingsAnchor?
    /// Closes Settings where it is a sheet (on iPhone, on a server with Live TV), for the Done its pages carry.
    @Entry var settingsSheetDone: (@MainActor () -> Void)?
}

extension View {
    /// Where a match from Search settings opens: ``SettingsPageView``
    /// scrolls this into the middle of the screen, then it is ringed in gold
    /// for two seconds and VoiceOver moves to it. `inList` for a row of a
    /// `List`, whose ring reaches out to the row's edges.
    func settingAnchor(_ anchor: SettingsAnchor, inList: Bool = false) -> some View {
        modifier(SettingAnchorModifier(anchor: anchor, inList: inList))
    }
}

/// The ring is the page's to time, not the row's: a List remakes a row as
/// the rows around it change (a download's progress), and a row that timed
/// its own ring started again each time and never showed it.
private struct SettingAnchorModifier: ViewModifier {
    let anchor: SettingsAnchor
    let inList: Bool
    @Environment(\.settingsRinging) private var ringing
    @AccessibilityFocusState private var focused: Bool

    func body(content: Content) -> some View {
        content
            .overlay {
                // A List row's content sits inside the row's margins: the ring
                // reaches out to the row's edges.
                if ringing == anchor {
                    ring.padding(.horizontal, inList ? -14 : 0).padding(.vertical, inList ? -8 : 0)
                }
            }
            .accessibilityFocused($focused)
            .id(anchor)
            .onChange(of: ringing == anchor, initial: true) { _, ringed in if ringed { focused = true } }
    }

    private var ring: some View {
        RoundedRectangle(cornerRadius: inList ? 10 : 12)
            .fill(Palette.gold.opacity(0.10))
            .overlay(RoundedRectangle(cornerRadius: inList ? 10 : 12).strokeBorder(Palette.gold, lineWidth: 2))
            .allowsHitTesting(false)
            .accessibilityHidden(true)
            .transition(.opacity)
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
