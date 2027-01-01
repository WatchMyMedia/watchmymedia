#if DEBUG
import Foundation
import WMMFakes
import WMMFeatures
import WMMModel

/// Launch arguments that put the fake player in a state for screenshots and
/// the remote tests (apple/README.md). Only with `-fakes`, only in debug builds:
///
///     -open watchmymedia://play/9101     the player, on the fake episode
///     -playerSeek 2970000                start at 49:30 (the Next Episode card)
///     -playerSubtitle s4                 subtitles on (cues from 0:50 to 0:58)
///     -playerStillWatching               Are you still watching?
///     -playerStopped                     an admin's stop message
///     -playerError                       the can't-play state; Try again plays
///     -playerError -playerStopped        the can't-play state, then the stop message 4 s later
///     -playerTiming 400                        the subtitle's timing, 0.4 s later (with -fakesDialogue)
///     -playerTimingShared 600                  a timing an admin saved for everyone
///     -playerAutomatic slowed|recovered|failed  Automatic quality note and current step
///     -playerPanel episodes|tracks|quality  a tab of the info panel, over the video
///     -playerSlowMotion 20                      what comes and goes over the picture takes 20 times as long
@MainActor
enum PlayerLaunchArguments {
    private static var arguments: [String] { ProcessInfo.processInfo.arguments }

    private static func value(after flag: String) -> String? {
        guard let i = arguments.firstIndex(of: flag), arguments.indices.contains(i + 1) else { return nil }
        return arguments[i + 1]
    }

    /// `-playerPanel episodes|tracks|quality`: the fake player has no item,
    /// so AVKit opens no info panel; the screen shows that tab (Episodes,
    /// Audio & subtitles, Quality) over the video instead.
    static var panel: PlayerPanelPreview? {
        guard arguments.contains("-fakes") else { return nil }
        return value(after: "-playerPanel").flatMap(PlayerPanelPreview.init(rawValue:))
    }

    /// `-playerSlowMotion 20`: how many times longer the pieces over the
    /// picture take to come and go, so a test can press while one does.
    static let slowMotion = arguments.contains("-fakes") ? value(after: "-playerSlowMotion").flatMap(Double.init) ?? 1 : 1

    static func wrap(_ controller: any PlaybackController) -> any PlaybackController {
        guard controller is FakePlaybackController, arguments.contains("-playerError") else { return controller }
        return FailingFirstController(base: controller)
    }

    static func apply(to model: TVPlayerModel) {
        let fake = (model.controller as? FakePlaybackController) ?? ((model.controller as? FailingFirstController)?.base as? FakePlaybackController)
        guard let fake else { return }
        if let ms = value(after: "-playerSeek").flatMap(Int.init) { fake.seek(toMs: ms) }
        if let id = value(after: "-playerSubtitle") { fake.selectSubtitle(id) }
        if let scene = value(after: "-playerAutomatic").flatMap(FakeAutomaticScene.init(rawValue:)) { fake.previewAutomatic(scene) }
        if let ms = value(after: "-playerTiming").flatMap(Int.init) { fake.previewTiming(ms) }
        if let ms = value(after: "-playerTimingShared").flatMap(Int.init) { fake.previewTiming(ms, shared: true) }
        Task {
            // The fake plays after 0.6 s and finds online subtitles 0.8 s later.
            // A stop after a failure leaves the failure up long enough to be seen first.
            try? await Task.sleep(for: .milliseconds(arguments.contains("-playerError") ? 4_000 : 1_600))
            if arguments.contains("-playerStillWatching") { fake.askStillWatching() }
            if arguments.contains("-playerStopped") { fake.stopByAdmin("Dinner’s ready. Pause it and come down.") }
        }
    }
}
#endif
