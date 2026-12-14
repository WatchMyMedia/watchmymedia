import Foundation
import Observation
import Testing
import WMMFakes
import WMMModel
@testable import WMMFeatures

/// Subtitle size in Apple TV's Live TV Subtitles tab: the person's, saved
/// on the server as Settings saves it, and Normal on a server that keeps none.
@Suite @MainActor
struct LiveSubtitleSizeModelTests {
    private func model(apiLevel: Int? = ServerFeatures.Level.dialogueAndSubtitles) -> (LiveSubtitleSizeModel, FakePreferencesRepository) {
        FakeLatency.duration = .zero
        let preferences = FakePreferencesRepository()
        return (LiveSubtitleSizeModel(preferences: preferences) { apiLevel }, preferences)
    }

    @Test func aSizeChosenIsSavedForThePersonAndDrawnAtOnce() async throws {
        let (model, preferences) = model()
        #expect(model.offered)
        #expect(model.size == .normal)
        await model.choose(.larger)
        #expect(preferences.playback.subtitles.drawnSize == .larger)
        #expect(model.size == .larger)
        #expect(model.saving == nil)
        #expect(model.failure == nil)
    }

    @Test func theSizeShowsWhileItSaves() async throws {
        let preferences = HeldPreferences()
        let model = LiveSubtitleSizeModel(preferences: preferences) { ServerFeatures.Level.dialogueAndSubtitles }
        let save = Task { await model.choose(.largest) }
        for _ in 0..<1000 where !preferences.holding { await Task.yield() }
        #expect(preferences.holding)
        #expect(model.saving == .largest)
        #expect(model.size == .largest, "the lines take it before the server answers")
        preferences.answer()
        await save.value
        #expect(model.saving == nil)
        #expect(model.size == .largest)
    }

    @Test func aFailedSaveSaysSoAndKeepsTheSizeItWas() async throws {
        let (model, preferences) = model()
        preferences.refusal = FakeSaveRefusal(parts: ["subtitleSize"])
        await model.choose(.smaller)
        #expect(model.size == .normal)
        #expect(model.failure == "Couldn’t save, so it’s still Normal. Check your connection and choose again.")
        // The next change that saves clears it.
        preferences.refusal = nil
        await model.choose(.smaller)
        #expect(model.failure == nil)
        #expect(model.size == .smaller)
    }

    @Test func aServerThatKeepsNoSizeOffersNoneAndTheLinesStayNormal() async throws {
        let (model, preferences) = model(apiLevel: ServerFeatures.Level.dialogueAndSubtitles - 1)
        #expect(!model.offered)
        await model.choose(.largest)
        #expect(preferences.playback.subtitles.drawnSize == .normal, "nothing is sent")
        #expect(model.size == .normal)
    }

    @Test func choosingTheSizeItIsSendsNothing() async throws {
        let (model, preferences) = model()
        preferences.refusal = FakeSaveRefusal(parts: ["subtitleSize"])
        await model.choose(.normal)
        #expect(model.failure == nil, "no save was tried")
    }
}

/// Preferences whose size save waits until ``answer()``.
@MainActor @Observable
private final class HeldPreferences: PreferencesRepository {
    private(set) var playback = PlaybackPreferences()
    private(set) var quality: StreamQuality = .auto
    private(set) var holding = false
    @ObservationIgnored private var waiting: CheckedContinuation<Void, Never>?

    func refresh() async throws {}
    func setSkip(_ kind: SegmentKind, mode: SkipMode) async throws {}
    func setAutoplayNext(_ enabled: Bool) async throws {}
    func setQuality(_ quality: StreamQuality) { self.quality = quality }

    func setLanguages(_ change: LanguageChange) async throws {
        holding = true
        await withCheckedContinuation { waiting = $0 }
        holding = false
        change.apply(to: &playback)
    }

    func answer() { waiting?.resume(); waiting = nil }
}
