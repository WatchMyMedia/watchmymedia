import Foundation
import Observation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Several titles at once on the fakes (``FakeBulkRepository``): the
/// selection's actions with their messages and Undo, the delete sheet, the
/// episodes list and Mark watched up to here. Harbor Lights (100) is in
/// Sonarr; movies with a 4K file are in Radarr 4K, which has no recycling
/// bin; every fifth movie is no app's.
@MainActor
@Suite struct SelectSeveralTests {
    let library = TestLibrary()
    let navigator = Navigator()
    let bulk: FakeBulkRepository
    let watchlists = FakeWatchlistsRepository()
    /// Undo's wait, which the test ends.
    let undoWait = ManualWait()

    init() {
        FakeLatency.duration = .zero
        bulk = FakeBulkRepository(library: library.fake, servers: nil, watchlists: watchlists, admin: true)
        bulk.step = .zero
    }

    private func selection(admin: Bool = true, downloads: (any DownloadRepository)? = nil, runs: BulkDeleteRuns? = nil) -> TitleSelection {
        TitleSelection(bulk: bulk, watchlists: watchlists, downloads: downloads, library: library, admin: { admin }, session: { "s" }, runs: runs,
                       sleep: { [undoWait] _ in await undoWait.wait() })
    }

    private func movie(_ id: Int) -> (key: String, title: SelectedTitle) {
        let item = FakeData.movies.first { $0.id == id }!
        return (item.cardID, SelectedTitle(item, inUse: true))
    }

    // MARK: The grid's selection

    @Test func selectingStartsFromATitlesMenuWithItTicked() {
        let s = selection()
        let (key, title) = movie(500)
        s.start(with: key, title)
        #expect(s.active && s.count == 1 && s.countLine == "1 selected")
        s.cancel()
        #expect(!s.active && s.count == 0)
    }

    @Test func aMarkGoesInOneCallKeepsTheSelectionAndOffersUndo() async {
        let s = selection()
        s.start()
        s.selectAll([movie(500), movie(501), movie(502)])
        #expect(s.markLabel == "Mark watched")
        await s.mark()
        #expect(bulk.sent.count == 1 && bulk.sent[0].0 == .watched && bulk.sent[0].1.movies == [500, 501, 502])
        #expect(s.undo?.text == "3 movies marked watched")
        #expect(s.active && s.count == 3, "an action keeps the selection")
        #expect(s.markLabel == "Mark unwatched", "they're all watched now")
        await s.undoLast()
        #expect(s.undo == nil && s.message == nil, "everything went back: nothing more to say")
    }

    @Test func undoAfterItsTimeSaysItIsTooLate() async {
        let s = selection()
        s.start()
        s.tick(movie(500).key, movie(500).title)
        await s.mark()
        // The token was used, as a second Undo or one after the server's minute finds it.
        let token = s.undo?.token
        _ = try? await bulk.undoMark(token ?? "")
        await s.undoLast()
        #expect(s.message == BulkWords.tooLateToUndo)
    }

    @Test func removeFromContinueWatchingSkipsShows() async {
        let s = selection()
        s.start()
        let partway = movie(501)
        let show = SelectedTitle(kind: .show, id: 100, title: "Harbor Lights", tmdbID: 70_100)
        s.selectAll([partway, ("show-100", show)])
        #expect(s.offers.removeFromContinue)
        await s.removeFromContinue()
        #expect(bulk.sent.last?.0 == .hide && bulk.sent.last?.1.movies == [501])
        #expect(s.undo?.text == "1 of 2 taken off Continue watching")
    }

    @Test func titlesOnAnotherServerAreLeftOutAndCounted() async {
        let s = selection()
        s.start()
        var other = movie(503).title
        other.server = "cabin"
        s.selectAll([movie(500), ("other", other)])
        #expect(s.otherServers == 1)
        await s.mark()
        #expect(bulk.sent.last?.1.movies == [500])
        #expect(s.undo?.text.hasSuffix("1 on another server isn’t included.") == true)
        s.askDelete(away: false, account: nil)
        #expect(s.deleting?.titles.map(\.id) == [500])
        #expect(s.deleting?.leftOutLine == "1 on another server isn’t included.")
    }

