import AppKit
import SwiftUI

/// The status row at the top of either menu, in semibold, with the
/// state's dot where there is one. SwiftUI carries a font into a menu item
/// only from an attributed string: `Text.bold()` stays regular there.
struct StatusRow: View {
    let title: String
    var dot: NSImage?

    var body: some View {
        let text = Text(AttributedString(title, attributes: AttributeContainer().font(.body.bold())))
        if let dot {
            Label { text } icon: { Image(nsImage: dot) }
        } else {
            text
        }
    }
}

/// Make This Mac a Worker…, in a server's menu, marked New until it is
/// first chosen.
struct MakeWorkerItem: View {
    let isNew: Bool
    let action: () -> Void

    var body: some View {
        Button("Make This Mac a Worker…", action: action)
            .badge(isNew ? Text("New") : nil)
    }
}
