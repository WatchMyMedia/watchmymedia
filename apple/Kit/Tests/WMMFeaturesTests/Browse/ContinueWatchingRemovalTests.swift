import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Remove from Continue watching, which keeps the place (API level 34), with
/// Undo on the phones and tablets; a show's next episode from API level 40.
@MainActor
@Suite struct ContinueWatchingRemovalTests {
    init() { FakeLatency.duration = .zero }

    private func home(level: Int, undoes: Bool = false, time: ManualTime? = nil) -> (HomeModel, TestLibrary) {
        let servers = FakeServerRepository(apiLevel: level)
        let library = TestLibrary()
        library.fake.servers = servers
        return (HomeModel(library: library, auth: FakeAuthRepository(), navigator: Navigator(), servers: servers, undoesRemoval: undoes,
                          sleep: { try? await time?.sleep($0) }), library)
    }

    @Test func removingFromContinueWatchingTakesTheCardOffAtOnce() async throws {
        let (model, library) = home(level: ServerFeatures.Level.redesign)
        await model.retry()
        #expect(model.canRemoveFromContinueWatching)
        let item = try #require(model.state.value?.continueWatching.first)
        await model.removeFromContinueWatching(item)
        #expect(library.hiddenCalls == ["hide episode \(item.episodeID!)"])
        #expect(model.state.value?.continueWatching.contains { $0.id == item.id } == false)
        #expect(model.message == continueRemovedNote)
        await model.retry()
        #expect(model.state.value?.continueWatching.contains { $0.id == item.id } == false, "the server keeps it off")
    }

    @Test func aRefusedRemovalPutsTheCardBack() async throws {
        let (model, library) = home(level: ServerFeatures.Level.redesign)
        await model.retry()
        let before = try #require(model.state.value?.continueWatching)
        library.failure = APIError(status: 503, message: "The server is starting up.")
        await model.removeFromContinueWatching(before[0])
        #expect(model.state.value?.continueWatching == before)
        #expect(model.message == "The server is starting up.")
    }

    @Test func onPhonesAndTabletsTheNoteOffersUndo() async throws {
        let (model, library) = home(level: ServerFeatures.Level.redesign, undoes: true, time: ManualTime())
        await model.retry()
        let before = try #require(model.state.value?.continueWatching)
        let item = before[1]
        await model.removeFromContinueWatching(item)
        #expect(model.removal?.text == continueRemovedNote)
        #expect(model.message == nil)
        await model.undoRemoval()
        #expect(library.hiddenCalls == ["hide movie \(item.movieID!)", "show movie \(item.movieID!)"])
        #expect(model.state.value?.continueWatching == before, "back in its place")
        #expect(model.removal == nil)
    }

    @Test func undoGoesAfterAFewSecondsAndThenDoesNothing() async throws {
        let time = ManualTime()
        let (model, library) = home(level: ServerFeatures.Level.redesign, undoes: true, time: time)
        await model.retry()
        let item = try #require(model.state.value?.continueWatching.first)
        await model.removeFromContinueWatching(item)
        await time.advance(byMs: 3_900)
        #expect(model.removal != nil)
        await time.advance(byMs: 200)
        #expect(model.removal == nil)
        await model.undoRemoval()
        #expect(library.hiddenCalls == ["hide episode \(item.episodeID!)"], "nothing left to undo")
    }

    @Test func aSecondRemovalTakesTheFirstsUndo() async throws {
        let time = ManualTime()
        let (model, library) = home(level: ServerFeatures.Level.redesign, undoes: true, time: time)
        await model.retry()
        let items = try #require(model.state.value?.continueWatching)
        await model.removeFromContinueWatching(items[0])
        await time.advance(byMs: 3_000)
        await model.removeFromContinueWatching(items[1])
        await time.advance(byMs: 1_500)
        #expect(model.removal != nil, "the second's own four seconds")
        await model.undoRemoval()
        #expect(library.hiddenCalls.last == "show movie \(items[1].movieID!)")
        #expect(library.hiddenCalls.filter { $0.hasPrefix("show") }.count == 1)
    }

    @Test func aNextEpisodesNoteSaysWhatBringsItBack() async throws {
        let (model, library) = home(level: ServerFeatures.Level.nextUp)
        await model.retry()
        let next = try #require(model.state.value?.continueWatching.first { $0.next })
        await model.removeFromContinueWatching(next)
        #expect(library.hiddenCalls == ["hide episode \(next.episodeID!)"])
        #expect(model.message == nextRemovedNote, "on Apple TV, a note without Undo")
        #expect(model.removal == nil)
        await model.retry()
        #expect(model.state.value?.continueWatching.contains { $0.cardKey == next.cardKey } == false)
    }

    @Test func olderServersOfferNoRemoval() async {
        let (model, _) = home(level: ServerFeatures.Level.watchlists)
        await model.retry()
        #expect(!model.canRemoveFromContinueWatching)
    }
}
