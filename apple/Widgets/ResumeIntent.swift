import AppIntents
import WMMWidgets

/// The Resume control's action. It opens the app, so the system runs it in
/// the app, which compiles this file too (`apple/project.yml`); the
/// extension only names it. In the app it opens what the control shows:
/// the first of Continue watching, Home, or the sign-in
/// (``WidgetContent/controlLink``), through ``WidgetHandoff``.
struct ResumeIntent: AppIntent {
    static let title: LocalizedStringResource = "Resume"
    static let description = IntentDescription("Resume what you were watching last in WatchMyMedia.")
    static let openAppWhenRun = true
    /// The control's own: Shortcuts and Siri have Continue watching.
    static let isDiscoverable = false

    @MainActor func perform() async throws -> some IntentResult {
        WidgetHandoff.shared.resume(WidgetStore.appGroup()?.current())
        return .result()
    }
}
