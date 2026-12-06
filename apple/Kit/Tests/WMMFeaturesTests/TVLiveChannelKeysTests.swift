import AVFoundation
import Foundation
import Observation
import Testing
import WMMFakes
import WMMModel
@testable import WMMFeatures

@MainActor @Observable
private final class KeysControllerSpy: LivePlaybackController {
    var state = LivePlayerState()
    var player: AVPlayer?
    var starts: [String] = []
    var inputs = 0
    func start(_ request: LivePlayRequest) { starts.append(request.channel.id); state = .init(); state.channel = request.channel; state.quality = request.quality; state.status = .playing }
    func play() { state.status = .playing }
    func pause() { state.status = .paused; state.isAtLiveEdge = false }
    func togglePlayPause() { state.status == .paused ? play() : pause() }
    func goLive() { state.isAtLiveEdge = true; state.status = .playing }
    func selectQuality(_ quality: LiveQuality) { state.quality = quality }
    func noteUserInput() { inputs += 1; state.askStillWatching = false }
    func answerStillWatching(keepWatching: Bool) { state.askStillWatching = false }
    func stop() { state.status = .stopped }
    func stay() { if let from = state.changingFrom { state.channel = from; state.changingFrom = nil; state.status = .playing } }
    func dismissFailedChange() { state.failedChange = nil }
    func release() { state.status = .stopped }
}

/// Live TV's transport bar, the Channels tab's tiles and the remote's
/// channel keys, which open Channels and never tune. The fakes' channels are 2.1 Cedar One,
/// 5.1 Northline, 5.2 Northline Extra, 8.1 Coast Public and 12.1 Valley News.
@Suite @MainActor
struct TVLiveChannelKeysTests {
    private func fixture() async throws -> (TVLivePlayerModel, KeysControllerSpy, FakeLiveTVRepository) {
        FakeLatency.duration = .zero
        let repository = FakeLiveTVRepository()
        try await repository.refresh()
        let controller = KeysControllerSpy()
        let model = TVLivePlayerModel(request: .init(channel: repository.channels[1]), repository: repository, controller: controller)
        model.start()
        return (model, controller, repository)
    }

    @Test func theTransportBarHasNoChannelButtonsAndNothingTakesSelect() async throws {
        let (model, _, _) = try await fixture()
        #expect(model.contextualActions.isEmpty, "nothing takes Select from the bar at the live edge")
        #expect(model.transportBarActions.isEmpty, "no Record without recordings, and no Channel down or up")
        let tiles = model.channelsPanelActions()
        #expect(tiles.map(\.kind) == [.goToChannel], "no Last channel before a switch")
        #expect(tiles[0].subtitle == "By its number")
        #expect(tiles[0].accessibilityLabel == "Go to channel")
        model.dispose()
    }

    @Test func lastChannelComesWithTheFirstSwitchAndSwapsBack() async throws {
        let (model, controller, repository) = try await fixture()
        model.switchChannel(repository.channels[2])
        let last = try #require(model.channelsPanelActions().first)
        #expect(last.kind == .lastChannel)
        #expect(last.accessibilityLabel == "Last channel, 5.1 Northline")
        #expect(last.subtitle == "5.1 Northline", "no listings, so no programme")
        #expect(!model.transportBarActions.contains { $0.kind == .lastChannel }, "it leads Channels, not the bar")
        model.perform(.lastChannel)
        #expect(controller.starts.last == "live-2")
        #expect(model.channelsPanelActions().first?.accessibilityLabel == "Last channel, 5.2 Northline Extra")
        model.dispose()
    }

    @Test func lastChannelHidesWhenItCantBeWatched() async throws {
        let (model, _, repository) = try await fixture()
        model.switchChannel(repository.channels[2])
        repository.availableChannels[1].available = false
        #expect(model.channelsPanelActions().first?.kind == .goToChannel)
        model.dispose()
    }

    @Test func goLiveStaysAContextualActionSoSelectTakesIt() async throws {
        let (model, controller, _) = try await fixture()
        controller.state.isAtLiveEdge = false
        #expect(model.contextualActions.map(\.kind) == [.goLive])
        model.perform(.goLive)
        #expect(model.contextualActions.isEmpty)
        model.dispose()
    }

