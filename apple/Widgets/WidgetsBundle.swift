import SwiftUI
import WidgetKit

/// The iPhone's and iPad's widget extension: Continue watching on the Home
/// Screen, the Lock Screen and in StandBy, and the Resume control. It reads
/// the snapshot the app writes into their App Group (`WMMWidgets`) and links
/// nothing else of the Kit: no sign-in, no request, no server address.
/// `make apple-build-release` checks its bundle.
@main
struct WatchMyMediaWidgets: WidgetBundle {
    var body: some Widget {
        ContinueWatchingWidget()
        ResumeControl()
    }
}
