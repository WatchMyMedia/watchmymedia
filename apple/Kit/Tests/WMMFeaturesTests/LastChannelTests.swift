import Foundation
import Testing
import WMMFakes
import WMMModel
@testable import WMMFeatures

/// The channel watched before this one, which the previous channel in the
/// list is not, kept on the device for each server and person.
@Suite @MainActor
struct LastChannelTests {
    private func fixture(store: LastChannelStore = .inMemory()) async throws -> (LivePlayerModel, FakeLiveTVRepository) {
        FakeLatency.duration = .zero
        let repository = FakeLiveTVRepository()
        try await repository.refresh()
        let model = LivePlayerModel(request: .init(channel: repository.channels[0]), repository: repository, controller: FakeLivePlaybackController(),
                                    lastChannels: store)
        model.start()
        return (model, repository)
    }

    private func defaults() -> UserDefaults {
        let name = "LastChannelTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        return defaults
    }

    @Test func itIsKeptOnTheDeviceAfterLeavingThePlayer() async throws {
        let defaults = defaults()
        let (first, repository) = try await fixture(store: LastChannelStore(defaults: defaults, scope: "server/7"))
        let channels = repository.channels.filter(\.available)
        first.switchChannel(channels[3])
        first.close()
        // Back later, on the channel it ended on.
        let again = LivePlayerModel(request: .init(channel: channels[3]), repository: repository, controller: FakeLivePlaybackController(),
                                    lastChannels: LastChannelStore(defaults: defaults, scope: "server/7"))
        again.start()
        #expect(again.lastChannel?.id == channels[0].id)
        let someoneElse = LastChannelStore(defaults: defaults, scope: "server/8")
        #expect(someoneElse.last(playing: nil, in: channels) == nil, "each person and server has their own")
        again.dispose()
    }

    @Test func thereIsNoneUntilTheFirstSwitch() async throws {
        let (model, repository) = try await fixture()
        #expect(model.lastChannel == nil)
        model.switchToLastChannel()
        #expect(model.state.channel?.id == repository.channels[0].id, "nothing happens")
        model.dispose()
    }

    @Test func lastGoesBackToTheChannelWatchedBeforeNotTheOneBeforeInTheList() async throws {
        let (model, repository) = try await fixture()
        let channels = repository.channels.filter(\.available)
        try #require(channels.count >= 4)
        model.switchChannel(channels[3])
        #expect(model.lastChannel?.id == channels[0].id)
        model.switchToLastChannel()
        #expect(model.state.channel?.id == channels[0].id, "back to the first, not the third in the list")
        #expect(model.lastChannel?.id == channels[3].id)
        model.switchToLastChannel()
        #expect(model.state.channel?.id == channels[3].id, "pressed again, back again")
        model.dispose()
    }

    @Test func theKeysThatSteppedOnlyOpenChannels() async throws {
        let (model, repository) = try await fixture()
        let channels = repository.channels.filter(\.available)
        model.handle(.down)
        #expect(model.state.channel?.id == channels[0].id)
        #expect(model.lastChannel == nil, "nothing tuned, so nothing to go back to")
        model.dispose()
    }

    @Test func choosingThePlayingChannelAgainKeepsTheLastOne() async throws {
        let (model, repository) = try await fixture()
        let channels = repository.channels.filter(\.available)
        model.switchChannel(channels[2])
        model.switchChannel(channels[2])
        #expect(model.lastChannel?.id == channels[0].id)
        model.dispose()
    }

    @Test func aLastChannelThatCantBeWatchedNowIsNotTuned() async throws {
        let (model, repository) = try await fixture()
        let first = repository.channels[0]
        model.switchChannel(repository.channels[2])
        repository.availableChannels[0].available = false
        try await repository.refresh()
        #expect(repository.channels.first { $0.id == first.id }?.available == false)
        model.switchToLastChannel()
        #expect(model.state.channel?.id == repository.channels[2].id, "the list's word on it now counts")
        model.dispose()
    }

    @Test func theTVModelPassesItOnOnlyWhileTheVideoTakesInput() async throws {
        FakeLatency.duration = .zero
        let repository = FakeLiveTVRepository()
        try await repository.refresh()
        let controller = FakeLivePlaybackController()
        let model = TVLivePlayerModel(request: .init(channel: repository.channels[0]), repository: repository, controller: controller)
        model.start()
        model.switchChannel(repository.channels[2])
        #expect(model.lastChannel?.id == repository.channels[0].id)
        model.switchToLastChannel()
        #expect(model.state.channel?.id == repository.channels[0].id)
        model.dispose()
        model.switchToLastChannel()
        #expect(model.state.channel?.id == repository.channels[0].id, "not once the player is gone")
    }
}
