import Foundation
import Testing
import WMMFakes
import WMMModel
@testable import WMMFeatures

/// The channel kept for as long as the person is in Live TV: the guide and
/// the full picture draw the same model, and only leaving Live TV, playing
/// something else or leaving a full picture opened from elsewhere stops it.
/// The fakes' guide gives the channels, with listings, unless a test asks for none.
@Suite @MainActor
struct LiveWatchTests {
    @MainActor final class Made {
        var models: [LivePlayerModel] = []
        var controllers: [FakeLivePlaybackController] = []
    }

    private func fixture(keepsPlayingInGuide: Bool = true, awayDelay: Duration = .zero, time: ManualTime? = nil, listings: Bool = true)
        async throws -> (LiveWatch, Navigator, FakeLiveTVRepository, Made) {
        FakeLatency.duration = .zero
        let repository = FakeLiveTVRepository(guide: listings ? FakeLiveGuide() : nil)
        try await repository.refresh()
        let navigator = Navigator()
        let made = Made()
        var sleep: (@MainActor (Duration) async throws -> Void)?
        if let time {
            sleep = { duration in try await time.sleep(duration) }
        }
        let make: @MainActor (LivePlayRequest) -> LivePlayerModel? = { request in
            let controller = FakeLivePlaybackController()
            made.controllers.append(controller)
            let model = LivePlayerModel(request: request, repository: repository, controller: controller)
            made.models.append(model)
            return model
        }
        let watch = LiveWatch(navigator: navigator, keepsPlayingInGuide: keepsPlayingInGuide, awayDelay: awayDelay, sleep: sleep, make: make)
        return (watch, navigator, repository, made)
    }

    @Test func leavingTheFullPictureForTheLiveTVGuideKeepsTheChannelPlaying() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.fullScreen && watch.model != nil })
        #expect(watch.origin == .liveTV)
        navigator.closePlayer()
        #expect(await eventually { !watch.fullScreen })
        #expect(watch.inGuide === made.models.first, "the same model, drawn small")
        #expect(made.controllers.first?.state.status == .playing, "no stop")
        #expect(made.models.count == 1, "and no new start")
    }

    @Test func theFullPictureFromTheGuideIsTheSameChannelWithNoRetune() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        navigator.closePlayer()
        #expect(await eventually { !watch.fullScreen })
        watch.openFullScreen()
        #expect(await eventually { watch.fullScreen })
        #expect(made.models.count == 1)
        #expect(watch.model?.state.channel?.id == repository.channels[0].id)
    }

    @Test func watchingAnotherChannelFromTheGuideChangesItAndGoesFullScreen() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        navigator.closePlayer()
        #expect(await eventually { !watch.fullScreen })
        navigator.playLive(.init(channel: repository.channels[2]))
        #expect(await eventually { watch.fullScreen && watch.model?.state.channel?.id == repository.channels[2].id })
        #expect(made.models.count == 1, "a change, not a new player")
        #expect(watch.model?.lastChannel?.id == repository.channels[0].id)
    }

    @Test func theSameChannelAskedForAgainIsSeenAfterAChangeInThePlayer() async throws {
        let (watch, navigator, repository, _) = try await fixture()
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        watch.model?.switchChannel(repository.channels[2])
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model?.state.channel?.id == repository.channels[0].id })
    }

    @Test func leavingAFullPictureOpenedFromElsewhereStops() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        #expect(watch.origin == .elsewhere)
        watch.model?.close()
        #expect(await eventually { watch.model == nil })
        #expect(navigator.livePlaying == nil)
        #expect(made.controllers.first?.state.status == .stopped)
        #expect(made.models.first?.isDisposed == true)
    }

    @Test func onIPhoneLeavingThePlayerAlwaysStops() async throws {
        let (watch, navigator, repository, made) = try await fixture(keepsPlayingInGuide: false)
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        watch.model?.close()
        #expect(await eventually { watch.model == nil })
        #expect(made.controllers.first?.state.status == .stopped)
    }

    @Test func playingSomethingElseStops() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        navigator.closePlayer()
        #expect(await eventually { watch.inGuide != nil })
        navigator.play(PlayRequest(fileID: 1, startMs: 0, title: "A film"))
        #expect(await eventually { watch.model == nil })
        #expect(made.controllers.first?.state.status == .stopped)
    }

    @Test func anotherTabStopsTheChannelAtOnceOnIPad() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        navigator.closePlayer()
        #expect(await eventually { watch.inGuide != nil })
        navigator.select(.home)
        #expect(await eventually { watch.model == nil })
        #expect(made.controllers.first?.state.status == .stopped)
    }

    @Test func onAppleTVAnotherTabStopsItOnlyOnceItHasStayedChosen() async throws {
        let time = ManualTime()
        let (watch, navigator, repository, made) = try await fixture(awayDelay: .seconds(2), time: time)
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        navigator.closePlayer()
        #expect(await eventually { watch.inGuide != nil })
        // Focus slides over Settings on its way back: nothing stops.
        navigator.select(.settings)
        await time.advance(byMs: 1_000)
        navigator.select(.liveTV)
        await time.advance(byMs: 2_000)
        #expect(watch.model != nil)
        #expect(made.controllers.first?.state.status == .playing)
        navigator.select(.home)
        await time.advance(byMs: 1_999)
        #expect(watch.model != nil)
        await time.advance(byMs: 1)
        #expect(await eventually { watch.model == nil })
        #expect(made.controllers.first?.state.status == .stopped)
    }

    @Test func guideFromAFullPictureOpenedElsewhereGoesToTheLiveTVGuideStillPlaying() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        #expect(watch.origin == .elsewhere)
        watch.showGuide()
        #expect(await eventually { !watch.fullScreen })
        #expect(navigator.tab == .liveTV)
        #expect(watch.inGuide === made.models.first)
        #expect(made.controllers.first?.state.status == .playing)
    }

    @Test func onIPhoneThereIsNoGuideToGoBackTo() async throws {
        let (watch, navigator, repository, _) = try await fixture(keepsPlayingInGuide: false)
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        watch.showGuide()
        #expect(watch.fullScreen, "the guide is part of the player there")
    }

    @Test func aChannelSentToACastDeviceStartsHereOnlyWhenAskedTo() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        watch.playsElsewhere = { true }
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.fullScreen })
        #expect(watch.model == nil, "the TV plays it")
        #expect(made.models.isEmpty)
        watch.startHere(.init(channel: repository.channels[0]))
        #expect(watch.model?.state.channel?.id == repository.channels[0].id)
        #expect(made.models.count == 1)
    }

    @Test func withoutListingsThereIsNoGuideToKeepItIn() async throws {
        let (watch, navigator, repository, made) = try await fixture(listings: false)
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model?.listings == false })
        navigator.closePlayer()
        #expect(await eventually { watch.model == nil })
        #expect(made.controllers.first?.state.status == .stopped)
    }

    @Test func aChannelThatStoppedByItselfIsntKeptWhenTheFullPictureCloses() async throws {
        let (watch, navigator, repository, made) = try await fixture()
        navigator.select(.liveTV)
        navigator.playLive(.init(channel: repository.channels[0]))
        #expect(await eventually { watch.model != nil })
        made.controllers.first?.showStopped(reason: "inactive")
        navigator.closePlayer()
        #expect(await eventually { watch.model == nil })
    }
}
