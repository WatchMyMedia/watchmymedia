import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// What a long press on a season tab offers on Apple TV, on the fakes:
/// Harbor Lights' season 2 is watched and misses its first three episodes
/// (Sonarr holds the show); The Quiet Meridian has two seasons, the first
/// watched and the second under way.
@MainActor
@Suite struct SeasonChoicesTests {
    let library = TestLibrary()
    let preferences = FakePreferencesRepository()

    init() { FakeLatency.duration = .zero }

    private func model(showID: Int = 100, _ arrival: ShowArrival, admin: Bool = true) -> ShowPageModel {
        ShowPageModel(library: library, navigator: Navigator(), showID: showID, arrival: arrival,
                      requests: FakeRequestsRepository(library: library.fake, admin: admin), preferences: preferences)
    }

    @Test func theSeasonOnScreenOffersItsMarkNamedForIt() async throws {
        let model = model(.season(2))
        await model.retry()
        let choices = try #require(model.seasonChoices(2))
        #expect(choices.items.map(\.choice) == [.mark])
        #expect(choices.items.map(\.label) == ["Mark Season 2 unwatched"])
        #expect(choices.title == "Season 2")
        #expect(choices.hint == "Mark Season 2 unwatched", "one choice: the hint says it")
        #expect(model.seasonToggleNamedLabel == "Mark Season 2 unwatched", "the button at the tabs' end names its season")
        #expect(model.seasonToggleLabel == "Mark season unwatched", "iPhone and iPad keep their words")

        await model.selectSeason(3)
        #expect(model.seasonChoices(3)?.items.map(\.label) == ["Mark Season 3 watched"])
        #expect(model.seasonToggleNamedLabel == "Mark Season 3 watched")
    }

    @Test func anotherTabThanTheSeasonOnScreenOffersNothing() async {
        let model = model(.season(2))
        await model.retry()
        #expect(model.seasonChoices(1) == nil)
        #expect(model.seasonChoices(3) == nil)
    }

    @Test func aTabWhoseSeasonIsStillOnItsWayOffersNothing() async throws {
        // Two seasons, Season 2 on screen; focus reaching Season 1's tab chooses it.
        let model = model(showID: 101, .show)
        await model.retry()
        #expect(model.selectedSeason == 2)
        #expect(model.seasonToggleNamedLabel == "Mark Season 2 watched")
        let gate = Gate()
        library.seasonGate = gate
        let choosing = Task { await model.selectSeason(1) }
        #expect(await eventually { gate.waiting == 1 })
        #expect(model.selectedSeason == 1 && model.rowState == .loading)
        #expect(model.seasonChoices(1) == nil, "Season 1 isn't on screen yet: its choices would act on Season 2")
        #expect(model.seasonChoices(2) == nil, "nor is Season 2 the chosen tab any more")
        gate.open()
        await choosing.value
        #expect(model.seasonChoices(1)?.items.map(\.label) == ["Mark Season 1 unwatched"], "once it is in, it offers its mark")
    }

    @Test func withMissingEpisodesShownTheSeasonsRequestSearchNowAndMonitorFollowTheMark() async throws {
        let model = model(.season(2))
        await model.retry()
        await model.setShowMissing(true)
        let choices = try #require(model.seasonChoices(2))
        #expect(choices.items.map(\.choice) == [.mark, .request, .search, .monitor])
        #expect(choices.items.map(\.label) == ["Mark Season 2 unwatched", "Request season 2", "Search now", "Monitor"])
        #expect(choices.hint == "More for Season 2", "several choices: the hint names the season")

        await model.setShowMissing(false)
        #expect(model.seasonChoices(2)?.items.map(\.choice) == [.mark], "hidden, only the mark is left")
    }

    @Test func aMemberIsOfferedRequestButNotSonarrsSearchNowOrMonitor() async {
        let model = model(.season(2), admin: false)
        await model.retry()
        await model.setShowMissing(true)
        #expect(model.seasonChoices(2)?.items.map(\.choice) == [.mark, .request])
    }

    @Test func aSeasonWithNothingOnDiskOffersNoMark() async throws {
        library.showEdit = { show in
            for index in show.seasons.indices where show.seasons[index].number == 2 {
                show.seasons[index].availableCount = 0
                show.seasons[index].watchedCount = 0
            }
        }
        let model = model(.season(2))
        await model.retry()
        #expect(model.selectedSeason == 2)
        #expect(model.seasonChoices(2) == nil, "nothing to mark and nothing missing shown: no long press")
        await model.setShowMissing(true)
        let choices = try #require(model.seasonChoices(2))
        #expect(choices.items.map(\.choice) == [.request, .search, .monitor])
    }

    @Test func aChoiceDoesWhatItsButtonDoesOnTheTabItWasOfferedOn() async throws {
        let model = model(showID: 101, .show)
        await model.retry()
        await model.selectSeason(1)
        await model.choose(.mark, onTab: 1)
        #expect(library.watchCalls == ["season 101 1 false"], "Season 1 marked unwatched, not Season 2")
        await model.choose(.mark, onTab: 2)
        #expect(library.watchCalls == ["season 101 1 false"], "Season 2 isn't on screen: nothing")
    }

    @Test func requestSearchNowAndMonitorDoWhatTheSeasonsButtonsDo() async throws {
        let model = model(.season(2))
        await model.retry()
        await model.setShowMissing(true)
        await model.choose(.request, onTab: 2)
        let sheet = try #require(model.requestSheet)
        await sheet.load()
        #expect(sheet.chosen == [2], "the sheet opens on Season 2 alone")
        model.requestSheet = nil
        await model.choose(.monitor, onTab: 2)
        #expect(model.message == "Monitored in Sonarr")
        #expect(model.seasonChoices(2)?.items.map(\.choice) == [.mark, .request, .search], "every missing episode monitored now: Monitor goes")
        await model.choose(.search, onTab: 2)
        #expect(model.message == "Sonarr is searching")
    }
}
