import SwiftUI
import WMMFeatures
import WMMModel
import WMMUI

// What the first screen and Sign in share: one column with the mark, a
// title and a line under it, and fields and buttons as large as the thumb
// wants them.

/// One column under the mark: at the edges on iPhone, centred on iPad. The
/// same view at every width, so a window that changes size keeps the cursor
/// and what was typed.
struct EntryColumn<Content: View, Footer: View>: View {
    let title: String
    var lead: String?
    /// The mark gives way to what matters more, as a failure over the keyboard does.
    var showsMark = true
    @ViewBuilder let content: Content
    /// Under everything else: at the bottom of an iPhone's screen.
    @ViewBuilder let footer: Footer
    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        // The height left by the keyboard, which the column makes room for.
        GeometryReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 24) {
                    if showsMark && proxy.size.height > 410 {
                        BrandMark(size: 56).accessibilityHidden(true)
                    }
                    EntryTitle(title: title, lead: lead)
                    content
                    if !sizeClass.isWide { Spacer(minLength: 0) }
                    footer
                }
                .padding(.horizontal, 24)
                .padding(.top, max(windowControls(proxy), sizeClass.isWide ? min(126, max(24, (proxy.size.height - 440) / 2)) : 17))
                .padding(.bottom, 8)
                .frame(maxWidth: 508)
                .frame(maxWidth: .infinity, minHeight: proxy.size.height, alignment: .top)
            }
            .scrollBounceBehavior(.basedOnSize)
            // At once: dragged away with the finger, it left the column a few points off
            // its place, and the next tap was spent on putting that right.
            .scrollDismissesKeyboard(.immediately)
        }
        .groundBackground()
    }

    /// The room an iPad window's close and full screen buttons take in its corner; none on a whole screen.
    private func windowControls(_ proxy: GeometryProxy) -> CGFloat {
        guard #available(iOS 26, *), UIDevice.current.userInterfaceIdiom == .pad else { return 0 }
        return proxy.containerCornerInsets.topLeading.height
    }
}

private struct EntryTitle: View {
    let title: String
    let lead: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(title)
                .scaledFont(30, weight: .bold)
                .tracking(-0.6)
                .foregroundStyle(Palette.text)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
            if let lead {
                Text(lead)
                    .font(.body)
                    .foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The box a field sits in: gold while it has the cursor, in the warning
/// colour when what is in it didn't work. A tap beside the field puts the
/// cursor in it. The border and that tap are behind what is in the box: in
/// front, the tap took the presses of the system's Paste button, and the
/// system counts one with anything drawn over it as covered.
struct EntryFieldBox: ViewModifier {
    let focused: Bool
    var failed = false
    let focus: () -> Void

    func body(content: Content) -> some View {
        content
            .scaledFont(19)
            .foregroundStyle(Palette.text)
            .padding(.leading, 16)
            .padding(.trailing, 8)
            .frame(maxWidth: .infinity, minHeight: 56, alignment: .leading)
            .background {
                RoundedRectangle(cornerRadius: 14)
                    .fill(Palette.surfaceRaised)
                    .strokeBorder(border, lineWidth: focused || failed ? 2 : 1)
                    .onTapGesture(perform: focus)
            }
    }

    private var border: Color {
        failed ? Palette.warning : focused ? Palette.gold : Palette.outlineStrong
    }
}

/// The gold link under the filled button, as tall as it.
struct EntryLinkStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body.weight(.medium))
            .multilineTextAlignment(.center)
            .foregroundStyle(Palette.gold.opacity(configuration.isPressed ? 0.6 : 1))
            .frame(maxWidth: .infinity, minHeight: 50)
            .contentShape(Rectangle())
    }
}
