import AVFoundation
import Foundation
import Observation

/// A live channel target has no file ID, resume position, history or episode context.
public struct LivePlayRequest: Hashable, Sendable, Identifiable {
    public var channel: LiveChannel
    public var quality: LiveQuality
    public init(channel: LiveChannel, quality: LiveQuality = .p1080) { self.channel = channel; self.quality = quality }
    public var id: String { channel.id }
}

public enum LivePlayerStatus: String, Hashable, Sendable { case idle, tuning, playing, paused, buffering, stopped, error }

public struct LivePlayerState: Hashable, Sendable {
    public var status: LivePlayerStatus = .idle
    public var channel: LiveChannel?
    public var quality: LiveQuality = .p1080
    public var qualities: [LiveQuality] = LiveQuality.fixed
    public var actualQuality: LiveQuality?
    public var actualOutput: String?
    public var switchStatus: String?
    public var qualityLabel: String {
        guard quality == .auto else { return quality.title }
        return "Auto · \(actualOutput == "original" ? "Original" : actualQuality?.title ?? "Starting")"
    }
    public var switchMessage: String? {
        switch switchStatus {
        case "preparing": "Preparing another quality while this channel keeps playing."
        case "waiting_capacity": "Keeping this quality until the server has room to improve it."
        case "source_wait": "Waiting for new broadcast segments."
        case "failed": "Keeping the current quality after a switch could not finish."
        default: nil
        }
    }
    public var isAtLiveEdge = true
    public var askStillWatching = false
    public var stillWatchingSeconds = 60
    public var pauseRemainingSeconds = 300
    public var bufferSeconds = 60
    public var cellular = false
    public var message: String?
    public var error: String?
    public var takeover: LiveRecordingTakeover?
    /// Why the server ended the session, such as `recording` when a recording took its tuner,
    /// or why a start failed (`tuners_busy`, `no_signal`).
    public var stopReason: String?
    /// During a change of channel: the channel whose picture is still on
    /// screen, dimmed, until the new one's first frame. It plays on where
    /// the server kept its session (API level 42), else it is the last frame.
    public var changingFrom: LiveChannel?
    /// A change of channel that didn't play, for the message that offers
    /// the channel before first.
    public var failedChange: LiveFailedChange?
    /// The channel's captions and generated subtitles, as its player found
    /// them, and which shows (``LiveSubtitles``). Not known until the
    /// channel's tracks are read; a change of channel starts again.
    public var subtitles = LiveSubtitleTracks()
    public init() {}

    /// On the old picture during a change: "Still showing 4.1 NFLD".
    public var stillShowing: String? {
        changingFrom.map { "Still showing \($0.number) \($0.name)" }
    }
    /// The touch screens' way to stay put during a change: "Stay on 4.1".
    public var stayTitle: String? {
        changingFrom.map { "Stay on \($0.number)" }
    }

    /// The recording that took this tuner, once it has (reason `recording`), for Watch it from the start.
    public var stoppedForRecording: LiveRecordingTakeover? {
        status == .stopped && stopReason == "recording" ? takeover : nil
    }
    /// The stopped screen's title: "Stopped for a recording", "Can't play this channel" or "Live TV stopped".
    public var stoppedTitle: String {
        if status == .stopped && stopReason == "recording" { return "Stopped for a recording" }
        return status == .error ? "Can't play this channel" : "Live TV stopped"
    }
    /// Under it: "Inspector Vane is recording and needed this tuner." once a recording
    /// took it, else the error or the reason's words.
    public var stoppedMessage: String {
        if let taken = stoppedForRecording { return "\(taken.title) is recording and needed this tuner." }
        return error ?? message ?? "The tuner has been released."
    }
}

/// A change of channel that didn't play: the channel it was to, and the
/// one before, which the message offers first ("Back to 4.1 NFLD"), then
/// Channels, then trying again.
public struct LiveFailedChange: Hashable, Sendable {
    /// The channel that didn't play.
    public var channel: LiveChannel
    /// The channel before it.
    public var back: LiveChannel
    /// Why, as the server says it (`no_signal`, `tuners_busy`).
    public var reason: String?
    /// The error's own words, where there was one.
    public var error: String?
    /// The channel before plays on (the server kept it): going back to it
    /// only closes the message. Otherwise going back tunes it again.
    public var backPlaying: Bool

    public init(channel: LiveChannel, back: LiveChannel, reason: String?, error: String? = nil, backPlaying: Bool) {
        self.channel = channel; self.back = back; self.reason = reason; self.error = error; self.backPlaying = backPlaying
    }

    /// "No signal on 7.1", "No tuner is free", "Can’t play 7.1".
    public var title: String {
        switch reason {
        case "no_signal", "signal_lost", "stream_stalled": "No signal on \(channel.number)"
        case "tuners_busy": "No tuner is free"
        default: "Can’t play \(channel.number)"
        }
    }
    /// The line under it, in today's words for each reason.
    public var message: String {
        switch reason {
        case "no_signal", "signal_lost", "stream_stalled": "The tuner couldn’t pick up this channel."
        case let reason?: LiveTVError.message(reason)
        case nil: error ?? LiveTVError.message("")
        }
    }
    /// "Back to 4.1 NFLD".
    public var backTitle: String { "Back to \(back.number) \(back.name)" }
    /// "Try 7.1 again".
    public var tryAgainTitle: String { "Try \(channel.number) again" }
}

@MainActor
public protocol LivePlaybackController: AnyObject, Observable {
    var state: LivePlayerState { get }
    var player: AVPlayer? { get }
    func start(_ request: LivePlayRequest)
    func play()
    func pause()
    func togglePlayPause()
    func goLive()
    func selectQuality(_ quality: LiveQuality)
    func noteUserInput()
    func answerStillWatching(keepWatching: Bool)
    /// During a change of channel: stays on the channel still on screen.
    /// Where the server kept it playing that is instant; otherwise it is
    /// tuned again.
    func stay()
    /// Closes the message of a change that didn't play
    /// (``LivePlayerState/failedChange``).
    func dismissFailedChange()
    /// Ends playback immediately and releases the original owner's tuner asynchronously.
    func stop()
    func release()
    /// Shows the broadcast's captions, the subtitles the device writes from
    /// the speech, or neither (``LiveSubtitles``). Kept for the channels
    /// after until changed: ``LiveSubtitleChoice/best`` picks on each.
    /// What shows is ``LivePlayerState/subtitles``' `shown`.
    func showSubtitles(_ choice: LiveSubtitleChoice)
    /// The lines on screen now, while subtitles show. Apart from
    /// ``state``, so a new line redraws only what draws it.
    var subtitleLines: [String] { get }
}

extension LivePlaybackController {
    public func showSubtitles(_ choice: LiveSubtitleChoice) {}
    public var subtitleLines: [String] { [] }
}

@MainActor
public protocol LivePlaybackControllerFactory: AnyObject {
    func make() -> any LivePlaybackController
}
