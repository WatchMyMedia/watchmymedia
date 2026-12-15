import Foundation
import Observation
import WMMModel

/// Subtitle size, chosen in Apple TV's Live TV Subtitles tab: the person's
/// size, kept on the server for every device they sign in to, the one
/// Settings shows. Offered on a server that keeps it
/// (``ServerFeatures/dialogueAndSubtitles``); on an older one the lines are
/// drawn at Normal and nothing is offered, as in the file player.
@MainActor @Observable
public final class LiveSubtitleSizeModel {
    /// The size being saved, drawn at once.
    public private(set) var saving: SubtitleSize?
    /// Why the last change didn't save, naming the size it still is.
    public private(set) var failure: String?

    @ObservationIgnored private let preferences: any PreferencesRepository
    @ObservationIgnored private let apiLevel: @MainActor () -> Int?
    @ObservationIgnored private var revision = 0

    /// `apiLevel`: the server in use's, asked each time, since it is
    /// refreshed at launch and on coming back.
    public init(preferences: any PreferencesRepository, apiLevel: @escaping @MainActor () -> Int?) {
        self.preferences = preferences
        self.apiLevel = apiLevel
    }

    /// The server keeps a size: the tab offers the four.
    public var offered: Bool { ServerFeatures(apiLevel: apiLevel()).dialogueAndSubtitles }

    /// The size the lines are drawn at: the one being saved, else the person's.
    public var size: SubtitleSize {
        guard offered else { return .normal }
        return saving ?? preferences.playback.subtitles.drawnSize
    }

    /// Saves `size` for the person. The lines take it at once; a save that
    /// fails puts them back and says so in ``failure``.
    public func choose(_ size: SubtitleSize) async {
        guard offered, size != self.size else { return }
        let before = preferences.playback.subtitles.drawnSize
        revision += 1
        let mine = revision
        saving = size
        failure = nil
        do {
            try await preferences.setLanguages(LanguageChange(subtitleSize: size))
        } catch is CancellationError {
        } catch {
            if mine == revision { failure = saveFailed(error, stillValue: before.label) }
        }
        if mine == revision { saving = nil }
    }
}
