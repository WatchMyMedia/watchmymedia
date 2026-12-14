import SwiftUI
import WidgetKit
import WMMWidgets

/// The Resume control, for Control Center, the Lock Screen and the Action
/// button: it shows the first of Continue watching ("Harbor Lights" over
/// "29 min left") and a press opens the app and plays it, from where it
/// stopped. With nothing to continue it opens Home; signed out, the sign-in.
/// While the server isn't answering it says so and opens Home, which asks
/// again and offers Downloads; a downloaded title still plays.
struct ResumeControl: ControlWidget {
    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: WidgetRules.controlKind, provider: ResumeValue()) { content in
            ControlWidgetButton(action: ResumeIntent()) {
                Label {
                    Text(content.controlTitle)
                    Text(content.controlLine)
                } icon: {
                    Image(systemName: "play.rectangle")
                }
                .accessibilityLabel(content.controlLabel)
            }
            .tint(content.controlHasTitle ? WidgetPalette.gold : WidgetPalette.text)
        }
        .displayName(LocalizedStringResource(stringLiteral: WidgetWords.controlName))
        .description(LocalizedStringResource(stringLiteral: WidgetWords.controlDescription))
    }
}

/// What the control shows: read from the snapshot each time the system asks
/// (the app tells it whenever the snapshot changes).
struct ResumeValue: ControlValueProvider {
    var previewValue: WidgetContent { WidgetContent(WidgetStore.appGroup()?.current()) }

    func currentValue() async throws -> WidgetContent {
        WidgetContent(WidgetStore.appGroup()?.current())
    }
}