    @Test func titlesThatLeaveTheListLeaveTheSelection() {
        let s = selection()
        s.start()
        s.selectAll([movie(500), movie(501)])
        s.keep([movie(501), movie(502)])
        #expect(s.selected.map(\.id) == [501])
    }

    @Test func addToWatchlistGoesToTheOnlyOneOrAsks() async throws {
        let s = selection()
        s.start()
        s.selectAll([movie(500), movie(501)])
        await s.addToWatchlist()
        let lists = try await watchlists.watchlists(containing: nil).items
        if lists.count > 1 {
            #expect(s.choosingWatchlist?.count == lists.count)
            await s.addToWatchlist(lists[0].id)
        }
        #expect(s.choosingWatchlist == nil)
        #expect(s.undo?.kind == .watchlist && s.undo?.text.contains("saved to") == true)
    }

    @Test func membersAreNotOfferedDelete() {
        let s = selection(admin: false)
        s.start()
        s.selectAll([movie(500)])
        #expect(!s.offers.delete)
    }

    // MARK: Deleting

    @Test func theDeleteSheetSaysWhatGoesAndWhereAndWhatStays() async throws {
        let s = selection()
        s.start()
        // 500 and 502 are 4K, 501 and 503 1080p, 504 is no app's.
        s.selectAll([movie(500), movie(501), movie(502), movie(503), movie(504)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        #expect(sheet.title == "Delete 4 movies?")
        #expect(sheet.button == "Delete 4 movies")
        #expect(sheet.apps.map(\.heading).map { $0.components(separatedBy: " · ").prefix(2).joined(separator: " · ") } == ["Radarr · 2 movies", "Radarr 4K · 2 movies"])
        #expect(sheet.apps[0].bin == "They go to Radarr’s recycling bin (/data/recycle), which is emptied after 7 days." && !sheet.apps[0].forGood)
        #expect(sheet.apps[1].forGood)
        #expect(sheet.keptLine == "1 of the 5 isn’t managed by Radarr or Sonarr, so it stays. Delete it where it was downloaded, or on disk.")
        #expect(sheet.asksKeep && sheet.asksExclude && !sheet.exclude, "Don’t add them again starts unticked")
        sheet.keep = true
        #expect(!sheet.asksExclude, "only with Remove")
        #expect(sheet.filesLine?.hasPrefix("5 selected · 4 files") == true)
        #expect(sheet.disclosure == "The 4 movies", "the one that stays has its own list")
        #expect(sheet.listed == BulkWords.listed([movie(500).title, movie(501).title, movie(502).title, movie(503).title]))
        #expect(sheet.keptDisclosure == "The one that stays")
        #expect(sheet.leftOutLines.isEmpty && !sheet.nothingGoes)
        #expect(BulkWords.historyStays == "Your watch history stays.")
    }

    @Test func aDeleteKeepsToTheCheckOfThePreviewItShows() async throws {
        let s = selection()
        s.start()
        s.selectAll([movie(501), movie(503)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        let check = try #require(sheet.state.value?.check)
        await sheet.confirm()
        #expect(bulk.deletesStarted.count == 1 && bulk.deletesStarted.first?.2 == check)
    }

    @Test func aStartTheServerHasNoCheckForChecksAgainBeforeDeleteCanBePressed() async throws {
        bulk.forgetsNextCheck = true
        let s = selection()
        s.start()
        s.selectAll([movie(501), movie(503)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        let first = try #require(sheet.state.value?.check)
        let hold = Hold()
        bulk.previewWait = { await hold.wait() }
        let confirming = Task { await sheet.confirm() }
        #expect(await eventually { hold.held == 1 })
        #expect(sheet.checking && !sheet.canDelete, "Delete waits for the new check")
        #expect(sheet.state.value?.check == first && sheet.title == "Delete 2 movies?", "the last preview stays in view meanwhile")
        bulk.previewWait = nil
        hold.release()
        await confirming.value
        #expect(bulk.deletesStarted.isEmpty && bulk.checksSent == [first])
        #expect(sheet.message == BulkWords.checkedAgain)
        let second = try #require(sheet.state.value?.check)
        #expect(second != first && sheet.canDelete && !sheet.checking)
        await sheet.confirm()
        #expect(bulk.deletesStarted.first?.2 == second, "the start keeps to the new check")
        #expect(s.deleting == nil)
    }

    @Test func aStartWhoseCheckLetNothingGoSaysSoAndAsksNothing() async throws {
        let s = selection()
        s.start()
        s.selectAll([movie(501), movie(503)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        // Radarr stopped answering since the sheet's check.
        bulk.unanswering = ["Radarr"]
        bulk.refusesNextStart = APIError(status: 422, message: "None of these can be deleted now.", problemType: BulkProblem.deleteNothing)
        await sheet.confirm()
        #expect(bulk.deletesStarted.isEmpty)
        #expect(sheet.nothingGoes && sheet.title == "Can’t delete these 2 movies")
        #expect(sheet.message == BulkWords.nothingStarted)
        #expect(sheet.nothingLines == ["Radarr can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay."])
        #expect(!sheet.canDelete)
    }

    @Test func anAppThatDoesntAnswerLeavesItsTitlesOutOfWhatGoes() async throws {
        let runs = BulkDeleteRuns(bulk: { [bulk] in bulk })
        // 500 and 502 are Radarr 4K's, which doesn't answer; Radarr no longer
        // has 503; 504 is no app's: only 501 goes.
        bulk.unanswering = ["Radarr 4K"]
        bulk.titleFails = [503: "it no longer has it"]
        let s = selection(runs: runs)
        s.start()
        s.selectAll([movie(500), movie(501), movie(502), movie(503), movie(504)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        #expect(sheet.title == "Delete 1 movie?" && sheet.button == "Delete 1 movie")
        #expect(sheet.filesLine?.hasPrefix("5 selected · 1 file · ") == true)
        #expect(sheet.leftOutLines == [
            "Radarr 4K can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay.",
            "Radarr can’t delete \(movie(503).title.title) now: it no longer has it. It’s left out, so it stays.",
        ])
        #expect(sheet.leftOutDisclosure == "The 3 left out" && sheet.leftOutTitles.count == 3)
        #expect(sheet.keptLine == "1 of the 5 isn’t managed by Radarr or Sonarr, so it stays. Delete it where it was downloaded, or on disk.")
        #expect(sheet.apps.map { $0.heading.components(separatedBy: " · ").prefix(2).joined(separator: " · ") } == ["Radarr · 1 movie"])
        #expect(sheet.warnings.isEmpty, "Radarr 4K is said once, with what it leaves out")
        #expect(sheet.disclosure == "The movie" && sheet.listed == BulkWords.listed([movie(501).title]))
        #expect(sheet.seerrLine == "Seerr is told too, so it stops showing it as available and it can be requested again.")
        #expect(sheet.canDelete)
        await sheet.confirm()
        await bulk.finishRun()
        let run = try #require(try await bulk.deleteRun())
        #expect(run.titles == 1 && run.kept == 1, "the title no app manages is kept from the start, and not counted")
        #expect(run.items.map(\.id) == [501, 504] && run.items.map(\.state) == [.deleted, .kept], "what was left out isn't in the run")
        await runs.refresh()
        #expect(runs.line?.hasPrefix("Deleted 1 movie, ") == true)
    }

    @Test func whenNothingCanGoTheSheetSaysWhyAndOnlyCloses() async throws {
        bulk.unanswering = ["Radarr 4K"]
        let s = selection()
        s.start()
        s.selectAll([movie(500), movie(502), movie(504)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        #expect(sheet.title == "Delete 3 movies?", "before the preview, what was ticked")
        await sheet.load()
        #expect(sheet.nothingGoes && sheet.title == "Can’t delete these 3 movies")
        #expect(sheet.nothingLines == [
            "1 of the 3 isn’t managed by Radarr or Sonarr, so it stays. Delete it where it was downloaded, or on disk.",
            "Radarr 4K can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay.",
        ])
        #expect(!sheet.canDelete && sheet.filesLine == nil && !sheet.asksKeep && sheet.seerrLine == nil)
        await sheet.confirm()
        #expect(bulk.checksSent.isEmpty, "nothing is sent")
    }

    @Test func oneTitleNoAppManagesSaysSo() async throws {
        let s = selection()
        s.start()
        s.selectAll([movie(504)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        #expect(sheet.title == "Can’t delete this movie")
        #expect(sheet.nothingLines == ["It isn’t managed by Radarr or Sonarr, so WatchMyMedia can’t delete it. Delete it where it was downloaded, or on disk."])
    }

    @Test func aConfirmedDeleteEndsTheModeAndItsRunRunsToTheEnd() async throws {
        let runs = BulkDeleteRuns(bulk: { [bulk] in bulk })
        let s = selection(runs: runs)
        s.start()
        s.selectAll([movie(501), movie(503)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        await sheet.confirm()
        #expect(s.deleting == nil && !s.active, "the sheet and the mode end")
        #expect(bulk.deletesStarted.first?.0.movies == [501, 503])
        await bulk.finishRun()
        await runs.refresh()
        #expect(runs.line?.hasPrefix("Deleted 2 movies, ") == true)
        // The line watches `shown`: dismissing has to tell it.
        await confirmation { redrawn in
            withObservationTracking { _ = runs.shown } onChange: { redrawn() }
            runs.dismiss()
        }
        #expect(runs.shown == nil)
    }

    @Test func awayFromHomeTheSheetAsksForThePasswordFirst() async throws {
        bulk.wantsPassword = true
        let s = selection()
        s.start()
        s.selectAll([movie(501)])
        s.askDelete(away: true, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        #expect(sheet.asksPassword && sheet.passwordLabel == "Password for Robin")
        #expect(!sheet.canDelete, "Delete waits for the password")
        sheet.password = "wrong"
        await sheet.confirm()
        #expect(sheet.message == "That password is wrong." && sheet.password.isEmpty)
        sheet.password = "password"
        await sheet.confirm()
        #expect(bulk.deletesStarted.count == 1)
    }

    @Test func aServerThatWantsThePasswordAgainGetsTheStep() async throws {
        bulk.wantsPassword = true
        let s = selection()
        s.start()
        s.selectAll([movie(501)])
        s.askDelete(away: false, account: "Robin")
        let sheet = try #require(s.deleting)
        await sheet.load()
        #expect(!sheet.asksPassword)
        await sheet.confirm()
        #expect(sheet.asksPassword && sheet.message == BulkWords.away)
    }

    // MARK: Select episodes…

    private func makePicker(season: Int? = 3) async throws -> EpisodePickerModel {
        let show = try await library.show(id: 100)
        let picker = EpisodePickerModel(library: library, selection: selection(), show: show, season: season)
        picker.selection.start()
        await picker.load()
        return picker
    }

    @Test func theEpisodesListCountsAcrossSeasonsAndSelectsASeasonAtOnce() async throws {
        let picker = try await makePicker()
        #expect(picker.tabs == [1, 2, 3])
        #expect(picker.episodes.allSatisfy { $0.hasFile })
        picker.toggleSeason()
        #expect(picker.seasonButton == "Deselect all of Season 3")
        #expect(picker.seasonCount == "8 of 8")
        picker.tab = 2
        #expect(picker.seasonButton == "Select all of Season 2")
        picker.toggle(picker.episodes[0])
        #expect(picker.countLine == "9 selected in 2 seasons")
        #expect(picker.seasonCount == "1 of \(picker.episodes.count)")
        picker.tab = 3
        picker.toggleSeason()
        #expect(picker.countLine == "1 selected")
    }

    @Test func anEpisodesRowSaysWhatIsLeft() async throws {
        let picker = try await makePicker()
        let partway = try #require(picker.episodes.first { $0.watch?.resumable == true })
        #expect(picker.state(partway)?.hasSuffix("left") == true)
        let watched = try #require(picker.episodes.first { $0.watched })
        #expect(picker.state(watched) == "Watched")
    }

    @Test func episodesDeleteNamesTheShow() async throws {
        let picker = try await makePicker()
        picker.toggleSeason()
        picker.selection.askDelete(away: false, account: nil)
        let sheet = try #require(picker.selection.deleting)
        await sheet.load()
        #expect(sheet.title == "Delete 8 episodes of Harbor Lights?")
        #expect(!sheet.asksKeep, "episodes have no choice of keeping the show")
        #expect(sheet.listed == ["Season 3 · Episodes 1 to 8"])
        #expect(sheet.seerrLine?.hasPrefix("Seerr is told once for the show") == true)
    }

    @Test func episodesWhoseSonarrDoesntAnswerCantGo() async throws {
        bulk.unanswering = ["Sonarr"]
        let picker = try await makePicker()
        picker.toggleSeason()
        picker.selection.askDelete(away: false, account: nil)
        let sheet = try #require(picker.selection.deleting)
        await sheet.load()
        #expect(sheet.title == "Can’t delete these 8 episodes of Harbor Lights")
        #expect(sheet.nothingLines == ["Sonarr can’t delete the episodes it holds now: it didn’t answer. They’re left out, so they stay."])
        #expect(!sheet.canDelete)
    }

    // MARK: Mark watched up to here

    private func showPage(_ arrival: ShowArrival) async -> ShowPageModel {
        let model = ShowPageModel(library: library, navigator: navigator, showID: 100, arrival: arrival, requests: FakeRequestsRepository(library: library.fake))
        model.bulk = bulk
        model.undoSleep = { [undoWait] _ in await undoWait.wait() }
        await model.retry()
        return model
    }

    @Test func upToHereCountsThenMarksWithUndo() async throws {
        let model = await showPage(.episode(id: 100036, season: 3))
        #expect(model.offersThrough && model.hasMenu)
        #expect(model.throughLine == nil, "not counted yet")
        await model.countThrough()
        // Seasons 1 and 2 (8 each, aired), then season 3 up to its sixth.
        #expect(model.throughLine == "This episode and the 21 before it")
        await model.markThrough()
        #expect(model.throughUndo?.text == "22 episodes marked watched, up to S3 E6")
        await model.undoThrough()
        #expect(model.throughUndo == nil)
    }

    @Test func upToHereIsntOfferedOnTheShowsFirstEpisodeOrBelowLevel52() async throws {
        let first = await showPage(.episode(id: 100011, season: 1))
        #expect(!first.offersThrough)
        let none = ShowPageModel(library: library, navigator: navigator, showID: 100, arrival: .episode(id: 100036, season: 3))
        none.bulk = UnavailableBulk()
        await none.retry()
        #expect(!none.offersThrough)
    }

    @Test func appleTVAsksOnceAndSaysHowManyAfter() async throws {
        let model = await showPage(.episode(id: 100023, season: 2))
        await model.askThrough()
        let question = try #require(model.throughQuestion)
        #expect(question.title == "Mark 11 episodes watched?")
        #expect(question.body == "All of Season 1, and Season 2 up to Episode 3.")
        await model.confirmThrough()
        #expect(model.throughQuestion == nil && model.message == "11 episodes marked watched")
        #expect(bulk.throughSent.last?.preview == false)
    }
}

/// Holds a call until released, and says how many it holds.
@MainActor
final class Hold {
    private var waiting: [CheckedContinuation<Void, Never>] = []
    var held: Int { waiting.count }
    func wait() async { await withCheckedContinuation { waiting.append($0) } }
    func release() {
        let all = waiting
        waiting = []
        all.forEach { $0.resume() }
    }
}

/// A wait a test lets go of, for the Undo's few seconds.
@MainActor
final class ManualWait {
    private var waiting: [CheckedContinuation<Void, Never>] = []
    func wait() async { await withCheckedContinuation { waiting.append($0) } }
    func release() {
        let all = waiting
        waiting = []
        all.forEach { $0.resume() }
    }
}