    @Test func oneChannelHasNoChannelButtons() async throws {
        let (model, controller, repository) = try await fixture()
        repository.availableChannels = [repository.availableChannels[1]]
        #expect(model.transportBarActions.isEmpty)
        #expect(model.channelsPanelActions().isEmpty)
        model.pageUp()
        model.openGoToChannel()
        #expect(model.goTo == nil)
        #expect(controller.starts == ["live-2"])
        model.dispose()
    }

    /// Picking comes first: Page Up and Down open Channels on the channel
    /// after or before the one playing, and tune nothing.
    @Test func pageUpAndDownOpenChannelsOnTheNeighbour() async throws {
        let (model, controller, _) = try await fixture()
        model.pageUp()
        #expect(model.channelsAsked?.channelID == "live-3")
        #expect(model.channelsInitialFocus() == "live-3")
        let first = try #require(model.channelsAsked)
        model.pageDown()
        #expect(model.channelsAsked?.channelID == "live-1")
        #expect(model.channelsAsked != first, "each press is its own ask")
        #expect(controller.starts == ["live-2"], "nothing tuned")
        model.switchChannel(model.channels[3])
        #expect(model.channelsAsked == nil, "a pick closes it")
        model.dispose()
    }

    @Test func channelsOpensOnLastChannelWhenThereIsOneElseTheChannelWatched() async throws {
        let (model, _, repository) = try await fixture()
        #expect(model.channelsInitialFocus() == "live-2")
        model.switchChannel(repository.channels[3])
        #expect(model.channelsInitialFocus() == TVLivePlayerAction.Kind.lastChannel.rawValue)
        model.dispose()
    }

    @Test func theKeysWaitWhileAPromptAsks() async throws {
        let (model, controller, _) = try await fixture()
        controller.state.askStillWatching = true
        model.pageUp()
        model.openGoToChannel()
        #expect(controller.starts == ["live-2"])
        #expect(model.goTo == nil)
        #expect(model.channelsAsked == nil)
        model.dispose()
    }

    /// With listings and recordings, the bar's first button records the
    /// programme on now, then offers to stop that recording.
    @Test func recordOnTheBarRecordsTheProgrammeOnNowThenOffersStop() async throws {
        FakeLatency.duration = .zero
        let repository = FakeLiveTVRepository(guide: FakeLiveGuide(now: .now))
        repository.offered.recording = true
        repository.offered.canRecord = true
        try await repository.refresh()
        let recordings = LiveRecordingsStore(repository: repository)
        let channel = try #require(repository.channels.first { $0.available && $0.programme(at: .now) != nil })
        let model = TVLivePlayerModel(request: .init(channel: channel), repository: repository, controller: KeysControllerSpy(), recordings: recordings)
        model.start()
        let record = try #require(model.transportBarActions.first)
        #expect(record.kind == .record)
        #expect(record.subtitle == channel.programme(at: .now)?.title)
        #expect(record.accessibilityLabel == "Record this programme")
        model.perform(.record)
        #expect(await eventually { model.transportBarActions.first?.kind == .stopRecording })
        #expect(repository.recordingItems.contains { $0.programmeID == channel.programme(at: .now)?.id && $0.state == .recording })
        model.dispose()
    }

    @Test func goToChannelTunesTheChosenMatchAndBackClosesItFirst() async throws {
        let (model, controller, _) = try await fixture()
        model.perform(.goToChannel)
        let keypad = try #require(model.goTo)
        keypad.press("8")
        #expect(keypad.matches.map(\.id) == ["live-4"])
        keypad.confirm()
        #expect(model.goTo == nil)
        #expect(controller.starts.last == "live-4")
        #expect(model.lastChannel?.id == "live-2")
        model.openGoToChannel()
        #expect(model.back() == .handled)
        #expect(model.goTo == nil, "Back closes the keypad")
        #expect(controller.state.status == .playing, "and the channel keeps playing")
        model.dispose()
    }
}
