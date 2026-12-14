import SwiftUI
import WidgetKit

/// The iPhone's and iPad's widget extension: Continue watching on the Home
/// Screen, the Lock Screen and in StandBy, the Resume control, and a
/// recording's Live Activity on iPhone. The widgets read the snapshot the app
/// writes into their App Group, and the Live Activity what the app gave it
/// when it began (`WMMWidgets`); it links nothing else of the Kit: no
/// sign-in, no request, no server address. `make apple-build-release`
/// checks its bundle.
@main
struct WatchMyMediaWidgets: WidgetBundle {
    var body: some Widget {
        ContinueWatchingWidget()
        ResumeControl()
        RecordingActivityWidget()
    }
}
