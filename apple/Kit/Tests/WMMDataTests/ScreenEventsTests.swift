import Foundation
import Testing
@testable import WMMData
import WMMFeatures
import WMMModel

/// The screen models fed by the real ``ServerEvents`` and repositories:
/// what a mark, its echo and a scan cost
/// in requests.
@MainActor
@Suite(.timeLimit(.minutes(1)))
struct ScreenEventsTests {
    let h = Harness()

    /// Signed in on a stream the test writes to, with no reconnect during the test.
    private func connect() async throws -> LiveEventStream {
        h.tuning.eventBackoff = { _ in .seconds(30) }
        let events = h.liveEvents()
        try await h.signIn()
        return events
    }

    private func count(_ route: String) -> Int { h.router.requests(route).count }

    @Test func aMarkLoadsHomeOnceAndTheServersEchoIsDropped() async throws {
        let events = try await connect()
        h.router.always("GET /api/home", .json(Fixtures.home))
        h.router.always("POST /api/watch/movie/21/watched", .noContent)
        let model = HomeModel(library: h.services.library, auth: h.services.auth, navigator: Navigator())
        let running = Task { await model.run() }
        defer { running.cancel() }
        #expect(await eventually { model.state.value != nil && events.openCount == 1 })
        events.send(event: "ping", data: #"{"time":"t"}"#)

        await model.setWatched(.movie(id: 21), true)
        #expect(await eventually { count("GET /api/home") == 2 }, "the mark's own notice")
        // The server's echo of it: read and dropped, so nothing more.
        let read = h.services.events.received[.library] ?? 0
        events.send(event: "watch.changed", data: #"{"itemType":"movie","itemIds":[21]}"#)
        #expect(await eventually { h.services.events.received[.library] == read + 1 })
        #expect(count("GET /api/home") == 2)
        // Another device's change is news.
        events.send(event: "watch.changed", data: #"{"itemType":"episode","itemIds":[401]}"#)
        #expect(await eventually { count("GET /api/home") == 3 })
    }

    @Test func anEchoBeforeTheReplyIsDroppedToo() async throws {
        let events = try await connect()
        let changes = Counter()
        let listening = Task { for await _ in h.services.library.libraryChanges() { changes.count += 1 } }
        defer { listening.cancel() }
        #expect(await eventually { events.openCount == 1 })
        events.send(event: "ping", data: #"{"time":"t"}"#)
        // What the repository does before the request: the echo can come before the reply.
        let echo = h.services.events.expect(.watched(.movie, ids: [21]))
        events.send(event: "watch.changed", data: #"{"itemType":"movie","itemIds":[21]}"#)
        events.send(event: "library.changed", data: #"{"libraryId":1}"#)
        #expect(await eventually { changes.count == 1 }, "library.changed, after the dropped echo")
        h.services.events.forget(echo)
        // Used up: a second one is news.
        events.send(event: "watch.changed", data: #"{"itemType":"movie","itemIds":[21]}"#)
        #expect(await eventually { changes.count == 2 })
    }

    /// An admin saving someone's limits tells their apps with library 0:
    /// every library's screens read it as theirs.
    @Test func libraryZeroReachesEveryLibrary() async throws {
        let events = try await connect()
        let seen = Seen()
        let listening = Task { for await change in h.services.library.libraryChanges() { seen.changes.append(change) } }
        defer { listening.cancel() }
        #expect(await eventually { events.openCount == 1 })
        events.send(event: "ping", data: #"{"time":"t"}"#)
        events.send(event: "library.changed", data: #"{"libraryId":0}"#)
        events.send(event: "library.changed", data: #"{"libraryId":2}"#)
        #expect(await eventually { seen.changes.count == 2 })
        #expect(seen.changes == [.library(id: nil), .library(id: 2)])
        #expect(seen.changes.first?.touches(library: 5) == true, "the Movies grid of library 5 reloads")
        #expect(seen.changes.last?.touches(library: 5) == false)
    }

    /// Library 0 is also the person's highest quality and Live TV changing:
    /// their account and Live TV's capabilities are read again.
    @Test func libraryZeroReadsTheAccountAndLiveTVAgain() async throws {
        h.tuning.eventBackoff = { _ in .seconds(30) }
        h.router.always("GET /api/server", .json(#"{"id":"srv-test","name":"Test server","version":"1.0.0","apiLevel":38,"setupRequired":false,"turnstile":false}"#))
        h.router.always("GET /api/auth/me", .json(#"{"id":2,"name":"viewer","isAdmin":false}"#))
        h.router.always("GET /api/live-tv/capabilities", .json(#"{"enabled":true,"allowed":true,"playback":true,"guide":false}"#))
        h.router.always("GET /api/live-tv/channels", .json(#"{"items":[]}"#))
        let events = h.liveEvents()
        try await h.signIn()
        await h.services.servers.refreshCurrent()
        // A screen following the library keeps the stream open.
        let listening = Task { for await _ in h.services.library.libraryChanges() {} }
        defer { listening.cancel() }
        #expect(await eventually { events.openCount >= 1 && h.services.apiLevel == ServerFeatures.Level.viewingLimits })
        events.send(event: "ping", data: #"{"time":"t"}"#)
        #expect(h.services.qualityCap == nil)

        // An admin saves the person's limits: 720p at most, and no Live TV.
        h.router.always("GET /api/auth/me", .json(#"{"id":2,"name":"viewer","isAdmin":false,"maxQuality":"720p"}"#))
        h.router.always("GET /api/live-tv/capabilities", .json(#"{"enabled":true,"allowed":false,"playback":true,"guide":false}"#))
        events.send(event: "library.changed", data: #"{"libraryId":0}"#)
        #expect(await eventually { h.services.auth.user?.maxQuality == "720p" })
        #expect(h.services.qualityCap == .hd)
        #expect(await eventually { h.services.liveTV.capabilities?.allowed == false })
        #expect(h.services.liveTV.capabilities?.available == false)
    }

    @Test func aMarkLoadsTheShowAndItsSeasonOnce() async throws {
        let events = try await connect()
        h.router.always("GET /api/shows/11", .json(Fixtures.show))
        h.router.always("GET /api/shows/11/seasons/1", .json(Fixtures.season))
        h.router.always("POST /api/watch/episode/401/watched", .noContent)
        h.router.always("DELETE /api/watch/episode/401/watched", .noContent)
        let model = ShowPageModel(library: h.services.library, navigator: Navigator(), showID: 11, arrival: .episode(id: 401, season: 1))
        let running = Task { await model.run() }
        defer { running.cancel() }
        #expect(await eventually { model.episode?.id == 401 && events.openCount == 1 })
        events.send(event: "ping", data: #"{"time":"t"}"#)
        let shows = count("GET /api/shows/11"), seasons = count("GET /api/shows/11/seasons/1")

        await model.toggleWatched()
        events.send(event: "watch.changed", data: #"{"itemType":"episode","itemIds":[401]}"#)
        #expect(await eventually { count("GET /api/shows/11/seasons/1") == seasons + 1 })
        try await Task.sleep(for: .milliseconds(100))
        #expect(count("GET /api/shows/11") == shows + 1, "one load, not three")
        #expect(count("GET /api/shows/11/seasons/1") == seasons + 1)
    }

    @Test func scansLoadNothingWhileLibraryChangedLoadsOnce() async throws {
        let events = try await connect()
        h.router.always("GET /api/home", .json(Fixtures.home))
        let model = HomeModel(library: h.services.library, auth: h.services.auth, navigator: Navigator())
        let running = Task { await model.run() }
        defer { running.cancel() }
        #expect(await eventually { model.state.value != nil && events.openCount == 1 })
        events.send(event: "ping", data: #"{"time":"t"}"#)
        events.send(event: "scan.started", data: #"{"libraryId":1,"total":3}"#)
        events.send(event: "scan.progress", data: #"{"libraryId":1}"#)
        events.send(event: "scan.finished", data: #"{"libraryId":1}"#)
        try await Task.sleep(for: .milliseconds(100))
        #expect(count("GET /api/home") == 1)
        events.send(event: "library.changed", data: #"{"libraryId":1}"#)
        #expect(await eventually { count("GET /api/home") == 2 })
    }

    /// New review scores arrive a few titles at a time (ratings.changed):
    /// Home on screen isn't read again for them, and loads them once when it
    /// next shows.
    @Test func newScoresLoadHomeOnceWhenItNextShows() async throws {
        let events = try await connect()
        h.router.always("GET /api/home", .json(Fixtures.home))
        let model = HomeModel(library: h.services.library, auth: h.services.auth, navigator: Navigator())
        var running = Task { await model.run() }
        defer { running.cancel() }
        #expect(await eventually { model.state.value != nil && events.openCount == 1 })
        events.send(event: "ping", data: #"{"time":"t"}"#)
        let read = h.services.events.received[.library] ?? 0
        events.send(event: "ratings.changed", data: "{}")
        events.send(event: "ratings.changed", data: "{}")
        #expect(await eventually { h.services.events.received[.library] == read + 2 })
        try await Task.sleep(for: .milliseconds(100))
        #expect(count("GET /api/home") == 1, "Home on screen isn't read again")
        running.cancel()
        await running.value
        running = Task { await model.run() }
        #expect(await eventually { count("GET /api/home") == 2 }, "back on Home")
        try await Task.sleep(for: .milliseconds(100))
        #expect(count("GET /api/home") == 2, "once for both")
    }
}

/// The changes a task heard, on the main actor.
@MainActor
private final class Seen {
    var changes: [LibraryChange] = []
}
