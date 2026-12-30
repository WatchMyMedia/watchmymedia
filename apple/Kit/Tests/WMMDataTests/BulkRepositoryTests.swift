import Foundation
import Testing
@testable import WMMData
import WMMModel

/// Several titles at once (API level 52), from replies shaped as api/openapi.json has them.
@Suite(.timeLimit(.minutes(1))) @MainActor struct BulkRepositoryTests {
    let h = Harness()
    var bulk: any BulkRepository { h.services.bulk }

    private func ready(level: Int = ServerFeatures.Level.selectSeveral) async throws {
        _ = try await h.signIn()
        var server = h.testServer
        server.apiLevel = level
        try await h.services.servers.select(server)
    }

    final class Seen {
        var changes: [LibraryChange] = []
    }

    @Test func offeredFromLevel52() async throws {
        try await ready(level: ServerFeatures.Level.selectSeveral - 1)
        #expect(!bulk.available)
        try await ready()
        #expect(bulk.available)
    }

    @Test func aMarkSendsEveryKindInOneCallAndTellsTheScreens() async throws {
        try await ready()
        h.router.on("POST /api/watch/bulk", .json(#"{ "movies": 2, "shows": 1, "episodes": 30, "changed": 31, "skipped": 0, "undo": "tok-1", "undoUntil": "2026-12-29T10:01:00Z" }"#))
        let seen = Seen()
        let listening = Task { for await change in h.services.library.libraryChanges() { seen.changes.append(change) } }
        defer { listening.cancel() }
        let result = try await bulk.mark(.watched, BulkTitles(movies: [21, 22], shows: [7]))
        #expect(result == BulkWatchResult(movies: 2, shows: 1, episodes: 30, changed: 31, undo: "tok-1"))
        let body = try h.body(try h.router.last("POST /api/watch/bulk"))
        #expect(body["action"] as? String == "watched")
        #expect(body["movies"] as? [Int] == [21, 22] && body["shows"] as? [Int] == [7])
        #expect(body["episodes"] == nil, "a kind with nothing ticked isn't sent")
        #expect(await eventually { seen.changes.count == 2 })
        #expect(seen.changes == [.watched(.movie, ids: [21, 22], watched: true), .markedShow(id: 7, season: nil, watched: true)])
    }

    @Test func markWatchedUpToHereAsksForTheCountThenMarks() async throws {
        try await ready()
        h.router.on("POST /api/watch/bulk",
                    .json(#"{ "movies": 0, "shows": 0, "episodes": 16, "changed": 12, "skipped": 0 }"#),
                    .json(#"{ "movies": 0, "shows": 0, "episodes": 16, "changed": 12, "skipped": 0, "undo": "tok-2" }"#))
        let seen = Seen()
        let listening = Task { for await change in h.services.library.libraryChanges() { seen.changes.append(change) } }
        defer { listening.cancel() }
        let count = try await bulk.markThrough(episodeID: 1026, showID: 100, season: 2, preview: true)
        #expect(count.episodes == 16 && count.undo == nil)
        let first = try h.body(try #require(h.router.requests("POST /api/watch/bulk").first))
        #expect(first["through"] as? Int == 1026 && first["preview"] as? Bool == true && first["action"] as? String == "watched")
        let marked = try await bulk.markThrough(episodeID: 1026, showID: 100, season: 2, preview: false)
        #expect(marked.undo == "tok-2")
        #expect(await eventually { seen.changes == [.markedShow(id: 100, season: 2, watched: true)] }, "the preview tells no screen")
    }

    @Test func undoAfterItsMinuteSaysSo() async throws {
        try await ready()
        h.router.on("POST /api/watch/bulk/undo", .json(#"{ "restored": 3, "kept": 1 }"#),
                    .json(#"{"type":"https://watchmy.media/problems/undo-expired","title":"Gone","status":410,"detail":"Too late to undo"}"#, status: 410))
        #expect(try await bulk.undoMark("tok") == BulkUndoResult(restored: 3, kept: 1))
        #expect(try h.body(try h.router.last("POST /api/watch/bulk/undo"))["undo"] as? String == "tok")
        let late = await #expect(throws: APIError.self) { try await bulk.undoMark("tok") }
        #expect(late?.undoExpired == true)
    }

    @Test func severalGoOnAWatchlistAtOnce() async throws {
        try await ready()
        h.router.on("POST /api/me/watchlists/9101/titles/bulk", .json("""
            { "changed": 2, "already": 1, "didNotFit": 0, "skipped": 0, "undo": "w-1", "undoUntil": "2026-12-29T10:01:00Z",
              "watchlist": { "id": 9101, "name": "Watchlist", "titles": 12, "inLibrary": 10, "removeWatched": true, "posters": [],
                             "createdAt": "2026-10-01T09:00:00Z", "updatedAt": "2026-11-20T09:00:00Z" } }
            """))
        let titles = [WatchlistTitle(key: WatchlistKey(mediaType: .movie, tmdbID: 80_502), title: "Ninety Fathoms", year: 2026),
                      WatchlistTitle(key: WatchlistKey(mediaType: .tv, tmdbID: 70_100), title: "Harbor Lights")]
        let result = try await bulk.addToWatchlist(titles, listID: 9101)
        #expect(result.changed == 2 && result.already == 1 && result.undo == "w-1" && result.watchlist.name == "Watchlist")
        let body = try h.body(try h.router.last("POST /api/me/watchlists/9101/titles/bulk"))
        let sent = try #require(body["titles"] as? [[String: Any]])
        #expect(body["action"] as? String == "add")
        #expect(sent.map { $0["mediaType"] as? String } == ["movie", "tv"] && sent.map { $0["tmdbId"] as? Int } == [80_502, 70_100])
        #expect(BulkWords.watchlist(result) == "2 saved to Watchlist, 1 was there already")
    }

    static let preview = """
        { "movies": 9, "shows": 0, "episodes": 0, "recordings": 0, "skipped": 0, "files": 9, "size": 65712999219,
          "apps": [
            { "connectionId": 1, "connection": "Radarr", "kind": "radarr", "titles": 7, "files": 7, "size": 48962627174, "extra": 0,
              "recycleBin": "/data/recycle", "recycleDays": 7 },
            { "connectionId": 2, "connection": "Radarr 4K", "kind": "radarr", "titles": 2, "files": 2, "size": 16750372045, "extra": 0 },
            { "connectionId": 3, "connection": "Lidarr", "kind": "lidarr", "titles": 1, "files": 1, "size": 1, "extra": 0 }
          ],
          "recordedFiles": 0, "recordedSize": 0, "trailers": 0, "otherEpisodes": [], "keptFiles": 3,
          "kept": [ { "type": "movie", "title": "Borrowed Light", "id": 504 } ],
          "choices": { "keep": false, "exclude": false }, "running": false, "maxSelection": 500, "selectedTitles": 9, "seerr": "Seerr",
          "check": "c-1" }
        """

    /// Radarr 4K didn't answer, and Radarr no longer has one of its movies.
    static let previewLeavingOut = """
        { "movies": 5, "shows": 0, "episodes": 0, "recordings": 0, "skipped": 0, "files": 2, "size": 8200000000,
          "apps": [
            { "connectionId": 1, "connection": "Radarr", "kind": "radarr", "titles": 2, "files": 2, "size": 8200000000, "extra": 0,
              "recycleBin": "/data/recycle", "recycleDays": 7 },
            { "connectionId": 2, "connection": "Radarr 4K", "kind": "radarr", "titles": 0, "files": 0, "size": 0, "extra": 0,
              "unreachable": 2, "error": "it didn’t answer" }
          ],
          "recordedFiles": 0, "recordedSize": 0, "trailers": 0, "otherEpisodes": [], "keptFiles": 0, "kept": [],
          "leftOut": [
            { "type": "movie", "title": "Ninety Fathoms", "id": 500 },
            { "type": "movie", "title": "Low Orbit", "id": 502 },
            { "type": "movie", "title": "Quiet Field", "id": 503, "connectionId": 1, "connection": "Radarr", "error": "it no longer has it" },
            { "type": "album", "title": "Some Album", "id": 9 }
          ],
          "choices": { "keep": false, "exclude": false }, "running": false, "maxSelection": 500, "selectedTitles": 2, "check": "c-2" }
        """

    @Test func theDeletePreviewSaysWhatItLeavesOutAndGivesItsCheck() async throws {
        try await ready()
        h.router.on("POST /api/delete/bulk/preview", .json(Self.previewLeavingOut))
        let preview = try await bulk.previewDelete(BulkTitles(movies: [500, 501, 502, 503, 505]))
        #expect(preview.check == "c-2")
        #expect(preview.leftOut == [
            BulkLeftOutTitle(type: .movie, title: "Ninety Fathoms", id: 500),
            BulkLeftOutTitle(type: .movie, title: "Low Orbit", id: 502),
            BulkLeftOutTitle(type: .movie, title: "Quiet Field", id: 503, connectionID: 1, connection: "Radarr", error: "it no longer has it"),
        ], "a kind of title this version doesn't know is left out of the list")
        #expect(preview.apps[1].unreachable == 2 && preview.apps[1].error == "it didn’t answer")
        #expect(BulkWords.leftOutLines(preview) == [
            "Radarr 4K can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay.",
            "Radarr can’t delete Quiet Field now: it no longer has it. It’s left out, so it stays.",
        ])
    }

    @Test func aDeleteSendsThePreviewsCheckWithTheSameSelection() async throws {
        try await ready()
        h.router.on("POST /api/delete/bulk/preview", .json(Self.preview))
        h.router.on("POST /api/delete/bulk", .json(#"{"type":"https://watchmy.media/problems/delete-unchecked","title":"Precondition Required","status":428,"detail":"Check what these delete again first."}"#, status: 428))
        let preview = try await bulk.previewDelete(BulkTitles(movies: [502, 501]))
        let refused = await #expect(throws: APIError.self) {
            try await bulk.startDelete(BulkTitles(movies: [502, 501]), choices: BulkDeleteChoices(), check: preview.check)
        }
        #expect(refused?.status == 428 && refused?.deleteUnchecked == true && refused?.deleteNothing == false)
        let body = try h.body(try h.router.last("POST /api/delete/bulk"))
        #expect(body["check"] as? String == "c-1" && body["movies"] as? [Int] == [502, 501])
        #expect(h.services.auth.user != nil, "a refused start doesn't sign the device out")
        h.router.on("POST /api/delete/bulk", .json(#"{"type":"https://watchmy.media/problems/delete-nothing","title":"Unprocessable Entity","status":422,"detail":"None of these can be deleted now."}"#, status: 422))
        let nothing = await #expect(throws: APIError.self) { try await bulk.startDelete(BulkTitles(movies: [502]), choices: BulkDeleteChoices(), check: "c-1") }
        #expect(nothing?.deleteNothing == true && nothing?.deleteUnchecked == false)
    }

    @Test func theDeletePreviewNamesEachAppAndWhatStays() async throws {
        try await ready()
        h.router.on("POST /api/delete/bulk/preview", .json(Self.preview))
        let preview = try await bulk.previewDelete(BulkTitles(movies: Array(500...508)))
        #expect(preview.apps.map(\.connection) == ["Radarr", "Radarr 4K"], "a kind of app this version doesn't know is left out")
        #expect(preview.apps[0].recycleBin == "/data/recycle" && preview.apps[0].recycleDays == 7)
        #expect(preview.apps[1].recycleBin == nil)
        #expect(preview.kept == [BulkKeptTitle(type: .movie, title: "Borrowed Light", id: 504)])
        #expect(preview.seerr == "Seerr" && preview.sizeBytes == 65_712_999_219)
        #expect(preview.check == "c-1" && preview.leftOut.isEmpty, "a server that leaves nothing out may send no leftOut")
        #expect(try h.body(try h.router.last("POST /api/delete/bulk/preview"))["movies"] as? [Int] == Array(500...508))
    }

    @Test func aDeleteAwayFromHomeConfirmsThePasswordFirst() async throws {
        try await ready()
        h.router.on("POST /api/auth/confirm", .problem(401, "password is wrong"), .noContent)
        h.router.on("POST /api/delete/bulk", .json("""
            { "id": "run-1", "state": "running", "by": "admin", "startedAt": "2026-12-29T10:00:00Z", "titles": 9, "done": 0,
              "movies": 9, "shows": 0, "episodes": 0, "recordings": 0, "files": 0, "size": 0, "failed": 0, "kept": 0,
              "items": [ { "type": "movie", "title": "Ninety Fathoms", "id": 502, "state": "waiting", "files": 0, "size": 0 } ] }
            """, status: 202))
        let wrong = await #expect(throws: APIError.self) { try await bulk.confirmPassword("nope") }
        #expect(wrong?.status == 401)
        #expect(h.services.auth.user != nil, "a wrong password entered again doesn't sign the device out")
        try await bulk.confirmPassword("right")
        let run = try await bulk.startDelete(BulkTitles(movies: [502]), choices: BulkDeleteChoices(keep: false, exclude: true), check: "c-1")
        #expect(run.id == "run-1" && run.state == .running && run.items.first?.title == "Ninety Fathoms")
        let body = try h.body(try h.router.last("POST /api/delete/bulk"))
        #expect(body["keep"] as? Bool == false && body["exclude"] as? Bool == true && body["check"] as? String == "c-1")
    }

    @Test func aRunReadsAsNoneOnceTheServerHasNone() async throws {
        try await ready()
        h.router.on("GET /api/delete/bulk", .problem(404, "no delete"))
        #expect(try await bulk.deleteRun() == nil)
        h.router.on("POST /api/delete/bulk", .json(#"{"type":"https://watchmy.media/problems/delete-running","title":"Busy","status":409,"detail":"A delete is running"}"#, status: 409))
        let busy = await #expect(throws: APIError.self) { try await bulk.startDelete(BulkTitles(movies: [1]), choices: BulkDeleteChoices(), check: "c-1") }
        #expect(busy?.problemType == BulkProblem.deleteRunning)
    }

    @Test func theDeleteEventsReachTheRunsListeners() async throws {
        let events = h.liveEvents()
        try await ready()
        var heard = 0
        let listening = Task { for await _ in bulk.deleteChanges() { heard += 1 } }
        defer { listening.cancel() }
        #expect(await eventually { events.openCount == 1 })
        events.send(event: "ping", data: #"{"time":"t"}"#)
        events.send(event: "delete.progress", data: #"{"id":"run-1","done":3,"files":3,"size":100}"#)
        #expect(await eventually { heard >= 1 })
    }
}
